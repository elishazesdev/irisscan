package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// sseFrameTemplate is the composite partial of the DEFAULT (event-less)
// frame: rail + main-wrapped cards + the hx-preserve shells of the two
// interactive islands.
const sseFrameTemplate = "sse-frame"

// railTemplate is the default frame of GET /v1/stream?frame=rail: the status
// strip alone, so a page outside the overview never receives the cards or the
// registry islands.
const railTemplate = "rail"

// tickPayload is the JSON body of the `event: tick` frame. The bundled SSE
// extension does not swap it — it forwards {data, id} to htmx.trigger — so it
// only has to satisfy the "event: tick / cursor_block present" contract.
type tickPayload struct {
	CursorBlock      int64            `json:"cursor_block"`
	CursorAgeSeconds int64            `json:"cursor_age_seconds"`
	LastEventBlock   int64            `json:"last_event_block"`
	Events           int64            `json:"events"`
	Pods             int64            `json:"pods"`
	Breakdown        map[string]int64 `json:"breakdown"`
	ExecCount        int64            `json:"exec_count"`
	ServerTime       int64            `json:"server_time"`
}

// StreamHandler serves the long-lived GET /v1/stream endpoint. Server.routes
// builds ONE instance per server, shared by every client: ticks is the
// single-flight cache that bounds the store cost per interval, slots is the
// connection cap.
type StreamHandler struct {
	*deps
	// ticks builds each tick once and shares the bytes with all clients.
	ticks *tickCache
	// slots holds one token per open stream; its capacity is the hard cap.
	slots chan struct{}
	// streams bounds one client's share of slots: the global cap is a single
	// counter, and without a per-IP bound one address could take all of it
	// and lock every other visitor out of the live feed.
	streams *ipSlots
}

// ipSlots counts open streams per client address. Entries exist only while
// their count is positive, so the map can never exceed the number of streams
// that actually exist — bounded by the global cap.
type ipSlots struct {
	mu     sync.Mutex
	counts map[string]int
	limit  int
}

func newIPSlots(limit int) *ipSlots {
	return &ipSlots{counts: make(map[string]int), limit: limit}
}

// take registers one more open stream for ip; false when the IP already
// holds its cap.
func (s *ipSlots) take(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts[ip] >= s.limit {
		return false
	}
	s.counts[ip]++
	return true
}

// release drops one stream of ip; the entry disappears at zero, so a
// disconnected client leaves no residue behind.
func (s *ipSlots) release(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.counts[ip]
	if n <= 1 {
		delete(s.counts, ip)
		return
	}
	s.counts[ip] = n - 1
}

// tickGen maps a point in time onto the id of the tick it belongs to: the
// number of whole intervals since the Unix epoch. Every client of the same
// window computes the same value, the value only moves forward, and it doubles
// as the monotonically increasing `id:` of the frames.
func tickGen(now time.Time, interval time.Duration) int64 {
	return now.UnixNano() / int64(interval)
}

// tickFrame is one built tick: the generation (== the `id:` of both frames),
// the ready-to-write frame bytes and the build error, if any. A failed build
// is cached for its generation too, so a dead store costs one attempt per
// interval instead of one per client.
type tickFrame struct {
	gen  int64
	tick string // frame 1: id + `event: tick` + JSON payload
	html string // frame 2: id + default frame (the HTML swap)
	// rail is the default frame for ?frame=rail: the status strip alone, for
	// pages that must keep their own body out of the swap.
	rail string
	err  error
}

// tickCache is the single-flight builder behind the stream: exactly one
// goroutine performs the store read + template render per generation, every
// other client reuses the cached bytes. It is demand driven — with no clients
// connected, no tick is built.
type tickCache struct {
	mu    sync.Mutex
	frame *tickFrame // latest built generation (nil before the first build)
	// building reports an in-flight build; done is closed when it finishes.
	building bool
	done     chan struct{}
}

// newTickCache returns an empty single-flight tick cache.
func newTickCache() *tickCache {
	return &tickCache{}
}

// frameFor returns the frame of generation gen, building it at most once: the
// first caller becomes the builder, concurrent callers wait for that build and
// reuse its result, and a cached frame that already covers gen is served
// directly — so N clients in one interval cost one store read + one render.
// build must return a non-nil frame when err is nil. A build failure is
// returned to every caller of the generation; the wait is cancelled when the
// asking client's ctx is done (disconnect).
func (c *tickCache) frameFor(ctx context.Context, gen int64, build func(context.Context, int64) (*tickFrame, error)) (*tickFrame, error) {
	for {
		c.mu.Lock()
		if c.frame != nil && c.frame.gen >= gen {
			f := c.frame
			c.mu.Unlock()
			if f.err != nil {
				return nil, f.err
			}
			return f, nil
		}
		if c.building {
			done := c.done
			c.mu.Unlock()
			select {
			case <-done:
				continue // the finished build may already cover gen
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		c.building = true
		c.done = make(chan struct{})
		done := c.done
		c.mu.Unlock()

		f, err := build(ctx, gen)
		if err != nil {
			f = &tickFrame{gen: gen, err: err}
		}
		c.mu.Lock()
		if c.frame == nil || c.frame.gen < f.gen {
			c.frame = f
		}
		c.building = false
		close(done)
		c.mu.Unlock()
		if f.err != nil {
			return nil, f.err
		}
		return f, nil
	}
}

// HandleStream serves GET /v1/stream: one long-lived text/event-stream that
// emits TWO frames per tick from ONE shared build —
//
//	id: {gen}\nevent: tick\ndata: {json}\n\n  → htmx.trigger(el, "tick", {data,id})
//	id: {gen}\ndata: {html line}\n…\n\n         → innerHTML swap of the connect container
//
// All clients of the same tick interval share ONE store read + render
// (tickCache) and receive identical bytes, so the payload's ServerTime is the
// same for every client of that window. Config.SSEInterval <= 0 disables the
// endpoint (404 JSON via the wrapper); at most Config.SSEMaxConnectionsPerIP
// streams from one address and at most Config.SSEMaxConnections streams in
// total run at once — both checks happen BEFORE any stream header is set, so
// a rejected client gets a normal JSON error, not a broken stream. The loop is bounded by the request context: write errors and disconnects return
// quietly at Debug level, so the handler reports no error once the stream is
// open.
func (h *StreamHandler) HandleStream(c *gin.Context) *ApiError {
	if h.cfg.SSEInterval <= 0 {
		return notFound("stream disabled")
	}

	// Per-IP cap first: one client must not be able to consume the global
	// slots everyone shares. Both caps are taken before any stream header is
	// written, so an over-cap client gets a normal JSON error, and both are
	// released by defers when the handler returns (disconnect or write error).
	ip := c.ClientIP()
	if !h.streams.take(ip) {
		return &ApiError{Code: http.StatusServiceUnavailable, Message: msgStreamIPLimit}
	}
	defer h.streams.release(ip)

	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		return &ApiError{Code: http.StatusServiceUnavailable, Message: msgStreamLimit}
	}

	// The server-wide WriteTimeout arms an absolute write deadline when the
	// request headers are read, which would kill the stream at that deadline.
	// Clear it for the life of the stream; writeSSE re-arms it around every
	// payload instead — a stalled client then fails a write instead of
	// blocking forever, while the idle wait between ticks never expires.
	rc := http.NewResponseController(c.Writer)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		h.logger.Debug("sse clear write deadline failed", "err", err)
	}

	w := c.Writer
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no") // never buffer upstream (nginx etc.)
	w.WriteHeader(http.StatusOK)
	// Optional reconnection hint for the client; flushing here pushes the
	// headers immediately so the extension's connect timeout is cleared.
	if !h.writeSSE(rc, w, "sse initial write failed", "retry: 3000\n\n") {
		return nil
	}

	ctx := c.Request.Context()

	// ?frame=rail serves the status strip alone: a page that joins the live
	// zone for the rail only (the pod card) must never receive the cards or
	// the registry islands of the overview frame.
	railOnly := c.Query("frame") == "rail"
	defaultFrame := func(f *tickFrame) string {
		if railOnly {
			return f.rail
		}
		return f.html
	}

	// Resume after a reconnect. Frames are FULL snapshots, not deltas, so
	// "resume" means "send the current state now": when Last-Event-ID is
	// behind the current tick the client immediately gets the current frame
	// instead of waiting for the next tick; a client already at the current
	// tick gets nothing special and waits for the next tick. An absent or
	// unparsable header counts as behind, so a fresh client receives its
	// first frame without waiting a whole interval.
	lastID := parseLastEventID(c.Request.Header.Get("Last-Event-ID"))
	f, err := h.ticks.frameFor(ctx, tickGen(time.Now(), h.cfg.SSEInterval), h.buildTick)
	switch {
	case err != nil:
		// buildTick already logged the cause; keep the stream open — the
		// next tick builds a fresh generation.
	case lastID < f.gen:
		if !h.writeTick(rc, w, f, defaultFrame(f)) {
			return nil
		}
	}

	ticker := time.NewTicker(h.cfg.SSEInterval)
	defer ticker.Stop()
	heartbeat := time.NewTicker(h.cfg.SSEHeartbeat)
	defer heartbeat.Stop()
	lastWrite := time.Now()
	for {
		select {
		case <-ctx.Done():
			h.logger.Debug("sse client disconnected", "err", ctx.Err())
			return nil
		case <-ticker.C:
			f, err := h.ticks.frameFor(ctx, tickGen(time.Now(), h.cfg.SSEInterval), h.buildTick)
			if err != nil {
				continue // buildTick logged the cause; skip the tick, keep the stream
			}
			if !h.writeTick(rc, w, f, defaultFrame(f)) {
				return nil
			}
			lastWrite = time.Now()
		case <-heartbeat.C:
			// A heartbeat is sent only when nothing else was written since
			// the last chance to ping: while ticks flow the stream is not
			// idle and a comment frame would be pointless traffic.
			if time.Since(lastWrite) < h.cfg.SSEHeartbeat {
				continue
			}
			if !h.writeSSE(rc, w, "sse heartbeat write failed", ": ping\n\n") {
				return nil
			}
			lastWrite = time.Now()
		}
	}
}

// writeTick writes the two prebuilt frames of one tick — frame 1, the named
// event that only triggers, and frame 2, the default frame the extension
// swaps into the connect container — and flushes. A write failure stops the
// stream (false). html is f.html or f.rail, chosen by the ?frame= query.
func (h *StreamHandler) writeTick(rc *http.ResponseController, w gin.ResponseWriter, f *tickFrame, html string) bool {
	if !h.writeSSE(rc, w, "sse tick write failed", f.tick) {
		return false
	}
	return h.writeSSE(rc, w, "sse html write failed", html)
}

// writeSSE writes one payload under a fresh write deadline
// (Config.WriteTimeout), flushes it and clears the deadline again: the wait
// between writes never expires, while a write to a stalled client is bounded
// by the timeout. msg names the Debug log of a write failure; false stops the
// stream.
func (h *StreamHandler) writeSSE(rc *http.ResponseController, w gin.ResponseWriter, msg string, payload string) bool {
	if h.cfg.WriteTimeout > 0 {
		_ = rc.SetWriteDeadline(time.Now().Add(h.cfg.WriteTimeout))
	}
	if _, err := io.WriteString(w, payload); err != nil {
		h.logger.Debug(msg, "err", err)
		return false
	}
	w.Flush()
	_ = rc.SetWriteDeadline(time.Time{})
	return true
}

// buildTick performs the combined store read and the two-frame render for one
// generation. It is the only place the stream touches the database: the
// single-flight cache runs it once per interval and every connected client
// reuses the bytes, so N clients cost one read per tick instead of N. The
// payload's ServerTime is stamped here, at build time — every client of the
// window therefore receives the same value (accepted: one snapshot per tick).
// ctx is the builder's request: if that client disconnects mid-build the read
// aborts and the failure is shared by the generation; the next tick recovers.
func (h *StreamHandler) buildTick(ctx context.Context, gen int64) (*tickFrame, error) {
	snap, err := h.liveSnapshot(ctx)
	if err != nil {
		h.logger.Debug("sse tick read failed", "err", err)
		return nil, err
	}
	payload := tickPayload{
		CursorBlock:      snap.counts.CursorBlock,
		CursorAgeSeconds: snap.rail.Idle,
		LastEventBlock:   snap.counts.LastEventBlock,
		Events:           snap.counts.Events,
		Pods:             snap.counts.Pods,
		Breakdown:        snap.breakdown,
		ExecCount:        snap.cards.ExecCount,
		ServerTime:       time.Now().Unix(),
	}
	body, err := json.Marshal(payload) // compact, single line — safe for one data field
	if err != nil {
		h.logger.Debug("sse tick marshal failed", "err", err)
		return nil, err
	}

	// The default frame re-renders rail + cards with Live=true, which is what
	// enables .flash on first paint's replacement (the initial full page never
	// carries the class).
	snap.rail.Live = true
	page := Page{
		Title:   "IRIS SCAN / OVERVIEW",
		ChainID: uint64(h.chainID),
		Env:     h.envLabel(),
		Rail:    snap.rail,
		Cards:   snap.cards,
	}
	var html bytes.Buffer
	if err := h.web.renderPartial(&html, sseFrameTemplate, page); err != nil {
		h.logger.Debug("sse tick render failed", "err", err)
		return nil, err
	}
	var railHTML bytes.Buffer
	if err := h.web.renderPartial(&railHTML, railTemplate, page); err != nil {
		h.logger.Debug("sse rail render failed", "err", err)
		return nil, err
	}

	// The id: line carries the tick generation on BOTH frames: on the named
	// event so htmx.trigger sees {data, id}, and on the default frame so a
	// client that only swapped the HTML still reports its position when it
	// reconnects with Last-Event-ID.
	return &tickFrame{
		gen:  gen,
		tick: fmt.Sprintf("id: %d\nevent: tick\ndata: %s\n\n", gen, body),
		html: "id: " + strconv.FormatInt(gen, 10) + "\n" + dataFrame(html.String()),
		rail: "id: " + strconv.FormatInt(gen, 10) + "\n" + dataFrame(railHTML.String()),
	}, nil
}

// parseLastEventID decodes the reconnect resume header; anything absent or
// unparsable is 0, i.e. behind the current tick, so the client gets the
// current frame immediately.
func parseLastEventID(raw string) int64 {
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

// dataFrame wraps html in a single default SSE frame: one `data:` field per
// line, terminated by the empty line that ends the frame.
func dataFrame(html string) string {
	lines := strings.Split(strings.TrimSuffix(html, "\n"), "\n")
	var b strings.Builder
	b.Grow(len(html) + 7*len(lines))
	for _, line := range lines {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	return b.String()
}

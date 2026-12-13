package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"
)

// streamConn is the client side of an open SSE stream: the HTTP response, a
// frame reader over its body and the cancel that disconnects the handler.
type streamConn struct {
	resp   *http.Response
	cancel context.CancelFunc
	reader *bufio.Reader
}

// openStream issues GET /v1/stream against a running test server and returns
// as soon as the response headers arrive — a 200 stream or an error status;
// the caller inspects resp. lastEventID is sent verbatim when non-empty.
func openStream(t *testing.T, baseURL, lastEventID string) *streamConn {
	t.Helper()
	return openStreamURL(t, baseURL+"/v1/stream", lastEventID)
}

// openStreamURL is openStream for a stream URL that already carries its path
// and query ("/v1/stream?frame=rail").
func openStreamURL(t *testing.T, url, lastEventID string) *streamConn {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		t.Fatalf("new request: %v", err)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("connect %s: %v", url, err)
	}
	return &streamConn{resp: resp, cancel: cancel, reader: bufio.NewReader(resp.Body)}
}

// TestStreamRailFrame: ?frame=rail serves the status strip alone. The pod card
// joins the live zone for the rail only, so a tick must never hand it the
// overview's cards or registry islands.
func TestStreamRailFrame(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{
		Mode:         string(ModeRelease),
		SSEInterval:  time.Hour, // no ticks: the resume frame is enough
		SSEHeartbeat: time.Hour,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	c := openStreamURL(t, ts.URL+"/v1/stream?frame=rail", "")
	defer c.close()
	if c.resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", c.resp.StatusCode)
	}
	c.readFrame(t, 2*time.Second) // retry hint
	// A tick writes the named event first, then the HTML default frame.
	frame := c.readUntil(t, 2*time.Second, "HEAD:")
	for _, gone := range []string{"PODS CAPACITY", "registry-rows"} {
		if strings.Contains(frame, gone) {
			t.Fatalf("rail frame leaked %q: %s", gone, frame)
		}
	}
}

// close disconnects the client so the handler exits and frees its slot. It is
// safe to call more than once.
func (c *streamConn) close() {
	c.cancel()
	_ = c.resp.Body.Close()
}

// readFrameWithin waits up to timeout for one complete SSE frame (the text up
// to and including the blank line); ok=false means nothing arrived in time.
// After a timeout the connection must not be read again — the abandoned read
// goroutine still owns the buffered reader.
func (c *streamConn) readFrameWithin(timeout time.Duration) (string, bool) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var b strings.Builder
		for {
			line, err := c.reader.ReadString('\n')
			b.WriteString(line)
			if err != nil {
				done <- result{b.String(), err}
				return
			}
			if line == "\n" {
				done <- result{b.String(), nil}
				return
			}
		}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return r.text, false
		}
		return r.text, true
	case <-time.After(timeout):
		return "", false
	}
}

// readFrame reads one complete SSE frame and fails the test on a timeout or a
// closed stream — a live stream must keep delivering.
func (c *streamConn) readFrame(t *testing.T, timeout time.Duration) string {
	t.Helper()
	frame, ok := c.readFrameWithin(timeout)
	if !ok {
		t.Fatalf("no complete SSE frame within %s — the stream died or stalled", timeout)
	}
	return frame
}

// readUntil reads frames until one contains want (a tick, the heartbeat
// comment, …); a tick writes TWO frames (event + HTML), so callers that need
// a specific one must skip over the other. Fails the test when nothing
// matching arrives within timeout.
func (c *streamConn) readUntil(t *testing.T, timeout time.Duration, want string) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("no frame containing %q within %s", want, timeout)
		}
		frame := c.readFrame(t, remaining)
		if strings.Contains(frame, want) {
			return frame
		}
	}
}

// TestStreamConnectionCap covers the hard bound on concurrent streams: the
// over-limit client is rejected with the JSON error contract BEFORE the SSE
// headers are written (so it is a normal error, not a broken stream), and the
// slot is freed again when a client disconnects.
func TestStreamConnectionCap(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{
		Mode:              string(ModeRelease),
		SSEInterval:       time.Hour, // no ticks during the test
		SSEHeartbeat:      time.Hour, // and no heartbeats either
		SSEMaxConnections: 2,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	first := openStream(t, ts.URL, "")
	defer first.close()
	second := openStream(t, ts.URL, "")
	defer second.close()
	if first.resp.StatusCode != http.StatusOK || second.resp.StatusCode != http.StatusOK {
		t.Fatalf("first two streams: %d, %d — want 200, 200",
			first.resp.StatusCode, second.resp.StatusCode)
	}

	// Both slots are held (the cap is taken before the headers), so the third
	// client must get a plain JSON error, not a stream.
	third := openStream(t, ts.URL, "")
	defer third.close()
	if third.resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("third stream: status %d, want 503", third.resp.StatusCode)
	}
	if ct := third.resp.Header.Get("Content-Type"); ct != contentTypeJSON {
		t.Fatalf("third stream Content-Type = %q, want %q", ct, contentTypeJSON)
	}
	body, err := io.ReadAll(third.resp.Body)
	if err != nil {
		t.Fatalf("read rejection body: %v", err)
	}
	if !strings.Contains(string(body), `"code":"service_unavailable"`) {
		t.Fatalf("rejection body %q: missing the service_unavailable code", body)
	}
	if !strings.Contains(string(body), msgStreamLimit) {
		t.Fatalf("rejection body %q: missing message %q", body, msgStreamLimit)
	}

	// Closing the clients frees their slots: a later connect is admitted again.
	first.close()
	second.close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		retry := openStream(t, ts.URL, "")
		if retry.resp.StatusCode == http.StatusOK {
			retry.close()
			break
		}
		retry.close()
		if time.Now().After(deadline) {
			t.Fatal("the stream slot was not released after the clients disconnected")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestStreamSharesOneStoreReadPerTick reproduces the scaling defect: N
// clients used to trigger one combined store read per client per tick (3N DB
// queries per interval). The shared single-flight cache must serve every
// client of a window from ONE read — without it this would be
// clients * (resume + ticks) ≈ 32 reads instead of one per tick window.
func TestStreamSharesOneStoreReadPerTick(t *testing.T) {
	const clients = 4
	var reads atomic.Int64
	store := &mockStore{
		statusCounts: func(context.Context, int32) (models.StatusCounts, error) {
			reads.Add(1)
			return models.StatusCounts{}, nil
		},
	}
	const interval = 100 * time.Millisecond
	srv := newTestServer(store, nil, Config{
		Mode:         string(ModeRelease),
		SSEInterval:  interval,
		SSEHeartbeat: time.Hour, // keep the frames pure ticks
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	conns := make([]*streamConn, 0, clients)
	defer func() {
		for _, c := range conns {
			c.close()
		}
	}()
	for i := 0; i < clients; i++ {
		c := openStream(t, ts.URL, "")
		conns = append(conns, c)
		if c.resp.StatusCode != http.StatusOK {
			t.Fatalf("client %d: status %d, want 200", i, c.resp.StatusCode)
		}
	}
	// Every fresh client is "behind" (no Last-Event-ID), so it gets the
	// current frame immediately: the retry line, then the resumed tick.
	for i, c := range conns {
		if retry := c.readFrame(t, 2*time.Second); !strings.HasPrefix(retry, "retry:") {
			t.Fatalf("client %d: first frame = %q, want the retry hint", i, retry)
		}
		if resume := c.readFrame(t, 2*time.Second); !strings.Contains(resume, "event: tick") {
			t.Fatalf("client %d: second frame = %q, want the resumed tick", i, resume)
		}
	}

	// Let the stream tick for a few intervals without reading: the frames
	// queue up in the socket buffers.
	time.Sleep(700 * time.Millisecond)

	// One more tick per client proves the queued frames were delivered (the
	// reader may have to skip the HTML half of the last resume frame first).
	for i, c := range conns {
		if frame := c.readUntil(t, 2*time.Second, "event: tick"); !strings.Contains(frame, "id: ") {
			t.Fatalf("client %d: tick after ticking = %q, want an id", i, frame)
		}
	}

	// One read per built generation: the resume window plus the ~7 tick
	// windows of the sleep, with room for a couple of generations split by
	// connect/tick phase skew. The uncached cost is clients*(1+7) = 32.
	if got := reads.Load(); got > 16 {
		t.Fatalf("store read %d times for %d clients over ~8 tick windows, "+
			"want one read per window (≤16)", got, clients)
	}
	if got := reads.Load(); got < 3 {
		t.Fatalf("store read %d times, want at least one read per tick window", got)
	}
}

// TestStreamLastEventIDResume covers the resume contract: frames are full
// snapshots, so a client behind the current tick is caught up immediately
// (also on a fresh connect, where the absent header counts as behind), while
// a client already at the current tick waits for the next one.
func TestStreamLastEventIDResume(t *testing.T) {
	const interval = time.Hour // the tick never fires during the test
	srv := newTestServer(&mockStore{}, nil, Config{
		Mode:         string(ModeRelease),
		SSEInterval:  interval,
		SSEHeartbeat: time.Hour, // and no heartbeat pings either
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	t.Run("behind client is caught up immediately", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			header string
		}{
			{"fresh connect without header", ""},
			{"stale Last-Event-ID", "1"},
		} {
			c := openStream(t, ts.URL, tc.header)
			if retry := c.readFrame(t, 2*time.Second); !strings.HasPrefix(retry, "retry:") {
				t.Fatalf("%s: first frame = %q, want the retry hint", tc.name, retry)
			}
			frame := c.readFrame(t, 2*time.Second)
			if !strings.Contains(frame, "event: tick") || !strings.Contains(frame, "id: ") {
				t.Fatalf("%s: frame = %q, want the current tick with an id", tc.name, frame)
			}
			c.close()
		}
	})

	t.Run("client at the current tick waits", func(t *testing.T) {
		// The id is the wall-clock generation, so the client can compute the
		// current one itself; the 1h interval makes that boundary stable for
		// the whole test.
		current := time.Now().UnixNano() / int64(interval)
		c := openStream(t, ts.URL, strconv.FormatInt(current, 10))
		defer c.close()
		if retry := c.readFrame(t, 2*time.Second); !strings.HasPrefix(retry, "retry:") {
			t.Fatalf("first frame = %q, want the retry hint", retry)
		}
		// Nothing else may arrive before the next tick — an hour away.
		if frame, ok := c.readFrameWithin(400 * time.Millisecond); ok {
			t.Fatalf("client at the current tick got frame %q, want nothing until the next tick", frame)
		}
	})
}

// TestStreamHeartbeat covers the keep-alive comment frames: a `: ping` when
// the stream has nothing else to write (so proxies do not drop it), and none
// while ticks are flowing — that traffic already keeps the connection alive.
func TestStreamHeartbeat(t *testing.T) {
	t.Run("pings when idle", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{
			Mode:         string(ModeRelease),
			SSEInterval:  time.Hour, // no ticks at all
			SSEHeartbeat: 50 * time.Millisecond,
		})
		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()

		c := openStream(t, ts.URL, "")
		defer c.close()
		if c.resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", c.resp.StatusCode)
		}
		// The resume writes two frames (event + HTML) before the stream goes
		// idle; the next frame after those must be the heartbeat comment.
		if frame := c.readUntil(t, 2*time.Second, ": ping"); frame != ": ping\n\n" {
			t.Fatalf("idle frame = %q, want the heartbeat comment", frame)
		}
	})

	t.Run("no ping while ticks flow", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{
			Mode:         string(ModeRelease),
			SSEInterval:  10 * time.Millisecond,
			SSEHeartbeat: 300 * time.Millisecond,
		})
		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()

		c := openStream(t, ts.URL, "")
		defer c.close()
		c.readFrame(t, 2*time.Second) // retry hint

		deadline := time.Now().Add(time.Second)
		frames, pings := 0, 0
		for time.Now().Before(deadline) {
			frame := c.readFrame(t, 2*time.Second)
			frames++
			if strings.HasPrefix(frame, ": ping") {
				pings++
			}
		}
		if pings != 0 {
			t.Fatalf("%d heartbeat pings while ticks were flowing every 10ms", pings)
		}
		if frames < 10 {
			t.Fatalf("only %d frames in 1s of 10ms ticks, want the ticks to flow", frames)
		}
	})
}

// TestStreamSurvivesWriteTimeout proves the stream opts out of the
// server-wide WriteTimeout: the deadline armed when the request headers were
// read is cleared for the life of the stream, so frames keep flowing well
// past the timeout. Without that the stream would stall at ~150ms and these
// reads would fail long before the 600ms deadline below.
func TestStreamSurvivesWriteTimeout(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{
		Mode:         string(ModeRelease),
		SSEInterval:  20 * time.Millisecond,
		SSEHeartbeat: time.Hour,
	})
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.Config.WriteTimeout = 150 * time.Millisecond
	ts.Start()
	defer ts.Close()

	c := openStream(t, ts.URL, "")
	defer c.close()
	if c.resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", c.resp.StatusCode)
	}
	c.readFrame(t, 2*time.Second) // retry hint

	deadline := time.Now().Add(600 * time.Millisecond) // 4x the WriteTimeout
	frames := 0
	for time.Now().Before(deadline) {
		c.readFrame(t, 2*time.Second)
		frames++
	}
	if frames < 5 {
		t.Fatalf("only %d frames in 600ms, want a stream outliving the 150ms WriteTimeout", frames)
	}
}

// TestStreamPerIPCap covers the per-client share of the stream budget: one
// address must not be able to take sse_max_connections entirely. The cap is
// checked before the global slots, the rejection is a normal JSON error (and
// the stream response itself stays no-cache), and the slot frees on
// disconnect. A second IP is unaffected — exercised directly on ipSlots,
// because the httptest client is always 127.0.0.1.
func TestStreamPerIPCap(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{
		Mode:                   string(ModeRelease),
		SSEInterval:            time.Hour, // no ticks during the test
		SSEHeartbeat:           time.Hour, // and no heartbeats either
		SSEMaxConnections:      8,
		SSEMaxConnectionsPerIP: 1,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	first := openStream(t, ts.URL, "")
	defer first.close()
	if first.resp.StatusCode != http.StatusOK {
		t.Fatalf("first stream: status %d, want 200", first.resp.StatusCode)
	}
	if cc := first.resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("stream Cache-Control = %q, want the handler's no-cache (never cached)", cc)
	}

	second := openStream(t, ts.URL, "")
	defer second.close()
	if second.resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("second stream from the same IP: status %d, want 503", second.resp.StatusCode)
	}
	body, err := io.ReadAll(second.resp.Body)
	if err != nil {
		t.Fatalf("read rejection body: %v", err)
	}
	if !strings.Contains(string(body), msgStreamIPLimit) {
		t.Fatalf("rejection body %q: missing the per-IP message", body)
	}

	// A disconnect frees the per-IP slot: the next connect is admitted again.
	first.close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		retry := openStream(t, ts.URL, "")
		if retry.resp.StatusCode == http.StatusOK {
			retry.close()
			break
		}
		retry.close()
		if time.Now().After(deadline) {
			t.Fatal("the per-IP stream slot was not released after the disconnect")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestIPSlotsCountPerAddress pins the counter behind the cap: the limit is
// per address (one IP's exhaustion does not block another), and entries are
// dropped at zero so the map tracks exactly the open streams.
func TestIPSlotsCountPerAddress(t *testing.T) {
	s := newIPSlots(2)

	if !s.take("198.51.100.1") || !s.take("198.51.100.1") {
		t.Fatal("the first two streams of an IP must fit the cap of 2")
	}
	if s.take("198.51.100.1") {
		t.Fatal("the third stream of the same IP must be denied")
	}
	if !s.take("198.51.100.2") {
		t.Fatal("another IP must keep its own budget")
	}

	s.release("198.51.100.1")
	if !s.take("198.51.100.1") {
		t.Fatal("a release must give the IP its slot back")
	}

	// Drain everything: no entry may survive its last stream.
	s.release("198.51.100.1")
	s.release("198.51.100.1")
	s.release("198.51.100.2")
	if len(s.counts) != 0 {
		t.Fatalf("counts = %v, want empty after draining", s.counts)
	}
}

// TestTickCacheSingleFlight pins the sharing mechanism directly: many
// concurrent callers of one generation trigger ONE build and all receive the
// same frame; a build failure is shared by the whole generation too.
func TestTickCacheSingleFlight(t *testing.T) {
	t.Run("one build for many callers", func(t *testing.T) {
		const callers = 16
		cache := newTickCache()
		var builds atomic.Int64
		build := func(_ context.Context, gen int64) (*tickFrame, error) {
			builds.Add(1)
			time.Sleep(30 * time.Millisecond) // hold the build so callers pile up
			return &tickFrame{gen: gen, tick: "tick", html: "html"}, nil
		}

		var wg sync.WaitGroup
		frames := make([]*tickFrame, callers)
		errs := make([]error, callers)
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				frames[i], errs[i] = cache.frameFor(context.Background(), 7, build)
			}(i)
		}
		wg.Wait()

		for i := 0; i < callers; i++ {
			if errs[i] != nil {
				t.Fatalf("caller %d: %v", i, errs[i])
			}
			if frames[i] != frames[0] {
				t.Fatalf("caller %d received a different frame — the bytes are not shared", i)
			}
		}
		if got := builds.Load(); got != 1 {
			t.Fatalf("build ran %d times for %d callers, want 1", got, callers)
		}
	})

	t.Run("a failed build is shared by the generation", func(t *testing.T) {
		cache := newTickCache()
		var builds atomic.Int64
		wantErr := errors.New("store down")
		build := func(_ context.Context, gen int64) (*tickFrame, error) {
			builds.Add(1)
			return nil, wantErr
		}

		for i := 0; i < 3; i++ {
			if _, err := cache.frameFor(context.Background(), 1, build); !errors.Is(err, wantErr) {
				t.Fatalf("call %d: err = %v, want %v", i, err, wantErr)
			}
		}
		if got := builds.Load(); got != 1 {
			t.Fatalf("build ran %d times for one failed generation, want 1", got)
		}
	})
}

package api

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// csp is the Content-Security-Policy of every response. Everything the pages
// load is same-origin (views/ templates, /static assets, the /v1/stream SSE
// endpoint), so scripts stay strictly first-party. Styles get 'unsafe-inline'
// because htmx writes style attributes at runtime; there is no inline <script>
// anywhere in views/ or static/ (checked), so script-src needs no relaxation.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self' data:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'"

// recoverPanic is the outermost middleware: a panic anywhere below becomes a
// 500 JSON error; the panic value goes to the log, never to the client.
func (s *Server) recoverPanic(c *gin.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			s.logger.Error("panic recovered",
				"method", c.Request.Method, "path", c.Request.URL.Path, "panic", rec)
			// A panic after the first byte (SSE stream, half-written body)
			// cannot be turned into a 500 anymore — writing one would append a
			// JSON blob to the response, so log only.
			if !c.Writer.Written() {
				writeError(c, http.StatusInternalServerError, msgInternal)
			}
			// Abort so the outer Next loop stops here regardless of where the
			// panic unwound to — no handler runs after the 500.
			c.Abort()
		}
	}()
	c.Next()
}

// reqStats counts request outcomes without a log line per flood request:
// logRequest records every response here and samples the per-request lines by
// status class, ListenAndServe reports the aggregate once a minute. rejected
// counts the load-shed decisions (429 rate limit, 503 concurrency cap) — the
// number GET /v1/health exposes in X-Rejected-Requests.
type reqStats struct {
	total    atomic.Int64
	ok2xx    atomic.Int64
	err4xx   atomic.Int64
	err5xx   atomic.Int64
	rejected atomic.Int64
}

func (st *reqStats) record(status int) {
	st.total.Add(1)
	switch {
	case status >= 500:
		st.err5xx.Add(1)
	case status >= 400:
		st.err4xx.Add(1)
	case status < 300:
		st.ok2xx.Add(1)
	}
}

// logRequest logs the completed request: method, path, status, duration and
// remote address — the fields that correlate a response with its handler
// line in the log. Info is reserved for 2xx/5xx: a 404/429 probe flood would
// otherwise write one line per request and fill the disk. Everything else is
// logged at Debug (same fields, still correlated) and the per-minute
// aggregate in ListenAndServe keeps the volume visible at Info.
// gin's ResponseWriter tracks the status (200 default), replacing the old
// statusRecorder wrapper.
func (s *Server) logRequest(c *gin.Context) {
	start := time.Now()
	c.Next()
	status := c.Writer.Status()
	s.stats.record(status)
	level := slog.LevelDebug
	if status < 300 || status >= 500 {
		level = slog.LevelInfo
	}
	s.logger.Log(c.Request.Context(), level, "request",
		"method", c.Request.Method,
		"path", c.Request.URL.Path,
		"status", status,
		"duration_ms", time.Since(start).Milliseconds(),
		"remote", c.Request.RemoteAddr,
	)
}

// securityHeaders hardens every response: no MIME sniffing, no framing by
// third-party origins, no referrer leakage beyond the origin and a CSP that
// keeps scripts first-party. HSTS is release-only — a dev server on plain HTTP
// must not pin the host to TLS.
func (s *Server) securityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
	h.Set("Content-Security-Policy", csp)
	if s.cfg.Mode == "release" {
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	c.Next()
}

// cors echoes allowed origins and advertises GET/OPTIONS; OPTIONS preflights
// are answered with 204 and never reach the routes or the rate limiter. When
// the Origin is missing or not allowed, no CORS headers are set, so the browser
// blocks the response.
func (s *Server) cors(c *gin.Context) {
	// The response depends on Origin, so say so — otherwise a shared cache may
	// serve one origin's CORS-enabled response to another.
	c.Header("Vary", "Origin")

	origin := c.GetHeader("Origin")
	if s.originAllowed(origin) {
		allow := origin
		if s.corsWildcard() {
			allow = "*"
		}
		c.Header("Access-Control-Allow-Origin", allow)
		c.Header("Access-Control-Allow-Methods", "GET, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type")
		c.Header("Access-Control-Max-Age", "86400")
	}
	if c.Request.Method == http.MethodOptions {
		// Content-Type per the contract, even though 204 has no body.
		c.Header("Content-Type", contentTypeJSON)
		c.Status(http.StatusNoContent)
		// Abort: a bare return would let the outer Next loop keep walking into
		// the rate limiter and the NoRoute 404 handler.
		c.Abort()
		return
	}
	c.Next()
}

// originAllowed reports whether the Origin may be echoed: a "*" entry in
// CORSOrigins allows any non-empty origin, otherwise the origin must be
// listed explicitly.
func (s *Server) originAllowed(origin string) bool {
	if origin == "" {
		return false
	}
	for _, o := range s.cfg.CORSOrigins {
		if o == "*" || o == origin {
			return true
		}
	}
	return false
}

// corsWildcard reports whether CORSOrigins contains the "*" wildcard.
func (s *Server) corsWildcard() bool {
	for _, o := range s.cfg.CORSOrigins {
		if o == "*" {
			return true
		}
	}
	return false
}

// allowedMethods is the entire HTTP surface of the site; the Allow header of
// every 405 is built from it.
const allowedMethods = "GET, HEAD, OPTIONS"

// methodGuard answers 405 to everything outside the GET-only surface. It is
// a deliberate gate, not a formality: today no mutating route exists, and
// adding one must be an explicit decision here — otherwise it would silently
// fall through to NoRoute's 404, hiding both the route and the CSRF
// requirements (csrfGuard) that come with it. OPTIONS never reaches this
// point: cors answers preflights with 204 and aborts earlier.
func (s *Server) methodGuard(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		c.Next()
		return
	}
	c.Header("Allow", allowedMethods)
	writeError(c, http.StatusMethodNotAllowed, msgMethodNotAllowed)
	c.Abort()
}

// Cache policies for the public, read-only surface. Assets are rebuilt but
// not fingerprinted, so they get a moderate TTL; /v1 JSON rides the indexer's
// ~6s write cadence; HTML pages are re-rendered constantly and kept only
// seconds (the SSE stream, not the page, is the freshness mechanism). A
// shared cache (nginx proxy_cache, CDN) may hold these — that is the point:
// it sheds database load instead of forwarding every probe.
const (
	cacheStatic  = "public, max-age=600, stale-while-revalidate=86400"
	cacheAPI     = "public, max-age=10, stale-while-revalidate=30"
	cachePage    = "public, max-age=5, stale-while-revalidate=30"
	cacheNoStore = "no-store"
)

// cacheWriter hands the Cache-Control decision to the moment the status is
// written. A middleware running AFTER the handler would be too late:
// net/http ignores header mutations once WriteHeader flushed the response
// (gin only defers that flush to the first body byte — which the handler
// itself writes, and httptest's live header map would happily hide the
// mistake). So the wrapper fires the policy exactly once, before every path
// that can flush: WriteHeader (gin's c.Status, which only records),
// WriteHeaderNow, Write, WriteString and Flush.
type cacheWriter struct {
	gin.ResponseWriter
	fired   bool
	onWrite func(status int)
}

func (w *cacheWriter) fire(status int) {
	if w.fired {
		return
	}
	w.fired = true
	if status == 0 {
		status = http.StatusOK // gin defaults the status at flush time
	}
	w.onWrite(status)
}

func (w *cacheWriter) WriteHeader(code int) {
	w.fire(code)
	w.ResponseWriter.WriteHeader(code)
}

func (w *cacheWriter) WriteHeaderNow() {
	w.fire(w.Status())
	w.ResponseWriter.WriteHeaderNow()
}

func (w *cacheWriter) Write(data []byte) (int, error) {
	w.fire(w.Status())
	return w.ResponseWriter.Write(data)
}

func (w *cacheWriter) WriteString(s string) (int, error) {
	w.fire(w.Status())
	return w.ResponseWriter.WriteString(s)
}

func (w *cacheWriter) Flush() {
	w.fire(w.Status())
	w.ResponseWriter.Flush()
}

// Unwrap keeps http.ResponseController working through the wrapper — the SSE
// handler arms write deadlines on c.Writer (sse.go).
func (w *cacheWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// cacheControl installs the Cache-Control policy writer and lets the chain
// run. What is cacheable depends on the outcome: only 200s are shared,
// anything stamped with Set-Cookie becomes per-client (no-store — a shared
// cache must never replay one visitor's session), errors are never stored,
// and a header the handler already set (the SSE stream says no-cache) is
// kept as-is. Note for when the site gains auth: a logged-in page that does
// NOT stamp a cookie on that response would still look public here —
// authenticated HTML must switch to `private` explicitly.
func (s *Server) cacheControl(c *gin.Context) {
	path := c.Request.URL.Path
	h := c.Writer.Header() // the live map: outer middlewares share it
	w := &cacheWriter{ResponseWriter: c.Writer}
	w.onWrite = func(status int) {
		switch {
		case h.Get("Cache-Control") != "":
			// The handler already decided (SSE: no-cache) — never override it.
		case h.Get("Set-Cookie") != "":
			h.Set("Cache-Control", cacheNoStore)
		case status == http.StatusOK:
			switch {
			case strings.HasPrefix(path, "/static/"):
				h.Set("Cache-Control", cacheStatic)
			case strings.HasPrefix(path, "/v1/"):
				h.Set("Cache-Control", cacheAPI)
			default:
				h.Set("Cache-Control", cachePage)
			}
		case status == http.StatusNotModified:
			// Revalidation answer for a copy the client already holds.
		default:
			h.Set("Cache-Control", cacheNoStore)
		}
	}
	c.Writer = w
	c.Next()
	if !w.fired {
		// Nothing wrote a byte and no status was declared: net/http flushes
		// the still-mutable header map when the handler returns, so the
		// policy can be applied right here.
		w.fire(c.Writer.Status())
	}
}

// concurrencyLimit bounds the number of requests in flight at once: a
// semaphore of MaxConcurrent slots, taken before the handler runs and freed
// when it returns. Over-cap gets an immediate 503 with the JSON error
// contract — under a flood the alternative is unbounded handler goroutines
// and database queries until the box falls over. The rejection is counted
// for /v1/health.
func (s *Server) concurrencyLimit(c *gin.Context) {
	select {
	case s.semaphore <- struct{}{}:
		defer func() { <-s.semaphore }()
	default:
		s.stats.rejected.Add(1)
		writeError(c, http.StatusServiceUnavailable, msgServerBusy)
		c.Abort()
		return
	}
	c.Next()
}

// retryAfterSeconds is the whole seconds a denied client should wait before
// retrying: one token at the configured refill rate, rounded up, never 0.
func retryAfterSeconds(rps float64) int {
	if rps <= 0 {
		return 1
	}
	if secs := math.Ceil(1 / rps); secs >= 1 {
		return int(secs)
	}
	return 1
}

// rateLimit enforces the per-IP token bucket — one bucket per client address
// (see ratelimit.go), not one for the whole server. A denied request gets 429
// with the standard error body (code "rate_limited") and a Retry-After hint
// so well-behaved clients back off instead of hammering. The middleware is a
// no-op when Config.RateLimitRPS <= 0 (s.limiters == nil).
func (s *Server) rateLimit(c *gin.Context) {
	if s.limiters == nil {
		c.Next()
		return
	}
	if !s.limiters.allow(c.ClientIP()) {
		s.stats.rejected.Add(1)
		c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(s.cfg.RateLimitRPS)))
		writeError(c, http.StatusTooManyRequests, msgRateLimited)
		// Abort stops the chain so the route handler never appends a second body.
		c.Abort()
		return
	}
	c.Next()
}

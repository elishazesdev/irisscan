package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/gin-gonic/gin"
)

func TestCORS(t *testing.T) {
	const allowed = "https://app.example"

	t.Run("allowed origin is echoed", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{CORSOrigins: []string{allowed}})
		req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
		req.Header.Set("Origin", allowed)
		rec := doReq(srv, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		h := rec.Header()
		if got := h.Get("Access-Control-Allow-Origin"); got != allowed {
			t.Fatalf("Allow-Origin = %q, want %q", got, allowed)
		}
		if got := h.Get("Access-Control-Allow-Methods"); got != "GET, OPTIONS" {
			t.Fatalf("Allow-Methods = %q, want %q", got, "GET, OPTIONS")
		}
		if got := h.Get("Access-Control-Allow-Headers"); got != "Content-Type" {
			t.Fatalf("Allow-Headers = %q, want %q", got, "Content-Type")
		}
		if got := h.Get("Access-Control-Max-Age"); got != "86400" {
			t.Fatalf("Max-Age = %q, want 86400", got)
		}
	})

	t.Run("disallowed origin gets no CORS headers", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{CORSOrigins: []string{allowed}})
		req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
		req.Header.Set("Origin", "https://evil.example")
		rec := doReq(srv, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("Allow-Origin = %q, want empty", got)
		}
	})

	t.Run("wildcard allows any origin", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{CORSOrigins: []string{"*"}})
		req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
		req.Header.Set("Origin", "https://anywhere.example")
		rec := doReq(srv, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("Allow-Origin = %q, want *", got)
		}
	})

	t.Run("preflight OPTIONS answers 204", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{CORSOrigins: []string{allowed}})
		req := httptest.NewRequest(http.MethodOptions, "/v1/status", nil)
		req.Header.Set("Origin", allowed)
		rec := doReq(srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("body = %q, want empty", rec.Body.String())
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != allowed {
			t.Fatalf("Allow-Origin = %q, want %q", got, allowed)
		}
		if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, OPTIONS" {
			t.Fatalf("Allow-Methods = %q, want %q", got, "GET, OPTIONS")
		}
	})

	// An empty cors_origins is the production default: the same-origin site
	// needs no CORS headers at all, and none may be emitted — no wildcard is
	// ever assumed.
	t.Run("empty config emits no CORS headers", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{CORSOrigins: []string{}})
		for _, tc := range []struct {
			name   string
			method string
		}{
			{"cross-origin GET", http.MethodGet},
			{"cross-origin preflight", http.MethodOptions},
		} {
			req := httptest.NewRequest(tc.method, "/v1/status", nil)
			req.Header.Set("Origin", allowed)
			rec := doReq(srv, req)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("%s: Allow-Origin = %q, want empty", tc.name, got)
			}
			if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "" {
				t.Fatalf("%s: Allow-Methods = %q, want empty", tc.name, got)
			}
		}
	})
}

func TestRateLimit(t *testing.T) {
	// Burst 2 at 1 rps: two immediate requests pass, the third is denied
	// before the bucket can refill.
	srv := newTestServer(&mockStore{}, nil, Config{
		RateLimitRPS:   1,
		RateLimitBurst: 2,
	})

	for i := 0; i < 2; i++ {
		rec := do(srv, "/v1/status")
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i+1, rec.Code)
		}
	}
	e := assertError(t, do(srv, "/v1/status"), http.StatusTooManyRequests, codeRateLimited)
	if e.Message != msgRateLimited {
		t.Fatalf("message = %q, want %q", e.Message, msgRateLimited)
	}
}

func TestRateLimitRetryAfter(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{
		RateLimitRPS:   0.5, // one token per 2s
		RateLimitBurst: 1,
	})
	if rec := do(srv, "/v1/status"); rec.Code != http.StatusOK {
		t.Fatalf("first request: status = %d, want 200", rec.Code)
	}
	rec := do(srv, "/v1/status")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request: status = %d, want 429", rec.Code)
	}
	ra := rec.Header().Get("Retry-After")
	if ra == "" {
		t.Fatal("429 has no Retry-After header")
	}
	secs, err := strconv.Atoi(ra)
	if err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want whole seconds >= 1", ra)
	}
	if secs != 2 {
		t.Fatalf("Retry-After = %s, want 2 (one token every 1/0.5s)", ra)
	}
}

func TestRateLimitDisabled(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	for i := 0; i < 5; i++ {
		rec := do(srv, "/v1/status")
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200 (limiter disabled)", i+1, rec.Code)
		}
	}
}

func TestRateLimitIsPerIP(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{RateLimitRPS: 1, RateLimitBurst: 1})

	from := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
		req.RemoteAddr = ip + ":443"
		return doReq(srv, req)
	}

	if rec := from("198.51.100.1"); rec.Code != http.StatusOK {
		t.Fatalf("first IP: status = %d, want 200", rec.Code)
	}
	if rec := from("198.51.100.1"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("first IP, second request: status = %d, want 429", rec.Code)
	}
	if rec := from("198.51.100.2"); rec.Code != http.StatusOK {
		t.Fatalf("second IP: status = %d, want 200 (own bucket)", rec.Code)
	}
}

func TestPanicRecovery(t *testing.T) {
	store := &mockStore{
		statusCounts: func(context.Context, int32) (models.StatusCounts, error) {
			panic("secret detail")
		},
	}
	srv := newTestServer(store, nil, Config{})

	e := assertError(t, do(srv, "/v1/status"), http.StatusInternalServerError, codeInternal)
	if e.Message != msgInternal {
		t.Fatalf("message = %q, want fixed %q", e.Message, msgInternal)
	}
	if strings.Contains(e.Message, "secret") {
		t.Fatalf("panic value leaked to the client: %q", e.Message)
	}
}

func TestNonGETMethod(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	rec := doReq(srv, httptest.NewRequest(http.MethodPost, "/v1/status", nil))
	// The API is GET-only: anything else is an explicit 405 from methodGuard
	// (with Allow), not a silent fall-through to the JSON 404.
	assertError(t, rec, http.StatusMethodNotAllowed, codeMethodNotAllowed)
	if got := rec.Header().Get("Allow"); got != "GET, HEAD, OPTIONS" {
		t.Fatalf("Allow = %q, want %q", got, "GET, HEAD, OPTIONS")
	}
}

func TestMethodGuard(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	for _, method := range []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		t.Run(method, func(t *testing.T) {
			rec := doReq(srv, httptest.NewRequest(method, "/v1/status", nil))
			e := assertError(t, rec, http.StatusMethodNotAllowed, codeMethodNotAllowed)
			if e.Message != msgMethodNotAllowed {
				t.Fatalf("message = %q, want %q", e.Message, msgMethodNotAllowed)
			}
			if got := rec.Header().Get("Allow"); got != "GET, HEAD, OPTIONS" {
				t.Fatalf("Allow = %q, want %q", got, "GET, HEAD, OPTIONS")
			}
			// The rejection must not be cacheable.
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
		})
	}

	// GET is untouched by the gate.
	if rec := do(srv, "/v1/status"); rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	h := do(srv, "/v1/status").Header()
	for name, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "SAMEORIGIN",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	} {
		if got := h.Get(name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	csp := h.Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "frame-ancestors 'self'", "object-src 'none'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP is missing %q: %q", want, csp)
		}
	}
	if got := h.Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("HSTS outside release = %q, want empty", got)
	}

	prod := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
	if got := do(prod, "/v1/status").Header().Get("Strict-Transport-Security"); got == "" {
		t.Fatal("HSTS missing in release mode")
	}
}

func TestSessionStoreValidation(t *testing.T) {
	if _, err := setupSessionStore(ModeRelease, ""); err == nil {
		t.Fatal("release with an empty secret_key must fail")
	}
	if _, err := setupSessionStore(ModeRelease, "short"); err == nil {
		t.Fatal("release with a trivial secret_key must fail")
	}
	// Release demands the full 32 bytes: the cookie is only HMAC-signed.
	if _, err := setupSessionStore(ModeRelease, strings.Repeat("k", 31)); err == nil {
		t.Fatal("release with a 31-byte secret_key must fail")
	}
	if _, err := setupSessionStore(ModeRelease, strings.Repeat("k", 32)); err != nil {
		t.Fatalf("release with a 32-byte secret_key: %v", err)
	}
	if _, err := setupSessionStore(ModeDebug, "short"); err != nil {
		t.Fatalf("debug accepts a short secret_key: %v", err)
	}
	if _, err := setupSessionStore(ModeTest, "test-secret-key-0123456789"); err != nil {
		t.Fatalf("test store: %v", err)
	}
}

func TestTrustedProxies(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	req := httptest.NewRequest(http.MethodGet, "/v1/__ip", nil)
	req.RemoteAddr = "203.0.113.9:51000"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	req.Header.Set("X-Real-IP", "1.2.3.4")

	var gotIP string
	srv.engine.GET("/v1/__ip", func(c *gin.Context) {
		gotIP = c.ClientIP()
		c.Status(http.StatusOK)
	})
	doReq(srv, req)
	if gotIP != "203.0.113.9" {
		t.Fatalf("ClientIP = %q, want the peer address 203.0.113.9", gotIP)
	}
}

func clientIPVia(t *testing.T, cfg Config, mutate func(*http.Request)) string {
	t.Helper()
	srv := newTestServer(&mockStore{}, nil, cfg)
	var got string
	srv.engine.GET("/v1/__ip", func(c *gin.Context) {
		got = c.ClientIP()
		c.Status(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/__ip", nil)
	req.RemoteAddr = "203.0.113.9:51000"
	if mutate != nil {
		mutate(req)
	}
	doReq(srv, req)
	return got
}

func TestTrustedProxiesConfigured(t *testing.T) {
	xff := func(req *http.Request) { req.Header.Set("X-Forwarded-For", "198.51.100.7") }

	t.Run("declared proxy is trusted", func(t *testing.T) {
		got := clientIPVia(t, Config{TrustedProxies: []string{"203.0.113.9"}}, xff)
		if got != "198.51.100.7" {
			t.Fatalf("ClientIP = %q, want the forwarded 198.51.100.7", got)
		}
	})

	t.Run("untrusted peer cannot forge the header", func(t *testing.T) {
		cfg := Config{TrustedProxies: []string{"192.0.2.1"}} // not our peer
		if got := clientIPVia(t, cfg, xff); got != "203.0.113.9" {
			t.Fatalf("ClientIP = %q, want the peer address", got)
		}
	})

	t.Run("invalid entry falls back to trusting nobody", func(t *testing.T) {
		cfg := Config{TrustedProxies: []string{"definitely-not-a-cidr"}}
		if got := clientIPVia(t, cfg, xff); got != "203.0.113.9" {
			t.Fatalf("ClientIP = %q, want the peer address after the fallback", got)
		}
	})

	t.Run("trusted_platform header is honored when configured", func(t *testing.T) {
		cfg := Config{TrustedPlatform: gin.PlatformCloudflare}
		got := clientIPVia(t, cfg, func(req *http.Request) {
			req.Header.Set("CF-Connecting-IP", "198.51.100.42")
		})
		if got != "198.51.100.42" {
			t.Fatalf("ClientIP = %q, want the platform header 198.51.100.42", got)
		}
	})
}

func TestHTTPServerHardening(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{
		Address:      "127.0.0.1:8080",
		ReadTimeout:  7 * time.Second,
		WriteTimeout: 9 * time.Second,
		IdleTimeout:  11 * time.Second,
	})
	h := srv.httpServer()
	if h.ReadHeaderTimeout != 5*time.Second {
		t.Fatalf("ReadHeaderTimeout = %s, want 5s", h.ReadHeaderTimeout)
	}
	if h.MaxHeaderBytes != 16<<10 {
		t.Fatalf("MaxHeaderBytes = %d, want 16KiB", h.MaxHeaderBytes)
	}
	if h.ReadTimeout != 7*time.Second || h.WriteTimeout != 9*time.Second || h.IdleTimeout != 11*time.Second {
		t.Fatalf("timeouts = %s/%s/%s, want 7s/9s/11s",
			h.ReadTimeout, h.WriteTimeout, h.IdleTimeout)
	}
	if h.Handler == nil || h.Addr != "127.0.0.1:8080" {
		t.Fatalf("handler/addr not wired: %v %q", h.Handler, h.Addr)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	store := &mockStore{
		statusCounts: func(context.Context, int32) (models.StatusCounts, error) {
			once.Do(func() { close(started) })
			<-release
			return models.StatusCounts{}, nil
		},
	}
	srv := newTestServer(store, nil, Config{MaxConcurrent: 1})

	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- do(srv, "/v1/status") }()
	<-started // the only slot is now held by the in-flight request

	over := do(srv, "/v1/status")
	e := assertError(t, over, http.StatusServiceUnavailable, codeUnavailable)
	if e.Message != msgServerBusy {
		t.Fatalf("message = %q, want %q", e.Message, msgServerBusy)
	}

	close(release)
	if rec := <-first; rec.Code != http.StatusOK {
		t.Fatalf("held request: status = %d, want 200", rec.Code)
	}

	h := do(srv, "/v1/health")
	if h.Code != http.StatusOK {
		t.Fatalf("health: status = %d, want 200", h.Code)
	}
	if got := h.Header().Get(headerRejectedRequests); got != "1" {
		t.Fatalf("%s = %q, want 1 (the 503 above)", headerRejectedRequests, got)
	}
}

func TestProxyMisconfigurationWarns(t *testing.T) {
	newCaptured := func(cfg Config) *logCapture {
		cap := &logCapture{}
		cfg.ServerName = "irisscan-test"
		cfg.Mode = string(ModeRelease)
		cfg.SecretKey = "test-secret-key-0123456789-0123456789"
		if cfg.RateLimitRPS == 0 {
			cfg.RateLimitRPS, cfg.RateLimitBurst = 10, 20
		}
		New(&mockStore{}, nil, cfg, 1, slog.New(cap))
		return cap
	}
	const proxyWarn = "api: reverse proxy in front is not in trusted_proxies — all clients share one rate-limit bucket"

	cap := newCaptured(Config{Address: "127.0.0.1:8080"})
	if cap.count(slog.LevelWarn, proxyWarn) != 1 {
		t.Fatalf("loopback release bind without trusted_proxies: %d warnings, want 1", cap.count(slog.LevelWarn, proxyWarn))
	}

	cap = newCaptured(Config{Address: "127.0.0.1:8080", TrustedProxies: []string{"127.0.0.1/32"}})
	if got := cap.count(slog.LevelWarn, proxyWarn); got != 0 {
		t.Fatalf("declared proxy: %d warnings, want 0", got)
	}

	// A wildcard bind is direct exposure, not a local-proxy topology.
	cap = newCaptured(Config{Address: "0.0.0.0:8080"})
	if got := cap.count(slog.LevelWarn, proxyWarn); got != 0 {
		t.Fatalf("wildcard bind: %d warnings, want 0", got)
	}
}

type logCapture struct {
	mu      sync.Mutex
	records []logRecord
}

type logRecord struct {
	level slog.Level
	msg   string
}

func (h *logCapture) Enabled(context.Context, slog.Level) bool { return true }

func (h *logCapture) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, logRecord{level: r.Level, msg: r.Message})
	return nil
}

func (h *logCapture) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *logCapture) WithGroup(string) slog.Handler      { return h }

func (h *logCapture) count(level slog.Level, msg string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.records {
		if r.level == level && r.msg == msg {
			n++
		}
	}
	return n
}

func TestRequestLogSampling(t *testing.T) {
	cap := &logCapture{}
	srv := New(&mockStore{}, nil, Config{
		ServerName:     "irisscan-test",
		Mode:           string(ModeTest),
		SecretKey:      "test-secret-key-0123456789-0123456789",
		RateLimitRPS:   0.01, // effectively no refill during the test
		RateLimitBurst: 2,
	}, 1, slog.New(cap))

	if rec := do(srv, "/v1/status"); rec.Code != http.StatusOK {
		t.Fatalf("request 1: status = %d, want 200", rec.Code)
	}
	if rec := do(srv, "/v1/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("request 2: status = %d, want 404", rec.Code)
	}
	if rec := do(srv, "/v1/status"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request 3: status = %d, want 429 (burst of 2 spent)", rec.Code)
	}

	if got := cap.count(slog.LevelInfo, "request"); got != 1 {
		t.Fatalf("Info-level request lines = %d, want 1 (only the 200)", got)
	}
	if got := cap.count(slog.LevelDebug, "request"); got < 2 {
		t.Fatalf("Debug-level request lines = %d, want >= 2 (the 404 and the 429)", got)
	}
}

func TestCacheControl(t *testing.T) {
	t.Run("JSON API is publicly cacheable", func(t *testing.T) {
		rec := do(newTestServer(&mockStore{}, nil, Config{}), "/v1/status")
		cc := rec.Header().Get("Cache-Control")
		if !strings.Contains(cc, "public") || !strings.Contains(cc, "max-age=10") {
			t.Fatalf("Cache-Control = %q, want public with max-age=10", cc)
		}
	})

	t.Run("static assets get the longest TTL", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
		rec := do(srv, "/static/app.css")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (embedded FS); body: %s", rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age=600") {
			t.Fatalf("Cache-Control = %q, want max-age=600", cc)
		}
	})

	t.Run("HTML pages get a short TTL", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
		rec := do(srv, "/")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "public") || !strings.Contains(cc, "max-age=5") {
			t.Fatalf("Cache-Control = %q, want public with max-age=5", cc)
		}
	})

	t.Run("errors are never stored", func(t *testing.T) {
		rec := do(newTestServer(&mockStore{}, nil, Config{}), "/no-such-page")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", cc)
		}
	})

	t.Run("policy reaches the wire", func(t *testing.T) {
		// The recorder's header map is live even after WriteHeader, which
		// would hide a policy applied too late — a real server would drop it.
		srv := newTestServer(&mockStore{}, nil, Config{})
		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()
		resp, err := http.Get(ts.URL + "/v1/status")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "max-age=10") {
			t.Fatalf("Cache-Control on the wire = %q, want max-age=10", cc)
		}
		if etag := resp.Header.Get("ETag"); !strings.HasPrefix(etag, `"`) {
			t.Fatalf("ETag on the wire = %q, want a quoted validator", etag)
		}
	})

	t.Run("Set-Cookie downgrades to no-store", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{})
		srv.engine.GET("/v1/__stamp", func(c *gin.Context) {
			c.Header("Set-Cookie", "probe=1")
			c.Status(http.StatusOK)
		})
		rec := doReq(srv, httptest.NewRequest(http.MethodGet, "/v1/__stamp", nil))
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store for a Set-Cookie response", cc)
		}
	})
}

func TestETagConditionalGet(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})

	first := do(srv, "/v1/pods")
	if first.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", first.Code)
	}
	etag := first.Header().Get("ETag")
	if len(etag) < 3 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Fatalf("ETag = %q, want a quoted strong validator", etag)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/pods", nil)
	req.Header.Set("If-None-Match", etag)
	second := doReq(srv, req)
	if second.Code != http.StatusNotModified {
		t.Fatalf("conditional status = %d, want 304; body: %s", second.Code, second.Body.String())
	}
	if second.Body.Len() != 0 {
		t.Fatalf("304 body = %q, want empty", second.Body.String())
	}
}

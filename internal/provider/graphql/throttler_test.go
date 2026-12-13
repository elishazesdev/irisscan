package graphql

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewThrottledClient_Defaults(t *testing.T) {
	// non-positive arguments must fall back to the built-in defaults.
	cl := newThrottledClient(0, -1, -1)

	lt, ok := cl.Transport.(*rateLimitThrottler)
	if !ok {
		t.Fatalf("transport = %T, want *rateLimitThrottler", cl.Transport)
	}
	if got := lt.limiter.Limit(); got != 20 {
		t.Errorf("limit = %v, want 20 (default rps)", got)
	}
	if got := lt.limiter.Burst(); got != 1 {
		t.Errorf("burst = %d, want 0", got)
	}
	if lt.maxRetries != 0 {
		t.Errorf("maxRetries = %d, want 0", lt.maxRetries)
	}
}

func TestNewThrottledClient_Options(t *testing.T) {
	cl := newThrottledClient(5, 3, 2)

	lt, ok := cl.Transport.(*rateLimitThrottler)
	if !ok {
		t.Fatalf("transport = %T, want *rateLimitThrottler", cl.Transport)
	}
	if got := lt.limiter.Limit(); got != 5 {
		t.Errorf("limit = %v, want 5", got)
	}
	if got := lt.limiter.Burst(); got != 3 {
		t.Errorf("burst = %d, want 3", got)
	}
	if lt.maxRetries != 2 {
		t.Errorf("maxRetries = %d, want 2", lt.maxRetries)
	}
}

func header(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

func TestParseResetDuration(t *testing.T) {
	tests := []struct {
		name   string
		header http.Header
		want   time.Duration
	}{
		{
			name:   "retry-after in seconds",
			header: header("Retry-After", "2"),
			want:   2100 * time.Millisecond,
		},
		{
			name:   "retry-after wins over rate-limit-reset",
			header: header("Retry-After", "1", "RateLimit-Reset", "9"),
			want:   1100 * time.Millisecond,
		},
		{
			name:   "retry-after zero falls through to reset",
			header: header("Retry-After", "0", "RateLimit-Reset", "3"),
			want:   3100 * time.Millisecond,
		},
		{
			name:   "non-numeric retry-after falls back",
			header: header("Retry-After", "Wed, 21 Oct 2026 07:28:00 GMT"),
			want:   1100 * time.Millisecond,
		},
		{
			name:   "rate-limit-reset only",
			header: header("RateLimit-Reset", "4"),
			want:   4100 * time.Millisecond,
		},
		{
			name:   "no headers -> fallback",
			header: header(),
			want:   1100 * time.Millisecond,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseResetDuration(tc.header); got != tc.want {
				t.Errorf("parseResetDuration() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestThrottler_Retries429AndReplaysBody(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)

		mu.Lock()
		bodies = append(bodies, string(b))
		n := len(bodies)
		mu.Unlock()

		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, "slow down")
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)

	cl := newThrottledClient(1000, 10, 1)
	cl.Timeout = 5 * time.Second

	payload := `{"query":"query GetOpenPositions { positions { totalCount } }"}`
	start := time.Now()
	resp, err := cl.Post(srv.URL, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	elapsed := time.Since(start)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 after the retry", resp.StatusCode)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want %q", body, "ok")
	}
	if elapsed < time.Second {
		t.Errorf("elapsed = %v, want >= 1s (Retry-After: 1 backoff ignored)", elapsed)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("server got %d requests, want 2", len(bodies))
	}
	if bodies[0] != payload || bodies[1] != payload {
		t.Errorf("request body was not replayed: %q vs %q", bodies[0], bodies[1])
	}
}

func TestThrottler_Final429KeepsBodyReadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "rate limited")
	}))
	t.Cleanup(srv.Close)

	cl := newThrottledClient(1000, 10, 0)
	cl.Timeout = 5 * time.Second

	resp, err := cl.Post(srv.URL, "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read 429 body: %v (body must stay readable)", err)
	}
	if string(body) != "rate limited" {
		t.Errorf("body = %q, want %q", body, "rate limited")
	}
}

func TestThrottler_PacesRequests(t *testing.T) {
	var (
		mu    sync.Mutex
		count int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		count++
		mu.Unlock()
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)

	cl := newThrottledClient(10, 1, 0)
	cl.Timeout = 5 * time.Second

	const requests = 5
	start := time.Now()
	for i := 0; i < requests; i++ {
		resp, err := cl.Post(srv.URL, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	elapsed := time.Since(start)

	// 1 immediate + 4 spaced by ~100ms = ~400ms; keep slack for timer
	// rounding but stay well below it if throttling is broken.
	if elapsed < 300*time.Millisecond {
		t.Errorf("5 requests took %v, want >= 300ms (throttler is not pacing)", elapsed)
	}

	mu.Lock()
	defer mu.Unlock()
	if count != requests {
		t.Errorf("server got %d requests, want %d", count, requests)
	}
}

package graphql

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrafficLoggingMiddleware_Success(t *testing.T) {
	const (
		reqBody  = `{"query":"query { hello }"}`
		respBody = `{"data":{"hello":"world"}}`
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)

	rec := new(logRecorder)
	cl := newTrafficLoggingMiddleware(&http.Client{}, slog.New(rec))

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/graphql", strings.NewReader(reqBody))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := cl.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}

	// The wrapper must not interfere with reading the body.
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != respBody {
		t.Errorf("body = %q, want %q", body, respBody)
	}

	// The traffic record is emitted on Close, not before it.
	if _, ok := rec.find("http traffic log"); ok {
		t.Error("traffic log emitted before the body was closed")
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close body: %v", err)
	}

	logd, ok := rec.find("http traffic log")
	if !ok {
		t.Fatal("no traffic log record after Close")
	}
	if logd.Level != slog.LevelDebug {
		t.Errorf("level = %v, want Debug", logd.Level)
	}
	if got := attrValue(t, logd, "method").String(); got != http.MethodPost {
		t.Errorf("method = %q, want POST", got)
	}
	if got := attrValue(t, logd, "url").String(); got != srv.URL+"/graphql" {
		t.Errorf("url = %q, want %q", got, srv.URL+"/graphql")
	}
	if got := attrValue(t, logd, "status_code").Int64(); got != http.StatusOK {
		t.Errorf("status_code = %d, want 200", got)
	}
	if got := attrValue(t, logd, "bytes_sent").Int64(); got != int64(len(reqBody)) {
		t.Errorf("bytes_sent = %d, want %d", got, len(reqBody))
	}
	if got := attrValue(t, logd, "bytes_received").Int64(); got != int64(len(respBody)) {
		t.Errorf("bytes_received = %d, want %d", got, len(respBody))
	}
	if kind := attrValue(t, logd, "duration").Kind(); kind != slog.KindDuration {
		t.Errorf("duration kind = %v, want Duration", kind)
	}
	if d := attrValue(t, logd, "duration").Duration(); d < time.Microsecond {
		t.Errorf("duration = %v, want >= 1µs (real elapsed time)", d)
	}
}

func TestTrafficLoggingMiddleware_Non200Status(t *testing.T) {
	const respBody = "down"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)

	rec := new(logRecorder)
	cl := newTrafficLoggingMiddleware(&http.Client{}, slog.New(rec))

	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := cl.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (wrapper must not swallow it)", resp.StatusCode)
	}

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close body: %v", err)
	}

	logd, ok := rec.find("http traffic log")
	if !ok {
		t.Fatal("no traffic log record for a 503 response")
	}
	if got := attrValue(t, logd, "status_code").Int64(); got != http.StatusServiceUnavailable {
		t.Errorf("status_code = %d, want 503", got)
	}
	if got := attrValue(t, logd, "bytes_received").Int64(); got != int64(len(respBody)) {
		t.Errorf("bytes_received = %d, want %d", got, len(respBody))
	}
}

func TestTrafficLoggingMiddleware_RequestError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	endpoint := srv.URL + "/graphql"
	srv.Close() // nobody listens anymore -> connection refused

	rec := new(logRecorder)
	cl := newTrafficLoggingMiddleware(&http.Client{}, slog.New(rec))

	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := cl.Do(req)
	if err == nil {
		t.Fatal("Do() succeeded, want a connection error")
	}
	if resp != nil {
		t.Errorf("resp = %v, want nil alongside the error", resp)
	}

	logd, ok := rec.find("http request failed")
	if !ok {
		t.Fatal("no error log record for a failed request")
	}
	if logd.Level != slog.LevelError {
		t.Errorf("level = %v, want Error", logd.Level)
	}
	if got := attrValue(t, logd, "url").String(); got != endpoint {
		t.Errorf("url = %q, want %q", got, endpoint)
	}
	if got := attrValue(t, logd, "method").String(); got != http.MethodPost {
		t.Errorf("method = %q, want POST", got)
	}
	if got := attrValue(t, logd, "error").String(); got == "" {
		t.Error("error attribute is empty")
	}
	// The duration must be real elapsed time: logging time.Since/1ms used to
	// report 0ns for any sub-millisecond failure.
	if d := attrValue(t, logd, "duration").Duration(); d < time.Microsecond {
		t.Errorf("duration = %v, want >= 1µs (real elapsed time)", d)
	}
}

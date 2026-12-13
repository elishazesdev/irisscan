package graphql

import (
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

// trafficTrackingReader accumulates the bytes flowing through Read into an
// atomic counter.
type trafficTrackingReader struct {
	io.ReadCloser
	counter *int64
}

func (t *trafficTrackingReader) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	atomic.AddInt64(t.counter, int64(n))
	return n, err
}

// HttpClient is the subset of *http.Client the GraphQL transport needs.
type HttpClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// clientTrafficMiddleware logs method, URL, status, byte counts and duration
// of every request once the response body is closed.
type clientTrafficMiddleware struct {
	HttpClient
	lg *slog.Logger
}

// newTrafficLoggingMiddleware wraps cl so each Do tracks sent/received bytes
// and logs them on body close.
func newTrafficLoggingMiddleware(cl *http.Client, lg *slog.Logger) HttpClient {
	return &clientTrafficMiddleware{
		HttpClient: cl,
		lg:         lg,
	}
}

func (m *clientTrafficMiddleware) Do(req *http.Request) (*http.Response, error) {
	var (
		sentBytes int64
		rcvdBytes int64
	)

	if req.Body != nil {
		req.Body = &trafficTrackingReader{
			ReadCloser: req.Body,
			counter:    &sentBytes,
		}
	}

	now := time.Now()

	resp, err := m.HttpClient.Do(req)
	if err != nil {
		m.lg.ErrorContext(req.Context(), "http request failed",
			slog.String("method", req.Method),
			slog.String("url", req.URL.String()),
			slog.Duration("duration", time.Since(now)),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	if resp.Body != nil {
		originBody := resp.Body
		resp.Body = &trackedCloseReader{
			ReadCloser: &trafficTrackingReader{
				ReadCloser: originBody,
				counter:    &rcvdBytes,
			},
			onClose: func() {
				m.lg.DebugContext(req.Context(), "http traffic log",
					slog.String("method", req.Method),
					slog.String("url", req.URL.String()),
					slog.Int("status_code", resp.StatusCode),
					slog.Int64("bytes_sent", atomic.LoadInt64(&sentBytes)),
					slog.Int64("bytes_received", atomic.LoadInt64(&rcvdBytes)),
					slog.Duration("duration", time.Since(now)),
				)
			},
		}
	}

	return resp, nil
}

// trackedCloseReader fires onClose after the body is closed, when the byte
// totals are complete.
type trackedCloseReader struct {
	io.ReadCloser
	onClose func()
}

func (t *trackedCloseReader) Close() error {
	err := t.ReadCloser.Close()
	if t.onClose != nil {
		t.onClose()
	}
	return err
}

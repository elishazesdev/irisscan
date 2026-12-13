package eth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/rpc"
)

func TestNewPool_AddsHealthyProvider(t *testing.T) {
	srv := chainIDServer(t, 1)

	rec := new(logRecorder)
	p, err := newPool(context.Background(), []string{srv.URL()}, 1, 2*time.Second, time.Minute, slog.New(rec), nil)
	if err != nil {
		t.Fatalf("newPool: %v", err)
	}
	t.Cleanup(p.Close)

	if p.Size() != 1 {
		t.Fatalf("Size() = %d, want 1", p.Size())
	}
	if got, want := p.providers[0].label, sanitizeUrl(srv.URL()); got != want {
		t.Errorf("label = %q, want %q", got, want)
	}
	if p.requestTimeout != 2*time.Second {
		t.Errorf("requestTimeout = %v, want 2s", p.requestTimeout)
	}
	if p.cooldown != time.Minute {
		t.Errorf("cooldown = %v, want 1m", p.cooldown)
	}
	if reqs := srv.requestsFor("eth_chainId"); len(reqs) != 1 {
		t.Errorf("eth_chainId called %d times, want 1", len(reqs))
	}
}

func TestNewPool_RejectsWrongChainID(t *testing.T) {
	srv := chainIDServer(t, 5)

	rec := new(logRecorder)
	p, err := newPool(context.Background(), []string{srv.URL()}, 1, 2*time.Second, time.Minute, slog.New(rec), nil)
	if err == nil {
		p.Close()
		t.Fatal("newPool accepted a provider with the wrong chain id")
	}
	if !strings.Contains(err.Error(), "no healthy rpc providers") {
		t.Errorf("err = %q, want it to contain %q", err, "no healthy rpc providers")
	}

	logd, ok := rec.find("ethpool skip ethclient wrong chain_id")
	if !ok {
		t.Fatal("no log record for the rejected provider")
	}
	if got := attrValue(t, logd, "got").Uint64(); got != 5 {
		t.Errorf("got = %d, want 5", got)
	}
	if expected := attrValue(t, logd, "expected").Uint64(); expected != 1 {
		t.Errorf("expected = %d, want 1", expected)
	}
}

func TestNewPool_SkipsWrongChainIDKeepsHealthyProvider(t *testing.T) {
	wrong := chainIDServer(t, 137)
	healthy := chainIDServer(t, 1)

	p, err := newPool(context.Background(), []string{wrong.URL(), healthy.URL()}, 1, 2*time.Second, time.Minute, discardLogger(), nil)
	if err != nil {
		t.Fatalf("newPool: %v", err)
	}
	t.Cleanup(p.Close)

	if p.Size() != 1 {
		t.Fatalf("Size() = %d, want 1 (only the healthy provider)", p.Size())
	}
	if got, want := p.providers[0].label, sanitizeUrl(healthy.URL()); got != want {
		t.Errorf("label = %q, want %q", got, want)
	}
}

func TestNewPool_SkipsProviderOnChainIDError(t *testing.T) {
	srv := newTestRPC(t, func(string, json.RawMessage) (any, *jsonRPCError) {
		return nil, &jsonRPCError{Code: -32000, Message: "upstream exploded"}
	})

	rec := new(logRecorder)
	p, err := newPool(context.Background(), []string{srv.URL()}, 1, 2*time.Second, time.Minute, slog.New(rec), nil)
	if err == nil {
		p.Close()
		t.Fatal("newPool accepted a provider that cannot report its chain id")
	}
	if _, ok := rec.find("ethpool skip ethclient chain_id call failed"); !ok {
		t.Error("no log record for the failed eth_chainId call")
	}
}

func TestNewPool_SkipsProviderOnDialError(t *testing.T) {
	rec := new(logRecorder)
	p, err := newPool(context.Background(), []string{"ftp://127.0.0.1:1"}, 1, 2*time.Second, time.Minute, slog.New(rec), nil)
	if err == nil {
		p.Close()
		t.Fatal("newPool accepted a url with an unsupported scheme")
	}
	if _, ok := rec.find("ethpool skip ethclient dial failed"); !ok {
		t.Error("no log record for the failed dial")
	}
}

func TestNewPool_SkipsUnreachableProvider(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	dead.Close() // nobody listens anymore -> connection refused

	rec := new(logRecorder)
	p, err := newPool(context.Background(), []string{dead.URL}, 1, 2*time.Second, time.Minute, slog.New(rec), nil)
	if err == nil {
		p.Close()
		t.Fatal("newPool accepted an unreachable provider")
	}
	if !strings.Contains(err.Error(), "no healthy rpc providers") {
		t.Errorf("err = %q, want it to contain %q", err, "no healthy rpc providers")
	}
	if _, ok := rec.find("ethpool skip ethclient chain_id call failed"); !ok {
		t.Error("no log record for the unreachable provider")
	}
}

func TestNewPool_RequiresConfiguredProviders(t *testing.T) {
	if _, err := newPool(context.Background(), nil, 1, time.Second, time.Minute, discardLogger(), nil); err == nil {
		t.Fatal("newPool(nil urls) = nil error, want failure")
	}
}

func TestSanitizeUrl(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"strips path and api key", "https://rpc.example.com/v2/SECRET-API-KEY", "https://rpc.example.com"},
		{"keeps host and port", "http://127.0.0.1:8545/path", "http://127.0.0.1:8545"},
		{"websocket", "wss://ws.example.com/subscriptions", "wss://ws.example.com"},
		{"empty", "", "<invalid-rpc-url>"},
		{"no host", "http://", "<invalid-rpc-url>"},
		{"garbage", "not a url", "<invalid-rpc-url>"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeUrl(tc.in); got != tc.want {
				t.Errorf("sanitizeUrl(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

type stubRPCError struct {
	code int
	msg  string
}

func (e stubRPCError) Error() string {
	return e.msg
}
func (e stubRPCError) ErrorCode() int {
	return e.code
}

type stubNetError struct{}

func (stubNetError) Error() string {
	return "i/o timeout"
}

func (stubNetError) Timeout() bool {
	return true
}

func (stubNetError) Temporary() bool {
	return true
}

func TestIsRetryableRPCError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"deadline exceeded", context.DeadlineExceeded, true},
		{"wrapped deadline", fmt.Errorf("eth call: %w", context.DeadlineExceeded), true},
		{"eof", io.EOF, true},
		{"unexpected eof", io.ErrUnexpectedEOF, true},
		{"connection reset", syscall.ECONNRESET, true},
		{"connection refused", syscall.ECONNREFUSED, true},
		{"net.Error", stubNetError{}, true},
		{"http 429", rpc.HTTPError{StatusCode: 429, Body: []byte("slow down")}, true},
		{"http 503", rpc.HTTPError{StatusCode: 503, Body: []byte("unavailable")}, true},
		{"http 400", rpc.HTTPError{StatusCode: 400, Body: []byte("bad request")}, false},
		{"rpc limit exceeded", stubRPCError{code: -32005, msg: "query returned too many results"}, true},
		{"rpc internal", stubRPCError{code: -32603, msg: "internal error"}, true},
		{"rpc revert", stubRPCError{code: -32000, msg: "execution reverted"}, false},
		{"too many requests text", errors.New("429 Too Many Requests"), true},
		{"rate limit text", errors.New("rate limit exceeded"), true},
		{"standalone 429 token", errors.New("upstream responded with 429"), true},
		// "429" must not match inside a block number or any other digit run.
		{"429 inside a block number", errors.New("block 1429000 not found"), false},
		{"execution reverted", errors.New("execution reverted: insufficient balance"), false},
		{"generic", errors.New("something odd happened"), false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRetryableRPCError(tc.err); got != tc.want {
				t.Errorf("isRetryableRPCError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

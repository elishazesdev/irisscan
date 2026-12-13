package eth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/ethclient"
)

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type testRPC struct {
	srv *httptest.Server

	mu   sync.Mutex
	reqs []jsonRPCRequest
}

func newTestRPC(t *testing.T, fn func(method string, params json.RawMessage) (any, *jsonRPCError)) *testRPC {
	t.Helper()

	s := new(testRPC)
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json-rpc request: "+err.Error(), http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		s.reqs = append(s.reqs, req)
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")

		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if result, rpcErr := fn(req.Method, req.Params); rpcErr != nil {
			resp["error"] = rpcErr
		} else {
			resp["result"] = result
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(s.srv.Close)

	return s
}

func (s *testRPC) URL() string {
	return s.srv.URL
}

func (s *testRPC) requests() []jsonRPCRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]jsonRPCRequest, len(s.reqs))
	copy(out, s.reqs)
	return out
}

func (s *testRPC) requestsFor(method string) []jsonRPCRequest {
	var out []jsonRPCRequest
	for _, r := range s.requests() {
		if r.Method == method {
			out = append(out, r)
		}
	}
	return out
}

func chainIDServer(t *testing.T, chainID uint64) *testRPC {
	t.Helper()
	return newTestRPC(t, func(method string, _ json.RawMessage) (any, *jsonRPCError) {
		if method == "eth_chainId" {
			return hexutil.Uint64(chainID), nil
		}
		return nil, &jsonRPCError{Code: -32601, Message: "method not found: " + method}
	})
}

type logRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *logRecorder) Enabled(context.Context, slog.Level) bool {
	return true
}

func (r *logRecorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	return nil
}

func (r *logRecorder) WithAttrs([]slog.Attr) slog.Handler {
	return r
}

func (r *logRecorder) WithGroup(string) slog.Handler {
	return r
}

func (r *logRecorder) find(msg string) (slog.Record, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.Message == msg {
			return rec, true
		}
	}
	return slog.Record{}, false
}

func attrValue(t *testing.T, rec slog.Record, key string) slog.Value {
	t.Helper()
	var (
		val   slog.Value
		found bool
	)
	rec.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			val, found = a.Value, true
			return false
		}
		return true
	})
	if !found {
		t.Fatalf("log record %q has no attribute %q", rec.Message, key)
	}
	return val
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func stubClient(t *testing.T, label string) *ethclient.Client {
	t.Helper()
	c, err := ethclient.DialContext(context.Background(), "http://"+label+".invalid")
	if err != nil {
		t.Fatalf("dial stub client %q: %v", label, err)
	}
	t.Cleanup(c.Close)
	return c
}

func newStubPool(t *testing.T, timeout, cooldown time.Duration, clients ...*ethclient.Client) *pool {
	t.Helper()
	providers := make([]*provider, 0, len(clients))
	for i, c := range clients {
		providers = append(providers, &provider{
			label:  fmt.Sprintf("stub-%d", i),
			client: c,
		})
	}
	return &pool{
		providers:      providers,
		requestTimeout: timeout,
		cooldown:       cooldown,
		logger:         discardLogger(),
	}
}

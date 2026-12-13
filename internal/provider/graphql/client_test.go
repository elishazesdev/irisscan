package graphql

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/domain"
	"github.com/elishazesdev/irisscan/internal/models"
)

type logRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (r *logRecorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	return nil
}

func (r *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *logRecorder) WithGroup(string) slog.Handler { return r }

func (r *logRecorder) all() []slog.Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]slog.Record, len(r.records))
	copy(out, r.records)
	return out
}

func (r *logRecorder) find(msg string) (slog.Record, bool) {
	for _, rec := range r.all() {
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

type capturedRequest struct {
	Method string
	Header http.Header
	Body   string
}

type requestLog struct {
	mu   sync.Mutex
	reqs []capturedRequest
}

func (l *requestLog) add(r *http.Request, body string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reqs = append(l.reqs, capturedRequest{
		Method: r.Method,
		Header: r.Header.Clone(),
		Body:   body,
	})
}

func (l *requestLog) all() []capturedRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]capturedRequest, len(l.reqs))
	copy(out, l.reqs)
	return out
}

func (l *requestLog) count() int { return len(l.all()) }

func (l *requestLog) decodeAll(t *testing.T) []GraphQLRequest {
	t.Helper()
	captured := l.all()
	out := make([]GraphQLRequest, 0, len(captured))
	for i, c := range captured {
		var req GraphQLRequest
		if err := json.Unmarshal([]byte(c.Body), &req); err != nil {
			t.Fatalf("request #%d: decode body %q: %v", i+1, c.Body, err)
		}
		out = append(out, req)
	}
	return out
}

type serverReply struct {
	status  int
	body    string
	headers map[string]string
}

func jsonReply(body string) *serverReply {
	return &serverReply{status: http.StatusOK, body: body}
}

func graphqlServer(t *testing.T, fn func(n int, req GraphQLRequest) *serverReply) (*httptest.Server, *requestLog) {
	t.Helper()

	log := new(requestLog)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		log.add(r, string(body))

		var req GraphQLRequest
		_ = json.Unmarshal(body, &req)

		reply := fn(log.count(), req)
		if reply == nil {
			http.Error(w, "no reply configured", http.StatusInternalServerError)
			return
		}
		for k, v := range reply.headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(srv.Close)

	return srv, log
}

func gqlBody(t *testing.T, data any) string {
	t.Helper()
	body, err := json.Marshal(GraphQLResponse[any]{Data: &data})
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	return string(body)
}

func mustPage(t *testing.T, hasNextPage bool, endCursor string, pods ...string) string {
	t.Helper()
	items := make([]models.Position, 0, len(pods))
	for _, pod := range pods {
		items = append(items, models.Position{
			ChainId: 1,
			Pod:     pod,
			Debt:    "1",
			Loan:    models.Loan{ChainId: 1, Pod: pod},
		})
	}
	return gqlBody(t, positionsResponse{Positions: Page[models.Position]{
		TotalCount: len(pods),
		PageInfo:   PageInfo{HasNextPage: hasNextPage, EndCursor: endCursor},
		Items:      items,
	}})
}

//go:embed testdata/*.json
var testdataFS embed.FS

var fixtures = mustLoadFixtures()

func mustLoadFixtures() map[string]string {
	entries, err := testdataFS.ReadDir("testdata")
	if err != nil {
		panic(err)
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		raw, err := testdataFS.ReadFile("testdata/" + entry.Name())
		if err != nil {
			panic(err)
		}
		out[entry.Name()] = string(raw)
	}
	return out
}

func loadFixture(t *testing.T, name string) string {
	t.Helper()
	fixture, ok := fixtures[name]
	if !ok {
		t.Fatalf("fixture %q is not embedded (have %d fixtures)", name, len(fixtures))
	}
	return fixture
}

func newTestClient(t *testing.T, endpoint string, rec *logRecorder, opts ...Option) *Client {
	t.Helper()
	if rec == nil {
		rec = new(logRecorder)
	}
	base := []Option{
		WithEndpoint(endpoint),
		WithLogger(slog.New(rec)),
		WithRequestsPerSecond(1000),
		WithBurst(100),
	}
	cl, err := New(append(base, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return cl
}

func TestNew_Validation(t *testing.T) {
	if _, err := New(); err == nil || !strings.Contains(err.Error(), "empty endpoint") {
		t.Fatalf("New() without endpoint: err = %v, want %q", err, "empty endpoint")
	}
}

func TestNew_WiringAndDefaults(t *testing.T) {
	rec := new(logRecorder)
	cl, err := New(WithEndpoint("http://example.invalid/graphql"), WithLogger(slog.New(rec)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if cl.cfg.HttpTimeout != 15*time.Second {
		t.Errorf("default HttpTimeout = %v, want 15s", cl.cfg.HttpTimeout)
	}
	if cl.logger == nil {
		t.Error("logger is nil, want slog.Default fallback")
	}

	mw, ok := cl.httpClient.(*clientTrafficMiddleware)
	if !ok {
		t.Fatalf("httpClient = %T, want *clientTrafficMiddleware", cl.httpClient)
	}
	hc, ok := mw.HttpClient.(*http.Client)
	if !ok {
		t.Fatalf("wrapped client = %T, want *http.Client", mw.HttpClient)
	}
	if _, ok := hc.Transport.(*rateLimitThrottler); !ok {
		t.Fatalf("transport = %T, want *rateLimitThrottler", hc.Transport)
	}
	if hc.Timeout != 15*time.Second {
		t.Errorf("http.Client.Timeout = %v, want 15s", hc.Timeout)
	}
}

func TestNew_OptionsOverrideDefaults(t *testing.T) {
	cl, err := New(
		WithEndpoint("http://example.invalid/graphql"),
		WithHttpTimeout(3*time.Second),
		WithMaxRetries(7),
		WithRequestsPerSecond(5),
		WithBurst(2),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if cl.cfg.HttpTimeout != 3*time.Second {
		t.Errorf("HttpTimeout = %v, want 3s", cl.cfg.HttpTimeout)
	}
	if cl.cfg.MaxRetries != 7 {
		t.Errorf("MaxRetries = %d, want 7", cl.cfg.MaxRetries)
	}
	if cl.cfg.RequestsPerSecond != 5 || cl.cfg.Burst != 2 {
		t.Errorf("rps/burst = %d/%d, want 5/2", cl.cfg.RequestsPerSecond, cl.cfg.Burst)
	}
}

func TestAllOpenPositions_SinglePage(t *testing.T) {
	fixture := loadFixture(t, "positions_page.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})

	rec := new(logRecorder)
	cl := newTestClient(t, srv.URL, rec)

	got, err := cl.AllOpenPositions(context.Background(), 100)
	if err != nil {
		t.Fatalf("AllOpenPositions: %v", err)
	}

	// --- request shape ---
	if log.count() != 1 {
		t.Fatalf("server got %d requests, want 1", log.count())
	}
	captured := log.all()[0]
	if captured.Method != http.MethodPost {
		t.Errorf("method = %s, want POST", captured.Method)
	}
	if ct := captured.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if ac := captured.Header.Get("Accept"); ac != "application/json" {
		t.Errorf("Accept = %q, want application/json", ac)
	}

	req := log.decodeAll(t)[0]
	// The wire document must be exactly the embedded in-memory query.
	if req.Query != query("open_positions") {
		t.Errorf("sent query differs from the embedded open_positions document:\n%s", req.Query)
	}
	if limit, ok := req.Variables["limit"].(float64); !ok || limit != 100 {
		t.Errorf("variables.limit = %v, want 100", req.Variables["limit"])
	}
	if _, ok := req.Variables["after"]; ok {
		t.Errorf("first page must not send \"after\", got %v", req.Variables["after"])
	}

	// --- response parsing ---
	if len(got) != 10 {
		t.Fatalf("got %d positions, want 10", len(got))
	}

	first := got[0]
	if first.ChainId != 1 {
		t.Errorf("chainId = %d, want 1", first.ChainId)
	}
	if first.Pod != "0x1cbb98f550efe777dc86695f7e6373bdaa6e82ee" {
		t.Errorf("pod = %s", first.Pod)
	}
	if first.Collateral != "504655500000000000" {
		t.Errorf("collateral = %s, want 504655500000000000", first.Collateral)
	}
	if first.Debt != "500000000" {
		t.Errorf("debt = %s, want 500000000", first.Debt)
	}
	if first.BondRequirement != "3755700" {
		t.Errorf("bondRequirement = %s, want 3755700", first.BondRequirement)
	}
	if first.Surplus != "0" {
		t.Errorf("surplus = %s, want 0", first.Surplus)
	}
	if first.VenueId != 0 {
		t.Errorf("venueId = %d, want 0", first.VenueId)
	}
	if first.LastUpdate != "1794381563" {
		t.Errorf("lastUpdate = %q, want 1794381563", first.LastUpdate)
	}

	loan := first.Loan
	if loan.Borrower != "0x95f615c88f791351b414322a0a7f9cc7354ae19f" {
		t.Errorf("borrower = %s", loan.Borrower)
	}
	if loan.Solver != "0x0af7c9f0962691e364b2640f16fcd3b9d86d9fcb" {
		t.Errorf("solver = %s", loan.Solver)
	}
	if loan.FixedRate != "48500000000000000" {
		t.Errorf("fixedRate = %s", loan.FixedRate)
	}
	// maturity/duration/overduePeriod arrive as quoted BigInt strings and
	// must land in JSONInt64.
	if int64(loan.Maturity) != 1802157563 {
		t.Errorf("maturity = %d, want 1802157563", int64(loan.Maturity))
	}
	if int64(loan.Duration) != 7776000 {
		t.Errorf("duration = %d, want 7776000", int64(loan.Duration))
	}
	if int64(loan.OverduePeriod) != 86400 {
		t.Errorf("overduePeriod = %d, want 86400", int64(loan.OverduePeriod))
	}

	ct := loan.CollateralToken
	if ct.Symbol != "wstETH" || ct.Decimals != 18 {
		t.Errorf("collateralToken = %s/%d, want wstETH/18", ct.Symbol, ct.Decimals)
	}
	if ct.PriceUsd == nil {
		t.Error("collateralToken.priceUsd is nil")
	} else if *ct.PriceUsd != 2098.270573684385 {
		t.Errorf("collateralToken.priceUsd = %v, want 2098.270573684385", *ct.PriceUsd)
	}
	dt := loan.DebtToken
	if dt.Symbol != "USDC" || dt.Decimals != 6 {
		t.Errorf("debtToken = %s/%d, want USDC/6", dt.Symbol, dt.Decimals)
	}

	// Spots across the page: venue ids and the tail item.
	if got[2].VenueId != 1 {
		t.Errorf("items[2].venueId = %d, want 1", got[2].VenueId)
	}
	if got[9].Pod != "0xf21f5da7b520a3d2afdadab196e8be7ffb3b2792" {
		t.Errorf("items[9].pod = %s", got[9].Pod)
	}
	if got[9].VenueId != 2 {
		t.Errorf("items[9].venueId = %d, want 2", got[9].VenueId)
	}

	// --- logger wrapper fired on success ---
	if _, ok := rec.find("http traffic log"); !ok {
		t.Error("no debug traffic log record after a successful call")
	}
}

func TestAllOpenPositions_LimitNormalization(t *testing.T) {
	fixture := loadFixture(t, "positions_page.json")
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	for _, limit := range []int{0, -1, 1, 50, 100} {
		if _, err := cl.AllOpenPositions(context.Background(), limit); err != nil {
			t.Fatalf("AllOpenPositions(limit=%d): %v", limit, err)
		}
	}

	want := []float64{1, 1, 1, 50, 100}
	reqs := log.decodeAll(t)
	if len(reqs) != len(want) {
		t.Fatalf("server got %d requests, want %d", len(reqs), len(want))
	}
	for i, req := range reqs {
		if got := req.Variables["limit"]; got != want[i] {
			t.Errorf("call %d: variables.limit = %v, want %v", i+1, got, want[i])
		}
	}
}

func TestAllOpenPositions_Pagination(t *testing.T) {
	page1 := mustPage(t, true, "CURSOR-1", "pod-a", "pod-b")
	page2 := mustPage(t, false, "CURSOR-2", "pod-c")

	srv, log := graphqlServer(t, func(_ int, req GraphQLRequest) *serverReply {
		if _, ok := req.Variables["after"]; ok {
			return jsonReply(page2)
		}
		return jsonReply(page1)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(context.Background(), 2)
	if err != nil {
		t.Fatalf("AllOpenPositions: %v", err)
	}

	if log.count() != 2 {
		t.Fatalf("server got %d requests, want 2", log.count())
	}
	reqs := log.decodeAll(t)

	if _, ok := reqs[0].Variables["after"]; ok {
		t.Errorf("first request sent after=%v, want none", reqs[0].Variables["after"])
	}
	if after := reqs[1].Variables["after"]; after != "CURSOR-1" {
		t.Errorf("second request after = %v, want CURSOR-1", after)
	}
	for i, req := range reqs {
		if limit := req.Variables["limit"]; limit != float64(2) {
			t.Errorf("request %d: limit = %v, want 2", i+1, limit)
		}
	}

	wantPods := []string{"pod-a", "pod-b", "pod-c"}
	if len(got) != len(wantPods) {
		t.Fatalf("got %d positions, want %d", len(got), len(wantPods))
	}
	for i, pod := range wantPods {
		if got[i].Pod != pod {
			t.Errorf("positions[%d].pod = %s, want %s", i, got[i].Pod, pod)
		}
	}
}

func TestAllOpenPositions_PaginationStopsWithoutCursor(t *testing.T) {
	page := mustPage(t, true, "", "pod-a")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(page)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if err != nil {
		t.Fatalf("AllOpenPositions: %v", err)
	}
	if log.count() != 1 {
		t.Errorf("server got %d requests, want 1 (no cursor -> stop)", log.count())
	}
	if len(got) != 1 {
		t.Errorf("got %d positions, want 1", len(got))
	}
}

func TestAllOpenPositions_ErrorOnSecondPage(t *testing.T) {
	page1 := mustPage(t, true, "CURSOR-1", "pod-a")

	srv, log := graphqlServer(t, func(n int, _ GraphQLRequest) *serverReply {
		if n == 1 {
			return jsonReply(page1)
		}
		return &serverReply{status: http.StatusInternalServerError, body: `{"error":"boom"}`}
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if err == nil {
		t.Fatal("AllOpenPositions succeeded, want error from the second page")
	}
	if !strings.Contains(err.Error(), "status 500") {
		t.Errorf("err = %q, want it to contain %q", err, "status 500")
	}
	if !errors.Is(err, domain.ErrGraphQLUnavailable) {
		t.Errorf("err = %v, want errors.Is(domain.ErrUnavailable)", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() != 2 {
		t.Errorf("server got %d requests, want 2", log.count())
	}
}

func TestAllOpenPositions_ResponseErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
		wantIs error // nil: no sentinel expected
	}{
		{"graphql errors", http.StatusOK, `{"errors":[{"message":"boom"}]}`, "graphql error: boom", nil},
		{"graphql not found", http.StatusOK, `{"errors":[{"message":"pod not found"}]}`, "pod not found", domain.ErrGraphQLNotFound},
		{"graphql rate limit", http.StatusOK, `{"errors":[{"message":"rate limit exceeded"}]}`, "rate limit exceeded", domain.ErrGraphQLRateLimited},
		{"graphql validation", http.StatusOK, `{"errors":[{"message":"Unknown field \\\"foo\\\" on type Query"}]}`, "Unknown field", domain.ErrGraphQLValidation},
		{"null data", http.StatusOK, `{"data":null}`, "empty data in graphql response", domain.ErrGraphQLUnavailable},
		{"http 400 validation", http.StatusBadRequest, `{"message":"GRAPHQL_VALIDATION_FAILED"}`, "status 400", domain.ErrGraphQLValidation},
		{"http 500", http.StatusInternalServerError, `{"error":"oops"}`, "status 500", domain.ErrGraphQLUnavailable},
		{"http 503", http.StatusServiceUnavailable, "service unavailable", "status 503", domain.ErrGraphQLUnavailable},
		{"invalid json", http.StatusOK, "<html>not json</html>", "unmarshal envelope", domain.ErrGraphQLUnavailable},
		{"empty body", http.StatusOK, "", "empty response body", domain.ErrGraphQLUnavailable},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
				return &serverReply{status: tc.status, body: tc.body}
			})
			cl := newTestClient(t, srv.URL, nil)

			got, err := cl.AllOpenPositions(context.Background(), 10)
			if err == nil {
				t.Fatalf("AllOpenPositions() = %v, nil; want error", got)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to contain %q", err, tc.want)
			}
			if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
				t.Errorf("err = %v, want errors.Is(%v)", err, tc.wantIs)
			}
			if got != nil {
				t.Errorf("positions = %v, want nil on error", got)
			}
		})
	}
}

func TestAllOpenPositions_ServiceUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "{}")
	}))
	endpoint := srv.URL
	srv.Close() // nobody listens anymore -> connection refused

	rec := new(logRecorder)
	cl := newTestClient(t, endpoint, rec)

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if err == nil {
		t.Fatal("AllOpenPositions succeeded against a closed server")
	}
	if !strings.Contains(err.Error(), "http do") {
		t.Errorf("err = %q, want it to contain %q", err, "http do")
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}

	logd, ok := rec.find("http request failed")
	if !ok {
		t.Fatal("no error log record for a failed request")
	}
	if logd.Level != slog.LevelError {
		t.Errorf("level = %v, want Error", logd.Level)
	}
	if v := attrValue(t, logd, "error").String(); v == "" {
		t.Error("error attribute is empty")
	}
}

func TestAllOpenPositions_ContextCanceled(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply("{}")
	})
	cl := newTestClient(t, srv.URL, nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := cl.AllOpenPositions(ctx, 10)
	if err == nil {
		t.Fatal("AllOpenPositions succeeded with a canceled context")
	}
	// The transport reports the caller's own context error, not a wrapped
	// http failure.
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() != 0 {
		t.Errorf("server got %d requests, want 0 (canceled before dialing)", log.count())
	}
}

func TestAllOpenPositions_HttpTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done(): // client gave up -> unblock the handler
		}
	}))
	t.Cleanup(srv.Close)

	rec := new(logRecorder)
	cl := newTestClient(t, srv.URL, rec, WithHttpTimeout(150*time.Millisecond))

	start := time.Now()
	got, err := cl.AllOpenPositions(context.Background(), 10)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("AllOpenPositions succeeded against a hanging server")
	}
	if !strings.Contains(err.Error(), "http do") {
		t.Errorf("err = %q, want it to contain %q", err, "http do")
	}
	if elapsed > time.Second {
		t.Errorf("call took %v, want ~150ms timeout", elapsed)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if _, ok := rec.find("http request failed"); !ok {
		t.Error("no error log record for the timed-out request")
	}
}

func TestAllOpenPositions_RateLimitExhausted(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return &serverReply{
			status:  http.StatusTooManyRequests,
			body:    `{"errors":[{"message":"rate limited"}]}`,
			headers: map[string]string{"Retry-After": "1"},
		}
	})
	cl := newTestClient(t, srv.URL, nil, WithMaxRetries(0))

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if err == nil {
		t.Fatal("AllOpenPositions succeeded although the server kept answering 429")
	}
	if !strings.Contains(err.Error(), "status 429") {
		t.Errorf("err = %q, want it to contain %q (429 body must stay readable)", err, "status 429")
	}
	if !errors.Is(err, domain.ErrGraphQLRateLimited) {
		t.Errorf("err = %v, want errors.Is(domain.ErrRateLimited)", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() != 1 {
		t.Errorf("server got %d requests, want 1 (no retries configured)", log.count())
	}
}

func TestAllOpenPositions_RateLimitRetrySucceeds(t *testing.T) {
	fixture := loadFixture(t, "positions_page.json")
	srv, log := graphqlServer(t, func(n int, _ GraphQLRequest) *serverReply {
		if n == 1 {
			return &serverReply{
				status:  http.StatusTooManyRequests,
				body:    "slow down",
				headers: map[string]string{"Retry-After": "1"},
			}
		}
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil, WithMaxRetries(1))

	start := time.Now()
	got, err := cl.AllOpenPositions(context.Background(), 100)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("AllOpenPositions: %v", err)
	}
	if len(got) != 10 {
		t.Errorf("got %d positions, want 10", len(got))
	}
	if log.count() != 2 {
		t.Errorf("server got %d requests, want 2", log.count())
	}
	if elapsed < time.Second {
		t.Errorf("call took %v, want >= 1s (Retry-After: 1 backoff ignored)", elapsed)
	}

	captured := log.all()
	if captured[0].Body == "" || captured[0].Body != captured[1].Body {
		t.Errorf("request body was not replayed: %q vs %q", captured[0].Body, captured[1].Body)
	}
}

func TestAllOpenPositions_RateLimitWaitCanceled(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return &serverReply{
			status:  http.StatusTooManyRequests,
			body:    "slow down",
			headers: map[string]string{"Retry-After": "5"},
		}
	})
	cl := newTestClient(t, srv.URL, nil, WithMaxRetries(3))

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	got, err := cl.AllOpenPositions(ctx, 10)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("AllOpenPositions succeeded although every reply was 429")
	}
	// The backoff wait is aborted by the caller's deadline.
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("call took %v, want the 5s backoff to be cut short by the context", elapsed)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() != 1 {
		t.Errorf("server got %d requests, want 1 (aborted during backoff)", log.count())
	}
}

func TestLoans_SinglePage(t *testing.T) {
	fixture := loadFixture(t, "all_loans.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.Loans(context.Background(), 100)
	if err != nil {
		t.Fatalf("Loans: %v", err)
	}

	if log.count() != 1 {
		t.Fatalf("server got %d requests, want 1", log.count())
	}
	req := log.decodeAll(t)[0]
	if req.Query != query("loans") {
		t.Errorf("sent query differs from the embedded loans document:\n%s", req.Query)
	}
	if limit := req.Variables["limit"]; limit != float64(100) {
		t.Errorf("variables.limit = %v, want 100", limit)
	}
	if _, ok := req.Variables["after"]; ok {
		t.Errorf("first page must not send \"after\", got %v", req.Variables["after"])
	}

	if len(got) != 17 {
		t.Fatalf("got %d loans, want 17", len(got))
	}

	first := got[0]
	if first.ChainId != 1 {
		t.Errorf("chainId = %d, want 1", first.ChainId)
	}
	if first.Pod != "0x09d8f45683690e2078fc374bf50823b809396055" {
		t.Errorf("pod = %s", first.Pod)
	}
	if first.Borrower != "0x76bcfe93d0ff470cb9461bba083f7427995b668c" {
		t.Errorf("borrower = %s", first.Borrower)
	}
	if first.Solver != "0x0af7c9f0962691e364b2640f16fcd3b9d86d9fcb" {
		t.Errorf("solver = %s", first.Solver)
	}
	if first.VenueBitmap != "3" {
		t.Errorf("venueBitmap = %q, want 3", first.VenueBitmap)
	}
	if first.Fee != "100000000000000000" {
		t.Errorf("fee = %s", first.Fee)
	}
	if first.FixedRate != "47800000000000000" {
		t.Errorf("fixedRate = %s", first.FixedRate)
	}
	if first.BondLltv != "900000000000000000" {
		t.Errorf("bondLltv = %s", first.BondLltv)
	}
	if int64(first.Maturity) != 1796957195 {
		t.Errorf("maturity = %d, want 1796957195", int64(first.Maturity))
	}
	if int64(first.Duration) != 2592000 {
		t.Errorf("duration = %d, want 2592000", int64(first.Duration))
	}
	if int64(first.OverduePeriod) != 86400 {
		t.Errorf("overduePeriod = %d, want 86400", int64(first.OverduePeriod))
	}
	if got := first.StartTimestamp(); got != 1796957195-2592000 {
		t.Errorf("StartTimestamp() = %d, want %d", got, 1796957195-2592000)
	}

	ct := first.CollateralToken
	if ct.Symbol != "WBTC" || ct.Decimals != 8 {
		t.Errorf("collateralToken = %s/%d, want WBTC/8", ct.Symbol, ct.Decimals)
	}
	if ct.PriceUsd == nil || *ct.PriceUsd != 59510.31065625 {
		t.Errorf("collateralToken.priceUsd = %v, want 59510.31065625", ct.PriceUsd)
	}
	dt := first.DebtToken
	if dt.Symbol != "USDC" || dt.Decimals != 6 {
		t.Errorf("debtToken = %s/%d, want USDC/6", dt.Symbol, dt.Decimals)
	}

	// Embedded position snapshot from the loans query.
	if first.Position == nil {
		t.Fatal("position is nil, want the embedded snapshot")
	}
	p := first.Position
	if p.Collateral != "0" || p.Debt != "0" || p.BondRequirement != "0" ||
		p.FixedLeg != "0" || p.Surplus != "0" {
		t.Errorf("position balances = %+v, want all zero", *p)
	}
	if p.Bond != "51352" {
		t.Errorf("position.bond = %s, want 51352", p.Bond)
	}
	if p.LastUpdate != "1794901619" {
		t.Errorf("position.lastUpdate = %s, want 1794901619", p.LastUpdate)
	}
	// All four status inputs are zero -> the loan is resolved regardless of time.
	if got := first.Status(1_000_000_000); got != models.PositionResolved {
		t.Errorf("Status() = %q, want %q", got, models.PositionResolved)
	}
}

func TestLoanById(t *testing.T) {
	fixture := loadFixture(t, "loan_by_id.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.LoanById(context.Background(), "  0x716C1D33577F2744315AEE3F26A4754E3D3D43F7  ")
	if err != nil {
		t.Fatalf("LoanById: %v", err)
	}

	if log.count() != 1 {
		t.Fatalf("server got %d requests, want 1", log.count())
	}
	req := log.decodeAll(t)[0]
	if req.Query != query("loan_by_id") {
		t.Errorf("sent query differs from the embedded loan_by_id document:\n%s", req.Query)
	}
	if chainID := req.Variables["chainId"]; chainID != float64(1) {
		t.Errorf("variables.chainId = %v, want 1", chainID)
	}
	if pod := req.Variables["pod"]; pod != "0x716c1d33577f2744315aee3f26a4754e3d3d43f7" {
		t.Errorf("variables.pod = %v, want lowercased trimmed pod", pod)
	}

	if got.Pod != "0x716c1d33577f2744315aee3f26a4754e3d3d43f7" {
		t.Errorf("pod = %s", got.Pod)
	}
	if got.Borrower != "0xb58c2633b4a0bd9ee391b4d077eaa977cae4149d" {
		t.Errorf("borrower = %s", got.Borrower)
	}
	if got.Fee != "100000000000000000" {
		t.Errorf("fee = %s", got.Fee)
	}
	if got.FixedRate != "46700000000000000" {
		t.Errorf("fixedRate = %s", got.FixedRate)
	}
	if int64(got.Maturity) != 1802939339 {
		t.Errorf("maturity = %d, want 1802939339", int64(got.Maturity))
	}
	if int64(got.Duration) != 7776000 || int64(got.OverduePeriod) != 86400 {
		t.Errorf("duration/overduePeriod = %d/%d, want 7776000/86400",
			int64(got.Duration), int64(got.OverduePeriod))
	}
	ct := got.CollateralToken
	if ct.Symbol != "cbBTC" || ct.Decimals != 8 {
		t.Errorf("collateralToken = %s/%d, want cbBTC/8", ct.Symbol, ct.Decimals)
	}

	if got.Position == nil {
		t.Fatal("position is nil")
	}
	p := got.Position
	if p.Collateral != "28305" || p.Debt != "3850000" || p.BondRequirement != "28918" {
		t.Errorf("position balances = %s/%s/%s, want 28305/3850000/28918",
			p.Collateral, p.Debt, p.BondRequirement)
	}
	// collateralIndex/debtIndex are selected by the query and must be parsed.
	if p.CollateralIndex != "1000204722971063520708158999" {
		t.Errorf("position.collateralIndex = %q", p.CollateralIndex)
	}
	if p.DebtIndex != "1260234703080154014128805884" {
		t.Errorf("position.debtIndex = %q", p.DebtIndex)
	}
	if p.Data != "0x" {
		t.Errorf("position.data = %q, want 0x", p.Data)
	}
	if p.LastUpdate != "1795163339" {
		t.Errorf("position.lastUpdate = %s, want 1795163339", p.LastUpdate)
	}
	// Open position before maturity -> active.
	if got := got.Status(1_800_000_000); got != models.PositionActive {
		t.Errorf("Status() = %q, want %q", got, models.PositionActive)
	}
}

func TestLoanById_NotFound(t *testing.T) {
	srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(`{"data":{"loan":null}}`)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.LoanById(context.Background(), "0xdeadbeef")
	if err == nil {
		t.Fatalf("LoanById() = %v, nil; want not-found error", got)
	}
	if !strings.Contains(err.Error(), "loan not found") {
		t.Errorf("err = %q, want it to contain %q", err, "loan not found")
	}
	if got != nil {
		t.Errorf("loan = %v, want nil on error", got)
	}
}

func TestLoan_Status(t *testing.T) {
	loan := models.Loan{Maturity: 1000, OverduePeriod: 100}

	for _, tc := range []struct {
		now  int64
		want models.PositionStatus
	}{
		{0, models.PositionActive},
		{999, models.PositionActive},
		{1000, models.PositionActive},
		{1001, models.PositionOverdue},
		{1100, models.PositionOverdue},
		{1101, models.PositionLiquidatable},
	} {
		if got := loan.Status(tc.now); got != tc.want {
			t.Errorf("nil position, now=%d: Status() = %q, want %q", tc.now, got, tc.want)
		}
	}

	// Zeroed balances mean resolved regardless of the clock.
	loan.Position = &models.Position{BondRequirement: "0", Debt: "0", FixedLeg: "0", Surplus: "0"}
	if got := loan.Status(999_999); got != models.PositionResolved {
		t.Errorf("resolved position: Status() = %q, want %q", got, models.PositionResolved)
	}

	// Non-zero balances fall back to the time-based rules.
	loan.Position = &models.Position{BondRequirement: "0", Debt: "1", FixedLeg: "0", Surplus: "0"}
	for _, tc := range []struct {
		now  int64
		want models.PositionStatus
	}{
		{1000, models.PositionActive},
		{1100, models.PositionOverdue},
		{1101, models.PositionLiquidatable},
	} {
		if got := loan.Status(tc.now); got != tc.want {
			t.Errorf("open position, now=%d: Status() = %q, want %q", tc.now, got, tc.want)
		}
	}
}

func TestAllHistoricalPositions(t *testing.T) {
	fixture := loadFixture(t, "positions_page.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllHistoricalPositions(context.Background(), 100)
	if err != nil {
		t.Fatalf("AllHistoricalPositions: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("historical_positions") {
		t.Errorf("sent query differs from the embedded historical_positions document:\n%s", req.Query)
	}
	// The historical query must not filter out resolved positions.
	if strings.Contains(req.Query, "bondRequirement_gt") {
		t.Errorf("historical query must not filter out resolved positions:\n%s", req.Query)
	}

	if len(got) != 10 {
		t.Fatalf("got %d positions, want 10", len(got))
	}
	if got[0].Pod != "0x1cbb98f550efe777dc86695f7e6373bdaa6e82ee" {
		t.Errorf("positions[0].pod = %s", got[0].Pod)
	}
	if got[9].Pod != "0xf21f5da7b520a3d2afdadab196e8be7ffb3b2792" {
		t.Errorf("positions[9].pod = %s", got[9].Pod)
	}
}

func TestPositionById(t *testing.T) {
	pos := models.Position{
		ChainId:         1,
		Pod:             "0xabc",
		Collateral:      "10",
		Debt:            "20",
		BondRequirement: "5",
		CollateralIndex: "111",
		DebtIndex:       "222",
		VenueId:         2,
		Data:            "0xbeef",
		LastUpdate:      "1795163339",
		VenueAdapter:    &models.VenueAdapter{VenueId: 2, Adapter: "0xadapter"},
		Loan:            models.Loan{ChainId: 1, Pod: "0xabc", Maturity: 1000, OverduePeriod: 100},
	}
	body := gqlBody(t, singlePositionResponse{Position: &pos})

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(body)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.PositionById(context.Background(), " 0xABC ")
	if err != nil {
		t.Fatalf("PositionById: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("position_by_id") {
		t.Errorf("sent query differs from the embedded position_by_id document:\n%s", req.Query)
	}
	if chainID := req.Variables["chainId"]; chainID != float64(1) {
		t.Errorf("variables.chainId = %v, want 1", chainID)
	}
	if pod := req.Variables["pod"]; pod != "0xabc" {
		t.Errorf("variables.pod = %v, want lowercased trimmed pod", pod)
	}

	if got.Pod != "0xabc" || got.Collateral != "10" || got.Debt != "20" {
		t.Errorf("position = %+v", got)
	}
	if got.CollateralIndex != "111" || got.DebtIndex != "222" {
		t.Errorf("indices = %q/%q, want 111/222", got.CollateralIndex, got.DebtIndex)
	}
	if got.VenueAdapter == nil || got.VenueAdapter.VenueId != 2 || got.VenueAdapter.Adapter != "0xadapter" {
		t.Errorf("venueAdapter = %+v, want venueId=2 adapter=0xadapter", got.VenueAdapter)
	}
	if got.Status(999) != models.PositionActive {
		t.Errorf("Status(999) = %q, want active", got.Status(999))
	}
}

func TestPositionById_NotFound(t *testing.T) {
	srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(`{"data":{"position":null}}`)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.PositionById(context.Background(), "0xdeadbeef")
	if err == nil {
		t.Fatalf("PositionById() = %v, nil; want not-found error", got)
	}
	if !strings.Contains(err.Error(), "position not found") {
		t.Errorf("err = %q, want it to contain %q", err, "position not found")
	}
	if got != nil {
		t.Errorf("position = %v, want nil on error", got)
	}
}

func TestPositionEvents(t *testing.T) {
	fixture := loadFixture(t, "position_events_by_pod.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.PositionEvents(context.Background(), " 0x716C1D33577F2744315AEE3F26A4754E3D3D43F7 ", 100)
	if err != nil {
		t.Fatalf("PositionEvents: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("position_events_by_pod") {
		t.Errorf("sent query differs from the embedded position_events_by_pod document:\n%s", req.Query)
	}
	if pod := req.Variables["pod"]; pod != "0x716c1d33577f2744315aee3f26a4754e3d3d43f7" {
		t.Errorf("variables.pod = %v, want lowercased trimmed pod", pod)
	}

	if len(got) != 1 {
		t.Fatalf("got %d events, want 1", len(got))
	}
	ev := got[0]
	if ev.Kind != models.EventKindTake {
		t.Errorf("kind = %q, want Take", ev.Kind)
	}
	if ev.Pod != "0x716c1d33577f2744315aee3f26a4754e3d3d43f7" {
		t.Errorf("pod = %s", ev.Pod)
	}
	if int64(ev.BlockNumber) != 26455116 || ev.LogIndex != 416 {
		t.Errorf("(block, logIndex) = (%d, %d), want (26455116, 416)", ev.BlockNumber, ev.LogIndex)
	}
	if int64(ev.Timestamp) != 1795163339 {
		t.Errorf("timestamp = %d, want 1795163339", int64(ev.Timestamp))
	}
	if ev.Collateral != "28305" || ev.Debt != "3850000" || ev.Bond != "28918" {
		t.Errorf("balances = %s/%s/%s, want 28305/3850000/28918", ev.Collateral, ev.Debt, ev.Bond)
	}
	if ev.CollateralIndex != "1000204722971063520708158999" {
		t.Errorf("collateralIndex = %q", ev.CollateralIndex)
	}
	if ev.Data != "0x" || ev.VenueID != 0 {
		t.Errorf("data/venueId = %q/%d, want 0x/0", ev.Data, ev.VenueID)
	}
	if int64(ev.LastUpdate) != 1795163339 {
		t.Errorf("lastUpdate = %d, want 1795163339", int64(ev.LastUpdate))
	}
}

func TestPositionEvents_SortsByBlockAndLogIndex(t *testing.T) {
	page := positionEventsResponse{PositionEvents: Page[models.PositionEvent]{
		TotalCount: 4,
		Items: []models.PositionEvent{
			{Pod: "pod-c", Kind: models.EventKindRepay, BlockNumber: 20, LogIndex: 1, BondRequirement: "7"},
			{Pod: "pod-a", Kind: models.EventKindTake, BlockNumber: 10, LogIndex: 5},
			{Pod: "pod-d", Kind: models.EventKindEscape, BlockNumber: 30, LogIndex: 0},
			{Pod: "pod-b", Kind: models.EventKindLiquidate, BlockNumber: 10, LogIndex: 2},
		},
	}}
	body := gqlBody(t, page)

	srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(body)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.PositionEvents(context.Background(), "0xpod", 10)
	if err != nil {
		t.Fatalf("PositionEvents: %v", err)
	}

	wantPods := []string{"pod-b", "pod-a", "pod-c", "pod-d"}
	if len(got) != len(wantPods) {
		t.Fatalf("got %d events, want %d", len(got), len(wantPods))
	}
	for i, pod := range wantPods {
		if got[i].Pod != pod {
			t.Errorf("events[%d].pod = %s, want %s", i, got[i].Pod, pod)
		}
	}
	if got[2].BondRequirement != "7" {
		t.Errorf("bondRequirement = %q, want 7 (must be selected by the query)", got[2].BondRequirement)
	}
}

func TestLiquidations(t *testing.T) {
	fixture := loadFixture(t, "position_events_by_kind.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.Liquidations(context.Background(), 100)
	if err != nil {
		t.Fatalf("Liquidations: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("position_events_by_kinds") {
		t.Errorf("sent query differs from the embedded position_events_by_kinds document:\n%s", req.Query)
	}
	kinds, ok := req.Variables["kinds"].([]interface{})
	if !ok {
		t.Fatalf("variables.kinds = %v (%T), want a list", req.Variables["kinds"], req.Variables["kinds"])
	}
	wantKinds := []string{"Liquidate", "LiquidateBond", "Rebase"}
	if len(kinds) != len(wantKinds) {
		t.Fatalf("variables.kinds = %v, want %v", kinds, wantKinds)
	}
	for i, want := range wantKinds {
		if kinds[i] != want {
			t.Errorf("variables.kinds[%d] = %v, want %q", i, kinds[i], want)
		}
	}

	if len(got) != 17 {
		t.Fatalf("got %d events, want 17", len(got))
	}
	// Strict chain order by (blockNumber, logIndex).
	for i := 1; i < len(got); i++ {
		prev, cur := got[i-1], got[i]
		if cur.BlockNumber < prev.BlockNumber ||
			(cur.BlockNumber == prev.BlockNumber && cur.LogIndex < prev.LogIndex) {
			t.Fatalf("events not sorted at %d: (%d,%d) after (%d,%d)",
				i, cur.BlockNumber, cur.LogIndex, prev.BlockNumber, prev.LogIndex)
		}
	}
	if int64(got[0].BlockNumber) != 26383119 || got[0].LogIndex != 263 {
		t.Errorf("events[0] = (%d,%d), want (26383119,263)", got[0].BlockNumber, got[0].LogIndex)
	}
	if int64(got[16].BlockNumber) != 26455116 || got[16].LogIndex != 416 {
		t.Errorf("events[16] = (%d,%d), want (26455116,416)", got[16].BlockNumber, got[16].LogIndex)
	}
}

func TestSortPositionEvents(t *testing.T) {
	events := []models.PositionEvent{
		{BlockNumber: 20, LogIndex: 1},
		{BlockNumber: 10, LogIndex: 5},
		{BlockNumber: 10, LogIndex: 2},
		{BlockNumber: 10, LogIndex: 2},
		{BlockNumber: 3, LogIndex: 9},
	}
	sortPositionEvents(events)

	want := []struct {
		block int64
		log   int
	}{{3, 9}, {10, 2}, {10, 2}, {10, 5}, {20, 1}}
	for i, w := range want {
		if int64(events[i].BlockNumber) != w.block || events[i].LogIndex != w.log {
			t.Errorf("events[%d] = (%d,%d), want (%d,%d)",
				i, events[i].BlockNumber, events[i].LogIndex, w.block, w.log)
		}
	}
}

func TestAllPositionHealths(t *testing.T) {
	fixture := loadFixture(t, "all_position_health.json")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(fixture)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllPositionHealths(context.Background(), 100)
	if err != nil {
		t.Fatalf("AllPositionHealths: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("position_healths") {
		t.Errorf("sent query differs from the embedded position_healths document:\n%s", req.Query)
	}
	if limit := req.Variables["limit"]; limit != float64(100) {
		t.Errorf("variables.limit = %v, want 100", limit)
	}

	if len(got) != 10 {
		t.Fatalf("got %d health rows, want 10", len(got))
	}
	first := got[0]
	if first.ChainID != 1 || first.Pod != "0x1cbb98f550efe777dc86695f7e6373bdaa6e82ee" {
		t.Errorf("first row = chainId %d pod %s", first.ChainID, first.Pod)
	}
	if int64(first.LiquidatableAt) != 1802243964 {
		t.Errorf("liquidatableAt = %d, want 1802243964", int64(first.LiquidatableAt))
	}
	if first.BondHealthFactor == nil || *first.BondHealthFactor != 175.52503793626704 {
		t.Errorf("bondHealthFactor = %v, want 175.52503793626704", first.BondHealthFactor)
	}
	if first.VenueLiquidated {
		t.Error("venueLiquidated = true, want false")
	}
	if int64(first.UpdatedAt) != 1795577603 {
		t.Errorf("updatedAt = %d, want 1795577603", int64(first.UpdatedAt))
	}

	last := got[9]
	if last.BondHealthFactor != nil {
		t.Errorf("bondHealthFactor = %v, want nil for a null value", *last.BondHealthFactor)
	}
	if last.Pod != "0xf21f5da7b520a3d2afdadab196e8be7ffb3b2792" {
		t.Errorf("last pod = %s", last.Pod)
	}
}

func TestLiquidationCandidates(t *testing.T) {
	page := positionHealthsResponse{PositionHealths: Page[models.PositionHealth]{
		TotalCount: 2,
		Items: []models.PositionHealth{
			{ChainID: 1, Pod: "pod-a", LiquidatableAt: 100, BondHealthFactor: floatPtr(1.01), UpdatedAt: 50},
			{ChainID: 1, Pod: "pod-b", LiquidatableAt: 200, VenueLiquidated: true, UpdatedAt: 60},
		},
	}}
	body := gqlBody(t, page)

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(body)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.LiquidationCandidates(context.Background(), 1.05, 1795577603, 50)
	if err != nil {
		t.Fatalf("LiquidationCandidates: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("liquidation_candidates") {
		t.Errorf("sent query differs from the embedded liquidation_candidates document:\n%s", req.Query)
	}
	if mf := req.Variables["maxBondHealthFactor"]; mf != 1.05 {
		t.Errorf("variables.maxBondHealthFactor = %v, want 1.05", mf)
	}
	if now := req.Variables["now"]; now != "1795577603" {
		t.Errorf("variables.now = %v (%T), want BigInt string \"1795577603\"", now, now)
	}
	if limit := req.Variables["limit"]; limit != float64(50) {
		t.Errorf("variables.limit = %v, want 50", limit)
	}

	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2", len(got))
	}
	if got[0].Pod != "pod-a" || got[0].BondHealthFactor == nil || *got[0].BondHealthFactor != 1.01 {
		t.Errorf("row 0 = %+v", got[0])
	}
	if got[1].Pod != "pod-b" || !got[1].VenueLiquidated || got[1].BondHealthFactor != nil {
		t.Errorf("row 1 = %+v", got[1])
	}
}

func floatPtr(f float64) *float64 { return &f }

func TestBlmParams(t *testing.T) {
	var param models.BlmParam
	param.Slope = "50000000000000000"
	param.Intercept = "100000000000000000"
	param.Blm.Address = "0xblmaddress"
	param.Token = models.Token{Address: "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48", Symbol: "USDC", Decimals: 6}
	page := blmParamsResponse{BlmParams: Page[models.BlmParam]{TotalCount: 1, Items: []models.BlmParam{param}}}
	body := gqlBody(t, page)

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(body)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.BlmParams(context.Background(), 10)
	if err != nil {
		t.Fatalf("BlmParams: %v", err)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("blm_params") {
		t.Errorf("sent query differs from the embedded blm_params document:\n%s", req.Query)
	}
	if limit := req.Variables["limit"]; limit != float64(10) {
		t.Errorf("variables.limit = %v, want 10", limit)
	}

	if len(got) != 1 {
		t.Fatalf("got %d params, want 1", len(got))
	}
	gp := got[0]
	if gp.Slope != "50000000000000000" || gp.Intercept != "100000000000000000" {
		t.Errorf("slope/intercept = %s/%s", gp.Slope, gp.Intercept)
	}
	if gp.Blm.Address != "0xblmaddress" {
		t.Errorf("blm.address = %q", gp.Blm.Address)
	}
	if gp.Token.Symbol != "USDC" || gp.Token.Decimals != 6 {
		t.Errorf("token = %s/%d, want USDC/6", gp.Token.Symbol, gp.Token.Decimals)
	}
}

func TestValidLimit(t *testing.T) {
	c := new(Client)
	for _, tc := range []struct {
		in, want int
	}{
		{-10, 1},
		{0, 1},
		{1, 1},
		{100, 100},
		{MaxGraphQLLimit, MaxGraphQLLimit},
		{MaxGraphQLLimit + 1, MaxGraphQLLimit},
		{100_000, MaxGraphQLLimit},
	} {
		if got := c.validLimit(tc.in); got != tc.want {
			t.Errorf("validLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestJSONInt64(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{`1802157563`, 1802157563, false},
		{`"1802157563"`, 1802157563, false},
		{`"0"`, 0, false},
		{`"7776000"`, 7776000, false},
		{`-42`, -42, false},
		{`"-42"`, -42, false},
		{`"abc"`, 0, true},
		{`""`, 0, true},
		{``, 0, true},
		{`1.5`, 0, true},
	}

	for _, tc := range tests {
		var n models.JSONInt64
		err := n.UnmarshalJSON([]byte(tc.in))
		if tc.wantErr {
			if err == nil {
				t.Errorf("UnmarshalJSON(%s) = %d, nil; want error", tc.in, int64(n))
			}
			continue
		}
		if err != nil {
			t.Errorf("UnmarshalJSON(%s): %v", tc.in, err)
			continue
		}
		if int64(n) != tc.want {
			t.Errorf("UnmarshalJSON(%s) = %d, want %d", tc.in, int64(n), tc.want)
		}
	}
}

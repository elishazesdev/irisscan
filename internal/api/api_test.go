package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"
)

// Sample mainnet pod addresses (lowercase form used throughout the API).
const (
	podA = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	podB = "0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	podC = "0xcccccccccccccccccccccccccccccccccccccccc"
)

// mockStore is a function-backed Store: each test sets only the methods it
// exercises; unset methods return zero values.
type mockStore struct {
	statusCounts     func(ctx context.Context, chainID int32) (models.StatusCounts, error)
	listPods         func(ctx context.Context, chainID int32, status string, limit int, hasCursor bool, afterStateBlock int64, afterPod string) ([]models.PodUpsert, bool, error)
	getPod           func(ctx context.Context, chainID int32, pod string) (*models.PodUpsert, *models.PodHealth, error)
	podByIdFull      func(ctx context.Context, chainID int32, pod string) (*models.PodCard, error)
	listPodEvents    func(ctx context.Context, chainID int32, pod string, limit int, hasCursor bool, afterBlock int64, afterLogIndex int32) ([]models.EventRow, bool, error)
	latestPodHealth  func(ctx context.Context, chainID int32, candidateOnly bool, limit int, hasCursor bool, afterPod string) ([]models.PodHealth, bool, error)
	podHealthHistory func(ctx context.Context, chainID int32, pod string, from, to *int64, limit int) ([]models.PodHealth, error)
	statusBreakdown  func(ctx context.Context, chainID int32) (map[string]int64, error)
	exposureSplit    func(ctx context.Context, chainID int32) (models.ExposureSplit, error)
	podHealthByPods  func(ctx context.Context, chainID int32, pods []string) (map[string]models.PodHealth, error)

	venueStateByPods   func(ctx context.Context, chainID int32, pods []string) (map[string]models.VenueStateLatest, error)
	marketByHash       func(ctx context.Context, chainID int32, dataHash string) (*models.MarketRegistry, error)
	podAnalyticsByPods func(ctx context.Context, chainID int32, pods []string) (map[string]models.PodAnalytics, error)
}

func (m *mockStore) StatusCounts(ctx context.Context, chainID int32) (models.StatusCounts, error) {
	if m.statusCounts == nil {
		return models.StatusCounts{}, nil
	}
	return m.statusCounts(ctx, chainID)
}

func (m *mockStore) ListPods(ctx context.Context, chainID int32, status string, limit int, hasCursor bool, afterStateBlock int64, afterPod string) ([]models.PodUpsert, bool, error) {
	if m.listPods == nil {
		return nil, false, nil
	}
	return m.listPods(ctx, chainID, status, limit, hasCursor, afterStateBlock, afterPod)
}

func (m *mockStore) GetPod(ctx context.Context, chainID int32, pod string) (*models.PodUpsert, *models.PodHealth, error) {
	if m.getPod == nil {
		return nil, nil, nil
	}
	return m.getPod(ctx, chainID, pod)
}

func (m *mockStore) PodByIdFull(ctx context.Context, chainID int32, pod string) (*models.PodCard, error) {
	if m.podByIdFull == nil {
		return nil, nil
	}
	return m.podByIdFull(ctx, chainID, pod)
}

func (m *mockStore) ListPodEvents(ctx context.Context, chainID int32, pod string, limit int, hasCursor bool, afterBlock int64, afterLogIndex int32) ([]models.EventRow, bool, error) {
	if m.listPodEvents == nil {
		return nil, false, nil
	}
	return m.listPodEvents(ctx, chainID, pod, limit, hasCursor, afterBlock, afterLogIndex)
}

func (m *mockStore) LatestPodHealth(ctx context.Context, chainID int32, candidateOnly bool, limit int, hasCursor bool, afterPod string) ([]models.PodHealth, bool, error) {
	if m.latestPodHealth == nil {
		return nil, false, nil
	}
	return m.latestPodHealth(ctx, chainID, candidateOnly, limit, hasCursor, afterPod)
}

func (m *mockStore) PodHealthHistory(ctx context.Context, chainID int32, pod string, from, to *int64, limit int) ([]models.PodHealth, error) {
	if m.podHealthHistory == nil {
		return nil, nil
	}
	return m.podHealthHistory(ctx, chainID, pod, from, to, limit)
}

func (m *mockStore) StatusBreakdown(ctx context.Context, chainID int32) (map[string]int64, error) {
	if m.statusBreakdown == nil {
		return map[string]int64{}, nil
	}
	return m.statusBreakdown(ctx, chainID)
}

func (m *mockStore) ExposureSplit(ctx context.Context, chainID int32) (models.ExposureSplit, error) {
	if m.exposureSplit == nil {
		return models.ExposureSplit{}, nil
	}
	return m.exposureSplit(ctx, chainID)
}

func (m *mockStore) PodHealthByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodHealth, error) {
	if m.podHealthByPods == nil {
		return map[string]models.PodHealth{}, nil
	}
	return m.podHealthByPods(ctx, chainID, pods)
}

func (m *mockStore) VenueStateByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.VenueStateLatest, error) {
	if m.venueStateByPods == nil {
		return map[string]models.VenueStateLatest{}, nil
	}
	return m.venueStateByPods(ctx, chainID, pods)
}

func (m *mockStore) MarketByHash(ctx context.Context, chainID int32, dataHash string) (*models.MarketRegistry, error) {
	if m.marketByHash == nil {
		return nil, nil
	}
	return m.marketByHash(ctx, chainID, dataHash)
}

func (m *mockStore) PodAnalyticsByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodAnalytics, error) {
	if m.podAnalyticsByPods == nil {
		return map[string]models.PodAnalytics{}, nil
	}
	return m.podAnalyticsByPods(ctx, chainID, pods)
}

// nopWriter swallows log output so tests stay quiet.
type nopWriter struct{}

func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(nopWriter{}, nil))
}

// newTestServer builds a Server on chain 1 with a quiet logger; an empty
// Config gets the defaults the server requires (session name and key, gin test
// mode) plus the default CORS origins. Tests that render HTML pass
// Mode: ModeRelease so the templates come from the embedded irisscan.FS
// (the dev loader reads views/ relative to the process cwd, which is this
// package during `go test`).
func newTestServer(store Store, oracle VenueIndices, cfg Config) *Server {
	if cfg.CORSOrigins == nil {
		cfg.CORSOrigins = []string{"*"}
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "irisscan-test"
	}
	if cfg.SecretKey == "" {
		// 37 bytes: release mode refuses to start below 32, and the HTML
		// tests run the server in release (embedded templates).
		cfg.SecretKey = "test-secret-key-0123456789-0123456789"
	}
	if cfg.Mode == "" {
		cfg.Mode = string(ModeTest)
	}
	return New(store, oracle, cfg, 1, quietLogger())
}

func do(s *Server, target string) *httptest.ResponseRecorder {
	return doReq(s, httptest.NewRequest(http.MethodGet, target, nil))
}

func doReq(s *Server, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func assertJSONContentType(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != contentTypeJSON {
		t.Fatalf("Content-Type = %q, want %q", got, contentTypeJSON)
	}
}

// decodeEnvelope asserts the standard list envelope (200, JSON content type,
// "items" an array, "next_cursor" present) and returns the items plus the
// decoded cursor (nil = JSON null).
func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) ([]map[string]any, *string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body is not an object: %v; body = %s", err, rec.Body.String())
	}
	itemsJSON, ok := raw["items"]
	if !ok {
		t.Fatalf("missing items key: %s", rec.Body.String())
	}
	nextJSON, ok := raw["next_cursor"]
	if !ok {
		t.Fatalf("missing next_cursor key: %s", rec.Body.String())
	}
	var items []map[string]any
	if err := json.Unmarshal(itemsJSON, &items); err != nil {
		t.Fatalf("items is not an array: %v; body = %s", err, rec.Body.String())
	}
	var next *string
	if err := json.Unmarshal(nextJSON, &next); err != nil {
		t.Fatalf("next_cursor is not a string or null: %v; body = %s", err, rec.Body.String())
	}
	return items, next
}

// decodeObject asserts a 200 bare-object response and returns it raw.
func decodeObject(t *testing.T, rec *httptest.ResponseRecorder) map[string]json.RawMessage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body is not an object: %v; body = %s", err, rec.Body.String())
	}
	return raw
}

// gotError is the message part of the standard error body.
type gotError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// assertError checks status, content type and the error body shape, and
// returns the decoded error for further assertions.
func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) gotError {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, status, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	var body struct {
		Error gotError `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not the standard shape: %v; body = %s", err, rec.Body.String())
	}
	if body.Error.Code != code {
		t.Fatalf("error code = %q, want %q; body = %s", body.Error.Code, code, rec.Body.String())
	}
	if body.Error.Message == "" {
		t.Fatal("error message is empty")
	}
	return body.Error
}

func f64p(v float64) *float64 { return &v }
func strp(v string) *string   { return &v }
func boolp(v bool) *bool      { return &v }

func TestStatusHandler(t *testing.T) {
	store := &mockStore{
		statusCounts: func(_ context.Context, chainID int32) (models.StatusCounts, error) {
			if chainID != 1 {
				t.Errorf("chainID = %d, want 1", chainID)
			}
			return models.StatusCounts{
				CursorBlock:     1000,
				CursorUpdatedAt: time.Unix(1_700_000_000, 0).UTC(),
				LastEventBlock:  990,
				Events:          42,
				Pods:            7,
			}, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	before := time.Now().Unix()
	rec := do(srv, "/v1/status")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)

	var got StatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if got.CursorBlock != 1000 || got.LastEventBlock != 990 {
		t.Fatalf("cursor/last blocks = %d/%d, want 1000/990", got.CursorBlock, got.LastEventBlock)
	}
	if got.CursorUpdatedAt != "2023-11-14T22:13:20Z" {
		t.Fatalf("cursor_updated_at = %q, want RFC3339", got.CursorUpdatedAt)
	}
	if got.CursorAgeSeconds <= 0 {
		t.Fatalf("cursor_age_seconds = %d, want > 0 (cursor from 2023 is old)", got.CursorAgeSeconds)
	}
	if strings.Contains(rec.Body.String(), "lag_blocks") {
		t.Fatalf("response still contains lag_blocks: %s", rec.Body.String())
	}
	if got.Events != 42 || got.Pods != 7 {
		t.Fatalf("events/pods = %d/%d, want 42/7", got.Events, got.Pods)
	}
	if got.ServerTime < before || got.ServerTime > time.Now().Unix() {
		t.Fatalf("server_time = %d, want ~now", got.ServerTime)
	}
	if got.StartedAt == 0 || got.StartedAt > got.ServerTime {
		t.Fatalf("started_at = %d, want non-zero and <= server_time", got.StartedAt)
	}
}

func TestPodsList(t *testing.T) {
	var gotStatus string
	var gotLimit int
	var gotHasCursor bool
	store := &mockStore{
		listPods: func(_ context.Context, chainID int32, status string, limit int, hasCursor bool, _ int64, _ string) ([]models.PodUpsert, bool, error) {
			if chainID != 1 {
				t.Errorf("chainID = %d, want 1", chainID)
			}
			gotStatus, gotLimit, gotHasCursor = status, limit, hasCursor
			return []models.PodUpsert{
				{Pod: podA, Borrower: strings.ToUpper(podB), Status: "active", StateBlock: 300, Debt: "123", Collateral: "456"},
				{Pod: podB, Status: "active", StateBlock: 200, Debt: "0"},
			}, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items, next := decodeEnvelope(t, do(srv, "/v1/pods?status=active&limit=10"))
	if gotStatus != "active" || gotLimit != 10 || gotHasCursor {
		t.Fatalf("store args = (status %q, limit %d, hasCursor %v), want (active, 10, false)", gotStatus, gotLimit, gotHasCursor)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if next != nil {
		t.Fatalf("next_cursor = %q, want null when hasMore=false", *next)
	}
	// numeric(78,0) values must be JSON strings, not numbers.
	if debt, ok := items[0]["debt"].(string); !ok || debt != "123" {
		t.Fatalf("debt = %#v, want string \"123\"", items[0]["debt"])
	}
	// Addresses are lowercased on output.
	if items[0]["borrower"] != any(podB) {
		t.Fatalf("borrower = %v, want %q", items[0]["borrower"], podB)
	}
	if items[0]["status"] != any("active") {
		t.Fatalf("status = %v, want active", items[0]["status"])
	}
}

func TestPodsListPagination(t *testing.T) {
	page1 := []models.PodUpsert{
		{Pod: podA, StateBlock: 300},
		{Pod: podB, StateBlock: 200},
	}
	page2 := []models.PodUpsert{{Pod: podC, StateBlock: 100}}
	type call struct {
		hasCursor bool
		block     int64
		pod       string
	}
	var calls []call
	store := &mockStore{
		listPods: func(_ context.Context, _ int32, _ string, _ int, hasCursor bool, block int64, pod string) ([]models.PodUpsert, bool, error) {
			calls = append(calls, call{hasCursor, block, pod})
			if !hasCursor {
				return page1, true, nil
			}
			return page2, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items1, next1 := decodeEnvelope(t, do(srv, "/v1/pods?limit=2"))
	if next1 == nil {
		t.Fatal("first page: next_cursor = null, want a cursor when hasMore=true")
	}
	if len(items1) != 2 || items1[0]["pod"] != any(podA) || items1[1]["pod"] != any(podB) {
		t.Fatalf("first page = %v, want [%s %s] in order", items1, podA, podB)
	}

	items2, next2 := decodeEnvelope(t, do(srv, "/v1/pods?limit=2&cursor="+*next1))
	if next2 != nil {
		t.Fatalf("second page: next_cursor = %q, want null", *next2)
	}
	if len(items2) != 1 || items2[0]["pod"] != any(podC) {
		t.Fatalf("second page = %v, want [%s]", items2, podC)
	}
	if items2[0]["pod"] == items1[0]["pod"] {
		t.Fatal("second page repeats the first page")
	}

	if len(calls) != 2 {
		t.Fatalf("store called %d times, want 2", len(calls))
	}
	if calls[0].hasCursor {
		t.Fatal("first request must not carry a cursor")
	}
	if !calls[1].hasCursor || calls[1].block != 200 || calls[1].pod != podB {
		t.Fatalf("second request keyset = %+v, want (hasCursor, 200, %s) — the LAST item of page 1", calls[1], podB)
	}
}

func TestPodsListValidation(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	cases := []struct {
		name    string
		target  string
		wantMsg string
	}{
		{"cursor not base64", "/v1/pods?cursor=@@@", "invalid cursor"},
		{"cursor wrong part count", "/v1/pods?cursor=" + encodeCursor("only-one-part"), "invalid cursor"},
		{"cursor non-numeric key", "/v1/pods?cursor=" + encodeCursor("notanumber", podA), "invalid cursor"},
		{"limit not a number", "/v1/pods?limit=abc", ""},
		{"limit above max", "/v1/pods?limit=9999", ""},
		{"limit zero", "/v1/pods?limit=0", ""},
		{"unknown status", "/v1/pods?status=bogus", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := assertError(t, do(srv, tc.target), http.StatusBadRequest, codeBadRequest)
			if tc.wantMsg != "" && e.Message != tc.wantMsg {
				t.Fatalf("message = %q, want %q", e.Message, tc.wantMsg)
			}
		})
	}
}

func TestPodCard(t *testing.T) {
	var gotPod string
	store := &mockStore{
		getPod: func(_ context.Context, chainID int32, pod string) (*models.PodUpsert, *models.PodHealth, error) {
			if chainID != 1 {
				t.Errorf("chainID = %d, want 1", chainID)
			}
			gotPod = pod
			return &models.PodUpsert{
				Pod:        pod,
				Borrower:   strings.ToUpper(podB),
				Status:     "active",
				Debt:       "123",
				Collateral: "456",
				StateBlock: 300,
				OpenedTx:   make([]byte, 32),
			}, &models.PodHealth{
				Pod:              pod,
				Debt:             "123",
				BondHealthFactor: nil, // → JSON null
				VenueLiquidated:  nil, // → JSON null
				Candidate:        true,
				CandidateReasons: nil, // → [] not null
				SnapshotAt:       time.Unix(1_700_000_000, 0).UTC(),
			}, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	// The path address is upper-case: it must be normalized before the store call.
	rec := do(srv, "/v1/pods/0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	raw := decodeObject(t, rec)
	if gotPod != podA {
		t.Fatalf("store received pod %q, want normalized %q", gotPod, podA)
	}

	var debt string
	if err := json.Unmarshal(raw["debt"], &debt); err != nil || debt != "123" {
		t.Fatalf("debt = %s (err %v), want JSON string \"123\"", raw["debt"], err)
	}
	var openedTx string
	if err := json.Unmarshal(raw["opened_tx"], &openedTx); err != nil || !strings.HasPrefix(openedTx, "0x") || len(openedTx) != 66 {
		t.Fatalf("opened_tx = %s, want 0x + 64 hex chars", raw["opened_tx"])
	}
	var borrower string
	if err := json.Unmarshal(raw["borrower"], &borrower); err != nil || borrower != podB {
		t.Fatalf("borrower = %s, want %q", raw["borrower"], podB)
	}

	var health map[string]json.RawMessage
	if err := json.Unmarshal(raw["health"], &health); err != nil {
		t.Fatalf("health is not an object: %v", err)
	}
	if string(health["bond_health_factor"]) != "null" {
		t.Fatalf("bond_health_factor = %s, want null", health["bond_health_factor"])
	}
	if string(health["venue_liquidated"]) != "null" {
		t.Fatalf("venue_liquidated = %s, want null", health["venue_liquidated"])
	}
	if string(health["candidate_reasons"]) != "[]" {
		t.Fatalf("candidate_reasons = %s, want []", health["candidate_reasons"])
	}
	if string(health["snapshot_at"]) != `"2023-11-14T22:13:20Z"` {
		t.Fatalf("snapshot_at = %s, want RFC3339", health["snapshot_at"])
	}
}

func TestPodCardNotFound(t *testing.T) {
	store := &mockStore{
		getPod: func(_ context.Context, _ int32, _ string) (*models.PodUpsert, *models.PodHealth, error) {
			return nil, nil, nil // pod does not exist
		},
	}
	srv := newTestServer(store, nil, Config{})

	e := assertError(t, do(srv, "/v1/pods/"+podA), http.StatusNotFound, codeNotFound)
	if e.Message != "pod not found" {
		t.Fatalf("message = %q, want %q", e.Message, "pod not found")
	}
}

func TestPodCardInvalidAddress(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	for _, target := range []string{
		"/v1/pods/nothex",
		"/v1/pods/0x123",
		"/v1/pods/" + podA + "ff", // 44 chars
		"/v1/pods/nothex/health",
		"/v1/pods/nothex/events",
		"/v1/health/nothex/history",
	} {
		e := assertError(t, do(srv, target), http.StatusBadRequest, codeBadRequest)
		if !strings.Contains(e.Message, "invalid address") {
			t.Fatalf("%s: message = %q, want invalid address", target, e.Message)
		}
	}
}

func TestPodHealthEndpoint(t *testing.T) {
	t.Run("freshest snapshot", func(t *testing.T) {
		store := &mockStore{
			getPod: func(_ context.Context, _ int32, pod string) (*models.PodUpsert, *models.PodHealth, error) {
				return &models.PodUpsert{Pod: pod}, &models.PodHealth{
					Pod:              pod,
					Debt:             "123",
					BondHealthFactor: f64p(1.5),
					VenueLiquidated:  boolp(true),
					SnapshotAt:       time.Unix(1_700_000_000, 0).UTC(),
				}, nil
			},
		}
		srv := newTestServer(store, nil, Config{})
		raw := decodeObject(t, do(srv, "/v1/pods/"+podA+"/health"))
		var health map[string]json.RawMessage
		if err := json.Unmarshal(raw["health"], &health); err != nil {
			t.Fatalf("health is not an object: %v", err)
		}
		var factor float64
		if err := json.Unmarshal(health["bond_health_factor"], &factor); err != nil || factor != 1.5 {
			t.Fatalf("bond_health_factor = %s (err %v), want 1.5", health["bond_health_factor"], err)
		}
		var liquidated bool
		if err := json.Unmarshal(health["venue_liquidated"], &liquidated); err != nil || !liquidated {
			t.Fatalf("venue_liquidated = %s, want true", health["venue_liquidated"])
		}
	})

	t.Run("null when pod has no snapshot", func(t *testing.T) {
		store := &mockStore{
			getPod: func(_ context.Context, _ int32, pod string) (*models.PodUpsert, *models.PodHealth, error) {
				return &models.PodUpsert{Pod: pod}, nil, nil
			},
		}
		srv := newTestServer(store, nil, Config{})
		raw := decodeObject(t, do(srv, "/v1/pods/"+podA+"/health"))
		if string(raw["health"]) != "null" {
			t.Fatalf("health = %s, want null", raw["health"])
		}
	})

	t.Run("404 when pod missing", func(t *testing.T) {
		store := &mockStore{
			getPod: func(_ context.Context, _ int32, _ string) (*models.PodUpsert, *models.PodHealth, error) {
				return nil, nil, nil
			},
		}
		srv := newTestServer(store, nil, Config{})
		assertError(t, do(srv, "/v1/pods/"+podA+"/health"), http.StatusNotFound, codeNotFound)
	})
}

func TestPodEvents(t *testing.T) {
	var gotPod string
	var gotLimit int
	store := &mockStore{
		listPodEvents: func(_ context.Context, _ int32, pod string, limit int, _ bool, _ int64, _ int32) ([]models.EventRow, bool, error) {
			gotPod, gotLimit = pod, limit
			return []models.EventRow{{
				BlockNumber: 100,
				LogIndex:    3,
				Pod:         strings.ToUpper(podA),
				Emitter:     "iris",
				Kind:        "Take",
				Timestamp:   1_700_000_000,
				Debt:        strp("123"),
				Collateral:  nil, // nullable numeric → JSON null
				TxHash:      make([]byte, 32),
			}}, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items, next := decodeEnvelope(t, do(srv, "/v1/pods/"+podA+"/events?limit=5"))
	if gotPod != podA || gotLimit != 5 {
		t.Fatalf("store args = (%q, %d), want (%q, 5)", gotPod, gotLimit, podA)
	}
	if next != nil {
		t.Fatalf("next_cursor = %q, want null", *next)
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	if items[0]["kind"] != any("Take") || items[0]["emitter"] != any("iris") {
		t.Fatalf("kind/emitter = %v/%v, want Take/iris", items[0]["kind"], items[0]["emitter"])
	}
	if items[0]["pod"] != any(podA) {
		t.Fatalf("pod = %v, want %q (lowercased)", items[0]["pod"], podA)
	}
	if debt, ok := items[0]["debt"].(string); !ok || debt != "123" {
		t.Fatalf("debt = %#v, want string \"123\"", items[0]["debt"])
	}
	if items[0]["collateral"] != nil {
		t.Fatalf("collateral = %v, want null", items[0]["collateral"])
	}
}

func TestPodEventsPagination(t *testing.T) {
	page1 := []models.EventRow{
		{BlockNumber: 200, LogIndex: 9, Pod: podA, Kind: "Repay"},
		{BlockNumber: 100, LogIndex: 5, Pod: podA, Kind: "Take"},
	}
	page2 := []models.EventRow{{BlockNumber: 50, LogIndex: 1, Pod: podA, Kind: "Take"}}
	type call struct {
		hasCursor bool
		block     int64
		logIndex  int32
	}
	var calls []call
	store := &mockStore{
		listPodEvents: func(_ context.Context, _ int32, _ string, _ int, hasCursor bool, block int64, logIndex int32) ([]models.EventRow, bool, error) {
			calls = append(calls, call{hasCursor, block, logIndex})
			if !hasCursor {
				return page1, true, nil
			}
			return page2, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items1, next1 := decodeEnvelope(t, do(srv, "/v1/pods/"+podA+"/events?limit=2"))
	if next1 == nil {
		t.Fatal("first page: next_cursor = null, want a cursor")
	}
	items2, next2 := decodeEnvelope(t, do(srv, "/v1/pods/"+podA+"/events?limit=2&cursor="+*next1))
	if next2 != nil {
		t.Fatalf("second page: next_cursor = %q, want null", *next2)
	}
	if len(items1) != 2 || len(items2) != 1 {
		t.Fatalf("page sizes = %d, %d; want 2, 1", len(items1), len(items2))
	}
	if items2[0]["block_number"] != any(float64(50)) {
		t.Fatalf("second page block_number = %v, want 50", items2[0]["block_number"])
	}
	if len(calls) != 2 || !calls[1].hasCursor || calls[1].block != 100 || calls[1].logIndex != 5 {
		t.Fatalf("second request keyset = %+v, want (hasCursor, 100, 5)", calls)
	}

	// Invalid event cursors are 400.
	assertError(t, do(srv, "/v1/pods/"+podA+"/events?cursor=@@@"), http.StatusBadRequest, codeBadRequest)
	assertError(t, do(srv, "/v1/pods/"+podA+"/events?cursor="+encodeCursor("x")), http.StatusBadRequest, codeBadRequest)
}

func TestHealthList(t *testing.T) {
	page1 := []models.PodHealth{
		{
			Pod:              podA,
			Debt:             "123",
			BondHealthFactor: f64p(0.9375),
			VenueLiquidated:  boolp(false),
			Candidate:        true,
			SnapshotAt:       time.Unix(1_700_000_000, 0).UTC(),
		},
		{Pod: podB, BondHealthFactor: nil, VenueLiquidated: nil}, // both null
	}
	page2 := []models.PodHealth{{Pod: podC}}
	type call struct {
		candidate bool
		limit     int
		hasCursor bool
		afterPod  string
	}
	var calls []call
	store := &mockStore{
		latestPodHealth: func(_ context.Context, _ int32, candidateOnly bool, limit int, hasCursor bool, afterPod string) ([]models.PodHealth, bool, error) {
			calls = append(calls, call{candidateOnly, limit, hasCursor, afterPod})
			if !hasCursor {
				return page1, true, nil
			}
			return page2, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items, next := decodeEnvelope(t, do(srv, "/v1/health?candidate=true&limit=10"))
	if len(calls) != 1 || !calls[0].candidate || calls[0].limit != 10 || calls[0].hasCursor {
		t.Fatalf("first request args = %+v, want (candidate=true, limit=10, no cursor)", calls)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if next == nil {
		t.Fatal("next_cursor = null, want a cursor when hasMore=true")
	}
	// bond_health_factor is the only float: number when known, null when nil.
	if items[0]["bond_health_factor"] != any(0.9375) {
		t.Fatalf("bond_health_factor = %v (%T), want number 0.9375", items[0]["bond_health_factor"], items[0]["bond_health_factor"])
	}
	if items[1]["bond_health_factor"] != nil {
		t.Fatalf("bond_health_factor = %v, want null", items[1]["bond_health_factor"])
	}
	if items[0]["venue_liquidated"] != any(false) {
		t.Fatalf("venue_liquidated = %v, want false", items[0]["venue_liquidated"])
	}
	if items[1]["venue_liquidated"] != nil {
		t.Fatalf("venue_liquidated = %v, want null", items[1]["venue_liquidated"])
	}

	// Second page: the cursor decodes into the after-pod keyset.
	items2, next2 := decodeEnvelope(t, do(srv, "/v1/health?candidate=true&limit=10&cursor="+*next))
	if next2 != nil {
		t.Fatalf("second page: next_cursor = %q, want null", *next2)
	}
	if len(items2) != 1 || items2[0]["pod"] != any(podC) {
		t.Fatalf("second page = %v, want [%s]", items2, podC)
	}
	if len(calls) != 2 || !calls[1].hasCursor || calls[1].afterPod != podB {
		t.Fatalf("second request keyset = %+v, want afterPod %q", calls, podB)
	}
}

func TestHealthListValidation(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	cases := []struct {
		name    string
		target  string
		wantMsg string
	}{
		{"invalid cursor", "/v1/health?cursor=@@@", "invalid cursor"},
		{"invalid candidate", "/v1/health?candidate=maybe", ""},
		{"limit above max", "/v1/health?limit=9999", ""},
		{"limit not a number", "/v1/health?limit=abc", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := assertError(t, do(srv, tc.target), http.StatusBadRequest, codeBadRequest)
			if tc.wantMsg != "" && e.Message != tc.wantMsg {
				t.Fatalf("message = %q, want %q", e.Message, tc.wantMsg)
			}
		})
	}
}

func TestHealthHistory(t *testing.T) {
	var gotPod string
	var gotFrom, gotTo *int64
	var gotLimit int
	store := &mockStore{
		podHealthHistory: func(_ context.Context, _ int32, pod string, from, to *int64, limit int) ([]models.PodHealth, error) {
			gotPod, gotFrom, gotTo, gotLimit = pod, from, to, limit
			return []models.PodHealth{{
				Pod:        pod,
				Debt:       "123",
				SnapshotAt: time.Unix(1_700_000_000, 0).UTC(),
			}}, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items, next := decodeEnvelope(t, do(srv, "/v1/health/"+podA+"/history?from=1700000000&to=1700003600"))
	if gotPod != podA {
		t.Fatalf("store pod = %q, want %q", gotPod, podA)
	}
	if gotFrom == nil || *gotFrom != 1_700_000_000 || gotTo == nil || *gotTo != 1_700_003_600 {
		t.Fatalf("from/to = %v/%v, want 1700000000/1700003600", gotFrom, gotTo)
	}
	if gotLimit != defaultHistoryLimit {
		t.Fatalf("limit = %d, want default %d", gotLimit, defaultHistoryLimit)
	}
	if next != nil {
		t.Fatalf("next_cursor = %q, want null (history has no cursor param)", *next)
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	if debt, ok := items[0]["debt"].(string); !ok || debt != "123" {
		t.Fatalf("debt = %#v, want string \"123\"", items[0]["debt"])
	}

	// from/to are optional: absent → nil, nil.
	do(srv, "/v1/health/"+podA+"/history")
	if gotFrom != nil || gotTo != nil {
		t.Fatalf("absent from/to = %v/%v, want nil/nil", gotFrom, gotTo)
	}
	assertError(t, do(srv, "/v1/health/"+podA+"/history?from=abc"), http.StatusBadRequest, codeBadRequest)
	assertError(t, do(srv, "/v1/health/"+podA+"/history?to=12.5"), http.StatusBadRequest, codeBadRequest)
	assertError(t, do(srv, "/v1/health/"+podA+"/history?limit=9999"), http.StatusBadRequest, codeBadRequest)
}

func TestLiquidations(t *testing.T) {
	var gotCandidate bool
	var gotHasCursor bool
	var gotAfterPod string
	store := &mockStore{
		latestPodHealth: func(_ context.Context, _ int32, candidateOnly bool, _ int, hasCursor bool, afterPod string) ([]models.PodHealth, bool, error) {
			gotCandidate, gotHasCursor, gotAfterPod = candidateOnly, hasCursor, afterPod
			return []models.PodHealth{{
				Pod:        podA,
				Candidate:  true,
				Debt:       "123",
				SnapshotAt: time.Unix(1_700_000_000, 0).UTC(),
			}}, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{})

	items, next := decodeEnvelope(t, do(srv, "/v1/liquidations"))
	if !gotCandidate {
		t.Fatal("liquidations must query candidates only (candidateOnly=true)")
	}
	if gotHasCursor || gotAfterPod != "" {
		t.Fatalf("first request keyset = (%v, %q), want no cursor", gotHasCursor, gotAfterPod)
	}
	if next != nil {
		t.Fatalf("next_cursor = %q, want null", *next)
	}
	if len(items) != 1 || items[0]["candidate"] != any(true) {
		t.Fatalf("items = %v, want one candidate", items)
	}

	assertError(t, do(srv, "/v1/liquidations?limit=abc"), http.StatusBadRequest, codeBadRequest)
	assertError(t, do(srv, "/v1/liquidations?cursor=@@@"), http.StatusBadRequest, codeBadRequest)
}

func TestUnknownRoute(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	e := assertError(t, do(srv, "/v1/nope"), http.StatusNotFound, codeNotFound)
	if e.Message != "route not found" {
		t.Fatalf("message = %q, want %q", e.Message, "route not found")
	}
}

// TestStoreErrorIsInternal proves the 500 contract: the fixed message, the
// machine-readable code and no internals in the body (the cause goes to slog).
func TestStoreErrorIsInternal(t *testing.T) {
	store := &mockStore{
		statusCounts: func(context.Context, int32) (models.StatusCounts, error) {
			return models.StatusCounts{}, errors.New("db exploded: password=hunter2")
		},
	}
	srv := newTestServer(store, nil, Config{})
	e := assertError(t, do(srv, "/v1/status"), http.StatusInternalServerError, codeInternal)
	if e.Message != msgInternal {
		t.Fatalf("message = %q, want fixed %q", e.Message, msgInternal)
	}
	if strings.Contains(e.Message, "hunter2") {
		t.Fatalf("internal detail leaked to the client: %q", e.Message)
	}
}

// TestStreamDisabled covers the SSE off switch: SSEInterval <= 0 answers 404
// JSON before any stream header is set.
func TestStreamDisabled(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})
	e := assertError(t, do(srv, "/v1/stream"), http.StatusNotFound, codeNotFound)
	if e.Message != "stream disabled" {
		t.Fatalf("message = %q, want %q", e.Message, "stream disabled")
	}
}

// assertHTML checks the status and the content type of an HTML response.
func assertHTML(t *testing.T, rec *httptest.ResponseRecorder, status int) string {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html; body = %s", ct, rec.Body.String())
	}
	return rec.Body.String()
}

// TestMainPageHTML renders the full overview page through c.HTML from the
// embedded templates (release mode) and checks the page contract: the layout,
// the static assets (stylesheet + the behaviour script the CSP-approved
// interactions live in), the repository footer and the registry island.
func TestMainPageHTML(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/"), http.StatusOK)
	for _, want := range []string{
		"IRIS SCAN", "/static/app.css", "/static/js/app.js", `id="registry-rows"`,
		`href="https://github.com/elishazesdev/irisscan"`, // footer link
		`src="/static/logo.svg"`,                          // header mark
		"UNOFFICIAL · NOT AFFILIATED WITH IRIS",           // the disclaimer
		`data-copy="elishazesdev@gmail.com"`,              // contact, click to copy
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body is missing %q", want)
		}
	}

	// The /main alias renders the same page.
	assertHTML(t, do(srv, "/main"), http.StatusOK)

	// The stub screens are gone: only the real pages remain.
	for _, target := range []string{"/liquidations", "/health"} {
		assertError(t, do(srv, target), http.StatusNotFound, codeNotFound)
	}
}

// TestHealthz: the deploy probe answers 200 in release mode too, where the
// JSON /v1 contract is not registered at all.
func TestHealthz(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
	rec := do(srv, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "ok" {
		t.Fatalf("body = %q, want ok", got)
	}
}

// TestNotFoundPageHTML: a browser navigation to an unknown path gets the 404
// screen in the site style; a client that did not ask for text/html keeps the
// JSON error contract.
func TestNotFoundPageHTML(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})

	req := httptest.NewRequest(http.MethodGet, "/nope/here", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	body := assertHTML(t, rec, http.StatusNotFound)
	for _, want := range []string{"404 · PAGE NOT FOUND", "/nope/here", "IRIS SCAN"} {
		if !strings.Contains(body, want) {
			t.Fatalf("404 page is missing %q: %s", want, body)
		}
	}

	e := assertError(t, do(srv, "/nope/here"), http.StatusNotFound, codeNotFound)
	if e.Message != msgRouteNotFound {
		t.Fatalf("JSON message = %q, want %q", e.Message, msgRouteNotFound)
	}
}

// TestRegistryPartialHTML covers an HTMX swap endpoint: 200 + text/html with
// the partial markup (no layout around it).
func TestRegistryPartialHTML(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/partials/registry?status=active"), http.StatusOK)
	if strings.Contains(body, "<html") {
		t.Fatal("partial must not carry the full layout")
	}
	if !strings.Contains(body, `hx-get="/partials/registry?status=active"`) {
		t.Fatalf("body is missing the active filter link: %s", body)
	}
}

// TestRegistryRowRoutesToCardHTML pins the registry row contract: a click
// routes to the pod card (/pods/:addr) through data-href + a native anchor in
// the pod cell, and addresses render as the {{addr}} tag (full value in
// data-copy) that static/js/app.js copies on either mouse button.
func TestRegistryRowRoutesToCardHTML(t *testing.T) {
	store := &mockStore{
		listPods: func(_ context.Context, _ int32, _ string, _ int, _ bool, _ int64, _ string) ([]models.PodUpsert, bool, error) {
			return []models.PodUpsert{{
				Pod: podA, Borrower: podB, Status: "active",
				StateBlock: 300, Debt: "123", Collateral: "456",
			}}, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/partials/registry"), http.StatusOK)
	for _, want := range []string{
		`data-href="/pods/` + podA + `"`,        // the row routes to the card
		`href="/pods/` + podA + `"`,             // …and the pod cell stays a native link
		`class="addr" data-copy="` + podA + `"`, // click-to-copy payload
		`<th class="px-4 py-2 font-normal">LIFECYCLE / EXPOSURE</th>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body is missing %q: %s", want, body)
		}
	}
	// The inspector panel is gone: the pod card is the passport now.
	for _, gone := range []string{"hx-target=\"#inspector\"", "/partials/inspector", "DETAIL"} {
		if strings.Contains(body, gone) {
			t.Fatalf("body still contains %q: %s", gone, body)
		}
	}
}

// TestRegistryAmountsHTML pins the amount cells of the pod table: the row
// carries the RAW on-chain integers and the template is the only place that
// divides by 10^decimals. Grouping the value in buildRegistry fed
// "12,345,000,000" into FormatUnits and printed "12,B USDC". Both cells render
// the same pattern: asset, then the capped amount.
func TestRegistryAmountsHTML(t *testing.T) {
	store := &mockStore{
		listPods: func(_ context.Context, _ int32, _ string, _ int, _ bool, _ int64, _ string) ([]models.PodUpsert, bool, error) {
			return []models.PodUpsert{{
				Pod: podA, Borrower: podB, Status: "active", StateBlock: 300,
				Debt:            "12345000000",          // 12,345 USDC (6 decimals)
				Collateral:      "12345678901234567890", // 12.34567890123456789 wstETH
				DebtToken:       "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48",
				CollateralToken: "0x7f39C581F595B53c5cb19bD0b3f8dA6c935E2Ca0",
			}}, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	body := assertHTML(t, do(srv, "/partials/registry"), http.StatusOK)

	for _, want := range []string{
		"USDC 12345",       // DEBT: asset + capped amount
		"wstETH 12.345678", // COLLATERAL: same pattern
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body is missing %q: %s", want, body)
		}
	}
	for _, gone := range []string{"12,B", "⚠ NO DECIMALS"} {
		if strings.Contains(body, gone) {
			t.Fatalf("body still contains %q: %s", gone, body)
		}
	}
}

// samplePodCard builds a representative card: the snapshot, the computed
// analytics and one balanced two-line posting (the shape the journal renders).
func samplePodCard(pod string) *models.PodCard {
	venue := int16(1)
	now := time.Date(2026, 11, 28, 15, 4, 0, 0, time.UTC)
	return &models.PodCard{
		Pod: models.PodUpsert{
			ChainID:         1,
			Pod:             pod,
			Borrower:        podA,
			Solver:          podB,
			CollateralToken: "0x7f39c581f595b53c5cb19b0d0b3f8da6c935e2ca",
			DebtToken:       "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48",
			Status:          string(models.PositionActive),
			Maturity:        now.Add(90 * 24 * time.Hour).Unix(),
			Duration:        90 * 24 * 3600,
			OverduePeriod:   7 * 24 * 3600,
			FixedRate:       "50000000000000000",
			OverdueRate:     "100000000000000000",
			BondLltv:        "900000000000000000",
			Fee:             "100000000000000000",
			VenueBitmap:     "3",
			Collateral:      "10000000000000000000",
			Debt:            "5000000000",
			Bond:            "1000000000",
			FixedLeg:        "12345",
			FloatingLeg:     "678",
			Surplus:         "42",
			CollateralIndex: "1050000000000000000000000000",
			DebtIndex:       "1010000000000000000000000000",
			VenueID:         &venue,
			OpenedBlock:     26383119,
			OpenedTx:        make([]byte, 32),
			LastUpdate:      now.Unix(),
			StateBlock:      26398673,
		},
		HasAnalytics: true,
		Analytics: models.PodAnalytics{
			ChainID:               1,
			Pod:                   pod,
			BondRequirement:       "1000000000",
			BondHealthy:           true,
			Residual:              "77568",
			Net:                   "77568",
			PerformanceFee:        "7756",
			SurplusFee:            "4",
			ClaimSolverDebt:       "69812",
			ClaimFeeDebt:          "7756",
			ClaimSolverCollateral: "38",
			ClaimFeeCollateral:    "4",
			EntryCount:            1,
			StateBlock:            26398673,
			UpdatedAt:             now,
		},
		Entries: []models.PodEntry{{
			ChainID:        1,
			Pod:            pod,
			EntryID:        12,
			BlockNumber:    26383119,
			LogIndex:       263,
			TxHash:         bytes.Repeat([]byte{0xab}, 32),
			EventType:      "take:collateral",
			Ts:             now,
			IdempotencyKey: "1:iris:0xabab…:263:take:collateral",
			Descr:          "залог принят в venue",
			Lines: []models.PodEntryLine{
				{Account: "1200_Iris_Collateral_At_Venue", Asset: "0x7f39c581f595b53c5cb19b0d0b3f8da6c935e2ca", IsDebit: true, Amount: "10000000000000000000"},
				{Account: "2100_Iris_Due_To_Borrowers", Asset: "0x7f39c581f595b53c5cb19b0d0b3f8da6c935e2ca", IsDebit: false, Amount: "10000000000000000000"},
			},
		}},
	}
}

// mockOracle is a function-backed VenueIndices, the way mockStore is a
// function-backed Store: a test sets only the case it exercises.
type mockOracle struct {
	fresh func(ctx context.Context, row models.PodUpsert) (*big.Int, *big.Int, int64, bool)
}

func (m *mockOracle) FreshIndices(ctx context.Context, row models.PodUpsert) (*big.Int, *big.Int, int64, bool) {
	if m.fresh == nil {
		return nil, nil, 0, false
	}
	return m.fresh(ctx, row)
}

// cardStore wires a mock for the loan card: the card itself plus the event
// timeline of the pod.
func cardStore(card *models.PodCard, events []models.EventRow) *mockStore {
	return &mockStore{
		podByIdFull: func(_ context.Context, _ int32, _ string) (*models.PodCard, error) {
			return card, nil
		},
		listPodEvents: func(_ context.Context, _ int32, _ string, _ int, _ bool, _ int64, _ int32) ([]models.EventRow, bool, error) {
			return events, false, nil
		},
	}
}

// TestPodCardHTML covers the happy path of GET /pods/:addr: the page renders
// the meta, settlement, events and the journal — in the general-journal form
// (account code, DEBIT/CREDIT columns, per-entry totals). It joins the live
// zone for the RAIL only, so a tick can never replace the card body.
func TestPodCardHTML(t *testing.T) {
	store := cardStore(samplePodCard(podA), []models.EventRow{{
		BlockNumber: 26383119, LogIndex: 263, Pod: podA, Kind: "Take", Timestamp: 1_794_000_000,
	}})
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/pods/"+strings.ToUpper(podA)), http.StatusOK)
	for _, want := range []string{
		"POD ·",                                 // header carries the address
		"META",                                  // passport + balances block
		"SETTLEMENT",                            // computed metrics block
		"BOND REQUIREMENT",                      // analytics value no snapshot has
		"EVENTS",                                // timeline block
		"JOURNAL · 1 POSTINGS",                  // journal block
		"ACCOUNT",                               // journal column
		"DEBIT",                                 // journal column
		"CREDIT",                                // journal column
		"1200",                                  // chart number (accNum)
		"Iris Collateral At Venue",              // chart name (accName)
		"BALANCED",                              // debit == credit
		`class="addr" data-copy="` + podA + `"`, // full address for click-to-copy
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body is missing %q", want)
		}
	}
	if !strings.Contains(body, `hx-sse:connect="/v1/stream?frame=rail"`) {
		t.Fatal("the card page must join the rail-only live zone")
	}
	if strings.Contains(body, `id="registry-rows"`) {
		t.Fatal("the overview registry island must never reach the card page")
	}
}

// TestPodCardJournalIsBounded: pod_entries is append-only, so a journal
// rendered in full would grow the page for the whole life of the loan. The card
// renders only the newest window of it and still reports the full size in the
// header — the oldest postings fall out, the newest ones stay.
func TestPodCardJournalIsBounded(t *testing.T) {
	card := samplePodCard(podA)
	const total = podCardPostingsLimit + 70
	card.Analytics.EntryCount = total
	card.Entries = make([]models.PodEntry, 0, total)
	for i := 1; i <= total; i++ {
		card.Entries = append(card.Entries, models.PodEntry{
			ChainID:        1,
			Pod:            podA,
			EntryID:        i,
			BlockNumber:    int64(26383119 + i),
			LogIndex:       int32(i),
			TxHash:         bytes.Repeat([]byte{0xab}, 32),
			EventType:      "take:collateral",
			Ts:             time.Date(2026, 11, 28, 15, 4, 0, 0, time.UTC),
			IdempotencyKey: fmt.Sprintf("key-%d", i),
			Lines: []models.PodEntryLine{
				{Account: "1200_Iris_Collateral_At_Venue", Asset: "0x7f39c581f595b53c5cb19b0d0b3f8da6c935e2ca", IsDebit: true, Amount: "10000000000000000000"},
				{Account: "2100_Iris_Due_To_Borrowers", Asset: "0x7f39c581f595b53c5cb19b0d0b3f8da6c935e2ca", IsDebit: false, Amount: "10000000000000000000"},
			},
		})
	}

	srv := newTestServer(cardStore(card, nil), nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

	for _, want := range []string{
		fmt.Sprintf("JOURNAL · %d POSTINGS", total), // the header reports the FULL journal
		fmt.Sprintf("SHOWING LAST %d", podCardPostingsLimit),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body is missing %q", want)
		}
	}
	if got := strings.Count(body, " · take:collateral"); got != podCardPostingsLimit {
		t.Errorf("rendered postings = %d, want the window of %d", got, podCardPostingsLimit)
	}
	if !strings.Contains(body, "#"+strconv.Itoa(total)+" ·") {
		t.Errorf("the newest posting (#%d) must stay in the window", total)
	}
	if strings.Contains(body, "#1 ·") {
		t.Error("the oldest posting must fall out of the window")
	}
}

// TestPodCardRiskLabels: the card must name the two thresholds apart —
// BOND LLTV (solver bond, 90%) and VENUE LLTV (collateral, from the venue
// snapshot) — and show VENUE HF / BOND HF / BOND DRAWDOWN as separate rows.
// A missing snapshot renders "—" + "venue state not sampled", never 0.
func TestPodCardRiskLabels(t *testing.T) {
	lltv := "860000000000000000"
	lltvSource := "market_data"
	venueHF := "1689401072531970408"
	bondHF := 1.8
	drawdown := "500000000000000000"
	store := cardStore(samplePodCard(podA), nil)
	store.venueStateByPods = func(context.Context, int32, []string) (map[string]models.VenueStateLatest, error) {
		return map[string]models.VenueStateLatest{podA: {
			Pod: podA, BlockNumber: 26585805, BlockTs: 1796736791,
			VenueID: 1, Adapter: "0xd64667d3162c49149cf455780d1e002664232f67",
			Lltv: &lltv, LltvSource: &lltvSource,
			VenueHF: &venueHF, FormulaVersion: "1",
		}}, nil
	}
	store.podHealthByPods = func(context.Context, int32, []string) (map[string]models.PodHealth, error) {
		return map[string]models.PodHealth{podA: {
			Pod: podA, BondHF: &bondHF, BondDrawdown: &drawdown,
		}}, nil
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

	for _, want := range []string{
		"BOND LLTV",                         // renamed: the 90% bond threshold
		"VENUE LLTV",                        // new: the collateral threshold
		"86.00%",                            // venue_lltv rendered
		"VENUE HF",                          // new row
		"1.6894",                            // venue_hf as a ratio (1689401072531970408 / 1e18)
		"BOND HF",                           // new row
		"1.8",                               // bond_hf
		"BOND DRAWDOWN",                     // new row
		"solver bond liquidation threshold", // subtitle
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body is missing %q", want)
		}
	}
	if strings.Contains(body, ">LLTV<") {
		t.Error("a bare LLTV label must not survive: it is ambiguous between bond and venue")
	}

	// No snapshot → "—" + the explicit reason, never a zero.
	store2 := cardStore(samplePodCard(podA), nil)
	srv2 := newTestServer(store2, nil, Config{Mode: string(ModeRelease)})
	body2 := assertHTML(t, do(srv2, "/pods/"+podA), http.StatusOK)
	if !strings.Contains(body2, "venue state not sampled") {
		t.Error("a missing venue snapshot must say so instead of rendering a number")
	}
}

// TestPodCardVenueIndicesHTML: the card renders what the venue oracle read —
// and nothing else. Three states are covered: a successful read shows the raw
// indices and the block they came from, a failed read shows "—" (never a
// number), and a server with no oracle says so instead of pretending.
func TestPodCardVenueIndicesHTML(t *testing.T) {
	const (
		freshColl = "2050000000000000000000000000"
		freshDebt = "1030000000000000000000000000"
		freshBlk  = int64(26_399_000)
	)
	store := cardStore(samplePodCard(podA), []models.EventRow{{
		BlockNumber: 26383119, LogIndex: 263, Pod: podA, Kind: "Take", Timestamp: 1_794_000_000,
	}})

	t.Run("fresh indices render", func(t *testing.T) {
		oracle := &mockOracle{fresh: func(context.Context, models.PodUpsert) (*big.Int, *big.Int, int64, bool) {
			coll, _ := new(big.Int).SetString(freshColl, 10)
			debt, _ := new(big.Int).SetString(freshDebt, 10)
			return coll, debt, freshBlk, true
		}}
		srv := newTestServer(store, oracle, Config{Mode: string(ModeRelease)})
		body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

		for _, want := range []string{"VENUE INDICES · NOW", freshColl, freshDebt, "AT #"} {
			if !strings.Contains(body, want) {
				t.Fatalf("body is missing %q", want)
			}
		}
		if strings.Contains(body, "ORACLE NOT WIRED") {
			t.Fatal("a wired oracle must not render the not-wired marker")
		}
	})

	t.Run("failed read renders an em dash", func(t *testing.T) {
		oracle := &mockOracle{fresh: func(context.Context, models.PodUpsert) (*big.Int, *big.Int, int64, bool) {
			return nil, nil, 0, false // the reader could not get a value
		}}
		srv := newTestServer(store, oracle, Config{Mode: string(ModeRelease)})
		body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

		if !strings.Contains(body, "VENUE INDICES · NOW") {
			t.Fatal("the block must still render when the read fails")
		}
		for _, unwanted := range []string{freshColl, freshDebt, "ORACLE NOT WIRED"} {
			if strings.Contains(body, unwanted) {
				t.Fatalf("body must not contain %q: nothing was read", unwanted)
			}
		}
	})

	t.Run("no oracle wired", func(t *testing.T) {
		srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})
		body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)
		if !strings.Contains(body, "ORACLE NOT WIRED") {
			t.Fatal("a nil oracle must say so instead of rendering numbers")
		}
		if strings.Contains(body, freshColl) {
			t.Fatal("no oracle means no fresh index — never a placeholder")
		}
	})
}

// TestPodCardNotFoundHTML: an unknown pod is a page state, not a failure —
// the card template owns the text and the handler answers 404 with it.
func TestPodCardNotFoundHTML(t *testing.T) {
	srv := newTestServer(&mockStore{
		podByIdFull: func(_ context.Context, _ int32, _ string) (*models.PodCard, error) {
			return nil, nil
		},
	}, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusNotFound)
	if !strings.Contains(body, "POD NOT FOUND") {
		t.Fatalf("body is missing the not-found state: %s", body)
	}
	if !strings.Contains(body, podA) {
		t.Fatalf("body must show the address that was looked up: %s", body)
	}
}

// TestPodCardAnalyticsPendingHTML: a pod the analytics layer has not reached
// yet says so instead of rendering zeros as if they were data.
func TestPodCardAnalyticsPendingHTML(t *testing.T) {
	card := samplePodCard(podA)
	card.HasAnalytics = false
	card.Analytics = models.PodAnalytics{}
	card.Entries = nil

	srv := newTestServer(cardStore(card, nil), nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

	for _, want := range []string{"ANALYTICS NOT COMPUTED YET", "JOURNAL EMPTY"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body is missing %q", want)
		}
	}
	if strings.Contains(body, "BOND REQUIREMENT") {
		t.Fatal("pending analytics must not render metric rows")
	}
}

// TestPodCardSystemErrorHTML: a store failure is classified by the error
// mapper and rendered on the dedicated system-error page — the handler never
// formats it, and the answer is HTML, not the JSON contract.
func TestPodCardSystemErrorHTML(t *testing.T) {
	srv := newTestServer(&mockStore{
		podByIdFull: func(_ context.Context, _ int32, _ string) (*models.PodCard, error) {
			return nil, errors.New("connection reset")
		},
	}, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusInternalServerError)
	if !strings.Contains(body, "SYSTEM ERROR") {
		t.Fatalf("body is missing the system-error screen: %s", body)
	}
	if strings.Contains(body, "connection reset") {
		t.Fatalf("the cause must not leak to the page: %s", body)
	}
}

// TestPodCardInvalidAddressHTML: a malformed address is rejected on the HTML
// path too (400 + the error screen), not with the JSON contract.
func TestPodCardInvalidAddressHTML(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/pods/notanaddress"), http.StatusBadRequest)
	if !strings.Contains(body, "REQUEST REJECTED") {
		t.Fatalf("body is missing the rejection screen: %s", body)
	}
}

// TestHTMLErrorPage proves the wrapper's HTML branch: a rejected query on an
// HTML route answers with the error page (400 + text/html), not with JSON.
func TestHTMLErrorPage(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/?status=bogus"), http.StatusBadRequest)
	if !strings.Contains(body, "IRIS SCAN") {
		t.Fatalf("error page is not the layout: %s", body)
	}
}

// TestTemplateFailureFallsBackToJSON covers the render failure path: in dev
// the loader reads views/ relative to the process cwd, which does not exist
// during `go test`, so the render fails and must answer with the JSON error
// contract instead of a half-rendered page (or an empty 200).
func TestTemplateFailureFallsBackToJSON(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{}) // Mode "test" → dev (disk) loader
	e := assertError(t, do(srv, "/"), http.StatusInternalServerError, codeInternal)
	if e.Message != msgInternal {
		t.Fatalf("message = %q, want fixed %q", e.Message, msgInternal)
	}
}

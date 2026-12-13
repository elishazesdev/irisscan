package graphql

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/domain"
	"github.com/elishazesdev/irisscan/internal/models"
)

func TestStatus(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    string
		wantIs  error
		wantErr bool
	}{
		{
			name: "string status",
			body: `{"data":{"_meta":{"status":"synced"}}}`,
			want: "synced",
		},
		{
			name: "non-string token returned verbatim",
			body: `{"data":{"_meta":{"status":42}}}`,
			want: "42",
		},
		{
			name:   "meta null",
			body:   `{"data":{"_meta":null}}`,
			wantIs: domain.ErrGraphQLUnavailable,
		},
		{
			// json.Unmarshal(null, &string) is a no-op: without the explicit
			// empty check this used to return ("", nil).
			name:   "status null",
			body:   `{"data":{"_meta":{"status":null}}}`,
			wantIs: domain.ErrGraphQLUnavailable,
		},
		{
			name:   "status empty string",
			body:   `{"data":{"_meta":{"status":""}}}`,
			wantIs: domain.ErrGraphQLUnavailable,
		},
		{
			name:   "meta missing",
			body:   `{"data":{}}`,
			wantIs: domain.ErrGraphQLUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
				return jsonReply(tc.body)
			})
			cl := newTestClient(t, srv.URL, nil)

			got, err := cl.Status(context.Background())
			if tc.wantIs != nil {
				if !errors.Is(err, tc.wantIs) {
					t.Fatalf("Status() err = %v, want errors.Is(%v)", err, tc.wantIs)
				}
				if got != "" {
					t.Errorf("status = %q, want empty alongside the error", got)
				}
			} else {
				if err != nil {
					t.Fatalf("Status(): %v", err)
				}
				if got != tc.want {
					t.Errorf("Status() = %q, want %q", got, tc.want)
				}
			}

			req := log.decodeAll(t)
			if len(req) != 1 || req[0].Query != query("status") {
				t.Errorf("sent query differs from the embedded status document")
			}
		})
	}
}

func TestPing(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
			return jsonReply(`{"data":{"__typename":"Query"}}`)
		})
		cl := newTestClient(t, srv.URL, nil)

		if err := cl.Ping(context.Background()); err != nil {
			t.Fatalf("Ping: %v", err)
		}
		req := log.decodeAll(t)
		if len(req) != 1 || req[0].Query != query("ping") {
			t.Errorf("sent query differs from the embedded ping document")
		}
	})

	t.Run("endpoint down", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		endpoint := srv.URL
		srv.Close()

		cl := newTestClient(t, endpoint, nil)
		if err := cl.Ping(context.Background()); !errors.Is(err, domain.ErrGraphQLUnavailable) {
			t.Errorf("Ping() err = %v, want errors.Is(domain.ErrUnavailable)", err)
		}
	})
}

func TestTokens(t *testing.T) {
	page := tokensResponse{Tokens: Page[models.Token]{
		TotalCount: 2,
		Items: []models.Token{
			{Address: "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48", Symbol: "USDC", Decimals: 6},
			{Address: "0xc02aaa39b223fe8d0a0e5c4f27ead9083c756cc2", Symbol: "WETH", Decimals: 18},
		},
	}}
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(gqlBody(t, page))
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.Tokens(context.Background(), 10)
	if err != nil {
		t.Fatalf("Tokens: %v", err)
	}
	req := log.decodeAll(t)
	if req[0].Query != query("tokens") {
		t.Errorf("sent query differs from the embedded tokens document")
	}
	if len(got) != 2 || got[0].Symbol != "USDC" || got[1].Decimals != 18 {
		t.Errorf("tokens = %+v", got)
	}
}

func TestVenueAdapters(t *testing.T) {
	page := venueAdaptersResponse{VenueAdapters: Page[models.VenueAdapter]{
		TotalCount: 2,
		Items: []models.VenueAdapter{
			{VenueId: 0, Adapter: "0xe6bb75633eeb251c44569fc8cad3916f5f2cec2a"},
			{VenueId: 1, Adapter: "0xd64667d3162c49149cf455780d1e002664232f67"},
		},
	}}
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(gqlBody(t, page))
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.VenueAdapters(context.Background(), 10)
	if err != nil {
		t.Fatalf("VenueAdapters: %v", err)
	}
	req := log.decodeAll(t)
	if req[0].Query != query("venue_adapters") {
		t.Errorf("sent query differs from the embedded venue_adapters document")
	}
	if len(got) != 2 || got[0].VenueId != 0 || got[1].VenueId != 1 {
		t.Errorf("adapters = %+v", got)
	}
}

func TestPositionsByPods_EmptyInputSendsNothing(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(`{"data":null}`)
	})
	cl := newTestClient(t, srv.URL, nil)

	for _, in := range [][]string{nil, {}, {"", "   "}} {
		got, err := cl.PositionsByPods(context.Background(), in)
		if err != nil {
			t.Fatalf("PositionsByPods(%v): %v", in, err)
		}
		if got != nil {
			t.Errorf("result = %v, want nil", got)
		}
	}
	if log.count() != 0 {
		t.Errorf("server got %d requests, want 0 (nothing to ask for)", log.count())
	}
}

func TestPositionsByPods_DedupAndNormalize(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(mustPage(t, false, "", "0xaaa"))
	})
	cl := newTestClient(t, srv.URL, nil)

	_, err := cl.PositionsByPods(context.Background(), []string{
		" 0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA ",
		"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"0BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
		"",
	})
	if err != nil {
		t.Fatalf("PositionsByPods: %v", err)
	}

	reqs := log.decodeAll(t)
	if len(reqs) != 1 {
		t.Fatalf("server got %d requests, want 1", len(reqs))
	}
	pods, ok := reqs[0].Variables["pods"].([]interface{})
	if !ok {
		t.Fatalf("variables.pods = %v (%T), want a list", reqs[0].Variables["pods"], reqs[0].Variables["pods"])
	}
	want := []string{
		"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"0bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	if len(pods) != len(want) {
		t.Fatalf("pods = %v, want %v", pods, want)
	}
	for i, w := range want {
		if pods[i] != w {
			t.Errorf("pods[%d] = %v, want %s", i, pods[i], w)
		}
	}
}

func TestPositionsByPods_ChunksAt256(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(mustPage(t, false, ""))
	})
	cl := newTestClient(t, srv.URL, nil)

	pods := make([]string, 300)
	for i := range pods {
		pods[i] = fmt.Sprintf("0x%040x", i+1)
	}

	if _, err := cl.PositionsByPods(context.Background(), pods); err != nil {
		t.Fatalf("PositionsByPods: %v", err)
	}

	reqs := log.decodeAll(t)
	if len(reqs) != 2 {
		t.Fatalf("server got %d requests, want 2 (300 pods / 256 per chunk)", len(reqs))
	}
	sizes := []int{256, 44}
	for i, r := range reqs {
		pods, ok := r.Variables["pods"].([]interface{})
		if !ok {
			t.Fatalf("request %d: variables.pods = %v, want a list", i+1, r.Variables["pods"])
		}
		if len(pods) != sizes[i] {
			t.Errorf("request %d: %d pods, want %d", i+1, len(pods), sizes[i])
		}
	}
}

func TestPositionsByPods_ErrorPropagates(t *testing.T) {
	srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return &serverReply{status: http.StatusInternalServerError, body: `{"error":"boom"}`}
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.PositionsByPods(context.Background(), []string{"0xabc"})
	if !errors.Is(err, domain.ErrGraphQLUnavailable) {
		t.Errorf("err = %v, want errors.Is(domain.ErrUnavailable)", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
}

func TestLoansByParty(t *testing.T) {
	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(`{"data":{"loans":{"totalCount":0,"items":[],"pageInfo":{"hasNextPage":false}}}}`)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.LoansByParty(context.Background(), " 0xABCDEFabcdefABCDEFabcdefABCDEFabcdefABCD ", 25)
	if err != nil {
		t.Fatalf("LoansByParty: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("loans = %v, want none", got)
	}

	req := log.decodeAll(t)[0]
	if req.Query != query("loans_by_party") {
		t.Errorf("sent query differs from the embedded loans_by_party document")
	}
	if party := req.Variables["party"]; party != "0xabcdefabcdefabcdefabcdefabcdefabcdefabcd" {
		t.Errorf("variables.party = %v, want normalized address", party)
	}
	if limit := req.Variables["limit"]; limit != float64(25) {
		t.Errorf("variables.limit = %v, want 25", limit)
	}
}

func TestRawQuery(t *testing.T) {
	t.Run("nil out skips decoding", func(t *testing.T) {
		srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
			return jsonReply(`{"data":{"anything":{"nested":true}}}`)
		})
		cl := newTestClient(t, srv.URL, nil)

		if err := cl.RawQuery(context.Background(), "query Custom { anything }", nil, nil); err != nil {
			t.Fatalf("RawQuery(nil out): %v", err)
		}
		if log.count() != 1 {
			t.Errorf("server got %d requests, want 1", log.count())
		}
	})

	t.Run("decodes into out", func(t *testing.T) {
		srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
			return jsonReply(`{"data":{"anything":{"nested":true}}}`)
		})
		cl := newTestClient(t, srv.URL, nil)

		var out struct {
			Anything struct {
				Nested bool `json:"nested"`
			} `json:"anything"`
		}
		if err := cl.RawQuery(context.Background(), "query Custom { anything }", nil, &out); err != nil {
			t.Fatalf("RawQuery: %v", err)
		}
		if !out.Anything.Nested {
			t.Errorf("out = %+v, want nested=true", out)
		}
	})

	t.Run("bad data shape", func(t *testing.T) {
		srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
			return jsonReply(`{"data":{"anything":"not-a-struct"}}`)
		})
		cl := newTestClient(t, srv.URL, nil)

		var out struct {
			Anything struct{} `json:"anything"`
		}
		if err := cl.RawQuery(context.Background(), "query Custom { anything }", nil, &out); err == nil ||
			!strings.Contains(err.Error(), "unmarshal data") {
			t.Errorf("err = %v, want unmarshal data error", err)
		}
	})
}

func TestTokensFromLoans(t *testing.T) {
	usdc := models.Token{Address: "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", Symbol: "USDC"}
	weth := models.Token{Address: "0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2", Symbol: "WETH"}

	loans := []models.Loan{
		{CollateralToken: usdc, DebtToken: weth},
		// Same tokens again in a different case -> must collapse to one entry.
		{CollateralToken: models.Token{Address: strings.ToLower(usdc.Address), Symbol: "USDC"}, DebtToken: weth},
		// Empty address is not a token.
		{CollateralToken: models.Token{Address: "   ", Symbol: "GHOST"}, DebtToken: weth},
	}

	got := TokensFromLoans(loans)
	if len(got) != 2 {
		t.Fatalf("got %d tokens, want 2 (dedup + empty dropped): %+v", len(got), got)
	}
	if got[0].Address != strings.ToLower(usdc.Address) || got[0].Symbol != "USDC" {
		t.Errorf("token[0] = %+v, want normalized USDC", got[0])
	}
	if got[1].Address != strings.ToLower(weth.Address) {
		t.Errorf("token[1] = %+v, want normalized WETH", got[1])
	}

	if out := TokensFromLoans(nil); len(out) != 0 {
		t.Errorf("TokensFromLoans(nil) = %v, want empty", out)
	}
}

func TestVenueAdaptersFromPositions(t *testing.T) {
	pos := func(venueID int, adapter string) models.Position {
		p := models.Position{Pod: fmt.Sprintf("pod-%d", venueID)}
		if adapter != "" || venueID >= 0 {
			p.VenueAdapter = &models.VenueAdapter{VenueId: venueID, Adapter: adapter}
		}
		return p
	}

	positions := []models.Position{
		pos(0, "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A"),
		// Duplicate of venue 0 (different case) -> collapses.
		pos(0, "0xE6BB75633EEB251C44569FC8CAD3916F5F2CEC2A"),
		// Different venue with the same adapter address stays distinct.
		pos(1, "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A"),
		// No adapter revealed yet -> skipped.
		{Pod: "pod-x"},
		// Empty adapter -> skipped.
		pos(2, ""),
	}

	got := VenueAdaptersFromPositions(positions)
	if len(got) != 2 {
		t.Fatalf("got %d adapters, want 2: %+v", len(got), got)
	}
	if got[0].VenueId != 0 || got[1].VenueId != 1 {
		t.Errorf("adapters = %+v, want venues 0 and 1", got)
	}

	if out := VenueAdaptersFromPositions(nil); len(out) != 0 {
		t.Errorf("VenueAdaptersFromPositions(nil) = %v, want empty", out)
	}
}

func TestFetchCursorPages_DuplicateCursor(t *testing.T) {
	page := mustPage(t, true, "SAME-CURSOR", "pod-a")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(page)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if !errors.Is(err, domain.ErrGraphQLPagination) {
		t.Fatalf("err = %v, want errors.Is(domain.ErrPagination)", err)
	}
	if !strings.Contains(err.Error(), "duplicate cursor") {
		t.Errorf("err = %q, want duplicate-cursor diagnostics", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() != 2 {
		t.Errorf("server got %d requests, want 2 (loop detected on the second page)", log.count())
	}
}

func TestFetchCursorPages_EmptyPageWithHasNext(t *testing.T) {
	page := mustPage(t, true, "CURSOR-1") // no pods -> empty items

	srv, _ := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		return jsonReply(page)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if !errors.Is(err, domain.ErrGraphQLPagination) {
		t.Fatalf("err = %v, want errors.Is(domain.ErrPagination)", err)
	}
	if !strings.Contains(err.Error(), "empty page") {
		t.Errorf("err = %q, want empty-page diagnostics", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
}

func TestFetchCursorPages_MaxPagesExceeded(t *testing.T) {
	srv, log := graphqlServer(t, func(n int, _ GraphQLRequest) *serverReply {
		return jsonReply(mustPage(t, true, fmt.Sprintf("CURSOR-%d", n), fmt.Sprintf("pod-%d", n)))
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(context.Background(), 10)
	if !errors.Is(err, domain.ErrGraphQLPagination) {
		t.Fatalf("err = %v, want errors.Is(domain.ErrPagination)", err)
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("exceeded %d pages", DefaultMaxPages)) {
		t.Errorf("err = %q, want the page-cap diagnostics", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() != DefaultMaxPages {
		t.Errorf("server got %d requests, want exactly %d", log.count(), DefaultMaxPages)
	}
}

func TestFetchCursorPages_ContextCanceledBetweenPages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	page1 := mustPage(t, true, "CURSOR-1", "pod-a")

	srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
		cancel() // the caller gives up while page 1 is in flight
		return jsonReply(page1)
	})
	cl := newTestClient(t, srv.URL, nil)

	got, err := cl.AllOpenPositions(ctx, 10)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got != nil {
		t.Errorf("positions = %v, want nil on error", got)
	}
	if log.count() > 1 {
		t.Errorf("server got %d requests, want at most 1 (canceled between pages)", log.count())
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"shorter than limit", "abc", 10, "abc"},
		{"exact limit", "abcde", 5, "abcde"},
		{"longer than limit", "abcdefgh", 5, "abcde..."},
		{"empty", "", 5, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := truncate(tc.in, tc.n); got != tc.want {
				t.Errorf("truncate(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
		})
	}
}

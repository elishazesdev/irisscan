package graphql

import (
	"context"
	"strings"
	"testing"
)

func TestQueryStore_HasAllRequiredQueries(t *testing.T) {
	if len(queryStore) < len(requiredQueries) {
		t.Errorf("queryStore has %d entries, want at least %d", len(queryStore), len(requiredQueries))
	}
	for _, name := range requiredQueries {
		q := query(name)
		if strings.TrimSpace(q) == "" {
			t.Errorf("query %q is empty", name)
		}
		if !strings.Contains(q, "query ") {
			t.Errorf("query %q does not contain an operation definition:\n%s", name, q)
		}
	}
}

func TestQueryStore_ServesFromMemory(t *testing.T) {
	first := query("loans")
	for i := 0; i < 100; i++ {
		if query("loans") != first {
			t.Fatalf("query store returned different content on lookup %d", i+1)
		}
	}
}

func TestQueryStore_UnknownNamePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error(`query("nope") must panic on an unknown name`)
		}
	}()
	query("nope")
}

func TestClient_SendsEmbeddedQuery(t *testing.T) {
	cases := []struct {
		name      string
		queryName string
		call      func(ctx context.Context, cl *Client) error
	}{
		{"Loans", "loans", func(ctx context.Context, cl *Client) error {
			_, err := cl.Loans(ctx, 1)
			return err
		}},
		{"LoanById", "loan_by_id", func(ctx context.Context, cl *Client) error {
			_, err := cl.LoanById(ctx, "0xabc")
			return err
		}},
		{"AllOpenPositions", "open_positions", func(ctx context.Context, cl *Client) error {
			_, err := cl.AllOpenPositions(ctx, 1)
			return err
		}},
		{"AllHistoricalPositions", "historical_positions", func(ctx context.Context, cl *Client) error {
			_, err := cl.AllHistoricalPositions(ctx, 1)
			return err
		}},
		{"PositionById", "position_by_id", func(ctx context.Context, cl *Client) error {
			_, err := cl.PositionById(ctx, "0xabc")
			return err
		}},
		{"PositionEvents", "position_events_by_pod", func(ctx context.Context, cl *Client) error {
			_, err := cl.PositionEvents(ctx, "0xabc", 1)
			return err
		}},
		{"Liquidations", "position_events_by_kinds", func(ctx context.Context, cl *Client) error {
			_, err := cl.Liquidations(ctx, 1)
			return err
		}},
		{"AllPositionHealths", "position_healths", func(ctx context.Context, cl *Client) error {
			_, err := cl.AllPositionHealths(ctx, 1)
			return err
		}},
		{"LiquidationCandidates", "liquidation_candidates", func(ctx context.Context, cl *Client) error {
			_, err := cl.LiquidationCandidates(ctx, 1.05, 1, 1)
			return err
		}},
		{"BlmParams", "blm_params", func(ctx context.Context, cl *Client) error {
			_, err := cl.BlmParams(ctx, 1)
			return err
		}},
		{"Status", "status", func(ctx context.Context, cl *Client) error {
			_, err := cl.Status(ctx)
			return err
		}},
		{"Ping", "ping", func(ctx context.Context, cl *Client) error {
			return cl.Ping(ctx)
		}},
		{"Tokens", "tokens", func(ctx context.Context, cl *Client) error {
			_, err := cl.Tokens(ctx, 1)
			return err
		}},
		{"VenueAdapters", "venue_adapters", func(ctx context.Context, cl *Client) error {
			_, err := cl.VenueAdapters(ctx, 1)
			return err
		}},
		{"PositionsByPods", "positions_by_pods", func(ctx context.Context, cl *Client) error {
			_, err := cl.PositionsByPods(ctx, []string{"0xabc"})
			return err
		}},
		{"LoansByParty", "loans_by_party", func(ctx context.Context, cl *Client) error {
			_, err := cl.LoansByParty(ctx, "0xabc", 1)
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, log := graphqlServer(t, func(_ int, _ GraphQLRequest) *serverReply {
				// The payload is irrelevant here: only the outgoing document matters.
				return jsonReply(`{"data":null}`)
			})
			cl := newTestClient(t, srv.URL, nil)

			_ = tc.call(context.Background(), cl)

			reqs := log.decodeAll(t)
			if len(reqs) == 0 {
				t.Fatal("the server received no request")
			}
			want := query(tc.queryName)
			for i, req := range reqs {
				if req.Query != want {
					t.Errorf("request #%d differs from the embedded %q document:\n%s",
						i+1, tc.queryName, req.Query)
				}
			}
		})
	}
}

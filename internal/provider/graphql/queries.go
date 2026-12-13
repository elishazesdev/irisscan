package graphql

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed queries/*.graphql
var queriesFS embed.FS

var requiredQueries = []string{
	"status",
	"ping",
	"tokens",
	"venue_adapters",
	"positions_by_pods",
	"loans_by_party",
	"loans",
	"loan_by_id",
	"open_positions",
	"historical_positions",
	"position_by_id",
	"position_events_by_pod",
	"position_events_by_kinds",
	"position_healths",
	"liquidation_candidates",
	"blm_params",
}

var queryStore = mustLoadQueries()

func mustLoadQueries() map[string]string {
	entries, err := queriesFS.ReadDir("queries")
	if err != nil {
		panic(fmt.Errorf("read embedded queries: %w", err))
	}

	store := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".graphql") {
			continue
		}
		raw, err := queriesFS.ReadFile("queries/" + entry.Name())
		if err != nil {
			panic(fmt.Errorf("read embedded query %s: %w", entry.Name(), err))
		}
		store[strings.TrimSuffix(entry.Name(), ".graphql")] = string(raw)
	}

	for _, name := range requiredQueries {
		if _, ok := store[name]; !ok {
			panic(fmt.Errorf("embedded graphql query %q is missing", name))
		}
	}

	return store
}

func query(name string) string {
	q, ok := queryStore[name]
	if !ok {
		panic(fmt.Errorf("unknown graphql query %q", name))
	}
	return q
}

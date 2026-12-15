package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/buildinfo"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

const tagline = "An independent, read-only explorer for IRIS pods — every loan " +
	"since genesis, with the ledger behind every posting."

func overviewStore() *mockStore {
	return &mockStore{
		statusCounts: func(context.Context, int32) (models.StatusCounts, error) {
			return models.StatusCounts{
				CursorBlock:    26_595_084,
				LastEventBlock: 26_383_119,
				Events:         42,
				Pods:           7,
			}, nil
		},
	}
}

func TestOverviewTagline(t *testing.T) {
	r := require.New(t)
	srv := newTestServer(overviewStore(), nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/"), http.StatusOK)
	r.Contains(body, tagline)
	r.Less(strings.Index(body, tagline), strings.Index(body, "PODS CAPACITY"),
		"the tagline must sit above the metric row")

	// The same partial the SSE default frame renders.
	partial := assertHTML(t, do(srv, "/partials/cards"), http.StatusOK)
	r.Contains(partial, tagline, "the tagline must survive an SSE tick")
	r.Less(strings.Index(partial, tagline), strings.Index(partial, "PODS CAPACITY"))
}

func TestFooterCarriesNoBuildStamp(t *testing.T) {
	r := require.New(t)
	srv := newTestServer(overviewStore(), nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/"), http.StatusOK)
	r.NotContains(body, buildinfo.Line(), "the build stamp must not be printed")
	r.NotContains(body, " · built ", "no build time in the footer")
	r.NotContains(body, "build stamp")

	// The rest of the footer survives.
	r.Contains(body, "github.com/elishazesdev/irisscan")
	r.Contains(body, "© 2026 elishazesdev")
	r.Contains(body, "elishazesdev@gmail.com")
}

func TestRailCarriesTheLastEventBlock(t *testing.T) {
	r := require.New(t)
	srv := newTestServer(overviewStore(), nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/"), http.StatusOK)
	r.Contains(body, "BLK SINCE LAST EVENT")
	r.Contains(body, "26,383,119", "the rail must name the last indexed event block")
	r.Contains(body, "211,965", "the gap is grouped like the HEAD next to it")
	r.NotContains(body, ">211965<", "an ungrouped number next to a grouped HEAD reads as a different quantity")
	r.Contains(body, "LAST EVENT #", "the card keeps the same block")
	r.NotContains(body, "####", "the saturating ASCII bar is gone")

	rail := railFrom(models.StatusCounts{CursorBlock: 26_595_084, LastEventBlock: 26_383_119})
	r.Equal(int64(211_965), rail.Idle)
	r.Equal("26,383,119", rail.LastEvent)
	r.Equal("26,595,084", rail.Head)

	r.Zero(railFrom(models.StatusCounts{CursorBlock: 10, LastEventBlock: 990}).Idle)
}

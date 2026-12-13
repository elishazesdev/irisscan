package indexer

import (
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"
)

func claimRow(kind string, block int64, logIdx int32) models.EventRow {
	return models.EventRow{
		ChainID: testChain, BlockNumber: block, LogIndex: logIdx,
		BlockHash: make([]byte, 32), TxHash: make([]byte, 32),
		Emitter: "iris", Pod: "", Kind: kind, Timestamp: 1_794_297_323,
	}
}

func TestReducerEventsExcludesClaimable(t *testing.T) {
	rows := []models.EventRow{
		takeRow(t, podA, 10, 0, 100, nil),
		claimRow("Claimable", 11, 271),
		claimRow("Claim", 11, 272),
	}

	pod, config, unrouted := RouteEvents(rows)
	if len(pod) != 3 || len(config) != 0 || len(unrouted) != 0 {
		t.Fatalf("RouteEvents = pod %d / config %d / unrouted %d, want 3/0/0", len(pod), len(config), len(unrouted))
	}
	if got := ReducerEvents(pod); len(got) != 1 || got[0].Kind != "Take" {
		t.Fatalf("ReducerEvents = %d rows (%v), want only the Take", len(got), got)
	}
	if got := ReplayableEvents(rows); len(got) != 3 {
		t.Fatalf("ReplayableEvents = %d rows, want all 3 — Claim/Claimable must still be stored", len(got))
	}
	if got := CollectPods(pod); len(got) != 1 || got[0] != podA {
		t.Fatalf("CollectPods = %v, want only the real pod", got)
	}
}

func TestReduceChunkWithClaimableIsTheFreshBackfillRegression(t *testing.T) {
	rows := []models.EventRow{
		takeRow(t, podA, 26383119, 263, 1_794_296_963, nil),
		claimRow("Claimable", 26383149, 271),
	}

	podRows, _, _ := RouteEvents(rows)
	out, err := NewReducer(true).ReduceChunk(nil, ReducerEvents(podRows))
	if err != nil {
		t.Fatalf("ReduceChunk must survive a pod-less Claimable in the chunk: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("touched = %d, want 1 (the Take's pod)", len(out))
	}
	if _, ok := out[podA]; !ok {
		t.Fatalf("touched keys = %v, want %s", out, podA)
	}
}

func TestReducerEventsKeepsOrder(t *testing.T) {
	rows := []models.EventRow{
		takeRow(t, podA, 10, 0, 100, nil),
		claimRow("Claimable", 10, 1),
		dynRow("accrue", podA, 12, 5, 120),
	}
	got := ReducerEvents(rows)
	if len(got) != 2 || got[0].Kind != "Take" || got[1].Kind != "accrue" {
		t.Fatalf("ReducerEvents order = %+v", got)
	}
}

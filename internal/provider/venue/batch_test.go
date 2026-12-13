package venue

import (
	"testing"

	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/ethereum/go-ethereum/common"
)

func TestBatchDeduplicatesIdenticalSubCalls(t *testing.T) {
	target := common.HexToAddress(testAaveAdapter)
	same := multicall.Call{Target: target, AllowFailure: true, CallData: []byte{0x01, 0x02}}
	other := multicall.Call{Target: target, AllowFailure: true, CallData: []byte{0x03, 0x04}}

	b := NewBatch()
	first := b.Add(same)
	second := b.Add(same) // identical: deduplicated
	third := b.Add(other)

	if first != 0 || second != 1 || third != 2 {
		t.Fatalf("logical indices = %d/%d/%d, want 0/1/2", first, second, third)
	}
	if b.Len() != 3 {
		t.Errorf("Len() = %d, want 3 logical calls", b.Len())
	}
	if got := len(b.Calls()); got != 2 {
		t.Errorf("Calls() = %d sub-calls, want 2 (one deduplicated)", got)
	}

	// The deduplicated call answers in BOTH logical positions.
	physical := []multicall.Result{
		{Success: true, Data: []byte{0xaa}},
		{Success: true, Data: []byte{0xbb}},
	}
	expanded := b.Expand(physical)
	if len(expanded) != 3 {
		t.Fatalf("Expand = %d results, want 3", len(expanded))
	}
	if string(expanded[0].Data) != string(expanded[1].Data) {
		t.Error("the two logical positions of a deduplicated call must share one result")
	}
	if string(expanded[2].Data) == string(expanded[0].Data) {
		t.Error("a distinct call must keep its own result")
	}
}

func TestBatchKeepsDistinctTargetsApart(t *testing.T) {
	data := []byte{0x01}
	b := NewBatch()
	b.Add(multicall.Call{Target: common.HexToAddress(testAaveAdapter), CallData: data})
	b.Add(multicall.Call{Target: common.HexToAddress(testMorphoAddr), CallData: data})

	if got := len(b.Calls()); got != 2 {
		t.Errorf("Calls() = %d, want 2 (same calldata, different targets)", got)
	}
}

func TestBatchExpandIsOutOfRangeSafe(t *testing.T) {
	b := NewBatch()
	b.Add(multicall.Call{Target: common.HexToAddress(testAaveAdapter), CallData: []byte{0x01}})
	b.Add(multicall.Call{Target: common.HexToAddress(testAaveAdapter), CallData: []byte{0x02}})

	expanded := b.Expand(nil)
	if len(expanded) != 2 {
		t.Fatalf("Expand(nil) = %d results, want 2", len(expanded))
	}
	if expanded[0].Success || expanded[1].Success {
		t.Error("missing results must come back as unsuccessful, not as data")
	}
}

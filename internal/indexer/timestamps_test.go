package indexer

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
)

type countingHeaders struct {
	reads int
}

func (h *countingHeaders) HeaderByNumber(_ context.Context, n *big.Int) (*types.Header, error) {
	h.reads++
	return &types.Header{Number: n, Time: uint64(n.Int64())}, nil
}

func TestHeaderTimestampsCacheIsBounded(t *testing.T) {
	backend := &countingHeaders{}
	ts := NewHeaderTimestamps(backend)

	blocks := maxTimestampCache * 2
	for block := 0; block < blocks; block++ {
		got, err := ts.BlockTime(context.Background(), big.NewInt(int64(block)))
		if err != nil {
			t.Fatalf("BlockTime(%d): %v", block, err)
		}
		if got != uint64(block) {
			t.Fatalf("BlockTime(%d) = %d, want the header's time", block, got)
		}
	}

	ts.mu.Lock()
	cached := len(ts.cache)
	ts.mu.Unlock()
	if cached > maxTimestampCache {
		t.Errorf("cache holds %d entries, want at most %d", cached, maxTimestampCache)
	}
	if backend.reads != blocks {
		t.Errorf("header reads = %d, want %d (every block read exactly once)", backend.reads, blocks)
	}
}

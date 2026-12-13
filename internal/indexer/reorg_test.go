package indexer

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type fakeStore struct {
	events map[int64][]byte
	cursor models.Cursor

	rollbackCalls int
	rollbackFrom  int64
	rollbackHash  []byte
	rebuildCalls  int

	config   []models.ConfigEvent
	unrouted []models.UnroutedEvent
	feeEras  []models.FeeEra
}

func (f *fakeStore) Cursor(context.Context, int32) (*models.Cursor, error) {
	c := f.cursor
	return &c, nil
}

func (f *fakeStore) InitCursor(context.Context, int32, int64, []byte) error { return nil }

func (f *fakeStore) LoadPods(context.Context, int32, []string) (map[string]models.PodUpsert, error) {
	return map[string]models.PodUpsert{}, nil
}

func (f *fakeStore) Commit(context.Context, models.Cursor, models.Cursor, []models.EventRow, []models.PodUpsert) error {
	return nil
}

func (f *fakeStore) RollbackTo(_ context.Context, chainID int32, fromBlock int64, fromBlockHash []byte) error {
	f.rollbackCalls++
	f.rollbackFrom = fromBlock
	f.rollbackHash = append([]byte(nil), fromBlockHash...)
	f.cursor = models.Cursor{ChainID: chainID, LastBlock: fromBlock - 1, Hash: append([]byte(nil), fromBlockHash...)}
	return nil
}

func (f *fakeStore) RebuildPods(context.Context, int32, func(models.EventRow) (*models.PodUpsert, error)) (int, error) {
	f.rebuildCalls++
	return 2, nil
}

func (f *fakeStore) LastEventBlockAtOrBefore(_ context.Context, _ int32, upto int64) (int64, []byte, bool, error) {
	best := int64(-1)
	for b := range f.events {
		if b <= upto && b > best {
			best = b
		}
	}
	if best < 0 {
		return 0, nil, false, nil
	}
	return best, f.events[best], true, nil
}

func (f *fakeStore) CommitConfigEvents(_ context.Context, _ int32, config []models.ConfigEvent, unrouted []models.UnroutedEvent) error {
	f.config = append(f.config, config...)
	f.unrouted = append(f.unrouted, unrouted...)
	return nil
}

func (f *fakeStore) FeeAt(_ context.Context, chainID int32, block int64, logIndex int32) (models.FeeEra, bool, error) {
	var best models.FeeEra
	found := false
	for _, e := range f.feeEras {
		if e.ChainID != chainID {
			continue
		}
		if e.EffectiveFromBlock < block || (e.EffectiveFromBlock == block && e.EffectiveFromLogIndex <= logIndex) {
			if !found || e.EffectiveFromBlock > best.EffectiveFromBlock ||
				(e.EffectiveFromBlock == best.EffectiveFromBlock && e.EffectiveFromLogIndex > best.EffectiveFromLogIndex) {
				best, found = e, true
			}
		}
	}
	return best, found, nil
}

type fakeHeaders map[int64]*types.Header

func (f fakeHeaders) HeaderByNumber(_ context.Context, n *big.Int) (*types.Header, error) {
	h, ok := f[n.Int64()]
	if !ok {
		return nil, fmt.Errorf("no header for block %d", n.Int64())
	}
	return h, nil
}

func headersRange(from, to int64) fakeHeaders {
	h := fakeHeaders{}
	for b := from; b <= to; b++ {
		h[b] = &types.Header{
			Number:     big.NewInt(b),
			ParentHash: common.BytesToHash(bytes.Repeat([]byte{byte(b)}, 32)),
			Time:       uint64(1_700_000_000 + b),
		}
	}
	return h
}

func TestHandleReorgAncestorFound(t *testing.T) {
	headers := headersRange(90, 100)
	h98 := headers[98].Hash()
	store := &fakeStore{
		events: map[int64][]byte{98: h98.Bytes()},
		cursor: models.Cursor{ChainID: 1, LastBlock: 100, Hash: bytes.Repeat([]byte{0xEE}, 32)},
	}

	got, err := handleReorg(context.Background(), store, headers, discardLogger(),
		1, 90, store.cursor, NewReducer(true))
	if err != nil {
		t.Fatalf("handleReorg: %v", err)
	}
	if got.LastBlock != 98 || !bytes.Equal(got.Hash, h98.Bytes()) {
		t.Errorf("cursor = (%d, %x), want (98, %x)", got.LastBlock, got.Hash, h98.Bytes())
	}
	if store.rollbackCalls != 1 || store.rollbackFrom != 99 {
		t.Errorf("RollbackTo calls=%d from=%d, want 1/99", store.rollbackCalls, store.rollbackFrom)
	}
	if !bytes.Equal(store.rollbackHash, h98.Bytes()) {
		t.Errorf("rollback hash = %x, want %x", store.rollbackHash, h98.Bytes())
	}
	if store.rebuildCalls != 1 {
		t.Errorf("RebuildPods calls=%d, want 1 (пара с RollbackTo)", store.rebuildCalls)
	}
}

func TestHandleReorgAncestorNotFound(t *testing.T) {
	headers := headersRange(900, 1000)
	store := &fakeStore{
		events: map[int64][]byte{850: bytes.Repeat([]byte{0x77}, 32)},
		cursor: models.Cursor{ChainID: 1, LastBlock: 1000, Hash: bytes.Repeat([]byte{0xEE}, 32)},
	}

	_, err := handleReorg(context.Background(), store, headers, discardLogger(),
		1, 900, store.cursor, NewReducer(true))
	if err == nil || !strings.Contains(err.Error(), "no common ancestor") {
		t.Errorf("want 'no common ancestor' error, got %v", err)
	}
	if store.rollbackCalls != 0 || store.rebuildCalls != 0 {
		t.Errorf("rollback/rebuild must not be called: %d/%d", store.rollbackCalls, store.rebuildCalls)
	}
}

func TestHandleReorgCanonicalCursor(t *testing.T) {
	headers := headersRange(98, 100)
	cursor := models.Cursor{ChainID: 1, LastBlock: 100, Hash: headers[100].Hash().Bytes()}
	store := &fakeStore{cursor: cursor}

	got, err := handleReorg(context.Background(), store, headers, discardLogger(),
		1, 90, cursor, NewReducer(true))
	if err != nil {
		t.Fatalf("handleReorg: %v", err)
	}
	if got.LastBlock != cursor.LastBlock || !bytes.Equal(got.Hash, cursor.Hash) {
		t.Errorf("cursor changed: %+v", got)
	}
	if store.rollbackCalls != 0 || store.rebuildCalls != 0 {
		t.Errorf("no reorg expected, calls: %d/%d", store.rollbackCalls, store.rebuildCalls)
	}
}

func TestHandleReorgDeployRootWithoutEvents(t *testing.T) {
	headers := headersRange(90, 95)
	store := &fakeStore{
		cursor: models.Cursor{ChainID: 1, LastBlock: 95, Hash: bytes.Repeat([]byte{0xEE}, 32)},
	}

	got, err := handleReorg(context.Background(), store, headers, discardLogger(),
		1, 90, store.cursor, NewReducer(true))
	if err != nil {
		t.Fatalf("handleReorg: %v", err)
	}
	if got.LastBlock != 90 || !bytes.Equal(got.Hash, headers[90].Hash().Bytes()) {
		t.Errorf("cursor = (%d, %x), want deploy block 90", got.LastBlock, got.Hash)
	}
	if store.rollbackCalls != 1 || store.rollbackFrom != 91 {
		t.Errorf("RollbackTo calls=%d from=%d, want 1/91", store.rollbackCalls, store.rollbackFrom)
	}
	if store.rebuildCalls != 1 {
		t.Errorf("RebuildPods calls=%d, want 1", store.rebuildCalls)
	}
}

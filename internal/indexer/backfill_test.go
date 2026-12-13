package indexer

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"
)

func TestBackfillRunInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	headers := headersRange(5, 10)
	store := &fakeStore{
		cursor: models.Cursor{ChainID: 1, LastBlock: 10, Hash: headers[10].Hash().Bytes()},
	}
	b := NewBackfill(
		BackfillConfig{ChainID: 1, DeployBlock: 5},
		nil,
		nil,
		headers,
		nil,
		NewReducer(true),
		store,
		discardLogger(),
	)

	err := b.Run(ctx)
	if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("Run(cancelled ctx) = %v, want ErrInterrupted", err)
	}
	if store.rollbackCalls != 0 || store.rebuildCalls != 0 {
		t.Errorf("no reorg work expected on shutdown: rollback=%d rebuild=%d",
			store.rollbackCalls, store.rebuildCalls)
	}
}

func TestBackfillRunUpToDateReturnsNil(t *testing.T) {
	headers := headersRange(90, 110)
	store := &fakeStore{
		cursor: models.Cursor{ChainID: 1, LastBlock: 100, Hash: headers[100].Hash().Bytes()},
	}
	b := NewBackfill(
		BackfillConfig{ChainID: 1, DeployBlock: 90, Confirmations: 12},
		nil,
		fakeHead(200),
		headers,
		nil,
		NewReducer(true),
		store,
		discardLogger(),
	)
	b.cfg.EndBlock = 100

	if err := b.Run(context.Background()); err != nil {
		t.Fatalf("Run(up to date) = %v, want nil", err)
	}
}

type fakeHead uint64

func (f fakeHead) BlockNumber(context.Context) (uint64, error) {
	return uint64(f), nil
}

func TestBackfillRunPublishesReorgOnMainPath(t *testing.T) {
	headers := headersRange(90, 100)
	h98 := headers[98].Hash()
	store := &fakeStore{
		events: map[int64][]byte{98: h98.Bytes()},
		cursor: models.Cursor{ChainID: 1, LastBlock: 100, Hash: bytes.Repeat([]byte{0xEE}, 32)},
	}
	b := NewBackfill(
		BackfillConfig{ChainID: 1, DeployBlock: 90, Confirmations: 12, EndBlock: 98},
		nil,
		fakeHead(200),
		headers,
		nil,
		NewReducer(true),
		store,
		discardLogger(),
	)

	f := NewFeed(FeedConfig{Interval: time.Hour, MaxPending: 1, Buffer: 8})
	b.AttachFeed(f)

	if err := b.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if store.rollbackCalls != 1 || store.rebuildCalls != 1 {
		t.Fatalf("rollback=%d rebuild=%d, want 1/1", store.rollbackCalls, store.rebuildCalls)
	}

	select {
	case batch := <-f.Batches():
		if batch.ReorgFrom != 99 {
			t.Errorf("ReorgFrom = %d, want 99 (ancestor 98 + 1)", batch.ReorgFrom)
		}
		if len(batch.Events) != 0 {
			t.Errorf("reorg marker carries %d events, want 0", len(batch.Events))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the rollback never reached the feed")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.Close(closeCtx); err != nil {
		t.Errorf("feed close: %v", err)
	}
}

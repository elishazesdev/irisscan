package indexer

import (
	"context"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

const otherTestPod = "0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func feedRow(block uint64, logIndex int32, tx, pod string) models.EventRow {
	return models.EventRow{
		ChainID:     1,
		BlockNumber: int64(block),
		LogIndex:    logIndex,
		TxHash:      common.HexToHash(tx).Bytes(),
		Pod:         pod,
		Kind:        "Take",
		Timestamp:   1_700_000_000,
	}
}

func TestFeedBatchesByTimeNotByCount(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()

	f := NewFeed(FeedConfig{Interval: 200 * time.Millisecond, Buffer: 8})

	for i := 0; i < 3; i++ {
		r.NoError(f.Publish(ctx, []models.EventRow{
			feedRow(100, int32(i), common.BytesToAddress([]byte{byte(i + 1)}).Hex(), podA),
		}))
	}

	var got []models.EventRow
	select {
	case b := <-f.Batches():
		got = b.Events
		r.Zero(b.ReorgFrom, "an event window must not carry a reorg marker")
	case <-time.After(2 * time.Second):
		t.Fatal("no batch arrived within two seconds")
	}
	r.Len(got, 3, "one window must carry every publish of that window")

	// The following ticks find nothing pending — no stray windows.
	select {
	case b := <-f.Batches():
		t.Fatalf("unexpected second batch: %+v", b)
	case <-time.After(250 * time.Millisecond):
	}

	r.NoError(f.Close(ctx), "graceful shutdown")
	_, ok := <-f.Batches()
	r.False(ok, "the channel must be closed after Close")
}

func TestFeedCloseFlushesPending(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()

	// An interval far in the future means the timer never fires in this test.
	f := NewFeed(FeedConfig{Interval: time.Hour, Buffer: 8})
	rows := []models.EventRow{feedRow(7, 0, "0xaa", podA), feedRow(7, 1, "0xaa", podA)}
	r.NoError(f.Publish(ctx, rows))

	select {
	case b := <-f.Batches():
		t.Fatalf("the window must wait for its interval, got %+v", b)
	case <-time.After(30 * time.Millisecond):
	}

	r.NoError(f.Close(ctx), "graceful shutdown")

	select {
	case b := <-f.Batches():
		r.Len(b.Events, 2, "the pending window must be flushed on Close")
	case <-time.After(time.Second):
		t.Fatal("Close did not flush the pending window")
	}
	_, ok := <-f.Batches()
	r.False(ok, "the channel must be closed after Close")
}

func TestPublishRowsKeepsTransactionsWhole(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()

	// MaxPending: 1 → every Publish flushes immediately.
	f := NewFeed(FeedConfig{Interval: time.Hour, MaxPending: 1, Buffer: 8})

	rows := []models.EventRow{
		feedRow(100, 0, "0xa", podA),
		feedRow(100, 1, "0xa", podA),         // second log of the same transaction
		feedRow(100, 2, "0xb", otherTestPod), // a different transaction
	}
	r.NoError(PublishRows(ctx, f, rows))
	r.NoError(f.Close(ctx))

	var batches []Batch
	for b := range f.Batches() {
		batches = append(batches, b)
	}
	r.Len(batches, 2, "each transaction must produce its own window")

	for i, b := range batches {
		txs := map[string]struct{}{}
		for _, row := range b.Events {
			txs[string(row.TxHash)] = struct{}{}
		}
		r.Lenf(txs, 1, "batch %d mixes transactions", i)
	}
	r.Len(batches[0].Events, 2, "the two logs of txA belong together")
	r.Len(batches[1].Events, 1)
}

func TestFeedPublishReorgKeepsOrder(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()

	f := NewFeed(FeedConfig{Interval: time.Hour, MaxPending: 1, Buffer: 8})
	r.NoError(f.Publish(ctx, []models.EventRow{feedRow(10, 0, "0xa", podA)}))
	r.NoError(f.PublishReorg(ctx, 11))
	r.NoError(f.Publish(ctx, []models.EventRow{feedRow(11, 0, "0xb", podA)}))
	r.NoError(f.Close(ctx))

	var got []Batch
	for b := range f.Batches() {
		got = append(got, b)
	}
	r.Len(got, 3, "event window, reorg marker, event window")
	r.Len(got[0].Events, 1, "the event before the reorg")
	r.Zero(got[0].ReorgFrom)
	r.Equal(int64(11), got[1].ReorgFrom, "the reorg marker stays in place")
	r.Empty(got[1].Events)
	r.Len(got[2].Events, 1, "the event after the reorg")
}

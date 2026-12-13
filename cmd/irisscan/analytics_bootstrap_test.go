package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"
)

func bootstrapRow(i int) models.EventRow {
	return models.EventRow{
		ChainID:     1, // default
		BlockNumber: int64(1000 + i),
		LogIndex:    0,
		TxHash:      []byte{byte(i), byte(i >> 8), 0x5a},
		Kind:        "Take",
		Timestamp:   1_700_000_000,
	}
}

func replayRows(f *indexer.Feed, n int) func(context.Context) error {
	return func(ctx context.Context) error {
		for i := 0; i < n; i++ {
			if err := f.Publish(ctx, []models.EventRow{bootstrapRow(i)}); err != nil {
				return err
			}
		}
		return nil
	}
}

// closeFeed closes f with a bound so a failing assertion can never hang the
// test: an unclosed feed leaves its batching goroutine blocked on a full
// output channel.
func closeFeed(t *testing.T, f *indexer.Feed) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := f.Close(ctx); err != nil {
		t.Errorf("feed close: %v", err)
	}
}

func TestPublishWithoutConsumerBlocks(t *testing.T) {
	// Interval far in the future: only Publish can flush in this test.
	f := indexer.NewFeed(indexer.FeedConfig{Interval: time.Hour, Buffer: 2, MaxPending: 4})

	published := make(chan struct{})
	go func() {
		defer close(published)
		for i := 0; i < 20; i++ {
			if err := f.Publish(context.Background(), []models.EventRow{bootstrapRow(i)}); err != nil {
				return
			}
		}
	}()

	select {
	case <-published:
		t.Fatal("Publish completed without a consumer — the deadlock is not reproduced")
	case <-time.After(300 * time.Millisecond):
		// Expected: the publisher is blocked on the full output channel.
	}

	// Starting the consumer is what unblocks it — the ordering run() must keep.
	go func() {
		for range f.Batches() {
		}
	}()

	select {
	case <-published:
	case <-time.After(5 * time.Second):
		t.Fatal("the consumer did not unblock Publish")
	}

	closeFeed(t, f)
}

func TestStartAnalyticsConsumerReplaysAfterConsumerStart(t *testing.T) {
	f := indexer.NewFeed(indexer.FeedConfig{Interval: time.Hour, Buffer: 2, MaxPending: 4})

	var received atomic.Int64
	run := func(_ context.Context, in <-chan indexer.Batch) error {
		for b := range in {
			received.Add(int64(len(b.Events)))
		}
		return nil
	}
	onStop := func(err error) {
		t.Errorf("consumer stopped: %v", err)
	}

	type outcome struct {
		done <-chan error
		err  error
	}
	out := make(chan outcome, 1)
	go func() {
		done, err := startAnalyticsConsumer(f, run, replayRows(f, 50), onStop)
		out <- outcome{done, err}
	}()

	var got outcome
	select {
	case got = <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("startAnalyticsConsumer deadlocked — the consumer must start before the replay")
	}
	if got.err != nil {
		t.Fatalf("replay failed: %v", got.err)
	}

	closeFeed(t, f)
	select {
	case err := <-got.done:
		if err != nil {
			t.Errorf("consumer exit = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("consumer did not exit after the feed closed")
	}
	if n := received.Load(); n != 50 {
		t.Errorf("consumer received %d rows, want 50", n)
	}
}

func TestStartAnalyticsConsumerReplayFailureStopsConsumer(t *testing.T) {
	f := indexer.NewFeed(indexer.FeedConfig{Interval: time.Hour, Buffer: 2, MaxPending: 4})
	want := errors.New("history read failed")

	run := func(_ context.Context, in <-chan indexer.Batch) error {
		for range in {
		}
		return nil
	}
	replay := func(context.Context) error { return want }

	done, err := startAnalyticsConsumer(f, run, replay, func(error) {})
	if !errors.Is(err, want) {
		t.Fatalf("startAnalyticsConsumer error = %v, want it to wrap %v", err, want)
	}
	if done != nil {
		t.Error("done must be nil when the replay fails")
	}
	if _, ok := <-f.Batches(); ok {
		t.Error("feed must be closed and drained after a replay failure")
	}
}

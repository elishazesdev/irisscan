package indexer

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"
)

// DefaultBatchInterval is how often the feed hands its accumulated rows to the
// consumer: batching is TIME based, not size based — the consumer gets one
// digest every few seconds regardless of how many chunks arrived in between.
const DefaultBatchInterval = 4 * time.Second

const (
	// defaultFeedBuffer is the capacity of the output channel (in batches).
	defaultFeedBuffer = 16
	// defaultMaxPending bounds the in-memory window. The normal path is the
	// timer; this cap only turns an unresponsive consumer into backpressure on
	// the publisher instead of unbounded memory growth.
	defaultMaxPending = 64
)

// Batch is one time-window of indexer output.
//
// A batch carries the rows of every chunk committed during the window, in
// chain order (pod events plus the pod-less Claim/Claimable money-flow events,
// i.e. exactly what is stored in position_events), or a reorg marker when the
// indexer rolled the cursor back.
type Batch struct {
	// Events are the committed rows in (block, logIndex) order. Never mixed
	// with ReorgFrom.
	Events []models.EventRow
	// ReorgFrom > 0 tells the consumer to roll its state back to the state
	// before this block; Events is empty then.
	ReorgFrom int64
}

// FeedConfig tunes the feed; zero values select the defaults.
type FeedConfig struct {
	// Interval is the batching window (production: 3-5s).
	Interval time.Duration
	// Buffer is the capacity of the output channel, in batches.
	Buffer int
	// MaxPending is the window cap that triggers a synchronous flush.
	MaxPending int
}

// Feed is the indexer -> analytics pipe: a buffered channel in front of a
// consumer, fed by a time-based batching loop. The indexer publishes every
// committed chunk (and every reorg) without waiting for anyone; the
// accumulated rows are handed over once per Interval. Close performs a
// graceful shutdown: the pending window is flushed and the channel is closed,
// so the consumer drains everything before exiting.
//
// Publish never drops rows: if the consumer stops reading, the flush blocks
// and the window fills up to MaxPending, at which point Publish itself blocks
// (backpressure) — a lost batch would desynchronize the consumer's ledger
// forever.
type Feed struct {
	interval   time.Duration
	maxPending int

	out    chan Batch
	stop   chan struct{}
	done   chan struct{}
	closed sync.Once

	// mu guards pending; flushMu serializes the windows so the ticker and a
	// synchronous Publish flush cannot interleave two windows.
	mu      sync.Mutex
	flushMu sync.Mutex
	pending []Batch
}

func NewFeed(cfg FeedConfig) *Feed {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultBatchInterval
	}
	if cfg.Buffer <= 0 {
		cfg.Buffer = defaultFeedBuffer
	}
	if cfg.MaxPending <= 0 {
		cfg.MaxPending = defaultMaxPending
	}
	f := &Feed{
		interval:   cfg.Interval,
		maxPending: cfg.MaxPending,
		out:        make(chan Batch, cfg.Buffer),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
	}
	go f.run()
	return f
}

func (f *Feed) Batches() <-chan Batch {
	return f.out
}

// Publish queues committed rows for the next window. When the window is full
// it flushes synchronously, so a slow consumer throttles the publisher instead
// of eating memory.
func (f *Feed) Publish(ctx context.Context, events []models.EventRow) error {
	if len(events) == 0 {
		return nil
	}
	// The caller may reuse its buffer for the next chunk: copy the rows.
	cp := make([]models.EventRow, len(events))
	copy(cp, events)

	f.mu.Lock()
	f.pending = append(f.pending, Batch{Events: cp})
	full := len(f.pending) >= f.maxPending
	f.mu.Unlock()

	if full {
		return f.flush(ctx)
	}
	return nil
}

// PublishReorg queues a rollback marker; it lands in the same window order as
// the events around it, so the consumer sees "events…, reorg, events…"
// exactly as the indexer produced them.
func (f *Feed) PublishReorg(ctx context.Context, fromBlock int64) error {
	if fromBlock <= 0 {
		return nil
	}
	f.mu.Lock()
	f.pending = append(f.pending, Batch{ReorgFrom: fromBlock})
	full := len(f.pending) >= f.maxPending
	f.mu.Unlock()

	if full {
		return f.flush(ctx)
	}
	return nil
}

// PublishRows publishes rows in whole-transaction units. A window must never
// split a transaction: the consumer replays one transaction atomically and
// would otherwise receive half of it (the batching timer can fire between two
// Publish calls, so the unit has to be the transaction itself).
// Rows must arrive in chain order.
func PublishRows(ctx context.Context, f *Feed, rows []models.EventRow) error {
	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].BlockNumber == rows[start].BlockNumber &&
			bytes.Equal(rows[end].TxHash, rows[start].TxHash) {
			end++
		}
		if err := f.Publish(ctx, rows[start:end]); err != nil {
			return err
		}
		start = end
	}
	return nil
}

// Close stops the batching loop, flushes the pending window and closes the
// channel — the consumer's "read until EOF". It waits for the loop to finish
// or for ctx to expire.
func (f *Feed) Close(ctx context.Context) error {
	f.closed.Do(func() { close(f.stop) })
	select {
	case <-f.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("feed shutdown: %w", ctx.Err())
	}
}

// run is the batching loop: flush on every tick, flush the remainder on Close.
func (f *Feed) run() {
	defer close(f.done)
	ticker := time.NewTicker(f.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			_ = f.flush(context.Background())
		case <-f.stop:
			_ = f.flush(context.Background())
			close(f.out)
			return
		}
	}
}

// flush hands the accumulated windows to the consumer in order. Adjacent event
// windows are merged into one batch so the consumer gets a real digest instead
// of one message per chunk; reorg markers stay unmerged (they must not be
// reordered with respect to the events around them).
//
// A flush interrupted by ctx puts the un-sent windows back at the head of the
// queue, so Close can still deliver them.
func (f *Feed) flush(ctx context.Context) error {
	f.flushMu.Lock()
	defer f.flushMu.Unlock()

	f.mu.Lock()
	pending := f.pending
	f.pending = nil
	f.mu.Unlock()

	if len(pending) == 0 {
		return nil
	}

	merged := make([]Batch, 0, len(pending))
	for _, b := range pending {
		if last := len(merged) - 1; last >= 0 &&
			len(merged[last].Events) > 0 && merged[last].ReorgFrom == 0 &&
			len(b.Events) > 0 && b.ReorgFrom == 0 {
			merged[last].Events = append(merged[last].Events, b.Events...)
			continue
		}
		merged = append(merged, b)
	}

	for i, b := range merged {
		select {
		case f.out <- b:
		case <-ctx.Done():
			f.mu.Lock()
			f.pending = append(append([]Batch(nil), merged[i:]...), f.pending...)
			f.mu.Unlock()
			return ctx.Err()
		}
	}
	return nil
}

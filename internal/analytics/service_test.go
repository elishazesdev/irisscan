package analytics

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"sync"
	"testing"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

const (
	// testPodA / testPodB are two pod addresses of the fixtures (lowercase, the
	// shape the decoder emits).
	testPodA = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testPodB = "0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// txHash builds a distinct 32-byte transaction hash per block, so rows of one
// block share a transaction and rows of different blocks never do.
func txHash(block int64) []byte {
	h := make([]byte, 32)
	binary.BigEndian.PutUint64(h[24:], uint64(block))
	return h
}

// takeRow builds a stored Take row the converter and the processor both
// accept: the whole quote rides in the payload, the amounts ride on the row.
func takeRow(t *testing.T, block int64, pod string) models.EventRow {
	t.Helper()
	args := indexer.TakeArgs{
		Pod:             pod,
		Borrower:        "0x1111111111111111111111111111111111111111",
		Solver:          "0x2222222222222222222222222222222222222222",
		CollateralToken: "0x00000000000000000000000000000000000000c1",
		DebtToken:       "0x00000000000000000000000000000000000000d1",
		Maturity:        "1700086400",
		Duration:        "86400",
		OverduePeriod:   "604800",
		FixedRate:       "50000000000000000",
		OverdueRate:     "100000000000000000",
		BondLltv:        "800000000000000000",
		Fee:             "10000000000000000",
		VenueBitmap:     "1",
		Receiver:        "0x3333333333333333333333333333333333333333",
		Blm:             "0x4444444444444444444444444444444444444444",
		Deadline:        "1700000000",
		Nonce:           "1",
	}
	payload, err := json.Marshal(args)
	require.NoError(t, err)

	coll := "1000000000000000000"
	debt := "2000000000000000000"
	bond := "500000000000000000"
	idx := "1000000000000000000"
	venue := int16(0)
	data := "0x"
	return models.EventRow{
		ChainID:         1,
		BlockNumber:     block,
		LogIndex:        0,
		TxHash:          txHash(block),
		Pod:             pod,
		Kind:            "Take",
		Timestamp:       1_700_000_000 + block,
		Payload:         payload,
		Collateral:      &coll,
		Debt:            &debt,
		Bond:            &bond,
		CollateralIndex: &idx,
		DebtIndex:       &idx,
		VenueID:         &venue,
		Data:            &data,
	}
}

// supplyRow builds a stored SupplyCollateral row (one ledger entry each).
func supplyRow(block int64, pod, amount string) models.EventRow {
	return models.EventRow{
		ChainID:     1,
		BlockNumber: block,
		LogIndex:    0,
		TxHash:      txHash(block),
		Pod:         pod,
		Kind:        "SupplyCollateral",
		Timestamp:   1_700_000_000 + block,
		Payload:     []byte(fmt.Sprintf(`{"amount":%q}`, amount)),
	}
}

// batch wraps rows into the feed's transport unit.
func batch(rows ...models.EventRow) indexer.Batch {
	return indexer.Batch{Events: rows}
}

// memSink is an in-memory analytics.Sink with the same incremental semantics
// as the PostgreSQL one: postings are upserted by entry id and only
// DeletePodCard removes them. It also records how many rows each save shipped,
// which is what proves a save is O(new entries) instead of O(all entries).
type memSink struct {
	mu         sync.Mutex
	cards      map[string]models.PodAnalytics
	entries    map[string]map[int]models.PodEntry
	deleted    []string
	writeSizes []int
}

func newMemSink() *memSink {
	return &memSink{
		cards:   map[string]models.PodAnalytics{},
		entries: map[string]map[int]models.PodEntry{},
	}
}

// SavePodCard upserts the card and the delta of postings it is handed.
func (m *memSink) SavePodCard(_ context.Context, _ int32, card models.PodAnalytics, entries []models.PodEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cards[card.Pod] = card
	m.writeSizes = append(m.writeSizes, len(entries))
	if m.entries[card.Pod] == nil {
		m.entries[card.Pod] = map[int]models.PodEntry{}
	}
	for _, e := range entries {
		m.entries[card.Pod][e.EntryID] = e
	}
	return nil
}

// DeletePodCard drops a pod, mirroring the storage behaviour.
func (m *memSink) DeletePodCard(_ context.Context, _ int32, pod string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.cards, pod)
	delete(m.entries, pod)
	m.deleted = append(m.deleted, pod)
	return nil
}

// card returns the last persisted analytics of a pod.
func (m *memSink) card(pod string) (models.PodAnalytics, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cards[pod]
	return c, ok
}

// postings returns the persisted entries of a pod ordered by entry id.
func (m *memSink) postings(pod string) []models.PodEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]models.PodEntry, 0, len(m.entries[pod]))
	for _, e := range m.entries[pod] {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EntryID < out[j].EntryID })
	return out
}

// fakeEnricher resolves the two Take values without touching a chain and can be
// told to fail — that is how the dead-letter path is exercised.
type fakeEnricher struct {
	prewarmErr error
	takeErr    error
}

// Prewarm pretends the batch round trip happened (or failed).
func (f *fakeEnricher) Prewarm(context.Context, []models.EventRow) error { return f.prewarmErr }

// TakeInfo returns a non-zero bond requirement, which planTake demands.
func (f *fakeEnricher) TakeInfo(context.Context, models.EventRow) (TakeInfo, error) {
	if f.takeErr != nil {
		return TakeInfo{}, f.takeErr
	}
	return TakeInfo{Fee: 10, BondRequirement: big.NewInt(1)}, nil
}

// newTestService wires a Service over the in-memory sink and a fake enricher,
// capturing warn/error logs so a test can assert on the dead-letter record.
func newTestService(t *testing.T, enricher TakeEnricher) (*Service, *memSink, *bytes.Buffer) {
	t.Helper()
	sink := newMemSink()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	svc, err := New(Config{ChainID: 1, Sink: sink, Enricher: enricher, Logger: logger})
	require.NoError(t, err)
	return svc, sink, &logs
}

// TestApplyReorgKeepsStateBlockAndLinksReversal covers items 7 and 8 together:
// after a rollback pod_analytics.state_block must equal what pods.state_block
// holds (the pod's last live event), and pod_entries must carry the reversal
// linked to the original it reverses.
func TestApplyReorgKeepsStateBlockAndLinksReversal(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, sink, _ := newTestService(t, &fakeEnricher{})

	r.NoError(svc.Apply(ctx, batch(takeRow(t, 100, testPodA))))
	r.NoError(svc.Apply(ctx, batch(supplyRow(101, testPodA, "1000"))))
	r.NoError(svc.Apply(ctx, batch(supplyRow(102, testPodA, "2000"))))

	before, ok := sink.card(testPodA)
	r.True(ok, "the card must exist before the reorg")
	r.Equal(int64(102), before.StateBlock, "state_block before the reorg")

	// Roll block 102 back: 100 (Take) and 101 (supply) stay.
	r.NoError(svc.Apply(ctx, indexer.Batch{ReorgFrom: 102}))

	after, ok := sink.card(testPodA)
	r.True(ok, "the pod survives: its Take is below the reorg point")
	r.Equal(int64(101), after.StateBlock,
		"state_block must be the last live event (pods.state_block), not 0")

	entries := sink.postings(testPodA)
	var original, reversal *models.PodEntry
	for i := range entries {
		e := &entries[i]
		switch {
		case e.BlockNumber == 102 && e.ReversesEntryID == nil:
			original = e
		case e.ReversesEntryID != nil:
			reversal = e
		}
	}
	r.NotNil(original, "the original must stay in pod_entries: it is the reversal's target")
	r.NotNil(reversal, "the reversal must be persisted with reverses_entry_id set")
	r.NotNil(reversal.ReversesEntryID)
	r.Equal(original.EntryID, *reversal.ReversesEntryID,
		"the audit chain must point at the original entry")
	r.Equal(after.EntryCount, len(entries),
		"entry_count must match the postings the card renders")
}

// TestApplyReorgDropsPodTakenOnOrphanedBranch: a pod whose Take lived on the
// removed branch has no state left, so its card and its postings go with it.
func TestApplyReorgDropsPodTakenOnOrphanedBranch(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, sink, _ := newTestService(t, &fakeEnricher{})

	r.NoError(svc.Apply(ctx, batch(takeRow(t, 100, testPodA))))
	_, ok := sink.card(testPodA)
	r.True(ok)

	r.NoError(svc.Apply(ctx, indexer.Batch{ReorgFrom: 100}))

	_, ok = sink.card(testPodA)
	r.False(ok, "the card of a rolled-back Take must be deleted")
	r.Contains(sink.deleted, testPodA)
}

// TestApplyWritesOnlyNewPostings reproduces the O(n²) write pattern: before
// the fix every save shipped the pod's whole posting history (and the storage
// layer deleted and re-inserted all of it). Now the first save ships the Take
// and the next one ships exactly the new entry.
func TestApplyWritesOnlyNewPostings(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, sink, _ := newTestService(t, &fakeEnricher{})

	r.NoError(svc.Apply(ctx, batch(takeRow(t, 100, testPodA)))) // 3 entries
	r.NoError(svc.Apply(ctx, batch(supplyRow(101, testPodA, "1000"))))

	r.Equal([]int{3, 1}, sink.writeSizes,
		"each save must ship only the postings that are not on disk yet")
}

// TestApplyDeadLettersMalformedTake: a Take whose stored quote is not a
// decimal used to panic the consumer goroutine (mustDec) and take the process
// down. It must be quarantined instead — the batch continues and the healthy
// pod is still written.
func TestApplyDeadLettersMalformedTake(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, sink, logs := newTestService(t, &fakeEnricher{})

	r.NoError(svc.Apply(ctx, batch(takeRow(t, 100, testPodA))))

	broken := takeRow(t, 101, testPodB)
	broken.Payload = []byte(`{"borrower":"0x1111111111111111111111111111111111111111",` +
		`"solver":"0x2222222222222222222222222222222222222222",` +
		`"collateralToken":"0x00000000000000000000000000000000000000c1",` +
		`"debtToken":"0x00000000000000000000000000000000000000d1",` +
		`"duration":"not-a-number","overduePeriod":"604800","fixedRate":"1",` +
		`"overdueRate":"1","bondLltv":"1","venueBitmap":"1"}`)

	err := svc.Apply(ctx, batch(broken, supplyRow(102, testPodA, "3000")))
	r.NoError(err, "a single unrecoverable row must not stop the indexer")

	_, ok := sink.card(testPodB)
	r.False(ok, "the broken pod must not get a card")
	card, ok := sink.card(testPodA)
	r.True(ok, "the healthy pod of the same batch must still be written")
	r.Equal(int64(102), card.StateBlock)
	r.Contains(logs.String(), "analytics dead-letter")
}

// TestApplySurvivesEnricherFailure: a transient RPC failure that outlives the
// enricher's retries used to bubble up as an error and cancel runCtx. Now the
// Take is dead-lettered and Apply returns nil.
func TestApplySurvivesEnricherFailure(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	enricher := &fakeEnricher{
		prewarmErr: fmt.Errorf("aggregate3 eth_call: connection refused"),
		takeErr:    fmt.Errorf("aggregate3 eth_call: connection refused"),
	}
	svc, sink, logs := newTestService(t, enricher)

	err := svc.Apply(ctx, batch(takeRow(t, 100, testPodA)))
	r.NoError(err, "an enricher failure must not stop the indexer")

	_, ok := sink.card(testPodA)
	r.False(ok, "the Take could not be enriched, so no card is written")
	r.Contains(logs.String(), "analytics dead-letter")
}

// TestPruneBoundsReplayIndexes: the per-pod key list must stay inside the
// retention window — plus the newest key below it, which is the floor a reorg
// needs to recompute state_block for a pod whose remaining events are older
// than the window. Before the fix the list grew for the whole process
// lifetime and savePod walked all of it on every batch (O(n²)).
func TestPruneBoundsReplayIndexes(t *testing.T) {
	r := require.New(t)
	svc, _, _ := newTestService(t, &fakeEnricher{})

	for block := int64(1); block <= 5000; block++ {
		svc.keys[testPodA] = append(svc.keys[testPodA], iris.EventKey{
			BlockNumber: uint64(block), LogIndex: 0,
		})
	}

	svc.prune(4000)

	keys := svc.keys[testPodA]
	r.Len(keys, 1002, "floor (3999) + the 1001 in-window keys")
	r.Equal(uint64(3999), keys[0].BlockNumber, "the floor is the newest key below the cutoff")
	r.Equal(uint64(5000), keys[len(keys)-1].BlockNumber, "the newest key is never dropped")

	// A second prune with a moved cutoff keeps exactly one floor again.
	svc.prune(4500)
	keys = svc.keys[testPodA]
	r.Len(keys, 502, "floor (4499) + the 501 in-window keys")
	r.Equal(uint64(4499), keys[0].BlockNumber)
}

// TestApplyIgnoresDuplicateTransaction: a re-read after a cursor race must not
// double-book the transaction nor rewrite the card.
func TestApplyIgnoresDuplicateTransaction(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, sink, _ := newTestService(t, &fakeEnricher{})

	row := takeRow(t, 100, testPodA)
	r.NoError(svc.Apply(ctx, batch(row)))
	writes := len(sink.writeSizes)

	r.NoError(svc.Apply(ctx, batch(row)))
	r.Len(sink.writeSizes, writes, "a duplicate transaction must not rewrite the card")
}

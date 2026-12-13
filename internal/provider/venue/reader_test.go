package venue

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"

	"github.com/ethereum/go-ethereum/common"
)

func testLoan() iris.Loan {
	return iris.Loan{CollateralToken: testCollToken, DebtToken: testDebtToken}
}

func testPos() iris.Position {
	return iris.Position{VenueID: 0, Data: common.FromHex(testVenueDataHex)}
}

func TestNewReaderAppliesConfigDefaults(t *testing.T) {
	r, _, _ := newTestReader(t, Config{})
	cfg := r.Config()
	if cfg.BatchSize != DefaultBatchSize {
		t.Errorf("BatchSize = %d, want %d", cfg.BatchSize, DefaultBatchSize)
	}
	if cfg.CacheTTL != DefaultCacheTTL {
		t.Errorf("CacheTTL = %s, want %s", cfg.CacheTTL, DefaultCacheTTL)
	}
	if cfg.RefreshInterval != DefaultRefreshInterval {
		t.Errorf("RefreshInterval = %s, want %s", cfg.RefreshInterval, DefaultRefreshInterval)
	}
	if cfg.StaleAfter != DefaultStaleAfter {
		t.Errorf("StaleAfter = %s, want %s", cfg.StaleAfter, DefaultStaleAfter)
	}
	if cfg.RetryAttempts != DefaultRetryAttempts {
		t.Errorf("RetryAttempts = %d, want %d", cfg.RetryAttempts, DefaultRetryAttempts)
	}
	if cfg.RetryBackoff != DefaultRetryBackoff {
		t.Errorf("RetryBackoff = %s, want %s", cfg.RetryBackoff, DefaultRetryBackoff)
	}

	// an explicit value survives, the rest still default.
	r2, _, _ := newTestReader(t, Config{BatchSize: 5})
	if r2.Config().BatchSize != 5 || r2.Config().CacheTTL != DefaultCacheTTL {
		t.Errorf("partial config = %+v, want BatchSize 5 and defaulted TTL", r2.Config())
	}
}

func TestNewReaderRejectsMissingDependencies(t *testing.T) {
	if _, err := NewReader(nil, nil, common.Address{}, common.Address{}, Config{}, nil); err == nil {
		t.Error("NewReader(nil registry) = nil error, want a failure")
	}
	reg := testRegistry(t)
	if _, err := NewReader(reg, nil, common.Address{}, common.Address{}, Config{}, nil); err == nil {
		t.Error("NewReader(nil client) = nil error, want a failure")
	}
}

func TestIndicesCachesWithinTTL(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	base := time.Now()
	r.now = func() time.Time { return base }

	coll, debt, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base)
	if err != nil {
		t.Fatalf("Indices: %v", err)
	}
	if coll.Int64() != 1_000_000 || debt.Int64() != 2_000_000 {
		t.Errorf("indices = %s/%s, want 1000000/2000000", coll, debt)
	}
	if caller.count() != 1 {
		t.Fatalf("eth_calls = %d, want 1", caller.count())
	}

	base = base.Add(r.cfg.CacheTTL / 2)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices (cached): %v", err)
	}
	if caller.count() != 1 {
		t.Errorf("eth_calls = %d after a cache hit, want 1", caller.count())
	}
}

func TestIndicesRefreshesAfterTTLWithThrottle(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	base := time.Now()
	r.now = func() time.Time { return base }

	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices: %v", err)
	}

	base = base.Add(r.cfg.CacheTTL + time.Second)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices (bounded-stale): %v", err)
	}
	if caller.count() != 1 {
		t.Errorf("eth_calls = %d, want 1 (refresh throttled)", caller.count())
	}

	base = base.Add(r.cfg.RefreshInterval)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices (refresh): %v", err)
	}
	if caller.count() != 2 {
		t.Errorf("eth_calls = %d, want 2 (refreshed after the throttle)", caller.count())
	}
}

func TestIndicesServesBoundedStaleWhenRefreshFails(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	base := time.Now()
	r.now = func() time.Time { return base }

	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices: %v", err)
	}
	caller.err = errors.New("node down")

	base = base.Add(r.cfg.RefreshInterval + time.Second) // > TTL, < StaleAfter
	coll, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base)
	if err != nil {
		t.Fatalf("Indices inside StaleAfter must serve the cached value, got %v", err)
	}
	if coll.Int64() != 1_000_000 {
		t.Errorf("collateralIndex = %s, want the cached 1000000", coll)
	}
}

func TestIndicesFailsBeyondStaleAfter(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	base := time.Now()
	r.now = func() time.Time { return base }

	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices: %v", err)
	}
	caller.err = errors.New("node down")

	base = base.Add(r.cfg.StaleAfter + time.Second)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err == nil {
		t.Fatal("Indices beyond StaleAfter with a dead node = nil error, want a failure")
	}
}

func TestSetHeadInvalidatesByBlock(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	base := time.Now()
	r.now = func() time.Time { return base }

	r.SetHead(100)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices@100: %v", err)
	}
	if caller.blockOf(0) != 100 {
		t.Errorf("eth_call block = %d, want 100 (pinned)", caller.blockOf(0))
	}
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices@100 (cached): %v", err)
	}
	if caller.count() != 1 {
		t.Errorf("eth_calls = %d, want 1 (same block, same key)", caller.count())
	}

	r.SetHead(200)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices@200: %v", err)
	}
	if caller.count() != 2 {
		t.Errorf("eth_calls = %d, want 2 (another block is another key)", caller.count())
	}
	if caller.blockOf(1) != 200 {
		t.Errorf("eth_call block = %d, want 200", caller.blockOf(1))
	}
}

func TestSetHeadPrunesThePreviousHead(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestReader(t, Config{})
	base := time.Now()
	r.now = func() time.Time { return base }

	r.SetHead(100)
	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices@100: %v", err)
	}
	if got := r.states.len(); got != 1 {
		t.Fatalf("cached entries after one read = %d, want 1", got)
	}

	// the next cycle pins another block: the old key is dead weight and goes.
	r.SetHead(200)
	if got := r.states.len(); got != 0 {
		t.Errorf("entries of the moved-away head = %d, want 0", got)
	}

	// a read that raced the move must not resurrect its key.
	r.putState(stateKey{VenueID: 0, Block: 100}, VenueState{Block: 100})
	if got := r.states.len(); got != 0 {
		t.Errorf("entries after a put of the old head = %d, want 0", got)
	}

	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), base); err != nil {
		t.Fatalf("Indices@200: %v", err)
	}
	if got := r.states.len(); got != 1 {
		t.Errorf("entries after the new head filled in = %d, want 1", got)
	}

	r.SetHead(200) // same head: must not throw the fresh key away
	if got := r.states.len(); got != 1 {
		t.Errorf("entries after re-pinning the same head = %d, want 1", got)
	}
}

func TestRefreshChunksDedupsAndPinsOneBlock(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{BatchSize: 20})

	// 13 pods on market A, 12 on market B (same venue, another venueData).
	pods := make([]PodState, 0, 25)
	for i := 0; i < 13; i++ {
		pods = append(pods, testPodState("0xaaa", testCollToken, testDebtToken, testVenueDataHex))
	}
	for i := 0; i < 12; i++ {
		pods = append(pods, testPodState("0xbbb", testCollToken, testDebtToken, "0x02"))
	}

	if errs := r.Refresh(ctx, 12345, pods); len(errs) != 0 {
		t.Fatalf("Refresh = %v, want no errors", errs)
	}
	if caller.count() != 2 {
		t.Fatalf("eth_calls = %d, want 2 chunks (20 + 5 pods)", caller.count())
	}
	if got := len(caller.subCalls(0)); got != 6 {
		t.Errorf("chunk 1 has %d sub-calls, want 6 (2 markets x 3, deduplicated)", got)
	}
	if got := len(caller.subCalls(1)); got != 3 {
		t.Errorf("chunk 2 has %d sub-calls, want 3 (1 market x 3)", got)
	}
	for i := 0; i < caller.count(); i++ {
		if b := caller.blockOf(i); b != 12345 {
			t.Errorf("chunk %d pinned to block %d, want 12345", i, b)
		}
		for _, c := range caller.subCalls(i) {
			if !c.AllowFailure {
				t.Errorf("chunk %d carries a strict sub-call", i)
			}
		}
	}
	// Refresh pins the reader, so Indices serves exactly what was read.
	if r.Head() != 12345 {
		t.Errorf("Head() = %d, want 12345 (Refresh pins it)", r.Head())
	}
	if _, _, err := r.Indices(ctx, "0xaaa", testLoan(), testPos(), time.Now()); err != nil {
		t.Fatalf("Indices after Refresh: %v", err)
	}
	if caller.count() != 2 {
		t.Errorf("eth_calls = %d after Indices, want 2 (served from the Refresh)", caller.count())
	}
}

func TestRefreshReportsErrorsPerItem(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})

	good := testPodState("0xaaa", testCollToken, testDebtToken, testVenueDataHex)
	bad := testPodState("0xbbb", testCollToken, testDebtToken, testVenueDataHex)
	bad.VenueID = 9

	errs := r.Refresh(ctx, 777, []PodState{good, bad})
	if len(errs) != 1 {
		t.Fatalf("Refresh = %d errors, want 1", len(errs))
	}
	var ie *ItemError
	if !errors.As(errs[0], &ie) {
		t.Fatalf("error = %T, want *ItemError", errs[0])
	}
	if ie.Pod != "0xbbb" || ie.VenueID != 9 {
		t.Errorf("ItemError = pod %s venue %d, want 0xbbb/9", ie.Pod, ie.VenueID)
	}
	if !strings.Contains(errs[0].Error(), "not in the config") {
		t.Errorf("error must name the cause: %v", errs[0])
	}
	if caller.count() != 1 {
		t.Errorf("eth_calls = %d, want 1 (the healthy pod still refreshed)", caller.count())
	}
	if _, err := r.venueState(ctx, good); err != nil {
		t.Errorf("the healthy pod must be cached: %v", err)
	}
}

func TestRefreshRevertedIndicesIsAPerItemError(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	caller.script.revert["indices"] = true

	errs := r.Refresh(ctx, 5, []PodState{testPodState("0xaaa", testCollToken, testDebtToken, testVenueDataHex)})
	if len(errs) != 1 {
		t.Fatalf("Refresh = %d errors, want 1", len(errs))
	}
	if !strings.Contains(errs[0].Error(), "adapter.indices") {
		t.Errorf("error must name the failing call: %v", errs[0])
	}
	if _, err := r.venueState(ctx, testPodState("0xaaa", testCollToken, testDebtToken, testVenueDataHex)); err == nil {
		t.Error("a reverted indices must not be cached")
	}
}

func TestIndicesDegradesOnlyTheFailedSubCall(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	caller.script.revert["price"] = true

	coll, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), time.Now())
	if err != nil {
		t.Fatalf("Indices must survive a reverted price: %v", err)
	}
	if coll.Int64() != 1_000_000 {
		t.Errorf("collateralIndex = %s, want 1000000", coll)
	}
	state, err := r.venueState(ctx, testPodState("0xpod", testCollToken, testDebtToken, testVenueDataHex))
	if err != nil {
		t.Fatalf("venueState: %v", err)
	}
	if state.Price != nil {
		t.Errorf("Price = %s, want nil after its sub-call reverted", state.Price)
	}
	if state.LLTV == nil {
		t.Error("LLTV must still be filled: its sub-call succeeded")
	}
}

func TestIndicesFailsWhenIndicesReverts(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	caller.script.revert["indices"] = true

	_, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), time.Now())
	if err == nil {
		t.Fatal("Indices with a reverted adapter.indices = nil error, want a failure")
	}
	var ie *ItemError
	if !errors.As(err, &ie) {
		t.Fatalf("error = %T, want *ItemError", err)
	}
	if ie.Call != "adapter.indices" || ie.Pod != "0xpod" {
		t.Errorf("ItemError = call %q pod %q, want adapter.indices/0xpod", ie.Call, ie.Pod)
	}
}

func TestBondCachesPerDebtToken(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{})
	token := common.HexToAddress(testDebtToken)

	p, err := r.Bond(ctx, token)
	if err != nil {
		t.Fatalf("Bond: %v", err)
	}
	if p.Slope.Int64() != 83_460_000_000_000 {
		t.Errorf("slope = %s", p.Slope)
	}
	if p.Intercept.Sign() != 0 {
		t.Errorf("intercept = %s, want 0", p.Intercept)
	}
	if caller.count() != 1 {
		t.Fatalf("eth_calls = %d, want 1", caller.count())
	}

	if _, err := r.Bond(ctx, token); err != nil {
		t.Fatalf("Bond (cached): %v", err)
	}
	if caller.count() != 1 {
		t.Errorf("eth_calls = %d after a cache hit, want 1", caller.count())
	}
}

func TestAggregateRetriesTransientFailure(t *testing.T) {
	ctx := context.Background()
	r, caller, _ := newTestReader(t, Config{RetryAttempts: 3, RetryBackoff: time.Millisecond})
	caller.failFirst = 2

	if _, _, err := r.Indices(ctx, "0xpod", testLoan(), testPos(), time.Now()); err != nil {
		t.Fatalf("Indices must survive two transient failures: %v", err)
	}
	if caller.count() != 1 {
		t.Errorf("eth_calls = %d, want 1 (two attempts failed before it)", caller.count())
	}

	r2, caller2, _ := newTestReader(t, Config{RetryAttempts: 1, RetryBackoff: time.Millisecond})
	caller2.failFirst = 1
	if _, _, err := r2.Indices(ctx, "0xpod", testLoan(), testPos(), time.Now()); err == nil {
		t.Fatal("Indices with retries exhausted = nil error, want a failure")
	}
}

func TestAggregateStopsOnCanceledContext(t *testing.T) {
	r, caller, _ := newTestReader(t, Config{RetryAttempts: 5, RetryBackoff: time.Hour})
	caller.failFirst = 5

	calls, err := r.reg.BlmCalls(common.HexToAddress(testBlmAddr), common.HexToAddress(testDebtToken))
	if err != nil {
		t.Fatalf("BlmCalls: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.aggregate(ctx, calls, nil); err == nil {
		t.Fatal("aggregate with a canceled ctx = nil error, want a failure")
	}
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := New(validChart())
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	return e
}

func line(acc AccountCode, asset Asset, isDebit bool, amount int64) Line {
	return Line{Account: acc, Asset: asset, IsDebit: isDebit, Amount: big.NewInt(amount)}
}

func entry(key, desc string, lines ...Line) Entry {
	return Entry{IdempotencyKey: key, Desc: desc, Lines: lines}
}

func mustPost(t *testing.T, e *Engine, entry Entry) int {
	t.Helper()
	id, err := e.Post(context.Background(), entry)
	if err != nil {
		t.Fatalf("Post(%q) error: %v", entry.IdempotencyKey, err)
	}
	return id
}

func assertBalance(t *testing.T, e *Engine, acc AccountCode, asset Asset, want int64) {
	t.Helper()
	got := e.Balance(acc, asset)
	if got.Cmp(big.NewInt(want)) != 0 {
		t.Fatalf("Balance(%s, %s) = %s, want %d", acc, asset, got.String(), want)
	}
}

func TestPostRejectsBadMetadata(t *testing.T) {
	e := newTestEngine(t)

	if _, err := e.Post(context.Background(), entry("", "no key",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10),
	)); !errors.Is(err, ErrIdempotencyKeyRequired) {
		t.Fatalf("missing key: got %v, want %v", err, ErrIdempotencyKeyRequired)
	}

	if _, err := e.Post(context.Background(), entry("k1", "one line",
		line("cash", "WETH", true, 10),
	)); !errors.Is(err, ErrEmptyLines) {
		t.Fatalf("single line: got %v, want %v", err, ErrEmptyLines)
	}
}

func TestPostRejectsBadLines(t *testing.T) {
	tests := []struct {
		name  string
		lines []Line
		want  error
	}{
		{"unknown account", []Line{
			line("cash", "WETH", true, 10), line("nope", "WETH", false, 10),
		}, ErrAccountNotFound},
		{"empty account code", []Line{
			{Asset: "WETH", IsDebit: true, Amount: big.NewInt(10)},
			line("capital", "WETH", false, 10),
		}, ErrEmptyAccountCode},
		{"empty asset", []Line{
			line("cash", "", true, 10), line("capital", "WETH", false, 10),
		}, ErrEmptyAsset},
		{"nil amount", []Line{
			{Account: "cash", Asset: "WETH", IsDebit: true},
			line("capital", "WETH", false, 10),
		}, ErrInvalidAmount},
		{"zero amount", []Line{
			line("cash", "WETH", true, 0), line("capital", "WETH", false, 10),
		}, ErrInvalidAmount},
		{"negative amount", []Line{
			line("cash", "WETH", true, -5), line("capital", "WETH", false, -5),
		}, ErrInvalidAmount},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestEngine(t)
			_, err := e.Post(context.Background(), entry("k", "bad line", tt.lines...))
			if !errors.Is(err, tt.want) {
				t.Fatalf("Post() = %v, want %v", err, tt.want)
			}
			if len(e.Journal()) != 0 {
				t.Fatalf("failed post must not touch the journal, got %d entries", len(e.Journal()))
			}
		})
	}
}

// Debit == Credit must hold for every asset on its own: 100 WETH in and 100
// USDC out is not a balanced entry.
func TestPostRequiresBalancePerAsset(t *testing.T) {
	e := newTestEngine(t)

	_, err := e.Post(context.Background(), entry("swap", "mixed assets",
		line("cash", "WETH", true, 100),
		line("capital", "USDC", false, 100),
	))
	if !errors.Is(err, ErrDisbalance) {
		t.Fatalf("Post() = %v, want %v", err, ErrDisbalance)
	}
}

// A single entry may touch several assets as long as each asset balances.
func TestPostMultiCommoditySingleEntry(t *testing.T) {
	e := newTestEngine(t)

	mustPost(t, e, entry("evt:1", "deposit WETH and weETH",
		line("cash", "WETH", true, 100),
		line("capital", "WETH", false, 100),
		line("cash", "weETH", true, 50),
		line("capital", "weETH", false, 50),
	))

	assertBalance(t, e, "cash", "WETH", 100)
	assertBalance(t, e, "cash", "weETH", 50)
	assertBalance(t, e, "capital", "WETH", 100)
	assertBalance(t, e, "capital", "weETH", 50)

	for _, asset := range []Asset{"WETH", "weETH"} {
		assets, liab, equity := e.Totals(asset)
		rhs := new(big.Int).Add(liab, equity)
		if assets.Cmp(rhs) != 0 {
			t.Fatalf("asset %s: assets %s != liab+equity %s", asset, assets, rhs)
		}
	}
	if err := e.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}
}

func TestPostRejectsNegativeBalance(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
	))

	_, err := e.Post(context.Background(), entry("evt:2", "overdraw",
		line("cash", "WETH", false, 200), line("capital", "WETH", true, 200),
	))
	if !errors.Is(err, ErrNegativeDisallowed) {
		t.Fatalf("Post() = %v, want %v", err, ErrNegativeDisallowed)
	}

	// A rejected entry must leave no trace: no journal entry, no balance
	// change and the idempotency key stays free.
	if got := len(e.Journal()); got != 1 {
		t.Fatalf("journal length = %d, want 1", got)
	}
	assertBalance(t, e, "cash", "WETH", 100)

	retry, err := e.Post(context.Background(), entry("evt:2", "corrected",
		line("cash", "WETH", false, 40), line("capital", "WETH", true, 40),
	))
	if err != nil || retry != 2 {
		t.Fatalf("retry with the same key = (%d, %v), want (2, nil)", retry, err)
	}
}

// Accounts flagged AllowNegative (expense/loss/contra accounts) may go below
// zero: this is how debit-side equity postings work.
func TestPostAllowsNegativeWhenFlagged(t *testing.T) {
	e, err := New(Chart{
		{Code: "cash", Type: TypeAsset},
		{Code: "capital", Type: TypeEquity},
		{Code: "expense", Type: TypeEquity, AllowNegative: true},
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	mustPost(t, e, entry("evt:1", "accrue expense",
		line("expense", "WETH", true, 7), line("capital", "WETH", false, 7),
	))
	assertBalance(t, e, "expense", "WETH", -7)
	assertBalance(t, e, "capital", "WETH", 7)
}

func TestPostDuplicateIdempotencyKey(t *testing.T) {
	e := newTestEngine(t)
	first := mustPost(t, e, entry("eth:0xabc:0", "first",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10),
	))

	_, err := e.Post(context.Background(), entry("eth:0xabc:0", "replay",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10),
	))
	if !errors.Is(err, ErrDuplicateEvent) {
		t.Fatalf("Post() = %v, want %v", err, ErrDuplicateEvent)
	}
	if got := len(e.Journal()); got != 1 {
		t.Fatalf("journal length = %d, want 1", got)
	}
	if got := e.Balance("cash", "WETH"); got.Int64() != 10 {
		t.Fatalf("balance = %s, want 10", got)
	}
	if first != 1 {
		t.Fatalf("first id = %d, want 1", first)
	}
}

// The stored entry must not share memory with the caller's input.
func TestPostDeepCopiesInput(t *testing.T) {
	e := newTestEngine(t)

	amount := big.NewInt(100)
	lines := []Line{
		{Account: "cash", Asset: "WETH", IsDebit: true, Amount: amount},
		{Account: "capital", Asset: "WETH", IsDebit: false, Amount: amount},
	}
	mustPost(t, e, entry("evt:1", "deposit", lines...))

	amount.SetInt64(999)
	lines[0].Account = "debt"

	assertBalance(t, e, "cash", "WETH", 100)
	journal := e.Journal()
	if journal[0].Lines[0].Account != "cash" {
		t.Fatalf("journal line mutated by caller: %+v", journal[0].Lines[0])
	}
}

// Getters must never hand out pointers into engine state.
func TestGettersReturnCopies(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
	))

	bal := e.Balance("cash", "WETH")
	bal.SetInt64(7)
	assertBalance(t, e, "cash", "WETH", 100)

	journal := e.Journal()
	journal[0].Lines[0].Amount.SetInt64(7)
	journal[0].Desc = "tampered"
	got, ok := e.EntryByID(1)
	if !ok || got.Desc != "deposit" || got.Lines[0].Amount.Int64() != 100 {
		t.Fatalf("journal mutated through returned copy: %+v", got)
	}
	if ids := e.Accounts(); len(ids) != 4 {
		t.Fatalf("Accounts() len = %d, want 4", len(ids))
	}
}

func TestPostTimestamp(t *testing.T) {
	e := newTestEngine(t)
	blockTs := time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)

	onChain := entry("evt:1", "from chain",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10))
	onChain.Ts = blockTs
	mustPost(t, e, onChain)

	mustPost(t, e, entry("evt:2", "fallback",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10)))

	journal := e.Journal()
	if !journal[0].Ts.Equal(blockTs) {
		t.Fatalf("entry 1 Ts = %s, want block timestamp %s", journal[0].Ts, blockTs)
	}
	if journal[1].Ts.IsZero() {
		t.Fatal("entry 2 Ts must fall back to now, got zero time")
	}
}

func TestReverse(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
	))

	reversalID, err := e.Reverse(context.Background(), 1, "rev:evt:1", "wrong amount")
	if err != nil {
		t.Fatalf("Reverse() error: %v", err)
	}
	if reversalID != 2 {
		t.Fatalf("reversal id = %d, want 2", reversalID)
	}

	assertBalance(t, e, "cash", "WETH", 0)
	assertBalance(t, e, "capital", "WETH", 0)
	if err := e.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}

	reversal, ok := e.EntryByID(2)
	if !ok {
		t.Fatal("reversal entry not found")
	}
	if reversal.ReversesEntryID == nil || *reversal.ReversesEntryID != 1 {
		t.Fatalf("ReversesEntryID = %v, want 1", reversal.ReversesEntryID)
	}
	if !strings.Contains(reversal.Desc, "wrong amount") {
		t.Fatalf("reversal Desc must keep the reason, got %q", reversal.Desc)
	}
	for i, orig := range []Line{
		{Account: "cash", Asset: "WETH", IsDebit: true, Amount: big.NewInt(100)},
		{Account: "capital", Asset: "WETH", IsDebit: false, Amount: big.NewInt(100)},
	} {
		got := reversal.Lines[i]
		if got.IsDebit == orig.IsDebit || got.Account != orig.Account ||
			got.Amount.Cmp(orig.Amount) != 0 {
			t.Fatalf("line %d not inverted: got %+v, want %+v", i, got, orig)
		}
	}

	if rid, ok := e.ReversalOf(1); !ok || rid != 2 {
		t.Fatalf("ReversalOf(1) = (%d, %v), want (2, true)", rid, ok)
	}
}

// Reversing an entry undoes its state, so the original idempotency key must
// become available again — this is what allows a reorg to replay the
// canonical chain (the same event booked once more).
func TestReverseFreesIdempotencyKey(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
	))

	if _, err := e.Post(context.Background(), entry("evt:1", "duplicate", line("cash", "WETH", true, 1), line("capital", "WETH", false, 1))); !errors.Is(err, ErrDuplicateEvent) {
		t.Fatalf("duplicate before reversal = %v, want %v", err, ErrDuplicateEvent)
	}

	if _, err := e.Reverse(context.Background(), 1, "rev:1", "reorg"); err != nil {
		t.Fatalf("Reverse() error: %v", err)
	}
	assertBalance(t, e, "cash", "WETH", 0)

	// The same event is replayed after the reversal.
	id, err := e.Post(context.Background(), entry("evt:1", "replayed",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
	))
	if err != nil {
		t.Fatalf("replay after reversal = %v, want nil", err)
	}
	if id != 3 {
		t.Fatalf("replay id = %d, want 3", id)
	}
	assertBalance(t, e, "cash", "WETH", 100)
	if err := e.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}
}

func TestReverseRules(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
	))

	t.Run("not found", func(t *testing.T) {
		if _, err := e.Reverse(context.Background(), 42, "rev:42", "x"); !errors.Is(err, ErrEntryNotFound) {
			t.Fatalf("Reverse(missing) = %v, want %v", err, ErrEntryNotFound)
		}
	})
	t.Run("requires reason", func(t *testing.T) {
		if _, err := e.Reverse(context.Background(), 1, "rev:1", ""); !errors.Is(err, ErrReasonRequired) {
			t.Fatalf("Reverse(no reason) = %v, want %v", err, ErrReasonRequired)
		}
	})
	t.Run("requires key", func(t *testing.T) {
		if _, err := e.Reverse(context.Background(), 1, "", "reason"); !errors.Is(err, ErrIdempotencyKeyRequired) {
			t.Fatalf("Reverse(no key) = %v, want %v", err, ErrIdempotencyKeyRequired)
		}
	})
	t.Run("first reversal succeeds", func(t *testing.T) {
		if _, err := e.Reverse(context.Background(), 1, "rev:1", "reason"); err != nil {
			t.Fatalf("Reverse() error: %v", err)
		}
	})
	t.Run("second reversal rejected", func(t *testing.T) {
		if _, err := e.Reverse(context.Background(), 1, "rev:2", "reason"); !errors.Is(err, ErrAlreadyReversed) {
			t.Fatalf("Reverse() twice = %v, want %v", err, ErrAlreadyReversed)
		}
	})
	t.Run("post-linked reversal of a reversed entry rejected", func(t *testing.T) {
		id := 1
		manual := entry("evt:manual", "manual reversal",
			line("cash", "WETH", false, 100), line("capital", "WETH", true, 100))
		manual.ReversesEntryID = &id
		_, err := e.Post(context.Background(), manual)
		if !errors.Is(err, ErrAlreadyReversed) {
			t.Fatalf("Post() = %v, want %v", err, ErrAlreadyReversed)
		}
	})
	t.Run("post-linked reversal of unknown entry rejected", func(t *testing.T) {
		id := 99
		manual := entry("evt:missing", "unknown target",
			line("cash", "WETH", false, 100), line("capital", "WETH", true, 100))
		manual.ReversesEntryID = &id
		_, err := e.Post(context.Background(), manual)
		if !errors.Is(err, ErrEntryNotFound) {
			t.Fatalf("Post() = %v, want %v", err, ErrEntryNotFound)
		}
	})
	t.Run("reversal key must be unique", func(t *testing.T) {
		other := mustPost(t, e, entry("evt:2", "second deposit",
			line("cash", "WETH", true, 5), line("capital", "WETH", false, 5),
		))
		if _, err := e.Reverse(context.Background(), other, "rev:1", "reason"); !errors.Is(err, ErrDuplicateEvent) {
			t.Fatalf("Reverse() = %v, want %v", err, ErrDuplicateEvent)
		}
	})
}

func TestPostRespectsCancelledContext(t *testing.T) {
	e := newTestEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := e.Post(ctx, entry("evt:1", "cancelled",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10),
	)); !errors.Is(err, context.Canceled) {
		t.Fatalf("Post() = %v, want %v", err, context.Canceled)
	}
}

func TestConcurrentPostsAreSerialized(t *testing.T) {
	e := newTestEngine(t)

	const n = 64
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := e.Post(context.Background(), entry(fmt.Sprintf("evt:%d", i), "concurrent",
				line("cash", "WETH", true, 10), line("capital", "WETH", false, 10),
			))
			if err != nil {
				t.Errorf("Post(evt:%d) error: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	if got := len(e.Journal()); got != n {
		t.Fatalf("journal length = %d, want %d", got, n)
	}
	assertBalance(t, e, "cash", "WETH", int64(n)*10)
	if err := e.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}
}

func ptrInt(v int) *int { return &v }

// A reversal must be bound to the correcting event (block timestamp +
// EventRef) instead of inheriting the original one.
func TestReverseTakesTimestampAndEvent(t *testing.T) {
	e := newTestEngine(t)
	blockTs := time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)

	original := entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100))
	original.Ts = blockTs
	original.Event = EventRef{Source: "ethereum:vault", Block: 1, TxHash: "0xold", LogIndex: 3, EventType: "Deposit"}
	mustPost(t, e, original)

	correctTs := blockTs.Add(time.Hour)
	correcting := EventRef{Source: "ethereum:vault", Block: 7, TxHash: "0xnew", LogIndex: 0, EventType: "Correction"}
	id, err := e.Reverse(context.Background(), 1, "rev:evt:1", "wrong amount",
		WithTimestamp(correctTs), WithEvent(correcting))
	if err != nil {
		t.Fatalf("Reverse() error: %v", err)
	}

	reversal, ok := e.EntryByID(id)
	if !ok {
		t.Fatal("reversal entry not found")
	}
	if !reversal.Ts.Equal(correctTs) {
		t.Fatalf("reversal Ts = %s, want %s", reversal.Ts, correctTs)
	}
	if reversal.Ts.Location() != time.UTC {
		t.Fatalf("reversal Ts location = %s, want UTC", reversal.Ts.Location())
	}
	if reversal.Event != correcting {
		t.Fatalf("reversal Event = %+v, want %+v", reversal.Event, correcting)
	}
	if reversal.Event.Key() == original.Event.Key() {
		t.Fatal("reversal must not reuse the original event key")
	}

	// The original entry keeps its own event: audit by block/tx still points
	// at the block where the original happened.
	orig, _ := e.EntryByID(1)
	if orig.Event.TxHash != "0xold" || orig.Event.Block != 1 {
		t.Fatalf("original event was mutated: %+v", orig.Event)
	}
}

// Without options the reversal gets no event at all and falls back to now.
func TestReverseDefaultEventIsNotInherited(t *testing.T) {
	e := newTestEngine(t)
	original := entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100))
	original.Ts = time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)
	original.Event = EventRef{Source: "ethereum:vault", Block: 1, TxHash: "0xold", LogIndex: 3}
	mustPost(t, e, original)

	before := time.Now().UTC().Add(-time.Second)
	id, err := e.Reverse(context.Background(), 1, "rev:evt:1", "wrong amount")
	if err != nil {
		t.Fatalf("Reverse() error: %v", err)
	}

	reversal, _ := e.EntryByID(id)
	if reversal.Event != (EventRef{}) {
		t.Fatalf("reversal inherited an event: %+v", reversal.Event)
	}
	if reversal.Ts.Before(before) || reversal.Ts.Location() != time.UTC {
		t.Fatalf("reversal Ts = %s (want now, UTC)", reversal.Ts)
	}
}

func TestTimestampsNormalizedToUTC(t *testing.T) {
	e := newTestEngine(t)
	zone := time.FixedZone("UTC+3", 3*3600)
	local := time.Date(2024, 5, 1, 15, 0, 0, 0, zone)

	onChain := entry("evt:1", "deposit",
		line("cash", "WETH", true, 10), line("capital", "WETH", false, 10))
	onChain.Ts = local
	mustPost(t, e, onChain)

	got := e.Journal()[0].Ts
	if got.Location() != time.UTC {
		t.Fatalf("Ts location = %s, want UTC", got.Location())
	}
	if !got.Equal(local) {
		t.Fatalf("Ts instant changed: %s, want %s", got, local)
	}
}

// A reversing entry must never be reversible itself: it would re-apply the
// original effect while ReversalOf still points at the first reversal.
func TestReverseRejectsReversalOfReversal(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)))
	reversalID, err := e.Reverse(context.Background(), 1, "rev:evt:1", "wrong amount")
	if err != nil {
		t.Fatalf("Reverse() error: %v", err)
	}

	if _, err := e.Reverse(context.Background(), reversalID, "rev:rev", "undo the undo"); !errors.Is(err, ErrReversalOfReversal) {
		t.Fatalf("Reverse(reversal) = %v, want %v", err, ErrReversalOfReversal)
	}

	manual := entry("evt:manual", "undo the undo",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100))
	manual.ReversesEntryID = ptrInt(reversalID)
	if _, err := e.Post(context.Background(), manual); !errors.Is(err, ErrReversalOfReversal) {
		t.Fatalf("Post(reversal link to reversal) = %v, want %v", err, ErrReversalOfReversal)
	}

	if rid, ok := e.ReversalOf(1); !ok || rid != reversalID {
		t.Fatalf("ReversalOf(1) = (%d, %v), want (%d, true)", rid, ok, reversalID)
	}
	if len(e.Journal()) != 2 {
		t.Fatalf("journal length = %d, want 2", len(e.Journal()))
	}
}

// A manual Post with ReversesEntryID must mirror the target exactly;
// otherwise any accounts/amounts could be laundered as a "reversal".
func TestPostReversalMustMirrorLines(t *testing.T) {
	deposit := func() Entry {
		return entry("evt:1", "deposit",
			line("cash", "WETH", true, 100), line("capital", "WETH", false, 100))
	}

	tests := []struct {
		name  string
		lines []Line
	}{
		{"wrong amount", []Line{
			line("cash", "WETH", false, 90), line("capital", "WETH", true, 90),
		}},
		{"wrong account", []Line{
			line("debt", "WETH", false, 100), line("capital", "WETH", true, 100),
		}},
		{"direction not inverted", []Line{
			line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
		}},
		{"extra line", []Line{
			line("cash", "WETH", false, 100), line("capital", "WETH", true, 100),
			line("debt", "WETH", false, 5), line("cash", "WETH", true, 5),
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestEngine(t)
			mustPost(t, e, deposit())

			manual := entry("evt:manual", "forged reversal", tt.lines...)
			manual.ReversesEntryID = ptrInt(1)
			_, err := e.Post(context.Background(), manual)
			if !errors.Is(err, ErrLinesNotInverted) {
				t.Fatalf("Post() = %v, want %v", err, ErrLinesNotInverted)
			}

			// The original must stay reversible and untouched.
			if _, ok := e.ReversalOf(1); ok {
				t.Fatal("entry was marked reversed by a forged reversal")
			}
			if len(e.Journal()) != 1 {
				t.Fatalf("journal length = %d, want 1", len(e.Journal()))
			}
			assertBalance(t, e, "cash", "WETH", 100)
		})
	}

	t.Run("correct mirror is accepted", func(t *testing.T) {
		e := newTestEngine(t)
		mustPost(t, e, deposit())

		manual := entry("evt:manual", "manual reversal",
			line("cash", "WETH", false, 100), line("capital", "WETH", true, 100))
		manual.ReversesEntryID = ptrInt(1)
		id, err := e.Post(context.Background(), manual)
		if err != nil || id != 2 {
			t.Fatalf("Post() = (%d, %v), want (2, nil)", id, err)
		}
		if rid, ok := e.ReversalOf(1); !ok || rid != 2 {
			t.Fatalf("ReversalOf(1) = (%d, %v), want (2, true)", rid, ok)
		}
	})
}

func TestPostBatch(t *testing.T) {
	t.Run("chains staged balances", func(t *testing.T) {
		e := newTestEngine(t)
		ids, err := e.PostBatch(context.Background(), []Entry{
			entry("evt:1", "deposit",
				line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)),
			entry("evt:2", "spend what the batch just booked",
				line("cash", "WETH", false, 60), line("capital", "WETH", true, 60)),
		})
		if err != nil {
			t.Fatalf("PostBatch() error: %v", err)
		}
		if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
			t.Fatalf("ids = %v, want [1 2]", ids)
		}
		assertBalance(t, e, "cash", "WETH", 40)
		assertBalance(t, e, "capital", "WETH", 40)
	})

	t.Run("rolls back as a whole", func(t *testing.T) {
		e := newTestEngine(t)
		ids, err := e.PostBatch(context.Background(), []Entry{
			entry("evt:1", "deposit",
				line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)),
			entry("evt:2", "unbalanced",
				line("cash", "WETH", false, 10)),
		})
		if !errors.Is(err, ErrEmptyLines) || ids != nil {
			t.Fatalf("PostBatch() = (%v, %v), want nil ids and %v", ids, err, ErrEmptyLines)
		}
		if len(e.Journal()) != 0 {
			t.Fatalf("journal length = %d, want 0", len(e.Journal()))
		}
		assertBalance(t, e, "cash", "WETH", 0)

		// Keys of the rolled-back batch stay free.
		if _, err := e.Post(context.Background(), entry("evt:1", "retry",
			line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
		)); err != nil {
			t.Fatalf("retry after rollback = %v, want nil", err)
		}
	})

	t.Run("rejects duplicate key inside one batch", func(t *testing.T) {
		e := newTestEngine(t)
		_, err := e.PostBatch(context.Background(), []Entry{
			entry("evt:1", "first",
				line("cash", "WETH", true, 10), line("capital", "WETH", false, 10)),
			entry("evt:1", "second",
				line("cash", "WETH", true, 20), line("capital", "WETH", false, 20)),
		})
		if !errors.Is(err, ErrDuplicateEvent) {
			t.Fatalf("PostBatch() = %v, want %v", err, ErrDuplicateEvent)
		}
		if len(e.Journal()) != 0 {
			t.Fatalf("journal length = %d, want 0", len(e.Journal()))
		}
	})

	t.Run("rejects double reversal inside one batch", func(t *testing.T) {
		e := newTestEngine(t)
		mustPost(t, e, entry("evt:1", "deposit",
			line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)))

		first, err := e.BuildReversal(1, "rev:a", "reason")
		if err != nil {
			t.Fatalf("BuildReversal() error: %v", err)
		}
		second, err := e.BuildReversal(1, "rev:b", "reason")
		if err != nil {
			t.Fatalf("BuildReversal() error: %v", err)
		}

		if _, err := e.PostBatch(context.Background(), []Entry{first, second}); !errors.Is(err, ErrAlreadyReversed) {
			t.Fatalf("PostBatch() = %v, want %v", err, ErrAlreadyReversed)
		}
		if _, ok := e.ReversalOf(1); ok {
			t.Fatal("entry was marked reversed by a rolled-back batch")
		}
		if len(e.Journal()) != 1 {
			t.Fatalf("journal length = %d, want 1", len(e.Journal()))
		}
	})

	t.Run("empty batch", func(t *testing.T) {
		e := newTestEngine(t)
		if _, err := e.PostBatch(context.Background(), nil); !errors.Is(err, ErrBatchEmpty) {
			t.Fatalf("PostBatch(nil) = %v, want %v", err, ErrBatchEmpty)
		}
	})
}

// The Valuation scenario: reverse a past revaluation and book the new one as
// one atomic unit.
func TestPostBatchReverseAndRevalue(t *testing.T) {
	e := newTestEngine(t)
	blockTs := time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)

	old := entry("evt:old", "old revaluation",
		line("expense", "WETH", true, 7), line("capital", "WETH", false, 7))
	old.Ts = blockTs
	mustPost(t, e, old)

	correctTs := blockTs.Add(24 * time.Hour)
	stale, err := e.BuildReversal(1, "rev:evt:old", "superseded by new mark",
		WithTimestamp(correctTs), WithEvent(EventRef{Source: "valuation", Block: 9, TxHash: "0xmint"}))
	if err != nil {
		t.Fatalf("BuildReversal() error: %v", err)
	}

	fresh := entry("evt:new", "new revaluation",
		line("expense", "WETH", true, 5), line("capital", "WETH", false, 5))
	fresh.Ts = correctTs

	ids, err := e.PostBatch(context.Background(), []Entry{stale, fresh})
	if err != nil {
		t.Fatalf("PostBatch() error: %v", err)
	}
	if len(ids) != 2 || ids[0] != 2 || ids[1] != 3 {
		t.Fatalf("ids = %v, want [2 3]", ids)
	}

	assertBalance(t, e, "expense", "WETH", -5)
	assertBalance(t, e, "capital", "WETH", 5)
	if rid, ok := e.ReversalOf(1); !ok || rid != 2 {
		t.Fatalf("ReversalOf(1) = (%d, %v), want (2, true)", rid, ok)
	}
	if err := e.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}
}

func TestReadAPI(t *testing.T) {
	e := newTestEngine(t)
	ts1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	ts2 := ts1.Add(24 * time.Hour)
	ts3 := ts2.Add(24 * time.Hour)

	for i, ts := range []time.Time{ts1, ts2, ts3} {
		entry := entry(fmt.Sprintf("evt:%d", i+1), "deposit",
			line("cash", "WETH", true, 100), line("capital", "WETH", false, 100))
		entry.Ts = ts
		mustPost(t, e, entry)
	}
	// One cell goes back to zero and must disappear from the trial balance.
	mustPost(t, e, entry("evt:spend", "spend all",
		line("cash", "WETH", false, 300), line("capital", "WETH", true, 300)))

	if got := e.LastEntryID(); got != 4 {
		t.Fatalf("LastEntryID() = %d, want 4", got)
	}

	since := e.EntriesSince(2)
	if len(since) != 2 || since[0].ID != 3 || since[1].ID != 4 {
		t.Fatalf("EntriesSince(2) ids = %v, want [3 4]", entryIDs(since))
	}
	if got := e.EntriesSince(99); len(got) != 0 {
		t.Fatalf("EntriesSince(99) = %v, want empty", entryIDs(got))
	}

	from := e.EntriesFrom(ts3)
	if len(from) != 2 || from[0].ID != 3 || from[1].ID != 4 {
		t.Fatalf("EntriesFrom(ts3) ids = %v, want [3 4]", entryIDs(from))
	}
	// Returned entries are copies.
	from[0].Lines[0].Amount.SetInt64(7)
	if got, _ := e.EntryByID(3); got.Lines[0].Amount.Int64() != 100 {
		t.Fatalf("journal mutated through EntriesFrom: %s", got.Lines[0].Amount)
	}

	tb := e.TrialBalance()
	if len(tb) != 0 {
		t.Fatalf("TrialBalance() = %v, want only non-zero cells (all zero here)", tb)
	}
}

func TestTrialBalanceSnapshot(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)))
	mustPost(t, e, entry("evt:2", "second leg",
		line("cash", "weETH", true, 50), line("capital", "weETH", false, 50)))

	tb := e.TrialBalance()
	if len(tb) != 2 {
		t.Fatalf("TrialBalance() has %d accounts, want 2", len(tb))
	}
	if tb["cash"]["WETH"].Int64() != 100 || tb["cash"]["weETH"].Int64() != 50 {
		t.Fatalf("TrialBalance() cash = %v", tb["cash"])
	}
	if tb["capital"]["WETH"].Int64() != 100 {
		t.Fatalf("TrialBalance() capital = %v", tb["capital"])
	}

	// Copies: mutating the snapshot must not touch the engine.
	tb["cash"]["WETH"].SetInt64(7)
	assertBalance(t, e, "cash", "WETH", 100)

	balances := e.Balances("cash")
	if len(balances) != 2 || balances["WETH"].Int64() != 100 {
		t.Fatalf("Balances(cash) = %v", balances)
	}
	if got := e.Balances("does-not-exist"); got == nil || len(got) != 0 {
		t.Fatalf("Balances(unknown) = %v, want empty map", got)
	}
}

func entryIDs(entries []Entry) []int {
	ids := make([]int, len(entries))
	for i, entry := range entries {
		ids[i] = entry.ID
	}
	return ids
}

func TestSnapshotRestore(t *testing.T) {
	e := newTestEngine(t)
	mustPost(t, e, entry("evt:1", "deposit",
		line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)))
	mustPost(t, e, entry("evt:2", "spend",
		line("cash", "WETH", false, 40), line("capital", "WETH", true, 40)))
	if _, err := e.Reverse(context.Background(), 2, "rev:evt:2", "wrong amount"); err != nil {
		t.Fatalf("Reverse() error: %v", err)
	}

	snap := e.Snapshot()
	if len(snap.Entries) != 3 {
		t.Fatalf("snapshot has %d entries, want 3", len(snap.Entries))
	}
	// The snapshot itself is a copy.
	snap.Entries[0].Lines[0].Amount.SetInt64(7)
	snap.Entries[0].Desc = "tampered"
	if got, _ := e.EntryByID(1); got.Desc != "deposit" || got.Lines[0].Amount.Int64() != 100 {
		t.Fatalf("Snapshot() aliased engine state: %+v", got)
	}

	restored, err := New(validChart())
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	if err := restored.Restore(e.Snapshot()); err != nil {
		t.Fatalf("Restore() error: %v", err)
	}

	// The spend (entry 2) was reversed by entry 3, so everything is back.
	assertBalance(t, restored, "cash", "WETH", 100)
	assertBalance(t, restored, "capital", "WETH", 100)
	if got := restored.LastEntryID(); got != 3 {
		t.Fatalf("restored LastEntryID() = %d, want 3", got)
	}
	if rid, ok := restored.ReversalOf(2); !ok || rid != 3 {
		t.Fatalf("restored ReversalOf(2) = (%d, %v), want (3, true)", rid, ok)
	}
	if entry, _ := restored.EntryByID(1); entry.Desc != "deposit" {
		t.Fatalf("restored entry 1 desc = %q", entry.Desc)
	}
	if err := restored.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}

	// The restored engine enforces the same invariants.
	if _, err := restored.Post(context.Background(), entry("evt:1", "replay",
		line("cash", "WETH", true, 1), line("capital", "WETH", false, 1),
	)); !errors.Is(err, ErrDuplicateEvent) {
		t.Fatalf("replayed key = %v, want %v", err, ErrDuplicateEvent)
	}
	if _, err := restored.Reverse(context.Background(), 2, "rev:again", "again"); !errors.Is(err, ErrAlreadyReversed) {
		t.Fatalf("re-reversed entry = %v, want %v", err, ErrAlreadyReversed)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	good := Entry{
		ID:             1,
		IdempotencyKey: "evt:1",
		Lines: []Line{
			line("cash", "WETH", true, 100), line("capital", "WETH", false, 100),
		},
	}

	tests := []struct {
		name    string
		entries []Entry
		want    error
	}{
		{"non-contiguous ids", []Entry{{
			ID: 2, IdempotencyKey: "evt:2",
			Lines: []Line{line("cash", "WETH", true, 1), line("capital", "WETH", false, 1)},
		}}, ErrSnapshotIDs},
		{"unknown account", []Entry{good, {
			ID: 2, IdempotencyKey: "evt:2",
			Lines: []Line{line("ghost", "WETH", true, 1), line("capital", "WETH", false, 1)},
		}}, ErrAccountNotFound},
		{"disbalanced entry", []Entry{good, {
			ID: 2, IdempotencyKey: "evt:2",
			Lines: []Line{line("cash", "WETH", true, 5), line("capital", "WETH", true, 5)},
		}}, ErrDisbalance},
		{"forged reversal", []Entry{good, {
			ID: 2, IdempotencyKey: "evt:2", ReversesEntryID: ptrInt(1),
			Lines: []Line{line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)},
		}}, ErrLinesNotInverted},
		{"reversal of missing entry", []Entry{good, {
			ID: 2, IdempotencyKey: "evt:2", ReversesEntryID: ptrInt(9),
			Lines: []Line{line("cash", "WETH", false, 100), line("capital", "WETH", true, 100)},
		}}, ErrEntryNotFound},
		{"duplicate keys", []Entry{good, {
			ID: 2, IdempotencyKey: "evt:1",
			Lines: []Line{line("cash", "WETH", true, 1), line("capital", "WETH", false, 1)},
		}}, ErrDuplicateEvent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestEngine(t)
			mustPost(t, e, entry("seed", "seed state",
				line("cash", "WETH", true, 100), line("capital", "WETH", false, 100)))

			err := e.Restore(Snapshot{Entries: tt.entries})
			if !errors.Is(err, tt.want) {
				t.Fatalf("Restore() = %v, want %v", err, tt.want)
			}

			// A failed restore must leave the previous state fully intact.
			if got := e.LastEntryID(); got != 1 {
				t.Fatalf("journal length after failed restore = %d, want 1", got)
			}
			assertBalance(t, e, "cash", "WETH", 100)
			if _, ok := e.ReversalOf(1); ok {
				t.Fatal("failed restore marked an entry as reversed")
			}
		})
	}
}

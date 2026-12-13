package valuation

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

func assertMarkLines(t *testing.T, entry ledger.Entry, debit, credit ledger.AccountCode, amount *big.Int) {
	t.Helper()
	if len(entry.Lines) != 2 {
		t.Fatalf("mark entry %d has %d lines, want 2", entry.ID, len(entry.Lines))
	}
	d, c := entry.Lines[0], entry.Lines[1]
	if d.Account != debit || !d.IsDebit || d.Asset != usd || d.Amount.Cmp(amount) != 0 {
		t.Fatalf("debit line = %+v, want %s %s debit %s", d, debit, usd, amount)
	}
	if c.Account != credit || c.IsDebit || c.Asset != usd || c.Amount.Cmp(amount) != 0 {
		t.Fatalf("credit line = %+v, want %s %s credit %s", c, credit, usd, amount)
	}
}

// The full lifecycle of a mark: book it, replay it, revalue it twice, undo it.
//
// Invariants covered:
//   - NAV is not distorted by the booked mark (memo accounts);
//   - VerifyAccountingEquation passes after every step;
//   - marks never accumulate: the pair always holds exactly the current value;
//   - a zero valuation reverses the old mark and books nothing new.
func TestRevalueLifecycle(t *testing.T) {
	pricer := testPricer()
	engine, v := newFixture(t, pricer)
	ctx := context.Background()

	ts1 := seedTs
	ts2 := ts1.Add(time.Hour)
	ts3 := ts2.Add(time.Hour)
	ts4 := ts3.Add(time.Hour)
	ts5 := ts4.Add(time.Hour)

	// 1. First mark: the conversion position is worth +100 USD.
	res, err := v.Revalue(ctx, RevalueRequest{
		Ts: ts1,
		Event: ledger.EventRef{
			Source: "test:vault", Block: 42, TxHash: "0xaaa", LogIndex: 3, EventType: "OracleUpdate",
		},
	})
	if err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	if res.Skipped || res.MarkEntryID != 3 || res.ReversedEntryID != 0 {
		t.Fatalf("first Revalue = %+v, want mark=3 without reversal", res)
	}
	assertWad(t, "first mark value", res.Value, WadPrice(100))

	mark, ok := engine.EntryByID(3)
	if !ok {
		t.Fatal("mark entry not found")
	}
	assertMarkLines(t, mark, accMarkAsset, accMarkEquity, WadPrice(100))
	if mark.Ts != ts1 {
		t.Fatalf("mark Ts = %s, want block timestamp %s", mark.Ts, ts1)
	}
	if want := "test:vault:0xaaa:3:valuation:mark"; mark.IdempotencyKey != want {
		t.Fatalf("mark key = %q, want %q", mark.IdempotencyKey, want)
	}
	if mark.Event.Block != 42 || mark.Event.TxHash != "0xaaa" {
		t.Fatalf("mark event = %+v, want the triggering event", mark.Event)
	}
	if err := engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}

	// The memo pair must not distort NAV: assets and equity move together.
	rep, err := v.Report(ctx, ts1)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	assertWad(t, "NAV after mark", rep.NAV, WadPrice(2100))
	assertWad(t, "Equity after mark", rep.Equity, WadPrice(2100))
	assertWad(t, "Residual after mark", rep.Residual, WadPrice(0))
	assertWad(t, "Booked after mark", rep.Booked, WadPrice(100))
	assertWad(t, "Conversion after mark", rep.Conversion, WadPrice(100))
	if pos, ok := rep.Position(accMarkAsset, usd); !ok || !pos.Memo {
		t.Fatalf("mark position must be memo: %+v", pos)
	}

	// 2. Replaying the same block books nothing.
	res, err = v.Revalue(ctx, RevalueRequest{Ts: ts1})
	if err != nil {
		t.Fatalf("Revalue() replay error: %v", err)
	}
	if !res.Skipped || engine.LastEntryID() != 3 {
		t.Fatalf("replay = %+v, journal = %d entries, want a skip", res, engine.LastEntryID())
	}

	// 3. weETH drops to 1900: the old mark is reversed and the new one booked
	//    in a single PostBatch. Value = -2000 + 1900 = -100.
	pricer.Prices[weeth] = Price{Value: WadPrice(1900), Decimals: 18}
	res, err = v.Revalue(ctx, RevalueRequest{Ts: ts2})
	if err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	if res.MarkEntryID != 5 || res.ReversedEntryID != 3 {
		t.Fatalf("revalue = %+v, want reversal of 3 and mark 5", res)
	}
	assertWad(t, "revalue value", res.Value, WadPrice(-100))

	reversal, ok := engine.EntryByID(4)
	if !ok || reversal.ReversesEntryID == nil || *reversal.ReversesEntryID != 3 {
		t.Fatalf("entry 4 must reverse entry 3: %+v", reversal)
	}
	if reversal.Ts != ts2 {
		t.Fatalf("reversal Ts = %s, want %s (same ts as the new mark)", reversal.Ts, ts2)
	}
	// The pair now holds exactly -100 (the old +100 was fully undone).
	assertWad(t, "mark equity after revalue", engine.Balance(accMarkEquity, usd), WadPrice(-100))
	assertWad(t, "mark asset after revalue", engine.Balance(accMarkAsset, usd), WadPrice(-100))
	if rid, ok := engine.ReversalOf(3); !ok || rid != 4 {
		t.Fatalf("ReversalOf(3) = (%d, %v), want (4, true)", rid, ok)
	}
	if err := engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}
	// Deterministic ts-based key when there is no source event.
	if want := "test:vault:ts:2024-05-01T13:00:00Z:valuation:mark"; engine.Journal()[4].IdempotencyKey != want {
		t.Fatalf("mark key = %q, want %q", engine.Journal()[4].IdempotencyKey, want)
	}

	// 4. weETH recovers to 2100: reversal of 5 + mark 7, value exactly +100
	//    (an accumulating ledger would show 0 or 200 here).
	pricer.Prices[weeth] = Price{Value: WadPrice(2100), Decimals: 18}
	res, err = v.Revalue(ctx, RevalueRequest{Ts: ts3})
	if err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	if res.MarkEntryID != 7 || res.ReversedEntryID != 5 {
		t.Fatalf("revalue = %+v, want reversal of 5 and mark 7", res)
	}
	assertWad(t, "mark equity after recovery", engine.Balance(accMarkEquity, usd), WadPrice(100))
	assertWad(t, "mark asset after recovery", engine.Balance(accMarkAsset, usd), WadPrice(100))

	// 5. The position becomes worth zero: only the reversal is posted, no
	//    zero-amount entry is ever sent to the ledger.
	pricer.Prices[weeth] = Price{Value: WadPrice(2000), Decimals: 18}
	res, err = v.Revalue(ctx, RevalueRequest{Ts: ts4})
	if err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	if res.Skipped || res.MarkEntryID != 0 || res.ReversedEntryID != 7 {
		t.Fatalf("zero revalue = %+v, want reversal of 7 only", res)
	}
	assertWad(t, "mark equity after zeroing", engine.Balance(accMarkEquity, usd), WadPrice(0))
	assertWad(t, "mark asset after zeroing", engine.Balance(accMarkAsset, usd), WadPrice(0))

	// 6. Nothing left to do: the next run skips.
	res, err = v.Revalue(ctx, RevalueRequest{Ts: ts5})
	if err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	if !res.Skipped || engine.LastEntryID() != 8 {
		t.Fatalf("final revalue = %+v, journal = %d, want a skip at 8 entries", res, engine.LastEntryID())
	}

	// 7. Final state is coherent: at WETH=2000, weETH=2000 the conversion is
	//    worth 0, the portfolio is 2000 USD.
	rep, err = v.Report(ctx, ts5)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	assertWad(t, "final NAV", rep.NAV, WadPrice(2000))
	assertWad(t, "final Equity", rep.Equity, WadPrice(2000))
	assertWad(t, "final Residual", rep.Residual, WadPrice(0))
	assertWad(t, "final Booked", rep.Booked, WadPrice(0))
	assertWad(t, "final Conversion", rep.Conversion, WadPrice(0))
	if err := engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}
}

// A pricer failure in the middle of a revaluation must leave the engine and
// its previous mark exactly as they were.
func TestRevaluePriserFailureKeepsMark(t *testing.T) {
	pricer := testPricer()
	engine, v := newFixture(t, pricer)
	ctx := context.Background()

	if _, err := v.Revalue(ctx, RevalueRequest{Ts: seedTs}); err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	beforeEntries := engine.LastEntryID()
	beforeBalances := engine.TrialBalance()

	oracleDown := errors.New("oracle is down")
	broken := failingPricer{StaticPricer: testPricer(), failFor: weeth, err: oracleDown}
	brokenVal, err := New(engine, broken, testConfig())
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	_, err = brokenVal.Revalue(ctx, RevalueRequest{Ts: seedTs.Add(time.Hour)})
	if !errors.Is(err, ErrNoPrice) {
		t.Fatalf("Revalue() = %v, want %v", err, ErrNoPrice)
	}
	if !errors.Is(err, oracleDown) {
		t.Fatalf("Revalue() = %v, want the oracle error preserved", err)
	}

	if got := engine.LastEntryID(); got != beforeEntries {
		t.Fatalf("journal changed: %d != %d", got, beforeEntries)
	}
	if !reflect.DeepEqual(engine.TrialBalance(), beforeBalances) {
		t.Fatal("balances changed after a pricer failure")
	}
	if _, reversed := engine.ReversalOf(3); reversed {
		t.Fatal("the previous mark was reversed by a failed revaluation")
	}
	rep, err := v.Report(ctx, seedTs)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	assertWad(t, "booked mark survived", rep.Booked, WadPrice(100))
}

// If validation fails inside PostBatch (here: a mark account missing from the
// chart), the batch rolls back including the reversal — the balance never
// stays without its mark.
func TestRevalueBatchRollbackKeepsMark(t *testing.T) {
	engine, v := newFixture(t, testPricer())
	ctx := context.Background()

	if _, err := v.Revalue(ctx, RevalueRequest{Ts: seedTs}); err != nil {
		t.Fatalf("Revalue() error: %v", err)
	}
	beforeEntries := engine.LastEntryID()
	beforeBalances := engine.TrialBalance()

	broken, err := New(engine, testPricer(), Config{
		Numeraire:          usd,
		Source:             "test:vault",
		Scope:              []ledger.AccountCode{accConversion},
		MarkAsset:          "ghost", // not in the chart
		MarkEquity:         accMarkEquity,
		ConversionAccounts: []ledger.AccountCode{accConversion},
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	_, err = broken.Revalue(ctx, RevalueRequest{Ts: seedTs.Add(time.Hour)})
	if !errors.Is(err, ledger.ErrAccountNotFound) {
		t.Fatalf("Revalue() = %v, want %v", err, ledger.ErrAccountNotFound)
	}

	if got := engine.LastEntryID(); got != beforeEntries {
		t.Fatalf("journal changed: %d != %d", got, beforeEntries)
	}
	if !reflect.DeepEqual(engine.TrialBalance(), beforeBalances) {
		t.Fatal("balances changed after a rolled-back batch")
	}
	if _, reversed := engine.ReversalOf(3); reversed {
		t.Fatal("the previous mark was reversed by a rolled-back batch")
	}
	assertWad(t, "mark equity survived", engine.Balance(accMarkEquity, usd), WadPrice(100))
}

func TestRevalueConfigValidation(t *testing.T) {
	engine, _ := newFixture(t, testPricer())
	ctx := context.Background()

	tests := []struct {
		name string
		cfg  Config
	}{
		{"missing scope", Config{Numeraire: usd, Source: "s", MarkAsset: accMarkAsset, MarkEquity: accMarkEquity}},
		{"missing mark asset", Config{Numeraire: usd, Source: "s", Scope: []ledger.AccountCode{accConversion}, MarkEquity: accMarkEquity}},
		{"missing mark equity", Config{Numeraire: usd, Source: "s", Scope: []ledger.AccountCode{accConversion}, MarkAsset: accMarkAsset}},
		{"missing source", Config{Numeraire: usd, Scope: []ledger.AccountCode{accConversion}, MarkAsset: accMarkAsset, MarkEquity: accMarkEquity}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := New(engine, testPricer(), tt.cfg)
			if err != nil {
				t.Fatalf("New() error: %v", err)
			}
			if _, err := v.Revalue(ctx, RevalueRequest{Ts: seedTs}); !errors.Is(err, ErrConfig) {
				t.Fatalf("Revalue() = %v, want %v", err, ErrConfig)
			}
		})
	}

	t.Run("cancelled context", func(t *testing.T) {
		v, err := New(engine, testPricer(), testConfig())
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := v.Revalue(cancelled, RevalueRequest{Ts: seedTs}); !errors.Is(err, context.Canceled) {
			t.Fatalf("Revalue() = %v, want %v", err, context.Canceled)
		}
	})
}

// Two independent runs over the same state, prices and block timestamp must
// produce identical journals: deterministic keys, timestamps and descriptions.
func TestRevalueDeterministicAcrossRuns(t *testing.T) {
	firstEngine, firstVal := newFixture(t, testPricer())
	secondEngine, secondVal := newFixture(t, testPricer())

	req := RevalueRequest{Ts: seedTs, Event: ledger.EventRef{Source: "test:vault", Block: 7, TxHash: "0xdead", LogIndex: 1}}
	for _, item := range []struct {
		val *Valuation
	}{{firstVal}, {secondVal}} {
		if _, err := item.val.Revalue(context.Background(), req); err != nil {
			t.Fatalf("Revalue() error: %v", err)
		}
	}

	got, want := firstEngine.Journal(), secondEngine.Journal()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("journals differ:\n%+v\n%+v", got, want)
	}
}

package valuation

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// RevalueRequest describes the moment being valued.
type RevalueRequest struct {
	// Ts is the block timestamp of the valuation event. Zero falls back to
	// time.Now().UTC(), then normalized to UTC — the same rule as Post.
	Ts time.Time
	// Event is the optional source event (oracle update, rebase, correction)
	// that triggered this revaluation. It ends up in both the mark and the
	// reversal for the audit trail.
	Event ledger.EventRef
}

// RevalueResult describes what Revalue did.
type RevalueResult struct {
	Ts time.Time
	// Value is the freshly computed market value of Config.Scope in WAD
	// numeraire — the absolute mark that the ledger now carries.
	Value *big.Int
	// Skipped is true when nothing had to be booked: the scope is already
	// marked at exactly this value (this includes "value is zero and there
	// is no mark"). A re-run of the same block therefore books nothing.
	Skipped bool
	// MarkEntryID is the id of the newly posted mark (0 = not created).
	MarkEntryID int
	// ReversedEntryID is the id of the previous mark that was reversed
	// (0 = there was no active mark).
	ReversedEntryID int
}

// Revalue records the current market value of Config.Scope in the ledger.
//
// It never mutates an old mark. Instead it applies the "reverse the previous
// mark + book the new one" pattern inside a single PostBatch, so marks do not
// accumulate: after a successful call the ledger carries exactly the current
// value, and the journal keeps the full history of marks and their reversals.
//
// Edge cases are resolved before anything is posted:
//
//   - pricer failure -> error, engine untouched (the old mark survives);
//   - value unchanged -> Skipped, no entries, no idempotency collisions;
//   - value became zero -> only the reversal is posted, the new mark is
//     omitted (a zero amount would be rejected by the ledger anyway);
//   - validation failure inside the batch -> the batch rolls back including
//     the reversal, so the balance never stays unmarked.
//
// Idempotency keys are deterministic: source + (tx hash | block | ts) + kind,
// so replaying the same block never duplicates postings.
func (v *Valuation) Revalue(ctx context.Context, req RevalueRequest) (RevalueResult, error) {
	if err := v.postingConfigured(); err != nil {
		return RevalueResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return RevalueResult{}, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	ts := normalizeTs(req.Ts)
	event := v.eventFor(req.Event)

	// 1. Price everything BEFORE touching the ledger: a failing pricer here
	// means the engine keeps its previous state untouched.
	rep, err := v.Report(ctx, ts)
	if err != nil {
		return RevalueResult{}, err
	}
	target := rep.ValueOf(v.cfg.Scope...)
	booked := rep.ValueOf(v.cfg.MarkAsset)

	// 2. Nothing to do if the mark already equals the fresh valuation.
	if target.Cmp(booked) == 0 {
		return RevalueResult{Ts: ts, Value: new(big.Int).Set(target), Skipped: true}, nil
	}

	last := v.findLastMark()

	var (
		entries    []ledger.Entry
		reversedID int
		markIndex  = -1
	)
	if last != 0 {
		reason := fmt.Sprintf("superseded by mark at %s", ts.Format(time.RFC3339))
		reversal, err := v.engine.BuildReversal(last, v.key(ts, event, "reversal"), reason,
			ledger.WithTimestamp(ts), ledger.WithEvent(event))
		if err != nil {
			return RevalueResult{}, err
		}
		entries = append(entries, reversal)
		reversedID = last
	}
	if target.Sign() != 0 {
		mark, err := v.buildMark(target, ts, event)
		if err != nil {
			return RevalueResult{}, err
		}
		markIndex = len(entries)
		entries = append(entries, mark)
	}
	if len(entries) == 0 {
		return RevalueResult{Ts: ts, Value: new(big.Int).Set(target), Skipped: true}, nil
	}

	// 3. Atomic: either the reversal and the new mark both land, or neither
	// does — a failure can never leave the balance without its old mark.
	ids, err := v.engine.PostBatch(ctx, entries)
	if err != nil {
		return RevalueResult{}, fmt.Errorf("valuation: post mark: %w", err)
	}

	res := RevalueResult{Ts: ts, Value: new(big.Int).Set(target), ReversedEntryID: reversedID}
	if markIndex >= 0 {
		res.MarkEntryID = ids[markIndex]
	}
	return res, nil
}

// buildMark creates the unposted mark entry: an equal and opposite pair on
// the asset and equity side, denominated in the numeraire. The pair cancels
// out of NAV (assets and equity move by the same amount), which keeps
// Report.NAV equal to the real portfolio value while the journal records the
// mark.
func (v *Valuation) buildMark(value *big.Int, ts time.Time, event ledger.EventRef) (ledger.Entry, error) {
	amount := new(big.Int).Abs(value) // value must not be mutated

	debit, credit := v.cfg.MarkAsset, v.cfg.MarkEquity
	if value.Sign() < 0 {
		// A write-down reduces equity and the valuation adjustment asset.
		debit, credit = credit, debit
	}

	return ledger.Entry{
		Ts:             ts,
		IdempotencyKey: v.key(ts, event, "mark"),
		Event:          event,
		Desc: fmt.Sprintf("mark-to-market %s %s (WAD)",
			value.String(), v.cfg.Numeraire),
		Lines: []ledger.Line{
			{Account: debit, Asset: v.cfg.Numeraire, IsDebit: true, Amount: amount},
			{Account: credit, Asset: v.cfg.Numeraire, IsDebit: false, Amount: amount},
		},
	}, nil
}

func (v *Valuation) postingConfigured() error {
	if len(v.cfg.Scope) == 0 {
		return fmt.Errorf("%w: scope is required to book a mark", ErrConfig)
	}
	if v.cfg.MarkAsset == "" || v.cfg.MarkEquity == "" {
		return fmt.Errorf("%w: mark accounts are required to book a mark", ErrConfig)
	}
	if v.cfg.Source == "" {
		return fmt.Errorf("%w: source is required for deterministic idempotency keys", ErrConfig)
	}
	return nil
}

// eventFor fills the defaults so that every valuation entry is attributable:
// the source comes from the config, the type from this module.
func (v *Valuation) eventFor(event ledger.EventRef) ledger.EventRef {
	if event.Source == "" {
		event.Source = v.cfg.Source
	}
	if event.EventType == "" {
		event.EventType = "Valuation"
	}
	return event
}

// key builds a deterministic idempotency key: the same source event (or the
// same block/ts) plus the kind of the entry always maps to the same key, so a
// replay cannot duplicate postings.
func (v *Valuation) key(ts time.Time, event ledger.EventRef, kind string) string {
	var base string
	switch {
	case event.TxHash != "":
		base = event.Key()
	case event.Block != 0:
		base = fmt.Sprintf("%s:block:%d", event.Source, event.Block)
	default:
		base = fmt.Sprintf("%s:ts:%s", event.Source, ts.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("%s:valuation:%s", base, kind)
}

// findLastMark locates the currently active mark entry using an incremental
// cursor over EntriesSince, so a periodic Revalue only pays for what appeared
// since the previous run. Reversed marks and reversal entries themselves are
// skipped — at most one mark is ever active.
func (v *Valuation) findLastMark() int {
	// Self-heal: the engine may have been restored to an earlier snapshot.
	if v.cursor > v.engine.LastEntryID() || (v.lastMarkID > 0 && !v.markExists(v.lastMarkID)) {
		v.cursor, v.lastMarkID = 0, 0
	}
	if v.lastMarkID > 0 {
		if _, reversed := v.engine.ReversalOf(v.lastMarkID); reversed {
			v.lastMarkID = 0
		}
	}

	for _, entry := range v.engine.EntriesSince(v.cursor) {
		v.cursor = entry.ID
		if entry.ReversesEntryID != nil || !v.isMark(entry) {
			continue
		}
		if _, reversed := v.engine.ReversalOf(entry.ID); reversed {
			continue
		}
		v.lastMarkID = entry.ID
	}
	return v.lastMarkID
}

func (v *Valuation) markExists(id int) bool {
	_, ok := v.engine.EntryByID(id)
	return ok
}

// isMark reports whether an entry is a valuation mark of this configuration.
func (v *Valuation) isMark(entry ledger.Entry) bool {
	for _, l := range entry.Lines {
		if l.Account == v.cfg.MarkEquity && l.Asset == v.cfg.Numeraire {
			return true
		}
	}
	return false
}

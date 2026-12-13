// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package indexer turns the raw IRIS event stream into pod snapshots.
//
// The Reducer is a pure state machine: it accepts one models.EventRow at a
// time plus the previous *models.PodUpsert (which may be nil for the first
// event of a pod) and returns the next snapshot without mutating its inputs.
// It enforces the stream invariants — monotonic (block, logIndex) order,
// exactly one Take per pod, validated unsigned-decimal balances — and derives
// the pod status (active/overdue/liquidatable/resolved) from the observed
// balances and the block clock.
package indexer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"strconv"
	"strings"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"
)

const maxInt32 = int64(1)<<31 - 1

// TakeArgs — canonical 'Take' event payload.
// TakeArgs is the static part of a Take event, stored as the row payload.
//
// The first block is what the reducer folds into the pods snapshot; the second
// block (receiver/blm/deadline/nonce) is the rest of the signed quote — it is
// not used by the snapshot at all, but it lets a consumer rebuild the full
// Quote from the stored row alone (analytics calls Blm.bondRequirement(quote)
// without re-reading the log from the chain).
type TakeArgs struct {
	Pod             string `json:"pod"`
	Borrower        string `json:"borrower"`
	Solver          string `json:"solver"`
	CollateralToken string `json:"collateralToken"`
	DebtToken       string `json:"debtToken"`
	Maturity        string `json:"maturity"`      // unix seconds, decimal
	Duration        string `json:"duration"`      // seconds
	OverduePeriod   string `json:"overduePeriod"` // seconds
	FixedRate       string `json:"fixedRate"`     // WAD 1e18
	OverdueRate     string `json:"overdueRate"`   // WAD 1e18
	BondLltv        string `json:"bondLltv"`      // WAD 1e18
	Fee             string `json:"fee"`           // WAD 1e18; absent from the event
	VenueBitmap     string `json:"venueBitmap"`

	// Caller is the indexed `caller` of the Take EVENT — not a quote component:
	// the address that submitted take() (a bundler/general adapter, not
	// necessarily the borrower). It lives in the payload instead of a
	// position_events column because every other event already carries its
	// caller inside its raw payload, and only Take would need the extra column.
	// Empty when the statics came from the subgraph (TakeArgsFromLoan has no
	// such field) — the stored payload keeps the decoded value either way.
	Caller string `json:"caller,omitempty"`

	// The rest of the quote (Iris.abi.json Take.quote, 19 components).
	Receiver string `json:"receiver"`
	Blm      string `json:"blm"`
	Deadline string `json:"deadline"` // unix seconds, decimal
	Nonce    string `json:"nonce"`    // decimal
}

// dynamicKinds lists the event kinds that update a pod's dynamic state.
var dynamicKinds = map[string]struct{}{
	"repay": {}, "liquidate": {}, "supplycollateral": {}, "withdrawcollateral": {},
	"supplybond": {}, "withdrawbond": {}, "liquidatebond": {}, "refinance": {},
	"rebase": {}, "escape": {}, "accrue": {},
}

// preTakeKinds lists the kinds that may arrive before Take when AllowPreTake
// is set.
var preTakeKinds = map[string]struct{}{
	"supplycollateral": {}, "supplybond": {},
}

// Reducer is a pure state machine: EventRow in, *PodUpsert out.
type Reducer struct {
	// strict: a state-changing event without a preceding Take is an error.
	// non-strict: a stub with empty statics is created instead.
	strict bool

	// AllowPreTake lets SupplyCollateral/SupplyBond arrive before Take
	// (only relevant in strict mode).
	AllowPreTake bool

	// StaticsLookup is the fallback statics provider used when the Take
	// payload is missing or incomplete. nil means strict field validation only.
	StaticsLookup func(pod string) (*TakeArgs, error)

	// FeeLookup resolves the protocol fee of a Take from the indexer's own
	// config-event index (fee_eras, keyed by (block, logIndex) of the Take).
	// It runs BEFORE validation, so a Take whose only missing static is fee
	// keeps the rest of its statics from the EVENT instead of falling back to
	// the subgraph. nil disables it (tests, -dry-run).
	FeeLookup func(ev models.EventRow) (string, error)

	Logger *slog.Logger
}

func NewReducer(strict bool) *Reducer {
	return &Reducer{strict: strict}
}

// Apply folds one event into the previous state (state may be nil for the
// first event of a pod). The input state is never mutated: a copy is
// returned. The contract is (next, nil) on success and (nil, err) on failure;
// (nil, nil) never happens.
func (r *Reducer) Apply(state *models.PodUpsert, ev models.EventRow) (*models.PodUpsert, error) {
	if strings.TrimSpace(ev.Pod) == "" {
		return nil, fmt.Errorf("event %q at %d/%d: empty pod", ev.Kind, ev.BlockNumber, ev.LogIndex)
	}
	if ev.Timestamp <= 0 {
		return nil, fmt.Errorf("event %q for pod %s: block timestamp required, got %d (decode must fill it from the block header)",
			ev.Kind, ev.Pod, ev.Timestamp)
	}

	kind := strings.ToLower(strings.TrimSpace(ev.Kind))
	var next *models.PodUpsert

	switch {
	case kind == "take":
		args, feeSource, err := r.takeArgs(ev)
		if err != nil {
			return nil, err
		}
		fresh, err := podFromTake(ev, args, feeSource)
		if err != nil {
			return nil, err
		}
		switch {
		case state == nil:
			next = fresh
		case state.OpenedBlock == 0:
			// Stub created before the Take (AllowPreTake): take the fresh
			// statics and carry over the dynamic fields the Take does not carry.
			if err := checkMonotonic(ev, state); err != nil {
				return nil, err
			}
			next = fresh
			mergeMissingDynamic(next, state, ev)
		default:
			// Ordering must be validated before content: a replayed Take from
			// the past differs in openedBlock and would otherwise be reported
			// as a conflict instead of an out-of-order delivery.
			if err := checkMonotonic(ev, state); err != nil {
				return nil, err
			}
			if diff := staticDiff(state, fresh); diff != "" {
				return nil, fmt.Errorf("conflicting Take for pod %s: %s", ev.Pod, diff)
			}
			cp := *state
			next = &cp
		}
	default:
		if _, ok := dynamicKinds[kind]; !ok {
			return nil, fmt.Errorf("unknown event kind %q for pod %s: add it to dynamicKinds (or it must not reach the reducer)",
				ev.Kind, ev.Pod)
		}
		if state == nil {
			allowStub := !r.strict || (r.AllowPreTake && isPreTakeKind(kind))
			if !allowStub {
				return nil, fmt.Errorf("pod %q: event %q without a preceding Take (backfill did not start at deploy_block, Take decode was lost, or enable AllowPreTake)",
					ev.Pod, ev.Kind)
			}
			stub := models.PodUpsert{ChainID: ev.ChainID, Pod: models.NormalizeAddress(ev.Pod)}
			state = &stub
		}
		cp := *state
		next = &cp
	}

	if err := overlayDynamic(next, ev); err != nil {
		return nil, fmt.Errorf("event %q for pod %s: %w", ev.Kind, ev.Pod, err)
	}
	// Accrue carries the bare leg deltas: _accrueLegs emits them and then adds
	// them to the stored legs (Iris.sol:941-943 `pos.fixedLeg += fixedLeg`).
	// Overlaying would replace the accumulated legs with the last delta only.
	if kind == "accrue" {
		if err := accumulateLegs(next, ev); err != nil {
			return nil, fmt.Errorf("event %q for pod %s: %w", ev.Kind, ev.Pod, err)
		}
	}
	// Absolute fields are already overlaid — now the delta fields (branch by kind).
	if err := r.applyDeltas(next, ev); err != nil {
		return nil, fmt.Errorf("event %q for pod %s: %w", ev.Kind, ev.Pod, err)
	}
	// Repay (Iris.sol:494-499) and Liquidate (Iris.sol:552-557) zero the
	// settled balances on-chain, but those events do not carry them
	// (EventsLib.sol:22-23), so overlayDynamic kept the stale pre-settlement
	// values. Zero them here so statusAt's Iris.sol:528 guard sees the
	// post-settlement state instead of a stale fixedLeg. debt is already
	// handled by the delta branch (repaid >= debt → clamp 0).
	if kind == "repay" || kind == "liquidate" {
		next.FixedLeg = "0"
		next.FloatingLeg = "0"
		next.BondRequirement = "0"
		next.Surplus = "0"
	}
	// escape() zeroes the whole position on-chain (Iris.sol:815-819:
	// collateral/debt/fixedLeg/floatingLeg/surplus = 0) while the event carries
	// only the venue amounts, which are NOT pod balances — so the snapshot must
	// be zeroed explicitly, otherwise a resolved pod keeps a stale collateral.
	// bond and bondRequirement are untouched by the contract (escape requires
	// bondRequirement == 0 already).
	if kind == "escape" {
		next.Collateral = "0"
		next.Debt = "0"
		next.FixedLeg = "0"
		next.FloatingLeg = "0"
		next.Surplus = "0"
	}
	next.StateBlock = ev.BlockNumber
	next.LastUpdate = ev.Timestamp
	next.Status = statusAt(next, ev.Timestamp)

	if kind == "take" && dynamicUnknown(next) {
		// A Take with no observed balances is a brand-new loan: report it as
		// active instead of deriving a status from an unknown balance set.
		next.Status = string(models.PositionActive)
	}
	return next, nil
}

// ReduceChunk folds a globally sorted batch of events on top of prev (the
// snapshots loaded from the DB for pods this batch may touch). It returns
// only the pods touched by the batch — exactly the set to hand to Commit —
// and never mutates prev.
func (r *Reducer) ReduceChunk(
	prev map[string]models.PodUpsert,
	events []models.EventRow,
) (map[string]models.PodUpsert, error) {
	base := make(map[string]models.PodUpsert, len(prev))
	for k, v := range prev {
		base[k] = v
	}
	touched := make(map[string]models.PodUpsert, len(events))
	var ord orderChecker

	for i := range events {
		ev := events[i]
		if err := ord.check(ev); err != nil {
			return nil, err
		}
		var cur *models.PodUpsert
		if p, ok := base[ev.Pod]; ok {
			cp := p
			cur = &cp
		}
		next, err := r.Apply(cur, ev)
		if err != nil {
			return nil, fmt.Errorf("event %q at %d/%d for %s: %w",
				ev.Kind, ev.BlockNumber, ev.LogIndex, ev.Pod, err)
		}
		base[ev.Pod] = *next
		touched[ev.Pod] = *next
	}
	return touched, nil
}

// Folder returns a closure that reduces events one by one (used for full
// rebuilds). The closure keeps per-pod state and enforces the global
// (block, logIndex) order across the whole stream.
func (r *Reducer) Folder() func(models.EventRow) (*models.PodUpsert, error) {
	states := make(map[string]models.PodUpsert)
	var ord orderChecker

	return func(ev models.EventRow) (*models.PodUpsert, error) {
		if err := ord.check(ev); err != nil {
			return nil, err
		}
		var cur *models.PodUpsert
		if p, ok := states[ev.Pod]; ok {
			cp := p
			cur = &cp
		}
		next, err := r.Apply(cur, ev)
		if err != nil {
			return nil, err
		}
		states[ev.Pod] = *next
		return next, nil
	}
}

// takeArgs extracts the static Take payload: first from ev.Payload (JSON),
// then — if that is missing or invalid — from StaticsLookup. It aggregates
// every problem into one error so the operator sees all broken fields at once.
// takeArgs validates the stored Take payload, filling fee from the indexer's
// own fee_eras first (the Take event carries no fee — Iris.sol:433 snapshots
// the global fee into the Loan instead). It returns the fee provenance:
// models.FeeSourceEvent when fee_eras covered the Take, models.FeeSourceSubgraph
// when the explicit fallback was needed.
//
// The fallback is deliberately LAST: as long as fee_eras covers the Take, every
// static comes from the event, and the subgraph is not on the critical path.
func (r *Reducer) takeArgs(ev models.EventRow) (*TakeArgs, string, error) {
	var problems []string
	feeSource := ""

	var a TakeArgs
	switch {
	case len(ev.Payload) == 0:
		problems = append(problems, "empty payload")
	default:
		if err := json.Unmarshal(ev.Payload, &a); err != nil {
			problems = append(problems, "payload unmarshal: "+err.Error())
		} else {
			if a.Fee == "" && r.FeeLookup != nil {
				if fee, err := r.FeeLookup(ev); err == nil && fee != "" {
					a.Fee, feeSource = fee, models.FeeSourceEvent
				}
			}
			if bad := validateTake(&a); len(bad) > 0 {
				problems = append(problems, bad...)
			}
		}
	}
	if len(problems) == 0 {
		return &a, feeSource, nil
	}

	if r.StaticsLookup != nil {
		t, err := r.StaticsLookup(ev.Pod)
		switch {
		case err != nil:
			problems = append(problems, "StaticsLookup: "+err.Error())
		case t == nil:
			problems = append(problems, "StaticsLookup: nil result")
		default:
			if t.Pod == "" {
				t.Pod = ev.Pod
			}
			bad := validateTake(t)
			if len(bad) == 0 {
				if r.Logger != nil {
					r.Logger.Warn("static_fallback=subgraph",
						"pod", ev.Pod, "block", ev.BlockNumber, "log_index", ev.LogIndex,
						"reason", strings.Join(problems, "; "))
				}
				return t, models.FeeSourceSubgraph, nil
			}
			problems = append(problems, "StaticsLookup: "+strings.Join(bad, "; "))
		}
	}

	return nil, "", fmt.Errorf("take for pod %s: not stat (%s); decode should write Payload as JSON TakeArgs, or include FeeLookup/StaticsLookup (ex. GraphQL LoanById)",
		ev.Pod, strings.Join(problems, "; "))
}

// podFromTake builds a fresh snapshot from a validated Take payload: it
// checks the payload pod against the log pod, parses the numeric fields with
// their range limits and normalizes every address.
func podFromTake(ev models.EventRow, a *TakeArgs, feeSource string) (*models.PodUpsert, error) {
	if models.NormalizeAddress(a.Pod) != models.NormalizeAddress(ev.Pod) {
		return nil, fmt.Errorf("Take payload pod %s != log pod %s", a.Pod, ev.Pod)
	}
	maturity, err := parseDec64("maturity", a.Maturity)
	if err != nil {
		return nil, err
	}
	if maturity <= 0 {
		return nil, fmt.Errorf("maturity must be > 0, got %q", a.Maturity)
	}
	duration, err := parseDec64("duration", a.Duration)
	if err != nil {
		return nil, err
	}
	if duration <= 0 || duration > maxInt32 {
		return nil, fmt.Errorf("duration out of int32 range: %q", a.Duration)
	}
	overdue, err := parseDec64("overduePeriod", a.OverduePeriod)
	if err != nil {
		return nil, err
	}
	if overdue > maxInt32 {
		return nil, fmt.Errorf("overduePeriod out of int32 range: %q", a.OverduePeriod)
	}

	return &models.PodUpsert{
		ChainID:         ev.ChainID,
		Pod:             models.NormalizeAddress(a.Pod),
		Borrower:        models.NormalizeAddress(a.Borrower),
		Solver:          models.NormalizeAddress(a.Solver),
		CollateralToken: models.NormalizeAddress(a.CollateralToken),
		DebtToken:       models.NormalizeAddress(a.DebtToken),
		Maturity:        maturity,
		Duration:        int32(duration),
		OverduePeriod:   int32(overdue),
		FixedRate:       a.FixedRate,
		OverdueRate:     a.OverdueRate,
		BondLltv:        a.BondLltv,
		Fee:             a.Fee,
		FeeSource:       feeSource,
		VenueBitmap:     a.VenueBitmap,
		OpenedBlock:     ev.BlockNumber,
		OpenedLogIndex:  ev.LogIndex,
		OpenedTx:        append([]byte(nil), ev.TxHash...),
	}, nil
}

// validateTake returns one message per missing or malformed Take field.
func validateTake(a *TakeArgs) []string {
	var bad []string
	check := func(name string, err error) {
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", name, err))
		}
	}
	check("pod", models.ValidateAddress(a.Pod))
	check("borrower", models.ValidateAddress(a.Borrower))
	check("solver", models.ValidateAddress(a.Solver))
	check("collateralToken", models.ValidateAddress(a.CollateralToken))
	check("debtToken", models.ValidateAddress(a.DebtToken))
	for _, f := range []struct{ name, val string }{
		{"maturity", a.Maturity}, {"duration", a.Duration}, {"overduePeriod", a.OverduePeriod},
		{"fixedRate", a.FixedRate}, {"overdueRate", a.OverdueRate}, {"bondLltv", a.BondLltv},
		{"fee", a.Fee}, {"venueBitmap", a.VenueBitmap},
	} {
		check(f.name, validateDec(f.val))
	}
	return bad
}

// The "event -> field -> overlay|delta|nil" matrix from the ABI
// (Iris.abi.json) and the Iris.sol source — the "delta vs absolute" audit:
//
//	Take              quote.collateral/debt/bond, collateralIndex, debtIndex
//	                  → overlay, absolute (works: flatten Quote + candidates)
//	Repay             repaid → DELTA debt: newDebt = max(0, prev-repaid).
//	                  Per the source (Iris.sol repay): repaid = debt+fixedLeg+badBond
//	                  >= debt, and after repayment pos.debt = 0 — the clamp gives 0 ✓.
//	                  badBond → nil: the event does not carry bondSlashed (by how
//	                  much to cut bond/bondRequirement) — not enough data.
//	Liquidate         repaid → delta debt−, seized → delta collateral−
//	                  (IMPLEMENTED, delta branch); badBond → nil (as in Repay).
//	SupplyCollateral  amount → delta collateral+ (IMPLEMENTED)
//	WithdrawCollateral amount → delta collateral− (IMPLEMENTED)
//	SupplyBond        amount → delta bond+ (IMPLEMENTED)
//	WithdrawBond      amount → delta bond− (IMPLEMENTED)
//	LiquidateBond     seized → nil: the event carries seized, while bond is cut by
//	                  bondSlashed=min(negativeNet+seized, bond) — there is NO exact
//	                  delta source in the event.
//	Refinance         newVenueId, newCollateralIndex, newDebtIndex, data
//	                  → overlay, absolute; but candidates do not match the new*
//	                  names — today they are not carried over (candidate gap, not a
//	                  delta).
//	Rebase            newCollateral/newDebt/newFixedLeg/newBond → overlay,
//	                  absolute (candidate gap for new*);
//	                  venueCollateral/venueDebt/badDebt → nil (external
//	                  quantities, not pod fields).
//	Escape            venueCollateral/venueDebt → nil (the event does not carry
//	                  pod balances); the position itself is zeroed explicitly —
//	                  Iris.sol:815-819 sets collateral/debt/fixedLeg/floatingLeg/
//	                  surplus to 0 inside escape().
//	Accrue            fixedLeg/floatingLeg/surplus → DELTA: _accrueLegs emits the
//	                  bare deltas and then adds them (Iris.sol:941-943), so the
//	                  snapshot accumulates them (accumulateLegs);
//	                  newCollateralIndex/newDebtIndex → overlay, absolute
//	                  (Iris.sol:939-940 assigns them).
//
// Deltas are implemented by the branch in deltaEvents/applyDeltas: repay,
// liquidate, supplycollateral, withdrawcollateral, supplybond, withdrawbond —
// plus accumulateLegs for accrue (its deltas are event columns, not
// payload-only arguments).
// Other events go through the regular overlayDynamic. Settlement zeroing:
// repay/liquidate additionally zero fixedLeg, floatingLeg, bondRequirement and
// surplus (Iris.sol:494-499 / 552-557) — those events do not carry them
// (EventsLib.sol:22-23), so the overlay alone would keep stale pre-settlement
// values and statusAt's Iris.sol:528 guard would misfire. new*-field aliases were
// added to the candidates in decode.go (Accrue/Refinance/Rebase carry indices/
// absolutes). LiquidateBond stays nil: the event carries seized, while bond is
// cut by bondSlashed=min(negativeNet+seized, bond) — there is no exact source
// in the event; reading the contract for it is a separate stage. The entry
// point is the same for live and for RebuildPods (reducer.Folder) — a replay
// after a reorg yields an identical snapshot.
//
// overlayDynamic writes the event's dynamic fields onto p: nil fields keep
// the previous value, present fields must be valid unsigned decimals.
//
// Exception — Accrue: its fixedLeg/floatingLeg/surplus are DELTAS, not absolute
// values (Iris.sol:941-943: `pos.fixedLeg += fixedLeg` after the emit), so they
// are accumulated in accumulateLegs instead of being overlaid here.
func overlayDynamic(p *models.PodUpsert, ev models.EventRow) error {
	kind := strings.ToLower(strings.TrimSpace(ev.Kind))
	for _, f := range []struct {
		name string
		src  *string
		dst  *string
	}{
		{"collateral", ev.Collateral, &p.Collateral},
		{"debt", ev.Debt, &p.Debt},
		{"bond", ev.Bond, &p.Bond},
		{"bondRequirement", ev.BondRequirement, &p.BondRequirement},
		{"collateralIndex", ev.CollateralIndex, &p.CollateralIndex},
		{"debtIndex", ev.DebtIndex, &p.DebtIndex},
		{"fixedLeg", ev.FixedLeg, &p.FixedLeg},
		{"floatingLeg", ev.FloatingLeg, &p.FloatingLeg},
		{"surplus", ev.Surplus, &p.Surplus},
	} {
		if f.src == nil {
			continue // the event did not carry this field — keep the previous value
		}
		if kind == "accrue" && (f.name == "fixedLeg" || f.name == "floatingLeg" || f.name == "surplus") {
			continue // deltas — accumulated by accumulateLegs
		}
		if err := validateDec(*f.src); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		*f.dst = *f.src
	}
	if ev.VenueID != nil {
		v := *ev.VenueID
		p.VenueID = &v
	}
	if ev.Data != nil {
		d := *ev.Data
		p.VenueData = &d
	}
	return nil
}

// deltaSpec describes a delta field: the event's raw-payload argument is
// applied to the snapshot field with sign (+1 add, -1 subtract; for -1
// new = max(0, prev-delta)). Classification comes from the matrix above
// overlayDynamic (ABI+Iris.sol).
type deltaSpec struct {
	arg   string // argument name in the event payload (rawJSON)
	field string // PodUpsert field name (for logs/errors)
	sign  int
	set   func(*models.PodUpsert) *string
}

func podDebt(p *models.PodUpsert) *string {
	return &p.Debt
}

func podCollateral(p *models.PodUpsert) *string {
	return &p.Collateral
}

func podBond(p *models.PodUpsert) *string {
	return &p.Bond
}

// deltaEvents lists events with delta fields (branch by kind), per the
// ABI+Iris.sol audit. Rebase/Escape/LiquidateBond are not here (overlay/nil);
// accrue is handled separately in accumulateLegs — its deltas arrive as event
// columns (row.fixedLeg/...), not as payload-only arguments like repaid/amount.
var deltaEvents = map[string][]deltaSpec{
	"repay":              {{arg: "repaid", field: "debt", sign: -1, set: podDebt}},
	"liquidate":          {{arg: "repaid", field: "debt", sign: -1, set: podDebt}, {arg: "seized", field: "collateral", sign: -1, set: podCollateral}},
	"supplycollateral":   {{arg: "amount", field: "collateral", sign: +1, set: podCollateral}},
	"withdrawcollateral": {{arg: "amount", field: "collateral", sign: -1, set: podCollateral}},
	"supplybond":         {{arg: "amount", field: "bond", sign: +1, set: podBond}},
	"withdrawbond":       {{arg: "amount", field: "bond", sign: -1, set: podBond}},
}

// applyDeltas applies delta events on top of the absolute overlay.
// Contract (stage A): a row WITHOUT payload or WITHOUT the argument → skip
// (the previous value is unchanged; the production decoder always writes
// rawJSON(args)); a broken/non-numeric/negative delta → error (corruption is
// not silenced); sign=-1 and delta > prev → 0 + WARN (the chain is
// authoritative); sign=+1 → prev+delta (empty field = 0); overflow does not
// apply — big.Int.
func (r *Reducer) applyDeltas(next *models.PodUpsert, ev models.EventRow) error {
	specs := deltaEvents[strings.ToLower(strings.TrimSpace(ev.Kind))]
	if len(specs) == 0 {
		return nil
	}
	if len(ev.Payload) == 0 {
		return nil // no delta data — do not guess
	}
	var args map[string]any
	if err := json.Unmarshal(ev.Payload, &args); err != nil {
		return fmt.Errorf("delta payload: %w", err)
	}

	for _, s := range specs {
		raw, ok := args[s.arg]
		if !ok {
			continue // argument absent — leave the field alone (previous value)
		}
		deltaStr, ok := raw.(string)
		if !ok {
			return fmt.Errorf("delta arg %q: unexpected type %T", s.arg, raw)
		}
		delta, ok := new(big.Int).SetString(deltaStr, 10)
		if !ok || delta.Sign() < 0 {
			return fmt.Errorf("delta arg %q: %q is not an unsigned decimal", s.arg, deltaStr)
		}

		dst := s.set(next)
		var prev big.Int
		if *dst != "" {
			if _, ok := prev.SetString(*dst, 10); !ok {
				return fmt.Errorf("previous %s %q is not an unsigned decimal", s.field, *dst)
			}
		}
		if s.sign < 0 {
			if prev.Cmp(delta) < 0 {
				if r.Logger != nil {
					r.Logger.Warn("delta exceeds previous value, clamping to zero",
						"kind", ev.Kind, "pod", ev.Pod, "field", s.field,
						"previous", prev.String(), "delta", deltaStr,
						"block", ev.BlockNumber, "log_index", ev.LogIndex)
				}
				*dst = "0"
				continue
			}
			*dst = new(big.Int).Sub(&prev, delta).String()
			continue
		}
		*dst = new(big.Int).Add(&prev, delta).String()
	}
	return nil
}

// accumulateLegs adds the Accrue deltas to the stored legs — Iris.sol:941-943
// (`pos.fixedLeg += fixedLeg` after the emit). A column the event does not
// carry keeps the previous value; a malformed one is corruption and fails the
// fold instead of silently zeroing the leg.
func accumulateLegs(p *models.PodUpsert, ev models.EventRow) error {
	for _, f := range []struct {
		name  string
		delta *string
		dst   *string
	}{
		{"fixedLeg", ev.FixedLeg, &p.FixedLeg},
		{"floatingLeg", ev.FloatingLeg, &p.FloatingLeg},
		{"surplus", ev.Surplus, &p.Surplus},
	} {
		if f.delta == nil {
			continue
		}
		if err := validateDec(*f.delta); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		var prev big.Int
		if *f.dst != "" {
			if err := validateDec(*f.dst); err != nil {
				return fmt.Errorf("previous %s: %w", f.name, err)
			}
			prev.SetString(*f.dst, 10)
		}
		delta, _ := new(big.Int).SetString(*f.delta, 10)
		*f.dst = new(big.Int).Add(&prev, delta).String()
	}
	return nil
}

// mergeMissingDynamic copies the stub's dynamic fields into the fresh Take
// snapshot for every field the Take event itself does not carry.
func mergeMissingDynamic(dst, src *models.PodUpsert, ev models.EventRow) {
	if ev.Collateral == nil {
		dst.Collateral = src.Collateral
	}
	if ev.Debt == nil {
		dst.Debt = src.Debt
	}
	if ev.Bond == nil {
		dst.Bond = src.Bond
	}
	if ev.BondRequirement == nil {
		dst.BondRequirement = src.BondRequirement
	}
	if ev.CollateralIndex == nil {
		dst.CollateralIndex = src.CollateralIndex
	}
	if ev.DebtIndex == nil {
		dst.DebtIndex = src.DebtIndex
	}
	if ev.FixedLeg == nil {
		dst.FixedLeg = src.FixedLeg
	}
	if ev.FloatingLeg == nil {
		dst.FloatingLeg = src.FloatingLeg
	}
	if ev.Surplus == nil {
		dst.Surplus = src.Surplus
	}
	// Clone the pointers so the healed pod never aliases the stub: the
	// reducer promises not to share mutable state with its inputs.
	if ev.VenueID == nil && src.VenueID != nil {
		v := *src.VenueID
		dst.VenueID = &v
	}
	if ev.Data == nil && src.VenueData != nil {
		d := *src.VenueData
		dst.VenueData = &d
	}
}

// statusAt derives the pod status from its balances and the event's block
// timestamp. A pod is resolved only when every balance is a *known* zero:
// an empty string means the field was never observed (stubs, partial events)
// and must not be read as zero.
//
// Once the maturity+overdue window has passed, the pod is liquidatable only
// when the Iris.sol:528 guard holds (there is something to settle); otherwise
// it stays overdue — overdue but nothing to liquidate, which is semantically
// honest and needs no enum migration. This is deliberately stricter than
// models.evalStatus (the client-side GraphQL model), which keeps the pure
// temporal branch and has no guard: ours mirrors the actual liquidate()
// precondition (Iris.sol:528), theirs does not. The divergence is
// intentional, not a bug.
//
// TODO: when the guard is unknown (some of the four terms never observed and
// none known non-zero) we keep the temporal branch (liquidatable): the reducer
// cannot evaluate the guard without a source that fills those fields. Revisit
// if stubs with unknown balances ever reach this branch in production data.
func statusAt(p *models.PodUpsert, ts int64) string {
	if allKnownZero(p) {
		return string(models.PositionResolved)
	}
	if ts <= p.Maturity {
		return string(models.PositionActive)
	}
	if ts <= p.Maturity+int64(p.OverduePeriod) {
		return string(models.PositionOverdue)
	}
	ok, unknown := calc.CanLiquidateMaturity(
		bigOrNil(p.Debt), bigOrNil(p.FixedLeg),
		bigOrNil(p.BondRequirement), bigOrNil(p.Surplus),
	)
	if ok {
		return string(models.PositionLiquidatable)
	}
	if unknown {
		return string(models.PositionLiquidatable) // TODO: temporal fallback, see doc
	}
	return string(models.PositionOverdue)
}

func bigOrNil(s string) *big.Int {
	if s == "" {
		return nil
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil
	}
	return v
}

// allKnownZero reports whether every balance carries an explicit decimal
// zero ("0", "00", ...). Empty fields are unknown, not zero.
func allKnownZero(p *models.PodUpsert) bool {
	for _, s := range []string{
		p.Collateral, p.Debt, p.Bond,
		p.BondRequirement, p.FixedLeg, p.Surplus,
	} {
		if !isKnownZero(s) {
			return false
		}
	}
	return true
}

func isKnownZero(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

// dynamicUnknown reports whether no dynamic field has ever been observed.
func dynamicUnknown(p *models.PodUpsert) bool {
	return p.Collateral == "" && p.Debt == "" && p.Bond == "" && p.BondRequirement == "" &&
		p.CollateralIndex == "" && p.DebtIndex == "" && p.FixedLeg == "" &&
		p.FloatingLeg == "" && p.Surplus == "" && p.VenueID == nil
}

// staticDiff returns the first immutable-field mismatch between the stored
// Take and a replayed one, or "" when both describe the same loan.
func staticDiff(a, b *models.PodUpsert) string {
	switch {
	case a.Borrower != b.Borrower:
		return fmt.Sprintf("borrower %s != %s", a.Borrower, b.Borrower)
	case a.Solver != b.Solver:
		return fmt.Sprintf("solver %s != %s", a.Solver, b.Solver)
	case a.CollateralToken != b.CollateralToken:
		return fmt.Sprintf("collateralToken %s != %s", a.CollateralToken, b.CollateralToken)
	case a.DebtToken != b.DebtToken:
		return fmt.Sprintf("debtToken %s != %s", a.DebtToken, b.DebtToken)
	case a.Maturity != b.Maturity:
		return fmt.Sprintf("maturity %d != %d", a.Maturity, b.Maturity)
	case a.Duration != b.Duration:
		return fmt.Sprintf("duration %d != %d", a.Duration, b.Duration)
	case a.OverduePeriod != b.OverduePeriod:
		return fmt.Sprintf("overduePeriod %d != %d", a.OverduePeriod, b.OverduePeriod)
	case a.FixedRate != b.FixedRate:
		return fmt.Sprintf("fixedRate %s != %s", a.FixedRate, b.FixedRate)
	case a.OverdueRate != b.OverdueRate:
		return fmt.Sprintf("overdueRate %s != %s", a.OverdueRate, b.OverdueRate)
	case a.BondLltv != b.BondLltv:
		return fmt.Sprintf("bondLltv %s != %s", a.BondLltv, b.BondLltv)
	case a.Fee != b.Fee:
		return fmt.Sprintf("fee %s != %s", a.Fee, b.Fee)
	case a.VenueBitmap != b.VenueBitmap:
		return fmt.Sprintf("venueBitmap %s != %s", a.VenueBitmap, b.VenueBitmap)
	case a.OpenedBlock != b.OpenedBlock:
		return fmt.Sprintf("openedBlock %d != %d", a.OpenedBlock, b.OpenedBlock)
	case a.OpenedLogIndex != b.OpenedLogIndex:
		return fmt.Sprintf("openedLogIndex %d != %d", a.OpenedLogIndex, b.OpenedLogIndex)
	case !bytes.Equal(a.OpenedTx, b.OpenedTx):
		return "openedTx differs"
	}
	return ""
}

// checkMonotonic rejects a Take whose block is behind the state it folds
// into — the per-pod stream must move forward.
func checkMonotonic(ev models.EventRow, state *models.PodUpsert) error {
	if ev.BlockNumber < state.StateBlock {
		return fmt.Errorf("out-of-order Take for pod %s: take@%d after state@%d",
			ev.Pod, ev.BlockNumber, state.StateBlock)
	}
	return nil
}

// orderChecker enforces the global (block, logIndex) monotonic order of the
// event stream. Equal positions are allowed: a duplicate delivery must be
// idempotent, not an error.
type orderChecker struct {
	block  int64
	logIdx int32
	seen   bool
}

func (o *orderChecker) check(ev models.EventRow) error {
	if o.seen && (ev.BlockNumber < o.block ||
		(ev.BlockNumber == o.block && ev.LogIndex < o.logIdx)) {
		return fmt.Errorf("events out of order: %d/%d after %d/%d",
			ev.BlockNumber, ev.LogIndex, o.block, o.logIdx)
	}
	o.block, o.logIdx, o.seen = ev.BlockNumber, ev.LogIndex, true
	return nil
}

func isPreTakeKind(kind string) bool {
	_, ok := preTakeKinds[kind]
	return ok
}

// validateDec requires a non-empty unsigned decimal string.
func validateDec(s string) error {
	if s == "" {
		return fmt.Errorf("empty")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return fmt.Errorf("not an unsigned decimal: %q", s)
		}
	}
	return nil
}

// parseDec64 parses an unsigned decimal into int64 with range checking.
func parseDec64(name, s string) (int64, error) {
	if err := validateDec(s); err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: out of range: %q", name, s)
	}
	return v, nil
}

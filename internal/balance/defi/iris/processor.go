package iris

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"sync"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

var (
	ErrContextRequired     = errors.New("iris: mandatory transaction context is missing")
	ErrEventOrder          = errors.New("iris: events must be ordered by increasing LogIndex")
	ErrPayloadMismatch     = errors.New("iris: payload does not match event kind")
	ErrMissingState        = errors.New("iris: event requires state of an earlier Take")
	ErrUnknownState        = errors.New("iris: inconsistent state")
	ErrDuplicateTx         = errors.New("iris: transaction already processed")
	ErrUnconsumedClaimable = errors.New("iris: claimable event was not consumed by any handler")
	ErrMissingClaimable    = errors.New("iris: close without the Claimable events of its settlement")
	ErrClaimableUnderflow  = errors.New("iris: claimable balance underflow")
	ErrConfig              = errors.New("iris: invalid processor config")
)

// Config wires a Processor.
type Config struct {
	// Engine must be created over Chart() (see NewEngine).
	Engine *ledger.Engine
	// Store keeps per-pod state; nil creates a fresh one.
	Store *Store
	// Vault restricts indexing to pods where this address is borrower or
	// solver. Empty means index every pod (full-history mode).
	Vault string
	// FeeRecipientAt resolves the protocol fee recipient FOR A BLOCK from the
	// SetFeeRecipient timeline (config_events). It is a function of the block,
	// never a constant: the recipient can change, and a claimable booked before
	// a change must not be attributed to the new one.
	//
	// An empty string (no recipient configured at that block, or a nil
	// function) means the whole claimable stays in 2120_Iris_Claimable_Pool —
	// the pre-V6 behaviour, kept as the fallback (V6.2).
	FeeRecipientAt func(block uint64) string
	// ChainID of the indexed chain. Transaction keys derive it from each Tx;
	// reorg reversals use it, so set it when Reorg is going to be used.
	ChainID uint64
}

// Processor turns ordered Iris logs into atomic ledger batches while keeping
// the per-pod store in sync. It is safe for concurrent use.
type Processor struct {
	engine         *ledger.Engine
	store          *Store
	vault          string
	feeRecipientAt func(uint64) string
	chainID        uint64
	mu             sync.RWMutex
}

// NewEngine returns a ledger engine over the Iris aggregate chart.
func NewEngine() (*ledger.Engine, error) {
	return ledger.New(Chart())
}

// NewProcessor validates the config and returns a ready processor.
func NewProcessor(cfg Config) (*Processor, error) {
	if cfg.Engine == nil {
		return nil, fmt.Errorf("%w: engine is required", ErrConfig)
	}
	store := cfg.Store
	if store == nil {
		store = NewStore()
	}
	return &Processor{
		engine:  cfg.Engine,
		store:   store,
		vault:   normalize(cfg.Vault),
		chainID: cfg.ChainID,
		// A nil resolver is the documented "no recipient" case, not a bug:
		// everything stays in the claimable pool.
		feeRecipientAt: cfg.FeeRecipientAt,
	}, nil
}

// feeRecipientOf resolves the recipient for one block; a nil resolver or an
// empty answer means "not configured here".
func (p *Processor) feeRecipientOf(block uint64) string {
	if p.feeRecipientAt == nil {
		return ""
	}
	return normalize(p.feeRecipientAt(block))
}

// Store exposes the per-pod state layer.
func (p *Processor) Store() *Store { return p.store }

// validateTx enforces the mandatory context and the payload/kind contract
// before any state is touched. Payloads must be pointers (*TakePayload etc).
func validateTx(tx Tx) error {
	if tx.ChainID == 0 || tx.BlockNumber == 0 || tx.BlockTimestamp == 0 || tx.TxHash == "" {
		return fmt.Errorf("%w: chainId=%d block=%d ts=%d tx=%q",
			ErrContextRequired, tx.ChainID, tx.BlockNumber, tx.BlockTimestamp, tx.TxHash)
	}
	prev := -1
	for i, ev := range tx.Events {
		if int(ev.LogIndex) <= prev {
			return fmt.Errorf("%w: event %d has LogIndex %d after %d", ErrEventOrder, i, ev.LogIndex, prev)
		}
		prev = int(ev.LogIndex)

		want := payloadFor(ev.Kind)
		if want == nil {
			return fmt.Errorf("%w: unknown kind %d", ErrPayloadMismatch, ev.Kind)
		}
		if reflect.TypeOf(ev.Payload) != reflect.TypeOf(want) {
			return fmt.Errorf("%w: %s carries %T", ErrPayloadMismatch, ev.Kind, ev.Payload)
		}
		if v := reflect.ValueOf(ev.Payload); v.Kind() == reflect.Ptr && v.IsNil() {
			return fmt.Errorf("%w: %s carries a nil payload", ErrPayloadMismatch, ev.Kind)
		}
		if ev.Pod == "" && ev.Kind != KindClaim && ev.Kind != KindClaimable {
			return fmt.Errorf("%w: %s without pod", ErrContextRequired, ev.Kind)
		}
	}
	return nil
}

// claimDelta is one not-yet-posted Claimable event.
type claimDelta struct {
	token   string
	account string
	amount  *big.Int
}

// planned is the per-event outcome: ledger entries plus the state mutation.
type planned struct {
	key EventKey
	ts  uint32

	entries []ledger.Entry

	pod      string
	touched  bool // pod state changes
	created  bool // pod did not exist before (undo deletes it)
	setLoan  *Loan
	setPos   *Position
	preLoan  *Loan     // pre-state snapshot for undo (nil when created)
	prePos   *Position // pre-state snapshot for undo (nil when created)
	claims   []claimMutation
	postSkip bool // event deliberately not applied (out of scope)
}

// ProcessTx validates the transaction, plans every event against the current
// state, applies all state mutations and finally books one atomic batch.
// If the batch fails, every state mutation of this transaction is rolled back
// and the ledger is untouched: no partial transaction can exist.
func (p *Processor) ProcessTx(ctx context.Context, tx Tx) error {
	if err := validateTx(tx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for _, ev := range tx.Events {
		if p.store.Has(EventKey{BlockNumber: tx.BlockNumber, LogIndex: ev.LogIndex}) {
			return fmt.Errorf("%w: %s log %d", ErrDuplicateTx, tx.TxHash, ev.LogIndex)
		}
	}

	var (
		entries []ledger.Entry
		done    = make([]planned, 0, len(tx.Events))
		counts  = make([]int, 0, len(tx.Events))
		pending []claimDelta // Claimable events not booked yet
		booked  []claimDelta // Claimable already booked by a Rebase handler
	)

	for _, ev := range tx.Events {
		b := &builder{tx: tx, ev: ev}
		pl, err := p.plan(tx, ev, b, &pending, &booked)
		if err != nil {
			p.rollback(done)
			return err
		}
		if pl.postSkip {
			continue
		}
		hasWork := pl.touched || len(pl.claims) > 0
		if len(pl.entries) > 0 && !hasWork {
			p.rollback(done)
			return fmt.Errorf("%w: %s produced entries without a mutation", ErrUnknownState, ev.Kind)
		}
		if !hasWork {
			continue
		}
		// Snapshot the pre-state, apply the mutation immediately so later
		// events of this transaction see up-to-date state; the undo list
		// allows a full rollback if the batch fails.
		if pl.touched {
			if preLoan, prePos, ok := p.store.Pod(pl.pod); ok {
				pl.preLoan, pl.prePos = &preLoan, prePos
			}
		}
		p.store.recordUndo(pl.key, undoFor(pl))
		p.store.applyMutation(pl)
		done = append(done, pl)
		entries = append(entries, pl.entries...)
		counts = append(counts, len(pl.entries))
	}

	if len(pending) > 0 && p.vault == "" {
		p.rollback(done)
		return fmt.Errorf("%w: %d left (token/account/amount)", ErrUnconsumedClaimable, len(pending))
	}

	// A transaction can legitimately produce no ledger entries (all deltas
	// were 0 wei): state still advances, nothing is posted.
	var ids []int
	if len(entries) > 0 {
		var err error
		ids, err = p.engine.PostBatch(ctx, entries)
		if err != nil {
			p.rollback(done)
			return fmt.Errorf("iris: post batch: %w", err)
		}
	}

	// Commit the entry index now that the batch is durable (or empty).
	offset := 0
	for i, pl := range done {
		p.store.applyEntryIDs(pl.key, ids[offset:offset+counts[i]])
		offset += counts[i]
	}
	return nil
}

// rollback undoes every state mutation of a failed transaction in reverse
// order (the ledger itself was never touched).
func (p *Processor) rollback(done []planned) {
	for i := len(done) - 1; i >= 0; i-- {
		p.store.applyUndo(undoFor(done[i]))
	}
}

func undoFor(pl planned) undoState {
	u := undoState{
		pod:        pl.pod,
		hadPod:     pl.prePos != nil,
		preLoan:    pl.preLoan,
		prePos:     pl.prePos,
		claimables: make(map[claimableCell]*big.Int),
	}
	for _, c := range pl.claims {
		u.claimables[claimableCell{token: c.token, account: c.account}] = c.pre
	}
	return u
}

// plan dispatches one event. It never mutates the store: the caller applies
// the returned mutation.
func (p *Processor) plan(tx Tx, ev Event, b *builder, pending, booked *[]claimDelta) (planned, error) {
	pl := planned{key: EventKey{BlockNumber: tx.BlockNumber, LogIndex: ev.LogIndex}, ts: tsU32(tx)}

	switch ev.Kind {
	case KindClaimable:
		return p.planClaimable(pl, ev, pending, booked)
	case KindClaim:
		return p.planClaim(pl, b, ev)
	case KindTake:
		return p.planTake(tx, pl, b, ev)
	}

	// Everything else needs the pod state.
	loan, pos, ok := p.store.Pod(ev.Pod)
	if !ok {
		if p.vault != "" {
			pl.postSkip = true // pod outside the indexed slice
			return pl, nil
		}
		return pl, fmt.Errorf("%w: pod %s for %s (full history required)", ErrMissingState, ev.Pod, ev.Kind)
	}

	switch ev.Kind {
	case KindAccrue:
		return p.planAccrue(pl, b, ev, loan, pos)
	case KindRebase:
		return p.planRebase(pl, b, ev, loan, pos, pending, booked)
	case KindRepay:
		return p.planClose(pl, b, ev, loan, pos, pending, false)
	case KindLiquidate:
		return p.planClose(pl, b, ev, loan, pos, pending, true)
	case KindSupplyCollateral:
		return p.planCollateralMove(pl, b, ev, loan, pos, true)
	case KindWithdrawCollateral:
		return p.planCollateralMove(pl, b, ev, loan, pos, false)
	case KindSupplyBond:
		return p.planBondMove(pl, b, ev, loan, pos, true)
	case KindWithdrawBond:
		return p.planBondMove(pl, b, ev, loan, pos, false)
	case KindLiquidateBond:
		return p.planLiquidateBond(pl, b, ev, loan, pos)
	case KindRefinance:
		return p.planRefinance(pl, ev, pos)
	case KindEscape:
		return p.planEscape(pl, b, ev, loan, pos)
	}
	return pl, fmt.Errorf("%w: kind %s", ErrPayloadMismatch, ev.Kind)
}

func tsU32(tx Tx) uint32 {
	if tx.BlockTimestamp > 0xffffffff {
		return 0xffffffff
	}
	return uint32(tx.BlockTimestamp)
}

// --- entry builder --------------------------------------------------------

type builder struct {
	tx      Tx
	ev      Event
	entries []ledger.Entry
}

func (b *builder) ref(step string) (ledger.EventRef, string) {
	ref := ledger.EventRef{
		Source:    fmt.Sprintf("%d:iris", b.tx.ChainID),
		Block:     b.tx.BlockNumber,
		TxHash:    b.tx.TxHash,
		LogIndex:  b.ev.LogIndex,
		EventType: step,
	}
	return ref, ref.Key() + ":" + step
}

// add appends one balanced entry. Zero-amount lines are dropped first (a
// 0-wei line would be rejected by the ledger), so a step whose legs are all
// zero is skipped instead of failing the whole transaction.
//
// When residual is not empty, whatever is needed to balance the entry is
// booked to that account (settlement/donation results of the protocol's own
// rounding and unrecognized amounts). imbalance() is debit − credit, so a
// positive diff means the debits are ahead and the residual has to be a
// CREDIT (and vice versa): getting the direction wrong doubles the gap and
// makes the ledger reject the batch.
func (b *builder) add(step, desc string, residual ledger.AccountCode, lines ...ledger.Line) {
	kept := make([]ledger.Line, 0, len(lines)+1)
	for _, l := range lines {
		if l.Amount != nil && l.Amount.Sign() != 0 {
			kept = append(kept, l)
		}
	}
	if residual != "" && len(kept) > 0 {
		if diff := imbalance(kept); diff.Sign() != 0 {
			kept = append(kept, ln(residual, tokenOf(kept), diff.Sign() < 0, abs(diff)))
		}
	}
	if len(kept) < 2 {
		return
	}
	ref, key := b.ref(step)
	b.entries = append(b.entries, ledger.Entry{
		Ts:             time.Unix(int64(b.tx.BlockTimestamp), 0).UTC(),
		IdempotencyKey: key,
		Event:          ref,
		Desc:           desc,
		Lines:          kept,
	})
}

func imbalance(lines []ledger.Line) *big.Int {
	diff := new(big.Int)
	for _, l := range lines {
		if l.IsDebit {
			diff.Add(diff, l.Amount)
		} else {
			diff.Sub(diff, l.Amount)
		}
	}
	return diff
}

func tokenOf(lines []ledger.Line) ledger.Asset {
	for _, l := range lines {
		return l.Asset
	}
	return ""
}

func abs(v *big.Int) *big.Int { return new(big.Int).Abs(v) }

func ln(acc ledger.AccountCode, token ledger.Asset, isDebit bool, amount *big.Int) ledger.Line {
	return ledger.Line{Account: acc, Asset: token, IsDebit: isDebit, Amount: new(big.Int).Set(amount)}
}

// mirror posts a pair where an asset and its "due to" liability move by the
// same signed delta.
func mirror(b *builder, step, desc string, assetAcc, liabAcc ledger.AccountCode, token ledger.Asset, delta *big.Int) {
	if delta == nil || delta.Sign() == 0 {
		return
	}
	if delta.Sign() > 0 {
		b.add(step, desc, "",
			ln(assetAcc, token, true, delta),
			ln(liabAcc, token, false, delta))
		return
	}
	amount := abs(delta)
	b.add(step, desc, "",
		ln(assetAcc, token, false, amount),
		ln(liabAcc, token, true, amount))
}

// feeRecipientIsProtocolIncome records the V6.1 classification, decided once
// by comparing the two config_events payloads:
//
//	SetFeeRecipient (block 26354444) → 0x6811c4463c3b725fa1314e50855405a241028c49
//	SetOwner       (block 26354479) → 0x75e7b524fcb597946e60e90a569a443d502a638c
//
// The addresses DIFFER, so the fee recipient is not the protocol owner: its
// share is money the protocol owes, not income it has earned, and it belongs
// on the liability 2150_Iris_Fee_Recipient_Payable. Had the two matched, the
// share would be equity income on 3100_Iris_Fees (is_income = true).
//
// Transfering it to equity while the addresses differ is forbidden: the money
// has been accrued but not claimed (Claim = 0), so recognizing it as income
// would overstate the protocol's result.
const feeRecipientIsProtocolIncome = false

// feeAccountFor maps a resolved fee recipient onto the ledger account that
// holds its share. An empty recipient (no SetFeeRecipient at that block, or a
// nil resolver) keeps the whole claimable in the pool — the pre-V6
// behaviour, kept as the documented fallback (V6.2).
func feeAccountFor(recipient string) ledger.AccountCode {
	if recipient == "" {
		return AccClaimablePool
	}
	if feeRecipientIsProtocolIncome {
		return AccFees
	}
	return AccFeeRecipientPayable
}

// claimLines converts pending claimables of one token into ledger lines,
// splitting the fee recipient's share onto its own account (see
// feeAccountFor). feeRecipient is the resolver's answer FOR THIS BLOCK.
func claimLines(claims []claimDelta, token string, feeRecipient string) []ledger.Line {
	out := make([]ledger.Line, 0, len(claims))
	feeAcc := feeAccountFor(feeRecipient)
	for _, c := range claims {
		if normalize(c.token) != normalize(token) {
			continue
		}
		acc := AccClaimablePool
		if feeRecipient != "" && normalize(c.account) == feeRecipient {
			acc = feeAcc
		}
		out = append(out, ln(acc, ledger.Asset(normalize(token)), false, c.amount))
	}
	return out
}

func splitClaims(claims []claimDelta, a, b string) (onlyA, onlyB []claimDelta) {
	for _, c := range claims {
		switch normalize(c.token) {
		case normalize(a):
			onlyA = append(onlyA, c)
		case normalize(b):
			onlyB = append(onlyB, c)
		}
	}
	return
}

func bpToUint16(v *big.Int) uint16 {
	q := new(big.Int).Div(v, BP)
	if !q.IsUint64() || q.Uint64() > 0xffff {
		return 0
	}
	return uint16(q.Uint64())
}

func toU32(v *big.Int) (uint32, error) {
	if v == nil || !v.IsUint64() || v.Uint64() > 0xffffffff {
		return 0, fmt.Errorf("%w: uint32 value %v", ErrUnknownState, v)
	}
	return uint32(v.Uint64()), nil
}

func toU8(v *big.Int) (uint8, error) {
	if v == nil || !v.IsUint64() || v.Uint64() > 0xff {
		return 0, fmt.Errorf("%w: venue id %v", ErrUnknownState, v)
	}
	return uint8(v.Uint64()), nil
}

// --- handlers -------------------------------------------------------------

func (p *Processor) planTake(tx Tx, pl planned, b *builder, ev Event) (planned, error) {
	payload, _ := ev.Payload.(*TakePayload)
	q := payload.Quote

	if p.vault != "" && normalize(q.Borrower) != p.vault && normalize(q.Solver) != p.vault {
		pl.postSkip = true
		return pl, nil
	}
	if _, _, exists := p.store.Pod(ev.Pod); exists {
		return pl, fmt.Errorf("%w: pod %s already exists", ErrUnknownState, ev.Pod)
	}
	if q.Duration == nil || q.Collateral == nil || q.Debt == nil || q.Bond == nil ||
		q.VenueBitmap == nil || q.VenueID == nil || q.OverduePeriod == nil ||
		q.FixedRate == nil || q.OverdueRate == nil || q.BondLltv == nil ||
		payload.CollateralIndex == nil || payload.DebtIndex == nil || payload.BondRequirement == nil {
		return pl, fmt.Errorf("%w: take without required fields", ErrUnknownState)
	}

	maturity, err := toU32(new(big.Int).Add(new(big.Int).SetUint64(tx.BlockTimestamp), q.Duration))
	if err != nil {
		return pl, err
	}
	overduePeriod, err := toU32(q.OverduePeriod)
	if err != nil {
		return pl, err
	}
	venueID, err := toU8(q.VenueID)
	if err != nil {
		return pl, err
	}
	if payload.BondRequirement.Sign() == 0 {
		return pl, fmt.Errorf("%w: take with zero bond requirement", ErrUnknownState)
	}

	loan := &Loan{
		Borrower:        normalize(q.Borrower),
		Solver:          normalize(q.Solver),
		CollateralToken: normalize(q.CollateralToken),
		DebtToken:       normalize(q.DebtToken),
		VenueBitmap:     new(big.Int).Set(q.VenueBitmap),
		Maturity:        maturity,
		OverduePeriod:   overduePeriod,
		FixedRate:       bpToUint16(q.FixedRate),
		OverdueRate:     bpToUint16(q.OverdueRate),
		BondLltv:        bpToUint16(q.BondLltv),
		Fee:             payload.Fee,
	}
	pos := newEmptyPosition()
	pos.Collateral = new(big.Int).Set(q.Collateral)
	pos.Debt = new(big.Int).Set(q.Debt)
	pos.Bond = new(big.Int).Set(q.Bond)
	pos.BondRequirement = new(big.Int).Set(payload.BondRequirement)
	pos.CollateralIndex = new(big.Int).Set(payload.CollateralIndex)
	pos.DebtIndex = new(big.Int).Set(payload.DebtIndex)
	pos.LastUpdate = pl.ts
	pos.VenueID = venueID
	pos.Data = append([]byte(nil), q.Data...)

	coll := ledger.Asset(loan.CollateralToken)
	debt := ledger.Asset(loan.DebtToken)
	b.add("take:collateral", "залог принят в venue", "",
		ln(AccCollateralAtVenue, coll, true, pos.Collateral),
		ln(AccDueToBorrowers, coll, false, pos.Collateral))
	b.add("take:debt", "привлечён долг venue", "",
		ln(AccTreasury, debt, true, pos.Debt),
		ln(AccVenueDebt, debt, false, pos.Debt))
	b.add("take:bond", "принят бонд solver'а", "",
		ln(AccTreasury, debt, true, pos.Bond),
		ln(AccBondPool, debt, false, pos.Bond))

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.created = true
	pl.setLoan = loan
	pl.setPos = pos
	pl.entries = b.entries
	return pl, nil
}

func (p *Processor) planAccrue(pl planned, b *builder, ev Event, loan Loan, pos *Position) (planned, error) {
	payload, _ := ev.Payload.(*AccruePayload)
	if payload.FixedLeg == nil || payload.FloatingLeg == nil || payload.Surplus == nil ||
		payload.NewCollateralIndex == nil || payload.NewDebtIndex == nil {
		return pl, fmt.Errorf("%w: accrue without deltas", ErrUnknownState)
	}
	if pl.ts < pos.LastUpdate {
		return pl, fmt.Errorf("%w: accrue at %d before lastUpdate %d", ErrUnknownState, pl.ts, pos.LastUpdate)
	}

	newPos := pos.clone()
	newPos.CollateralIndex = new(big.Int).Set(payload.NewCollateralIndex)
	newPos.DebtIndex = new(big.Int).Set(payload.NewDebtIndex)
	newPos.FixedLeg = new(big.Int).Add(pos.FixedLeg, payload.FixedLeg)
	newPos.FloatingLeg = new(big.Int).Add(pos.FloatingLeg, payload.FloatingLeg)
	newPos.Surplus = new(big.Int).Add(pos.Surplus, payload.Surplus)
	newPos.LastUpdate = pl.ts

	debt := ledger.Asset(loan.DebtToken)
	coll := ledger.Asset(loan.CollateralToken)
	b.add("accrue:fixed", "начислен fixed leg", "",
		ln(AccFixedLegReceivable, debt, true, payload.FixedLeg),
		ln(AccFixedLegPayable, debt, false, payload.FixedLeg))
	b.add("accrue:floating", "начислен floating leg venue", "",
		ln(AccVenueInterest, debt, true, payload.FloatingLeg),
		ln(AccFloatingLeg, debt, false, payload.FloatingLeg))
	b.add("accrue:surplus", "начислен surplus", "",
		ln(AccSurplusAtVenue, coll, true, payload.Surplus),
		ln(AccDueToSolvers, coll, false, payload.Surplus))

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	return pl, nil
}

func (p *Processor) planRebase(pl planned, b *builder, ev Event, loan Loan, pos *Position, pending, booked *[]claimDelta) (planned, error) {
	payload, _ := ev.Payload.(*RebasePayload)
	if payload.NewCollateral == nil || payload.NewDebt == nil || payload.NewFixedLeg == nil ||
		payload.NewBond == nil || payload.VenueCollateral == nil || payload.VenueDebt == nil || payload.BadDebt == nil {
		return pl, fmt.Errorf("%w: rebase without post state", ErrUnknownState)
	}

	// Reconstruct the fields the event does not carry, following the contract:
	// newFloatingLeg = min(old, venueDebt), newSurplus = min(old, venueCollateral),
	// bondRequirement = 0 when badDebt != 0 || venueDebt == 0 || newBond == 0.
	newPos := pos.clone()
	newPos.Collateral = new(big.Int).Set(payload.NewCollateral)
	newPos.Debt = new(big.Int).Set(payload.NewDebt)
	newPos.FixedLeg = new(big.Int).Set(payload.NewFixedLeg)
	newPos.Bond = new(big.Int).Set(payload.NewBond)
	newPos.FloatingLeg = Min(pos.FloatingLeg, payload.VenueDebt)
	newPos.Surplus = Min(pos.Surplus, payload.VenueCollateral)
	if payload.BadDebt.Sign() != 0 || payload.VenueDebt.Sign() == 0 || payload.NewBond.Sign() == 0 {
		newPos.BondRequirement = new(big.Int)
	}

	dColl := new(big.Int).Sub(newPos.Collateral, pos.Collateral)
	dSur := new(big.Int).Sub(newPos.Surplus, pos.Surplus)
	dFixed := new(big.Int).Sub(newPos.FixedLeg, pos.FixedLeg)
	dBond := new(big.Int).Sub(newPos.Bond, pos.Bond)
	dFloat := new(big.Int).Sub(newPos.FloatingLeg, pos.FloatingLeg)
	dDebt := new(big.Int).Sub(newPos.Debt, pos.Debt)

	debt := ledger.Asset(loan.DebtToken)
	coll := ledger.Asset(loan.CollateralToken)

	mirror(b, "rebase:collateral", "ребас: изменение залога",
		AccCollateralAtVenue, AccDueToBorrowers, coll, dColl)
	mirror(b, "rebase:surplus", "ребас: изменение surplus",
		AccSurplusAtVenue, AccDueToSolvers, coll, dSur)
	mirror(b, "rebase:fixed", "ребас: изменение fixed leg",
		AccFixedLegReceivable, AccFixedLegPayable, debt, dFixed)

	switch {
	case dFloat.Sign() > 0:
		b.add("rebase:floating", "ребас: floating вырос", "",
			ln(AccVenueInterest, debt, true, dFloat),
			ln(AccFloatingLeg, debt, false, dFloat))
	case dFloat.Sign() < 0:
		b.add("rebase:floating", "ребас: floating стиснут до venueDebt", "",
			ln(AccFloatingLeg, debt, true, abs(dFloat)),
			ln(AccSettlement, debt, false, abs(dFloat)))
	}
	switch {
	case dDebt.Sign() < 0:
		b.add("rebase:debt", "ребас: признано погашение долга venue", "",
			ln(AccVenueDebt, debt, true, abs(dDebt)),
			ln(AccSettlement, debt, false, abs(dDebt)))
	case dDebt.Sign() > 0:
		b.add("rebase:debt", "ребас: долг venue вырос", "",
			ln(AccVenueDebt, debt, false, dDebt),
			ln(AccSettlement, debt, true, dDebt))
	}
	if dBond.Sign() < 0 {
		// The slashed bond becomes the borrower's claimable; the ledger line is
		// booked here (the Claimable log itself never posts anything).
		amount := abs(dBond)
		b.add("rebase:bond", "бонд списан в claimable заёмщика", "",
			ln(AccBondPool, debt, true, amount),
			ln(AccClaimablePool, debt, false, amount))
		claim := claimDelta{token: loan.DebtToken, account: loan.Borrower, amount: amount}
		// The contract emits that Claimable BEFORE the Rebase event
		// (Iris.sol:879-881), so it is normally already staged as pending by the
		// time this handler runs — consume it, or the transaction ends with an
		// unconsumed claimable and the whole batch is rejected. Only when it has
		// not arrived yet is it recorded for planClaimable to swallow (the
		// reverse order).
		if !consumeClaim(pending, claim) {
			*booked = append(*booked, claim)
		}
		pre := p.store.Claimable(loan.DebtToken, loan.Borrower)
		pl.claims = append(pl.claims, claimMutation{
			token: normalize(loan.DebtToken), account: normalize(loan.Borrower),
			pre: pre, post: new(big.Int).Add(pre, amount),
		})
	}
	if payload.BadDebt.Sign() > 0 {
		b.add("rebase:baddebt", fmt.Sprintf("признан badDebt %s", payload.BadDebt.String()), "",
			ln(AccBadDebt, debt, true, payload.BadDebt),
			ln(AccSettlement, debt, false, payload.BadDebt))
	}

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	return pl, nil
}

func (p *Processor) planCollateralMove(pl planned, b *builder, ev Event, loan Loan, pos *Position, supply bool) (planned, error) {
	payload, _ := ev.Payload.(*AmountPayload)
	if payload.Amount == nil || payload.Amount.Sign() == 0 {
		return pl, fmt.Errorf("%w: collateral move without amount", ErrUnknownState)
	}
	newPos := pos.clone()
	if supply {
		newPos.Collateral = new(big.Int).Add(pos.Collateral, payload.Amount)
	} else {
		next, err := checkedSub(pos.Collateral, payload.Amount)
		if err != nil {
			return pl, err
		}
		newPos.Collateral = next
	}

	delta := new(big.Int).Set(payload.Amount)
	if !supply {
		delta.Neg(delta)
	}
	mirror(b, "collateral", "движение залога",
		AccCollateralAtVenue, AccDueToBorrowers, ledger.Asset(loan.CollateralToken), delta)

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	return pl, nil
}

func (p *Processor) planBondMove(pl planned, b *builder, ev Event, loan Loan, pos *Position, supply bool) (planned, error) {
	payload, _ := ev.Payload.(*AmountPayload)
	if payload.Amount == nil || payload.Amount.Sign() == 0 {
		return pl, fmt.Errorf("%w: bond move without amount", ErrUnknownState)
	}
	newPos := pos.clone()
	if supply {
		newPos.Bond = new(big.Int).Add(pos.Bond, payload.Amount)
	} else {
		next, err := checkedSub(pos.Bond, payload.Amount)
		if err != nil {
			return pl, err
		}
		newPos.Bond = next
	}

	debt := ledger.Asset(loan.DebtToken)
	if supply {
		b.add("bond:supply", "бонд внесён в Iris", "",
			ln(AccTreasury, debt, true, payload.Amount),
			ln(AccBondPool, debt, false, payload.Amount))
	} else {
		b.add("bond:withdraw", "бонд выведен из Iris", "",
			ln(AccTreasury, debt, false, payload.Amount),
			ln(AccBondPool, debt, true, payload.Amount))
	}

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	return pl, nil
}

// planClose handles Repay and Liquidate: cash settlement, leg unwind and every
// Claimable produced by _settleLegs earlier in the same transaction.
func (p *Processor) planClose(pl planned, b *builder, ev Event, loan Loan, pos *Position, pending *[]claimDelta, liquidate bool) (planned, error) {
	var repaid, badBond, seized *big.Int
	if liquidate {
		payload, _ := ev.Payload.(*LiquidatePayload)
		if payload.Repaid == nil || payload.Seized == nil || payload.BadBond == nil {
			return pl, fmt.Errorf("%w: liquidate without amounts", ErrUnknownState)
		}
		repaid, badBond, seized = payload.Repaid, payload.BadBond, payload.Seized
	} else {
		payload, _ := ev.Payload.(*RepayPayload)
		if payload.Repaid == nil || payload.BadBond == nil {
			return pl, fmt.Errorf("%w: repay without amounts", ErrUnknownState)
		}
		repaid, badBond = payload.Repaid, payload.BadBond
	}

	settlement, err := SettleLegs(loan, *pos, pl.ts)
	if err != nil {
		return pl, err
	}
	fixedPost := settlement.FixedLeg

	// The contract reads negativeNet AFTER _settleLegs, i.e. against the fixed
	// leg that already includes the residual through maturity. The event's
	// badBond must match our own computation — otherwise the local state has
	// drifted from the chain and we fail fast instead of booking a wrong split.
	negativeNet := ZeroFloorSub(pos.FloatingLeg, fixedPost)
	bondSlashed := Min(negativeNet, pos.Bond)
	computedBadBond := ZeroFloorSub(negativeNet, pos.Bond)
	if badBond == nil || badBond.Cmp(computedBadBond) != 0 {
		return pl, fmt.Errorf("%w: event badBond %s != computed %s (post-settle state)",
			ErrUnknownState, badBond, computedBadBond)
	}
	badBond = computedBadBond
	venueOut := new(big.Int).Add(pos.Debt, pos.FloatingLeg)

	newPos := pos.clone()
	newPos.Debt = new(big.Int)
	newPos.FixedLeg = new(big.Int)
	newPos.FloatingLeg = new(big.Int)
	newPos.Surplus = new(big.Int)
	newPos.BondRequirement = new(big.Int)
	newPos.Bond = new(big.Int).Sub(pos.Bond, bondSlashed)
	if liquidate {
		next, err := checkedSub(pos.Collateral, seized)
		if err != nil {
			return pl, err
		}
		newPos.Collateral = next
	}

	debtToken := ledger.Asset(loan.DebtToken)
	collToken := ledger.Asset(loan.CollateralToken)
	claims := *pending
	*pending = nil
	debtClaims, collClaims := splitClaims(claims, loan.DebtToken, loan.CollateralToken)
	if len(debtClaims)+len(collClaims) != len(claims) {
		return pl, fmt.Errorf("%w: close with claimable of an unexpected token", ErrUnknownState)
	}
	if len(collClaims) > 0 && pos.Surplus.Sign() == 0 {
		return pl, fmt.Errorf("%w: collateral claimable without surplus", ErrUnknownState)
	}

	// _settleLegs emits a Claimable for every non-zero split it makes
	// (Iris.sol:961-967): net → solver/feeRecipient, surplus → solver/fee.
	// A close without them means those logs never reached the replay — the
	// usual cause is position_events written before Claim/Claimable were
	// stored. Fail loudly here: the ledger would otherwise absorb the split
	// into Donation and silently misstate who gets paid.
	if len(claims) == 0 && (settlement.Net.Sign() > 0 || pos.Surplus.Sign() > 0) {
		return pl, fmt.Errorf("%w: close of %s settles net %s / surplus %s but the transaction carries no Claimable events (reindex if position_events predates Claim/Claimable storage)",
			ErrMissingClaimable, ev.Pod, settlement.Net, pos.Surplus)
	}

	// --- debt token: cash in/out, extinguished legs, settlement results
	//
	// The residual is added to pos.fixedLeg by _settleLegs without emitting an
	// event, so the processor books that accrual here — otherwise the payable
	// would only contain the stored legs and could not absorb the full unwind.
	b.add("close:residual", fmt.Sprintf("доначислен fixed leg до maturity: %s", settlement.Residual.String()), "",
		ln(AccFixedLegReceivable, debtToken, true, settlement.Residual),
		ln(AccFixedLegPayable, debtToken, false, settlement.Residual))

	netCash := new(big.Int).Sub(repaid, venueOut)
	debtLines := []ledger.Line{
		ln(AccTreasury, debtToken, netCash.Sign() >= 0, abs(netCash)),
		ln(AccVenueDebt, debtToken, true, pos.Debt),
		ln(AccFloatingLeg, debtToken, true, pos.FloatingLeg),
		ln(AccFixedLegPayable, debtToken, true, fixedPost),
		ln(AccFixedLegReceivable, debtToken, false, fixedPost),
		ln(AccBondPool, debtToken, true, bondSlashed),
		ln(AccSettlement, debtToken, false, venueOut),
		ln(AccDonation, debtToken, false, badBond),
	}
	debtLines = append(debtLines, claimLines(debtClaims, loan.DebtToken, p.feeRecipientOf(b.tx.BlockNumber))...)
	b.add("close:cash", fmt.Sprintf("закрытие: получено %s, в venue %s", repaid.String(), venueOut.String()),
		AccDonation, debtLines...)

	// --- collateral token: surplus leaves the venue, seized is mirrored
	if pos.Surplus.Sign() > 0 {
		collLines := []ledger.Line{
			ln(AccTreasury, collToken, true, pos.Surplus),
			ln(AccSurplusAtVenue, collToken, false, pos.Surplus),
			ln(AccDueToSolvers, collToken, true, pos.Surplus),
		}
		collLines = append(collLines, claimLines(collClaims, loan.CollateralToken, p.feeRecipientOf(b.tx.BlockNumber))...)
		b.add("close:surplus", "surplus выплачен solver'у", "", collLines...)
	}
	if liquidate && seized.Sign() > 0 {
		b.add("close:seized", "залог отобран при ликвидации", "",
			ln(AccCollateralAtVenue, collToken, false, seized),
			ln(AccDueToBorrowers, collToken, true, seized))
	}

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	pl.claims = claimMutations(p.store, claims)
	return pl, nil
}

func (p *Processor) planLiquidateBond(pl planned, b *builder, ev Event, loan Loan, pos *Position) (planned, error) {
	payload, _ := ev.Payload.(*AmountPayload)
	if payload.Amount == nil || payload.Amount.Sign() == 0 {
		return pl, fmt.Errorf("%w: liquidateBond without seized", ErrUnknownState)
	}
	if pos.BondRequirement.Sign() == 0 {
		return pl, fmt.Errorf("%w: liquidateBond with zero bond requirement", ErrUnknownState)
	}
	if healthy, err := IsHealthyBond(loan, *pos); err != nil {
		return pl, err
	} else if healthy {
		return pl, fmt.Errorf("%w: healthy bond cannot be liquidated", ErrUnknownState)
	}

	seized := payload.Amount
	negativeNet := new(big.Int).Sub(pos.FloatingLeg, pos.FixedLeg) // guarded by IsHealthyBond
	bondSlashed := Min(new(big.Int).Add(negativeNet, seized), pos.Bond)
	venueDebt := new(big.Int).Add(pos.Debt, pos.FloatingLeg)
	repaidToVenue := Min(new(big.Int).Sub(bondSlashed, seized), venueDebt)
	paidOut := new(big.Int).Add(repaidToVenue, seized)

	newPos := pos.clone()
	newPos.Debt = new(big.Int)
	newPos.FixedLeg = new(big.Int)
	newPos.FloatingLeg = new(big.Int)
	newPos.Surplus = new(big.Int)
	newPos.BondRequirement = new(big.Int)
	newPos.Bond = new(big.Int).Sub(pos.Bond, bondSlashed)

	debtToken := ledger.Asset(loan.DebtToken)
	collToken := ledger.Asset(loan.CollateralToken)
	b.add("bond:liquidate", "ликвидация бонда", AccDonation,
		ln(AccVenueDebt, debtToken, true, pos.Debt),
		ln(AccFloatingLeg, debtToken, true, pos.FloatingLeg),
		ln(AccFixedLegPayable, debtToken, true, pos.FixedLeg),
		ln(AccFixedLegReceivable, debtToken, false, pos.FixedLeg),
		ln(AccBondPool, debtToken, true, bondSlashed),
		ln(AccTreasury, debtToken, false, paidOut))
	if pos.Surplus.Sign() > 0 {
		// The solver forfeits the surplus: the tracked claim disappears while
		// the tokens stay at the venue.
		b.add("bond:liquidate:surplus", "surplus форсирован при ликвидации бонда", "",
			ln(AccSurplusAtVenue, collToken, false, pos.Surplus),
			ln(AccDueToSolvers, collToken, true, pos.Surplus))
	}

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	return pl, nil
}

func (p *Processor) planRefinance(pl planned, ev Event, pos *Position) (planned, error) {
	payload, _ := ev.Payload.(*RefinancePayload)
	if payload.NewCollateralIndex == nil || payload.NewDebtIndex == nil {
		return pl, fmt.Errorf("%w: refinance without indices", ErrUnknownState)
	}
	newPos := pos.clone()
	newPos.VenueID = payload.NewVenueID
	newPos.CollateralIndex = new(big.Int).Set(payload.NewCollateralIndex)
	newPos.DebtIndex = new(big.Int).Set(payload.NewDebtIndex)
	newPos.Data = append([]byte(nil), payload.Data...)
	// Refinance moves no money by itself: the preceding Accrue/Rebase events
	// already posted everything.
	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	return pl, nil
}

func (p *Processor) planEscape(pl planned, b *builder, ev Event, loan Loan, pos *Position) (planned, error) {
	payload, _ := ev.Payload.(*EscapePayload)
	if payload.VenueCollateral == nil || payload.VenueDebt == nil {
		return pl, fmt.Errorf("%w: escape without venue amounts", ErrUnknownState)
	}
	if pos.BondRequirement.Sign() != 0 {
		return pl, fmt.Errorf("%w: escape with open bond requirement", ErrUnknownState)
	}

	newPos := pos.clone()
	newPos.Collateral = new(big.Int)
	newPos.Debt = new(big.Int)
	newPos.FixedLeg = new(big.Int)
	newPos.FloatingLeg = new(big.Int)
	newPos.Surplus = new(big.Int)

	debtToken := ledger.Asset(loan.DebtToken)
	collToken := ledger.Asset(loan.CollateralToken)
	// The venue balance leaves to the receiver and the caller funds the venue
	// repayment: neither touches the module's treasury, so the tracked
	// positions unwind against their mirrors and the settlement account.
	mirror(b, "escape:collateral", "эвакуация: залог выведен",
		AccCollateralAtVenue, AccDueToBorrowers, collToken, new(big.Int).Neg(pos.Collateral))
	if pos.Surplus.Sign() > 0 {
		mirror(b, "escape:surplus", "эвакуация: surplus выведен",
			AccSurplusAtVenue, AccDueToSolvers, collToken, new(big.Int).Neg(pos.Surplus))
	}
	b.add("escape:debt", "эвакуация: долг venue закрыт", AccSettlement,
		ln(AccVenueDebt, debtToken, true, pos.Debt),
		ln(AccFloatingLeg, debtToken, true, pos.FloatingLeg),
		ln(AccFixedLegPayable, debtToken, true, pos.FixedLeg),
		ln(AccFixedLegReceivable, debtToken, false, pos.FixedLeg))

	pl.pod = normalize(ev.Pod)
	pl.touched = true
	pl.setPos = newPos
	pl.entries = b.entries
	return pl, nil
}

// consumeClaim removes the claim matching (token, account, amount) from the
// pending list and reports whether it was there. Used by the handlers whose
// Claimable log precedes their own event (see planRebase).
func consumeClaim(pending *[]claimDelta, want claimDelta) bool {
	for i, c := range *pending {
		if normalize(c.token) == normalize(want.token) &&
			normalize(c.account) == normalize(want.account) &&
			c.amount.Cmp(want.amount) == 0 {
			*pending = append((*pending)[:i], (*pending)[i+1:]...)
			return true
		}
	}
	return false
}

func (p *Processor) planClaimable(pl planned, ev Event, pending, booked *[]claimDelta) (planned, error) {
	payload, _ := ev.Payload.(*ClaimablePayload)
	if payload.Token == "" || payload.Account == "" || payload.Amount == nil || payload.Amount.Sign() == 0 {
		return pl, fmt.Errorf("%w: claimable without token/account/amount", ErrUnknownState)
	}
	// Swallow the claim a Rebase handler already booked together with its bond
	// write-off: the ledger line exists, only the state update would double.
	for i, c := range *booked {
		if normalize(c.token) == normalize(payload.Token) &&
			normalize(c.account) == normalize(payload.Account) &&
			c.amount.Cmp(payload.Amount) == 0 {
			*booked = append((*booked)[:i], (*booked)[i+1:]...)
			return pl, nil
		}
	}
	*pending = append(*pending, claimDelta{
		token:   normalize(payload.Token),
		account: normalize(payload.Account),
		amount:  new(big.Int).Set(payload.Amount),
	})
	return pl, nil
}

func (p *Processor) planClaim(pl planned, b *builder, ev Event) (planned, error) {
	payload, _ := ev.Payload.(*ClaimPayload)
	if payload.Token == "" || payload.OnBehalf == "" || payload.Amount == nil || payload.Amount.Sign() == 0 {
		return pl, fmt.Errorf("%w: claim without token/account/amount", ErrUnknownState)
	}
	token, account := normalize(payload.Token), normalize(payload.OnBehalf)
	pre := p.store.Claimable(token, account)
	if pre.Sign() == 0 {
		if p.vault != "" {
			pl.postSkip = true // claim of an account outside the indexed slice
			return pl, nil
		}
		return pl, fmt.Errorf("%w: claim of unknown claimable %s/%s", ErrClaimableUnderflow, token, account)
	}
	if _, err := checkedSub(pre, payload.Amount); err != nil {
		return pl, fmt.Errorf("%w: %s/%s has %s, claim %s",
			ErrClaimableUnderflow, token, account, pre.String(), payload.Amount.String())
	}

	// The claim must be debited from the account its claimable was credited
	// to — the same block-aware resolution the credit used (V6.2).
	acc := AccClaimablePool
	if rec := p.feeRecipientOf(b.tx.BlockNumber); rec != "" && account == rec {
		acc = feeAccountFor(rec)
	}
	asset := ledger.Asset(token)
	b.add("claim", fmt.Sprintf("вывод claimable %s", payload.Amount.String()), "",
		ln(acc, asset, true, payload.Amount),
		ln(AccTreasury, asset, false, payload.Amount))

	pl.claims = []claimMutation{{
		token: token, account: account, pre: pre,
		post: new(big.Int).Sub(pre, payload.Amount),
	}}
	pl.entries = b.entries
	return pl, nil
}

package iris

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

const (
	testChainID = uint64(1)
	yearSec     = uint64(31_536_000)
	baseTime    = uint64(1_700_000_000)

	tokenColl = "weth"
	tokenDebt = "usdc"
	podAddr   = "0xpod"
	borrower  = "0xborrower"
	solver    = "0xsolver"
	feeRCPT   = "0xfeerecipient"
)

func v(n int64) *big.Int { return big.NewInt(n) }

type fixture struct {
	engine *ledger.Engine
	proc   *Processor
	store  *Store
	wallet map[string]*big.Int // simulated balanceOf(iris) per token
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	engine, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine() error: %v", err)
	}
	store := NewStore()
	proc, err := NewProcessor(Config{
		Engine: engine,
		Store:  store,
		// Block-aware recipient (V6.2): this fixture has exactly one.
		FeeRecipientAt: func(uint64) string { return feeRCPT },
		ChainID:        testChainID,
	})
	if err != nil {
		t.Fatalf("NewProcessor() error: %v", err)
	}
	return &fixture{
		engine: engine,
		proc:   proc,
		store:  store,
		wallet: map[string]*big.Int{tokenColl: v(0), tokenDebt: v(0)},
	}
}

func (f *fixture) process(t *testing.T, tx Tx) {
	t.Helper()
	if err := f.proc.ProcessTx(context.Background(), tx); err != nil {
		t.Fatalf("ProcessTx(block %d) error: %v", tx.BlockNumber, err)
	}
	assertInvariants(t, f)
}

func walletAdd(f *fixture, token string, delta *big.Int) {
	f.wallet[token] = new(big.Int).Add(f.wallet[token], delta)
}

// doTake/process helpers keep the simulated balanceOf(iris) in sync with the
// postings BEFORE invariants run (the wallet receives the debt proceeds and
// the bond on take).
func (f *fixture) doTake(t *testing.T, tx Tx) {
	t.Helper()
	walletAdd(f, tokenDebt, v(500+60))
	f.process(t, tx)
}

// doRepay books the repay transaction: iris receives the repayment and pays
// the venue, and the surplus collateral lands in its wallet.
func (f *fixture) doRepay(t *testing.T, tx Tx) {
	t.Helper()
	walletAdd(f, tokenDebt, v(550-525))
	walletAdd(f, tokenColl, v(30))
	f.process(t, tx)
}

// assertInvariants is the per-batch checklist:
//   - VerifyAccountingEquation per token;
//   - Σ fields over all pods == ledger aggregates;
//   - bondRequirement != 0 => bond > 0;
//   - balanceOf(iris) >= Σ claimable + Σ bond.
func assertInvariants(t *testing.T, f *fixture) {
	t.Helper()
	if err := f.engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() = %v", err)
	}

	agg := f.store.Aggregates()
	tb := f.engine.TrialBalance()
	cells := func(acc ledger.AccountCode, token ledger.Asset) *big.Int {
		if m := tb[acc]; m != nil {
			if bal := m[ledger.Asset(token)]; bal != nil {
				return new(big.Int).Set(bal)
			}
		}
		return new(big.Int)
	}
	check := func(field string, acc ledger.AccountCode, want map[ledger.Asset]*big.Int) {
		for token, sum := range want {
			if got := cells(acc, token); got.Cmp(sum) != 0 {
				t.Fatalf("%s: ledger %s[%s] = %s, want Σ positions = %s",
					field, acc, token, got, sum)
			}
		}
		if m := tb[acc]; m != nil {
			for token, bal := range m {
				if _, known := want[token]; !known && bal.Sign() != 0 {
					t.Fatalf("%s: ledger %s[%s] = %s but positions store nothing for that token",
						field, acc, token, bal)
				}
			}
		}
	}

	check("collateral", AccCollateralAtVenue, agg.Collateral)
	check("collateral mirror", AccDueToBorrowers, agg.Collateral)
	check("surplus", AccSurplusAtVenue, agg.Surplus)
	check("surplus mirror", AccDueToSolvers, agg.Surplus)
	check("fixed leg", AccFixedLegPayable, agg.FixedLeg)
	check("fixed mirror", AccFixedLegReceivable, agg.FixedLeg)
	check("floating leg", AccFloatingLeg, agg.FloatingLeg)
	check("bond pool", AccBondPool, agg.Bond)
	check("venue debt", AccVenueDebt, agg.Debt)
	for token, sum := range agg.Claimable {
		// The fee recipient's share lives on its own liability (2150) since
		// V6.1 — pool + payable must still add up to Σ claimable.
		got := new(big.Int).Add(cells(AccClaimablePool, token), cells(AccFeeRecipientPayable, token))
		if got.Cmp(sum) != 0 {
			t.Fatalf("claimable[%s]: pool %s + fee payable %s = %s, want Σ = %s",
				token, cells(AccClaimablePool, token), cells(AccFeeRecipientPayable, token), got, sum)
		}
	}

	for pod, ps := range f.store.pods {
		if ps.pos.BondRequirement.Sign() != 0 && ps.pos.Bond.Sign() <= 0 {
			t.Fatalf("pod %s: bondRequirement %s != 0 but bond == 0",
				pod, ps.pos.BondRequirement)
		}
	}

	for token, balance := range f.wallet {
		asset := ledger.Asset(token)
		liabilities := new(big.Int)
		if c := agg.Claimable[asset]; c != nil {
			liabilities.Add(liabilities, c)
		}
		if b := agg.Bond[asset]; b != nil {
			liabilities.Add(liabilities, b)
		}
		if balance.Cmp(liabilities) < 0 {
			t.Fatalf("solvency[%s]: balanceOf(iris) %s < Σ claimable + Σ bond %s",
				token, balance, liabilities)
		}
	}
}

func takeTx(block uint64, ts uint64) Tx {
	return Tx{
		ChainID: testChainID, BlockNumber: block, BlockTimestamp: ts, TxHash: "0xtake",
		Events: []Event{{
			LogIndex: 0, Kind: KindTake, Pod: podAddr,
			Payload: &TakePayload{
				Quote: Quote{
					Borrower: borrower, Solver: solver, Blm: "0mblm",
					CollateralToken: tokenColl, DebtToken: tokenDebt,
					Collateral: v(1000), Debt: v(500),
					FixedRate: big.NewInt(1e17), Duration: new(big.Int).SetUint64(yearSec),
					OverdueRate: big.NewInt(5e16), OverduePeriod: v(604800),
					Bond: v(60), BondLltv: big.NewInt(8e17),
					VenueBitmap: v(3), VenueID: v(1),
				},
				CollateralIndex: p10(27), DebtIndex: p10(27),
				BondRequirement: v(50), Fee: 1000,
			},
		}},
	}
}

// accrueTx mirrors EventsLib.Accrue: bare deltas.
func accrueTx(block uint64, ts uint64, fixed, floating, surplus int64) Tx {
	return Tx{
		ChainID: testChainID, BlockNumber: block, BlockTimestamp: ts, TxHash: "0xaccrue",
		Events: []Event{{
			LogIndex: 0, Kind: KindAccrue, Pod: podAddr,
			Payload: &AccruePayload{
				NewCollateralIndex: p10(27),
				NewDebtIndex:       p10(27),
				FixedLeg:           v(fixed),
				FloatingLeg:        v(floating),
				Surplus:            v(surplus),
			},
		}},
	}
}

// repayTx mirrors the tail of iris.repay: the four _settleLegs Claimable
// events followed by Repay. At now == maturity no residual is added.
// fee is 10%, so performanceFee = floor(net/10) and surplusFee = floor(surplus/10).
func repayTx(block uint64, ts uint64) Tx {
	return Tx{
		ChainID: testChainID, BlockNumber: block, BlockTimestamp: ts, TxHash: "0xrepay",
		Events: []Event{
			{LogIndex: 0, Kind: KindClaimable, Payload: &ClaimablePayload{Token: tokenDebt, Account: solver, Amount: v(23)}},
			{LogIndex: 1, Kind: KindClaimable, Payload: &ClaimablePayload{Token: tokenDebt, Account: feeRCPT, Amount: v(2)}},
			{LogIndex: 2, Kind: KindClaimable, Payload: &ClaimablePayload{Token: tokenColl, Account: solver, Amount: v(27)}},
			{LogIndex: 3, Kind: KindClaimable, Payload: &ClaimablePayload{Token: tokenColl, Account: feeRCPT, Amount: v(3)}},
			{LogIndex: 4, Kind: KindRepay, Pod: podAddr,
				Payload: &RepayPayload{Repaid: v(550), BadBond: v(0)}},
		},
	}
}

// TestProcessorLifecycle runs take -> accrue -> repay -> claim end to end and
// checks the invariants after every batch, plus exact account balances.
func TestProcessorLifecycle(t *testing.T) {
	f := newFixture(t)

	// 1. Take: collateral 1000 weth, debt 500 usdc, bond 60 usdc.
	f.doTake(t, takeTx(1, baseTime))

	loan, pos, ok := f.store.Pod(podAddr)
	if !ok {
		t.Fatal("pod was not stored")
	}
	if pos.Collateral.Cmp(v(1000)) != 0 || pos.Debt.Cmp(v(500)) != 0 || pos.Bond.Cmp(v(60)) != 0 {
		t.Fatalf("position after take: %+v", pos)
	}
	if loan.Maturity != uint32(baseTime+yearSec) || loan.FixedRate != 1000 || loan.Fee != 1000 {
		t.Fatalf("loan after take: %+v", loan)
	}
	if got := f.engine.Balance(AccTreasury, tokenDebt); got.Cmp(v(560)) != 0 {
		t.Fatalf("treasury usdc = %s, want 560", got)
	}
	if got := f.engine.Balance(AccCollateralAtVenue, tokenColl); got.Cmp(v(1000)) != 0 {
		t.Fatalf("collateral = %s, want 1000", got)
	}

	// 2. Accrue deltas: fixed +50, floating +25, surplus +30.
	f.process(t, accrueTx(2, baseTime+yearSec, 50, 25, 30))
	_, pos, _ = f.store.Pod(podAddr)
	if pos.FixedLeg.Cmp(v(50)) != 0 || pos.FloatingLeg.Cmp(v(25)) != 0 || pos.Surplus.Cmp(v(30)) != 0 {
		t.Fatalf("legs after accrue: %+v", pos)
	}
	if pos.LastUpdate != uint32(baseTime+yearSec) {
		t.Fatalf("lastUpdate = %d, want %d", pos.LastUpdate, baseTime+yearSec)
	}
	if got := f.engine.Balance(AccVenueInterest, tokenDebt); got.Cmp(v(-25)) != 0 {
		t.Fatalf("venue interest expense = %s, want -25", got)
	}

	// 3. Repay at maturity: settled claims, treasury keeps the cash.
	journalBefore := f.engine.LastEntryID()
	f.doRepay(t, repayTx(3, baseTime+yearSec))
	if f.engine.LastEntryID() <= journalBefore {
		t.Fatal("repay posted no entries")
	}

	_, pos, _ = f.store.Pod(podAddr)
	if pos.Debt.Sign() != 0 || pos.FixedLeg.Sign() != 0 || pos.FloatingLeg.Sign() != 0 || pos.Surplus.Sign() != 0 {
		t.Fatalf("legs after repay must be zero: %+v", pos)
	}
	if pos.Bond.Cmp(v(60)) != 0 || pos.BondRequirement.Sign() != 0 {
		t.Fatalf("bond after repay: bond=%s requirement=%s", pos.Bond, pos.BondRequirement)
	}
	if pos.Collateral.Cmp(v(1000)) != 0 {
		t.Fatalf("repay must not touch collateral, got %s", pos.Collateral)
	}
	// Exact account balances after the settlement.
	exact := []struct {
		acc   ledger.AccountCode
		token string
		want  int64
	}{
		{AccTreasury, tokenDebt, 585}, // 500 + 60 bond + 25 net cash
		{AccTreasury, tokenColl, 30},  // surplus received
		{AccVenueDebt, tokenDebt, 0},  // principal extinguished
		{AccFloatingLeg, tokenDebt, 0},
		{AccFixedLegPayable, tokenDebt, 0},
		{AccFixedLegReceivable, tokenDebt, 0},
		{AccBondPool, tokenDebt, 60},      // untouched (negativeNet == 0)
		{AccClaimablePool, tokenDebt, 23}, // solver net after fee
		{AccClaimablePool, tokenColl, 27}, // solver surplus after fee
		// The fee recipient's share: accrued, NOT claimed (Claim = 0), so it is
		// a payable (2150), not income (3100) — V6.1.
		{AccFeeRecipientPayable, tokenDebt, 2}, // performance fee
		{AccFeeRecipientPayable, tokenColl, 3}, // surplus fee
		{AccSettlement, tokenDebt, 525},        // venue debt relief booked
		{AccDonation, tokenDebt, 0},            // badBond == 0
		{AccSurplusAtVenue, tokenColl, 0},
		{AccDueToSolvers, tokenColl, 0},
		{AccCollateralAtVenue, tokenColl, 1000},
	}
	for _, c := range exact {
		if got := f.engine.Balance(c.acc, ledger.Asset(c.token)); got.Cmp(v(c.want)) != 0 {
			t.Fatalf("%s[%s] = %s, want %d", c.acc, c.token, got, c.want)
		}
	}

	// 4. Claim pays out the solver's collateral claimable.
	walletAdd(f, tokenColl, v(-27))
	f.process(t, Tx{
		ChainID: testChainID, BlockNumber: 4, BlockTimestamp: baseTime + yearSec, TxHash: "0xclaim",
		Events: []Event{{
			LogIndex: 0, Kind: KindClaim,
			Payload: &ClaimPayload{Token: tokenColl, OnBehalf: solver, Receiver: solver, Amount: v(27)},
		}},
	})
	if got := f.store.Claimable(tokenColl, solver); got.Sign() != 0 {
		t.Fatalf("claimable after claim = %s, want 0", got)
	}
}

// A transaction is atomic: a failing event rolls back the state changes of
// the earlier events of the same transaction and books nothing.
func TestProcessTxAtomicity(t *testing.T) {
	f := newFixture(t)
	f.doTake(t, takeTx(1, baseTime))

	balBefore := f.engine.TrialBalance()
	journalBefore := f.engine.LastEntryID()
	_, posBefore, _ := f.store.Pod(podAddr)

	err := f.proc.ProcessTx(context.Background(), Tx{
		ChainID: testChainID, BlockNumber: 2, BlockTimestamp: baseTime, TxHash: "0xbad",
		Events: []Event{
			{LogIndex: 0, Kind: KindSupplyCollateral, Pod: podAddr,
				Payload: &AmountPayload{Amount: v(100)}},
			{LogIndex: 1, Kind: KindWithdrawCollateral, Pod: podAddr,
				Payload: &AmountPayload{Amount: v(5000)}}, // more than tracked: underflow
		},
	})
	if !errors.Is(err, ErrUnderflow) {
		t.Fatalf("ProcessTx() = %v, want %v", err, ErrUnderflow)
	}
	if f.engine.LastEntryID() != journalBefore {
		t.Fatalf("journal changed: %d != %d", f.engine.LastEntryID(), journalBefore)
	}
	if !reflectDeepTrial(f.engine.TrialBalance(), balBefore) {
		t.Fatal("balances changed after a failed transaction")
	}
	_, posAfter, _ := f.store.Pod(podAddr)
	if posAfter.Collateral.Cmp(posBefore.Collateral) != 0 {
		t.Fatalf("collateral changed: %s != %s", posAfter.Collateral, posBefore.Collateral)
	}
	assertInvariants(t, f)
}

func reflectDeepTrial(a, b ledger.TrialBalance) bool {
	if len(a) != len(b) {
		return false
	}
	for acc, cells := range a {
		other, ok := b[acc]
		if !ok || len(cells) != len(other) {
			return false
		}
		for token, bal := range cells {
			o, ok := other[token]
			if !ok || bal.Cmp(o) != 0 {
				return false
			}
		}
	}
	return true
}

// Replaying the same transaction is rejected by the store-level guard.
func TestProcessTxDuplicate(t *testing.T) {
	f := newFixture(t)
	tx := takeTx(1, baseTime)
	f.doTake(t, tx)

	err := f.proc.ProcessTx(context.Background(), tx)
	if !errors.Is(err, ErrDuplicateTx) {
		t.Fatalf("ProcessTx(replay) = %v, want %v", err, ErrDuplicateTx)
	}
	assertInvariants(t, f)
}

// A zero-dt accrual (0 wei deltas) books nothing at all: no ledger error, no
// journal growth — the entries are filtered before PostBatch.
func TestAccrueZeroDeltasSkipped(t *testing.T) {
	f := newFixture(t)
	f.doTake(t, takeTx(1, baseTime))

	before := f.engine.LastEntryID()
	f.process(t, accrueTx(2, baseTime, 0, 0, 0)) // dt == 0 in the same block
	if f.engine.LastEntryID() != before {
		t.Fatalf("journal grew by a zero accrual: %d != %d", f.engine.LastEntryID(), before)
	}
	_, pos, _ := f.store.Pod(podAddr)
	if pos.FixedLeg.Sign() != 0 || pos.FloatingLeg.Sign() != 0 || pos.Surplus.Sign() != 0 {
		t.Fatalf("zero accrual changed the legs: %+v", pos)
	}
}

// Validation of the mandatory context happens before anything is touched.
func TestProcessTxContextValidation(t *testing.T) {
	f := newFixture(t)

	tests := []struct {
		name string
		tx   Tx
		want error
	}{
		{"missing tx hash", Tx{ChainID: 1, BlockNumber: 1, BlockTimestamp: baseTime}, ErrContextRequired},
		{"missing chain", Tx{BlockNumber: 1, BlockTimestamp: baseTime, TxHash: "0x"}, ErrContextRequired},
		{"missing block", Tx{ChainID: 1, BlockTimestamp: baseTime, TxHash: "0x"}, ErrContextRequired},
		{"missing timestamp", Tx{ChainID: 1, BlockNumber: 1, TxHash: "0x"}, ErrContextRequired},
		{"unordered logs", Tx{
			ChainID: 1, BlockNumber: 1, BlockTimestamp: baseTime, TxHash: "0x",
			Events: []Event{
				{LogIndex: 5, Kind: KindClaimable, Payload: &ClaimablePayload{Token: tokenDebt, Account: solver, Amount: v(1)}},
				{LogIndex: 2, Kind: KindClaimable, Payload: &ClaimablePayload{Token: tokenDebt, Account: solver, Amount: v(1)}},
			},
		}, ErrEventOrder},
		{"payload mismatch", Tx{
			ChainID: 1, BlockNumber: 1, BlockTimestamp: baseTime, TxHash: "0x",
			Events: []Event{{LogIndex: 0, Kind: KindTake, Pod: podAddr, Payload: &RepayPayload{}}},
		}, ErrPayloadMismatch},
		{"pod scoped event without pod", Tx{
			ChainID: 1, BlockNumber: 1, BlockTimestamp: baseTime, TxHash: "0x",
			Events: []Event{{LogIndex: 0, Kind: KindRepay, Payload: &RepayPayload{}}},
		}, ErrContextRequired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := f.proc.ProcessTx(context.Background(), tt.tx); !errors.Is(err, tt.want) {
				t.Fatalf("ProcessTx() = %v, want %v", err, tt.want)
			}
		})
	}
	if f.engine.LastEntryID() != 0 {
		t.Fatal("validation failures must not touch the ledger")
	}
}

// Collateral and bond movements are mirror/treasury pairs.
func TestCollateralAndBondMoves(t *testing.T) {
	f := newFixture(t)
	f.doTake(t, takeTx(1, baseTime))

	f.process(t, Tx{ChainID: testChainID, BlockNumber: 2, BlockTimestamp: baseTime, TxHash: "0xsc",
		Events: []Event{{LogIndex: 0, Kind: KindSupplyCollateral, Pod: podAddr,
			Payload: &AmountPayload{Amount: v(200)}}}})
	f.process(t, Tx{ChainID: testChainID, BlockNumber: 3, BlockTimestamp: baseTime, TxHash: "0xwc",
		Events: []Event{{LogIndex: 0, Kind: KindWithdrawCollateral, Pod: podAddr,
			Payload: &AmountPayload{Amount: v(100)}}}})
	f.process(t, Tx{ChainID: testChainID, BlockNumber: 4, BlockTimestamp: baseTime, TxHash: "0xsb",
		Events: []Event{{LogIndex: 0, Kind: KindSupplyBond, Pod: podAddr,
			Payload: &AmountPayload{Amount: v(40)}}}})
	walletAdd(f, tokenDebt, v(40))
	f.process(t, Tx{ChainID: testChainID, BlockNumber: 5, BlockTimestamp: baseTime, TxHash: "0xwb",
		Events: []Event{{LogIndex: 0, Kind: KindWithdrawBond, Pod: podAddr,
			Payload: &AmountPayload{Amount: v(10)}}}})
	walletAdd(f, tokenDebt, v(-10))

	_, pos, _ := f.store.Pod(podAddr)
	if pos.Collateral.Cmp(v(1100)) != 0 || pos.Bond.Cmp(v(90)) != 0 {
		t.Fatalf("collateral=%s bond=%s, want 1100/90", pos.Collateral, pos.Bond)
	}
	if got := f.engine.Balance(AccBondPool, tokenDebt); got.Cmp(v(90)) != 0 {
		t.Fatalf("bond pool = %s, want 90", got)
	}
}

// fakeIndices is a deterministic IndicesProvider for valuation tests.
type fakeIndices struct {
	collateral *big.Int
	debt       *big.Int
	err        error
}

func (f fakeIndices) Indices(context.Context, string, Loan, Position, time.Time) (*big.Int, *big.Int, error) {
	return f.collateral, f.debt, f.err
}

// BalancesAt replays _accrueLegsView virtually up to the requested timestamp
// without mutating the engine.
func TestBalancesAtVirtualAccrual(t *testing.T) {
	f := newFixture(t)
	f.doTake(t, takeTx(1, baseTime))

	target := time.Unix(int64(baseTime+yearSec/2), 0).UTC()
	idx := fakeIndices{collateral: mul(p10(27), 11, 10), debt: mul(p10(27), 105, 100)}

	trial, err := f.proc.BalancesAt(context.Background(), target, idx, false)
	if err != nil {
		t.Fatalf("BalancesAt() error: %v", err)
	}
	loan, pos, _ := f.store.Pod(podAddr)
	legs, err := AccrueLegsView(loan, *pos, uint32(target.Unix()), idx.collateral, idx.debt)
	if err != nil {
		t.Fatalf("AccrueLegsView() error: %v", err)
	}

	// The overlay must equal engine balance + virtual delta, engine untouched.
	engineBefore := f.engine.TrialBalance()
	get := func(trial ledger.TrialBalance, acc ledger.AccountCode, token ledger.Asset) *big.Int {
		if m := trial[acc]; m != nil && m[token] != nil {
			return m[token]
		}
		return new(big.Int)
	}
	gotFloating := get(trial, AccFloatingLeg, tokenDebt)
	wantFloating := new(big.Int).Add(get(engineBefore, AccFloatingLeg, tokenDebt), legs.FloatingLeg)
	if gotFloating.Cmp(wantFloating) != 0 {
		t.Fatalf("floating leg at ts = %s, want %s", gotFloating, wantFloating)
	}
	gotFixed := get(trial, AccFixedLegPayable, tokenDebt)
	wantFixed := new(big.Int).Add(get(engineBefore, AccFixedLegPayable, tokenDebt), legs.FixedLeg)
	if gotFixed.Cmp(wantFixed) != 0 {
		t.Fatalf("fixed leg at ts = %s, want %s", gotFixed, wantFixed)
	}
	gotSurplus := get(trial, AccSurplusAtVenue, tokenColl)
	wantSurplus := new(big.Int).Add(get(engineBefore, AccSurplusAtVenue, tokenColl), legs.Surplus)
	if gotSurplus.Cmp(wantSurplus) != 0 {
		t.Fatalf("surplus at ts = %s, want %s", gotSurplus, wantSurplus)
	}
	// A debit DECREASES the equity cell: venue interest must move down.
	gotInterest := get(trial, AccVenueInterest, tokenDebt)
	wantInterest := new(big.Int).Sub(get(engineBefore, AccVenueInterest, tokenDebt), legs.FloatingLeg)
	if gotInterest.Cmp(wantInterest) != 0 {
		t.Fatalf("venue interest (equity) at ts = %s, want %s", gotInterest, wantInterest)
	}
	if legs.FloatingLeg.Sign() == 0 || legs.FixedLeg.Sign() == 0 || legs.Surplus.Sign() == 0 {
		t.Fatalf("expected non-zero virtual accrual, got %+v", legs)
	}

	// includeResidual adds the interest through maturity on top.
	withResidual, err := f.proc.BalancesAt(context.Background(), target, idx, true)
	if err != nil {
		t.Fatalf("BalancesAt(residual) error: %v", err)
	}
	settlement, err := SettleLegs(loan, *pos, uint32(target.Unix()))
	if err != nil {
		t.Fatalf("SettleLegs() error: %v", err)
	}
	if settlement.Residual.Sign() <= 0 {
		t.Fatal("expected a positive residual before maturity")
	}
	fixedWithResidual := new(big.Int).Add(wantFixed, settlement.Residual)
	if get(withResidual, AccFixedLegPayable, tokenDebt).Cmp(fixedWithResidual) != 0 {
		t.Fatalf("fixed leg with residual = %s, want %s",
			get(withResidual, AccFixedLegPayable, tokenDebt), fixedWithResidual)
	}

	// The engine was never mutated by the valuation read path.
	if !reflectDeepTrial(f.engine.TrialBalance(), engineBefore) {
		t.Fatal("BalancesAt mutated the engine")
	}

	// A failing indices provider surfaces as an error, engine untouched.
	failing := fakeIndices{err: errors.New("oracle down")}
	if _, err := f.proc.BalancesAt(context.Background(), target, failing, false); err == nil {
		t.Fatal("BalancesAt() with a failing provider = nil, want error")
	}
	if !reflectDeepTrial(f.engine.TrialBalance(), engineBefore) {
		t.Fatal("failed BalancesAt mutated the engine")
	}
}

// Reorg: reverse the entries of the reorged blocks, restore the pods and
// replay the canonical chain with the very same transaction — the released
// idempotency keys make that possible.
func TestReorgRollbackAndReplay(t *testing.T) {
	f := newFixture(t)
	f.doTake(t, takeTx(1, baseTime))
	f.process(t, accrueTx(2, baseTime+yearSec, 50, 25, 30))
	f.doRepay(t, repayTx(3, baseTime+yearSec))

	journalBefore := f.engine.LastEntryID()
	reorgTs := time.Unix(int64(baseTime+yearSec+600), 0)

	reversed, err := f.proc.Reorg(context.Background(), 3, reorgTs, "reorg at 3")
	if err != nil {
		t.Fatalf("Reorg() error: %v", err)
	}
	if reversed == 0 {
		t.Fatal("Reorg() reversed nothing")
	}
	if err := f.engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("VerifyAccountingEquation() after reorg = %v", err)
	}
	if journalBefore == f.engine.LastEntryID() {
		t.Fatal("reversals were not posted")
	}

	// The store is back to the state after block 2.
	_, pos, ok := f.store.Pod(podAddr)
	if !ok {
		t.Fatal("pod disappeared on reorg")
	}
	if pos.Debt.Cmp(v(500)) != 0 || pos.FixedLeg.Cmp(v(50)) != 0 ||
		pos.FloatingLeg.Cmp(v(25)) != 0 || pos.Surplus.Cmp(v(30)) != 0 {
		t.Fatalf("position after reorg = %+v, want the post-accrue state", pos)
	}
	if got := f.store.Claimable(tokenDebt, solver); got.Sign() != 0 {
		t.Fatalf("claimable after reorg = %s, want 0", got)
	}
	// Ledger agrees with the rolled-back store.
	if got := f.engine.Balance(AccVenueDebt, tokenDebt); got.Cmp(v(500)) != 0 {
		t.Fatalf("venue debt after reorg = %s, want 500", got)
	}
	if got := f.engine.Balance(AccClaimablePool, tokenDebt); got.Sign() != 0 {
		t.Fatalf("claimable pool after reorg = %s, want 0", got)
	}
	if got := f.engine.Balance(AccTreasury, tokenDebt); got.Cmp(v(560)) != 0 {
		t.Fatalf("treasury after reorg = %s, want 560", got)
	}

	// Replay the canonical chain: the same transaction must be accepted
	// because reversing released its idempotency keys. (The simulated wallet
	// is not rolled back here — in a real indexer it would be rebuilt from
	// the canonical chain together with the store.)
	f.doRepay(t, repayTx(3, baseTime+yearSec))
	_, pos, _ = f.store.Pod(podAddr)
	if pos.Debt.Sign() != 0 || pos.FixedLeg.Sign() != 0 {
		t.Fatalf("position after replay = %+v, want the settled state", pos)
	}

	// A reorg of a block with nothing indexed is a no-op.
	n, err := f.proc.Reorg(context.Background(), 999, reorgTs, "empty")
	if err != nil || n != 0 {
		t.Fatalf("Reorg(999) = (%d, %v), want (0, nil)", n, err)
	}
}

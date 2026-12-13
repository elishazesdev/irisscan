//go:build integration

package integration

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

const (
	yearSecs = int64(31_536_000)
	daySecs  = int64(86_400)

	wethDec = 18
	usdcDec = 6

	chainID = uint64(1)

	tokenWETH = ledger.Asset("weth")
	tokenUSDC = ledger.Asset("usdc")

	feeRecipient = "0xfeerecipient"
	solverAddr   = "0xsolver"
	borrowerAddr = "0xborrower"

	startTime = int64(1_700_000_000)
)

func decimalsOf(asset ledger.Asset) int {
	if asset == tokenUSDC {
		return usdcDec
	}
	return wethDec
}

func exp10(n int64) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(n), nil)
}

func bigI(v int64) *big.Int { return big.NewInt(v) }

func usdc(x int64) *big.Int { return new(big.Int).Mul(big.NewInt(x), exp10(usdcDec)) }
func weth(x int64) *big.Int { return new(big.Int).Mul(big.NewInt(x), exp10(wethDec)) }

func fmtUnits(amount *big.Int, decimals int) string {
	if amount == nil {
		return "0"
	}
	sign := ""
	v := new(big.Int).Set(amount)
	if v.Sign() < 0 {
		sign = "-"
		v.Abs(v)
	}
	scale := exp10(int64(decimals))
	whole := new(big.Int).Div(v, scale)
	frac := new(big.Int).Mod(v, scale)
	return fmt.Sprintf("%s%s.%0*d", sign, whole.String(), decimals, frac)
}

type mockVenue struct {
	start          time.Time
	startCollIndex *big.Int
	startDebtIndex *big.Int
	collRateWad    *big.Int // annual collateral yield, WAD
	debtRateWad    *big.Int // annual borrow rate, WAD
	price36        *big.Int // collateral price in debt units, 1e36 scale
}

func newMockVenue() *mockVenue {
	// 1500 USDC per WETH: (1500 * 10^usdcDec) * 1e36 / 10^wethDec = 1.5e27
	price := new(big.Int).Mul(big.NewInt(1500), exp10(usdcDec))
	price.Mul(price, exp10(36))
	price.Div(price, exp10(wethDec))

	return &mockVenue{
		start:          time.Unix(startTime, 0),
		startCollIndex: exp10(27),
		startDebtIndex: exp10(27),
		collRateWad:    new(big.Int).Mul(bigI(3), exp10(16)), // 3%
		debtRateWad:    new(big.Int).Mul(bigI(5), exp10(16)), // 5%
		price36:        price,
	}
}

// indexAt = startIdx + startIdx * rate * elapsed / (SECONDS_PER_YEAR * WAD)
func (m *mockVenue) indexAt(startIdx, rateWad *big.Int, ts time.Time) *big.Int {
	elapsed := bigI(ts.Unix() - m.start.Unix())
	growth := new(big.Int).Mul(startIdx, rateWad)
	growth.Mul(growth, elapsed)
	growth.Div(growth, new(big.Int).Mul(bigI(yearSecs), exp10(18)))
	return new(big.Int).Add(startIdx, growth)
}

// Indices implements iris.IndicesProvider.
func (m *mockVenue) Indices(_ context.Context, _ string, _ iris.Loan, _ iris.Position, ts time.Time) (*big.Int, *big.Int, error) {
	return m.indexAt(m.startCollIndex, m.collRateWad, ts),
		m.indexAt(m.startDebtIndex, m.debtRateWad, ts),
		nil
}

type harness struct {
	t         *testing.T
	engine    *ledger.Engine
	proc      *iris.Processor
	venue     *mockVenue
	wallet    map[ledger.Asset]*big.Int // simulated balanceOf(iris)
	pods      []string
	nextBlock uint64
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	engine, err := iris.NewEngine()
	if err != nil {
		t.Fatalf("iris.NewEngine() error: %v", err)
	}
	proc, err := iris.NewProcessor(iris.Config{
		Engine: engine,
		// Block-aware recipient (V6.2): this harness has exactly one.
		FeeRecipientAt: func(uint64) string { return feeRecipient },
		ChainID:        chainID,
	})
	if err != nil {
		t.Fatalf("iris.NewProcessor() error: %v", err)
	}
	return &harness{
		t:         t,
		engine:    engine,
		proc:      proc,
		venue:     newMockVenue(),
		wallet:    map[ledger.Asset]*big.Int{tokenWETH: bigI(0), tokenUSDC: bigI(0)},
		nextBlock: 100,
	}
}

func (h *harness) at(day int64) time.Time {
	return time.Unix(startTime+day*daySecs, 0).UTC()
}

func (h *harness) block() uint64 {
	h.nextBlock++
	return h.nextBlock
}

func (h *harness) store() *iris.Store { return h.proc.Store() }

func (h *harness) pos(pod string) *iris.Position {
	h.t.Helper()
	_, pos, ok := h.store().Pod(pod)
	if !ok {
		h.t.Fatalf("pod %s not found", pod)
	}
	return pos
}

func (h *harness) loan(pod string) iris.Loan {
	h.t.Helper()
	loan, _, ok := h.store().Pod(pod)
	if !ok {
		h.t.Fatalf("pod %s not found", pod)
	}
	return loan
}

func (h *harness) claimable(token ledger.Asset, account string) *big.Int {
	return h.store().Claimable(string(token), account)
}

// txAt packs events into a transaction, assigning LogIndex in order — the way
// a log decoder would hand them over.
func txAt(block uint64, ts time.Time, hash string, events ...iris.Event) iris.Tx {
	for i := range events {
		events[i].LogIndex = uint(i)
	}
	return iris.Tx{
		ChainID:        chainID,
		BlockNumber:    block,
		BlockTimestamp: uint64(ts.Unix()),
		TxHash:         hash,
		Events:         events,
	}
}

// run processes one transaction, then checks every invariant and dumps the
// new journal entries — this is the pipeline itself.
func (h *harness) run(tx iris.Tx) {
	h.t.Helper()
	if err := h.proc.ProcessTx(context.Background(), tx); err != nil {
		h.t.Fatalf("ProcessTx(%s, block %d) error: %v", tx.TxHash, tx.BlockNumber, err)
	}
	h.checkInvariants()
}

// accrueEvents builds the Accrue log(s) the contract would emit before an
// action: the deltas come from the contract's own _accrueLegsView over the
// mock venue's indices.
func (h *harness) accrueEvents(pod string, ts time.Time) []iris.Event {
	h.t.Helper()
	loan, pos, ok := h.store().Pod(pod)
	if !ok {
		h.t.Fatalf("pod %s not found", pod)
	}
	now := uint32(ts.Unix())
	if pos.LastUpdate == 0 || now <= pos.LastUpdate {
		return nil // _accrueLegs early-returns, no event
	}
	collIdx, debtIdx, err := h.venue.Indices(context.Background(), pod, loan, *pos, ts)
	if err != nil {
		h.t.Fatalf("venue indices error: %v", err)
	}
	legs, err := iris.AccrueLegsView(loan, *pos, now, collIdx, debtIdx)
	if err != nil {
		h.t.Fatalf("AccrueLegsView() error: %v", err)
	}
	return []iris.Event{{
		Kind: iris.KindAccrue,
		Pod:  pod,
		Payload: &iris.AccruePayload{
			NewCollateralIndex: collIdx,
			NewDebtIndex:       debtIdx,
			FixedLeg:           legs.FixedLeg,
			FloatingLeg:        legs.FloatingLeg,
			Surplus:            legs.Surplus,
		},
	}}
}

// pendingAccrual returns the position as it would be right after the next
// accrual at ts (a local copy — eth_call semantics).
func (h *harness) pendingAccrual(pod string, ts time.Time) (iris.Loan, *iris.Position) {
	h.t.Helper()
	loan := h.loan(pod)
	pos := h.pos(pod)
	now := uint32(ts.Unix())
	if pos.LastUpdate == 0 || now <= pos.LastUpdate {
		return loan, pos
	}
	collIdx, debtIdx, err := h.venue.Indices(context.Background(), pod, loan, *pos, ts)
	if err != nil {
		h.t.Fatalf("venue indices error: %v", err)
	}
	legs, err := iris.AccrueLegsView(loan, *pos, now, collIdx, debtIdx)
	if err != nil {
		h.t.Fatalf("AccrueLegsView() error: %v", err)
	}
	pos.CollateralIndex = collIdx
	pos.DebtIndex = debtIdx
	pos.FixedLeg = new(big.Int).Add(pos.FixedLeg, legs.FixedLeg)
	pos.FloatingLeg = new(big.Int).Add(pos.FloatingLeg, legs.FloatingLeg)
	pos.Surplus = new(big.Int).Add(pos.Surplus, legs.Surplus)
	pos.LastUpdate = now
	return loan, pos
}

// takeParams is a realistic quote: borrow USDC against WETH collateral with a
// solver bond.
type takeParams struct {
	pod             string
	collateral      *big.Int // weth wei
	debt            *big.Int // usdc units
	bond            *big.Int // usdc units
	bondRequirement *big.Int // usdc units
	fixedRateWad    *big.Int // e.g. 8e16 == 8% APR
	overdueRateWad  *big.Int // e.g. 2e17 == 20% APR
	bondLltvWad     *big.Int // e.g. 9e17 == 90%
	durationSecs    int64
	overduePeriod   int64
	fee             uint16 // contract fee, already /BP (1000 == 10%)
}

func (h *harness) take(p takeParams, ts time.Time) {
	h.t.Helper()
	quote := iris.Quote{
		Borrower: borrowerAddr, Solver: solverAddr, Blm: "0mblm",
		CollateralToken: string(tokenWETH), DebtToken: string(tokenUSDC),
		Collateral: p.collateral, Debt: p.debt,
		FixedRate: p.fixedRateWad, Duration: bigI(p.durationSecs),
		OverdueRate: p.overdueRateWad, OverduePeriod: bigI(p.overduePeriod),
		Bond: p.bond, BondLltv: p.bondLltvWad,
		VenueBitmap: bigI(3), VenueID: bigI(1),
	}
	collIdx, debtIdx, err := h.venue.Indices(context.Background(), p.pod, iris.Loan{}, iris.Position{}, ts)
	if err != nil {
		h.t.Fatalf("venue indices error: %v", err)
	}
	// The debt proceeds and the bond land in the iris contract wallet.
	h.wallet[tokenUSDC] = new(big.Int).Add(h.wallet[tokenUSDC], new(big.Int).Add(p.debt, p.bond))
	h.pods = append(h.pods, p.pod)

	h.run(txAt(h.block(), ts, "0xtake", iris.Event{
		Kind: iris.KindTake,
		Pod:  p.pod,
		Payload: &iris.TakePayload{
			Quote:           quote,
			CollateralIndex: collIdx,
			DebtIndex:       debtIdx,
			BondRequirement: p.bondRequirement,
			Fee:             p.fee,
		},
	}))
}

// supplyCollateral: the borrower tops up the pledge — the contract emits
// Accrue first (and Rebase only when the venue moved, which it did not here).
func (h *harness) supplyCollateral(pod string, amount *big.Int, ts time.Time) {
	h.t.Helper()
	events := h.accrueEvents(pod, ts)
	events = append(events, iris.Event{
		Kind: iris.KindSupplyCollateral, Pod: pod,
		Payload: &iris.AmountPayload{Amount: amount},
	})
	h.run(txAt(h.block(), ts, "0xsupply-coll", events...))
}

// supplyBond: the solver tops up their bond. The contract does NOT accrue
// here — this is a pure cash-in of the debt token.
func (h *harness) supplyBond(pod string, amount *big.Int, ts time.Time) {
	h.t.Helper()
	h.wallet[tokenUSDC] = new(big.Int).Add(h.wallet[tokenUSDC], amount)
	h.run(txAt(h.block(), ts, "0xsupply-bond", iris.Event{
		Kind: iris.KindSupplyBond, Pod: pod,
		Payload: &iris.AmountPayload{Amount: amount},
	}))
}

// withdrawBond: the solver pulls the bond back out; the contract accrues first
// and only allows the withdrawal while the bond stays healthy.
func (h *harness) withdrawBond(pod string, amount *big.Int, ts time.Time) {
	h.t.Helper()
	loan, pos := h.pendingAccrual(pod, ts) // health is checked post-accrual
	if err := checkHealth(loan, *pos, amount); err != nil {
		h.t.Fatalf("withdrawBond would revert on chain: %v", err)
	}

	h.wallet[tokenUSDC] = new(big.Int).Sub(h.wallet[tokenUSDC], amount)
	events := h.accrueEvents(pod, ts)
	events = append(events, iris.Event{
		Kind: iris.KindWithdrawBond, Pod: pod,
		Payload: &iris.AmountPayload{Amount: amount},
	})
	h.run(txAt(h.block(), ts, "0xwithdraw-bond", events...))
}

// checkHealth mirrors the contract's require(bond >= requirement &&
// isHealthyBond) after subtracting the withdrawal.
func checkHealth(loan iris.Loan, pos iris.Position, amount *big.Int) error {
	if new(big.Int).Sub(pos.Bond, amount).Cmp(pos.BondRequirement) < 0 {
		return fmt.Errorf("bond would drop below bondRequirement")
	}
	after := pos // struct copy; Bond below is replaced, not mutated
	after.Bond = new(big.Int).Sub(pos.Bond, amount)
	healthy, err := iris.IsHealthyBond(loan, after)
	if err != nil {
		return err
	}
	if !healthy {
		return fmt.Errorf("bond would be unhealthy (drawdown above bondLltv)")
	}
	return nil
}

// repay builds and processes the exact log sequence of iris.repay:
// [Accrue?] [Claimable x N from _settleLegs] [Repay].
func (h *harness) repay(pod string, ts time.Time) *iris.RepayPayload {
	h.t.Helper()
	events := h.accrueEvents(pod, ts)
	loan, pos := h.pendingAccrual(pod, ts)

	// _settleLegs: residual through maturity and the fee split, in the exact
	// emission order of the contract.
	settle, err := iris.SettleLegs(loan, *pos, uint32(ts.Unix()))
	if err != nil {
		h.t.Fatalf("SettleLegs() error: %v", err)
	}
	addClaim := func(token ledger.Asset, account string, amount *big.Int) {
		if amount.Sign() == 0 {
			return
		}
		events = append(events, iris.Event{
			Kind: iris.KindClaimable,
			Payload: &iris.ClaimablePayload{
				Token: string(token), Account: account, Amount: amount,
			},
		})
	}
	addClaim(tokenUSDC, solverAddr, settle.ClaimSolverDebt)
	addClaim(tokenWETH, solverAddr, settle.ClaimSolverCollat)
	addClaim(tokenUSDC, feeRecipient, settle.ClaimFeeDebt)
	addClaim(tokenWETH, feeRecipient, settle.ClaimFeeCollat)

	negativeNet := iris.ZeroFloorSub(pos.FloatingLeg, settle.FixedLeg)
	badBond := iris.ZeroFloorSub(negativeNet, pos.Bond)
	repaid := new(big.Int).Add(new(big.Int).Add(pos.Debt, settle.FixedLeg), badBond)
	venueOut := new(big.Int).Add(pos.Debt, pos.FloatingLeg)

	h.wallet[tokenUSDC] = new(big.Int).Add(h.wallet[tokenUSDC], repaid)
	h.wallet[tokenUSDC] = new(big.Int).Sub(h.wallet[tokenUSDC], venueOut)
	h.wallet[tokenWETH] = new(big.Int).Add(h.wallet[tokenWETH], pos.Surplus)

	payload := &iris.RepayPayload{Repaid: repaid, BadBond: badBond}
	events = append(events, iris.Event{
		Kind: iris.KindRepay, Pod: pod, Payload: payload,
	})
	h.run(txAt(h.block(), ts, "0xrepay", events...))
	return payload
}

// claim mirrors iris.claim: a pure payout, no accrual. The tx hash is derived
// from the block so several claims in one test never collide on keys.
func (h *harness) claim(token ledger.Asset, account string, amount *big.Int) {
	h.t.Helper()
	block := h.block()
	h.wallet[token] = new(big.Int).Sub(h.wallet[token], amount)
	h.run(txAt(block, time.Unix(startTime, 0).UTC(), fmt.Sprintf("0xclaim-%d", block), iris.Event{
		Kind: iris.KindClaim,
		Payload: &iris.ClaimPayload{
			Token: string(token), OnBehalf: account, Receiver: account, Amount: amount,
		},
	}))
}

func (h *harness) checkInvariants() {
	h.t.Helper()

	// 1. Assets == Liabilities + Equity for every token.
	if err := h.engine.VerifyAccountingEquation(); err != nil {
		h.t.Fatalf("VerifyAccountingEquation() = %v", err)
	}

	// 2. Σ fields over all pods == ledger aggregates.
	agg := h.store().Aggregates()
	tb := h.engine.TrialBalance()
	cells := func(acc ledger.AccountCode, token ledger.Asset) *big.Int {
		if m := tb[acc]; m != nil {
			if bal := m[token]; bal != nil {
				return new(big.Int).Set(bal)
			}
		}
		return new(big.Int)
	}
	check := func(field string, acc ledger.AccountCode, want map[ledger.Asset]*big.Int) {
		for token, sum := range want {
			if got := cells(acc, token); got.Cmp(sum) != 0 {
				h.t.Fatalf("%s: %s[%s] = %s, want Σ positions = %s", field, acc, token, got, sum)
			}
		}
		if m := tb[acc]; m != nil {
			for token, bal := range m {
				if _, known := want[token]; !known && bal.Sign() != 0 {
					h.t.Fatalf("%s: %s[%s] = %s but positions store nothing", field, acc, token, bal)
				}
			}
		}
	}
	check("collateral", iris.AccCollateralAtVenue, agg.Collateral)
	check("collateral mirror", iris.AccDueToBorrowers, agg.Collateral)
	check("surplus", iris.AccSurplusAtVenue, agg.Surplus)
	check("surplus mirror", iris.AccDueToSolvers, agg.Surplus)
	check("fixed leg", iris.AccFixedLegPayable, agg.FixedLeg)
	check("fixed mirror", iris.AccFixedLegReceivable, agg.FixedLeg)
	check("floating leg", iris.AccFloatingLeg, agg.FloatingLeg)
	check("bond pool", iris.AccBondPool, agg.Bond)
	check("venue debt", iris.AccVenueDebt, agg.Debt)
	for token, sum := range agg.Claimable {
		got := new(big.Int).Add(cells(iris.AccClaimablePool, token), cells(iris.AccFeeRecipientPayable, token))
		if got.Cmp(sum) != 0 {
			h.t.Fatalf("claimable[%s]: pool %s + fee payable %s = %s, want Σ = %s", token,
				cells(iris.AccClaimablePool, token), cells(iris.AccFeeRecipientPayable, token), got, sum)
		}
	}

	// 3. bondRequirement != 0 => bond > 0, per pod.
	for _, pod := range h.pods {
		_, pos, ok := h.store().Pod(pod)
		if !ok {
			continue
		}
		if pos.BondRequirement.Sign() != 0 && pos.Bond.Sign() <= 0 {
			h.t.Fatalf("pod %s: bondRequirement %s != 0 but bond == 0", pod, pos.BondRequirement)
		}
	}

	// 4. Solvency: balanceOf(iris) >= Σ claimable + Σ bond per token.
	for token, balance := range h.wallet {
		liabilities := new(big.Int)
		if c := agg.Claimable[token]; c != nil {
			liabilities.Add(liabilities, c)
		}
		if b := agg.Bond[token]; b != nil {
			liabilities.Add(liabilities, b)
		}
		if balance.Cmp(liabilities) < 0 {
			h.t.Fatalf("solvency[%s]: balanceOf(iris) %s < Σ claimable + Σ bond %s",
				token, balance, liabilities)
		}
	}
}

func sortedTokens(cells map[ledger.Asset]*big.Int) []ledger.Asset {
	tokens := make([]ledger.Asset, 0, len(cells))
	for token := range cells {
		tokens = append(tokens, token)
	}
	sort.Slice(tokens, func(i, j int) bool { return tokens[i] < tokens[j] })
	return tokens
}

// assertEq fails the test when got != want.
func (h *harness) assertEq(got, want *big.Int) {
	h.t.Helper()
	if got == nil || got.Cmp(want) != 0 {
		h.t.Fatalf("%s; want %s", got, want)
	}
}

//go:build integration

package integration

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
	"github.com/elishazesdev/irisscan/internal/balance/valuation"
)

func TestBorrowPipeline(t *testing.T) {
	h := newHarness(t)
	pod := "0xpod-borrow"
	ctx := context.Background()

	h.take(takeParams{
		pod:             pod,
		collateral:      weth(10),
		debt:            usdc(15_000),
		bond:            usdc(1_500),
		bondRequirement: usdc(1_200),
		fixedRateWad:    bigI(8e16), // 8% APR
		overdueRateWad:  bigI(2e17), // 20%
		bondLltvWad:     bigI(9e17), // 90%
		durationSecs:    90 * daySecs,
		overduePeriod:   7 * daySecs,
		fee:             1000, // 10% net
	}, h.at(0))

	h.assertEq(h.engine.Balance(iris.AccCollateralAtVenue, tokenWETH), weth(10))
	h.assertEq(h.engine.Balance(iris.AccVenueDebt, tokenUSDC), usdc(15_000))
	h.assertEq(h.engine.Balance(iris.AccBondPool, tokenUSDC), usdc(1_500))
	h.assertEq(h.engine.Balance(iris.AccTreasury, tokenUSDC), usdc(16_500))
	h.assertEq(h.engine.Balance(iris.AccDueToBorrowers, tokenWETH), weth(10))

	h.supplyCollateral(pod, weth(2), h.at(30))

	elapsed := bigI(30 * daySecs)
	// fixed = debt * (elapsed * fixedRate * BP) / (SECONDS_PER_YEAR * WAD)
	fixedNum := new(big.Int).Mul(elapsed, bigI(800)) // 800 == 8% / BP
	fixedNum.Mul(fixedNum, iris.BP)
	expectedFixed := new(big.Int).Div(
		new(big.Int).Mul(usdc(15_000), fixedNum),
		new(big.Int).Mul(bigI(yearSecs), iris.WAD))

	// floating = debt * (idx30 - idx0) / idx0  (compound on debt + stored)
	idx0 := exp10(27)
	debtGrowth := new(big.Int).Sub(h.venue.indexAt(h.venue.startDebtIndex, h.venue.debtRateWad, h.at(30)), idx0)
	expectedFloating := new(big.Int).Div(new(big.Int).Mul(usdc(15_000), debtGrowth), idx0)

	collGrowth := new(big.Int).Sub(h.venue.indexAt(h.venue.startCollIndex, h.venue.collRateWad, h.at(30)), idx0)
	expectedSurplus := new(big.Int).Div(new(big.Int).Mul(weth(10), collGrowth), idx0)

	pos := h.pos(pod)
	h.assertEq(pos.FixedLeg, expectedFixed)
	h.assertEq(pos.FloatingLeg, expectedFloating)
	h.assertEq(pos.Surplus, expectedSurplus)
	h.assertEq(pos.Collateral, weth(12))
	if pos.LastUpdate != uint32(h.at(30).Unix()) {
		t.Fatalf("lastUpdate = %d, want %d", pos.LastUpdate, h.at(30).Unix())
	}

	engineBefore := h.engine.TrialBalance()
	trial, err := h.proc.BalancesAt(ctx, h.at(45), h.venue, false)
	if err != nil {
		t.Fatalf("BalancesAt() error: %v", err)
	}
	cell := func(tb ledger.TrialBalance, acc ledger.AccountCode, token ledger.Asset) *big.Int {
		if m := tb[acc]; m != nil && m[token] != nil {
			return m[token]
		}
		return new(big.Int)
	}
	debtIdx30 := h.venue.indexAt(h.venue.startDebtIndex, h.venue.debtRateWad, h.at(30))
	debtIdx45 := h.venue.indexAt(h.venue.startDebtIndex, h.venue.debtRateWad, h.at(45))

	virtualFloating := new(big.Int).Div(
		new(big.Int).Mul(new(big.Int).Add(pos.Debt, pos.FloatingLeg), new(big.Int).Sub(debtIdx45, debtIdx30)),
		debtIdx30)
	wantFloating45 := new(big.Int).Add(pos.FloatingLeg, virtualFloating)
	h.assertEq(cell(trial, iris.AccFloatingLeg, tokenUSDC), wantFloating45)

	pricer := valuation.StaticPricer{Prices: map[ledger.Asset]valuation.Price{
		tokenWETH: {Value: valuation.WadPrice(1500), Decimals: wethDec},
		tokenUSDC: {Value: valuation.WadPrice(1), Decimals: usdcDec},
	}}
	val, err := valuation.New(h.engine, pricer, valuation.Config{
		Numeraire: "USD",
		Balances:  h.proc.BalancesFunc(h.venue, false),
	})
	if err != nil {
		t.Fatalf("valuation.New() error: %v", err)
	}
	report, err := val.Report(ctx, h.at(45))
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	collPos, ok := report.Position(iris.AccCollateralAtVenue, tokenWETH)
	if !ok {
		t.Fatal("collateral position not found")
	}
	h.assertEq(collPos.Value, valuation.WadPrice(18_000))
	if report.Residual.Sign() != 0 {
		t.Fatalf("Residual = %s, want 0", report.Residual)
	}

	if !sameTrial(h.engine.TrialBalance(), engineBefore) {
		t.Fatal("valuation read mutated the engine")
	}

	payload := h.repay(pod, h.at(60))

	storedFixed := new(big.Int).Mul(expectedFixed, bigI(2))
	debtIdx60 := h.venue.indexAt(h.venue.startDebtIndex, h.venue.debtRateWad, h.at(60))
	floatingIncrement := new(big.Int).Div(
		new(big.Int).Mul(new(big.Int).Add(usdc(15_000), expectedFloating), new(big.Int).Sub(debtIdx60, debtIdx30)),
		debtIdx30)
	floatingTotal := new(big.Int).Add(expectedFloating, floatingIncrement)
	// 2) residual = debt * (maturity - now) * fixedRate * BP / (year * WAD)
	toMaturity := bigI(30 * daySecs)
	resNum := new(big.Int).Mul(toMaturity, bigI(800))
	resNum.Mul(resNum, iris.BP)
	residual := new(big.Int).Div(
		new(big.Int).Mul(usdc(15_000), resNum),
		new(big.Int).Mul(bigI(yearSecs), iris.WAD))
	fixedTotal := new(big.Int).Add(storedFixed, residual)

	// 3) net and fee 10%
	net := new(big.Int).Sub(fixedTotal, floatingTotal)
	if net.Sign() <= 0 {
		t.Fatalf("net = %s: fixed should greater than floating", net)
	}
	fixedFeeRate := new(big.Int).Mul(bigI(1000), iris.BP) // _fee = loan.fee * BP = 1e17 = 10%
	fee := new(big.Int).Div(new(big.Int).Mul(net, fixedFeeRate), iris.WAD)
	expectedSolverClaim := new(big.Int).Sub(net, fee)

	h.assertEq(h.claimable(tokenUSDC, solverAddr), expectedSolverClaim)
	h.assertEq(h.claimable(tokenUSDC, feeRecipient), fee)
	h.assertEq(h.engine.Balance(iris.AccFeeRecipientPayable, tokenUSDC), fee)
	h.assertEq(h.engine.Balance(iris.AccClaimablePool, tokenUSDC), expectedSolverClaim)
	h.assertEq(payload.Repaid, new(big.Int).Add(usdc(15_000), fixedTotal))

	pos = h.pos(pod)
	if pos.Debt.Sign() != 0 || pos.FixedLeg.Sign() != 0 || pos.FloatingLeg.Sign() != 0 || pos.Surplus.Sign() != 0 {
		t.Fatalf("legs should be zero: %+v", pos)
	}
	if pos.BondRequirement.Sign() != 0 {
		t.Fatalf("bondRequirement = %s, want 0", pos.BondRequirement)
	}

	solverClaim := new(big.Int).Set(expectedSolverClaim)
	h.claim(tokenUSDC, solverAddr, solverClaim)
	h.assertEq(h.claimable(tokenUSDC, solverAddr), bigI(0))

	feeClaim := new(big.Int).Set(fee)
	h.claim(tokenUSDC, feeRecipient, feeClaim)
	h.assertEq(h.claimable(tokenUSDC, feeRecipient), bigI(0))
	h.assertEq(h.engine.Balance(iris.AccFeeRecipientPayable, tokenUSDC), bigI(0))

	if err := h.engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("final verify: %v", err)
	}
}

func fmtWadUSD(v *big.Int) string {
	return new(big.Int).Div(new(big.Int).Set(v), exp10(18)).String() + " USD"
}

func sameTrial(a, b ledger.TrialBalance) bool {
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

func TestBorrowPipelineRejectsForeignContext(t *testing.T) {
	h := newHarness(t)
	err := h.proc.ProcessTx(context.Background(), iris.Tx{ChainID: chainID})
	if !errors.Is(err, iris.ErrContextRequired) {
		t.Fatalf("ProcessTx() = %v, want %v", err, iris.ErrContextRequired)
	}
}

//go:build integration

package integration

import (
	"math/big"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
)

func TestSolverPipeline_BondSupplyAndClaim(t *testing.T) {
	h := newHarness(t)
	pod := "0xpod-solver"

	h.take(takeParams{
		pod:             pod,
		collateral:      weth(5),
		debt:            usdc(4_000),
		bond:            usdc(1_000),
		bondRequirement: usdc(800),
		fixedRateWad:    bigI(8e16), // 8% APR
		overdueRateWad:  bigI(2e17),
		bondLltvWad:     bigI(9e17),
		durationSecs:    60 * daySecs,
		overduePeriod:   7 * daySecs,
		fee:             1000, // 10%
	}, h.at(0))
	h.assertEq(h.engine.Balance(iris.AccBondPool, tokenUSDC), usdc(1_000))
	h.assertEq(h.engine.Balance(iris.AccTreasury, tokenUSDC), usdc(5_000))

	journalBefore := h.engine.LastEntryID()
	h.supplyBond(pod, usdc(500), h.at(0).Add(time.Hour))
	if h.engine.LastEntryID() != journalBefore+1 {
		t.Fatalf("supplyBond = %d entries, want 1 (without accrue)", h.engine.LastEntryID()-journalBefore)
	}
	h.assertEq(h.engine.Balance(iris.AccBondPool, tokenUSDC), usdc(1_500))
	h.assertEq(h.engine.Balance(iris.AccTreasury, tokenUSDC), usdc(5_500))

	h.withdrawBond(pod, usdc(300), h.at(20))
	pos := h.pos(pod)
	h.assertEq(pos.Bond, usdc(1_200))
	if pos.FixedLeg.Sign() <= 0 || pos.FloatingLeg.Sign() <= 0 || pos.Surplus.Sign() <= 0 {
		t.Fatalf("expected not zero legs: %+v", pos)
	}
	h.assertEq(h.engine.Balance(iris.AccBondPool, tokenUSDC), usdc(1_200))

	h.repay(pod, h.at(40))

	f20Num := new(big.Int).Mul(bigI(20*daySecs), bigI(800))
	f20Num.Mul(f20Num, iris.BP)
	f20 := new(big.Int).Div(
		new(big.Int).Mul(usdc(4_000), f20Num),
		new(big.Int).Mul(bigI(yearSecs), iris.WAD))
	fixedTotal := new(big.Int).Mul(f20, bigI(3))

	idx0 := exp10(27)
	idx20 := h.venue.indexAt(h.venue.startDebtIndex, h.venue.debtRateWad, h.at(20))
	idx40 := h.venue.indexAt(h.venue.startDebtIndex, h.venue.debtRateWad, h.at(40))
	fl20 := new(big.Int).Div(new(big.Int).Mul(usdc(4_000), new(big.Int).Sub(idx20, idx0)), idx0)
	flIncrement40 := new(big.Int).Div(
		new(big.Int).Mul(new(big.Int).Add(usdc(4_000), fl20), new(big.Int).Sub(idx40, idx20)),
		idx20)
	floatingTotal := new(big.Int).Add(fl20, flIncrement40)

	net := new(big.Int).Sub(fixedTotal, floatingTotal)
	if net.Sign() <= 0 {
		t.Fatalf("net = %s: fixed 8 and floating 5 net should be positive", net.String())
	}
	fixedFeeRate := new(big.Int).Mul(bigI(1000), iris.BP) // _fee = loan.fee * BP = 1e17 = 10%
	fee := new(big.Int).Div(new(big.Int).Mul(net, fixedFeeRate), iris.WAD)
	solverUSDC := new(big.Int).Sub(net, fee)

	collIdx0 := idx0
	collIdx20 := h.venue.indexAt(h.venue.startCollIndex, h.venue.collRateWad, h.at(20))
	collIdx40 := h.venue.indexAt(h.venue.startCollIndex, h.venue.collRateWad, h.at(40))
	sur20 := new(big.Int).Div(new(big.Int).Mul(weth(5), new(big.Int).Sub(collIdx20, collIdx0)), collIdx0)
	surIncrement40 := new(big.Int).Div(
		new(big.Int).Mul(new(big.Int).Add(weth(5), sur20), new(big.Int).Sub(collIdx40, collIdx20)),
		collIdx20)
	surplus := new(big.Int).Add(sur20, surIncrement40)
	surplusFee := new(big.Int).Div(new(big.Int).Mul(surplus, fixedFeeRate), iris.WAD)
	solverWETH := new(big.Int).Sub(surplus, surplusFee)

	h.assertEq(h.claimable(tokenUSDC, solverAddr), solverUSDC)
	h.assertEq(h.claimable(tokenUSDC, feeRecipient), fee)
	h.assertEq(h.claimable(tokenWETH, solverAddr), solverWETH)
	h.assertEq(h.claimable(tokenWETH, feeRecipient), surplusFee)
	h.assertEq(h.engine.Balance(iris.AccFeeRecipientPayable, tokenUSDC), fee)
	h.assertEq(h.engine.Balance(iris.AccFeeRecipientPayable, tokenWETH), surplusFee)
	h.assertEq(h.engine.Balance(iris.AccClaimablePool, tokenUSDC), solverUSDC)

	h.claim(tokenUSDC, solverAddr, new(big.Int).Set(solverUSDC))
	h.claim(tokenUSDC, feeRecipient, new(big.Int).Set(fee))
	h.claim(tokenWETH, solverAddr, new(big.Int).Set(solverWETH))
	h.claim(tokenWETH, feeRecipient, new(big.Int).Set(surplusFee))

	h.assertEq(h.claimable(tokenUSDC, solverAddr), bigI(0))
	h.assertEq(h.claimable(tokenUSDC, feeRecipient), bigI(0))
	h.assertEq(h.claimable(tokenWETH, solverAddr), bigI(0))
	h.assertEq(h.claimable(tokenWETH, feeRecipient), bigI(0))
	h.assertEq(h.engine.Balance(iris.AccFeeRecipientPayable, tokenUSDC), bigI(0))
	h.assertEq(h.engine.Balance(iris.AccFeeRecipientPayable, tokenWETH), bigI(0))

	if err := h.engine.VerifyAccountingEquation(); err != nil {
		t.Fatalf("final verify: %v", err)
	}
}

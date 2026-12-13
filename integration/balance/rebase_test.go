//go:build integration

package integration

import (
	"math/big"
	"testing"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
)

func assertPosEq(t *testing.T, name string, got, want *big.Int) {
	t.Helper()
	if got == nil || got.Cmp(want) != 0 {
		t.Fatalf("position.%s = %s, want %s", name, got, want)
	}
}

func TestRebasePipeline_VenueLiquidation(t *testing.T) {
	h := newHarness(t)
	h.venue.debtRateWad = new(big.Int).Mul(bigI(25), exp10(16))
	pod := "0xpod-rebase"

	h.take(takeParams{
		pod:             pod,
		collateral:      weth(10),
		debt:            usdc(5_000),
		bond:            usdc(1_500),
		bondRequirement: usdc(1_200),
		fixedRateWad:    bigI(8e16), // 8%
		overdueRateWad:  bigI(2e17),
		bondLltvWad:     bigI(9e17),
		durationSecs:    90 * daySecs,
		overduePeriod:   7 * daySecs,
		fee:             1000,
	}, h.at(0))

	h.supplyCollateral(pod, weth(1), h.at(10))
	pos := h.pos(pod)
	if pos.FixedLeg.Sign() <= 0 || pos.FloatingLeg.Sign() <= 0 {
		t.Fatalf("legs should not be zero: %+v", pos)
	}

	venueCollateral, venueDebt := weth(4), bigI(0)
	res, err := iris.RebaseCalc(h.loan(pod), *pos, venueCollateral, venueDebt, h.venue.price36)
	if err != nil {
		t.Fatalf("RebaseCalc() error: %v", err)
	}
	if !res.Liquidation {
		t.Fatal("expected liquidation")
	}
	if res.BadDebt.Sign() != 0 {
		t.Fatalf("badDebt -> venueDebt == 0 not expected, got %s", res.BadDebt)
	}
	if res.ClaimableBorrower.Sign() <= 0 {
		t.Fatalf("expected zero bond in borrower claimable, got %s", res.ClaimableBorrower)
	}
	if res.NewFixedLeg.Sign() != 0 {
		t.Fatalf("overpaid (%s) should repay fixed leg (%s)",
			res.Overpaid, res.NewFixedLeg)
	}

	events := []iris.Event{{
		Kind: iris.KindRebase, Pod: pod,
		Payload: &iris.RebasePayload{
			NewCollateral:   res.NewCollateral,
			NewDebt:         res.NewDebt,
			NewFixedLeg:     res.NewFixedLeg,
			NewBond:         res.NewBond,
			VenueCollateral: venueCollateral,
			VenueDebt:       venueDebt,
			BadDebt:         res.BadDebt,
		},
	}}
	events = append(events, iris.Event{
		Kind: iris.KindClaimable,
		Payload: &iris.ClaimablePayload{
			Token: string(tokenUSDC), Account: borrowerAddr, Amount: res.ClaimableBorrower,
		},
	})
	h.run(txAt(h.block(), h.at(10), "0xrebase", events...))

	newPos := h.pos(pod)
	assertPosEq(t, "collateral", newPos.Collateral, res.NewCollateral)
	assertPosEq(t, "debt", newPos.Debt, res.NewDebt)
	assertPosEq(t, "fixedLeg", newPos.FixedLeg, res.NewFixedLeg)
	assertPosEq(t, "bond", newPos.Bond, res.NewBond)
	assertPosEq(t, "floatingLeg", newPos.FloatingLeg, res.NewFloatingLeg)
	assertPosEq(t, "surplus", newPos.Surplus, res.NewSurplus)
	assertPosEq(t, "bondRequirement", newPos.BondRequirement, res.NewBondRequirement)

	h.assertEq(h.claimable(tokenUSDC, borrowerAddr), res.ClaimableBorrower)
	h.assertEq(newPos.BondRequirement, bigI(0))
	h.assertEq(h.engine.Balance(iris.AccBondPool, tokenUSDC), res.NewBond)

	remaining := new(big.Int).Set(newPos.Bond)
	h.withdrawBond(pod, remaining, h.at(11))
	h.assertEq(h.engine.Balance(iris.AccBondPool, tokenUSDC), bigI(0))
	h.assertEq(h.wallet[tokenUSDC], new(big.Int).Sub(usdc(6_500), remaining))
}

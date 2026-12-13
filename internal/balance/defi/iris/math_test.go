package iris

import (
	"errors"
	"math/big"
	"testing"
)

func i(v int64) *big.Int { return big.NewInt(v) }

func p10(n int64) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(n), nil)
}

func eq(t *testing.T, name string, got, want *big.Int) {
	t.Helper()
	if got == nil || got.Cmp(want) != 0 {
		t.Fatalf("%s = %s, want %s", name, got, want)
	}
}

func mustAccrue(t *testing.T, loan Loan, pos Position, now uint32, collIdx, debtIdx *big.Int) Legs {
	t.Helper()
	legs, err := AccrueLegsView(loan, pos, now, collIdx, debtIdx)
	if err != nil {
		t.Fatalf("AccrueLegsView() error: %v", err)
	}
	return legs
}

func baseLoan(maturity uint32) Loan {
	return Loan{
		Maturity:      maturity,
		OverduePeriod: 604800,
		FixedRate:     1000, // 10% APR
		OverdueRate:   2000, // 20% APR
		BondLltv:      8000, // 80%
		Fee:           0,
	}
}

// TestAccrueLegsViewCompounding mirrors InterestUnitTest.testAccrueLegsViewCompounding
// exactly: fixed accrues simple on principal, the floating leg compounds on
// (debt + stored floating) and the surplus on (collateral + stored surplus).
func TestAccrueLegsViewCompounding(t *testing.T) {
	const base = 1000
	loan := baseLoan(base + 2*31_536_000) // 2 years out
	pos := Position{
		Debt:            i(1_000_000),
		Collateral:      p10(18),
		FixedLeg:        i(500_000),
		FloatingLeg:     i(200_000),
		Surplus:         new(big.Int).Mul(i(3), p10(17)), // 0.3e18
		BondRequirement: i(1),
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
		LastUpdate:      base,
	}

	legs := mustAccrue(t, loan, pos, base+31_536_000, mul(p10(27), 12, 10), mul(p10(27), 15, 10))
	// fixed: 10% of 1e6 over a year
	eq(t, "fixed delta", legs.FixedLeg, i(100_000))
	// floating: (1e6 + 0.2e6) * (1.5e27/1e27 - 1) = 0.6e6
	eq(t, "floating delta", legs.FloatingLeg, i(600_000))
	// surplus: (1e18 + 0.3e18) * (1.2e27/1e27 - 1) = 0.26e18
	eq(t, "surplus delta", legs.Surplus, new(big.Int).Mul(i(26), p10(16)))
}

// mul(x, num, den) = x * num / den — helper for index fixtures like 1.2e27.
func mul(x *big.Int, num, den int64) *big.Int {
	return new(big.Int).Div(new(big.Int).Mul(x, big.NewInt(num)), big.NewInt(den))
}

// TestAccrueLegsViewOverdue mirrors testAccrueLegsViewOverdue: when lastUpdate
// is already past maturity the overdue window starts at max(maturity,
// lastUpdate), so the post-maturity window is never double-counted.
func TestAccrueLegsViewOverdue(t *testing.T) {
	const year = 31_536_000
	base := uint32(10 * year)
	loan := baseLoan(base - year) // maturity a full year before lastUpdate
	pos := Position{
		Debt:            i(1_000_000),
		Collateral:      new(big.Int),
		BondRequirement: i(1),
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
		LastUpdate:      base,
	}

	legs := mustAccrue(t, loan, pos, base+year, p10(27), p10(27))
	// 10% base + 20% overdue of 1e6 over one year = 0.3e6 (0.4e6 would mean
	// the overdue window was counted from maturity).
	eq(t, "fixed delta", legs.FixedLeg, i(300_000))
	eq(t, "floating delta", legs.FloatingLeg, i(0))
	eq(t, "surplus delta", legs.Surplus, i(0))
}

// TestAccrueLegsViewZeroDebt: a zero-debt position accrues no fixed, overdue
// or floating interest while the surplus still accrues on the collateral.
func TestAccrueLegsViewZeroDebt(t *testing.T) {
	const year = 31_536_000
	const base = 5000
	loan := baseLoan(base) // already matured
	loan.FixedRate = 10_000
	loan.OverdueRate = 10_000
	pos := Position{
		Debt:            i(0),
		Collateral:      p10(18),
		BondRequirement: i(1),
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
		LastUpdate:      base,
	}

	legs := mustAccrue(t, loan, pos, base+year, mul(p10(27), 12, 10), mul(p10(27), 15, 10))
	eq(t, "fixed delta", legs.FixedLeg, i(0))
	eq(t, "floating delta", legs.FloatingLeg, i(0))
	eq(t, "surplus delta", legs.Surplus, new(big.Int).Mul(i(2), p10(17))) // 1e18 * 20%
}

// TestAccrueLegsViewResolvedLoan: bondRequirement == 0 freezes surplus
// accrual while the debt legs keep running.
func TestAccrueLegsViewResolvedLoan(t *testing.T) {
	const year = 31_536_000
	const base = 7000
	loan := baseLoan(base + 2*year)
	pos := Position{
		Debt:            i(1_000_000),
		Collateral:      p10(18),
		Surplus:         new(big.Int).Mul(i(7), p10(17)),
		BondRequirement: i(0), // resolved
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
		LastUpdate:      base,
	}

	legs := mustAccrue(t, loan, pos, base+year, mul(p10(27), 12, 10), mul(p10(27), 15, 10))
	eq(t, "fixed delta", legs.FixedLeg, i(100_000))
	eq(t, "floating delta", legs.FloatingLeg, i(500_000))
	eq(t, "surplus delta frozen", legs.Surplus, i(0))
}

// dt == 0 (same block) short-circuits: no legs accrue even though the venue
// indices have moved. The same applies to a position that was never created.
func TestAccrueLegsViewZeroElapsed(t *testing.T) {
	const base = 9000
	loan := baseLoan(base + 31_536_000)
	pos := Position{
		Debt:            i(1_000_000),
		Collateral:      p10(18),
		BondRequirement: i(1),
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
		LastUpdate:      base,
	}

	legs := mustAccrue(t, loan, pos, base, mul(p10(27), 9, 1), mul(p10(27), 9, 1))
	eq(t, "fixed", legs.FixedLeg, i(0))
	eq(t, "floating", legs.FloatingLeg, i(0))
	eq(t, "surplus", legs.Surplus, i(0))

	// no loan: lastUpdate == 0
	noLoan := Position{Debt: i(1_000_000), CollateralIndex: p10(27), DebtIndex: p10(27)}
	legs = mustAccrue(t, loan, noLoan, base+yearSeconds(), p10(28), p10(28))
	eq(t, "fixed (no loan)", legs.FixedLeg, i(0))
	eq(t, "floating (no loan)", legs.FloatingLeg, i(0))
	eq(t, "surplus (no loan)", legs.Surplus, i(0))
}

func yearSeconds() uint32 { return 31_536_000 }

// TestAccrueLegsViewDustRoundsToZero: a tiny principal over a tiny dt floors
// to exactly 0 wei — the accrual deltas are integers and never fractionary.
func TestAccrueLegsViewDustRoundsToZero(t *testing.T) {
	const base = 100
	loan := baseLoan(base + 10_000_000)
	loan.FixedRate = 1 // 1 BP-unit ≈ 0.0001%
	pos := Position{
		Debt:            i(1), // 1 wei
		Collateral:      i(1),
		BondRequirement: i(1),
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
		LastUpdate:      base,
	}
	legs := mustAccrue(t, loan, pos, base+10, mul(p10(27), 1000000001, 1000000000), mul(p10(27), 1000000001, 1000000000))
	eq(t, "fixed dust", legs.FixedLeg, i(0))
	eq(t, "floating dust", legs.FloatingLeg, i(0))
	eq(t, "surplus dust", legs.Surplus, i(0))
}

func TestSettleLegsResidual(t *testing.T) {
	const year = 31_536_000

	t.Run("before maturity adds residual on principal", func(t *testing.T) {
		loan := baseLoan(1000 + year/2) // half a year out
		pos := Position{Debt: i(1_000_000), FixedLeg: i(500_000), FloatingLeg: i(0), Surplus: i(0)}

		s, err := SettleLegs(loan, pos, 1000)
		if err != nil {
			t.Fatalf("SettleLegs() error: %v", err)
		}
		// 1e6 * 10% * 0.5y = 0.05e6
		eq(t, "residual", s.Residual, i(50_000))
		eq(t, "fixed leg", s.FixedLeg, i(550_000))
		eq(t, "net", s.Net, i(550_000))
		eq(t, "claim to solver", s.ClaimSolverDebt, i(550_000))
		eq(t, "performance fee", s.PerformanceFee, i(0))
	})

	t.Run("at maturity no residual", func(t *testing.T) {
		loan := baseLoan(1000 + year)
		pos := Position{Debt: i(1_000_000), FixedLeg: i(500_000)}

		s, err := SettleLegs(loan, pos, 1000+year) // now == maturity
		if err != nil {
			t.Fatalf("SettleLegs() error: %v", err)
		}
		eq(t, "residual", s.Residual, i(0))
		eq(t, "fixed leg", s.FixedLeg, i(500_000))
		eq(t, "claim to solver", s.ClaimSolverDebt, i(500_000))
	})

	t.Run("fee split", func(t *testing.T) {
		loan := baseLoan(1000 + year/2)
		loan.Fee = 1000 // 10%
		pos := Position{
			Debt:        i(1_000_000),
			FixedLeg:    i(500_000),
			FloatingLeg: i(100_000),
			Surplus:     i(300_000),
		}

		s, err := SettleLegs(loan, pos, 1000)
		if err != nil {
			t.Fatalf("SettleLegs() error: %v", err)
		}
		eq(t, "fixed leg", s.FixedLeg, i(550_000))
		eq(t, "net", s.Net, i(450_000)) // 550k - 100k
		eq(t, "performance fee", s.PerformanceFee, i(45_000))
		eq(t, "claim to solver (debt)", s.ClaimSolverDebt, i(405_000))
		eq(t, "claim to feeRecipient (debt)", s.ClaimFeeDebt, i(45_000))
		eq(t, "surplus fee", s.SurplusFee, i(30_000))
		eq(t, "claim to solver (coll)", s.ClaimSolverCollat, i(270_000))
		eq(t, "claim to feeRecipient (coll)", s.ClaimFeeCollat, i(30_000))
	})
}

// TestIsHealthyBondRounding pins the single mulDivUp of the protocol:
// drawdown = ceil(negativeNet * WAD / bond), exactly one wei above the floor.
func TestIsHealthyBondRounding(t *testing.T) {
	up, err := MulDivUp(i(1), WAD, i(3))
	if err != nil {
		t.Fatalf("MulDivUp() error: %v", err)
	}
	down, err := MulDivDown(i(1), WAD, i(3))
	if err != nil {
		t.Fatalf("MulDivDown() error: %v", err)
	}
	eq(t, "ceil(1e18/3)", up, new(big.Int).Add(new(big.Int).Div(p10(18), i(3)), i(1)))
	eq(t, "floor(1e18/3)", down, new(big.Int).Div(p10(18), i(3)))
	if up.Cmp(down) == 0 {
		t.Fatal("mulDivUp must differ from mulDivDown for a non-divisible value")
	}

	t.Run("healthy", func(t *testing.T) {
		loan := baseLoan(0)
		pos := Position{BondRequirement: i(1), FixedLeg: i(100), FloatingLeg: i(100), Bond: i(1000)}
		ok, err := IsHealthyBond(loan, pos)
		if err != nil || !ok {
			t.Fatalf("IsHealthyBond() = (%v, %v), want (true, nil)", ok, err)
		}
	})

	t.Run("unhealthy", func(t *testing.T) {
		loan := baseLoan(0)
		pos := Position{
			BondRequirement: i(1),
			FixedLeg:        i(0),
			FloatingLeg:     new(big.Int).Mul(i(9), p10(17)),
			Bond:            p10(18),
		}
		ok, err := IsHealthyBond(loan, pos)
		if err != nil || ok {
			t.Fatalf("IsHealthyBond() = (%v, %v), want (false, nil)", ok, err)
		}
	})

	t.Run("zero bond with open requirement reverts", func(t *testing.T) {
		loan := baseLoan(0)
		pos := Position{BondRequirement: i(1), FloatingLeg: i(10), FixedLeg: i(0), Bond: i(0)}
		if _, err := IsHealthyBond(loan, pos); !errors.Is(err, ErrDivByZero) {
			t.Fatalf("IsHealthyBond() = %v, want %v", err, ErrDivByZero)
		}
	})
}

func TestRebaseCalcLiquidation(t *testing.T) {
	loan := baseLoan(1 << 30)
	pos := Position{
		Collateral:      i(1000),
		Debt:            i(500),
		Bond:            i(100),
		BondRequirement: i(100),
		FixedLeg:        i(30),
		FloatingLeg:     i(50),
		Surplus:         i(100),
		CollateralIndex: p10(27),
		DebtIndex:       p10(27),
	}
	price := p10(36) // 1:1

	r, err := RebaseCalc(loan, pos, i(600), i(300), price)
	if err != nil {
		t.Fatalf("RebaseCalc() error: %v", err)
	}
	if !r.Liquidation {
		t.Fatal("expected the liquidation branch")
	}
	eq(t, "liquidated", r.Liquidated, i(500))         // (1000+100) - 600
	eq(t, "repaid", r.Repaid, i(250))                 // min((500+50)-300, maxRepaid 500)
	eq(t, "maxRepaid", r.MaxRepaid, i(500))           // liquidated * price / scale
	eq(t, "badDebt", r.BadDebt, i(0))                 // 300 - 600 >= 0
	eq(t, "borrowerRepaid", r.BorrowerRepaid, i(250)) // min(repaid, min(500,1000))
	eq(t, "overpaid", r.Overpaid, i(0))               // 250 < debt 500
	eq(t, "bondSlashed", r.BondSlashed, i(0))
	eq(t, "newCollateral", r.NewCollateral, i(500)) // 1000 - 500
	eq(t, "newDebt", r.NewDebt, i(250))             // 500 - 250
	eq(t, "newBond", r.NewBond, i(100))
	eq(t, "newRequirement", r.NewBondRequirement, i(100))
	eq(t, "newFloating", r.NewFloatingLeg, i(50))
	eq(t, "newSurplus", r.NewSurplus, i(100))
	eq(t, "newFixed", r.NewFixedLeg, i(30))
}

func TestRebaseCalcEarlyBranchAndBadDebt(t *testing.T) {
	loan := baseLoan(1 << 30)
	pos := Position{
		Collateral:      i(1000),
		Debt:            i(500),
		Bond:            i(100),
		BondRequirement: i(100),
		FixedLeg:        i(30),
		FloatingLeg:     i(50),
		Surplus:         i(100),
	}
	price := p10(36)

	t.Run("direct venue supply raises tracked collateral", func(t *testing.T) {
		r, err := RebaseCalc(loan, pos, i(1200), i(550), price)
		if err != nil {
			t.Fatalf("RebaseCalc() error: %v", err)
		}
		if r.Liquidation {
			t.Fatal("liquidated/repaid must both be zero here")
		}
		// pos.collateral = venueCollateral - surplus = 1100
		eq(t, "newCollateral", r.NewCollateral, i(1100))
		eq(t, "direct supply", r.DirectSupply, i(100))
		eq(t, "debt untouched", r.NewDebt, i(500))
		eq(t, "requirement untouched", r.NewBondRequirement, i(100))
	})

	t.Run("bad debt zeroes the bond requirement", func(t *testing.T) {
		// debt 800 + floating 50 > venueDebt 700 (repaid > 0) and
		// venueDebt 700 > collateral value 600 => badDebt 100.
		posBad := pos
		posBad.Debt = i(800)
		r, err := RebaseCalc(loan, posBad, i(600), i(700), price)
		if err != nil {
			t.Fatalf("RebaseCalc() error: %v", err)
		}
		if !r.Liquidation {
			t.Fatal("expected the liquidation branch")
		}
		eq(t, "badDebt", r.BadDebt, i(100))
		eq(t, "newRequirement", r.NewBondRequirement, i(0))
		// repaid = (800+50) - 700 = 150, capped by maxRepaid 500
		eq(t, "repaid", r.Repaid, i(150))
		eq(t, "newDebt", r.NewDebt, i(650))
	})
}

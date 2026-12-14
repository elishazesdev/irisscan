package calc

import (
	"math"
	"math/big"
	"testing"
)

func bi(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("bad int " + s)
	}
	return v
}

func basePos() PositionState {
	return PositionState{
		Collateral:      bi("1000000000"),
		Debt:            bi("1000000000"),
		Bond:            bi("2000000000"),
		BondRequirement: bi("1"),
		CollateralIndex: bi("1000000000000000000000000000"), // 1e27
		DebtIndex:       bi("1000000000000000000000000000"), // 1e27
		FixedLeg:        bi("10"),
		FloatingLeg:     bi("0"),
		Surplus:         bi("0"),
		LastUpdate:      1_000_000,
	}
}

func baseLoan() LoanParams {
	return LoanParams{
		Maturity:      2_000_000,
		OverduePeriod: 100,
		FixedRate:     500,
		OverdueRate:   1000,
		BondLltv:      9000,
	}
}

func TestAccrueZeroElapsed(t *testing.T) {
	pos := basePos()
	fresh := VenueIndices{CollateralIndex: bi("1100000000000000000000000000"), DebtIndex: bi("1050000000000000000000000000")}
	v, err := AccrueLegsView(pos, baseLoan(), fresh, pos.LastUpdate)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if v.FixedLegDelta.Sign() != 0 || v.FloatingLegDelta.Sign() != 0 || v.SurplusDelta.Sign() != 0 {
		t.Errorf("deltas must be zero: %+v", v)
	}
	if v.CollateralIndex.Cmp(pos.CollateralIndex) != 0 || v.DebtIndex.Cmp(pos.DebtIndex) != 0 {
		t.Errorf("indices must be STORED ones (Iris.sol:913), got %s/%s", v.CollateralIndex, v.DebtIndex)
	}
	if v.FixedLeg.Cmp(pos.FixedLeg) != 0 {
		t.Errorf("fixedLeg total = %s, want stored %s", v.FixedLeg, pos.FixedLeg)
	}
}

func TestAccrueHalfYear(t *testing.T) {
	pos := basePos()
	fresh := VenueIndices{
		CollateralIndex: bi("1100000000000000000000000000"),
		DebtIndex:       bi("1050000000000000000000000000"),
	}
	now := pos.LastUpdate + 365*24*3600/2 // SPY/2
	loan := baseLoan()
	loan.Maturity = now + 1
	v, err := AccrueLegsView(pos, loan, fresh, now)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if v.FixedLegDelta.String() != "25000000" {
		t.Errorf("fixedLegDelta = %s, want 25000000", v.FixedLegDelta)
	}
	if v.FloatingLegDelta.String() != "50000000" {
		t.Errorf("floatingLegDelta = %s, want 50000000", v.FloatingLegDelta)
	}
	if v.SurplusDelta.String() != "100000000" {
		t.Errorf("surplusDelta = %s, want 100000000", v.SurplusDelta)
	}
	if v.FixedLeg.String() != "25000010" {
		t.Errorf("fixedLeg total = %s, want 25000010 (10 + 25000000)", v.FixedLeg)
	}
	if v.FloatingLeg.String() != "50000000" {
		t.Errorf("floatingLeg total = %s, want 50000000", v.FloatingLeg)
	}
	if v.Surplus.String() != "100000000" {
		t.Errorf("surplus total = %s, want 100000000", v.Surplus)
	}
	if v.CollateralIndex.Cmp(fresh.CollateralIndex) != 0 || v.DebtIndex.Cmp(fresh.DebtIndex) != 0 {
		t.Errorf("indices must be FRESH ones, got %s/%s", v.CollateralIndex, v.DebtIndex)
	}
}

func TestAccrueOverdue(t *testing.T) {
	pos := basePos()
	pos.LastUpdate = 1_500_000
	loan := baseLoan()
	loan.Maturity = 1_500_000 // maturity == lastUpdate → overdueStart = maturity (Iris.sol:928)
	fresh := VenueIndices{CollateralIndex: pos.CollateralIndex, DebtIndex: pos.DebtIndex}
	now := pos.LastUpdate + 365*24*3600

	v, err := AccrueLegsView(pos, loan, fresh, now)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if v.FixedLegDelta.String() != "150000000" {
		t.Errorf("fixedLegDelta = %s, want 150000000 (5%% + 10%% за год)", v.FixedLegDelta)
	}
	if v.FloatingLegDelta.Sign() != 0 || v.SurplusDelta.Sign() != 0 {
		t.Errorf("floating/surplus deltas must be 0 with static indices, got %s/%s",
			v.FloatingLegDelta, v.SurplusDelta)
	}
}

func TestAccrueSurplusGatedByBondRequirement(t *testing.T) {
	pos := basePos()
	pos.BondRequirement = bi("0")
	fresh := VenueIndices{
		CollateralIndex: bi("1100000000000000000000000000"),
		DebtIndex:       pos.DebtIndex,
	}
	now := pos.LastUpdate + 365*24*3600
	v, err := AccrueLegsView(pos, baseLoan(), fresh, now)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if v.SurplusDelta.Sign() != 0 {
		t.Errorf("surplusDelta = %s, want 0 (bondRequirement == 0)", v.SurplusDelta)
	}
	if v.CollateralIndex.Cmp(fresh.CollateralIndex) != 0 {
		t.Errorf("collateralIndex must be fresh, got %s", v.CollateralIndex)
	}
	if !v.BondHealthy || v.BondHealthFactor != nil {
		t.Errorf("bondRequirement==0 → healthy, factor nil; got healthy=%v factor=%v",
			v.BondHealthy, v.BondHealthFactor)
	}
}

func TestBondHealth(t *testing.T) {
	pos := basePos()
	pos.FloatingLeg = bi("2000000000000000000") // 2e18
	pos.FixedLeg = bi("1000000000000000000")    // 1e18
	loan := baseLoan()                          // bondLltv=9000 → 0.9e18

	pos.Bond = bi("2000000000000000000") // 2e18
	v, err := AccrueLegsView(pos, loan, VenueIndices{pos.CollateralIndex, pos.DebtIndex}, pos.LastUpdate)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if !v.BondHealthy {
		t.Errorf("want healthy (drawdown 5e17 <= 9e17)")
	}
	if v.Drawdown.String() != "500000000000000000" {
		t.Errorf("drawdown = %s, want 5e17", v.Drawdown)
	}
	if v.BondHealthFactor == nil || math.Abs(*v.BondHealthFactor-1.8) > 1e-9 {
		t.Errorf("HF = %v, want 1.8", v.BondHealthFactor)
	}

	pos.Bond = bi("500000000000000000") // 5e17
	v2, err := AccrueLegsView(pos, loan, VenueIndices{pos.CollateralIndex, pos.DebtIndex}, pos.LastUpdate)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if v2.BondHealthy {
		t.Errorf("want unhealthy (drawdown 2e18 > 9e17)")
	}
	if v2.BondHealthFactor == nil || math.Abs(*v2.BondHealthFactor-0.45) > 1e-9 {
		t.Errorf("HF = %v, want 0.45", v2.BondHealthFactor)
	}
}

func TestBondHealthFixedLegCoversFloating(t *testing.T) {
	pos := basePos()
	pos.BondRequirement = bi("1")
	pos.FloatingLeg = bi("100")
	pos.FixedLeg = bi("100")

	v, err := AccrueLegsView(
		pos,
		baseLoan(),
		VenueIndices{pos.CollateralIndex, pos.DebtIndex},
		pos.LastUpdate,
	)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if !v.BondHealthy {
		t.Error("BondHealthy = false, want true")
	}
	if v.Drawdown == nil || v.Drawdown.Sign() != 0 {
		t.Errorf("Drawdown = %v, want measured zero", v.Drawdown)
	}
	if v.BondHealthFactor == nil {
		t.Fatal("BondHealthFactor = nil, want +Inf")
	}
	if !math.IsInf(*v.BondHealthFactor, 1) {
		t.Errorf("BondHealthFactor = %v, want +Inf", *v.BondHealthFactor)
	}
}

func TestAccrueErrors(t *testing.T) {
	pos := basePos()
	loan := baseLoan()

	// now < lastUpdate — clearly broken clocks
	if _, err := AccrueLegsView(pos, loan, VenueIndices{pos.CollateralIndex, pos.DebtIndex}, pos.LastUpdate-1); err == nil {
		t.Errorf("want error for now < lastUpdate")
	}
	// decreased index — underflow in 0.8.x
	freshDown := VenueIndices{CollateralIndex: pos.CollateralIndex, DebtIndex: bi("900000000000000000000000000")}
	if _, err := AccrueLegsView(pos, loan, freshDown, pos.LastUpdate+10); err == nil {
		t.Errorf("want error for decreased debtIndex")
	}
	// zero fresh debtIndex — div by zero
	freshZero := VenueIndices{CollateralIndex: pos.CollateralIndex, DebtIndex: bi("0")}
	if _, err := AccrueLegsView(pos, loan, freshZero, pos.LastUpdate+10); err == nil {
		t.Errorf("want error for zero fresh debtIndex")
	}
	// nil field
	broken := basePos()
	broken.Debt = nil
	if _, err := AccrueLegsView(broken, loan, VenueIndices{pos.CollateralIndex, pos.DebtIndex}, pos.LastUpdate); err == nil {
		t.Errorf("want error for nil debt")
	}
}

func TestLiquidatableAt(t *testing.T) {
	pos := basePos()
	loan := baseLoan()
	v, err := AccrueLegsView(pos, loan, VenueIndices{pos.CollateralIndex, pos.DebtIndex}, pos.LastUpdate)
	if err != nil {
		t.Fatalf("AccrueLegsView: %v", err)
	}
	if v.LiquidatableAt != int64(loan.Maturity+loan.OverduePeriod+1) {
		t.Errorf("liquidatableAt = %d, want %d", v.LiquidatableAt, loan.Maturity+loan.OverduePeriod+1)
	}
}

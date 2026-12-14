// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package calc implements the pure IRIS math without I/O: a *big.Int port of
// the contract formulas (iris-core/src/Iris.sol). Every operation is tied by a
// comment to its source line; rounding directions (div/up, div/down) are
// strictly as in the contract. There are no transactions or contract calls here.
package calc

import (
	"fmt"
	"math"
	"math/big"
)

// Contract constants (iris-core/src/libraries/ConstantsLib.sol:3-6).
// Note: BP = 1e14, NOT 1e4: rates are stored as WAD/BP (Iris.sol:433-437),
// so fixedRate*BP restores the WAD rate.
var (
	wad            = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil) // WAD  = 1e18
	bp             = new(big.Int).Exp(big.NewInt(10), big.NewInt(14), nil) // BP   = 1e14
	secondsPerYear = big.NewInt(365 * 24 * 3600)                           // SECONDS_PER_YEAR = 365 days
)

// PositionState holds the Position fields (IIris.sol:18-31) that take part in
// the formula.
type PositionState struct {
	Collateral      *big.Int
	Debt            *big.Int
	Bond            *big.Int
	BondRequirement *big.Int
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	FixedLeg        *big.Int
	FloatingLeg     *big.Int
	Surplus         *big.Int
	LastUpdate      uint64
}

// LoanParams holds the Loan fields (IIris.sol:4-16) used by the formula and
// thresholds. fixedRate/overdueRate/bondLltv are stored as uint16 in WAD/BP
// (Iris.sol:433-437: loan.fixedRate = uint16(quote.fixedRate / BP)).
type LoanParams struct {
	Maturity      uint64 // unix seconds
	OverduePeriod uint64 // seconds
	FixedRate     uint64 // WAD/BP units
	OverdueRate   uint64 // WAD/BP units
	BondLltv      uint64 // WAD/BP units
}

// VenueIndices holds fresh venue indices from IVenueAdapter.indices
// (AaveV3Adapter.sol:103 getReserveNormalizedIncome/VariableDebt;
// MorphoBlueAdapter.sol:146 debtIndex, collateralIndex pinned to 1e27).
type VenueIndices struct {
	CollateralIndex *big.Int
	DebtIndex       *big.Int
}

// AccruedView is the accrual result plus the bond status flags.
type AccruedView struct {
	// Fresh indices: returned by the contract from adapter.indices
	// (Iris.sol:921); when lastUpdate==now the stored ones (Iris.sol:913).
	CollateralIndex *big.Int
	DebtIndex       *big.Int

	// Deltas for elapsed (diagnostics) and totals = accrued + delta —
	// exactly how accrueLegsView adds them (Iris.sol:903-905).
	FixedLegDelta    *big.Int
	FloatingLegDelta *big.Int
	SurplusDelta     *big.Int
	FixedLeg         *big.Int
	FloatingLeg      *big.Int
	Surplus          *big.Int

	// BondRequirement is the stored position value: accrual does NOT touch it
	// (_accrueLegsView does not write bondRequirement; only events change it).
	BondRequirement *big.Int

	// Bond status flags per _isHealthyBond (Iris.sol:726-734).
	BondHealthy bool
	// Drawdown = ceil(negativeNet * WAD / bond) in WAD; nil if
	// bondRequirement == 0 or floatingLeg <= fixedLeg (Iris.sol:727-728).
	Drawdown *big.Int
	// BondHealthFactor is OUR estimate (not the contract's true value):
	// bondLltv(WAD) / drawdown(WAD), mirroring GraphQL
	// positionHealths.bondHealthFactor (models.PositionHealth: "bondLltv /
	// drawdown, < 1.0 means liquidatable"). The contract instead compares
	// drawdown <= bondLltv*BP (Iris.sol:733) — at ratio >= 1 the conditions
	// agree. nil — no requirement exists (obligation closed).
	BondHealthFactor *float64

	// LiquidatableAt = maturity + overduePeriod + 1 — as in
	// models.PositionHealth (models.go:251; evalStatus: liquidatable when
	// now > maturity+overduePeriod).
	LiquidatableAt int64
}

// mulDivDown = (x*y)/d, floor — MathLib.sol:8-10.
func mulDivDown(x, y, d *big.Int) *big.Int {
	return new(big.Int).Div(new(big.Int).Mul(x, y), d)
}

// mulDivUp = (x*y + (d-1))/d, ceil — MathLib.sol:13-15.
func mulDivUp(x, y, d *big.Int) *big.Int {
	num := new(big.Int).Mul(x, y)
	num.Add(num, new(big.Int).Sub(d, big.NewInt(1)))
	return num.Div(num, d)
}

func copyInt(x *big.Int) *big.Int {
	if x == nil {
		return nil
	}
	return new(big.Int).Set(x)
}

// AccrueLegsView is a pure copy of Iris._accrueLegsView (Iris.sol:911-935)
// that adds the accrued amounts the way the external view accrueLegsView does
// (Iris.sol:899-908). fresh — the fresh venue indices (adapter.indices of the
// same block). now — the calling block's timestamp (the contract's
// block.timestamp). Errors mirror the contract's reverts: now < lastUpdate, a
// decreased index (underflow in 0.8.x), division by a zero index.
func AccrueLegsView(pos PositionState, loan LoanParams, fresh VenueIndices, now uint64) (AccruedView, error) {
	need := []struct {
		name string
		v    *big.Int
	}{
		{"collateral", pos.Collateral}, {"debt", pos.Debt}, {"bond", pos.Bond},
		{"bondRequirement", pos.BondRequirement}, {"collateralIndex", pos.CollateralIndex},
		{"debtIndex", pos.DebtIndex}, {"fixedLeg", pos.FixedLeg},
		{"floatingLeg", pos.FloatingLeg}, {"surplus", pos.Surplus},
		{"fresh.collateralIndex", fresh.CollateralIndex}, {"fresh.debtIndex", fresh.DebtIndex},
	}
	for _, n := range need {
		if n.v == nil {
			return AccruedView{}, fmt.Errorf("calc: %s is nil", n.name)
		}
	}

	view := AccruedView{
		BondRequirement: copyInt(pos.BondRequirement),
		LiquidatableAt:  int64(loan.Maturity + loan.OverduePeriod + 1), // models.go:251
	}

	setBondHealth := func() {
		accrued := pos
		accrued.FixedLeg = view.FixedLeg
		accrued.FloatingLeg = view.FloatingLeg
		view.BondHealthy, view.Drawdown, view.BondHealthFactor = bondHealth(accrued, loan)
	}

	if now < pos.LastUpdate {
		return AccruedView{}, fmt.Errorf("calc: now (%d) < lastUpdate (%d)", now, pos.LastUpdate)
	}
	// Iris.sol:912 — elapsed = now - lastUpdate; special-case 913.
	if pos.LastUpdate == 0 || now == pos.LastUpdate {
		// Iris.sol:913: return (pos.collateralIndex, pos.debtIndex, 0, 0, 0);
		// accrueLegsView then adds them to zero (Iris.sol:903-905).
		view.CollateralIndex = copyInt(pos.CollateralIndex)
		view.DebtIndex = copyInt(pos.DebtIndex)
		view.FixedLegDelta = new(big.Int)
		view.FloatingLegDelta = new(big.Int)
		view.SurplusDelta = new(big.Int)
		view.FixedLeg = copyInt(pos.FixedLeg)
		view.FloatingLeg = copyInt(pos.FloatingLeg)
		view.Surplus = copyInt(pos.Surplus)
		setBondHealth()
		return view, nil
	}

	elapsed := new(big.Int).SetUint64(now - pos.LastUpdate) // Iris.sol:912

	// Fresh indices (Iris.sol:920-921): the contract takes them from adapter.indices.
	view.CollateralIndex = copyInt(fresh.CollateralIndex)
	view.DebtIndex = copyInt(fresh.DebtIndex)

	if pos.DebtIndex.Sign() == 0 {
		return AccruedView{}, fmt.Errorf("calc: pos debtIndex is zero (div by zero, контракт revert'нул бы)")
	}
	if fresh.CollateralIndex.Cmp(pos.CollateralIndex) < 0 {
		return AccruedView{}, fmt.Errorf("calc: collateralIndex decreased %s -> %s (underflow в контракте)",
			pos.CollateralIndex, fresh.CollateralIndex)
	}
	if fresh.DebtIndex.Cmp(pos.DebtIndex) < 0 {
		return AccruedView{}, fmt.Errorf("calc: debtIndex decreased %s -> %s (underflow в контракте)",
			pos.DebtIndex, fresh.DebtIndex)
	}

	// Iris.sol:922: fixedLeg = debt.mulDivDown(elapsed * fixedRate * BP, SECONDS_PER_YEAR * WAD)
	rateFactor := new(big.Int).Mul(elapsed, new(big.Int).SetUint64(loan.FixedRate))
	rateFactor.Mul(rateFactor, bp)
	denom := new(big.Int).Mul(secondsPerYear, wad)
	view.FixedLegDelta = mulDivDown(pos.Debt, rateFactor, denom)

	// Iris.sol:923: floatingLeg = (debt + floatingLeg).mulDivDown(newDebtIndex - debtIndex, debtIndex)
	idxDelta := new(big.Int).Sub(fresh.DebtIndex, pos.DebtIndex)
	debtPlusFloat := new(big.Int).Add(pos.Debt, pos.FloatingLeg)
	view.FloatingLegDelta = mulDivDown(debtPlusFloat, idxDelta, pos.DebtIndex)

	// Iris.sol:924-926: surplus only when bondRequirement != 0.
	if pos.BondRequirement.Sign() != 0 {
		if pos.CollateralIndex.Sign() == 0 {
			return AccruedView{}, fmt.Errorf("calc: stored collateralIndex is zero (div by zero)")
		}
		collIdxDelta := new(big.Int).Sub(fresh.CollateralIndex, pos.CollateralIndex)
		collPlusSurplus := new(big.Int).Add(pos.Collateral, pos.Surplus)
		view.SurplusDelta = mulDivDown(collPlusSurplus, collIdxDelta, pos.CollateralIndex)
	} else {
		view.SurplusDelta = new(big.Int)
	}

	// Iris.sol:927-931: overdue — the second term of fixedRate.
	if now > loan.Maturity {
		overdueStart := loan.Maturity
		if pos.LastUpdate > overdueStart {
			overdueStart = pos.LastUpdate // MathLib.max (Iris.sol:928)
		}
		overdueElapsed := new(big.Int).SetUint64(now - overdueStart)
		overdueFactor := overdueElapsed.Mul(overdueElapsed, new(big.Int).SetUint64(loan.OverdueRate))
		overdueFactor.Mul(overdueFactor, bp)
		view.FixedLegDelta.Add(view.FixedLegDelta, mulDivDown(pos.Debt, overdueFactor, denom))
	}

	// Iris.sol:903-905 (accrueLegsView): total = accrued + delta.
	view.FixedLeg = new(big.Int).Add(pos.FixedLeg, view.FixedLegDelta)
	view.FloatingLeg = new(big.Int).Add(pos.FloatingLeg, view.FloatingLegDelta)
	view.Surplus = new(big.Int).Add(pos.Surplus, view.SurplusDelta)
	setBondHealth()
	return view, nil
}

// bondHealth ports _isHealthyBond (Iris.sol:726-734) 1:1:
//
//	if (pos.bondRequirement == 0) return true;        // 727
//	if (pos.floatingLeg <= pos.fixedLeg) return true; // 728
//	negativeNet = floatingLeg - fixedLeg;             // 731
//	drawdown = negativeNet.mulDivUp(WAD, bond);       // 732
//	return drawdown <= loan.bondLltv * BP;            // 733
//
// bond==0 with bondRequirement>0 violates the contract invariant (Iris.sol:69-76:
// "non-zero bondRequirement always holds a non-zero bond") — the contract would
// revert on div-by-zero right away; we treat such a bond as unhealthy.
func bondHealth(pos PositionState, loan LoanParams) (healthy bool, drawdown *big.Int, factor *float64) {
	if pos.BondRequirement.Sign() == 0 {
		return true, nil, nil // Iris.sol:727
	}
	if pos.FloatingLeg.Cmp(pos.FixedLeg) <= 0 {
		inf := math.Inf(1)
		return true, new(big.Int), &inf // Iris.sol:728; drawdown=0 → ratio = +Inf
	}
	if pos.Bond.Sign() == 0 {
		return false, nil, nil // invariant violated (the contract would revert)
	}
	negativeNet := new(big.Int).Sub(pos.FloatingLeg, pos.FixedLeg)           // Iris.sol:731
	d := mulDivUp(negativeNet, wad, pos.Bond)                                // Iris.sol:732
	threshold := new(big.Int).Mul(new(big.Int).SetUint64(loan.BondLltv), bp) // Iris.sol:733
	healthy = d.Cmp(threshold) <= 0
	// OUR estimate (see AccruedView.BondHealthFactor): bondLltv(WAD)/drawdown(WAD);
	// d > 0 in this branch (negativeNet > 0).
	ratio := new(big.Float).SetInt(threshold)
	ratio.Quo(ratio, new(big.Float).SetInt(d))
	f, _ := ratio.Float64()
	return healthy, d, &f
}

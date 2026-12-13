package calc

import (
	"math/big"
)

// Venue-side risk math. Every formula is a direct port of a Solidity line —
// no invented constants, no hard-coded thresholds. The shared contract
// constants (WAD, BP, secondsPerYear) and the mulDiv helpers live in calc.go
// and come from iris-core/src/libraries/ConstantsLib.sol.
//
// ORACLE_PRICE_SCALE = 1e36 (ConstantsLib.sol:5) — the scale of
// IVenueAdapter.price, documented in IVenueAdapter.sol:20-23.
var oraclePriceScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(36), nil)

// VenueRisk is the input of the venue-side derivations. Nil means "not
// sampled" — the caller must never turn it into 0.
type VenueRisk struct {
	// Collateral / Debt are the VENUE balances (IVenueAdapter.positionAssets),
	// not the IRIS principal: Debt includes the accrued floating interest.
	Collateral *big.Int
	Debt       *big.Int
	// Price is the adapter price scaled by ORACLE_PRICE_SCALE (1e36).
	Price *big.Int
	// Lltv is the collateral liquidation threshold in WAD.
	Lltv *big.Int
}

// VenueHF ports Venue.healthFactor — the ratio form of Venue.isHealthy:
//
//	collateralValue = collateral * price / 1e36
//	maxDebt         = collateralValue * lltv / 1e18
//	hf              = maxDebt * 1e18 / debt
//
// nil when an input is missing (the SDK returns undefined for an unknown
// price) or the venue debt is zero: "no debt" is not a ratio, and inventing
// +Inf would make NULL indistinguishable from a real value. The caller decides
// how to render the no-debt case.
func VenueHF(r VenueRisk) *big.Int {
	if !r.complete() || r.Debt.Sign() == 0 {
		return nil
	}
	return mulDivDown(maxDebtAt(r), wad, r.Debt)
}

// VenueLiquidationPrice ports Venue.liquidationPrice — the collateral price at
// which the venue debt stops fitting the LLTV limit:
//
//	liquidationPrice = debt * 1e36 / (collateral * lltv / 1e18)   (rounded up)
//
// nil when an input is missing, the venue debt is zero (nothing can be
// liquidated) or the collateral power is zero. The SDK's MAX_UINT_256 sentinel
// for zero collateral power is deliberately NOT reproduced: it is a sentinel,
// not a price, and a sentinel stored as data would be a number without origin.
func VenueLiquidationPrice(r VenueRisk) *big.Int {
	if r.Collateral == nil || r.Debt == nil || r.Lltv == nil {
		return nil
	}
	if r.Debt.Sign() == 0 || r.Collateral.Sign() == 0 {
		return nil
	}
	collateralPower := mulDivDown(r.Collateral, r.Lltv, wad)
	if collateralPower.Sign() == 0 {
		return nil
	}
	return mulDivUp(r.Debt, oraclePriceScale, collateralPower)
}

// VenueHealthy is Venue.isHealthy: the venue debt within the LLTV limit of the
// collateral's value. nil = cannot be evaluated.
func VenueHealthy(r VenueRisk) *bool {
	if !r.complete() {
		return nil
	}
	ok := r.Debt.Cmp(maxDebtAt(r)) <= 0
	return &ok
}

func (r VenueRisk) complete() bool {
	return r.Collateral != nil && r.Debt != nil && r.Price != nil && r.Lltv != nil
}

// IrisRisk is the input of the IRIS-side worst-case check. Every field is the
// IRIS position/loan, not the venue's.
type IrisRisk struct {
	Debt, Collateral            *big.Int
	FixedLeg, FloatingLeg, Bond *big.Int
	Maturity, OverduePeriod     uint64
	// FixedRate / OverdueRate are contract units (BP, i.e. WAD / BP) — the
	// uint16 fields of Loan, exactly as Iris.sol uses them.
	FixedRate, OverdueRate uint64
	// Now is the evaluation timestamp (unix seconds).
	Now uint64
	// Price / Lltv come from the adapter, as in Iris.sol:622-623.
	Price, Lltv *big.Int
}

// IrisRequiredCollateral ports the worst-case exposure of
// Iris.withdrawCollateral (iris-core/src/Iris.sol:625-632):
//
//	timeToLiquidation = zeroFloorSub(maturity + overduePeriod, now)
//	residual = debt * (timeToLiquidation*fixedRate*BP
//	                 + min(timeToLiquidation, overduePeriod)*overdueRate*BP)
//	           / (SECONDS_PER_YEAR * WAD)
//	exposure = max(fixedLeg + residual, zeroFloorSub(floatingLeg, bond))
//	required = debt + exposure
//
// nil when a required input is missing.
func IrisRequiredCollateral(r IrisRisk) *big.Int {
	if r.Debt == nil || r.FixedLeg == nil || r.FloatingLeg == nil || r.Bond == nil {
		return nil
	}
	var t uint64
	if deadline := r.Maturity + r.OverduePeriod; r.Now < deadline {
		t = deadline - r.Now
	}
	overdueWindow := r.OverduePeriod
	if t < overdueWindow {
		overdueWindow = t
	}
	// Both rate terms are BP-scaled; *BP restores the WAD rate (Iris.sol:628-629).
	num := new(big.Int).SetUint64(t)
	num.Mul(num, new(big.Int).SetUint64(r.FixedRate))
	num.Mul(num, bp)
	num.Add(num, mulSeconds(overdueWindow, r.OverdueRate, bp))

	residual := mulDivDown(r.Debt, num, new(big.Int).Mul(secondsPerYear, wad))

	fixedExposure := new(big.Int).Add(r.FixedLeg, residual)
	beyondBond := new(big.Int).Sub(r.FloatingLeg, r.Bond)
	if beyondBond.Sign() < 0 {
		beyondBond.SetInt64(0)
	}
	exposure := fixedExposure
	if beyondBond.Cmp(fixedExposure) > 0 {
		exposure = beyondBond
	}
	return new(big.Int).Add(r.Debt, exposure)
}

// IrisHF is the ratio form of the IRIS worst-case check of Iris.sol:622-634:
//
//	maxDebt  = collateral * price / 1e36 * lltv / 1e18
//	iris_hf  = maxDebt * 1e18 / required
//
// nil when an input is missing or required == 0 (nothing is at risk — the
// contract's require holds trivially and x/0 is not a number).
func IrisHF(r IrisRisk) *big.Int {
	if r.Collateral == nil || r.Price == nil || r.Lltv == nil {
		return nil
	}
	required := IrisRequiredCollateral(r)
	if required == nil || required.Sign() == 0 {
		return nil
	}
	maxDebt := mulDivDown(mulDivDown(r.Collateral, r.Price, oraclePriceScale), r.Lltv, wad)
	return mulDivDown(maxDebt, wad, required)
}

// maxDebtAt is the shared "collateral value within the LLTV limit" of the
// venue formulas: collateral * price / 1e36 * lltv / 1e18.
func maxDebtAt(r VenueRisk) *big.Int {
	if r.Collateral.Sign() == 0 {
		return new(big.Int)
	}
	return mulDivDown(mulDivDown(r.Collateral, r.Price, oraclePriceScale), r.Lltv, wad)
}

// mulSeconds is seconds * rate(BP) * scale without uint64 overflow.
func mulSeconds(seconds, rate uint64, scale *big.Int) *big.Int {
	out := new(big.Int).SetUint64(seconds)
	out.Mul(out, new(big.Int).SetUint64(rate))
	return out.Mul(out, scale)
}

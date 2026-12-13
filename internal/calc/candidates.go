package calc

import "math/big"

// Candidate reasons (Criteria) — the names are fixed: they are written to
// pod_health.candidate_reasons (text[]) and to the health worker's structured
// log.
const (
	// ReasonBondHF — bondHealthFactor <= threshold (early warning).
	ReasonBondHF = "bond_hf<=max"
	// ReasonPastLiquidatable — the liquidatability deadline has passed.
	ReasonPastLiquidatable = "past_liquidatable_at"
	// ReasonVenueLiquidated — external venue liquidation (signal from GraphQL).
	ReasonVenueLiquidated = "venue_liquidated"
)

// DefaultMaxBondHealthFactor is the early-warning threshold 1.05 (the
// counterpart of GraphQL LiquidationCandidates); it is overridden by the
// indexer.max_bond_health_factor config key.
var DefaultMaxBondHealthFactor = big.NewRat(105, 100)

// CanLiquidateMaturity reports whether the maturity-path liquidation guard of
// Iris.sol:528 holds for a position:
//
// \trequire(pos.debt + pos.fixedLeg != 0 || pos.bondRequirement != 0 || pos.surplus != 0, ZeroAmount());
//
// Over unsigned values d + f != 0 ⟺ d != 0 || f != 0, so the guard is exactly
// "at least one of the four terms is non-zero". A nil term means the value is
// unknown (never observed), which makes the result three-state:
//
// \t(true,  false) — at least one KNOWN non-zero term: the guard holds.
// \t(false, false) — all four terms known and all zero: the guard fails.
// \t(false, true)  — no known non-zero term but at least one unknown: the
// \t                 guard cannot be evaluated. Callers must not read this as
// \t                 either true or false.
//
// liquidateBond (Iris.sol:688/693) is a separate path guarded by
// bondRequirement != 0 && !_isHealthyBond and is out of scope here.
func CanLiquidateMaturity(debt, fixedLeg, bondRequirement, surplus *big.Int) (ok bool, unknown bool) {
	anyUnknown := false
	for _, term := range []*big.Int{debt, fixedLeg, bondRequirement, surplus} {
		if term == nil {
			anyUnknown = true
			continue
		}
		if term.Sign() != 0 {
			return true, false
		}
	}
	if anyUnknown {
		return false, true
	}
	return false, false
}

// HealthInput is the input of the liquidation-candidate detector (pure data,
// no I/O). Unknown is distinguishable from "checked and healthy": nil pointers
// = unknown (the reason does not fire), NoDrawdown = known-healthy (ratio = +Inf).
type HealthInput struct {
	// BondHealthFactor is our estimate of bondLltv(WAD)/drawdown(WAD)
	// (AccruedView.BondHealthFactor; the contract threshold is Iris.sol:733).
	// nil = UNKNOWN (no data / bondRequirement==0): the HF reason does not
	// fire, but nil is distinguishable from NoDrawdown (known-healthy).
	BondHealthFactor *big.Rat
	// NoDrawdown — drawdown is absent: floatingLeg <= fixedLeg
	// (Iris.sol:728) → ratio = +Inf → definitely NOT an HF candidate.
	NoDrawdown bool
	// LiquidatableAt = maturity + overduePeriod + 1 (models.go:251);
	// 0 = no deadline / unknown.
	LiquidatableAt int64
	// VenueLiquidated is the only signal of external liquidations (GraphQL
	// positionHealths; Aave/Morpho logs never reach us). nil = unknown →
	// the reason does not fire (unknown ≠ true).
	VenueLiquidated *bool
	// MaxBondHealthFactor is the comparison threshold; nil → DefaultMaxBondHealthFactor.
	// The comparison is inclusive: HF <= max.
	MaxBondHealthFactor *big.Rat
	// Debt, FixedLeg, BondRequirement and Surplus are the four terms of the
	// Iris.sol:528 maturity-liquidation guard (see CanLiquidateMaturity).
	// nil = unknown (never observed). They gate ReasonPastLiquidatable: the
	// deadline alone is not enough — there must be something to settle.
	Debt            *big.Int
	FixedLeg        *big.Int
	BondRequirement *big.Int
	Surplus         *big.Int
	// Now is the chain timestamp (snapshot block), unix seconds.
	Now int64
}

// IsLiquidationCandidate returns (candidate, fired reasons).
//
// The deadline threshold is aligned with models.evalStatus: there,
// liquidatability starts at now > maturity+overduePeriod, while liquidatableAt =
// maturity+overduePeriod+1 (models.go:251) — for whole seconds
// now >= liquidatableAt ⇔ now > maturity+overduePeriod, hence the comparison
// is inclusive (now == liquidatableAt → candidate).
//
// ReasonPastLiquidatable additionally requires the Iris.sol:528 guard
// (CanLiquidateMaturity): the deadline alone is not enough — there must be
// something to settle. When the guard is unknown (some term never observed and
// none known non-zero) the reason does NOT fire: we never claim a
// liquidatability we cannot prove. Reasons bond_hf<=max and venue_liquidated
// are independent of the guard and unchanged.
func IsLiquidationCandidate(in HealthInput) (bool, []string) {
	maxHF := in.MaxBondHealthFactor
	if maxHF == nil {
		maxHF = DefaultMaxBondHealthFactor
	}

	var reasons []string
	// HF reason: only for a KNOWN finite HF (nil=unknown,
	// NoDrawdown=+Inf do not fire).
	if in.BondHealthFactor != nil && !in.NoDrawdown && in.BondHealthFactor.Cmp(maxHF) <= 0 {
		reasons = append(reasons, ReasonBondHF)
	}
	if in.LiquidatableAt > 0 && in.Now >= in.LiquidatableAt {
		// Deadline passed: fire only when the guard is known-true. unknown and
		// known-false both stay silent (see the doc comment above).
		if ok, _ := CanLiquidateMaturity(in.Debt, in.FixedLeg, in.BondRequirement, in.Surplus); ok {
			reasons = append(reasons, ReasonPastLiquidatable)
		}
	}
	if in.VenueLiquidated != nil && *in.VenueLiquidated {
		reasons = append(reasons, ReasonVenueLiquidated)
	}
	return len(reasons) > 0, reasons
}

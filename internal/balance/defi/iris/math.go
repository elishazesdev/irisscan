package iris

import (
	"errors"
	"math/big"
)

// Constants from ConstantsLib.sol. Treat them as read-only.
var (
	// WAD is 1e18.
	WAD = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	// BP is 1e14: quote rates are stored as value/BP.
	BP = new(big.Int).Exp(big.NewInt(10), big.NewInt(14), nil)
	// OraclePriceScale is 1e36: adapter prices are scaled by 1e36.
	OraclePriceScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(36), nil)
	// SecondsPerYear is 365 days.
	SecondsPerYear = big.NewInt(31_536_000)
)

// Sentinels mirroring the reverts of MathLib/Iris: division by zero and
// uint underflow are reported as errors instead of panicking.
var (
	ErrDivByZero = errors.New("iris: division by zero")
	ErrUnderflow = errors.New("iris: uint underflow")
)

var (
	zero = big.NewInt(0)
	one  = big.NewInt(1)
)

// MulDivDown returns (x * y) / d rounded down (MathLib.mulDivDown).
func MulDivDown(x, y, d *big.Int) (*big.Int, error) {
	if d.Sign() == 0 {
		return nil, ErrDivByZero
	}
	return new(big.Int).Div(new(big.Int).Mul(x, y), d), nil
}

// MulDivUp returns (x * y + (d - 1)) / d rounded up (MathLib.mulDivUp).
// This is the only rounding-up primitive in the protocol — used by
// IsHealthyBond's drawdown.
func MulDivUp(x, y, d *big.Int) (*big.Int, error) {
	if d.Sign() == 0 {
		return nil, ErrDivByZero
	}
	num := new(big.Int).Mul(x, y)
	num.Add(num, new(big.Int).Sub(d, one))
	return new(big.Int).Div(num, d), nil
}

// ZeroFloorSub returns max(0, x - y) (MathLib.zeroFloorSub).
func ZeroFloorSub(x, y *big.Int) *big.Int {
	if x.Cmp(y) <= 0 {
		return new(big.Int)
	}
	return new(big.Int).Sub(x, y)
}

// Min returns the smaller of x and y (MathLib.min).
func Min(x, y *big.Int) *big.Int {
	if x.Cmp(y) <= 0 {
		return new(big.Int).Set(x)
	}
	return new(big.Int).Set(y)
}

// Max returns the larger of x and y (MathLib.max).
func Max(x, y *big.Int) *big.Int {
	if x.Cmp(y) >= 0 {
		return new(big.Int).Set(x)
	}
	return new(big.Int).Set(y)
}

// checkedSub emulates Solidity's checked `a - b`: it underflows (reverts in
// Solidity, errors here) instead of going negative.
func checkedSub(a, b *big.Int) (*big.Int, error) {
	if a.Cmp(b) < 0 {
		return nil, ErrUnderflow
	}
	return new(big.Int).Sub(a, b), nil
}

func addInt(a, b *big.Int) *big.Int { return new(big.Int).Add(a, b) }

// maxU32 returns max(a, b) for the uint32 timestamps of the contract.
func maxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

// Legs are the bare accrual deltas of _accrueLegsView (they do not include the
// stored legs; the external accrueLegsView adds them).
type Legs struct {
	FixedLeg    *big.Int
	FloatingLeg *big.Int
	Surplus     *big.Int
}

func zeroLegs() Legs {
	return Legs{FixedLeg: new(big.Int), FloatingLeg: new(big.Int), Surplus: new(big.Int)}
}

// AccrueLegsView reproduces Iris._accrueLegsView to the wei:
//
//	elapsed   = block.timestamp - pos.lastUpdate
//	fixedLeg  = debt * (elapsed * fixedRate * BP) / (SECONDS_PER_YEAR * WAD)
//	floating  = (debt + floating) * (newDebtIndex - debtIndex) / debtIndex
//	surplus   = bondRequirement != 0
//	            ? (collateral + surplus) * (newCollateralIndex - collateralIndex) / collateralIndex
//	            : 0
//	if now > maturity: fixedLeg += debt * (overdueElapsed * overdueRate * BP) / (SECONDS_PER_YEAR * WAD)
//	                     with overdueStart = max(maturity, pos.lastUpdate)
//
// The venue indices for `now` are supplied by the caller (an adapter/oracle
// feed): the contract reads them from IVenueAdapter.indices at block.timestamp.
// Operation order matches the Solidity source exactly; all arithmetic is
// integer big.Int, no floats.
func AccrueLegsView(loan Loan, pos Position, now uint32, newCollateralIndex, newDebtIndex *big.Int) (Legs, error) {
	pos = nilSafe(pos)
	newCollateralIndex = copyInt(newCollateralIndex)
	newDebtIndex = copyInt(newDebtIndex)
	if now < pos.LastUpdate {
		return Legs{}, ErrUnderflow
	}
	elapsed := now - pos.LastUpdate
	if pos.LastUpdate == 0 || elapsed == 0 {
		return zeroLegs(), nil
	}

	// fixedLeg = pos.debt.mulDivDown(elapsed * loan.fixedRate * BP, SECONDS_PER_YEAR * WAD)
	fixedRate := new(big.Int).SetUint64(uint64(loan.FixedRate))
	num := new(big.Int).SetUint64(uint64(elapsed))
	num.Mul(num, fixedRate)
	num.Mul(num, BP)
	den := new(big.Int).Mul(SecondsPerYear, WAD)
	fixedLeg, err := MulDivDown(pos.Debt, num, den)
	if err != nil {
		return Legs{}, err
	}

	// floatingLeg = (debt + floating) * (newDebtIndex - debtIndex) / debtIndex
	indexDelta, err := checkedSub(newDebtIndex, pos.DebtIndex)
	if err != nil {
		return Legs{}, err
	}
	floatingLeg, err := MulDivDown(addInt(pos.Debt, pos.FloatingLeg), indexDelta, pos.DebtIndex)
	if err != nil {
		return Legs{}, err
	}

	// surplus only accrues while the loan is active (bondRequirement != 0)
	surplus := new(big.Int)
	if pos.BondRequirement.Sign() != 0 {
		collateralDelta, err := checkedSub(newCollateralIndex, pos.CollateralIndex)
		if err != nil {
			return Legs{}, err
		}
		surplus, err = MulDivDown(addInt(pos.Collateral, pos.Surplus), collateralDelta, pos.CollateralIndex)
		if err != nil {
			return Legs{}, err
		}
	}

	if now > loan.Maturity {
		overdueStart := maxU32(loan.Maturity, pos.LastUpdate)
		overdueElapsed := now - overdueStart
		overdueRate := new(big.Int).SetUint64(uint64(loan.OverdueRate))
		overdueNum := new(big.Int).SetUint64(uint64(overdueElapsed))
		overdueNum.Mul(overdueNum, overdueRate)
		overdueNum.Mul(overdueNum, BP)
		extra, err := MulDivDown(pos.Debt, overdueNum, den)
		if err != nil {
			return Legs{}, err
		}
		fixedLeg.Add(fixedLeg, extra)
	}

	return Legs{FixedLeg: fixedLeg, FloatingLeg: floatingLeg, Surplus: surplus}, nil
}

// Settlement is the outcome of Iris._settleLegs: the residual fixed interest
// through maturity (only strictly before maturity) plus the net/fee split.
type Settlement struct {
	// Residual is the fixed interest added on top of the stored fixed leg.
	Residual *big.Int
	// FixedLeg is the stored fixed leg after the residual was added.
	FixedLeg *big.Int
	// Net = zeroFloorSub(fixedLeg, floatingLeg).
	Net *big.Int
	// PerformanceFee and SurplusFee are the protocol fees.
	PerformanceFee *big.Int
	SurplusFee     *big.Int
	// Claimable destinations of _settleLegs.
	ClaimSolverDebt   *big.Int // net - performanceFee, debt token
	ClaimFeeDebt      *big.Int // performanceFee, debt token
	ClaimSolverCollat *big.Int // surplus - surplusFee, collateral token
	ClaimFeeCollat    *big.Int // surplusFee, collateral token
}

// SettleLegs reproduces Iris._settleLegs to the wei. It returns what would be
// credited to claimable; the caller applies the residual to the position.
func SettleLegs(loan Loan, pos Position, now uint32) (Settlement, error) {
	pos = nilSafe(pos)
	fixedLeg := copyInt(pos.FixedLeg)
	residual := new(big.Int)

	// Residual is added strictly before maturity: at maturity now == Maturity
	// and no residual is charged.
	if now < loan.Maturity {
		timeToMaturity := loan.Maturity - now
		fixedRate := new(big.Int).SetUint64(uint64(loan.FixedRate))
		num := new(big.Int).SetUint64(uint64(timeToMaturity))
		num.Mul(num, fixedRate)
		num.Mul(num, BP)
		den := new(big.Int).Mul(SecondsPerYear, WAD)
		var err error
		residual, err = MulDivDown(pos.Debt, num, den)
		if err != nil {
			return Settlement{}, err
		}
		fixedLeg.Add(fixedLeg, residual)
	}

	net := ZeroFloorSub(fixedLeg, pos.FloatingLeg)
	fee := new(big.Int).Mul(new(big.Int).SetUint64(uint64(loan.Fee)), BP)

	performanceFee := new(big.Int)
	if net.Sign() != 0 && fee.Sign() != 0 {
		var err error
		performanceFee, err = MulDivDown(net, fee, WAD)
		if err != nil {
			return Settlement{}, err
		}
	}
	surplusFee := new(big.Int)
	if fee.Sign() != 0 {
		var err error
		surplusFee, err = MulDivDown(pos.Surplus, fee, WAD)
		if err != nil {
			return Settlement{}, err
		}
	}

	s := Settlement{
		Residual:       residual,
		FixedLeg:       fixedLeg,
		Net:            net,
		PerformanceFee: performanceFee,
		SurplusFee:     surplusFee,
	}
	if net.Sign() != 0 {
		claim, err0 := checkedSub(net, performanceFee)
		if err0 != nil {
			return Settlement{}, err0
		}
		s.ClaimSolverDebt = claim
	} else {
		s.ClaimSolverDebt = new(big.Int)
	}
	if pos.Surplus.Sign() != 0 {
		claim, err1 := checkedSub(pos.Surplus, surplusFee)
		if err1 != nil {
			return Settlement{}, err1
		}
		s.ClaimSolverCollat = claim
	} else {
		s.ClaimSolverCollat = new(big.Int)
	}
	s.ClaimFeeDebt = copyInt(performanceFee)
	s.ClaimFeeCollat = copyInt(surplusFee)
	return s, nil
}

// IsHealthyBond reproduces Iris._isHealthyBond — the single place with a
// rounding-up division (drawdown = negativeNet.mulDivUp(WAD, bond)).
func IsHealthyBond(loan Loan, pos Position) (bool, error) {
	pos = nilSafe(pos)
	if pos.BondRequirement.Sign() == 0 {
		return true, nil
	}
	if pos.FloatingLeg.Cmp(pos.FixedLeg) <= 0 {
		return true, nil
	}
	negativeNet := new(big.Int).Sub(pos.FloatingLeg, pos.FixedLeg)
	drawdown, err := MulDivUp(negativeNet, WAD, pos.Bond)
	if err != nil {
		return false, err
	}
	limit := new(big.Int).Mul(new(big.Int).SetUint64(uint64(loan.BondLltv)), BP)
	return drawdown.Cmp(limit) <= 0, nil
}

// RebaseResult is the post-state of Iris._rebase plus the intermediate
// amounts the processor needs for postings.
type RebaseResult struct {
	// Liquidation is true when the main (venue liquidation) branch ran.
	Liquidation bool
	// DirectSupply is the collateral increase of the early branch
	// (venueCollateral > collateral + surplus); nil/zero otherwise.
	DirectSupply *big.Int

	Liquidated        *big.Int
	Repaid            *big.Int // recognized repayment, already capped by maxRepaid
	MaxRepaid         *big.Int
	BadDebt           *big.Int
	BorrowerRepaid    *big.Int
	Overpaid          *big.Int
	BondSlashed       *big.Int
	ClaimableBorrower *big.Int // bondSlashed credited to claimable[debtToken][borrower]

	// Post-state fields.
	NewCollateral      *big.Int
	NewDebt            *big.Int
	NewFixedLeg        *big.Int
	NewBond            *big.Int
	NewFloatingLeg     *big.Int
	NewSurplus         *big.Int
	NewBondRequirement *big.Int
}

// RebaseCalc reproduces Iris._rebase: it takes the venue's real balances and
// the adapter price and returns the post-state of the position.
func RebaseCalc(loan Loan, pos Position, venueCollateral, venueDebt, collateralPrice *big.Int) (RebaseResult, error) {
	pos = nilSafe(pos)
	venueCollateral = copyInt(venueCollateral)
	venueDebt = copyInt(venueDebt)
	collateralPrice = copyInt(collateralPrice)
	r := RebaseResult{
		Liquidated:         new(big.Int),
		Repaid:             new(big.Int),
		MaxRepaid:          new(big.Int),
		BadDebt:            new(big.Int),
		BorrowerRepaid:     new(big.Int),
		Overpaid:           new(big.Int),
		BondSlashed:        new(big.Int),
		ClaimableBorrower:  new(big.Int),
		DirectSupply:       new(big.Int),
		NewCollateral:      copyInt(pos.Collateral),
		NewDebt:            copyInt(pos.Debt),
		NewFixedLeg:        copyInt(pos.FixedLeg),
		NewBond:            copyInt(pos.Bond),
		NewFloatingLeg:     copyInt(pos.FloatingLeg),
		NewSurplus:         copyInt(pos.Surplus),
		NewBondRequirement: copyInt(pos.BondRequirement),
	}

	trackedCollateral := addInt(pos.Collateral, pos.Surplus)
	liquidated := ZeroFloorSub(trackedCollateral, venueCollateral)
	repaid := ZeroFloorSub(addInt(pos.Debt, pos.FloatingLeg), venueDebt)
	r.Liquidated = liquidated
	r.Repaid = repaid

	if liquidated.Sign() == 0 || repaid.Sign() == 0 {
		if venueCollateral.Cmp(trackedCollateral) > 0 {
			// Direct venue supply above the tracked position: track it as the
			// borrower's collateral (pos.collateral = venueCollateral - surplus).
			viaSurplus, err := checkedSub(venueCollateral, pos.Surplus)
			if err != nil {
				return RebaseResult{}, err
			}
			r.NewCollateral = viaSurplus
			r.DirectSupply = new(big.Int).Sub(viaSurplus, pos.Collateral)
		}
		return r, nil
	}
	r.Liquidation = true

	maxRepaid, err := MulDivDown(liquidated, collateralPrice, OraclePriceScale)
	if err != nil {
		return RebaseResult{}, err
	}
	r.MaxRepaid = maxRepaid

	venueCollateralValue, err := MulDivDown(venueCollateral, collateralPrice, OraclePriceScale)
	if err != nil {
		return RebaseResult{}, err
	}
	badDebt := ZeroFloorSub(venueDebt, venueCollateralValue)
	r.BadDebt = badDebt

	repaid = Min(repaid, maxRepaid)
	r.Repaid = repaid

	liquidationCap := Min(liquidated, pos.Collateral)
	borrowerValue, err := MulDivDown(liquidationCap, collateralPrice, OraclePriceScale)
	if err != nil {
		return RebaseResult{}, err
	}
	borrowerRepaid := Min(repaid, borrowerValue)
	r.BorrowerRepaid = borrowerRepaid

	overpaid := new(big.Int)
	if pos.BondRequirement.Sign() != 0 {
		overpaid = ZeroFloorSub(borrowerRepaid, pos.Debt)
	}
	r.Overpaid = overpaid

	bondSlashed := Min(ZeroFloorSub(overpaid, pos.FixedLeg), pos.Bond)
	r.BondSlashed = bondSlashed

	if venueCollateral.Cmp(pos.Surplus) <= 0 {
		r.NewSurplus = copyInt(venueCollateral)
	}
	if venueDebt.Cmp(pos.FloatingLeg) <= 0 {
		r.NewFloatingLeg = copyInt(venueDebt)
	}
	if badDebt.Sign() != 0 || venueDebt.Sign() == 0 {
		r.NewBondRequirement = new(big.Int)
	}

	r.NewCollateral = ZeroFloorSub(pos.Collateral, liquidated)
	r.NewDebt = ZeroFloorSub(pos.Debt, repaid)
	if overpaid.Sign() != 0 {
		r.NewFixedLeg = ZeroFloorSub(pos.FixedLeg, overpaid)
	}
	if bondSlashed.Sign() != 0 {
		r.NewBond = new(big.Int).Sub(pos.Bond, bondSlashed)
		r.ClaimableBorrower = copyInt(bondSlashed)
		if r.NewBond.Sign() == 0 {
			r.NewBondRequirement = new(big.Int)
			r.NewSurplus = new(big.Int)
		}
	}
	return r, nil
}

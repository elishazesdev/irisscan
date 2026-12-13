package iris

import "math/big"

// Loan mirrors the immutable part of the on-chain Loan struct (IIris.sol).
// Rates are stored exactly as the contract stores them: fixedRate/overdueRate/
// bondLltv/fee are quote values divided by BP (e.g. 1000 == 10% APR).
type Loan struct {
	Borrower        string
	Solver          string
	CollateralToken string
	DebtToken       string
	VenueBitmap     *big.Int
	Maturity        uint32
	OverduePeriod   uint32
	FixedRate       uint16
	OverdueRate     uint16
	BondLltv        uint16
	Fee             uint16
}

func (l Loan) clone() Loan {
	c := l
	if l.VenueBitmap != nil {
		c.VenueBitmap = new(big.Int).Set(l.VenueBitmap)
	}
	return c
}

// Position mirrors the on-chain Position struct. Every monetary field is a
// *big.Int in the token's native decimals (wei, ...), never a float.
type Position struct {
	Collateral      *big.Int
	Debt            *big.Int
	Bond            *big.Int
	BondRequirement *big.Int
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	FixedLeg        *big.Int
	FloatingLeg     *big.Int
	Surplus         *big.Int
	LastUpdate      uint32
	VenueID         uint8
	Data            []byte
}

// newEmptyPosition returns a position with every monetary field at zero.
func newEmptyPosition() *Position {
	z := new(big.Int)
	return &Position{
		Collateral:      new(big.Int).Set(z),
		Debt:            new(big.Int).Set(z),
		Bond:            new(big.Int).Set(z),
		BondRequirement: new(big.Int).Set(z),
		CollateralIndex: new(big.Int).Set(z),
		DebtIndex:       new(big.Int).Set(z),
		FixedLeg:        new(big.Int).Set(z),
		FloatingLeg:     new(big.Int).Set(z),
		Surplus:         new(big.Int).Set(z),
	}
}

func (p *Position) clone() *Position {
	if p == nil {
		return nil
	}
	c := *p
	c.Collateral = copyInt(p.Collateral)
	c.Debt = copyInt(p.Debt)
	c.Bond = copyInt(p.Bond)
	c.BondRequirement = copyInt(p.BondRequirement)
	c.CollateralIndex = copyInt(p.CollateralIndex)
	c.DebtIndex = copyInt(p.DebtIndex)
	c.FixedLeg = copyInt(p.FixedLeg)
	c.FloatingLeg = copyInt(p.FloatingLeg)
	c.Surplus = copyInt(p.Surplus)
	if p.Data != nil {
		c.Data = append([]byte(nil), p.Data...)
	}
	return &c
}

func copyInt(v *big.Int) *big.Int {
	if v == nil {
		return new(big.Int)
	}
	return new(big.Int).Set(v)
}

// nilSafe returns a copy of pos with nil monetary fields replaced by zero:
// Solidity struct fields are never nil, so the math must not panic on a
// partially built Position either.
func nilSafe(pos Position) Position {
	pos.Collateral = copyInt(pos.Collateral)
	pos.Debt = copyInt(pos.Debt)
	pos.Bond = copyInt(pos.Bond)
	pos.BondRequirement = copyInt(pos.BondRequirement)
	pos.CollateralIndex = copyInt(pos.CollateralIndex)
	pos.DebtIndex = copyInt(pos.DebtIndex)
	pos.FixedLeg = copyInt(pos.FixedLeg)
	pos.FloatingLeg = copyInt(pos.FloatingLeg)
	pos.Surplus = copyInt(pos.Surplus)
	return pos
}

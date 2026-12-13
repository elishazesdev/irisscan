package iris

import "math/big"

// Kind enumerates the Iris events the processor understands.
type Kind int

const (
	KindTake Kind = iota
	KindAccrue
	KindRebase
	KindClaimable
	KindClaim
	KindRepay
	KindLiquidate
	KindSupplyCollateral
	KindWithdrawCollateral
	KindSupplyBond
	KindWithdrawBond
	KindLiquidateBond
	KindRefinance
	KindEscape
)

func (k Kind) String() string {
	switch k {
	case KindTake:
		return "Take"
	case KindAccrue:
		return "Accrue"
	case KindRebase:
		return "Rebase"
	case KindClaimable:
		return "Claimable"
	case KindClaim:
		return "Claim"
	case KindRepay:
		return "Repay"
	case KindLiquidate:
		return "Liquidate"
	case KindSupplyCollateral:
		return "SupplyCollateral"
	case KindWithdrawCollateral:
		return "WithdrawCollateral"
	case KindSupplyBond:
		return "SupplyBond"
	case KindWithdrawBond:
		return "WithdrawBond"
	case KindLiquidateBond:
		return "LiquidateBond"
	case KindRefinance:
		return "Refinance"
	case KindEscape:
		return "Escape"
	}
	return "Unknown"
}

// Tx is the input unit of the processor: the logs of one transaction ordered
// by LogIndex, plus the mandatory context fields.
type Tx struct {
	ChainID        uint64
	BlockNumber    uint64
	BlockTimestamp uint64 // unix seconds, the blockTimestamp used for Entry.Ts
	TxHash         string
	Events         []Event
}

// Event is one decoded log inside a transaction. Payload must match Kind (the
// processor validates this before touching any state).
type Event struct {
	LogIndex uint
	Kind     Kind
	Pod      string
	Payload  any
}

// Quote mirrors the on-chain Quote struct of a Take event.
type Quote struct {
	Borrower        string
	Solver          string
	Receiver        string
	Blm             string
	CollateralToken string
	DebtToken       string
	Collateral      *big.Int
	Debt            *big.Int
	FixedRate       *big.Int // WAD, e.g. 1e17 == 10% APR
	Duration        *big.Int // seconds
	OverdueRate     *big.Int
	OverduePeriod   *big.Int // seconds
	Bond            *big.Int
	BondLltv        *big.Int // WAD
	VenueBitmap     *big.Int
	VenueID         *big.Int
	Data            []byte
}

// TakePayload is the Take event plus the two values the event does not carry:
// the BLM bond requirement and the protocol fee, both resolved by the decoder
// (blm.bondRequirement(quote) and iris.fee() at take time).
type TakePayload struct {
	Quote           Quote
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	BondRequirement *big.Int
	// Fee is the contract's fee already divided by BP (iris.fee()).
	Fee uint16
}

// AccruePayload carries bare deltas of the accrual (EventsLib.Accrue).
type AccruePayload struct {
	NewCollateralIndex *big.Int
	NewDebtIndex       *big.Int
	FixedLeg           *big.Int
	FloatingLeg        *big.Int
	Surplus            *big.Int
}

// RebasePayload is the post-state of EventsLib.Rebase. floatingLeg, surplus
// and bondRequirement are not part of the event and are reconstructed from
// the contract's rules.
type RebasePayload struct {
	NewCollateral   *big.Int
	NewDebt         *big.Int
	NewFixedLeg     *big.Int
	NewBond         *big.Int
	VenueCollateral *big.Int
	VenueDebt       *big.Int
	BadDebt         *big.Int
}

// RepayPayload is EventsLib.Repay.
type RepayPayload struct {
	Repaid  *big.Int
	BadBond *big.Int
}

// LiquidatePayload is EventsLib.Liquidate (seized is only present here).
type LiquidatePayload struct {
	Repaid  *big.Int
	Seized  *big.Int
	BadBond *big.Int
}

// ClaimPayload is EventsLib.Claim.
type ClaimPayload struct {
	Token    string
	OnBehalf string
	Receiver string
	Amount   *big.Int
}

// ClaimablePayload is EventsLib.Claimable — data for the handler that caused
// it (Repay/Liquidate/Rebase), never posted on its own.
type ClaimablePayload struct {
	Token   string
	Account string
	Amount  *big.Int
}

// AmountPayload serves SupplyCollateral, WithdrawCollateral, SupplyBond,
// WithdrawBond and LiquidateBond (its amount is seized).
type AmountPayload struct {
	Amount *big.Int
}

// EscapePayload is EventsLib.Escape.
type EscapePayload struct {
	VenueCollateral *big.Int
	VenueDebt       *big.Int
}

// RefinancePayload is EventsLib.Refinance; it carries no monetary amounts.
type RefinancePayload struct {
	NewVenueID         uint8
	NewCollateralIndex *big.Int
	NewDebtIndex       *big.Int
	Data               []byte
}

// payloadFor maps a Kind to the payload type it must carry.
func payloadFor(k Kind) any {
	switch k {
	case KindTake:
		return new(TakePayload)
	case KindAccrue:
		return new(AccruePayload)
	case KindRebase:
		return new(RebasePayload)
	case KindClaimable:
		return new(ClaimablePayload)
	case KindClaim:
		return new(ClaimPayload)
	case KindRepay:
		return new(RepayPayload)
	case KindLiquidate:
		return new(LiquidatePayload)
	case KindSupplyCollateral, KindWithdrawCollateral, KindSupplyBond, KindWithdrawBond, KindLiquidateBond:
		return new(AmountPayload)
	case KindEscape:
		return new(EscapePayload)
	case KindRefinance:
		return new(RefinancePayload)
	}
	return nil
}

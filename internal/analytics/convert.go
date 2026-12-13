package analytics

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/ethereum/go-ethereum/common"
)

// TakeInfo holds the two values a Take event does not carry:
//
//   - Fee: Iris.fee() at take time (the event has no fee argument, which is why
//     the indexer recovers it through its StaticsLookup);
//   - BondRequirement: IBlm(quote.blm).bondRequirement(quote) — the exact call
//     Iris.take() makes (Iris.sol:443). No event carries it at all.
//
// Both are resolved by a TakeEnricher, so the converter itself stays free of
// I/O and unit tests can inject a fake.
type TakeInfo struct {
	Fee             uint16 // contract unit (WAD / BP), as iris.Loan.Fee stores it
	BondRequirement *big.Int
}

// TakeEnricher resolves TakeInfo for Take rows.
type TakeEnricher interface {
	// Prewarm resolves every uncached Take of a batch in as few round trips as
	// the implementation can manage. The service calls it once per batch before
	// converting, so a batch costs one round trip instead of a call per pod.
	Prewarm(ctx context.Context, rows []models.EventRow) error
	// TakeInfo resolves one row (a cache miss runs the batch path for it).
	TakeInfo(ctx context.Context, row models.EventRow) (TakeInfo, error)
}

// Converter turns stored EventRows back into typed iris events — the bridge
// from the indexed data to the ledger replay. It is the only place that knows
// how a rawJSON payload maps onto an iris payload.
type Converter struct {
	enricher TakeEnricher
}

// NewConverter builds a converter; the enricher supplies the two Take values
// the events do not carry (nil → Take rows fail, which is deliberate: the
// ledger cannot book a Take without a bond requirement).
func NewConverter(enricher TakeEnricher) *Converter {
	return &Converter{enricher: enricher}
}

// Event converts one stored row. Rows are expected in chain order; the caller
// groups them into transactions before handing them to the processor.
func (c *Converter) Event(ctx context.Context, row models.EventRow) (iris.Event, error) {
	ev := iris.Event{LogIndex: uint(row.LogIndex), Pod: row.Pod}

	args := map[string]any{}
	if len(row.Payload) > 0 {
		if err := json.Unmarshal(row.Payload, &args); err != nil {
			return ev, fmt.Errorf("payload: %w", err)
		}
	}
	num := func(name string) (*big.Int, error) { return argBig(args, name) }

	switch row.Kind {
	case "Take":
		payload, err := c.takePayload(ctx, row)
		if err != nil {
			return ev, err
		}
		ev.Kind = iris.KindTake
		ev.Payload = payload
	case "Accrue":
		fixed, err1 := num("fixedLeg")
		floating, err2 := num("floatingLeg")
		surplus, err3 := num("surplus")
		collIdx, err4 := num("newCollateralIndex")
		debtIdx, err5 := num("newDebtIndex")
		if err := firstErr(err1, err2, err3, err4, err5); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindAccrue
		ev.Payload = &iris.AccruePayload{
			FixedLeg: fixed, FloatingLeg: floating, Surplus: surplus,
			NewCollateralIndex: collIdx, NewDebtIndex: debtIdx,
		}
	case "Repay":
		repaid, err1 := num("repaid")
		badBond, err2 := num("badBond")
		if err := firstErr(err1, err2); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindRepay
		ev.Payload = &iris.RepayPayload{Repaid: repaid, BadBond: badBond}
	case "Liquidate":
		repaid, err1 := num("repaid")
		seized, err2 := num("seized")
		badBond, err3 := num("badBond")
		if err := firstErr(err1, err2, err3); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindLiquidate
		ev.Payload = &iris.LiquidatePayload{Repaid: repaid, Seized: seized, BadBond: badBond}
	case "SupplyCollateral", "WithdrawCollateral", "SupplyBond", "WithdrawBond", "LiquidateBond":
		// LiquidateBond carries `seized`, which the contract slashes from the
		// bond — AmountPayload is what planLiquidateBond expects.
		argName := "amount"
		if row.Kind == "LiquidateBond" {
			argName = "seized"
		}
		amount, err := num(argName)
		if err != nil {
			return ev, err
		}
		ev.Kind = amountKinds[row.Kind]
		ev.Payload = &iris.AmountPayload{Amount: amount}
	case "Refinance":
		venue, err1 := num("newVenueId")
		collIdx, err2 := num("newCollateralIndex")
		debtIdx, err3 := num("newDebtIndex")
		data, err4 := argHex(args, "data")
		if err := firstErr(err1, err2, err3, err4); err != nil {
			return ev, err
		}
		if !venue.IsUint64() || venue.Uint64() > 0xff {
			return ev, fmt.Errorf("venueId out of uint8 range: %s", venue)
		}
		ev.Kind = iris.KindRefinance
		ev.Payload = &iris.RefinancePayload{
			NewVenueID: uint8(venue.Uint64()), NewCollateralIndex: collIdx,
			NewDebtIndex: debtIdx, Data: data,
		}
	case "Rebase":
		nc, err1 := num("newCollateral")
		nd, err2 := num("newDebt")
		nf, err3 := num("newFixedLeg")
		nb, err4 := num("newBond")
		vc, err5 := num("venueCollateral")
		vd, err6 := num("venueDebt")
		bd, err7 := num("badDebt")
		if err := firstErr(err1, err2, err3, err4, err5, err6, err7); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindRebase
		ev.Payload = &iris.RebasePayload{
			NewCollateral: nc, NewDebt: nd, NewFixedLeg: nf, NewBond: nb,
			VenueCollateral: vc, VenueDebt: vd, BadDebt: bd,
		}
	case "Escape":
		vc, err1 := num("venueCollateral")
		vd, err2 := num("venueDebt")
		if err := firstErr(err1, err2); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindEscape
		ev.Payload = &iris.EscapePayload{VenueCollateral: vc, VenueDebt: vd}
	case "Claimable":
		token, err1 := addrArg(args, "token")
		account, err2 := addrArg(args, "account")
		amount, err3 := num("amount")
		if err := firstErr(err1, err2, err3); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindClaimable
		ev.Payload = &iris.ClaimablePayload{Token: token, Account: account, Amount: amount}
	case "Claim":
		token, err1 := addrArg(args, "token")
		onBehalf, err2 := addrArg(args, "onBehalf")
		receiver, err3 := addrArg(args, "receiver")
		amount, err4 := num("amount")
		if err := firstErr(err1, err2, err3, err4); err != nil {
			return ev, err
		}
		ev.Kind = iris.KindClaim
		ev.Payload = &iris.ClaimPayload{
			Token: token, OnBehalf: onBehalf, Receiver: receiver, Amount: amount,
		}
	default:
		return ev, fmt.Errorf("no iris payload mapping for kind %q", row.Kind)
	}
	return ev, nil
}

// amountKinds maps the amount-style event names onto their iris kinds.
var amountKinds = map[string]iris.Kind{
	"SupplyCollateral":   iris.KindSupplyCollateral,
	"WithdrawCollateral": iris.KindWithdrawCollateral,
	"SupplyBond":         iris.KindSupplyBond,
	"WithdrawBond":       iris.KindWithdrawBond,
	"LiquidateBond":      iris.KindLiquidateBond,
}

// takePayload builds the iris TakePayload from the stored row (quote amounts
// and indices) plus the two externally resolved values.
func (c *Converter) takePayload(ctx context.Context, row models.EventRow) (*iris.TakePayload, error) {
	if c.enricher == nil {
		return nil, fmt.Errorf("take for %s: no TakeEnricher configured", row.Pod)
	}
	var a indexer.TakeArgs
	if err := json.Unmarshal(row.Payload, &a); err != nil {
		return nil, fmt.Errorf("take args: %w", err)
	}
	info, err := c.enricher.TakeInfo(ctx, row)
	if err != nil {
		return nil, fmt.Errorf("enrich take for %s: %w", row.Pod, err)
	}

	if row.Collateral == nil || row.Debt == nil || row.Bond == nil {
		return nil, fmt.Errorf("take without quote amounts (collateral=%v debt=%v bond=%v)",
			row.Collateral, row.Debt, row.Bond)
	}
	if row.VenueID == nil || row.Data == nil {
		return nil, fmt.Errorf("take without venueId/data")
	}
	collIdx, err := bigFromPtr(row.CollateralIndex)
	if err != nil {
		return nil, fmt.Errorf("collateral index: %w", err)
	}
	debtIdx, err := bigFromPtr(row.DebtIndex)
	if err != nil {
		return nil, fmt.Errorf("debt index: %w", err)
	}
	if collIdx == nil || debtIdx == nil {
		return nil, fmt.Errorf("take without collateral/debt index")
	}
	data, err := hex.DecodeString(strings.TrimPrefix(*row.Data, "0x"))
	if err != nil {
		return nil, fmt.Errorf("quote data hex: %w", err)
	}

	// Every stored decimal is parsed through dec, so a malformed payload yields
	// an error naming the field instead of panicking the consumer goroutine.
	collateral, err := bigFromPtr(row.Collateral)
	if err != nil {
		return nil, fmt.Errorf("collateral: %w", err)
	}
	debt, err := bigFromPtr(row.Debt)
	if err != nil {
		return nil, fmt.Errorf("debt: %w", err)
	}
	bond, err := bigFromPtr(row.Bond)
	if err != nil {
		return nil, fmt.Errorf("bond: %w", err)
	}

	// The remaining fields are plain decimal strings of the stored TakeArgs;
	// each one is parsed individually so the error names the broken field.
	venueBitmap, err := dec(a.VenueBitmap)
	if err != nil {
		return nil, fmt.Errorf("quote venueBitmap: %w", err)
	}
	fixedRate, err := dec(a.FixedRate)
	if err != nil {
		return nil, fmt.Errorf("quote fixedRate: %w", err)
	}
	duration, err := dec(a.Duration)
	if err != nil {
		return nil, fmt.Errorf("quote duration: %w", err)
	}
	overdueRate, err := dec(a.OverdueRate)
	if err != nil {
		return nil, fmt.Errorf("quote overdueRate: %w", err)
	}
	overduePeriod, err := dec(a.OverduePeriod)
	if err != nil {
		return nil, fmt.Errorf("quote overduePeriod: %w", err)
	}
	bondLltv, err := dec(a.BondLltv)
	if err != nil {
		return nil, fmt.Errorf("quote bondLltv: %w", err)
	}

	quote := iris.Quote{
		Borrower:        a.Borrower,
		Solver:          a.Solver,
		CollateralToken: a.CollateralToken,
		DebtToken:       a.DebtToken,
		Collateral:      collateral,
		Debt:            debt,
		Bond:            bond,
		VenueBitmap:     venueBitmap,
		FixedRate:       fixedRate,
		Duration:        duration,
		OverdueRate:     overdueRate,
		OverduePeriod:   overduePeriod,
		BondLltv:        bondLltv,
		VenueID:         big.NewInt(int64(*row.VenueID)),
		Data:            data,
	}
	return &iris.TakePayload{
		Quote:           quote,
		CollateralIndex: collIdx,
		DebtIndex:       debtIdx,
		BondRequirement: info.BondRequirement,
		Fee:             info.Fee,
	}, nil
}

// --- payload arg helpers ---------------------------------------------------

// argBig reads a numeric argument in any of the shapes it arrives in:
// decimal string / JSON number (rawJSON payloads) or *big.Int (abi unpack).
func argBig(args map[string]any, name string) (*big.Int, error) {
	raw, ok := args[name]
	if !ok || raw == nil {
		return nil, fmt.Errorf("arg %q missing", name)
	}
	switch v := raw.(type) {
	case *big.Int:
		return v, nil
	case string:
		parsed, ok := new(big.Int).SetString(v, 10)
		if !ok {
			return nil, fmt.Errorf("arg %q is not decimal: %q", name, v)
		}
		return parsed, nil
	case float64: // JSON number (uint8 venueId)
		return big.NewInt(int64(v)), nil
	default:
		return nil, fmt.Errorf("arg %q has unexpected type %T", name, raw)
	}
}

// argHex reads a "0x..." byte argument.
func argHex(args map[string]any, name string) ([]byte, error) {
	raw, ok := args[name]
	if !ok || raw == nil {
		return nil, fmt.Errorf("arg %q missing", name)
	}
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("arg %q has type %T, want hex string", name, raw)
	}
	out, err := hex.DecodeString(strings.TrimPrefix(s, "0x"))
	if err != nil {
		return nil, fmt.Errorf("arg %q hex: %w", name, err)
	}
	return out, nil
}

// addrArg reads an address argument — common.Address from an ABI unpack or a
// lowercase hex string from a rawJSON payload — as a normalized string.
func addrArg(args map[string]any, name string) (string, error) {
	raw, ok := args[name]
	if !ok || raw == nil {
		return "", fmt.Errorf("arg %q missing", name)
	}
	switch v := raw.(type) {
	case common.Address:
		return models.NormalizeAddress(v.Hex()), nil
	case string:
		return models.NormalizeAddress(v), nil
	default:
		return "", fmt.Errorf("arg %q has type %T, want address", name, raw)
	}
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// dec parses a stored decimal string. A malformed payload returns an error
// instead of panicking: the converter runs on the analytics consumer
// goroutine, where a panic used to take the whole process down.
func dec(s string) (*big.Int, error) {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, fmt.Errorf("not an unsigned decimal: %q", s)
	}
	return v, nil
}

// bigFromPtr parses an optional stored decimal: a missing field stays nil (the
// caller decides whether that is acceptable), a malformed one is an error.
func bigFromPtr(s *string) (*big.Int, error) {
	if s == nil {
		return nil, nil
	}
	return dec(*s)
}

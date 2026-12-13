package venue

import (
	"fmt"
	"math/big"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// PodViewLabels names the seven per-pod sub-calls in call order. Both call
// sites (the health worker and -health-check) index their WARNs and error
// messages by this list, so it lives here once instead of twice.
var PodViewLabels = [...]string{
	"Iris.getPosition", "Iris.getLoan", "Iris.accrueLegsView",
	"adapter.indices", "adapter.price", "adapter.lltv", "adapter.positionAssets",
}

// BlmLabels names the two bond-threshold sub-calls, in call order.
var BlmLabels = [...]string{"Blm.slope", "Blm.intercept"}

// AllCallLabels returns the full -health-check call list: the seven pod-view
// calls followed by the two Blm calls (the order the batch is packed in).
func AllCallLabels() []string {
	out := make([]string, 0, len(PodViewLabels)+len(BlmLabels))
	out = append(out, PodViewLabels[:]...)
	return append(out, BlmLabels[:]...)
}

// PodState is everything one pod's view-call block needs. All of it comes from
// the pod's stored row, which is why the whole block fits into ONE aggregate3.
type PodState struct {
	Pod             string
	CollateralToken string
	DebtToken       string
	VenueID         uint8
	VenueData       []byte
}

// PodStateFromRow converts a stored pod snapshot into the input of a
// view-call block. v is the venue the caller already resolved through
// VenueOf/ByID, so the conversion itself cannot fail.
func PodStateFromRow(row models.PodUpsert, v Venue) PodState {
	return PodState{
		Pod:             row.Pod,
		CollateralToken: row.CollateralToken,
		DebtToken:       row.DebtToken,
		VenueID:         v.ID,
		VenueData:       hexBytes(row.VenueData),
	}
}

// PodStateFromIris builds the same input from the in-memory ledger types —
// the path iris.IndicesProvider takes (the venue reader's Indices).
func PodStateFromIris(pod string, loan iris.Loan, pos iris.Position) PodState {
	return PodState{
		Pod:             pod,
		CollateralToken: loan.CollateralToken,
		DebtToken:       loan.DebtToken,
		VenueID:         pos.VenueID,
		VenueData:       pos.Data,
	}
}

func DataBytes(s *string) []byte {
	return hexBytes(s)
}

func hexBytes(s *string) []byte {
	if s == nil || *s == "" {
		return nil
	}
	return common.FromHex(*s)
}

// pack builds one sub-call of a batch. Every venue sub-call runs with
// AllowFailure=true: one reverted sub-call degrades only its own item instead
// of failing the whole aggregate3 (multicall.Pack sets the flag; it is set
// again here so the invariant is greppable at the call site).
func pack(a abi.ABI, target common.Address, method string, args ...any) (multicall.Call, error) {
	c, err := multicall.Pack(a, target, method, args...)
	if err != nil {
		return multicall.Call{}, err
	}
	c.AllowFailure = true
	return c, nil
}

// VenueCalls packs the three adapter view calls of one pod:
//
//	adapter.indices(coll, debt, venueData) — fresh collateral/debt indices
//	adapter.price(coll, debt, venueData)   — venue price
//	adapter.lltv(coll, debt, venueData)    — venue LLTV
//
// This is the half the venue reader refreshes; the Iris half stays with the
// caller (see PodViewCalls).
func (r *Registry) VenueCalls(v Venue, s PodState) ([]multicall.Call, error) {
	coll := common.HexToAddress(s.CollateralToken)
	debt := common.HexToAddress(s.DebtToken)
	out := make([]multicall.Call, 0, 3)
	for _, method := range [...]string{"indices", "price", "lltv"} {
		c, err := pack(v.ABI, v.Adapter, method, coll, debt, s.VenueData)
		if err != nil {
			return nil, fmt.Errorf("pack adapter.%s for pod %s: %w", method, s.Pod, err)
		}
		out = append(out, c)
	}
	return out, nil
}

// PodViewCalls packs the seven per-pod view calls in the fixed order of
// PodViewLabels: the Iris dependency closure of calc.AccrueLegsView plus the
// four adapter calls (indices, price, lltv, positionAssets). It is the one
// place that list is written down — the health worker and -health-check both
// call it.
func (r *Registry) PodViewCalls(irisAddr common.Address, v Venue, s PodState) ([]multicall.Call, error) {
	pod := common.HexToAddress(s.Pod)
	coll := common.HexToAddress(s.CollateralToken)
	debt := common.HexToAddress(s.DebtToken)
	irisCalls := [...]struct {
		method string
		args   []any
	}{
		{"getPosition", []any{pod}},
		{"getLoan", []any{pod}},
		{"accrueLegsView", []any{pod}},
	}
	out := make([]multicall.Call, 0, len(irisCalls)+4)
	for _, c := range irisCalls {
		call, err := pack(r.irisABI, irisAddr, c.method, c.args...)
		if err != nil {
			return nil, fmt.Errorf("pack Iris.%s for pod %s: %w", c.method, s.Pod, err)
		}
		out = append(out, call)
	}
	venueCalls, err := r.VenueCalls(v, s)
	if err != nil {
		return nil, err
	}
	out = append(out, venueCalls...)

	// The venue's own balances of the pod — the input of venue_hf and
	// venue_liquidation_price. IVenueAdapter.positionAssets (IVenueAdapter.sol:18)
	// exists on all three adapters, so the call is always packable.
	assets, err := pack(v.ABI, v.Adapter, "positionAssets", pod, coll, debt, s.VenueData)
	if err != nil {
		return nil, fmt.Errorf("pack adapter.positionAssets for pod %s: %w", s.Pod, err)
	}
	return append(out, assets), nil
}

// BlmParams is the bond threshold of one debt token: Blm.slope and
// Blm.intercept (Blm.sol:16-17, public mappings). Both are constant per debt
// token, which is why they are read once and cached.
type BlmParams struct {
	Slope     *big.Int
	Intercept *big.Int
}

// BlmCalls packs the two bond-threshold sub-calls for one debt token.
func (r *Registry) BlmCalls(blmAddr, debtToken common.Address) ([]multicall.Call, error) {
	slope, err := pack(r.blmABI, blmAddr, "slope", debtToken)
	if err != nil {
		return nil, fmt.Errorf("pack Blm.slope(%s): %w", debtToken.Hex(), err)
	}
	intercept, err := pack(r.blmABI, blmAddr, "intercept", debtToken)
	if err != nil {
		return nil, fmt.Errorf("pack Blm.intercept(%s): %w", debtToken.Hex(), err)
	}
	return []multicall.Call{slope, intercept}, nil
}

// DecodeBlm unpacks a slope/intercept result pair. A reverted sub-call is
// reported as an error naming it — never as a batch failure.
func (r *Registry) DecodeBlm(slope, intercept multicall.Result) (BlmParams, error) {
	s, err := multicall.DecodeResult[*big.Int](r.blmABI, "slope", slope)
	if err != nil {
		return BlmParams{}, err
	}
	i, err := multicall.DecodeResult[*big.Int](r.blmABI, "intercept", intercept)
	if err != nil {
		return BlmParams{}, err
	}
	return BlmParams{Slope: s, Intercept: i}, nil
}

// DecodeIndices unpacks the two fresh venue indices of an adapter.indices
// result — the values iris.IndicesProvider returns.
func (r *Registry) DecodeIndices(v Venue, res multicall.Result) (collateralIndex, debtIndex *big.Int, err error) {
	out, err := multicall.DecodeResults(v.ABI, "indices", res)
	if err != nil {
		return nil, nil, err
	}
	if len(out) != 2 {
		return nil, nil, fmt.Errorf("indices: %d outputs, want 2", len(out))
	}
	collateralIndex, ok1 := out[0].(*big.Int)
	debtIndex, ok2 := out[1].(*big.Int)
	if !ok1 || !ok2 {
		return nil, nil, fmt.Errorf("indices: outputs are %T/%T, want *big.Int", out[0], out[1])
	}
	return collateralIndex, debtIndex, nil
}

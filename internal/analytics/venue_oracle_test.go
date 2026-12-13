package analytics

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/config"
	contractabi "github.com/elishazesdev/irisscan/internal/provider/abi"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"
	"github.com/elishazesdev/irisscan/internal/provider/venue"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

// Addresses of the oracle fixture (mainnet config values).
const (
	testIrisAddr    = "0x77310475712D7a127D694B3e9D186d9f4a423bd9"
	testBlmAddr     = "0xB0ffB27D9D7f160d588c669329F807e58aDd4eeF"
	testAaveAdapter = "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A"
	testAaveMarket  = "0x87870Bca3F3fD6335C3F4ce8a392D693B3fD4E9F"
)

// mcCall/mcReturn mirror the Multicall3 structs as they come out of the packed
// calldata and go back into the packed response — the same conversion
// multicall.Client performs (see internal/provider/venue/helpers_test.go).
type mcCall struct {
	Target       common.Address `json:"target"`
	AllowFailure bool           `json:"allowFailure"`
	CallData     []byte         `json:"callData"`
}

type mcReturn struct {
	Success    bool   `json:"success"`
	ReturnData []byte `json:"returnData"`
}

// Fixture errors: they only surface if the fixture itself is broken, which is
// exactly what a test failure should say.
var (
	errShortCalldata      = errors.New("oracle caller: calldata too short")
	errUnexpectedCallType = errors.New("oracle caller: unexpected call type")
)

// oracleCaller is the ContractCaller the REAL venue.Reader runs against: it
// unpacks the aggregate3 request and answers adapter.indices/price/lltv by
// selector. It counts the eth_calls that reached it, which is how the tests
// prove the prewarm happened and the valuation did not fall back to a
// per-pod round trip.
type oracleCaller struct {
	adapterABI abi.ABI
	multicall  abi.ABI
	collIndex  *big.Int
	debtIndex  *big.Int
	calls      int
}

// static check: the fake satisfies the interface the reader dials.
var _ multicall.ContractCaller = (*oracleCaller)(nil)

func newOracleCaller(t *testing.T, reg *venue.Registry) *oracleCaller {
	t.Helper()
	mcABI, err := abi.JSON(bytes.NewReader(contractabi.Multicall3ABI))
	if err != nil {
		t.Fatalf("parse multicall3 abi: %v", err)
	}
	// Both indices must be >= what the Take stored (1e18), otherwise
	// iris.AccrueLegsView underflows on the index delta.
	idx, ok := new(big.Int).SetString("2000000000000000000", 10)
	if !ok {
		t.Fatal("fixture: cannot build the index")
	}
	return &oracleCaller{
		adapterABI: reg.All()[0].ABI,
		multicall:  mcABI,
		collIndex:  idx,
		debtIndex:  new(big.Int).Set(idx),
	}
}

// CallContract answers one aggregate3 round trip and counts it.
func (c *oracleCaller) CallContract(_ context.Context, msg ethereum.CallMsg, _ *big.Int) ([]byte, error) {
	c.calls++
	if len(msg.Data) < 4 {
		return nil, errShortCalldata
	}
	// abi.Pack prepends the selector; the arguments start at byte 4.
	out, err := c.multicall.Methods["aggregate3"].Inputs.Unpack(msg.Data[4:])
	if err != nil {
		return nil, err
	}
	calls, ok := abi.ConvertType(out[0], new([]mcCall)).(*[]mcCall)
	if !ok {
		return nil, errUnexpectedCallType
	}

	results := make([]mcReturn, len(*calls))
	for i, call := range *calls {
		if len(call.CallData) < 4 {
			results[i] = mcReturn{Success: false}
			continue
		}
		sel := call.CallData[:4]
		var (
			m      abi.Method
			packed []byte
		)
		switch {
		case bytes.Equal(sel, c.adapterABI.Methods["indices"].ID):
			m = c.adapterABI.Methods["indices"]
			packed, err = m.Outputs.Pack(c.collIndex, c.debtIndex)
		case bytes.Equal(sel, c.adapterABI.Methods["price"].ID):
			m = c.adapterABI.Methods["price"]
			packed, err = m.Outputs.Pack(big.NewInt(1))
		case bytes.Equal(sel, c.adapterABI.Methods["lltv"].ID):
			m = c.adapterABI.Methods["lltv"]
			packed, err = m.Outputs.Pack(big.NewInt(2))
		default:
			results[i] = mcReturn{Success: false}
			continue
		}
		results[i] = mcReturn{Success: err == nil, ReturnData: packed}
	}
	return c.multicall.Methods["aggregate3"].Outputs.Pack(results)
}

// newTestReader wires the REAL venue.Reader over the fake caller: the same
// construction cmd/irisscan/newApp performs, minus the network.
func newTestReader(t *testing.T) (*venue.Reader, *oracleCaller) {
	t.Helper()
	reg, err := venue.NewRegistry([]config.VenueConfig{{
		ID: 0, Name: "aave_v3", Adapter: testAaveAdapter, Market: testAaveMarket,
	}})
	if err != nil {
		t.Fatalf("venue.NewRegistry: %v", err)
	}
	caller := newOracleCaller(t, reg)
	mc, err := multicall.New(caller, common.HexToAddress(testAaveMarket))
	if err != nil {
		t.Fatalf("multicall.New: %v", err)
	}
	reader, err := venue.NewReader(reg, mc,
		common.HexToAddress(testIrisAddr), common.HexToAddress(testBlmAddr),
		venue.Config{}, nil)
	if err != nil {
		t.Fatalf("venue.NewReader: %v", err)
	}
	return reader, caller
}

// TestBalancesAtIsReachableWithTheRealReader is the wiring proof for the
// accessor: proc/engine/store stay private, yet the ledger-wide valuation runs
// against a real venue.Reader. It also pins the prewarm contract — exactly one
// eth_call, issued by Refresh, and none from the valuation itself.
func TestBalancesAtIsReachableWithTheRealReader(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, _, _ := newTestService(t, &fakeEnricher{})
	r.NoError(svc.Apply(ctx, batch(takeRow(t, 100, testPodA))))

	reader, caller := newTestReader(t)
	// The refresh loop is what pins the head; without this the accessor
	// refuses to value at all.
	reader.SetHead(26_399_000)

	// One hour after the Take, so BalancesAt actually consults the provider.
	ts := time.Unix(1_700_000_000+100+3600, 0)
	trial, err := svc.BalancesAt(ctx, ts, reader, false)
	r.NoError(err)
	r.NotEmpty(trial, "the ledger-wide trial balance must come back")
	r.Equal(1, caller.calls,
		"the prewarm must fill the cache: one aggregate3, and the valuation must not add a per-pod one")
}

// TestBalancesAtRejectsUnpinnedOracle: the prewarm precondition is enforced,
// not merely documented — an oracle that was never pinned would value against
// "latest" and mix blocks, so the call fails before any RPC is issued.
func TestBalancesAtRejectsUnpinnedOracle(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	svc, _, _ := newTestService(t, &fakeEnricher{})
	r.NoError(svc.Apply(ctx, batch(takeRow(t, 100, testPodA))))

	reader, caller := newTestReader(t) // Head() == 0 on purpose

	_, err := svc.BalancesAt(ctx, time.Unix(1_700_000_400, 0), reader, false)
	r.Error(err)
	r.Contains(err.Error(), "not pinned to a block")
	r.Zero(caller.calls, "the precondition must be checked before any eth_call")
}

// TestBalancesAtRequiresOracle: a nil oracle is a configuration error, not a
// silent run with a provider that returns nothing.
func TestBalancesAtRequiresOracle(t *testing.T) {
	r := require.New(t)
	svc, _, _ := newTestService(t, &fakeEnricher{})

	_, err := svc.BalancesAt(context.Background(), time.Now(), nil, false)
	r.Error(err)
	r.Contains(err.Error(), "venue oracle is required")
}

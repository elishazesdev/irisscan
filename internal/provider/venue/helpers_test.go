package venue

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"

	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/elishazesdev/irisscan/internal/models"

	contractabi "github.com/elishazesdev/irisscan/internal/provider/abi"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Well-known addresses of the test fixtures (mainnet config values).
const (
	testIrisAddr     = "0x77310475712D7a127D694B3e9D186d9f4a423bd9"
	testBlmAddr      = "0xB0ffB27D9D7f160d588c669329F807e58aDd4eeF"
	testAaveAdapter  = "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A"
	testMorphoAddr   = "0xD64667D3162c49149cF455780d1e0062232F667b"
	testAaveMarket   = "0x87870Bca3F3fD6335C3F4ce8a392D693B3fD4E9F"
	testCollToken    = "0xdddddddddddddddddddddddddddddddddddddddd"
	testDebtToken    = "0xeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	testVenueDataHex = "0x0000000000000000000000000000000000000000000000000000000000000001"
)

// mcCall mirrors Multicall3.Call3 as it comes back out of the packed
// aggregate3 calldata (the same conversion multicall.Client performs).
type mcCall struct {
	Target       common.Address `json:"target"`
	AllowFailure bool           `json:"allowFailure"`
	CallData     []byte         `json:"callData"`
}

// mcReturn mirrors Multicall3.Return — the shape multicall.Client decodes.
type mcReturn struct {
	Success    bool   `json:"success"`
	ReturnData []byte `json:"returnData"`
}

// decodeCalls unpacks the sub-calls of a packed aggregate3 request.
func decodeCalls(data []byte) ([]mcCall, error) {
	parsed, err := abi.JSON(bytes.NewReader(contractabi.Multicall3ABI))
	if err != nil {
		return nil, err
	}
	if len(data) < 4 {
		return nil, errors.New("aggregate3: calldata too short")
	}
	// abi.Pack prepends the selector; the arguments start at byte 4.
	out, err := parsed.Methods["aggregate3"].Inputs.Unpack(data[4:])
	if err != nil {
		return nil, err
	}
	if len(out) != 1 {
		return nil, errors.New("aggregate3: expected one output")
	}
	calls, ok := abi.ConvertType(out[0], new([]mcCall)).(*[]mcCall)
	if !ok {
		return nil, errors.New("aggregate3: unexpected call type")
	}
	return *calls, nil
}

// encodeResults packs sub-call outcomes the way multicall.Client unpacks them.
func encodeResults(results []mcReturn) ([]byte, error) {
	parsed, err := abi.JSON(bytes.NewReader(contractabi.Multicall3ABI))
	if err != nil {
		return nil, err
	}
	return parsed.Methods["aggregate3"].Outputs.Pack(results)
}

// testRegistry builds the registry the tests run against: one Aave-style and
// one Morpho-style venue, both resolved through the production registry.
func testRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistry([]config.VenueConfig{
		{ID: 0, Name: "aave_v3", Adapter: testAaveAdapter, Market: testAaveMarket},
		{ID: 2, Name: "morpho_blue", Adapter: testMorphoAddr, Market: testAaveMarket},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return reg
}

// script answers aggregate3 sub-calls by selector with fixed values. The
// reader only ever packs adapter.* (and Blm.* through Bond); revert lists the
// selectors that must come back as Success=false.
type script struct {
	adapterABI abi.ABI
	blmABI     abi.ABI
	collIndex  *big.Int
	debtIndex  *big.Int
	price      *big.Int
	lltv       *big.Int
	slope      *big.Int
	intercept  *big.Int
	revert     map[string]bool
	// revertTarget fails every sub-call sent to this adapter, so a test can
	// make ONE pod of a chunk fail while its neighbours succeed.
	revertTarget common.Address
}

func newScript(t *testing.T, reg *Registry) *script {
	t.Helper()
	return &script{
		adapterABI: reg.All()[0].ABI,
		blmABI:     reg.BlmABI(),
		collIndex:  big.NewInt(1_000_000),
		debtIndex:  big.NewInt(2_000_000),
		price:      big.NewInt(3_000_000),
		lltv:       big.NewInt(850_000_000_000_000_000),
		slope:      big.NewInt(83_460_000_000_000),
		intercept:  big.NewInt(0),
		revert:     map[string]bool{},
	}
}

// respond produces the aggregate3 outcome for a packed batch.
func (s *script) respond(calls []mcCall) ([]mcReturn, error) {
	out := make([]mcReturn, len(calls))
	for i, c := range calls {
		if s.revertTarget != (common.Address{}) && c.Target == s.revertTarget {
			out[i] = mcReturn{Success: false, ReturnData: []byte{0x08}}
			continue
		}
		if len(c.CallData) < 4 {
			out[i] = mcReturn{Success: false}
			continue
		}
		sel := c.CallData[:4]
		pack := func(method string, args ...any) {
			if s.revert[method] {
				out[i] = mcReturn{Success: false, ReturnData: []byte{0x08, c.CallData[0]}}
				return
			}
			m, ok := s.adapterABI.Methods[method]
			if !ok {
				m, ok = s.blmABI.Methods[method]
			}
			if !ok {
				out[i] = mcReturn{Success: false}
				return
			}
			packed, err := m.Outputs.Pack(args...)
			out[i] = mcReturn{Success: err == nil, ReturnData: packed}
		}
		switch {
		case bytes.Equal(sel, s.adapterABI.Methods["indices"].ID):
			pack("indices", s.collIndex, s.debtIndex)
		case bytes.Equal(sel, s.adapterABI.Methods["price"].ID):
			pack("price", s.price)
		case bytes.Equal(sel, s.adapterABI.Methods["lltv"].ID):
			pack("lltv", s.lltv)
		case bytes.Equal(sel, s.blmABI.Methods["slope"].ID):
			pack("slope", s.slope)
		case bytes.Equal(sel, s.blmABI.Methods["intercept"].ID):
			pack("intercept", s.intercept)
		default:
			out[i] = mcReturn{Success: false}
		}
	}
	return out, nil
}

// fakeCaller is the ContractCaller the tests run the reader against: it
// records every aggregate3 batch (its sub-calls and the block it was pinned
// to) and answers from the script. failFirst makes the first n calls fail at
// the transport level, which is what the retry path is exercised with.
type fakeCaller struct {
	mu        sync.Mutex
	script    *script
	failFirst int
	err       error

	batches [][]mcCall
	blocks  []*big.Int
}

func (f *fakeCaller) CallContract(_ context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.failFirst > 0 {
		f.failFirst--
		return nil, errors.New("transient rpc failure")
	}
	if f.err != nil {
		return nil, f.err
	}
	calls, err := decodeCalls(msg.Data)
	if err != nil {
		return nil, err
	}
	results, err := f.script.respond(calls)
	if err != nil {
		return nil, err
	}
	packed, err := encodeResults(results)
	if err != nil {
		return nil, err
	}
	f.batches = append(f.batches, calls)
	if blockNumber != nil {
		cp := new(big.Int).Set(blockNumber)
		f.blocks = append(f.blocks, cp)
	} else {
		f.blocks = append(f.blocks, nil)
	}
	return packed, nil
}

// count is the number of eth_calls that actually reached the node.
func (f *fakeCaller) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.batches)
}

// subCalls returns the sub-calls of the i-th eth_call.
func (f *fakeCaller) subCalls(i int) []mcCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.batches[i]
}

// blockOf returns the block the i-th eth_call was pinned to (0 = latest).
func (f *fakeCaller) blockOf(i int) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blocks[i] == nil {
		return 0
	}
	return f.blocks[i].Int64()
}

// newTestReader wires a Reader over the test registry and a scripted caller.
// cfg is applied as given so a test can pin the tunables it exercises.
func newTestReader(t *testing.T, cfg Config) (*Reader, *fakeCaller, *Registry) {
	t.Helper()
	reg := testRegistry(t)
	caller := &fakeCaller{script: newScript(t, reg)}
	mc, err := multicall.New(caller, common.HexToAddress(testAaveMarket))
	if err != nil {
		t.Fatalf("multicall.New: %v", err)
	}
	r, err := NewReader(reg, mc,
		common.HexToAddress(testIrisAddr), common.HexToAddress(testBlmAddr),
		cfg, nil)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	return r, caller, reg
}

// testPodState is one pod on the Aave-style venue at venue id 0.
func testPodState(pod, coll, debt, data string) PodState {
	return PodState{
		Pod:             pod,
		CollateralToken: coll,
		DebtToken:       debt,
		VenueID:         0,
		VenueData:       common.FromHex(data),
	}
}

// testWorkerRow is a stored pod snapshot on venue 0 — the input both call
// sites (the health worker and -health-check) start from.
func testWorkerRow() models.PodUpsert {
	id := int16(0)
	data := testVenueDataHex
	return models.PodUpsert{
		ChainID:         1,
		Pod:             "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CollateralToken: testCollToken,
		DebtToken:       testDebtToken,
		VenueID:         &id,
		VenueData:       &data,
	}
}

package eth

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

const multicall3Address = "0xcA11bde05977b3631167028862bE2a173976CA11"

type capturedCall struct {
	msg         ethereum.CallMsg
	blockNumber *big.Int
}

type mockContractCaller struct {
	resp  []byte
	err   error
	calls []capturedCall
}

func (m *mockContractCaller) CallContract(_ context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error) {
	m.calls = append(m.calls, capturedCall{msg: msg, blockNumber: blockNumber})
	return m.resp, m.err
}

func newTestMulticall(t *testing.T, caller ContractCaller) *multicall3 {
	t.Helper()
	m, err := newMulticall3(caller, common.HexToAddress(multicall3Address))
	if err != nil {
		t.Fatalf("newMulticall3: %v", err)
	}
	return m
}

func packAggregate3(t *testing.T, results []Result3) []byte {
	t.Helper()
	parsed, err := abi.JSON(strings.NewReader(multicall3ABIJSON))
	if err != nil {
		t.Fatalf("parse multicall3 abi: %v", err)
	}
	packed, err := parsed.Methods["aggregate3"].Outputs.Pack(results)
	if err != nil {
		t.Fatalf("pack aggregate3 output: %v", err)
	}
	return packed
}

func TestNewMulticall3_ParsesABI(t *testing.T) {
	m := newTestMulticall(t, &mockContractCaller{})

	method, ok := m.abi.Methods["aggregate3"]
	if !ok {
		t.Fatal("aggregate3 method missing from the parsed ABI")
	}
	if len(method.Inputs) != 1 || method.Inputs[0].Name != "calls" {
		t.Errorf("inputs = %+v, want a single \"calls\" argument", method.Inputs)
	}
	if len(method.ID) != 4 {
		t.Errorf("selector = %x, want 4 bytes", method.ID)
	}
}

func TestAggregate3_EmptyCallsSkipTheNode(t *testing.T) {
	caller := &mockContractCaller{resp: []byte{0x01}}
	m := newTestMulticall(t, caller)

	got, err := m.Aggregate3(context.Background(), nil, nil)
	if err != nil {
		t.Fatalf("Aggregate3: %v", err)
	}
	if got != nil {
		t.Errorf("results = %v, want nil", got)
	}
	if len(caller.calls) != 0 {
		t.Errorf("CallContract called %d times, want 0", len(caller.calls))
	}
}

func TestAggregate3_PacksRequestAndForwardsBlock(t *testing.T) {
	caller := &mockContractCaller{
		resp: packAggregate3(t, []Result3{{Success: true, ReturnData: []byte{0xab, 0xcd}}}),
	}
	m := newTestMulticall(t, caller)

	calls := []Call3{
		{Target: common.HexToAddress("0x1111111111111111111111111111111111111111"), AllowFailure: true, CallData: []byte{0xde, 0xad}},
		{Target: common.HexToAddress("0x2222222222222222222222222222222222222222"), AllowFailure: false, CallData: []byte{0xbe, 0xef}},
	}
	block := big.NewInt(26348673)

	results, err := m.Aggregate3(context.Background(), calls, block)
	if err != nil {
		t.Fatalf("Aggregate3: %v", err)
	}
	if len(results) != 1 || !results[0].Success || !bytes.Equal(results[0].ReturnData, []byte{0xab, 0xcd}) {
		t.Fatalf("results = %+v, want one successful call returning abcd", results)
	}

	if len(caller.calls) != 1 {
		t.Fatalf("CallContract called %d times, want 1", len(caller.calls))
	}
	got := caller.calls[0]

	if got.msg.To == nil || *got.msg.To != common.HexToAddress(multicall3Address) {
		t.Errorf("call target = %v, want the multicall3 contract", got.msg.To)
	}
	if got.blockNumber == nil || got.blockNumber.Cmp(block) != 0 {
		t.Errorf("block = %v, want %s", got.blockNumber, block)
	}
	if len(got.msg.Data) < 4 {
		t.Fatalf("calldata = %x, want at least the 4-byte selector", got.msg.Data)
	}

	parsed, err := abi.JSON(strings.NewReader(multicall3ABIJSON))
	if err != nil {
		t.Fatalf("parse multicall3 abi: %v", err)
	}
	if !bytes.Equal(got.msg.Data[:4], parsed.Methods["aggregate3"].ID) {
		t.Errorf("selector = %x, want %x", got.msg.Data[:4], parsed.Methods["aggregate3"].ID)
	}

	wantCalldata, err := parsed.Pack("aggregate3", calls)
	if err != nil {
		t.Fatalf("repack aggregate3: %v", err)
	}
	if !bytes.Equal(got.msg.Data, wantCalldata) {
		t.Errorf("calldata = %x, want %x", got.msg.Data, wantCalldata)
	}
}

func TestAggregate3_UnpacksHandCraftedResponse(t *testing.T) {
	const rawHex = "0x" +
		"0000000000000000000000000000000000000000000000000000000000000020" + // offset to array
		"0000000000000000000000000000000000000000000000000000000000000001" + // length 1
		"0000000000000000000000000000000000000000000000000000000000000020" + // element offset
		"0000000000000000000000000000000000000000000000000000000000000001" + // success = true
		"0000000000000000000000000000000000000000000000000000000000000040" + // offset to bytes
		"0000000000000000000000000000000000000000000000000000000000000002" + // bytes length
		"abcd000000000000000000000000000000000000000000000000000000000000" // bytes data

	caller := &mockContractCaller{resp: hexutil.MustDecode(rawHex)}
	m := newTestMulticall(t, caller)

	results, err := m.Aggregate3(context.Background(), []Call3{{Target: common.Address{1}}}, nil)
	if err != nil {
		t.Fatalf("Aggregate3: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	if !results[0].Success {
		t.Error("success = false, want true")
	}
	if !bytes.Equal(results[0].ReturnData, []byte{0xab, 0xcd}) {
		t.Errorf("returnData = %x, want abcd", results[0].ReturnData)
	}
}

func TestAggregate3_LatestBlockWhenNil(t *testing.T) {
	caller := &mockContractCaller{resp: packAggregate3(t, []Result3{{Success: true}})}
	m := newTestMulticall(t, caller)

	if _, err := m.Aggregate3(context.Background(), []Call3{{Target: common.Address{1}}}, nil); err != nil {
		t.Fatalf("Aggregate3: %v", err)
	}
	if got := caller.calls[0].blockNumber; got != nil {
		t.Errorf("block = %v, want nil (latest)", got)
	}
}

func TestAggregate3_PropagatesCallError(t *testing.T) {
	caller := &mockContractCaller{err: errors.New("node is syncing")}
	m := newTestMulticall(t, caller)

	_, err := m.Aggregate3(context.Background(), []Call3{{Target: common.Address{1}}}, nil)
	if err == nil {
		t.Fatal("Aggregate3 succeeded although the node failed")
	}
	if !strings.Contains(err.Error(), "multicall3 CallContract") {
		t.Errorf("err = %q, want it to contain %q", err, "multicall3 CallContract")
	}
	if !strings.Contains(err.Error(), "node is syncing") {
		t.Errorf("err = %q, want the root cause preserved", err)
	}
}

func TestAggregate3_RejectsMalformedResponse(t *testing.T) {
	caller := &mockContractCaller{resp: []byte{0xde, 0xad, 0xbe, 0xef}}
	m := newTestMulticall(t, caller)

	_, err := m.Aggregate3(context.Background(), []Call3{{Target: common.Address{1}}}, nil)
	if err == nil {
		t.Fatal("Aggregate3 accepted a malformed response")
	}
	if !strings.Contains(err.Error(), "unpack aggregate3") {
		t.Errorf("err = %q, want it to contain %q", err, "unpack aggregate3")
	}
}

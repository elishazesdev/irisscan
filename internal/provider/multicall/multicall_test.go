package multicall

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

type fakeCaller struct {
	resp  []byte
	err   error
	msg   ethereum.CallMsg
	block *big.Int
}

func (f *fakeCaller) CallContract(_ context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error) {
	f.msg = msg
	f.block = blockNumber
	return f.resp, f.err
}

const multicall3Addr = "0xcA11bde05977b3631167028862bE2a173976CA11"

func newTestClient(t *testing.T, caller ContractCaller) *Client {
	t.Helper()
	c, err := New(caller, common.HexToAddress(multicall3Addr))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func parsedMulticall(t *testing.T) abi.ABI {
	t.Helper()
	return newTestClient(t, &fakeCaller{}).abi
}

func packResults(t *testing.T, results []multicall3Return) []byte {
	t.Helper()
	m := parsedMulticall(t).Methods["aggregate3"]
	out, err := m.Outputs.Pack(results)
	if err != nil {
		t.Fatalf("pack outputs: %v", err)
	}
	return out
}

func TestAggregate3Selector(t *testing.T) {
	m := parsedMulticall(t).Methods["aggregate3"]
	if got := hex.EncodeToString(m.ID); got != "82ad56cb" {
		t.Errorf("aggregate3 selector = 0x%s, want 82ad56cb (canonical Multicall3)", got)
	}
	if m.Sig != "aggregate3((address,bool,bytes)[])" {
		t.Errorf("sig = %q", m.Sig)
	}
}

const erc20ABIJSON = `[{"inputs":[{"name":"owner","type":"address"}],
  "name":"balanceOf","outputs":[{"name":"","type":"uint256"}],
  "stateMutability":"view","type":"function"}]`

func TestPackRoundTrip(t *testing.T) {
	erc20, err := abi.JSON(strings.NewReader(erc20ABIJSON))
	if err != nil {
		t.Fatalf("parse erc20 abi: %v", err)
	}
	who := common.HexToAddress("0x2d4f5498d5ef6069c7e97062d846e5053ce633ff")
	call, err := Pack(erc20, who, "balanceOf", who)
	if err != nil {
		t.Fatalf("Pack: %v", err)
	}
	if hex.EncodeToString(call.CallData[:4]) != "70a08231" {
		t.Errorf("selector = %x, want 70a08231", call.CallData[:4])
	}
	if call.Target != who {
		t.Errorf("target = %s", call.Target)
	}
	if !bytes.Equal(call.CallData[4+12:], who.Bytes()) {
		t.Errorf("arg = %x, want padded address %x", call.CallData[4+12:], who.Bytes())
	}
}

func TestAggregate3StrictFailure(t *testing.T) {
	caller := &fakeCaller{resp: packResults(t, []multicall3Return{
		{Success: false, ReturnData: []byte{0xde, 0xad}},
		{Success: true, ReturnData: []byte{0xbe, 0xef}},
	})}
	c := newTestClient(t, caller)
	target := common.HexToAddress("0x1111111111111111111111111111111111111111")

	_, err := c.Aggregate3(context.Background(), []Call{
		{Target: target, AllowFailure: false},
		{Target: target, AllowFailure: false},
	}, nil)
	var ce *CallError
	if !errors.As(err, &ce) {
		t.Fatalf("want *CallError, got %v", err)
	}
	if ce.Index != 0 || ce.Target != target {
		t.Errorf("CallError = index %d target %s, want 0/%s", ce.Index, ce.Target, target)
	}
	if !strings.Contains(err.Error(), "call 0") {
		t.Errorf("error must name the index: %q", err)
	}

	res, err := c.Aggregate3(context.Background(), []Call{
		{Target: target, AllowFailure: true},
		{Target: target, AllowFailure: true},
	}, nil)
	if err != nil {
		t.Fatalf("Aggregate3 (allowFailure): %v", err)
	}
	if res[0].Success || !res[1].Success {
		t.Errorf("success flags = %v/%v, want false/true", res[0].Success, res[1].Success)
	}
	if !bytes.Equal(res[0].Data, []byte{0xde, 0xad}) {
		t.Errorf("returnData = %x", res[0].Data)
	}
}

func TestPackAllowsFailure(t *testing.T) {
	erc20, err := abi.JSON(strings.NewReader(erc20ABIJSON))
	if err != nil {
		t.Fatalf("parse erc20 abi: %v", err)
	}
	who := common.HexToAddress("0x2d4f5498d5ef6069c7e97062d846e5053ce633ff")

	call, err := Pack(erc20, who, "balanceOf", who)
	if err != nil {
		t.Fatalf("Pack: %v", err)
	}
	if !call.AllowFailure {
		t.Fatal("Pack must set AllowFailure=true")
	}

	caller := &fakeCaller{resp: packResults(t, []multicall3Return{
		{Success: false, ReturnData: []byte{0xde, 0xad}},
	})}
	c := newTestClient(t, caller)
	res, err := c.Aggregate3(context.Background(), []Call{call}, nil)
	if err != nil {
		t.Fatalf("Aggregate3 must not fail on an allowed failure: %v", err)
	}
	if res[0].Success {
		t.Fatal("reverted sub-call reported as successful")
	}

	_, derr := DecodeResults(erc20, "balanceOf", res[0])
	if derr == nil {
		t.Fatal("DecodeResults must reject a reverted result")
	}
	if !strings.Contains(derr.Error(), "balanceOf") || !strings.Contains(derr.Error(), "dead") {
		t.Errorf("error must name the call and keep returnData: %q", derr)
	}
}

func TestAggregate3ForwardsBlockAndTarget(t *testing.T) {
	caller := &fakeCaller{resp: packResults(t, []multicall3Return{{Success: true}})}
	c := newTestClient(t, caller)
	block := big.NewInt(123456)

	if _, err := c.Aggregate3(context.Background(), []Call{{Target: common.Address{2}}}, block); err != nil {
		t.Fatalf("Aggregate3: %v", err)
	}
	if caller.block == nil || caller.block.Cmp(block) != 0 {
		t.Errorf("block = %v, want %v", caller.block, block)
	}
	if *caller.msg.To != common.HexToAddress(multicall3Addr) {
		t.Errorf("target = %v, want Multicall3", caller.msg.To)
	}
	if hex.EncodeToString(caller.msg.Data[:4]) != "82ad56cb" {
		t.Errorf("calldata selector = %x, want 82ad56cb", caller.msg.Data[:4])
	}

	if _, err := c.Aggregate3(context.Background(), []Call{{Target: common.Address{2}}}, nil); err != nil {
		t.Fatalf("Aggregate3 nil block: %v", err)
	}
	if caller.block != nil {
		t.Errorf("block = %v, want nil (latest)", caller.block)
	}
}

func TestAggregate3Decode(t *testing.T) {
	erc20, err := abi.JSON(strings.NewReader(erc20ABIJSON))
	if err != nil {
		t.Fatalf("parse erc20 abi: %v", err)
	}
	inner := common.LeftPadBytes(big.NewInt(42).Bytes(), 32)
	caller := &fakeCaller{resp: packResults(t, []multicall3Return{{Success: true, ReturnData: inner}})}
	c := newTestClient(t, caller)
	token := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48")
	who := common.HexToAddress("0x2d4f5498d5ef6069c7e97062d846e5053ce633ff")

	got, err := Aggregate3Decode[*big.Int](context.Background(), c, erc20, token, "balanceOf", nil, who)
	if err != nil {
		t.Fatalf("Aggregate3Decode: %v", err)
	}
	if got.Int64() != 42 {
		t.Errorf("balanceOf = %s, want 42", got)
	}
	if !bytes.Contains(caller.msg.Data, erc20.Methods["balanceOf"].ID) {
		t.Errorf("batch does not contain balanceOf calldata")
	}
}

func TestAggregate3NodeError(t *testing.T) {
	caller := &fakeCaller{err: context.DeadlineExceeded}
	c := newTestClient(t, caller)
	_, err := c.Aggregate3(context.Background(), []Call{{Target: common.Address{3}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "aggregate3 eth_call") {
		t.Errorf("want node error wrapped, got %v", err)
	}
}

// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package multicall is a read-only wrapper over the canonical Multicall3
// aggregate3: it batches view calls into a single eth_call ("latest" or at a
// specific block). No transactions: eth_call only, via the RPC pool
// (eth.Client.CallContract).
package multicall

import (
	"bytes"
	"context"
	"fmt"
	"math/big"

	contractabi "github.com/elishazesdev/irisscan/internal/provider/abi"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Call is a single batch call; the fields follow the order of the components
// of struct Multicall3.Call3 (target, allowFailure, callData) — packing goes
// by field indexes.
type Call struct {
	Target       common.Address
	AllowFailure bool
	CallData     []byte
}

// Result is the outcome of a single call (struct Multicall3.Return).
type Result struct {
	Success bool
	Data    []byte
}

type CallError struct {
	Index  int
	Target common.Address
	Data   []byte
}

func (e *CallError) Error() string {
	return fmt.Sprintf("aggregate3 call %d to %s reverted (returnData=%x)", e.Index, e.Target.Hex(), e.Data)
}

// ContractCaller performs eth_call through the RPC pool; implemented by
// *eth.Client.
type ContractCaller interface {
	CallContract(ctx context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error)
}

// multicall3Return mirrors the components of struct Multicall3.Return: the
// json tags are the ABI component names so abi.ConvertType can match the
// anonymous type produced by unpack.
type multicall3Return struct {
	Success    bool   `json:"success"`
	ReturnData []byte `json:"returnData"`
}

// Client packs and runs aggregate3 batches against one Multicall3 address.
type Client struct {
	addr   common.Address
	caller ContractCaller
	abi    abi.ABI
}

func New(caller ContractCaller, addr common.Address) (*Client, error) {
	parsed, err := abi.JSON(bytes.NewReader(contractabi.Multicall3ABI))
	if err != nil {
		return nil, fmt.Errorf("parse multicall3 abi: %w", err)
	}
	return &Client{addr: addr, caller: caller, abi: parsed}, nil
}

// Aggregate3 runs the batch in a single eth_call. blockNumber == nil → "latest".
// AllowFailure=false and a sub-call revert → *CallError with the index; for
// AllowFailure=true success/failure is reported as-is (Result.Success).
func (c *Client) Aggregate3(ctx context.Context, calls []Call, blockNumber *big.Int) ([]Result, error) {
	if len(calls) == 0 {
		return nil, nil
	}
	packed, err := c.abi.Pack("aggregate3", calls)
	if err != nil {
		return nil, fmt.Errorf("pack aggregate3: %w", err)
	}
	raw, err := c.caller.CallContract(ctx, ethereum.CallMsg{To: &c.addr, Data: packed}, blockNumber)
	if err != nil {
		return nil, fmt.Errorf("aggregate3 eth_call: %w", err)
	}
	out, err := c.abi.Unpack("aggregate3", raw)
	if err != nil {
		return nil, fmt.Errorf("unpack aggregate3: %w", err)
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("unpack aggregate3: %d outputs, want 1", len(out))
	}
	rets, ok := abi.ConvertType(out[0], new([]multicall3Return)).(*[]multicall3Return)
	if !ok {
		return nil, fmt.Errorf("unpack aggregate3: unexpected type %T", out[0])
	}
	if len(*rets) != len(calls) {
		return nil, fmt.Errorf("unpack aggregate3: %d results for %d calls", len(*rets), len(calls))
	}

	results := make([]Result, len(*rets))
	for i, r := range *rets {
		if !r.Success && !calls[i].AllowFailure {
			return nil, &CallError{Index: i, Target: calls[i].Target, Data: r.ReturnData}
		}
		results[i] = Result{Success: r.Success, Data: r.ReturnData}
	}
	return results, nil
}

// Pack builds the calldata of a view function against the target ABI (without
// sending it).
//
// AllowFailure is true by default: one reverting sub-call must not abort the
// whole batch. A revert is reported per result (Result.Success == false) and
// surfaced by DecodeResults with the revert payload, so the caller still learns
// which view function failed. Callers that want the batch to fail fast set
// AllowFailure = false explicitly.
func Pack(targetABI abi.ABI, target common.Address, method string, args ...any) (Call, error) {
	data, err := targetABI.Pack(method, args...)
	if err != nil {
		return Call{}, fmt.Errorf("pack %s: %w", method, err)
	}
	return Call{Target: target, AllowFailure: true, CallData: data}, nil
}

// DecodeResults unpacks ALL outputs of a view function against the target ABI.
// A failed sub-call carries its raw returnData (the revert payload), which is
// the only diagnostic left once AllowFailure=true replaced the batch-wide
// *CallError — keep it in the message.
func DecodeResults(targetABI abi.ABI, method string, res Result) ([]any, error) {
	if !res.Success {
		return nil, fmt.Errorf("%s: subcall reverted (returnData=%x)", method, res.Data)
	}
	out, err := targetABI.Unpack(method, res.Data)
	if err != nil {
		return nil, fmt.Errorf("unpack %s: %w", method, err)
	}
	return out, nil
}

// DecodeResult is the single output of a view function: the calc layer does
// not work with raw bytes.
func DecodeResult[T any](targetABI abi.ABI, method string, res Result) (T, error) {
	var zero T
	out, err := DecodeResults(targetABI, method, res)
	if err != nil {
		return zero, err
	}
	if len(out) != 1 {
		return zero, fmt.Errorf("%s: %d outputs, want 1", method, len(out))
	}
	return *abi.ConvertType(out[0], new(T)).(*T), nil
}

// Aggregate3Decode is a single view call via aggregate3: pack → eth_call →
// decode one output into T. For multiple outputs use DecodeResults.
func Aggregate3Decode[T any](
	ctx context.Context,
	c *Client,
	targetABI abi.ABI,
	target common.Address,
	method string,
	blockNumber *big.Int,
	args ...any,
) (T, error) {
	var zero T
	call, err := Pack(targetABI, target, method, args...)
	if err != nil {
		return zero, err
	}
	res, err := c.Aggregate3(ctx, []Call{call}, blockNumber)
	if err != nil {
		return zero, fmt.Errorf("%s: %w", method, err)
	}
	return DecodeResult[T](targetABI, method, res[0])
}

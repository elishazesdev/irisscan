package eth

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

const multicall3ABIJSON = `[
  {
    "inputs": [
      {
        "components": [
          {"internalType": "address", "name": "target", "type": "address"},
          {"internalType": "bool", "name": "allowFailure", "type": "bool"},
          {"internalType": "bytes", "name": "callData", "type": "bytes"}
        ],
        "internalType": "struct Multicall3.Call3[]",
        "name": "calls",
        "type": "tuple[]"
      }
    ],
    "name": "aggregate3",
    "outputs": [
      {
        "components": [
          {"internalType": "bool", "name": "success", "type": "bool"},
          {"internalType": "bytes", "name": "returnData", "type": "bytes"}
        ],
        "internalType": "struct Multicall3.Result[]",
        "name": "returnData",
        "type": "tuple[]"
      }
    ],
    "stateMutability": "payable",
    "type": "function"
  }
]`

type Call3 = multicall.Call

// Result3 is the outcome of a single aggregate3 sub-call; fields mirror
// Multicall3.Result.
type Result3 struct {
	Success    bool
	ReturnData []byte
}

type ContractCaller = multicall.ContractCaller

type multicall3 struct {
	caller  ContractCaller
	address common.Address
	abi     abi.ABI
}

func newMulticall3(caller ContractCaller, address common.Address) (*multicall3, error) {
	parsed, err := abi.JSON(strings.NewReader(multicall3ABIJSON))
	if err != nil {
		return nil, fmt.Errorf("parse multicall3 abi: %w", err)
	}

	return &multicall3{
		caller:  caller,
		address: address,
		abi:     parsed,
	}, nil
}

func (m *multicall3) Aggregate3(
	ctx context.Context,
	calls []Call3,
	blockNumber *big.Int,
) ([]Result3, error) {
	if len(calls) == 0 {
		return nil, nil
	}

	input, err := m.abi.Pack("aggregate3", calls)
	if err != nil {
		return nil, fmt.Errorf("pack aggregate3: %w", err)
	}

	rawResp, err := m.caller.CallContract(ctx, ethereum.CallMsg{
		To:   &m.address,
		Data: input,
	}, blockNumber)
	if err != nil {
		return nil, fmt.Errorf("multicall3 CallContract: %w", err)
	}

	var results []Result3
	if err := m.abi.UnpackIntoInterface(&results, "aggregate3", rawResp); err != nil {
		return nil, fmt.Errorf("unpack aggregate3: %w", err)
	}

	return results, nil
}

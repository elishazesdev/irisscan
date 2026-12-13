// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package irisabi

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/event"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = errors.New
	_ = big.NewInt
	_ = strings.NewReader
	_ = ethereum.NotFound
	_ = bind.Bind
	_ = common.Big1
	_ = types.BloomLookup
	_ = event.NewSubscription
	_ = abi.ConvertType
	_ = time.Tick
	_ = context.Background
)

// PodMetaData contains all meta data concerning the Pod contract.
var PodMetaData = &bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"delegateCall\",\"inputs\":[{\"name\":\"target\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"response\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"owner\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"error\",\"name\":\"Unauthorized\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"ZeroAddress\",\"inputs\":[]}]",
}

// PodABI is the input ABI used to generate the binding from.
// Deprecated: Use PodMetaData.ABI instead.
var PodABI = PodMetaData.ABI

// Pod is an auto generated Go binding around an Ethereum contract.
type Pod struct {
	PodCaller     // Read-only binding to the contract
	PodTransactor // Write-only binding to the contract
	PodFilterer   // Log filterer for contract events
}

// PodCaller is an auto generated read-only Go binding around an Ethereum contract.
type PodCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PodTransactor is an auto generated write-only Go binding around an Ethereum contract.
type PodTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PodFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type PodFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PodSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type PodSession struct {
	Contract     *Pod              // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// PodCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type PodCallerSession struct {
	Contract *PodCaller    // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts // Call options to use throughout this session
}

// PodTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type PodTransactorSession struct {
	Contract     *PodTransactor    // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// PodRaw is an auto generated low-level Go binding around an Ethereum contract.
type PodRaw struct {
	Contract *Pod // Generic contract binding to access the raw methods on
}

// PodCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type PodCallerRaw struct {
	Contract *PodCaller // Generic read-only contract binding to access the raw methods on
}

// PodTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type PodTransactorRaw struct {
	Contract *PodTransactor // Generic write-only contract binding to access the raw methods on
}

// NewPod creates a new instance of Pod, bound to a specific deployed contract.
func NewPod(address common.Address, backend bind.ContractBackend) (*Pod, error) {
	contract, err := bindPod(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &Pod{PodCaller: PodCaller{contract: contract}, PodTransactor: PodTransactor{contract: contract}, PodFilterer: PodFilterer{contract: contract}}, nil
}

// NewPodCaller creates a new read-only instance of Pod, bound to a specific deployed contract.
func NewPodCaller(address common.Address, caller bind.ContractCaller) (*PodCaller, error) {
	contract, err := bindPod(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &PodCaller{contract: contract}, nil
}

// NewPodTransactor creates a new write-only instance of Pod, bound to a specific deployed contract.
func NewPodTransactor(address common.Address, transactor bind.ContractTransactor) (*PodTransactor, error) {
	contract, err := bindPod(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &PodTransactor{contract: contract}, nil
}

// NewPodFilterer creates a new log filterer instance of Pod, bound to a specific deployed contract.
func NewPodFilterer(address common.Address, filterer bind.ContractFilterer) (*PodFilterer, error) {
	contract, err := bindPod(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &PodFilterer{contract: contract}, nil
}

// bindPod binds a generic wrapper to an already deployed contract.
func bindPod(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := PodMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Pod *PodRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Pod.Contract.PodCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Pod *PodRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Pod.Contract.PodTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Pod *PodRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Pod.Contract.PodTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Pod *PodCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Pod.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Pod *PodTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Pod.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Pod *PodTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Pod.Contract.contract.Transact(opts, method, params...)
}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_Pod *PodCaller) Owner(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _Pod.contract.Call(opts, &out, "owner")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_Pod *PodSession) Owner() (common.Address, error) {
	return _Pod.Contract.Owner(&_Pod.CallOpts)
}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_Pod *PodCallerSession) Owner() (common.Address, error) {
	return _Pod.Contract.Owner(&_Pod.CallOpts)
}

// DelegateCall is a paid mutator transaction binding the contract method 0x56e7b7aa.
//
// Solidity: function delegateCall(address target, bytes data) returns(bytes response)
func (_Pod *PodTransactor) DelegateCall(opts *bind.TransactOpts, target common.Address, data []byte) (*types.Transaction, error) {
	return _Pod.contract.Transact(opts, "delegateCall", target, data)
}

// DelegateCall is a paid mutator transaction binding the contract method 0x56e7b7aa.
//
// Solidity: function delegateCall(address target, bytes data) returns(bytes response)
func (_Pod *PodSession) DelegateCall(target common.Address, data []byte) (*types.Transaction, error) {
	return _Pod.Contract.DelegateCall(&_Pod.TransactOpts, target, data)
}

// DelegateCall is a paid mutator transaction binding the contract method 0x56e7b7aa.
//
// Solidity: function delegateCall(address target, bytes data) returns(bytes response)
func (_Pod *PodTransactorSession) DelegateCall(target common.Address, data []byte) (*types.Transaction, error) {
	return _Pod.Contract.DelegateCall(&_Pod.TransactOpts, target, data)
}

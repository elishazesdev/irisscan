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

// Call is an auto generated low-level Go binding around an user-defined struct.
type Call struct {
	To           common.Address
	Data         []byte
	Value        *big.Int
	SkipRevert   bool
	CallbackHash [32]byte
}

// Bundler3MetaData contains all meta data concerning the Bundler3 contract.
var Bundler3MetaData = &bind.MetaData{
	ABI: "[{\"type\":\"function\",\"name\":\"initiator\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"multicall\",\"inputs\":[{\"name\":\"bundle\",\"type\":\"tuple[]\",\"internalType\":\"structCall[]\",\"components\":[{\"name\":\"to\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"value\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"skipRevert\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"callbackHash\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]}],\"outputs\":[],\"stateMutability\":\"payable\"},{\"type\":\"function\",\"name\":\"reenter\",\"inputs\":[{\"name\":\"bundle\",\"type\":\"tuple[]\",\"internalType\":\"structCall[]\",\"components\":[{\"name\":\"to\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"},{\"name\":\"value\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"skipRevert\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"callbackHash\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}]}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"reenterHash\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"error\",\"name\":\"AlreadyInitiated\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"EmptyBundle\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"IncorrectReenterHash\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"MissingExpectedReenter\",\"inputs\":[]}]",
}

// Bundler3ABI is the input ABI used to generate the binding from.
// Deprecated: Use Bundler3MetaData.ABI instead.
var Bundler3ABI = Bundler3MetaData.ABI

// Bundler3 is an auto generated Go binding around an Ethereum contract.
type Bundler3 struct {
	Bundler3Caller     // Read-only binding to the contract
	Bundler3Transactor // Write-only binding to the contract
	Bundler3Filterer   // Log filterer for contract events
}

// Bundler3Caller is an auto generated read-only Go binding around an Ethereum contract.
type Bundler3Caller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// Bundler3Transactor is an auto generated write-only Go binding around an Ethereum contract.
type Bundler3Transactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// Bundler3Filterer is an auto generated log filtering Go binding around an Ethereum contract events.
type Bundler3Filterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// Bundler3Session is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type Bundler3Session struct {
	Contract     *Bundler3         // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// Bundler3CallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type Bundler3CallerSession struct {
	Contract *Bundler3Caller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts   // Call options to use throughout this session
}

// Bundler3TransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type Bundler3TransactorSession struct {
	Contract     *Bundler3Transactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts   // Transaction auth options to use throughout this session
}

// Bundler3Raw is an auto generated low-level Go binding around an Ethereum contract.
type Bundler3Raw struct {
	Contract *Bundler3 // Generic contract binding to access the raw methods on
}

// Bundler3CallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type Bundler3CallerRaw struct {
	Contract *Bundler3Caller // Generic read-only contract binding to access the raw methods on
}

// Bundler3TransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type Bundler3TransactorRaw struct {
	Contract *Bundler3Transactor // Generic write-only contract binding to access the raw methods on
}

// NewBundler3 creates a new instance of Bundler3, bound to a specific deployed contract.
func NewBundler3(address common.Address, backend bind.ContractBackend) (*Bundler3, error) {
	contract, err := bindBundler3(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &Bundler3{Bundler3Caller: Bundler3Caller{contract: contract}, Bundler3Transactor: Bundler3Transactor{contract: contract}, Bundler3Filterer: Bundler3Filterer{contract: contract}}, nil
}

// NewBundler3Caller creates a new read-only instance of Bundler3, bound to a specific deployed contract.
func NewBundler3Caller(address common.Address, caller bind.ContractCaller) (*Bundler3Caller, error) {
	contract, err := bindBundler3(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &Bundler3Caller{contract: contract}, nil
}

// NewBundler3Transactor creates a new write-only instance of Bundler3, bound to a specific deployed contract.
func NewBundler3Transactor(address common.Address, transactor bind.ContractTransactor) (*Bundler3Transactor, error) {
	contract, err := bindBundler3(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &Bundler3Transactor{contract: contract}, nil
}

// NewBundler3Filterer creates a new log filterer instance of Bundler3, bound to a specific deployed contract.
func NewBundler3Filterer(address common.Address, filterer bind.ContractFilterer) (*Bundler3Filterer, error) {
	contract, err := bindBundler3(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &Bundler3Filterer{contract: contract}, nil
}

// bindBundler3 binds a generic wrapper to an already deployed contract.
func bindBundler3(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := Bundler3MetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Bundler3 *Bundler3Raw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Bundler3.Contract.Bundler3Caller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Bundler3 *Bundler3Raw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Bundler3.Contract.Bundler3Transactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Bundler3 *Bundler3Raw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Bundler3.Contract.Bundler3Transactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Bundler3 *Bundler3CallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Bundler3.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Bundler3 *Bundler3TransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Bundler3.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Bundler3 *Bundler3TransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Bundler3.Contract.contract.Transact(opts, method, params...)
}

// Initiator is a free data retrieval call binding the contract method 0x5c39fcc1.
//
// Solidity: function initiator() view returns(address)
func (_Bundler3 *Bundler3Caller) Initiator(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _Bundler3.contract.Call(opts, &out, "initiator")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// Initiator is a free data retrieval call binding the contract method 0x5c39fcc1.
//
// Solidity: function initiator() view returns(address)
func (_Bundler3 *Bundler3Session) Initiator() (common.Address, error) {
	return _Bundler3.Contract.Initiator(&_Bundler3.CallOpts)
}

// Initiator is a free data retrieval call binding the contract method 0x5c39fcc1.
//
// Solidity: function initiator() view returns(address)
func (_Bundler3 *Bundler3CallerSession) Initiator() (common.Address, error) {
	return _Bundler3.Contract.Initiator(&_Bundler3.CallOpts)
}

// ReenterHash is a free data retrieval call binding the contract method 0xe69fe134.
//
// Solidity: function reenterHash() view returns(bytes32)
func (_Bundler3 *Bundler3Caller) ReenterHash(opts *bind.CallOpts) ([32]byte, error) {
	var out []interface{}
	err := _Bundler3.contract.Call(opts, &out, "reenterHash")

	if err != nil {
		return *new([32]byte), err
	}

	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)

	return out0, err

}

// ReenterHash is a free data retrieval call binding the contract method 0xe69fe134.
//
// Solidity: function reenterHash() view returns(bytes32)
func (_Bundler3 *Bundler3Session) ReenterHash() ([32]byte, error) {
	return _Bundler3.Contract.ReenterHash(&_Bundler3.CallOpts)
}

// ReenterHash is a free data retrieval call binding the contract method 0xe69fe134.
//
// Solidity: function reenterHash() view returns(bytes32)
func (_Bundler3 *Bundler3CallerSession) ReenterHash() ([32]byte, error) {
	return _Bundler3.Contract.ReenterHash(&_Bundler3.CallOpts)
}

// Multicall is a paid mutator transaction binding the contract method 0x374f435d.
//
// Solidity: function multicall((address,bytes,uint256,bool,bytes32)[] bundle) payable returns()
func (_Bundler3 *Bundler3Transactor) Multicall(opts *bind.TransactOpts, bundle []Call) (*types.Transaction, error) {
	return _Bundler3.contract.Transact(opts, "multicall", bundle)
}

// Multicall is a paid mutator transaction binding the contract method 0x374f435d.
//
// Solidity: function multicall((address,bytes,uint256,bool,bytes32)[] bundle) payable returns()
func (_Bundler3 *Bundler3Session) Multicall(bundle []Call) (*types.Transaction, error) {
	return _Bundler3.Contract.Multicall(&_Bundler3.TransactOpts, bundle)
}

// Multicall is a paid mutator transaction binding the contract method 0x374f435d.
//
// Solidity: function multicall((address,bytes,uint256,bool,bytes32)[] bundle) payable returns()
func (_Bundler3 *Bundler3TransactorSession) Multicall(bundle []Call) (*types.Transaction, error) {
	return _Bundler3.Contract.Multicall(&_Bundler3.TransactOpts, bundle)
}

// Reenter is a paid mutator transaction binding the contract method 0x803a7fba.
//
// Solidity: function reenter((address,bytes,uint256,bool,bytes32)[] bundle) returns()
func (_Bundler3 *Bundler3Transactor) Reenter(opts *bind.TransactOpts, bundle []Call) (*types.Transaction, error) {
	return _Bundler3.contract.Transact(opts, "reenter", bundle)
}

// Reenter is a paid mutator transaction binding the contract method 0x803a7fba.
//
// Solidity: function reenter((address,bytes,uint256,bool,bytes32)[] bundle) returns()
func (_Bundler3 *Bundler3Session) Reenter(bundle []Call) (*types.Transaction, error) {
	return _Bundler3.Contract.Reenter(&_Bundler3.TransactOpts, bundle)
}

// Reenter is a paid mutator transaction binding the contract method 0x803a7fba.
//
// Solidity: function reenter((address,bytes,uint256,bool,bytes32)[] bundle) returns()
func (_Bundler3 *Bundler3TransactorSession) Reenter(bundle []Call) (*types.Transaction, error) {
	return _Bundler3.Contract.Reenter(&_Bundler3.TransactOpts, bundle)
}

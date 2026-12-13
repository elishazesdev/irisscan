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

// AaveV3AdapterMetaData contains all meta data concerning the AaveV3Adapter contract.
var AaveV3AdapterMetaData = &bind.MetaData{
	ABI: "[{\"type\":\"constructor\",\"inputs\":[{\"name\":\"pool\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"POOL\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractIPool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"enter\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateral\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debt\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"exit\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateral\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debt\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"indices\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"lltv\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"positionAssets\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"price\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"repay\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"supplyCollateral\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"withdrawCollateral\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"error\",\"name\":\"CollateralTokenMismatch\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"DebtTokenMismatch\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"ZeroAddress\",\"inputs\":[]}]",
}

// AaveV3AdapterABI is the input ABI used to generate the binding from.
// Deprecated: Use AaveV3AdapterMetaData.ABI instead.
var AaveV3AdapterABI = AaveV3AdapterMetaData.ABI

// AaveV3Adapter is an auto generated Go binding around an Ethereum contract.
type AaveV3Adapter struct {
	AaveV3AdapterCaller     // Read-only binding to the contract
	AaveV3AdapterTransactor // Write-only binding to the contract
	AaveV3AdapterFilterer   // Log filterer for contract events
}

// AaveV3AdapterCaller is an auto generated read-only Go binding around an Ethereum contract.
type AaveV3AdapterCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// AaveV3AdapterTransactor is an auto generated write-only Go binding around an Ethereum contract.
type AaveV3AdapterTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// AaveV3AdapterFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type AaveV3AdapterFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// AaveV3AdapterSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type AaveV3AdapterSession struct {
	Contract     *AaveV3Adapter    // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// AaveV3AdapterCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type AaveV3AdapterCallerSession struct {
	Contract *AaveV3AdapterCaller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts        // Call options to use throughout this session
}

// AaveV3AdapterTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type AaveV3AdapterTransactorSession struct {
	Contract     *AaveV3AdapterTransactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts        // Transaction auth options to use throughout this session
}

// AaveV3AdapterRaw is an auto generated low-level Go binding around an Ethereum contract.
type AaveV3AdapterRaw struct {
	Contract *AaveV3Adapter // Generic contract binding to access the raw methods on
}

// AaveV3AdapterCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type AaveV3AdapterCallerRaw struct {
	Contract *AaveV3AdapterCaller // Generic read-only contract binding to access the raw methods on
}

// AaveV3AdapterTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type AaveV3AdapterTransactorRaw struct {
	Contract *AaveV3AdapterTransactor // Generic write-only contract binding to access the raw methods on
}

// NewAaveV3Adapter creates a new instance of AaveV3Adapter, bound to a specific deployed contract.
func NewAaveV3Adapter(address common.Address, backend bind.ContractBackend) (*AaveV3Adapter, error) {
	contract, err := bindAaveV3Adapter(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &AaveV3Adapter{AaveV3AdapterCaller: AaveV3AdapterCaller{contract: contract}, AaveV3AdapterTransactor: AaveV3AdapterTransactor{contract: contract}, AaveV3AdapterFilterer: AaveV3AdapterFilterer{contract: contract}}, nil
}

// NewAaveV3AdapterCaller creates a new read-only instance of AaveV3Adapter, bound to a specific deployed contract.
func NewAaveV3AdapterCaller(address common.Address, caller bind.ContractCaller) (*AaveV3AdapterCaller, error) {
	contract, err := bindAaveV3Adapter(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &AaveV3AdapterCaller{contract: contract}, nil
}

// NewAaveV3AdapterTransactor creates a new write-only instance of AaveV3Adapter, bound to a specific deployed contract.
func NewAaveV3AdapterTransactor(address common.Address, transactor bind.ContractTransactor) (*AaveV3AdapterTransactor, error) {
	contract, err := bindAaveV3Adapter(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &AaveV3AdapterTransactor{contract: contract}, nil
}

// NewAaveV3AdapterFilterer creates a new log filterer instance of AaveV3Adapter, bound to a specific deployed contract.
func NewAaveV3AdapterFilterer(address common.Address, filterer bind.ContractFilterer) (*AaveV3AdapterFilterer, error) {
	contract, err := bindAaveV3Adapter(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &AaveV3AdapterFilterer{contract: contract}, nil
}

// bindAaveV3Adapter binds a generic wrapper to an already deployed contract.
func bindAaveV3Adapter(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := AaveV3AdapterMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_AaveV3Adapter *AaveV3AdapterRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _AaveV3Adapter.Contract.AaveV3AdapterCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_AaveV3Adapter *AaveV3AdapterRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.AaveV3AdapterTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_AaveV3Adapter *AaveV3AdapterRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.AaveV3AdapterTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_AaveV3Adapter *AaveV3AdapterCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _AaveV3Adapter.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_AaveV3Adapter *AaveV3AdapterTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_AaveV3Adapter *AaveV3AdapterTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.contract.Transact(opts, method, params...)
}

// POOL is a free data retrieval call binding the contract method 0x7535d246.
//
// Solidity: function POOL() view returns(address)
func (_AaveV3Adapter *AaveV3AdapterCaller) POOL(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _AaveV3Adapter.contract.Call(opts, &out, "POOL")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// POOL is a free data retrieval call binding the contract method 0x7535d246.
//
// Solidity: function POOL() view returns(address)
func (_AaveV3Adapter *AaveV3AdapterSession) POOL() (common.Address, error) {
	return _AaveV3Adapter.Contract.POOL(&_AaveV3Adapter.CallOpts)
}

// POOL is a free data retrieval call binding the contract method 0x7535d246.
//
// Solidity: function POOL() view returns(address)
func (_AaveV3Adapter *AaveV3AdapterCallerSession) POOL() (common.Address, error) {
	return _AaveV3Adapter.Contract.POOL(&_AaveV3Adapter.CallOpts)
}

// Indices is a free data retrieval call binding the contract method 0x4b284f70.
//
// Solidity: function indices(address collateralToken, address debtToken, bytes ) view returns(uint256, uint256)
func (_AaveV3Adapter *AaveV3AdapterCaller) Indices(opts *bind.CallOpts, collateralToken common.Address, debtToken common.Address, arg2 []byte) (*big.Int, *big.Int, error) {
	var out []interface{}
	err := _AaveV3Adapter.contract.Call(opts, &out, "indices", collateralToken, debtToken, arg2)

	if err != nil {
		return *new(*big.Int), *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)
	out1 := *abi.ConvertType(out[1], new(*big.Int)).(**big.Int)

	return out0, out1, err

}

// Indices is a free data retrieval call binding the contract method 0x4b284f70.
//
// Solidity: function indices(address collateralToken, address debtToken, bytes ) view returns(uint256, uint256)
func (_AaveV3Adapter *AaveV3AdapterSession) Indices(collateralToken common.Address, debtToken common.Address, arg2 []byte) (*big.Int, *big.Int, error) {
	return _AaveV3Adapter.Contract.Indices(&_AaveV3Adapter.CallOpts, collateralToken, debtToken, arg2)
}

// Indices is a free data retrieval call binding the contract method 0x4b284f70.
//
// Solidity: function indices(address collateralToken, address debtToken, bytes ) view returns(uint256, uint256)
func (_AaveV3Adapter *AaveV3AdapterCallerSession) Indices(collateralToken common.Address, debtToken common.Address, arg2 []byte) (*big.Int, *big.Int, error) {
	return _AaveV3Adapter.Contract.Indices(&_AaveV3Adapter.CallOpts, collateralToken, debtToken, arg2)
}

// Lltv is a free data retrieval call binding the contract method 0xca8065d3.
//
// Solidity: function lltv(address collateralToken, address , bytes ) view returns(uint256)
func (_AaveV3Adapter *AaveV3AdapterCaller) Lltv(opts *bind.CallOpts, collateralToken common.Address, arg1 common.Address, arg2 []byte) (*big.Int, error) {
	var out []interface{}
	err := _AaveV3Adapter.contract.Call(opts, &out, "lltv", collateralToken, arg1, arg2)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Lltv is a free data retrieval call binding the contract method 0xca8065d3.
//
// Solidity: function lltv(address collateralToken, address , bytes ) view returns(uint256)
func (_AaveV3Adapter *AaveV3AdapterSession) Lltv(collateralToken common.Address, arg1 common.Address, arg2 []byte) (*big.Int, error) {
	return _AaveV3Adapter.Contract.Lltv(&_AaveV3Adapter.CallOpts, collateralToken, arg1, arg2)
}

// Lltv is a free data retrieval call binding the contract method 0xca8065d3.
//
// Solidity: function lltv(address collateralToken, address , bytes ) view returns(uint256)
func (_AaveV3Adapter *AaveV3AdapterCallerSession) Lltv(collateralToken common.Address, arg1 common.Address, arg2 []byte) (*big.Int, error) {
	return _AaveV3Adapter.Contract.Lltv(&_AaveV3Adapter.CallOpts, collateralToken, arg1, arg2)
}

// PositionAssets is a free data retrieval call binding the contract method 0x17de4c6d.
//
// Solidity: function positionAssets(address pod, address collateralToken, address debtToken, bytes ) view returns(uint256, uint256)
func (_AaveV3Adapter *AaveV3AdapterCaller) PositionAssets(opts *bind.CallOpts, pod common.Address, collateralToken common.Address, debtToken common.Address, arg3 []byte) (*big.Int, *big.Int, error) {
	var out []interface{}
	err := _AaveV3Adapter.contract.Call(opts, &out, "positionAssets", pod, collateralToken, debtToken, arg3)

	if err != nil {
		return *new(*big.Int), *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)
	out1 := *abi.ConvertType(out[1], new(*big.Int)).(**big.Int)

	return out0, out1, err

}

// PositionAssets is a free data retrieval call binding the contract method 0x17de4c6d.
//
// Solidity: function positionAssets(address pod, address collateralToken, address debtToken, bytes ) view returns(uint256, uint256)
func (_AaveV3Adapter *AaveV3AdapterSession) PositionAssets(pod common.Address, collateralToken common.Address, debtToken common.Address, arg3 []byte) (*big.Int, *big.Int, error) {
	return _AaveV3Adapter.Contract.PositionAssets(&_AaveV3Adapter.CallOpts, pod, collateralToken, debtToken, arg3)
}

// PositionAssets is a free data retrieval call binding the contract method 0x17de4c6d.
//
// Solidity: function positionAssets(address pod, address collateralToken, address debtToken, bytes ) view returns(uint256, uint256)
func (_AaveV3Adapter *AaveV3AdapterCallerSession) PositionAssets(pod common.Address, collateralToken common.Address, debtToken common.Address, arg3 []byte) (*big.Int, *big.Int, error) {
	return _AaveV3Adapter.Contract.PositionAssets(&_AaveV3Adapter.CallOpts, pod, collateralToken, debtToken, arg3)
}

// Price is a free data retrieval call binding the contract method 0xeafa66b6.
//
// Solidity: function price(address collateralToken, address debtToken, bytes ) view returns(uint256)
func (_AaveV3Adapter *AaveV3AdapterCaller) Price(opts *bind.CallOpts, collateralToken common.Address, debtToken common.Address, arg2 []byte) (*big.Int, error) {
	var out []interface{}
	err := _AaveV3Adapter.contract.Call(opts, &out, "price", collateralToken, debtToken, arg2)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Price is a free data retrieval call binding the contract method 0xeafa66b6.
//
// Solidity: function price(address collateralToken, address debtToken, bytes ) view returns(uint256)
func (_AaveV3Adapter *AaveV3AdapterSession) Price(collateralToken common.Address, debtToken common.Address, arg2 []byte) (*big.Int, error) {
	return _AaveV3Adapter.Contract.Price(&_AaveV3Adapter.CallOpts, collateralToken, debtToken, arg2)
}

// Price is a free data retrieval call binding the contract method 0xeafa66b6.
//
// Solidity: function price(address collateralToken, address debtToken, bytes ) view returns(uint256)
func (_AaveV3Adapter *AaveV3AdapterCallerSession) Price(collateralToken common.Address, debtToken common.Address, arg2 []byte) (*big.Int, error) {
	return _AaveV3Adapter.Contract.Price(&_AaveV3Adapter.CallOpts, collateralToken, debtToken, arg2)
}

// Enter is a paid mutator transaction binding the contract method 0x72f94b48.
//
// Solidity: function enter(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactor) Enter(opts *bind.TransactOpts, collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, arg5 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.contract.Transact(opts, "enter", collateralToken, collateral, debtToken, debt, receiver, arg5)
}

// Enter is a paid mutator transaction binding the contract method 0x72f94b48.
//
// Solidity: function enter(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterSession) Enter(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, arg5 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.Enter(&_AaveV3Adapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, arg5)
}

// Enter is a paid mutator transaction binding the contract method 0x72f94b48.
//
// Solidity: function enter(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactorSession) Enter(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, arg5 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.Enter(&_AaveV3Adapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, arg5)
}

// Exit is a paid mutator transaction binding the contract method 0x1d7b0f45.
//
// Solidity: function exit(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactor) Exit(opts *bind.TransactOpts, collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, arg5 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.contract.Transact(opts, "exit", collateralToken, collateral, debtToken, debt, receiver, arg5)
}

// Exit is a paid mutator transaction binding the contract method 0x1d7b0f45.
//
// Solidity: function exit(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterSession) Exit(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, arg5 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.Exit(&_AaveV3Adapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, arg5)
}

// Exit is a paid mutator transaction binding the contract method 0x1d7b0f45.
//
// Solidity: function exit(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactorSession) Exit(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, arg5 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.Exit(&_AaveV3Adapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, arg5)
}

// Repay is a paid mutator transaction binding the contract method 0x86a5191e.
//
// Solidity: function repay(address token, uint256 amount, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactor) Repay(opts *bind.TransactOpts, token common.Address, amount *big.Int, arg2 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.contract.Transact(opts, "repay", token, amount, arg2)
}

// Repay is a paid mutator transaction binding the contract method 0x86a5191e.
//
// Solidity: function repay(address token, uint256 amount, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterSession) Repay(token common.Address, amount *big.Int, arg2 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.Repay(&_AaveV3Adapter.TransactOpts, token, amount, arg2)
}

// Repay is a paid mutator transaction binding the contract method 0x86a5191e.
//
// Solidity: function repay(address token, uint256 amount, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactorSession) Repay(token common.Address, amount *big.Int, arg2 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.Repay(&_AaveV3Adapter.TransactOpts, token, amount, arg2)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0x16f1aa30.
//
// Solidity: function supplyCollateral(address token, uint256 amount, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactor) SupplyCollateral(opts *bind.TransactOpts, token common.Address, amount *big.Int, arg2 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.contract.Transact(opts, "supplyCollateral", token, amount, arg2)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0x16f1aa30.
//
// Solidity: function supplyCollateral(address token, uint256 amount, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterSession) SupplyCollateral(token common.Address, amount *big.Int, arg2 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.SupplyCollateral(&_AaveV3Adapter.TransactOpts, token, amount, arg2)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0x16f1aa30.
//
// Solidity: function supplyCollateral(address token, uint256 amount, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactorSession) SupplyCollateral(token common.Address, amount *big.Int, arg2 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.SupplyCollateral(&_AaveV3Adapter.TransactOpts, token, amount, arg2)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x2c74129e.
//
// Solidity: function withdrawCollateral(address token, uint256 amount, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactor) WithdrawCollateral(opts *bind.TransactOpts, token common.Address, amount *big.Int, receiver common.Address, arg3 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.contract.Transact(opts, "withdrawCollateral", token, amount, receiver, arg3)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x2c74129e.
//
// Solidity: function withdrawCollateral(address token, uint256 amount, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterSession) WithdrawCollateral(token common.Address, amount *big.Int, receiver common.Address, arg3 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.WithdrawCollateral(&_AaveV3Adapter.TransactOpts, token, amount, receiver, arg3)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x2c74129e.
//
// Solidity: function withdrawCollateral(address token, uint256 amount, address receiver, bytes ) returns()
func (_AaveV3Adapter *AaveV3AdapterTransactorSession) WithdrawCollateral(token common.Address, amount *big.Int, receiver common.Address, arg3 []byte) (*types.Transaction, error) {
	return _AaveV3Adapter.Contract.WithdrawCollateral(&_AaveV3Adapter.TransactOpts, token, amount, receiver, arg3)
}

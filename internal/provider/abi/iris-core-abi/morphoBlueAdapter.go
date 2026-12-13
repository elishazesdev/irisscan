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

// MorphoBlueAdapterMetaData contains all meta data concerning the MorphoBlueAdapter contract.
var MorphoBlueAdapterMetaData = &bind.MetaData{
	ABI: "[{\"type\":\"constructor\",\"inputs\":[{\"name\":\"morpho\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"MORPHO\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"contractIMorpho\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"enter\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateral\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debt\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"exit\",\"inputs\":[{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateral\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debt\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"indices\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"lltv\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"pure\"},{\"type\":\"function\",\"name\":\"positionAssets\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"price\",\"inputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"repay\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"supplyCollateral\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"withdrawCollateral\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"error\",\"name\":\"CollateralTokenMismatch\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"DebtTokenMismatch\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"ZeroAddress\",\"inputs\":[]}]",
}

// MorphoBlueAdapterABI is the input ABI used to generate the binding from.
// Deprecated: Use MorphoBlueAdapterMetaData.ABI instead.
var MorphoBlueAdapterABI = MorphoBlueAdapterMetaData.ABI

// MorphoBlueAdapter is an auto generated Go binding around an Ethereum contract.
type MorphoBlueAdapter struct {
	MorphoBlueAdapterCaller     // Read-only binding to the contract
	MorphoBlueAdapterTransactor // Write-only binding to the contract
	MorphoBlueAdapterFilterer   // Log filterer for contract events
}

// MorphoBlueAdapterCaller is an auto generated read-only Go binding around an Ethereum contract.
type MorphoBlueAdapterCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// MorphoBlueAdapterTransactor is an auto generated write-only Go binding around an Ethereum contract.
type MorphoBlueAdapterTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// MorphoBlueAdapterFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type MorphoBlueAdapterFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// MorphoBlueAdapterSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type MorphoBlueAdapterSession struct {
	Contract     *MorphoBlueAdapter // Generic contract binding to set the session for
	CallOpts     bind.CallOpts      // Call options to use throughout this session
	TransactOpts bind.TransactOpts  // Transaction auth options to use throughout this session
}

// MorphoBlueAdapterCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type MorphoBlueAdapterCallerSession struct {
	Contract *MorphoBlueAdapterCaller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts            // Call options to use throughout this session
}

// MorphoBlueAdapterTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type MorphoBlueAdapterTransactorSession struct {
	Contract     *MorphoBlueAdapterTransactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts            // Transaction auth options to use throughout this session
}

// MorphoBlueAdapterRaw is an auto generated low-level Go binding around an Ethereum contract.
type MorphoBlueAdapterRaw struct {
	Contract *MorphoBlueAdapter // Generic contract binding to access the raw methods on
}

// MorphoBlueAdapterCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type MorphoBlueAdapterCallerRaw struct {
	Contract *MorphoBlueAdapterCaller // Generic read-only contract binding to access the raw methods on
}

// MorphoBlueAdapterTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type MorphoBlueAdapterTransactorRaw struct {
	Contract *MorphoBlueAdapterTransactor // Generic write-only contract binding to access the raw methods on
}

// NewMorphoBlueAdapter creates a new instance of MorphoBlueAdapter, bound to a specific deployed contract.
func NewMorphoBlueAdapter(address common.Address, backend bind.ContractBackend) (*MorphoBlueAdapter, error) {
	contract, err := bindMorphoBlueAdapter(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &MorphoBlueAdapter{MorphoBlueAdapterCaller: MorphoBlueAdapterCaller{contract: contract}, MorphoBlueAdapterTransactor: MorphoBlueAdapterTransactor{contract: contract}, MorphoBlueAdapterFilterer: MorphoBlueAdapterFilterer{contract: contract}}, nil
}

// NewMorphoBlueAdapterCaller creates a new read-only instance of MorphoBlueAdapter, bound to a specific deployed contract.
func NewMorphoBlueAdapterCaller(address common.Address, caller bind.ContractCaller) (*MorphoBlueAdapterCaller, error) {
	contract, err := bindMorphoBlueAdapter(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &MorphoBlueAdapterCaller{contract: contract}, nil
}

// NewMorphoBlueAdapterTransactor creates a new write-only instance of MorphoBlueAdapter, bound to a specific deployed contract.
func NewMorphoBlueAdapterTransactor(address common.Address, transactor bind.ContractTransactor) (*MorphoBlueAdapterTransactor, error) {
	contract, err := bindMorphoBlueAdapter(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &MorphoBlueAdapterTransactor{contract: contract}, nil
}

// NewMorphoBlueAdapterFilterer creates a new log filterer instance of MorphoBlueAdapter, bound to a specific deployed contract.
func NewMorphoBlueAdapterFilterer(address common.Address, filterer bind.ContractFilterer) (*MorphoBlueAdapterFilterer, error) {
	contract, err := bindMorphoBlueAdapter(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &MorphoBlueAdapterFilterer{contract: contract}, nil
}

// bindMorphoBlueAdapter binds a generic wrapper to an already deployed contract.
func bindMorphoBlueAdapter(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := MorphoBlueAdapterMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_MorphoBlueAdapter *MorphoBlueAdapterRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _MorphoBlueAdapter.Contract.MorphoBlueAdapterCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_MorphoBlueAdapter *MorphoBlueAdapterRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.MorphoBlueAdapterTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_MorphoBlueAdapter *MorphoBlueAdapterRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.MorphoBlueAdapterTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_MorphoBlueAdapter *MorphoBlueAdapterCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _MorphoBlueAdapter.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.contract.Transact(opts, method, params...)
}

// MORPHO is a free data retrieval call binding the contract method 0x3acb5624.
//
// Solidity: function MORPHO() view returns(address)
func (_MorphoBlueAdapter *MorphoBlueAdapterCaller) MORPHO(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _MorphoBlueAdapter.contract.Call(opts, &out, "MORPHO")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// MORPHO is a free data retrieval call binding the contract method 0x3acb5624.
//
// Solidity: function MORPHO() view returns(address)
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) MORPHO() (common.Address, error) {
	return _MorphoBlueAdapter.Contract.MORPHO(&_MorphoBlueAdapter.CallOpts)
}

// MORPHO is a free data retrieval call binding the contract method 0x3acb5624.
//
// Solidity: function MORPHO() view returns(address)
func (_MorphoBlueAdapter *MorphoBlueAdapterCallerSession) MORPHO() (common.Address, error) {
	return _MorphoBlueAdapter.Contract.MORPHO(&_MorphoBlueAdapter.CallOpts)
}

// Indices is a free data retrieval call binding the contract method 0x4b284f70.
//
// Solidity: function indices(address , address , bytes data) view returns(uint256, uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCaller) Indices(opts *bind.CallOpts, arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, *big.Int, error) {
	var out []interface{}
	err := _MorphoBlueAdapter.contract.Call(opts, &out, "indices", arg0, arg1, data)

	if err != nil {
		return *new(*big.Int), *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)
	out1 := *abi.ConvertType(out[1], new(*big.Int)).(**big.Int)

	return out0, out1, err

}

// Indices is a free data retrieval call binding the contract method 0x4b284f70.
//
// Solidity: function indices(address , address , bytes data) view returns(uint256, uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) Indices(arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, *big.Int, error) {
	return _MorphoBlueAdapter.Contract.Indices(&_MorphoBlueAdapter.CallOpts, arg0, arg1, data)
}

// Indices is a free data retrieval call binding the contract method 0x4b284f70.
//
// Solidity: function indices(address , address , bytes data) view returns(uint256, uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCallerSession) Indices(arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, *big.Int, error) {
	return _MorphoBlueAdapter.Contract.Indices(&_MorphoBlueAdapter.CallOpts, arg0, arg1, data)
}

// Lltv is a free data retrieval call binding the contract method 0xca8065d3.
//
// Solidity: function lltv(address , address , bytes data) pure returns(uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCaller) Lltv(opts *bind.CallOpts, arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, error) {
	var out []interface{}
	err := _MorphoBlueAdapter.contract.Call(opts, &out, "lltv", arg0, arg1, data)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Lltv is a free data retrieval call binding the contract method 0xca8065d3.
//
// Solidity: function lltv(address , address , bytes data) pure returns(uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) Lltv(arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, error) {
	return _MorphoBlueAdapter.Contract.Lltv(&_MorphoBlueAdapter.CallOpts, arg0, arg1, data)
}

// Lltv is a free data retrieval call binding the contract method 0xca8065d3.
//
// Solidity: function lltv(address , address , bytes data) pure returns(uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCallerSession) Lltv(arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, error) {
	return _MorphoBlueAdapter.Contract.Lltv(&_MorphoBlueAdapter.CallOpts, arg0, arg1, data)
}

// PositionAssets is a free data retrieval call binding the contract method 0x17de4c6d.
//
// Solidity: function positionAssets(address pod, address , address , bytes data) view returns(uint256, uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCaller) PositionAssets(opts *bind.CallOpts, pod common.Address, arg1 common.Address, arg2 common.Address, data []byte) (*big.Int, *big.Int, error) {
	var out []interface{}
	err := _MorphoBlueAdapter.contract.Call(opts, &out, "positionAssets", pod, arg1, arg2, data)

	if err != nil {
		return *new(*big.Int), *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)
	out1 := *abi.ConvertType(out[1], new(*big.Int)).(**big.Int)

	return out0, out1, err

}

// PositionAssets is a free data retrieval call binding the contract method 0x17de4c6d.
//
// Solidity: function positionAssets(address pod, address , address , bytes data) view returns(uint256, uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) PositionAssets(pod common.Address, arg1 common.Address, arg2 common.Address, data []byte) (*big.Int, *big.Int, error) {
	return _MorphoBlueAdapter.Contract.PositionAssets(&_MorphoBlueAdapter.CallOpts, pod, arg1, arg2, data)
}

// PositionAssets is a free data retrieval call binding the contract method 0x17de4c6d.
//
// Solidity: function positionAssets(address pod, address , address , bytes data) view returns(uint256, uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCallerSession) PositionAssets(pod common.Address, arg1 common.Address, arg2 common.Address, data []byte) (*big.Int, *big.Int, error) {
	return _MorphoBlueAdapter.Contract.PositionAssets(&_MorphoBlueAdapter.CallOpts, pod, arg1, arg2, data)
}

// Price is a free data retrieval call binding the contract method 0xeafa66b6.
//
// Solidity: function price(address , address , bytes data) view returns(uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCaller) Price(opts *bind.CallOpts, arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, error) {
	var out []interface{}
	err := _MorphoBlueAdapter.contract.Call(opts, &out, "price", arg0, arg1, data)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Price is a free data retrieval call binding the contract method 0xeafa66b6.
//
// Solidity: function price(address , address , bytes data) view returns(uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) Price(arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, error) {
	return _MorphoBlueAdapter.Contract.Price(&_MorphoBlueAdapter.CallOpts, arg0, arg1, data)
}

// Price is a free data retrieval call binding the contract method 0xeafa66b6.
//
// Solidity: function price(address , address , bytes data) view returns(uint256)
func (_MorphoBlueAdapter *MorphoBlueAdapterCallerSession) Price(arg0 common.Address, arg1 common.Address, data []byte) (*big.Int, error) {
	return _MorphoBlueAdapter.Contract.Price(&_MorphoBlueAdapter.CallOpts, arg0, arg1, data)
}

// Enter is a paid mutator transaction binding the contract method 0x72f94b48.
//
// Solidity: function enter(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactor) Enter(opts *bind.TransactOpts, collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.contract.Transact(opts, "enter", collateralToken, collateral, debtToken, debt, receiver, data)
}

// Enter is a paid mutator transaction binding the contract method 0x72f94b48.
//
// Solidity: function enter(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) Enter(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.Enter(&_MorphoBlueAdapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, data)
}

// Enter is a paid mutator transaction binding the contract method 0x72f94b48.
//
// Solidity: function enter(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorSession) Enter(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.Enter(&_MorphoBlueAdapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, data)
}

// Exit is a paid mutator transaction binding the contract method 0x1d7b0f45.
//
// Solidity: function exit(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactor) Exit(opts *bind.TransactOpts, collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.contract.Transact(opts, "exit", collateralToken, collateral, debtToken, debt, receiver, data)
}

// Exit is a paid mutator transaction binding the contract method 0x1d7b0f45.
//
// Solidity: function exit(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) Exit(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.Exit(&_MorphoBlueAdapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, data)
}

// Exit is a paid mutator transaction binding the contract method 0x1d7b0f45.
//
// Solidity: function exit(address collateralToken, uint256 collateral, address debtToken, uint256 debt, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorSession) Exit(collateralToken common.Address, collateral *big.Int, debtToken common.Address, debt *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.Exit(&_MorphoBlueAdapter.TransactOpts, collateralToken, collateral, debtToken, debt, receiver, data)
}

// Repay is a paid mutator transaction binding the contract method 0x86a5191e.
//
// Solidity: function repay(address token, uint256 amount, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactor) Repay(opts *bind.TransactOpts, token common.Address, amount *big.Int, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.contract.Transact(opts, "repay", token, amount, data)
}

// Repay is a paid mutator transaction binding the contract method 0x86a5191e.
//
// Solidity: function repay(address token, uint256 amount, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) Repay(token common.Address, amount *big.Int, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.Repay(&_MorphoBlueAdapter.TransactOpts, token, amount, data)
}

// Repay is a paid mutator transaction binding the contract method 0x86a5191e.
//
// Solidity: function repay(address token, uint256 amount, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorSession) Repay(token common.Address, amount *big.Int, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.Repay(&_MorphoBlueAdapter.TransactOpts, token, amount, data)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0x16f1aa30.
//
// Solidity: function supplyCollateral(address token, uint256 amount, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactor) SupplyCollateral(opts *bind.TransactOpts, token common.Address, amount *big.Int, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.contract.Transact(opts, "supplyCollateral", token, amount, data)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0x16f1aa30.
//
// Solidity: function supplyCollateral(address token, uint256 amount, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) SupplyCollateral(token common.Address, amount *big.Int, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.SupplyCollateral(&_MorphoBlueAdapter.TransactOpts, token, amount, data)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0x16f1aa30.
//
// Solidity: function supplyCollateral(address token, uint256 amount, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorSession) SupplyCollateral(token common.Address, amount *big.Int, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.SupplyCollateral(&_MorphoBlueAdapter.TransactOpts, token, amount, data)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x2c74129e.
//
// Solidity: function withdrawCollateral(address token, uint256 amount, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactor) WithdrawCollateral(opts *bind.TransactOpts, token common.Address, amount *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.contract.Transact(opts, "withdrawCollateral", token, amount, receiver, data)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x2c74129e.
//
// Solidity: function withdrawCollateral(address token, uint256 amount, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterSession) WithdrawCollateral(token common.Address, amount *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.WithdrawCollateral(&_MorphoBlueAdapter.TransactOpts, token, amount, receiver, data)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x2c74129e.
//
// Solidity: function withdrawCollateral(address token, uint256 amount, address receiver, bytes data) returns()
func (_MorphoBlueAdapter *MorphoBlueAdapterTransactorSession) WithdrawCollateral(token common.Address, amount *big.Int, receiver common.Address, data []byte) (*types.Transaction, error) {
	return _MorphoBlueAdapter.Contract.WithdrawCollateral(&_MorphoBlueAdapter.TransactOpts, token, amount, receiver, data)
}

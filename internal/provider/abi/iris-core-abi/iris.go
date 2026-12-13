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

// Authorization is an auto generated low-level Go binding around an user-defined struct.
type Authorization struct {
	Authorizer   common.Address
	Authorized   common.Address
	IsAuthorized bool
	Nonce        *big.Int
	Deadline     *big.Int
}

// Loan is an auto generated low-level Go binding around an user-defined struct.
type Loan struct {
	Borrower        common.Address
	Solver          common.Address
	CollateralToken common.Address
	DebtToken       common.Address
	VenueBitmap     *big.Int
	Maturity        uint32
	OverduePeriod   uint32
	FixedRate       uint16
	OverdueRate     uint16
	BondLltv        uint16
	Fee             uint16
}

// Position is an auto generated low-level Go binding around an user-defined struct.
type Position struct {
	Collateral      *big.Int
	Debt            *big.Int
	Bond            *big.Int
	BondRequirement *big.Int
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	FixedLeg        *big.Int
	FloatingLeg     *big.Int
	Surplus         *big.Int
	LastUpdate      uint32
	VenueId         uint8
	Data            []byte
}

// Quote is an auto generated low-level Go binding around an user-defined struct.
type Quote struct {
	Borrower        common.Address
	Solver          common.Address
	Receiver        common.Address
	Blm             common.Address
	CollateralToken common.Address
	DebtToken       common.Address
	Collateral      *big.Int
	Debt            *big.Int
	FixedRate       *big.Int
	Duration        *big.Int
	OverdueRate     *big.Int
	OverduePeriod   *big.Int
	Bond            *big.Int
	BondLltv        *big.Int
	VenueBitmap     *big.Int
	VenueId         *big.Int
	Deadline        *big.Int
	Nonce           *big.Int
	Data            []byte
}

// IrisMetaData contains all meta data concerning the Iris contract.
var IrisMetaData = &bind.MetaData{
	ABI: "[{\"type\":\"constructor\",\"inputs\":[{\"name\":\"newOwner\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"podImpl\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"DOMAIN_SEPARATOR\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"POD_IMPL\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"accrueLegsView\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"claim\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"onBehalf\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"claimable\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"account\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"enableBlm\",\"inputs\":[{\"name\":\"blm\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"enableBondLltv\",\"inputs\":[{\"name\":\"lltv\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"enableData\",\"inputs\":[{\"name\":\"data\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"escape\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"fee\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"uint16\",\"internalType\":\"uint16\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"feeRecipient\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getLoan\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structLoan\",\"components\":[{\"name\":\"borrower\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"solver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"venueBitmap\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"maturity\",\"type\":\"uint32\",\"internalType\":\"uint32\"},{\"name\":\"overduePeriod\",\"type\":\"uint32\",\"internalType\":\"uint32\"},{\"name\":\"fixedRate\",\"type\":\"uint16\",\"internalType\":\"uint16\"},{\"name\":\"overdueRate\",\"type\":\"uint16\",\"internalType\":\"uint16\"},{\"name\":\"bondLltv\",\"type\":\"uint16\",\"internalType\":\"uint16\"},{\"name\":\"fee\",\"type\":\"uint16\",\"internalType\":\"uint16\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"getPosition\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"tuple\",\"internalType\":\"structPosition\",\"components\":[{\"name\":\"collateral\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"debt\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"bond\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"bondRequirement\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"collateralIndex\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"debtIndex\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"fixedLeg\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"floatingLeg\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"surplus\",\"type\":\"uint128\",\"internalType\":\"uint128\"},{\"name\":\"lastUpdate\",\"type\":\"uint32\",\"internalType\":\"uint32\"},{\"name\":\"venueId\",\"type\":\"uint8\",\"internalType\":\"uint8\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}]}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isAuthorized\",\"inputs\":[{\"name\":\"authorizer\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"authorized\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isBlmEnabled\",\"inputs\":[{\"name\":\"blm\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isBondLltvEnabled\",\"inputs\":[{\"name\":\"lltv\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isDataEnabled\",\"inputs\":[{\"name\":\"data\",\"type\":\"bytes32\",\"internalType\":\"bytes32\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"isQuoteNonceUsed\",\"inputs\":[{\"name\":\"solver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"nonce\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"liquidate\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"liquidateBond\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"nonce\",\"inputs\":[{\"name\":\"authorizer\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"owner\",\"inputs\":[],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"rebase\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"refinance\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"newVenueId\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"repay\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[{\"name\":\"\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"setAuthorization\",\"inputs\":[{\"name\":\"authorized\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"newIsAuthorized\",\"type\":\"bool\",\"internalType\":\"bool\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"setAuthorizationWithSig\",\"inputs\":[{\"name\":\"authorization\",\"type\":\"tuple\",\"internalType\":\"structAuthorization\",\"components\":[{\"name\":\"authorizer\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"authorized\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"isAuthorized\",\"type\":\"bool\",\"internalType\":\"bool\"},{\"name\":\"nonce\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"deadline\",\"type\":\"uint256\",\"internalType\":\"uint256\"}]},{\"name\":\"signature\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"setFee\",\"inputs\":[{\"name\":\"newFee\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"setFeeRecipient\",\"inputs\":[{\"name\":\"newFeeRecipient\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"setOwner\",\"inputs\":[{\"name\":\"newOwner\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"setVenueAdapter\",\"inputs\":[{\"name\":\"venueId\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"adapter\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"supplyBond\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"supplyCollateral\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"take\",\"inputs\":[{\"name\":\"quote\",\"type\":\"tuple\",\"internalType\":\"structQuote\",\"components\":[{\"name\":\"borrower\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"solver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"blm\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateral\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"debt\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"fixedRate\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"duration\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"overdueRate\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"overduePeriod\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bond\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bondLltv\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"venueBitmap\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"venueId\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"deadline\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"nonce\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}]},{\"name\":\"signature\",\"type\":\"bytes\",\"internalType\":\"bytes\"}],\"outputs\":[{\"name\":\"\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"venueAdapter\",\"inputs\":[{\"name\":\"venueId\",\"type\":\"uint256\",\"internalType\":\"uint256\"}],\"outputs\":[{\"name\":\"adapter\",\"type\":\"address\",\"internalType\":\"address\"}],\"stateMutability\":\"view\"},{\"type\":\"function\",\"name\":\"withdrawBond\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"function\",\"name\":\"withdrawCollateral\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"}],\"outputs\":[],\"stateMutability\":\"nonpayable\"},{\"type\":\"event\",\"name\":\"Accrue\",\"inputs\":[{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"newCollateralIndex\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"newDebtIndex\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"fixedLeg\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"floatingLeg\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"surplus\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Claim\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"token\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"onBehalf\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":false,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Claimable\",\"inputs\":[{\"name\":\"token\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"account\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"EnableBlm\",\"inputs\":[{\"name\":\"blm\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"EnableBondLltv\",\"inputs\":[{\"name\":\"lltv\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"EnableData\",\"inputs\":[{\"name\":\"data\",\"type\":\"bytes32\",\"indexed\":false,\"internalType\":\"bytes32\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Escape\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"venueCollateral\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"venueDebt\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Liquidate\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"repaid\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"seized\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"badBond\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"LiquidateBond\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"seized\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Rebase\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"newCollateral\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"newDebt\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"newFixedLeg\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"newBond\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"venueCollateral\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"venueDebt\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"badDebt\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Refinance\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"newVenueId\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"newVenueAdapter\",\"type\":\"address\",\"indexed\":false,\"internalType\":\"address\"},{\"name\":\"newCollateralIndex\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"newDebtIndex\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"data\",\"type\":\"bytes\",\"indexed\":false,\"internalType\":\"bytes\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Repay\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"repaid\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"badBond\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetAuthorization\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"authorizer\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"authorized\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"isAuthorized\",\"type\":\"bool\",\"indexed\":false,\"internalType\":\"bool\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetFee\",\"inputs\":[{\"name\":\"newFee\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetFeeRecipient\",\"inputs\":[{\"name\":\"newFeeRecipient\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetNonce\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"authorizer\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"nonce\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetOwner\",\"inputs\":[{\"name\":\"newOwner\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetQuoteNonce\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"solver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"nonce\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SetVenueAdapter\",\"inputs\":[{\"name\":\"venueId\",\"type\":\"uint256\",\"indexed\":true,\"internalType\":\"uint256\"},{\"name\":\"adapter\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SupplyBond\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"SupplyCollateral\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"Take\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"quote\",\"type\":\"tuple\",\"indexed\":false,\"internalType\":\"structQuote\",\"components\":[{\"name\":\"borrower\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"solver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"blm\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateralToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"debtToken\",\"type\":\"address\",\"internalType\":\"address\"},{\"name\":\"collateral\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"debt\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"fixedRate\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"duration\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"overdueRate\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"overduePeriod\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bond\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"bondLltv\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"venueBitmap\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"venueId\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"deadline\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"nonce\",\"type\":\"uint256\",\"internalType\":\"uint256\"},{\"name\":\"data\",\"type\":\"bytes\",\"internalType\":\"bytes\"}]},{\"name\":\"collateralIndex\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"},{\"name\":\"debtIndex\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"WithdrawBond\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"event\",\"name\":\"WithdrawCollateral\",\"inputs\":[{\"name\":\"caller\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"pod\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"receiver\",\"type\":\"address\",\"indexed\":true,\"internalType\":\"address\"},{\"name\":\"amount\",\"type\":\"uint256\",\"indexed\":false,\"internalType\":\"uint256\"}],\"anonymous\":false},{\"type\":\"error\",\"name\":\"AdapterNotSet\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"AlreadySet\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"BlmNotEnabled\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"BondLltvNotEnabled\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"BondLltvTooHigh\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"CastOverflow\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"FeeTooHigh\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"FixedRateTooHigh\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"HealthyBond\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"HealthyLoan\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InsufficientBond\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InsufficientCollateral\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InvalidData\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InvalidDuration\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InvalidNonce\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"InvalidSignature\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"LiquidatableLoan\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"LoanNotCreated\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"LoanNotResolved\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"NotAllowedVenue\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"NotMultipleOfBp\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"OverduePeriodTooHigh\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"OverdueRateTooHigh\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"QuoteExpired\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"SignatureExpired\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"Unauthorized\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"VenueIdTooHigh\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"ZeroAddress\",\"inputs\":[]},{\"type\":\"error\",\"name\":\"ZeroAmount\",\"inputs\":[]}]",
}

// IrisABI is the input ABI used to generate the binding from.
// Deprecated: Use IrisMetaData.ABI instead.
var IrisABI = IrisMetaData.ABI

// Iris is an auto generated Go binding around an Ethereum contract.
type Iris struct {
	IrisCaller     // Read-only binding to the contract
	IrisTransactor // Write-only binding to the contract
	IrisFilterer   // Log filterer for contract events
}

// IrisCaller is an auto generated read-only Go binding around an Ethereum contract.
type IrisCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// IrisTransactor is an auto generated write-only Go binding around an Ethereum contract.
type IrisTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// IrisFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type IrisFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// IrisSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type IrisSession struct {
	Contract     *Iris             // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// IrisCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type IrisCallerSession struct {
	Contract *IrisCaller   // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts // Call options to use throughout this session
}

// IrisTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type IrisTransactorSession struct {
	Contract     *IrisTransactor   // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// IrisRaw is an auto generated low-level Go binding around an Ethereum contract.
type IrisRaw struct {
	Contract *Iris // Generic contract binding to access the raw methods on
}

// IrisCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type IrisCallerRaw struct {
	Contract *IrisCaller // Generic read-only contract binding to access the raw methods on
}

// IrisTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type IrisTransactorRaw struct {
	Contract *IrisTransactor // Generic write-only contract binding to access the raw methods on
}

// NewIris creates a new instance of Iris, bound to a specific deployed contract.
func NewIris(address common.Address, backend bind.ContractBackend) (*Iris, error) {
	contract, err := bindIris(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &Iris{IrisCaller: IrisCaller{contract: contract}, IrisTransactor: IrisTransactor{contract: contract}, IrisFilterer: IrisFilterer{contract: contract}}, nil
}

// NewIrisCaller creates a new read-only instance of Iris, bound to a specific deployed contract.
func NewIrisCaller(address common.Address, caller bind.ContractCaller) (*IrisCaller, error) {
	contract, err := bindIris(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &IrisCaller{contract: contract}, nil
}

// NewIrisTransactor creates a new write-only instance of Iris, bound to a specific deployed contract.
func NewIrisTransactor(address common.Address, transactor bind.ContractTransactor) (*IrisTransactor, error) {
	contract, err := bindIris(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &IrisTransactor{contract: contract}, nil
}

// NewIrisFilterer creates a new log filterer instance of Iris, bound to a specific deployed contract.
func NewIrisFilterer(address common.Address, filterer bind.ContractFilterer) (*IrisFilterer, error) {
	contract, err := bindIris(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &IrisFilterer{contract: contract}, nil
}

// bindIris binds a generic wrapper to an already deployed contract.
func bindIris(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := IrisMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Iris *IrisRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Iris.Contract.IrisCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Iris *IrisRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Iris.Contract.IrisTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Iris *IrisRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Iris.Contract.IrisTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Iris *IrisCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Iris.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Iris *IrisTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Iris.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Iris *IrisTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Iris.Contract.contract.Transact(opts, method, params...)
}

// DOMAINSEPARATOR is a free data retrieval call binding the contract method 0x3644e515.
//
// Solidity: function DOMAIN_SEPARATOR() view returns(bytes32)
func (_Iris *IrisCaller) DOMAINSEPARATOR(opts *bind.CallOpts) ([32]byte, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "DOMAIN_SEPARATOR")

	if err != nil {
		return *new([32]byte), err
	}

	out0 := *abi.ConvertType(out[0], new([32]byte)).(*[32]byte)

	return out0, err

}

// DOMAINSEPARATOR is a free data retrieval call binding the contract method 0x3644e515.
//
// Solidity: function DOMAIN_SEPARATOR() view returns(bytes32)
func (_Iris *IrisSession) DOMAINSEPARATOR() ([32]byte, error) {
	return _Iris.Contract.DOMAINSEPARATOR(&_Iris.CallOpts)
}

// DOMAINSEPARATOR is a free data retrieval call binding the contract method 0x3644e515.
//
// Solidity: function DOMAIN_SEPARATOR() view returns(bytes32)
func (_Iris *IrisCallerSession) DOMAINSEPARATOR() ([32]byte, error) {
	return _Iris.Contract.DOMAINSEPARATOR(&_Iris.CallOpts)
}

// PODIMPL is a free data retrieval call binding the contract method 0xdecb94d4.
//
// Solidity: function POD_IMPL() view returns(address)
func (_Iris *IrisCaller) PODIMPL(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "POD_IMPL")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// PODIMPL is a free data retrieval call binding the contract method 0xdecb94d4.
//
// Solidity: function POD_IMPL() view returns(address)
func (_Iris *IrisSession) PODIMPL() (common.Address, error) {
	return _Iris.Contract.PODIMPL(&_Iris.CallOpts)
}

// PODIMPL is a free data retrieval call binding the contract method 0xdecb94d4.
//
// Solidity: function POD_IMPL() view returns(address)
func (_Iris *IrisCallerSession) PODIMPL() (common.Address, error) {
	return _Iris.Contract.PODIMPL(&_Iris.CallOpts)
}

// AccrueLegsView is a free data retrieval call binding the contract method 0xc10a7eb0.
//
// Solidity: function accrueLegsView(address pod) view returns(uint256, uint256, uint256, uint256, uint256)
func (_Iris *IrisCaller) AccrueLegsView(opts *bind.CallOpts, pod common.Address) (*big.Int, *big.Int, *big.Int, *big.Int, *big.Int, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "accrueLegsView", pod)

	if err != nil {
		return *new(*big.Int), *new(*big.Int), *new(*big.Int), *new(*big.Int), *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)
	out1 := *abi.ConvertType(out[1], new(*big.Int)).(**big.Int)
	out2 := *abi.ConvertType(out[2], new(*big.Int)).(**big.Int)
	out3 := *abi.ConvertType(out[3], new(*big.Int)).(**big.Int)
	out4 := *abi.ConvertType(out[4], new(*big.Int)).(**big.Int)

	return out0, out1, out2, out3, out4, err

}

// AccrueLegsView is a free data retrieval call binding the contract method 0xc10a7eb0.
//
// Solidity: function accrueLegsView(address pod) view returns(uint256, uint256, uint256, uint256, uint256)
func (_Iris *IrisSession) AccrueLegsView(pod common.Address) (*big.Int, *big.Int, *big.Int, *big.Int, *big.Int, error) {
	return _Iris.Contract.AccrueLegsView(&_Iris.CallOpts, pod)
}

// AccrueLegsView is a free data retrieval call binding the contract method 0xc10a7eb0.
//
// Solidity: function accrueLegsView(address pod) view returns(uint256, uint256, uint256, uint256, uint256)
func (_Iris *IrisCallerSession) AccrueLegsView(pod common.Address) (*big.Int, *big.Int, *big.Int, *big.Int, *big.Int, error) {
	return _Iris.Contract.AccrueLegsView(&_Iris.CallOpts, pod)
}

// Claimable is a free data retrieval call binding the contract method 0xd4570c1c.
//
// Solidity: function claimable(address token, address account) view returns(uint256)
func (_Iris *IrisCaller) Claimable(opts *bind.CallOpts, token common.Address, account common.Address) (*big.Int, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "claimable", token, account)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Claimable is a free data retrieval call binding the contract method 0xd4570c1c.
//
// Solidity: function claimable(address token, address account) view returns(uint256)
func (_Iris *IrisSession) Claimable(token common.Address, account common.Address) (*big.Int, error) {
	return _Iris.Contract.Claimable(&_Iris.CallOpts, token, account)
}

// Claimable is a free data retrieval call binding the contract method 0xd4570c1c.
//
// Solidity: function claimable(address token, address account) view returns(uint256)
func (_Iris *IrisCallerSession) Claimable(token common.Address, account common.Address) (*big.Int, error) {
	return _Iris.Contract.Claimable(&_Iris.CallOpts, token, account)
}

// Fee is a free data retrieval call binding the contract method 0xddca3f43.
//
// Solidity: function fee() view returns(uint16)
func (_Iris *IrisCaller) Fee(opts *bind.CallOpts) (uint16, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "fee")

	if err != nil {
		return *new(uint16), err
	}

	out0 := *abi.ConvertType(out[0], new(uint16)).(*uint16)

	return out0, err

}

// Fee is a free data retrieval call binding the contract method 0xddca3f43.
//
// Solidity: function fee() view returns(uint16)
func (_Iris *IrisSession) Fee() (uint16, error) {
	return _Iris.Contract.Fee(&_Iris.CallOpts)
}

// Fee is a free data retrieval call binding the contract method 0xddca3f43.
//
// Solidity: function fee() view returns(uint16)
func (_Iris *IrisCallerSession) Fee() (uint16, error) {
	return _Iris.Contract.Fee(&_Iris.CallOpts)
}

// FeeRecipient is a free data retrieval call binding the contract method 0x46904840.
//
// Solidity: function feeRecipient() view returns(address)
func (_Iris *IrisCaller) FeeRecipient(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "feeRecipient")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// FeeRecipient is a free data retrieval call binding the contract method 0x46904840.
//
// Solidity: function feeRecipient() view returns(address)
func (_Iris *IrisSession) FeeRecipient() (common.Address, error) {
	return _Iris.Contract.FeeRecipient(&_Iris.CallOpts)
}

// FeeRecipient is a free data retrieval call binding the contract method 0x46904840.
//
// Solidity: function feeRecipient() view returns(address)
func (_Iris *IrisCallerSession) FeeRecipient() (common.Address, error) {
	return _Iris.Contract.FeeRecipient(&_Iris.CallOpts)
}

// GetLoan is a free data retrieval call binding the contract method 0x33481fc9.
//
// Solidity: function getLoan(address pod) view returns((address,address,address,address,uint128,uint32,uint32,uint16,uint16,uint16,uint16))
func (_Iris *IrisCaller) GetLoan(opts *bind.CallOpts, pod common.Address) (Loan, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "getLoan", pod)

	if err != nil {
		return *new(Loan), err
	}

	out0 := *abi.ConvertType(out[0], new(Loan)).(*Loan)

	return out0, err

}

// GetLoan is a free data retrieval call binding the contract method 0x33481fc9.
//
// Solidity: function getLoan(address pod) view returns((address,address,address,address,uint128,uint32,uint32,uint16,uint16,uint16,uint16))
func (_Iris *IrisSession) GetLoan(pod common.Address) (Loan, error) {
	return _Iris.Contract.GetLoan(&_Iris.CallOpts, pod)
}

// GetLoan is a free data retrieval call binding the contract method 0x33481fc9.
//
// Solidity: function getLoan(address pod) view returns((address,address,address,address,uint128,uint32,uint32,uint16,uint16,uint16,uint16))
func (_Iris *IrisCallerSession) GetLoan(pod common.Address) (Loan, error) {
	return _Iris.Contract.GetLoan(&_Iris.CallOpts, pod)
}

// GetPosition is a free data retrieval call binding the contract method 0x16c19739.
//
// Solidity: function getPosition(address pod) view returns((uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint32,uint8,bytes))
func (_Iris *IrisCaller) GetPosition(opts *bind.CallOpts, pod common.Address) (Position, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "getPosition", pod)

	if err != nil {
		return *new(Position), err
	}

	out0 := *abi.ConvertType(out[0], new(Position)).(*Position)

	return out0, err

}

// GetPosition is a free data retrieval call binding the contract method 0x16c19739.
//
// Solidity: function getPosition(address pod) view returns((uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint32,uint8,bytes))
func (_Iris *IrisSession) GetPosition(pod common.Address) (Position, error) {
	return _Iris.Contract.GetPosition(&_Iris.CallOpts, pod)
}

// GetPosition is a free data retrieval call binding the contract method 0x16c19739.
//
// Solidity: function getPosition(address pod) view returns((uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint128,uint32,uint8,bytes))
func (_Iris *IrisCallerSession) GetPosition(pod common.Address) (Position, error) {
	return _Iris.Contract.GetPosition(&_Iris.CallOpts, pod)
}

// IsAuthorized is a free data retrieval call binding the contract method 0x65e4ad9e.
//
// Solidity: function isAuthorized(address authorizer, address authorized) view returns(bool)
func (_Iris *IrisCaller) IsAuthorized(opts *bind.CallOpts, authorizer common.Address, authorized common.Address) (bool, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "isAuthorized", authorizer, authorized)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// IsAuthorized is a free data retrieval call binding the contract method 0x65e4ad9e.
//
// Solidity: function isAuthorized(address authorizer, address authorized) view returns(bool)
func (_Iris *IrisSession) IsAuthorized(authorizer common.Address, authorized common.Address) (bool, error) {
	return _Iris.Contract.IsAuthorized(&_Iris.CallOpts, authorizer, authorized)
}

// IsAuthorized is a free data retrieval call binding the contract method 0x65e4ad9e.
//
// Solidity: function isAuthorized(address authorizer, address authorized) view returns(bool)
func (_Iris *IrisCallerSession) IsAuthorized(authorizer common.Address, authorized common.Address) (bool, error) {
	return _Iris.Contract.IsAuthorized(&_Iris.CallOpts, authorizer, authorized)
}

// IsBlmEnabled is a free data retrieval call binding the contract method 0x27cf9a13.
//
// Solidity: function isBlmEnabled(address blm) view returns(bool)
func (_Iris *IrisCaller) IsBlmEnabled(opts *bind.CallOpts, blm common.Address) (bool, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "isBlmEnabled", blm)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// IsBlmEnabled is a free data retrieval call binding the contract method 0x27cf9a13.
//
// Solidity: function isBlmEnabled(address blm) view returns(bool)
func (_Iris *IrisSession) IsBlmEnabled(blm common.Address) (bool, error) {
	return _Iris.Contract.IsBlmEnabled(&_Iris.CallOpts, blm)
}

// IsBlmEnabled is a free data retrieval call binding the contract method 0x27cf9a13.
//
// Solidity: function isBlmEnabled(address blm) view returns(bool)
func (_Iris *IrisCallerSession) IsBlmEnabled(blm common.Address) (bool, error) {
	return _Iris.Contract.IsBlmEnabled(&_Iris.CallOpts, blm)
}

// IsBondLltvEnabled is a free data retrieval call binding the contract method 0x06ad5c6c.
//
// Solidity: function isBondLltvEnabled(uint256 lltv) view returns(bool)
func (_Iris *IrisCaller) IsBondLltvEnabled(opts *bind.CallOpts, lltv *big.Int) (bool, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "isBondLltvEnabled", lltv)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// IsBondLltvEnabled is a free data retrieval call binding the contract method 0x06ad5c6c.
//
// Solidity: function isBondLltvEnabled(uint256 lltv) view returns(bool)
func (_Iris *IrisSession) IsBondLltvEnabled(lltv *big.Int) (bool, error) {
	return _Iris.Contract.IsBondLltvEnabled(&_Iris.CallOpts, lltv)
}

// IsBondLltvEnabled is a free data retrieval call binding the contract method 0x06ad5c6c.
//
// Solidity: function isBondLltvEnabled(uint256 lltv) view returns(bool)
func (_Iris *IrisCallerSession) IsBondLltvEnabled(lltv *big.Int) (bool, error) {
	return _Iris.Contract.IsBondLltvEnabled(&_Iris.CallOpts, lltv)
}

// IsDataEnabled is a free data retrieval call binding the contract method 0xe86ea5f0.
//
// Solidity: function isDataEnabled(bytes32 data) view returns(bool)
func (_Iris *IrisCaller) IsDataEnabled(opts *bind.CallOpts, data [32]byte) (bool, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "isDataEnabled", data)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// IsDataEnabled is a free data retrieval call binding the contract method 0xe86ea5f0.
//
// Solidity: function isDataEnabled(bytes32 data) view returns(bool)
func (_Iris *IrisSession) IsDataEnabled(data [32]byte) (bool, error) {
	return _Iris.Contract.IsDataEnabled(&_Iris.CallOpts, data)
}

// IsDataEnabled is a free data retrieval call binding the contract method 0xe86ea5f0.
//
// Solidity: function isDataEnabled(bytes32 data) view returns(bool)
func (_Iris *IrisCallerSession) IsDataEnabled(data [32]byte) (bool, error) {
	return _Iris.Contract.IsDataEnabled(&_Iris.CallOpts, data)
}

// IsQuoteNonceUsed is a free data retrieval call binding the contract method 0xf196623b.
//
// Solidity: function isQuoteNonceUsed(address solver, uint256 nonce) view returns(bool)
func (_Iris *IrisCaller) IsQuoteNonceUsed(opts *bind.CallOpts, solver common.Address, nonce *big.Int) (bool, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "isQuoteNonceUsed", solver, nonce)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// IsQuoteNonceUsed is a free data retrieval call binding the contract method 0xf196623b.
//
// Solidity: function isQuoteNonceUsed(address solver, uint256 nonce) view returns(bool)
func (_Iris *IrisSession) IsQuoteNonceUsed(solver common.Address, nonce *big.Int) (bool, error) {
	return _Iris.Contract.IsQuoteNonceUsed(&_Iris.CallOpts, solver, nonce)
}

// IsQuoteNonceUsed is a free data retrieval call binding the contract method 0xf196623b.
//
// Solidity: function isQuoteNonceUsed(address solver, uint256 nonce) view returns(bool)
func (_Iris *IrisCallerSession) IsQuoteNonceUsed(solver common.Address, nonce *big.Int) (bool, error) {
	return _Iris.Contract.IsQuoteNonceUsed(&_Iris.CallOpts, solver, nonce)
}

// Nonce is a free data retrieval call binding the contract method 0x70ae92d2.
//
// Solidity: function nonce(address authorizer) view returns(uint256)
func (_Iris *IrisCaller) Nonce(opts *bind.CallOpts, authorizer common.Address) (*big.Int, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "nonce", authorizer)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Nonce is a free data retrieval call binding the contract method 0x70ae92d2.
//
// Solidity: function nonce(address authorizer) view returns(uint256)
func (_Iris *IrisSession) Nonce(authorizer common.Address) (*big.Int, error) {
	return _Iris.Contract.Nonce(&_Iris.CallOpts, authorizer)
}

// Nonce is a free data retrieval call binding the contract method 0x70ae92d2.
//
// Solidity: function nonce(address authorizer) view returns(uint256)
func (_Iris *IrisCallerSession) Nonce(authorizer common.Address) (*big.Int, error) {
	return _Iris.Contract.Nonce(&_Iris.CallOpts, authorizer)
}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_Iris *IrisCaller) Owner(opts *bind.CallOpts) (common.Address, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "owner")

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_Iris *IrisSession) Owner() (common.Address, error) {
	return _Iris.Contract.Owner(&_Iris.CallOpts)
}

// Owner is a free data retrieval call binding the contract method 0x8da5cb5b.
//
// Solidity: function owner() view returns(address)
func (_Iris *IrisCallerSession) Owner() (common.Address, error) {
	return _Iris.Contract.Owner(&_Iris.CallOpts)
}

// VenueAdapter is a free data retrieval call binding the contract method 0x6ab2c4f7.
//
// Solidity: function venueAdapter(uint256 venueId) view returns(address adapter)
func (_Iris *IrisCaller) VenueAdapter(opts *bind.CallOpts, venueId *big.Int) (common.Address, error) {
	var out []interface{}
	err := _Iris.contract.Call(opts, &out, "venueAdapter", venueId)

	if err != nil {
		return *new(common.Address), err
	}

	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)

	return out0, err

}

// VenueAdapter is a free data retrieval call binding the contract method 0x6ab2c4f7.
//
// Solidity: function venueAdapter(uint256 venueId) view returns(address adapter)
func (_Iris *IrisSession) VenueAdapter(venueId *big.Int) (common.Address, error) {
	return _Iris.Contract.VenueAdapter(&_Iris.CallOpts, venueId)
}

// VenueAdapter is a free data retrieval call binding the contract method 0x6ab2c4f7.
//
// Solidity: function venueAdapter(uint256 venueId) view returns(address adapter)
func (_Iris *IrisCallerSession) VenueAdapter(venueId *big.Int) (common.Address, error) {
	return _Iris.Contract.VenueAdapter(&_Iris.CallOpts, venueId)
}

// Claim is a paid mutator transaction binding the contract method 0xc83958d1.
//
// Solidity: function claim(address token, uint256 amount, address onBehalf, address receiver) returns()
func (_Iris *IrisTransactor) Claim(opts *bind.TransactOpts, token common.Address, amount *big.Int, onBehalf common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "claim", token, amount, onBehalf, receiver)
}

// Claim is a paid mutator transaction binding the contract method 0xc83958d1.
//
// Solidity: function claim(address token, uint256 amount, address onBehalf, address receiver) returns()
func (_Iris *IrisSession) Claim(token common.Address, amount *big.Int, onBehalf common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Claim(&_Iris.TransactOpts, token, amount, onBehalf, receiver)
}

// Claim is a paid mutator transaction binding the contract method 0xc83958d1.
//
// Solidity: function claim(address token, uint256 amount, address onBehalf, address receiver) returns()
func (_Iris *IrisTransactorSession) Claim(token common.Address, amount *big.Int, onBehalf common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Claim(&_Iris.TransactOpts, token, amount, onBehalf, receiver)
}

// EnableBlm is a paid mutator transaction binding the contract method 0x03e771b8.
//
// Solidity: function enableBlm(address blm) returns()
func (_Iris *IrisTransactor) EnableBlm(opts *bind.TransactOpts, blm common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "enableBlm", blm)
}

// EnableBlm is a paid mutator transaction binding the contract method 0x03e771b8.
//
// Solidity: function enableBlm(address blm) returns()
func (_Iris *IrisSession) EnableBlm(blm common.Address) (*types.Transaction, error) {
	return _Iris.Contract.EnableBlm(&_Iris.TransactOpts, blm)
}

// EnableBlm is a paid mutator transaction binding the contract method 0x03e771b8.
//
// Solidity: function enableBlm(address blm) returns()
func (_Iris *IrisTransactorSession) EnableBlm(blm common.Address) (*types.Transaction, error) {
	return _Iris.Contract.EnableBlm(&_Iris.TransactOpts, blm)
}

// EnableBondLltv is a paid mutator transaction binding the contract method 0x118d8221.
//
// Solidity: function enableBondLltv(uint256 lltv) returns()
func (_Iris *IrisTransactor) EnableBondLltv(opts *bind.TransactOpts, lltv *big.Int) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "enableBondLltv", lltv)
}

// EnableBondLltv is a paid mutator transaction binding the contract method 0x118d8221.
//
// Solidity: function enableBondLltv(uint256 lltv) returns()
func (_Iris *IrisSession) EnableBondLltv(lltv *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.EnableBondLltv(&_Iris.TransactOpts, lltv)
}

// EnableBondLltv is a paid mutator transaction binding the contract method 0x118d8221.
//
// Solidity: function enableBondLltv(uint256 lltv) returns()
func (_Iris *IrisTransactorSession) EnableBondLltv(lltv *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.EnableBondLltv(&_Iris.TransactOpts, lltv)
}

// EnableData is a paid mutator transaction binding the contract method 0x3d6aba0e.
//
// Solidity: function enableData(bytes32 data) returns()
func (_Iris *IrisTransactor) EnableData(opts *bind.TransactOpts, data [32]byte) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "enableData", data)
}

// EnableData is a paid mutator transaction binding the contract method 0x3d6aba0e.
//
// Solidity: function enableData(bytes32 data) returns()
func (_Iris *IrisSession) EnableData(data [32]byte) (*types.Transaction, error) {
	return _Iris.Contract.EnableData(&_Iris.TransactOpts, data)
}

// EnableData is a paid mutator transaction binding the contract method 0x3d6aba0e.
//
// Solidity: function enableData(bytes32 data) returns()
func (_Iris *IrisTransactorSession) EnableData(data [32]byte) (*types.Transaction, error) {
	return _Iris.Contract.EnableData(&_Iris.TransactOpts, data)
}

// Escape is a paid mutator transaction binding the contract method 0xb1e5cc85.
//
// Solidity: function escape(address pod, address receiver) returns()
func (_Iris *IrisTransactor) Escape(opts *bind.TransactOpts, pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "escape", pod, receiver)
}

// Escape is a paid mutator transaction binding the contract method 0xb1e5cc85.
//
// Solidity: function escape(address pod, address receiver) returns()
func (_Iris *IrisSession) Escape(pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Escape(&_Iris.TransactOpts, pod, receiver)
}

// Escape is a paid mutator transaction binding the contract method 0xb1e5cc85.
//
// Solidity: function escape(address pod, address receiver) returns()
func (_Iris *IrisTransactorSession) Escape(pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Escape(&_Iris.TransactOpts, pod, receiver)
}

// Liquidate is a paid mutator transaction binding the contract method 0x86b9d81f.
//
// Solidity: function liquidate(address pod, address receiver) returns(uint256, uint256)
func (_Iris *IrisTransactor) Liquidate(opts *bind.TransactOpts, pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "liquidate", pod, receiver)
}

// Liquidate is a paid mutator transaction binding the contract method 0x86b9d81f.
//
// Solidity: function liquidate(address pod, address receiver) returns(uint256, uint256)
func (_Iris *IrisSession) Liquidate(pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Liquidate(&_Iris.TransactOpts, pod, receiver)
}

// Liquidate is a paid mutator transaction binding the contract method 0x86b9d81f.
//
// Solidity: function liquidate(address pod, address receiver) returns(uint256, uint256)
func (_Iris *IrisTransactorSession) Liquidate(pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Liquidate(&_Iris.TransactOpts, pod, receiver)
}

// LiquidateBond is a paid mutator transaction binding the contract method 0x810e7ea5.
//
// Solidity: function liquidateBond(address pod, address receiver) returns(uint256)
func (_Iris *IrisTransactor) LiquidateBond(opts *bind.TransactOpts, pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "liquidateBond", pod, receiver)
}

// LiquidateBond is a paid mutator transaction binding the contract method 0x810e7ea5.
//
// Solidity: function liquidateBond(address pod, address receiver) returns(uint256)
func (_Iris *IrisSession) LiquidateBond(pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.LiquidateBond(&_Iris.TransactOpts, pod, receiver)
}

// LiquidateBond is a paid mutator transaction binding the contract method 0x810e7ea5.
//
// Solidity: function liquidateBond(address pod, address receiver) returns(uint256)
func (_Iris *IrisTransactorSession) LiquidateBond(pod common.Address, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.LiquidateBond(&_Iris.TransactOpts, pod, receiver)
}

// Rebase is a paid mutator transaction binding the contract method 0xd0df1374.
//
// Solidity: function rebase(address pod) returns()
func (_Iris *IrisTransactor) Rebase(opts *bind.TransactOpts, pod common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "rebase", pod)
}

// Rebase is a paid mutator transaction binding the contract method 0xd0df1374.
//
// Solidity: function rebase(address pod) returns()
func (_Iris *IrisSession) Rebase(pod common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Rebase(&_Iris.TransactOpts, pod)
}

// Rebase is a paid mutator transaction binding the contract method 0xd0df1374.
//
// Solidity: function rebase(address pod) returns()
func (_Iris *IrisTransactorSession) Rebase(pod common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Rebase(&_Iris.TransactOpts, pod)
}

// Refinance is a paid mutator transaction binding the contract method 0x67960bf8.
//
// Solidity: function refinance(address pod, address receiver, uint256 newVenueId, bytes data) returns()
func (_Iris *IrisTransactor) Refinance(opts *bind.TransactOpts, pod common.Address, receiver common.Address, newVenueId *big.Int, data []byte) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "refinance", pod, receiver, newVenueId, data)
}

// Refinance is a paid mutator transaction binding the contract method 0x67960bf8.
//
// Solidity: function refinance(address pod, address receiver, uint256 newVenueId, bytes data) returns()
func (_Iris *IrisSession) Refinance(pod common.Address, receiver common.Address, newVenueId *big.Int, data []byte) (*types.Transaction, error) {
	return _Iris.Contract.Refinance(&_Iris.TransactOpts, pod, receiver, newVenueId, data)
}

// Refinance is a paid mutator transaction binding the contract method 0x67960bf8.
//
// Solidity: function refinance(address pod, address receiver, uint256 newVenueId, bytes data) returns()
func (_Iris *IrisTransactorSession) Refinance(pod common.Address, receiver common.Address, newVenueId *big.Int, data []byte) (*types.Transaction, error) {
	return _Iris.Contract.Refinance(&_Iris.TransactOpts, pod, receiver, newVenueId, data)
}

// Repay is a paid mutator transaction binding the contract method 0x9f7c73e9.
//
// Solidity: function repay(address pod) returns(uint256)
func (_Iris *IrisTransactor) Repay(opts *bind.TransactOpts, pod common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "repay", pod)
}

// Repay is a paid mutator transaction binding the contract method 0x9f7c73e9.
//
// Solidity: function repay(address pod) returns(uint256)
func (_Iris *IrisSession) Repay(pod common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Repay(&_Iris.TransactOpts, pod)
}

// Repay is a paid mutator transaction binding the contract method 0x9f7c73e9.
//
// Solidity: function repay(address pod) returns(uint256)
func (_Iris *IrisTransactorSession) Repay(pod common.Address) (*types.Transaction, error) {
	return _Iris.Contract.Repay(&_Iris.TransactOpts, pod)
}

// SetAuthorization is a paid mutator transaction binding the contract method 0xeecea000.
//
// Solidity: function setAuthorization(address authorized, bool newIsAuthorized) returns()
func (_Iris *IrisTransactor) SetAuthorization(opts *bind.TransactOpts, authorized common.Address, newIsAuthorized bool) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "setAuthorization", authorized, newIsAuthorized)
}

// SetAuthorization is a paid mutator transaction binding the contract method 0xeecea000.
//
// Solidity: function setAuthorization(address authorized, bool newIsAuthorized) returns()
func (_Iris *IrisSession) SetAuthorization(authorized common.Address, newIsAuthorized bool) (*types.Transaction, error) {
	return _Iris.Contract.SetAuthorization(&_Iris.TransactOpts, authorized, newIsAuthorized)
}

// SetAuthorization is a paid mutator transaction binding the contract method 0xeecea000.
//
// Solidity: function setAuthorization(address authorized, bool newIsAuthorized) returns()
func (_Iris *IrisTransactorSession) SetAuthorization(authorized common.Address, newIsAuthorized bool) (*types.Transaction, error) {
	return _Iris.Contract.SetAuthorization(&_Iris.TransactOpts, authorized, newIsAuthorized)
}

// SetAuthorizationWithSig is a paid mutator transaction binding the contract method 0x8daad04e.
//
// Solidity: function setAuthorizationWithSig((address,address,bool,uint256,uint256) authorization, bytes signature) returns()
func (_Iris *IrisTransactor) SetAuthorizationWithSig(opts *bind.TransactOpts, authorization Authorization, signature []byte) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "setAuthorizationWithSig", authorization, signature)
}

// SetAuthorizationWithSig is a paid mutator transaction binding the contract method 0x8daad04e.
//
// Solidity: function setAuthorizationWithSig((address,address,bool,uint256,uint256) authorization, bytes signature) returns()
func (_Iris *IrisSession) SetAuthorizationWithSig(authorization Authorization, signature []byte) (*types.Transaction, error) {
	return _Iris.Contract.SetAuthorizationWithSig(&_Iris.TransactOpts, authorization, signature)
}

// SetAuthorizationWithSig is a paid mutator transaction binding the contract method 0x8daad04e.
//
// Solidity: function setAuthorizationWithSig((address,address,bool,uint256,uint256) authorization, bytes signature) returns()
func (_Iris *IrisTransactorSession) SetAuthorizationWithSig(authorization Authorization, signature []byte) (*types.Transaction, error) {
	return _Iris.Contract.SetAuthorizationWithSig(&_Iris.TransactOpts, authorization, signature)
}

// SetFee is a paid mutator transaction binding the contract method 0x69fe0e2d.
//
// Solidity: function setFee(uint256 newFee) returns()
func (_Iris *IrisTransactor) SetFee(opts *bind.TransactOpts, newFee *big.Int) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "setFee", newFee)
}

// SetFee is a paid mutator transaction binding the contract method 0x69fe0e2d.
//
// Solidity: function setFee(uint256 newFee) returns()
func (_Iris *IrisSession) SetFee(newFee *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.SetFee(&_Iris.TransactOpts, newFee)
}

// SetFee is a paid mutator transaction binding the contract method 0x69fe0e2d.
//
// Solidity: function setFee(uint256 newFee) returns()
func (_Iris *IrisTransactorSession) SetFee(newFee *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.SetFee(&_Iris.TransactOpts, newFee)
}

// SetFeeRecipient is a paid mutator transaction binding the contract method 0xe74b981b.
//
// Solidity: function setFeeRecipient(address newFeeRecipient) returns()
func (_Iris *IrisTransactor) SetFeeRecipient(opts *bind.TransactOpts, newFeeRecipient common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "setFeeRecipient", newFeeRecipient)
}

// SetFeeRecipient is a paid mutator transaction binding the contract method 0xe74b981b.
//
// Solidity: function setFeeRecipient(address newFeeRecipient) returns()
func (_Iris *IrisSession) SetFeeRecipient(newFeeRecipient common.Address) (*types.Transaction, error) {
	return _Iris.Contract.SetFeeRecipient(&_Iris.TransactOpts, newFeeRecipient)
}

// SetFeeRecipient is a paid mutator transaction binding the contract method 0xe74b981b.
//
// Solidity: function setFeeRecipient(address newFeeRecipient) returns()
func (_Iris *IrisTransactorSession) SetFeeRecipient(newFeeRecipient common.Address) (*types.Transaction, error) {
	return _Iris.Contract.SetFeeRecipient(&_Iris.TransactOpts, newFeeRecipient)
}

// SetOwner is a paid mutator transaction binding the contract method 0x13af4035.
//
// Solidity: function setOwner(address newOwner) returns()
func (_Iris *IrisTransactor) SetOwner(opts *bind.TransactOpts, newOwner common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "setOwner", newOwner)
}

// SetOwner is a paid mutator transaction binding the contract method 0x13af4035.
//
// Solidity: function setOwner(address newOwner) returns()
func (_Iris *IrisSession) SetOwner(newOwner common.Address) (*types.Transaction, error) {
	return _Iris.Contract.SetOwner(&_Iris.TransactOpts, newOwner)
}

// SetOwner is a paid mutator transaction binding the contract method 0x13af4035.
//
// Solidity: function setOwner(address newOwner) returns()
func (_Iris *IrisTransactorSession) SetOwner(newOwner common.Address) (*types.Transaction, error) {
	return _Iris.Contract.SetOwner(&_Iris.TransactOpts, newOwner)
}

// SetVenueAdapter is a paid mutator transaction binding the contract method 0x9e15aa82.
//
// Solidity: function setVenueAdapter(uint256 venueId, address adapter) returns()
func (_Iris *IrisTransactor) SetVenueAdapter(opts *bind.TransactOpts, venueId *big.Int, adapter common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "setVenueAdapter", venueId, adapter)
}

// SetVenueAdapter is a paid mutator transaction binding the contract method 0x9e15aa82.
//
// Solidity: function setVenueAdapter(uint256 venueId, address adapter) returns()
func (_Iris *IrisSession) SetVenueAdapter(venueId *big.Int, adapter common.Address) (*types.Transaction, error) {
	return _Iris.Contract.SetVenueAdapter(&_Iris.TransactOpts, venueId, adapter)
}

// SetVenueAdapter is a paid mutator transaction binding the contract method 0x9e15aa82.
//
// Solidity: function setVenueAdapter(uint256 venueId, address adapter) returns()
func (_Iris *IrisTransactorSession) SetVenueAdapter(venueId *big.Int, adapter common.Address) (*types.Transaction, error) {
	return _Iris.Contract.SetVenueAdapter(&_Iris.TransactOpts, venueId, adapter)
}

// SupplyBond is a paid mutator transaction binding the contract method 0x425219c3.
//
// Solidity: function supplyBond(address pod, uint256 amount) returns()
func (_Iris *IrisTransactor) SupplyBond(opts *bind.TransactOpts, pod common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "supplyBond", pod, amount)
}

// SupplyBond is a paid mutator transaction binding the contract method 0x425219c3.
//
// Solidity: function supplyBond(address pod, uint256 amount) returns()
func (_Iris *IrisSession) SupplyBond(pod common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.SupplyBond(&_Iris.TransactOpts, pod, amount)
}

// SupplyBond is a paid mutator transaction binding the contract method 0x425219c3.
//
// Solidity: function supplyBond(address pod, uint256 amount) returns()
func (_Iris *IrisTransactorSession) SupplyBond(pod common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.SupplyBond(&_Iris.TransactOpts, pod, amount)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0xd2a8607b.
//
// Solidity: function supplyCollateral(address pod, uint256 amount) returns()
func (_Iris *IrisTransactor) SupplyCollateral(opts *bind.TransactOpts, pod common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "supplyCollateral", pod, amount)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0xd2a8607b.
//
// Solidity: function supplyCollateral(address pod, uint256 amount) returns()
func (_Iris *IrisSession) SupplyCollateral(pod common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.SupplyCollateral(&_Iris.TransactOpts, pod, amount)
}

// SupplyCollateral is a paid mutator transaction binding the contract method 0xd2a8607b.
//
// Solidity: function supplyCollateral(address pod, uint256 amount) returns()
func (_Iris *IrisTransactorSession) SupplyCollateral(pod common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Iris.Contract.SupplyCollateral(&_Iris.TransactOpts, pod, amount)
}

// Take is a paid mutator transaction binding the contract method 0xdb200ed0.
//
// Solidity: function take((address,address,address,address,address,address,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bytes) quote, bytes signature) returns(address)
func (_Iris *IrisTransactor) Take(opts *bind.TransactOpts, quote Quote, signature []byte) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "take", quote, signature)
}

// Take is a paid mutator transaction binding the contract method 0xdb200ed0.
//
// Solidity: function take((address,address,address,address,address,address,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bytes) quote, bytes signature) returns(address)
func (_Iris *IrisSession) Take(quote Quote, signature []byte) (*types.Transaction, error) {
	return _Iris.Contract.Take(&_Iris.TransactOpts, quote, signature)
}

// Take is a paid mutator transaction binding the contract method 0xdb200ed0.
//
// Solidity: function take((address,address,address,address,address,address,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bytes) quote, bytes signature) returns(address)
func (_Iris *IrisTransactorSession) Take(quote Quote, signature []byte) (*types.Transaction, error) {
	return _Iris.Contract.Take(&_Iris.TransactOpts, quote, signature)
}

// WithdrawBond is a paid mutator transaction binding the contract method 0xcfd4119b.
//
// Solidity: function withdrawBond(address pod, uint256 amount, address receiver) returns()
func (_Iris *IrisTransactor) WithdrawBond(opts *bind.TransactOpts, pod common.Address, amount *big.Int, receiver common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "withdrawBond", pod, amount, receiver)
}

// WithdrawBond is a paid mutator transaction binding the contract method 0xcfd4119b.
//
// Solidity: function withdrawBond(address pod, uint256 amount, address receiver) returns()
func (_Iris *IrisSession) WithdrawBond(pod common.Address, amount *big.Int, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.WithdrawBond(&_Iris.TransactOpts, pod, amount, receiver)
}

// WithdrawBond is a paid mutator transaction binding the contract method 0xcfd4119b.
//
// Solidity: function withdrawBond(address pod, uint256 amount, address receiver) returns()
func (_Iris *IrisTransactorSession) WithdrawBond(pod common.Address, amount *big.Int, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.WithdrawBond(&_Iris.TransactOpts, pod, amount, receiver)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x1f1088a0.
//
// Solidity: function withdrawCollateral(address pod, uint256 amount, address receiver) returns()
func (_Iris *IrisTransactor) WithdrawCollateral(opts *bind.TransactOpts, pod common.Address, amount *big.Int, receiver common.Address) (*types.Transaction, error) {
	return _Iris.contract.Transact(opts, "withdrawCollateral", pod, amount, receiver)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x1f1088a0.
//
// Solidity: function withdrawCollateral(address pod, uint256 amount, address receiver) returns()
func (_Iris *IrisSession) WithdrawCollateral(pod common.Address, amount *big.Int, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.WithdrawCollateral(&_Iris.TransactOpts, pod, amount, receiver)
}

// WithdrawCollateral is a paid mutator transaction binding the contract method 0x1f1088a0.
//
// Solidity: function withdrawCollateral(address pod, uint256 amount, address receiver) returns()
func (_Iris *IrisTransactorSession) WithdrawCollateral(pod common.Address, amount *big.Int, receiver common.Address) (*types.Transaction, error) {
	return _Iris.Contract.WithdrawCollateral(&_Iris.TransactOpts, pod, amount, receiver)
}

// IrisAccrueIterator is returned from FilterAccrue and is used to iterate over the raw logs and unpacked data for Accrue events raised by the Iris contract.
type IrisAccrueIterator struct {
	Event *IrisAccrue // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisAccrueIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisAccrue)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisAccrue)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisAccrueIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisAccrueIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisAccrue represents a Accrue event raised by the Iris contract.
type IrisAccrue struct {
	Pod                common.Address
	NewCollateralIndex *big.Int
	NewDebtIndex       *big.Int
	FixedLeg           *big.Int
	FloatingLeg        *big.Int
	Surplus            *big.Int
	Raw                types.Log // Blockchain specific contextual infos
}

// FilterAccrue is a free log retrieval operation binding the contract event 0x0d6e542fcb653268017eae99eb00e3bbd5dc7301f09b2242c37dd566fad4e9f6.
//
// Solidity: event Accrue(address indexed pod, uint256 newCollateralIndex, uint256 newDebtIndex, uint256 fixedLeg, uint256 floatingLeg, uint256 surplus)
func (_Iris *IrisFilterer) FilterAccrue(opts *bind.FilterOpts, pod []common.Address) (*IrisAccrueIterator, error) {

	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Accrue", podRule)
	if err != nil {
		return nil, err
	}
	return &IrisAccrueIterator{contract: _Iris.contract, event: "Accrue", logs: logs, sub: sub}, nil
}

// WatchAccrue is a free log subscription operation binding the contract event 0x0d6e542fcb653268017eae99eb00e3bbd5dc7301f09b2242c37dd566fad4e9f6.
//
// Solidity: event Accrue(address indexed pod, uint256 newCollateralIndex, uint256 newDebtIndex, uint256 fixedLeg, uint256 floatingLeg, uint256 surplus)
func (_Iris *IrisFilterer) WatchAccrue(opts *bind.WatchOpts, sink chan<- *IrisAccrue, pod []common.Address) (event.Subscription, error) {

	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Accrue", podRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisAccrue)
				if err := _Iris.contract.UnpackLog(event, "Accrue", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseAccrue is a log parse operation binding the contract event 0x0d6e542fcb653268017eae99eb00e3bbd5dc7301f09b2242c37dd566fad4e9f6.
//
// Solidity: event Accrue(address indexed pod, uint256 newCollateralIndex, uint256 newDebtIndex, uint256 fixedLeg, uint256 floatingLeg, uint256 surplus)
func (_Iris *IrisFilterer) ParseAccrue(log types.Log) (*IrisAccrue, error) {
	event := new(IrisAccrue)
	if err := _Iris.contract.UnpackLog(event, "Accrue", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisClaimIterator is returned from FilterClaim and is used to iterate over the raw logs and unpacked data for Claim events raised by the Iris contract.
type IrisClaimIterator struct {
	Event *IrisClaim // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisClaimIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisClaim)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisClaim)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisClaimIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisClaimIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisClaim represents a Claim event raised by the Iris contract.
type IrisClaim struct {
	Caller   common.Address
	Token    common.Address
	OnBehalf common.Address
	Receiver common.Address
	Amount   *big.Int
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterClaim is a free log retrieval operation binding the contract event 0x7276c0285f260d667df9ded71ca6a988145d36de1d14252710532b9de5f089fe.
//
// Solidity: event Claim(address indexed caller, address indexed token, address indexed onBehalf, address receiver, uint256 amount)
func (_Iris *IrisFilterer) FilterClaim(opts *bind.FilterOpts, caller []common.Address, token []common.Address, onBehalf []common.Address) (*IrisClaimIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var onBehalfRule []interface{}
	for _, onBehalfItem := range onBehalf {
		onBehalfRule = append(onBehalfRule, onBehalfItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Claim", callerRule, tokenRule, onBehalfRule)
	if err != nil {
		return nil, err
	}
	return &IrisClaimIterator{contract: _Iris.contract, event: "Claim", logs: logs, sub: sub}, nil
}

// WatchClaim is a free log subscription operation binding the contract event 0x7276c0285f260d667df9ded71ca6a988145d36de1d14252710532b9de5f089fe.
//
// Solidity: event Claim(address indexed caller, address indexed token, address indexed onBehalf, address receiver, uint256 amount)
func (_Iris *IrisFilterer) WatchClaim(opts *bind.WatchOpts, sink chan<- *IrisClaim, caller []common.Address, token []common.Address, onBehalf []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var onBehalfRule []interface{}
	for _, onBehalfItem := range onBehalf {
		onBehalfRule = append(onBehalfRule, onBehalfItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Claim", callerRule, tokenRule, onBehalfRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisClaim)
				if err := _Iris.contract.UnpackLog(event, "Claim", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseClaim is a log parse operation binding the contract event 0x7276c0285f260d667df9ded71ca6a988145d36de1d14252710532b9de5f089fe.
//
// Solidity: event Claim(address indexed caller, address indexed token, address indexed onBehalf, address receiver, uint256 amount)
func (_Iris *IrisFilterer) ParseClaim(log types.Log) (*IrisClaim, error) {
	event := new(IrisClaim)
	if err := _Iris.contract.UnpackLog(event, "Claim", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisClaimableIterator is returned from FilterClaimable and is used to iterate over the raw logs and unpacked data for Claimable events raised by the Iris contract.
type IrisClaimableIterator struct {
	Event *IrisClaimable // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisClaimableIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisClaimable)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisClaimable)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisClaimableIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisClaimableIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisClaimable represents a Claimable event raised by the Iris contract.
type IrisClaimable struct {
	Token   common.Address
	Account common.Address
	Amount  *big.Int
	Raw     types.Log // Blockchain specific contextual infos
}

// FilterClaimable is a free log retrieval operation binding the contract event 0x477735c2be56a616d9a5f363139b1e83e9a729c46dd50440d8be8131d79c5a39.
//
// Solidity: event Claimable(address indexed token, address indexed account, uint256 amount)
func (_Iris *IrisFilterer) FilterClaimable(opts *bind.FilterOpts, token []common.Address, account []common.Address) (*IrisClaimableIterator, error) {

	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var accountRule []interface{}
	for _, accountItem := range account {
		accountRule = append(accountRule, accountItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Claimable", tokenRule, accountRule)
	if err != nil {
		return nil, err
	}
	return &IrisClaimableIterator{contract: _Iris.contract, event: "Claimable", logs: logs, sub: sub}, nil
}

// WatchClaimable is a free log subscription operation binding the contract event 0x477735c2be56a616d9a5f363139b1e83e9a729c46dd50440d8be8131d79c5a39.
//
// Solidity: event Claimable(address indexed token, address indexed account, uint256 amount)
func (_Iris *IrisFilterer) WatchClaimable(opts *bind.WatchOpts, sink chan<- *IrisClaimable, token []common.Address, account []common.Address) (event.Subscription, error) {

	var tokenRule []interface{}
	for _, tokenItem := range token {
		tokenRule = append(tokenRule, tokenItem)
	}
	var accountRule []interface{}
	for _, accountItem := range account {
		accountRule = append(accountRule, accountItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Claimable", tokenRule, accountRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisClaimable)
				if err := _Iris.contract.UnpackLog(event, "Claimable", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseClaimable is a log parse operation binding the contract event 0x477735c2be56a616d9a5f363139b1e83e9a729c46dd50440d8be8131d79c5a39.
//
// Solidity: event Claimable(address indexed token, address indexed account, uint256 amount)
func (_Iris *IrisFilterer) ParseClaimable(log types.Log) (*IrisClaimable, error) {
	event := new(IrisClaimable)
	if err := _Iris.contract.UnpackLog(event, "Claimable", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisEnableBlmIterator is returned from FilterEnableBlm and is used to iterate over the raw logs and unpacked data for EnableBlm events raised by the Iris contract.
type IrisEnableBlmIterator struct {
	Event *IrisEnableBlm // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisEnableBlmIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisEnableBlm)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisEnableBlm)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisEnableBlmIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisEnableBlmIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisEnableBlm represents a EnableBlm event raised by the Iris contract.
type IrisEnableBlm struct {
	Blm common.Address
	Raw types.Log // Blockchain specific contextual infos
}

// FilterEnableBlm is a free log retrieval operation binding the contract event 0xa54882fa1fb8a827bb4baef7e8b81d769e2cb89190ed85e33ec33cf4ed5b3560.
//
// Solidity: event EnableBlm(address indexed blm)
func (_Iris *IrisFilterer) FilterEnableBlm(opts *bind.FilterOpts, blm []common.Address) (*IrisEnableBlmIterator, error) {

	var blmRule []interface{}
	for _, blmItem := range blm {
		blmRule = append(blmRule, blmItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "EnableBlm", blmRule)
	if err != nil {
		return nil, err
	}
	return &IrisEnableBlmIterator{contract: _Iris.contract, event: "EnableBlm", logs: logs, sub: sub}, nil
}

// WatchEnableBlm is a free log subscription operation binding the contract event 0xa54882fa1fb8a827bb4baef7e8b81d769e2cb89190ed85e33ec33cf4ed5b3560.
//
// Solidity: event EnableBlm(address indexed blm)
func (_Iris *IrisFilterer) WatchEnableBlm(opts *bind.WatchOpts, sink chan<- *IrisEnableBlm, blm []common.Address) (event.Subscription, error) {

	var blmRule []interface{}
	for _, blmItem := range blm {
		blmRule = append(blmRule, blmItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "EnableBlm", blmRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisEnableBlm)
				if err := _Iris.contract.UnpackLog(event, "EnableBlm", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseEnableBlm is a log parse operation binding the contract event 0xa54882fa1fb8a827bb4baef7e8b81d769e2cb89190ed85e33ec33cf4ed5b3560.
//
// Solidity: event EnableBlm(address indexed blm)
func (_Iris *IrisFilterer) ParseEnableBlm(log types.Log) (*IrisEnableBlm, error) {
	event := new(IrisEnableBlm)
	if err := _Iris.contract.UnpackLog(event, "EnableBlm", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisEnableBondLltvIterator is returned from FilterEnableBondLltv and is used to iterate over the raw logs and unpacked data for EnableBondLltv events raised by the Iris contract.
type IrisEnableBondLltvIterator struct {
	Event *IrisEnableBondLltv // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisEnableBondLltvIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisEnableBondLltv)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisEnableBondLltv)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisEnableBondLltvIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisEnableBondLltvIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisEnableBondLltv represents a EnableBondLltv event raised by the Iris contract.
type IrisEnableBondLltv struct {
	Lltv *big.Int
	Raw  types.Log // Blockchain specific contextual infos
}

// FilterEnableBondLltv is a free log retrieval operation binding the contract event 0x936a106cc90696a23e643a4cc6fed897eb676377b284deaf372e1773c29d4159.
//
// Solidity: event EnableBondLltv(uint256 lltv)
func (_Iris *IrisFilterer) FilterEnableBondLltv(opts *bind.FilterOpts) (*IrisEnableBondLltvIterator, error) {

	logs, sub, err := _Iris.contract.FilterLogs(opts, "EnableBondLltv")
	if err != nil {
		return nil, err
	}
	return &IrisEnableBondLltvIterator{contract: _Iris.contract, event: "EnableBondLltv", logs: logs, sub: sub}, nil
}

// WatchEnableBondLltv is a free log subscription operation binding the contract event 0x936a106cc90696a23e643a4cc6fed897eb676377b284deaf372e1773c29d4159.
//
// Solidity: event EnableBondLltv(uint256 lltv)
func (_Iris *IrisFilterer) WatchEnableBondLltv(opts *bind.WatchOpts, sink chan<- *IrisEnableBondLltv) (event.Subscription, error) {

	logs, sub, err := _Iris.contract.WatchLogs(opts, "EnableBondLltv")
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisEnableBondLltv)
				if err := _Iris.contract.UnpackLog(event, "EnableBondLltv", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseEnableBondLltv is a log parse operation binding the contract event 0x936a106cc90696a23e643a4cc6fed897eb676377b284deaf372e1773c29d4159.
//
// Solidity: event EnableBondLltv(uint256 lltv)
func (_Iris *IrisFilterer) ParseEnableBondLltv(log types.Log) (*IrisEnableBondLltv, error) {
	event := new(IrisEnableBondLltv)
	if err := _Iris.contract.UnpackLog(event, "EnableBondLltv", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisEnableDataIterator is returned from FilterEnableData and is used to iterate over the raw logs and unpacked data for EnableData events raised by the Iris contract.
type IrisEnableDataIterator struct {
	Event *IrisEnableData // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisEnableDataIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisEnableData)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisEnableData)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisEnableDataIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisEnableDataIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisEnableData represents a EnableData event raised by the Iris contract.
type IrisEnableData struct {
	Data [32]byte
	Raw  types.Log // Blockchain specific contextual infos
}

// FilterEnableData is a free log retrieval operation binding the contract event 0x48c9e3807da03d4aaeb8e121cfb58aa3387daa44127ca7078d7e0cdf78632f96.
//
// Solidity: event EnableData(bytes32 data)
func (_Iris *IrisFilterer) FilterEnableData(opts *bind.FilterOpts) (*IrisEnableDataIterator, error) {

	logs, sub, err := _Iris.contract.FilterLogs(opts, "EnableData")
	if err != nil {
		return nil, err
	}
	return &IrisEnableDataIterator{contract: _Iris.contract, event: "EnableData", logs: logs, sub: sub}, nil
}

// WatchEnableData is a free log subscription operation binding the contract event 0x48c9e3807da03d4aaeb8e121cfb58aa3387daa44127ca7078d7e0cdf78632f96.
//
// Solidity: event EnableData(bytes32 data)
func (_Iris *IrisFilterer) WatchEnableData(opts *bind.WatchOpts, sink chan<- *IrisEnableData) (event.Subscription, error) {

	logs, sub, err := _Iris.contract.WatchLogs(opts, "EnableData")
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisEnableData)
				if err := _Iris.contract.UnpackLog(event, "EnableData", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseEnableData is a log parse operation binding the contract event 0x48c9e3807da03d4aaeb8e121cfb58aa3387daa44127ca7078d7e0cdf78632f96.
//
// Solidity: event EnableData(bytes32 data)
func (_Iris *IrisFilterer) ParseEnableData(log types.Log) (*IrisEnableData, error) {
	event := new(IrisEnableData)
	if err := _Iris.contract.UnpackLog(event, "EnableData", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisEscapeIterator is returned from FilterEscape and is used to iterate over the raw logs and unpacked data for Escape events raised by the Iris contract.
type IrisEscapeIterator struct {
	Event *IrisEscape // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisEscapeIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisEscape)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisEscape)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisEscapeIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisEscapeIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisEscape represents a Escape event raised by the Iris contract.
type IrisEscape struct {
	Caller          common.Address
	Pod             common.Address
	Receiver        common.Address
	VenueCollateral *big.Int
	VenueDebt       *big.Int
	Raw             types.Log // Blockchain specific contextual infos
}

// FilterEscape is a free log retrieval operation binding the contract event 0xd6239c3a6778fe997141cbd62aefdd3104b541faeed1226eeb3ba5fc1315b3f8.
//
// Solidity: event Escape(address indexed caller, address indexed pod, address indexed receiver, uint256 venueCollateral, uint256 venueDebt)
func (_Iris *IrisFilterer) FilterEscape(opts *bind.FilterOpts, caller []common.Address, pod []common.Address, receiver []common.Address) (*IrisEscapeIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Escape", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return &IrisEscapeIterator{contract: _Iris.contract, event: "Escape", logs: logs, sub: sub}, nil
}

// WatchEscape is a free log subscription operation binding the contract event 0xd6239c3a6778fe997141cbd62aefdd3104b541faeed1226eeb3ba5fc1315b3f8.
//
// Solidity: event Escape(address indexed caller, address indexed pod, address indexed receiver, uint256 venueCollateral, uint256 venueDebt)
func (_Iris *IrisFilterer) WatchEscape(opts *bind.WatchOpts, sink chan<- *IrisEscape, caller []common.Address, pod []common.Address, receiver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Escape", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisEscape)
				if err := _Iris.contract.UnpackLog(event, "Escape", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseEscape is a log parse operation binding the contract event 0xd6239c3a6778fe997141cbd62aefdd3104b541faeed1226eeb3ba5fc1315b3f8.
//
// Solidity: event Escape(address indexed caller, address indexed pod, address indexed receiver, uint256 venueCollateral, uint256 venueDebt)
func (_Iris *IrisFilterer) ParseEscape(log types.Log) (*IrisEscape, error) {
	event := new(IrisEscape)
	if err := _Iris.contract.UnpackLog(event, "Escape", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisLiquidateIterator is returned from FilterLiquidate and is used to iterate over the raw logs and unpacked data for Liquidate events raised by the Iris contract.
type IrisLiquidateIterator struct {
	Event *IrisLiquidate // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisLiquidateIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisLiquidate)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisLiquidate)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisLiquidateIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisLiquidateIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisLiquidate represents a Liquidate event raised by the Iris contract.
type IrisLiquidate struct {
	Caller   common.Address
	Pod      common.Address
	Receiver common.Address
	Repaid   *big.Int
	Seized   *big.Int
	BadBond  *big.Int
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterLiquidate is a free log retrieval operation binding the contract event 0xb2b14447b2fb5b250428a70cf03fd19f8ff7ee7e04a46ebe7824df2a0c91a9e3.
//
// Solidity: event Liquidate(address indexed caller, address indexed pod, address indexed receiver, uint256 repaid, uint256 seized, uint256 badBond)
func (_Iris *IrisFilterer) FilterLiquidate(opts *bind.FilterOpts, caller []common.Address, pod []common.Address, receiver []common.Address) (*IrisLiquidateIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Liquidate", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return &IrisLiquidateIterator{contract: _Iris.contract, event: "Liquidate", logs: logs, sub: sub}, nil
}

// WatchLiquidate is a free log subscription operation binding the contract event 0xb2b14447b2fb5b250428a70cf03fd19f8ff7ee7e04a46ebe7824df2a0c91a9e3.
//
// Solidity: event Liquidate(address indexed caller, address indexed pod, address indexed receiver, uint256 repaid, uint256 seized, uint256 badBond)
func (_Iris *IrisFilterer) WatchLiquidate(opts *bind.WatchOpts, sink chan<- *IrisLiquidate, caller []common.Address, pod []common.Address, receiver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Liquidate", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisLiquidate)
				if err := _Iris.contract.UnpackLog(event, "Liquidate", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseLiquidate is a log parse operation binding the contract event 0xb2b14447b2fb5b250428a70cf03fd19f8ff7ee7e04a46ebe7824df2a0c91a9e3.
//
// Solidity: event Liquidate(address indexed caller, address indexed pod, address indexed receiver, uint256 repaid, uint256 seized, uint256 badBond)
func (_Iris *IrisFilterer) ParseLiquidate(log types.Log) (*IrisLiquidate, error) {
	event := new(IrisLiquidate)
	if err := _Iris.contract.UnpackLog(event, "Liquidate", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisLiquidateBondIterator is returned from FilterLiquidateBond and is used to iterate over the raw logs and unpacked data for LiquidateBond events raised by the Iris contract.
type IrisLiquidateBondIterator struct {
	Event *IrisLiquidateBond // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisLiquidateBondIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisLiquidateBond)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisLiquidateBond)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisLiquidateBondIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisLiquidateBondIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisLiquidateBond represents a LiquidateBond event raised by the Iris contract.
type IrisLiquidateBond struct {
	Caller   common.Address
	Pod      common.Address
	Receiver common.Address
	Seized   *big.Int
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterLiquidateBond is a free log retrieval operation binding the contract event 0x5a83963bd687b518b2ed7540ac1a050347063b186b2c96db23ef4390293937d6.
//
// Solidity: event LiquidateBond(address indexed caller, address indexed pod, address indexed receiver, uint256 seized)
func (_Iris *IrisFilterer) FilterLiquidateBond(opts *bind.FilterOpts, caller []common.Address, pod []common.Address, receiver []common.Address) (*IrisLiquidateBondIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "LiquidateBond", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return &IrisLiquidateBondIterator{contract: _Iris.contract, event: "LiquidateBond", logs: logs, sub: sub}, nil
}

// WatchLiquidateBond is a free log subscription operation binding the contract event 0x5a83963bd687b518b2ed7540ac1a050347063b186b2c96db23ef4390293937d6.
//
// Solidity: event LiquidateBond(address indexed caller, address indexed pod, address indexed receiver, uint256 seized)
func (_Iris *IrisFilterer) WatchLiquidateBond(opts *bind.WatchOpts, sink chan<- *IrisLiquidateBond, caller []common.Address, pod []common.Address, receiver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "LiquidateBond", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisLiquidateBond)
				if err := _Iris.contract.UnpackLog(event, "LiquidateBond", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseLiquidateBond is a log parse operation binding the contract event 0x5a83963bd687b518b2ed7540ac1a050347063b186b2c96db23ef4390293937d6.
//
// Solidity: event LiquidateBond(address indexed caller, address indexed pod, address indexed receiver, uint256 seized)
func (_Iris *IrisFilterer) ParseLiquidateBond(log types.Log) (*IrisLiquidateBond, error) {
	event := new(IrisLiquidateBond)
	if err := _Iris.contract.UnpackLog(event, "LiquidateBond", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisRebaseIterator is returned from FilterRebase and is used to iterate over the raw logs and unpacked data for Rebase events raised by the Iris contract.
type IrisRebaseIterator struct {
	Event *IrisRebase // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisRebaseIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisRebase)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisRebase)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisRebaseIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisRebaseIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisRebase represents a Rebase event raised by the Iris contract.
type IrisRebase struct {
	Caller          common.Address
	Pod             common.Address
	NewCollateral   *big.Int
	NewDebt         *big.Int
	NewFixedLeg     *big.Int
	NewBond         *big.Int
	VenueCollateral *big.Int
	VenueDebt       *big.Int
	BadDebt         *big.Int
	Raw             types.Log // Blockchain specific contextual infos
}

// FilterRebase is a free log retrieval operation binding the contract event 0xa078e367f3f8290b3ba123ebab76ec81c449e1b227a44c07f87f7b0ad748b7a9.
//
// Solidity: event Rebase(address indexed caller, address indexed pod, uint256 newCollateral, uint256 newDebt, uint256 newFixedLeg, uint256 newBond, uint256 venueCollateral, uint256 venueDebt, uint256 badDebt)
func (_Iris *IrisFilterer) FilterRebase(opts *bind.FilterOpts, caller []common.Address, pod []common.Address) (*IrisRebaseIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Rebase", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return &IrisRebaseIterator{contract: _Iris.contract, event: "Rebase", logs: logs, sub: sub}, nil
}

// WatchRebase is a free log subscription operation binding the contract event 0xa078e367f3f8290b3ba123ebab76ec81c449e1b227a44c07f87f7b0ad748b7a9.
//
// Solidity: event Rebase(address indexed caller, address indexed pod, uint256 newCollateral, uint256 newDebt, uint256 newFixedLeg, uint256 newBond, uint256 venueCollateral, uint256 venueDebt, uint256 badDebt)
func (_Iris *IrisFilterer) WatchRebase(opts *bind.WatchOpts, sink chan<- *IrisRebase, caller []common.Address, pod []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Rebase", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisRebase)
				if err := _Iris.contract.UnpackLog(event, "Rebase", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseRebase is a log parse operation binding the contract event 0xa078e367f3f8290b3ba123ebab76ec81c449e1b227a44c07f87f7b0ad748b7a9.
//
// Solidity: event Rebase(address indexed caller, address indexed pod, uint256 newCollateral, uint256 newDebt, uint256 newFixedLeg, uint256 newBond, uint256 venueCollateral, uint256 venueDebt, uint256 badDebt)
func (_Iris *IrisFilterer) ParseRebase(log types.Log) (*IrisRebase, error) {
	event := new(IrisRebase)
	if err := _Iris.contract.UnpackLog(event, "Rebase", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisRefinanceIterator is returned from FilterRefinance and is used to iterate over the raw logs and unpacked data for Refinance events raised by the Iris contract.
type IrisRefinanceIterator struct {
	Event *IrisRefinance // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisRefinanceIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisRefinance)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisRefinance)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisRefinanceIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisRefinanceIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisRefinance represents a Refinance event raised by the Iris contract.
type IrisRefinance struct {
	Caller             common.Address
	Pod                common.Address
	Receiver           common.Address
	NewVenueId         *big.Int
	NewVenueAdapter    common.Address
	NewCollateralIndex *big.Int
	NewDebtIndex       *big.Int
	Data               []byte
	Raw                types.Log // Blockchain specific contextual infos
}

// FilterRefinance is a free log retrieval operation binding the contract event 0x6c36654de6394d59c655106dcb95e648337e0df0452bbceb528eb6233bab5253.
//
// Solidity: event Refinance(address indexed caller, address indexed pod, address indexed receiver, uint256 newVenueId, address newVenueAdapter, uint256 newCollateralIndex, uint256 newDebtIndex, bytes data)
func (_Iris *IrisFilterer) FilterRefinance(opts *bind.FilterOpts, caller []common.Address, pod []common.Address, receiver []common.Address) (*IrisRefinanceIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Refinance", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return &IrisRefinanceIterator{contract: _Iris.contract, event: "Refinance", logs: logs, sub: sub}, nil
}

// WatchRefinance is a free log subscription operation binding the contract event 0x6c36654de6394d59c655106dcb95e648337e0df0452bbceb528eb6233bab5253.
//
// Solidity: event Refinance(address indexed caller, address indexed pod, address indexed receiver, uint256 newVenueId, address newVenueAdapter, uint256 newCollateralIndex, uint256 newDebtIndex, bytes data)
func (_Iris *IrisFilterer) WatchRefinance(opts *bind.WatchOpts, sink chan<- *IrisRefinance, caller []common.Address, pod []common.Address, receiver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Refinance", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisRefinance)
				if err := _Iris.contract.UnpackLog(event, "Refinance", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseRefinance is a log parse operation binding the contract event 0x6c36654de6394d59c655106dcb95e648337e0df0452bbceb528eb6233bab5253.
//
// Solidity: event Refinance(address indexed caller, address indexed pod, address indexed receiver, uint256 newVenueId, address newVenueAdapter, uint256 newCollateralIndex, uint256 newDebtIndex, bytes data)
func (_Iris *IrisFilterer) ParseRefinance(log types.Log) (*IrisRefinance, error) {
	event := new(IrisRefinance)
	if err := _Iris.contract.UnpackLog(event, "Refinance", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisRepayIterator is returned from FilterRepay and is used to iterate over the raw logs and unpacked data for Repay events raised by the Iris contract.
type IrisRepayIterator struct {
	Event *IrisRepay // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisRepayIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisRepay)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisRepay)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisRepayIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisRepayIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisRepay represents a Repay event raised by the Iris contract.
type IrisRepay struct {
	Caller  common.Address
	Pod     common.Address
	Repaid  *big.Int
	BadBond *big.Int
	Raw     types.Log // Blockchain specific contextual infos
}

// FilterRepay is a free log retrieval operation binding the contract event 0xe4a1ae657f49cb1fb1c7d3a94ae6093565c4c8c0e03de488f79c377c3c3a24e0.
//
// Solidity: event Repay(address indexed caller, address indexed pod, uint256 repaid, uint256 badBond)
func (_Iris *IrisFilterer) FilterRepay(opts *bind.FilterOpts, caller []common.Address, pod []common.Address) (*IrisRepayIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Repay", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return &IrisRepayIterator{contract: _Iris.contract, event: "Repay", logs: logs, sub: sub}, nil
}

// WatchRepay is a free log subscription operation binding the contract event 0xe4a1ae657f49cb1fb1c7d3a94ae6093565c4c8c0e03de488f79c377c3c3a24e0.
//
// Solidity: event Repay(address indexed caller, address indexed pod, uint256 repaid, uint256 badBond)
func (_Iris *IrisFilterer) WatchRepay(opts *bind.WatchOpts, sink chan<- *IrisRepay, caller []common.Address, pod []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Repay", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisRepay)
				if err := _Iris.contract.UnpackLog(event, "Repay", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseRepay is a log parse operation binding the contract event 0xe4a1ae657f49cb1fb1c7d3a94ae6093565c4c8c0e03de488f79c377c3c3a24e0.
//
// Solidity: event Repay(address indexed caller, address indexed pod, uint256 repaid, uint256 badBond)
func (_Iris *IrisFilterer) ParseRepay(log types.Log) (*IrisRepay, error) {
	event := new(IrisRepay)
	if err := _Iris.contract.UnpackLog(event, "Repay", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetAuthorizationIterator is returned from FilterSetAuthorization and is used to iterate over the raw logs and unpacked data for SetAuthorization events raised by the Iris contract.
type IrisSetAuthorizationIterator struct {
	Event *IrisSetAuthorization // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetAuthorizationIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetAuthorization)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetAuthorization)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetAuthorizationIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetAuthorizationIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetAuthorization represents a SetAuthorization event raised by the Iris contract.
type IrisSetAuthorization struct {
	Caller       common.Address
	Authorizer   common.Address
	Authorized   common.Address
	IsAuthorized bool
	Raw          types.Log // Blockchain specific contextual infos
}

// FilterSetAuthorization is a free log retrieval operation binding the contract event 0xd5e969f01efe921d3f766bdebad25f0a05e3f237311f56482bf132d0326309c0.
//
// Solidity: event SetAuthorization(address indexed caller, address indexed authorizer, address indexed authorized, bool isAuthorized)
func (_Iris *IrisFilterer) FilterSetAuthorization(opts *bind.FilterOpts, caller []common.Address, authorizer []common.Address, authorized []common.Address) (*IrisSetAuthorizationIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var authorizerRule []interface{}
	for _, authorizerItem := range authorizer {
		authorizerRule = append(authorizerRule, authorizerItem)
	}
	var authorizedRule []interface{}
	for _, authorizedItem := range authorized {
		authorizedRule = append(authorizedRule, authorizedItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetAuthorization", callerRule, authorizerRule, authorizedRule)
	if err != nil {
		return nil, err
	}
	return &IrisSetAuthorizationIterator{contract: _Iris.contract, event: "SetAuthorization", logs: logs, sub: sub}, nil
}

// WatchSetAuthorization is a free log subscription operation binding the contract event 0xd5e969f01efe921d3f766bdebad25f0a05e3f237311f56482bf132d0326309c0.
//
// Solidity: event SetAuthorization(address indexed caller, address indexed authorizer, address indexed authorized, bool isAuthorized)
func (_Iris *IrisFilterer) WatchSetAuthorization(opts *bind.WatchOpts, sink chan<- *IrisSetAuthorization, caller []common.Address, authorizer []common.Address, authorized []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var authorizerRule []interface{}
	for _, authorizerItem := range authorizer {
		authorizerRule = append(authorizerRule, authorizerItem)
	}
	var authorizedRule []interface{}
	for _, authorizedItem := range authorized {
		authorizedRule = append(authorizedRule, authorizedItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetAuthorization", callerRule, authorizerRule, authorizedRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetAuthorization)
				if err := _Iris.contract.UnpackLog(event, "SetAuthorization", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetAuthorization is a log parse operation binding the contract event 0xd5e969f01efe921d3f766bdebad25f0a05e3f237311f56482bf132d0326309c0.
//
// Solidity: event SetAuthorization(address indexed caller, address indexed authorizer, address indexed authorized, bool isAuthorized)
func (_Iris *IrisFilterer) ParseSetAuthorization(log types.Log) (*IrisSetAuthorization, error) {
	event := new(IrisSetAuthorization)
	if err := _Iris.contract.UnpackLog(event, "SetAuthorization", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetFeeIterator is returned from FilterSetFee and is used to iterate over the raw logs and unpacked data for SetFee events raised by the Iris contract.
type IrisSetFeeIterator struct {
	Event *IrisSetFee // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetFeeIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetFee)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetFee)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetFeeIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetFeeIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetFee represents a SetFee event raised by the Iris contract.
type IrisSetFee struct {
	NewFee *big.Int
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterSetFee is a free log retrieval operation binding the contract event 0x00172ddfc5ae88d08b3de01a5a187667c37a5a53989e8c175055cb6c993792a7.
//
// Solidity: event SetFee(uint256 newFee)
func (_Iris *IrisFilterer) FilterSetFee(opts *bind.FilterOpts) (*IrisSetFeeIterator, error) {

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetFee")
	if err != nil {
		return nil, err
	}
	return &IrisSetFeeIterator{contract: _Iris.contract, event: "SetFee", logs: logs, sub: sub}, nil
}

// WatchSetFee is a free log subscription operation binding the contract event 0x00172ddfc5ae88d08b3de01a5a187667c37a5a53989e8c175055cb6c993792a7.
//
// Solidity: event SetFee(uint256 newFee)
func (_Iris *IrisFilterer) WatchSetFee(opts *bind.WatchOpts, sink chan<- *IrisSetFee) (event.Subscription, error) {

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetFee")
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetFee)
				if err := _Iris.contract.UnpackLog(event, "SetFee", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetFee is a log parse operation binding the contract event 0x00172ddfc5ae88d08b3de01a5a187667c37a5a53989e8c175055cb6c993792a7.
//
// Solidity: event SetFee(uint256 newFee)
func (_Iris *IrisFilterer) ParseSetFee(log types.Log) (*IrisSetFee, error) {
	event := new(IrisSetFee)
	if err := _Iris.contract.UnpackLog(event, "SetFee", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetFeeRecipientIterator is returned from FilterSetFeeRecipient and is used to iterate over the raw logs and unpacked data for SetFeeRecipient events raised by the Iris contract.
type IrisSetFeeRecipientIterator struct {
	Event *IrisSetFeeRecipient // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetFeeRecipientIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetFeeRecipient)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetFeeRecipient)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetFeeRecipientIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetFeeRecipientIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetFeeRecipient represents a SetFeeRecipient event raised by the Iris contract.
type IrisSetFeeRecipient struct {
	NewFeeRecipient common.Address
	Raw             types.Log // Blockchain specific contextual infos
}

// FilterSetFeeRecipient is a free log retrieval operation binding the contract event 0x2e979f80fe4d43055c584cf4a8467c55875ea36728fc37176c05acd784eb7a73.
//
// Solidity: event SetFeeRecipient(address indexed newFeeRecipient)
func (_Iris *IrisFilterer) FilterSetFeeRecipient(opts *bind.FilterOpts, newFeeRecipient []common.Address) (*IrisSetFeeRecipientIterator, error) {

	var newFeeRecipientRule []interface{}
	for _, newFeeRecipientItem := range newFeeRecipient {
		newFeeRecipientRule = append(newFeeRecipientRule, newFeeRecipientItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetFeeRecipient", newFeeRecipientRule)
	if err != nil {
		return nil, err
	}
	return &IrisSetFeeRecipientIterator{contract: _Iris.contract, event: "SetFeeRecipient", logs: logs, sub: sub}, nil
}

// WatchSetFeeRecipient is a free log subscription operation binding the contract event 0x2e979f80fe4d43055c584cf4a8467c55875ea36728fc37176c05acd784eb7a73.
//
// Solidity: event SetFeeRecipient(address indexed newFeeRecipient)
func (_Iris *IrisFilterer) WatchSetFeeRecipient(opts *bind.WatchOpts, sink chan<- *IrisSetFeeRecipient, newFeeRecipient []common.Address) (event.Subscription, error) {

	var newFeeRecipientRule []interface{}
	for _, newFeeRecipientItem := range newFeeRecipient {
		newFeeRecipientRule = append(newFeeRecipientRule, newFeeRecipientItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetFeeRecipient", newFeeRecipientRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetFeeRecipient)
				if err := _Iris.contract.UnpackLog(event, "SetFeeRecipient", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetFeeRecipient is a log parse operation binding the contract event 0x2e979f80fe4d43055c584cf4a8467c55875ea36728fc37176c05acd784eb7a73.
//
// Solidity: event SetFeeRecipient(address indexed newFeeRecipient)
func (_Iris *IrisFilterer) ParseSetFeeRecipient(log types.Log) (*IrisSetFeeRecipient, error) {
	event := new(IrisSetFeeRecipient)
	if err := _Iris.contract.UnpackLog(event, "SetFeeRecipient", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetNonceIterator is returned from FilterSetNonce and is used to iterate over the raw logs and unpacked data for SetNonce events raised by the Iris contract.
type IrisSetNonceIterator struct {
	Event *IrisSetNonce // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetNonceIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetNonce)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetNonce)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetNonceIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetNonceIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetNonce represents a SetNonce event raised by the Iris contract.
type IrisSetNonce struct {
	Caller     common.Address
	Authorizer common.Address
	Nonce      *big.Int
	Raw        types.Log // Blockchain specific contextual infos
}

// FilterSetNonce is a free log retrieval operation binding the contract event 0xa375b4394dcff5807b3e15d64c8cffe822570524ac3954a57e43d9f2cdb02899.
//
// Solidity: event SetNonce(address indexed caller, address indexed authorizer, uint256 nonce)
func (_Iris *IrisFilterer) FilterSetNonce(opts *bind.FilterOpts, caller []common.Address, authorizer []common.Address) (*IrisSetNonceIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var authorizerRule []interface{}
	for _, authorizerItem := range authorizer {
		authorizerRule = append(authorizerRule, authorizerItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetNonce", callerRule, authorizerRule)
	if err != nil {
		return nil, err
	}
	return &IrisSetNonceIterator{contract: _Iris.contract, event: "SetNonce", logs: logs, sub: sub}, nil
}

// WatchSetNonce is a free log subscription operation binding the contract event 0xa375b4394dcff5807b3e15d64c8cffe822570524ac3954a57e43d9f2cdb02899.
//
// Solidity: event SetNonce(address indexed caller, address indexed authorizer, uint256 nonce)
func (_Iris *IrisFilterer) WatchSetNonce(opts *bind.WatchOpts, sink chan<- *IrisSetNonce, caller []common.Address, authorizer []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var authorizerRule []interface{}
	for _, authorizerItem := range authorizer {
		authorizerRule = append(authorizerRule, authorizerItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetNonce", callerRule, authorizerRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetNonce)
				if err := _Iris.contract.UnpackLog(event, "SetNonce", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetNonce is a log parse operation binding the contract event 0xa375b4394dcff5807b3e15d64c8cffe822570524ac3954a57e43d9f2cdb02899.
//
// Solidity: event SetNonce(address indexed caller, address indexed authorizer, uint256 nonce)
func (_Iris *IrisFilterer) ParseSetNonce(log types.Log) (*IrisSetNonce, error) {
	event := new(IrisSetNonce)
	if err := _Iris.contract.UnpackLog(event, "SetNonce", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetOwnerIterator is returned from FilterSetOwner and is used to iterate over the raw logs and unpacked data for SetOwner events raised by the Iris contract.
type IrisSetOwnerIterator struct {
	Event *IrisSetOwner // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetOwnerIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetOwner)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetOwner)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetOwnerIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetOwnerIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetOwner represents a SetOwner event raised by the Iris contract.
type IrisSetOwner struct {
	NewOwner common.Address
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterSetOwner is a free log retrieval operation binding the contract event 0x167d3e9c1016ab80e58802ca9da10ce5c6a0f4debc46a2e7a2cd9e56899a4fb5.
//
// Solidity: event SetOwner(address indexed newOwner)
func (_Iris *IrisFilterer) FilterSetOwner(opts *bind.FilterOpts, newOwner []common.Address) (*IrisSetOwnerIterator, error) {

	var newOwnerRule []interface{}
	for _, newOwnerItem := range newOwner {
		newOwnerRule = append(newOwnerRule, newOwnerItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetOwner", newOwnerRule)
	if err != nil {
		return nil, err
	}
	return &IrisSetOwnerIterator{contract: _Iris.contract, event: "SetOwner", logs: logs, sub: sub}, nil
}

// WatchSetOwner is a free log subscription operation binding the contract event 0x167d3e9c1016ab80e58802ca9da10ce5c6a0f4debc46a2e7a2cd9e56899a4fb5.
//
// Solidity: event SetOwner(address indexed newOwner)
func (_Iris *IrisFilterer) WatchSetOwner(opts *bind.WatchOpts, sink chan<- *IrisSetOwner, newOwner []common.Address) (event.Subscription, error) {

	var newOwnerRule []interface{}
	for _, newOwnerItem := range newOwner {
		newOwnerRule = append(newOwnerRule, newOwnerItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetOwner", newOwnerRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetOwner)
				if err := _Iris.contract.UnpackLog(event, "SetOwner", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetOwner is a log parse operation binding the contract event 0x167d3e9c1016ab80e58802ca9da10ce5c6a0f4debc46a2e7a2cd9e56899a4fb5.
//
// Solidity: event SetOwner(address indexed newOwner)
func (_Iris *IrisFilterer) ParseSetOwner(log types.Log) (*IrisSetOwner, error) {
	event := new(IrisSetOwner)
	if err := _Iris.contract.UnpackLog(event, "SetOwner", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetQuoteNonceIterator is returned from FilterSetQuoteNonce and is used to iterate over the raw logs and unpacked data for SetQuoteNonce events raised by the Iris contract.
type IrisSetQuoteNonceIterator struct {
	Event *IrisSetQuoteNonce // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetQuoteNonceIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetQuoteNonce)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetQuoteNonce)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetQuoteNonceIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetQuoteNonceIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetQuoteNonce represents a SetQuoteNonce event raised by the Iris contract.
type IrisSetQuoteNonce struct {
	Caller common.Address
	Solver common.Address
	Nonce  *big.Int
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterSetQuoteNonce is a free log retrieval operation binding the contract event 0x031ef65e0f37631d7d67f6580b9962014021e5b85647baf5c637cfa239dc8363.
//
// Solidity: event SetQuoteNonce(address indexed caller, address indexed solver, uint256 nonce)
func (_Iris *IrisFilterer) FilterSetQuoteNonce(opts *bind.FilterOpts, caller []common.Address, solver []common.Address) (*IrisSetQuoteNonceIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var solverRule []interface{}
	for _, solverItem := range solver {
		solverRule = append(solverRule, solverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetQuoteNonce", callerRule, solverRule)
	if err != nil {
		return nil, err
	}
	return &IrisSetQuoteNonceIterator{contract: _Iris.contract, event: "SetQuoteNonce", logs: logs, sub: sub}, nil
}

// WatchSetQuoteNonce is a free log subscription operation binding the contract event 0x031ef65e0f37631d7d67f6580b9962014021e5b85647baf5c637cfa239dc8363.
//
// Solidity: event SetQuoteNonce(address indexed caller, address indexed solver, uint256 nonce)
func (_Iris *IrisFilterer) WatchSetQuoteNonce(opts *bind.WatchOpts, sink chan<- *IrisSetQuoteNonce, caller []common.Address, solver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var solverRule []interface{}
	for _, solverItem := range solver {
		solverRule = append(solverRule, solverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetQuoteNonce", callerRule, solverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetQuoteNonce)
				if err := _Iris.contract.UnpackLog(event, "SetQuoteNonce", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetQuoteNonce is a log parse operation binding the contract event 0x031ef65e0f37631d7d67f6580b9962014021e5b85647baf5c637cfa239dc8363.
//
// Solidity: event SetQuoteNonce(address indexed caller, address indexed solver, uint256 nonce)
func (_Iris *IrisFilterer) ParseSetQuoteNonce(log types.Log) (*IrisSetQuoteNonce, error) {
	event := new(IrisSetQuoteNonce)
	if err := _Iris.contract.UnpackLog(event, "SetQuoteNonce", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSetVenueAdapterIterator is returned from FilterSetVenueAdapter and is used to iterate over the raw logs and unpacked data for SetVenueAdapter events raised by the Iris contract.
type IrisSetVenueAdapterIterator struct {
	Event *IrisSetVenueAdapter // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSetVenueAdapterIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSetVenueAdapter)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSetVenueAdapter)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSetVenueAdapterIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSetVenueAdapterIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSetVenueAdapter represents a SetVenueAdapter event raised by the Iris contract.
type IrisSetVenueAdapter struct {
	VenueId *big.Int
	Adapter common.Address
	Raw     types.Log // Blockchain specific contextual infos
}

// FilterSetVenueAdapter is a free log retrieval operation binding the contract event 0x87bf7961ef3100b4e23c75fce23c1ae1a23294270c281701f61a30919081c357.
//
// Solidity: event SetVenueAdapter(uint256 indexed venueId, address indexed adapter)
func (_Iris *IrisFilterer) FilterSetVenueAdapter(opts *bind.FilterOpts, venueId []*big.Int, adapter []common.Address) (*IrisSetVenueAdapterIterator, error) {

	var venueIdRule []interface{}
	for _, venueIdItem := range venueId {
		venueIdRule = append(venueIdRule, venueIdItem)
	}
	var adapterRule []interface{}
	for _, adapterItem := range adapter {
		adapterRule = append(adapterRule, adapterItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SetVenueAdapter", venueIdRule, adapterRule)
	if err != nil {
		return nil, err
	}
	return &IrisSetVenueAdapterIterator{contract: _Iris.contract, event: "SetVenueAdapter", logs: logs, sub: sub}, nil
}

// WatchSetVenueAdapter is a free log subscription operation binding the contract event 0x87bf7961ef3100b4e23c75fce23c1ae1a23294270c281701f61a30919081c357.
//
// Solidity: event SetVenueAdapter(uint256 indexed venueId, address indexed adapter)
func (_Iris *IrisFilterer) WatchSetVenueAdapter(opts *bind.WatchOpts, sink chan<- *IrisSetVenueAdapter, venueId []*big.Int, adapter []common.Address) (event.Subscription, error) {

	var venueIdRule []interface{}
	for _, venueIdItem := range venueId {
		venueIdRule = append(venueIdRule, venueIdItem)
	}
	var adapterRule []interface{}
	for _, adapterItem := range adapter {
		adapterRule = append(adapterRule, adapterItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SetVenueAdapter", venueIdRule, adapterRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSetVenueAdapter)
				if err := _Iris.contract.UnpackLog(event, "SetVenueAdapter", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSetVenueAdapter is a log parse operation binding the contract event 0x87bf7961ef3100b4e23c75fce23c1ae1a23294270c281701f61a30919081c357.
//
// Solidity: event SetVenueAdapter(uint256 indexed venueId, address indexed adapter)
func (_Iris *IrisFilterer) ParseSetVenueAdapter(log types.Log) (*IrisSetVenueAdapter, error) {
	event := new(IrisSetVenueAdapter)
	if err := _Iris.contract.UnpackLog(event, "SetVenueAdapter", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSupplyBondIterator is returned from FilterSupplyBond and is used to iterate over the raw logs and unpacked data for SupplyBond events raised by the Iris contract.
type IrisSupplyBondIterator struct {
	Event *IrisSupplyBond // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSupplyBondIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSupplyBond)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSupplyBond)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSupplyBondIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSupplyBondIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSupplyBond represents a SupplyBond event raised by the Iris contract.
type IrisSupplyBond struct {
	Caller common.Address
	Pod    common.Address
	Amount *big.Int
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterSupplyBond is a free log retrieval operation binding the contract event 0xaf6dfb126179971f3aa814d798df6f5aae187b4e7c0106525d96909dd03fd96f.
//
// Solidity: event SupplyBond(address indexed caller, address indexed pod, uint256 amount)
func (_Iris *IrisFilterer) FilterSupplyBond(opts *bind.FilterOpts, caller []common.Address, pod []common.Address) (*IrisSupplyBondIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SupplyBond", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return &IrisSupplyBondIterator{contract: _Iris.contract, event: "SupplyBond", logs: logs, sub: sub}, nil
}

// WatchSupplyBond is a free log subscription operation binding the contract event 0xaf6dfb126179971f3aa814d798df6f5aae187b4e7c0106525d96909dd03fd96f.
//
// Solidity: event SupplyBond(address indexed caller, address indexed pod, uint256 amount)
func (_Iris *IrisFilterer) WatchSupplyBond(opts *bind.WatchOpts, sink chan<- *IrisSupplyBond, caller []common.Address, pod []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SupplyBond", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSupplyBond)
				if err := _Iris.contract.UnpackLog(event, "SupplyBond", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSupplyBond is a log parse operation binding the contract event 0xaf6dfb126179971f3aa814d798df6f5aae187b4e7c0106525d96909dd03fd96f.
//
// Solidity: event SupplyBond(address indexed caller, address indexed pod, uint256 amount)
func (_Iris *IrisFilterer) ParseSupplyBond(log types.Log) (*IrisSupplyBond, error) {
	event := new(IrisSupplyBond)
	if err := _Iris.contract.UnpackLog(event, "SupplyBond", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisSupplyCollateralIterator is returned from FilterSupplyCollateral and is used to iterate over the raw logs and unpacked data for SupplyCollateral events raised by the Iris contract.
type IrisSupplyCollateralIterator struct {
	Event *IrisSupplyCollateral // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisSupplyCollateralIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisSupplyCollateral)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisSupplyCollateral)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisSupplyCollateralIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisSupplyCollateralIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisSupplyCollateral represents a SupplyCollateral event raised by the Iris contract.
type IrisSupplyCollateral struct {
	Caller common.Address
	Pod    common.Address
	Amount *big.Int
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterSupplyCollateral is a free log retrieval operation binding the contract event 0xcfe29c0d43878d135a747227476edb81a1a255aea285b3aa301e9d5e616539fa.
//
// Solidity: event SupplyCollateral(address indexed caller, address indexed pod, uint256 amount)
func (_Iris *IrisFilterer) FilterSupplyCollateral(opts *bind.FilterOpts, caller []common.Address, pod []common.Address) (*IrisSupplyCollateralIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "SupplyCollateral", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return &IrisSupplyCollateralIterator{contract: _Iris.contract, event: "SupplyCollateral", logs: logs, sub: sub}, nil
}

// WatchSupplyCollateral is a free log subscription operation binding the contract event 0xcfe29c0d43878d135a747227476edb81a1a255aea285b3aa301e9d5e616539fa.
//
// Solidity: event SupplyCollateral(address indexed caller, address indexed pod, uint256 amount)
func (_Iris *IrisFilterer) WatchSupplyCollateral(opts *bind.WatchOpts, sink chan<- *IrisSupplyCollateral, caller []common.Address, pod []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "SupplyCollateral", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisSupplyCollateral)
				if err := _Iris.contract.UnpackLog(event, "SupplyCollateral", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseSupplyCollateral is a log parse operation binding the contract event 0xcfe29c0d43878d135a747227476edb81a1a255aea285b3aa301e9d5e616539fa.
//
// Solidity: event SupplyCollateral(address indexed caller, address indexed pod, uint256 amount)
func (_Iris *IrisFilterer) ParseSupplyCollateral(log types.Log) (*IrisSupplyCollateral, error) {
	event := new(IrisSupplyCollateral)
	if err := _Iris.contract.UnpackLog(event, "SupplyCollateral", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisTakeIterator is returned from FilterTake and is used to iterate over the raw logs and unpacked data for Take events raised by the Iris contract.
type IrisTakeIterator struct {
	Event *IrisTake // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisTakeIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisTake)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisTake)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisTakeIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisTakeIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisTake represents a Take event raised by the Iris contract.
type IrisTake struct {
	Caller          common.Address
	Pod             common.Address
	Quote           Quote
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	Raw             types.Log // Blockchain specific contextual infos
}

// FilterTake is a free log retrieval operation binding the contract event 0x4bd045d53dc900435731303923b7ec9a21990aeaddbc5207a4cc578b94e21a6e.
//
// Solidity: event Take(address indexed caller, address indexed pod, (address,address,address,address,address,address,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bytes) quote, uint256 collateralIndex, uint256 debtIndex)
func (_Iris *IrisFilterer) FilterTake(opts *bind.FilterOpts, caller []common.Address, pod []common.Address) (*IrisTakeIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "Take", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return &IrisTakeIterator{contract: _Iris.contract, event: "Take", logs: logs, sub: sub}, nil
}

// WatchTake is a free log subscription operation binding the contract event 0x4bd045d53dc900435731303923b7ec9a21990aeaddbc5207a4cc578b94e21a6e.
//
// Solidity: event Take(address indexed caller, address indexed pod, (address,address,address,address,address,address,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bytes) quote, uint256 collateralIndex, uint256 debtIndex)
func (_Iris *IrisFilterer) WatchTake(opts *bind.WatchOpts, sink chan<- *IrisTake, caller []common.Address, pod []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "Take", callerRule, podRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisTake)
				if err := _Iris.contract.UnpackLog(event, "Take", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseTake is a log parse operation binding the contract event 0x4bd045d53dc900435731303923b7ec9a21990aeaddbc5207a4cc578b94e21a6e.
//
// Solidity: event Take(address indexed caller, address indexed pod, (address,address,address,address,address,address,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,uint256,bytes) quote, uint256 collateralIndex, uint256 debtIndex)
func (_Iris *IrisFilterer) ParseTake(log types.Log) (*IrisTake, error) {
	event := new(IrisTake)
	if err := _Iris.contract.UnpackLog(event, "Take", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisWithdrawBondIterator is returned from FilterWithdrawBond and is used to iterate over the raw logs and unpacked data for WithdrawBond events raised by the Iris contract.
type IrisWithdrawBondIterator struct {
	Event *IrisWithdrawBond // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisWithdrawBondIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisWithdrawBond)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisWithdrawBond)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisWithdrawBondIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisWithdrawBondIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisWithdrawBond represents a WithdrawBond event raised by the Iris contract.
type IrisWithdrawBond struct {
	Caller   common.Address
	Pod      common.Address
	Receiver common.Address
	Amount   *big.Int
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterWithdrawBond is a free log retrieval operation binding the contract event 0x91fe22a84be41112be558580142cb1e24150973e8aaa0f0b65b64770b2516eab.
//
// Solidity: event WithdrawBond(address indexed caller, address indexed pod, address indexed receiver, uint256 amount)
func (_Iris *IrisFilterer) FilterWithdrawBond(opts *bind.FilterOpts, caller []common.Address, pod []common.Address, receiver []common.Address) (*IrisWithdrawBondIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "WithdrawBond", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return &IrisWithdrawBondIterator{contract: _Iris.contract, event: "WithdrawBond", logs: logs, sub: sub}, nil
}

// WatchWithdrawBond is a free log subscription operation binding the contract event 0x91fe22a84be41112be558580142cb1e24150973e8aaa0f0b65b64770b2516eab.
//
// Solidity: event WithdrawBond(address indexed caller, address indexed pod, address indexed receiver, uint256 amount)
func (_Iris *IrisFilterer) WatchWithdrawBond(opts *bind.WatchOpts, sink chan<- *IrisWithdrawBond, caller []common.Address, pod []common.Address, receiver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "WithdrawBond", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisWithdrawBond)
				if err := _Iris.contract.UnpackLog(event, "WithdrawBond", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseWithdrawBond is a log parse operation binding the contract event 0x91fe22a84be41112be558580142cb1e24150973e8aaa0f0b65b64770b2516eab.
//
// Solidity: event WithdrawBond(address indexed caller, address indexed pod, address indexed receiver, uint256 amount)
func (_Iris *IrisFilterer) ParseWithdrawBond(log types.Log) (*IrisWithdrawBond, error) {
	event := new(IrisWithdrawBond)
	if err := _Iris.contract.UnpackLog(event, "WithdrawBond", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// IrisWithdrawCollateralIterator is returned from FilterWithdrawCollateral and is used to iterate over the raw logs and unpacked data for WithdrawCollateral events raised by the Iris contract.
type IrisWithdrawCollateralIterator struct {
	Event *IrisWithdrawCollateral // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *IrisWithdrawCollateralIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(IrisWithdrawCollateral)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(IrisWithdrawCollateral)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *IrisWithdrawCollateralIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *IrisWithdrawCollateralIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// IrisWithdrawCollateral represents a WithdrawCollateral event raised by the Iris contract.
type IrisWithdrawCollateral struct {
	Caller   common.Address
	Pod      common.Address
	Receiver common.Address
	Amount   *big.Int
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterWithdrawCollateral is a free log retrieval operation binding the contract event 0xd6d480d5b3068db003533b170d67561494d72e3bf9fa40a266471351ebba9e16.
//
// Solidity: event WithdrawCollateral(address indexed caller, address indexed pod, address indexed receiver, uint256 amount)
func (_Iris *IrisFilterer) FilterWithdrawCollateral(opts *bind.FilterOpts, caller []common.Address, pod []common.Address, receiver []common.Address) (*IrisWithdrawCollateralIterator, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.FilterLogs(opts, "WithdrawCollateral", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return &IrisWithdrawCollateralIterator{contract: _Iris.contract, event: "WithdrawCollateral", logs: logs, sub: sub}, nil
}

// WatchWithdrawCollateral is a free log subscription operation binding the contract event 0xd6d480d5b3068db003533b170d67561494d72e3bf9fa40a266471351ebba9e16.
//
// Solidity: event WithdrawCollateral(address indexed caller, address indexed pod, address indexed receiver, uint256 amount)
func (_Iris *IrisFilterer) WatchWithdrawCollateral(opts *bind.WatchOpts, sink chan<- *IrisWithdrawCollateral, caller []common.Address, pod []common.Address, receiver []common.Address) (event.Subscription, error) {

	var callerRule []interface{}
	for _, callerItem := range caller {
		callerRule = append(callerRule, callerItem)
	}
	var podRule []interface{}
	for _, podItem := range pod {
		podRule = append(podRule, podItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}

	logs, sub, err := _Iris.contract.WatchLogs(opts, "WithdrawCollateral", callerRule, podRule, receiverRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(IrisWithdrawCollateral)
				if err := _Iris.contract.UnpackLog(event, "WithdrawCollateral", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParseWithdrawCollateral is a log parse operation binding the contract event 0xd6d480d5b3068db003533b170d67561494d72e3bf9fa40a266471351ebba9e16.
//
// Solidity: event WithdrawCollateral(address indexed caller, address indexed pod, address indexed receiver, uint256 amount)
func (_Iris *IrisFilterer) ParseWithdrawCollateral(log types.Log) (*IrisWithdrawCollateral, error) {
	event := new(IrisWithdrawCollateral)
	if err := _Iris.contract.UnpackLog(event, "WithdrawCollateral", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

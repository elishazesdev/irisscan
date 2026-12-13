// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package ledger provides an independent, multi-commodity double-entry
// bookkeeping engine.
//
// Design notes:
//
//   - Chart-agnostic: concrete AccountCodes live in business packages
//     (internal/balance/defi/...), the engine only ever sees AccountSpec.
//   - Denomination-agnostic: every amount is a *big.Int in the smallest unit
//     of its own Asset (wei, satoshi, USDC units, ...). No WAD or decimal
//     scaling is assumed anywhere, so errors carry big.Int.String().
//   - Multi-commodity: amounts are never converted between assets. For every
//     asset separately, Debit == Credit and Assets == Liabilities + Equity
//     must hold. Prices and NAV belong to a separate valuation module.
package ledger

import (
	"math/big"
)

// AccountType classifies an account for the accounting equation
// Assets = Liabilities + Equity and for the sign convention of a posting:
// a debit increases an asset and decreases a liability/equity account.
type AccountType string

const (
	TypeAsset     AccountType = "ASSET"
	TypeLiability AccountType = "LIABILITY"
	TypeEquity    AccountType = "EQUITY"
)

func (t AccountType) valid() bool {
	switch t {
	case TypeAsset, TypeLiability, TypeEquity:
		return true
	}
	return false
}

// AccountCode identifies an account inside one chart of accounts.
type AccountCode string

// Asset identifies the commodity an amount is denominated in
// (e.g. "WETH", "weETH", "USDC").
type Asset string

// AccountSpec is a chart-of-accounts entry supplied by a business package.
type AccountSpec struct {
	Code AccountCode
	Name string
	Type AccountType
	// AllowNegative permits the balance to drop below zero. It is required for
	// contra-equity accounts (expense/loss accounts such as borrow interest,
	// slippage, slashing) which are debited and therefore run negative, and for
	// conversion/trading accounts that hold a per-asset position.
	AllowNegative bool
}

// account is the runtime state of one account: a balance per asset.
//
// It is deliberately unexported: no Engine method returns it, and exposing it
// would hand out an unprotected map that bypasses the engine's locking and
// copying rules. Read state through Balance/Balances/TrialBalance instead.
type account struct {
	spec     AccountSpec
	balances map[Asset]*big.Int
}

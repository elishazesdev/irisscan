// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package valuation is the mark-to-market layer on top of the ledger.
//
// Boundary of responsibility:
//
//   - ledger stores only token quantities (to the last wei) and knows nothing
//     about prices, USD, WAD or NAV;
//   - valuation reads natural balances via engine.TrialBalance() (and
//     EntriesSince for cursors), applies prices at a specific moment
//     (blockTimestamp, fallback time.Now().UTC()) and reports NAV in a single
//     fixed numeraire at a single fixed precision (WAD 1e18);
//   - when a mark must be recorded, valuation builds correcting entries and
//     posts them back through the ledger's atomic PostBatch — it never mutates
//     the ledger behind its back.
//
// All *big.Int values crossing this package's API are copies.
package valuation

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"sync"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// ErrConfig reports a missing or inconsistent configuration.
var ErrConfig = errors.New("valuation: invalid configuration")

// Config wires a Valuation to a concrete chart and business semantics.
type Config struct {
	// Numeraire is the single base currency of all reported values,
	// e.g. "USD". Its cells in the ledger are WAD-scaled (see Pricer).
	Numeraire ledger.Asset

	// Source seeds deterministic idempotency keys of valuation entries,
	// e.g. "ethereum:vault".
	Source string

	// Scope lists the accounts whose current market value becomes the
	// booked mark (see Revalue). Typically the conversion/contra accounts
	// whose token legs are worth more or less than their recorded swap.
	Scope []ledger.AccountCode

	// MarkAsset is the asset-side account that carries the booked mark.
	// It must allow negative balances (write-downs) and is denominated in
	// the numeraire.
	MarkAsset ledger.AccountCode

	// MarkEquity is the equity-side account carrying the unrealized mark.
	// It must allow negative balances and is denominated in the numeraire.
	MarkEquity ledger.AccountCode

	// ConversionAccounts are reported separately as Report.Conversion —
	// their mixed-sign token legs (e.g. -100 WETH / +95 weETH of
	// 3060_Equity_Asset_Conversion) valued at market show the realized or
	// unrealized result of a swap, depeg or slashing.
	ConversionAccounts []ledger.AccountCode

	// Balances overrides where the trial balance is read from. It lets a
	// business layer (e.g. iris, whose legs do not accrue in the background)
	// hand the report time-adjusted balances without mutating the engine.
	// nil (the default) reads engine.TrialBalance().
	Balances func(ctx context.Context, ts time.Time) (ledger.TrialBalance, error)
}

// Valuation computes read-only marks and (optionally) books them.
//
// A Valuation is safe for concurrent Report calls; Revalue calls are
// serialized among themselves because they share the mark cursor.
type Valuation struct {
	engine *ledger.Engine
	pricer Pricer
	cfg    Config

	// mu guards the incremental mark cursor below.
	mu         sync.Mutex
	cursor     int // last journal id scanned for marks
	lastMarkID int // id of the currently active mark entry (0 = none)
}

// New builds a Valuation. Numeraire is mandatory; the posting configuration
// (Scope, MarkAsset, MarkEquity, Source) is validated lazily by Revalue, so
// read-only users do not have to invent accounts they do not need.
func New(engine *ledger.Engine, pricer Pricer, cfg Config) (*Valuation, error) {
	if engine == nil || pricer == nil {
		return nil, fmt.Errorf("%w: engine and pricer are required", ErrConfig)
	}
	if cfg.Numeraire == "" {
		return nil, fmt.Errorf("%w: numeraire is required", ErrConfig)
	}
	return &Valuation{engine: engine, pricer: pricer, cfg: cfg}, nil
}

// Position is one non-zero balance cell and its valuation.
type Position struct {
	Account ledger.AccountCode
	Type    ledger.AccountType
	Asset   ledger.Asset
	// Balance is the natural amount in the token's smallest unit (wei, ...).
	Balance *big.Int
	// Price is the WAD price of one whole token in the numeraire.
	Price *big.Int
	// Value is Balance * Price / 10^Decimals, WAD numeraire.
	Value *big.Int
	// Memo marks the valuation accounts (MarkAsset/MarkEquity): they carry
	// the booked mark and are excluded from Assets/Equity totals so that the
	// mark does not double-count the very positions it revalues.
	Memo bool
}

// Report is a point-in-time valuation snapshot.
//
// Balances are token quantities, values are WAD numeraire. The positions are
// sorted by (Account, Asset), so two reports for the same state and the same
// ts are byte-for-byte identical.
type Report struct {
	Ts          time.Time
	Numeraire   ledger.Asset
	Positions   []Position
	Assets      *big.Int // WAD numeraire, without the valuation memo accounts
	Liabilities *big.Int
	Equity      *big.Int
	// NAV = Assets - Liabilities.
	NAV *big.Int
	// Residual = NAV - Equity. The ledger equation holds per asset and
	// valuation is linear per asset, so this must be zero up to per-cell
	// rounding dust; anything larger means the invariant was broken outside
	// the engine. Revaluation/conversion results are NOT hidden here: they
	// are visible inside Equity (contra accounts) and in Conversion/Booked.
	Residual *big.Int
	// Conversion is the market value of Config.ConversionAccounts — the
	// mixed-sign legs of e.g. 3060_Equity_Asset_Conversion.
	Conversion *big.Int
	// Booked is what the ledger currently has marked on MarkAsset — compare
	// it with the market value of Scope to see whether a mark is stale.
	Booked *big.Int
}

// Position returns one valued cell.
func (r Report) Position(acc ledger.AccountCode, asset ledger.Asset) (Position, bool) {
	for _, p := range r.Positions {
		if p.Account == acc && p.Asset == asset {
			return p, true
		}
	}
	return Position{}, false
}

// ValueOf sums the market value of all cells of the given accounts.
func (r Report) ValueOf(codes ...ledger.AccountCode) *big.Int {
	if len(codes) == 0 {
		return new(big.Int)
	}
	want := make(map[ledger.AccountCode]struct{}, len(codes))
	for _, code := range codes {
		want[code] = struct{}{}
	}
	sum := new(big.Int)
	for _, p := range r.Positions {
		if _, ok := want[p.Account]; ok {
			sum.Add(sum, p.Value)
		}
	}
	return sum
}

// Report values the whole trial balance at ts (block timestamp; zero falls
// back to time.Now().UTC() and is normalized to UTC).
//
// It is pure with respect to the engine: it reads one consistent snapshot,
// prices it and returns. A pricer failure returns an error without touching
// anything — there is nothing to roll back.
func (v *Valuation) Report(ctx context.Context, ts time.Time) (Report, error) {
	ts = normalizeTs(ts)
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}

	types := make(map[ledger.AccountCode]ledger.AccountType)
	for _, spec := range v.engine.Accounts() {
		types[spec.Code] = spec.Type
	}

	rep := Report{
		Ts:          ts,
		Numeraire:   v.cfg.Numeraire,
		Positions:   make([]Position, 0),
		Assets:      new(big.Int),
		Liabilities: new(big.Int),
		Equity:      new(big.Int),
		Conversion:  new(big.Int),
		Booked:      new(big.Int),
	}

	cache := make(map[ledger.Asset]pricePoint)
	trial, err := v.trialBalance(ctx, ts)
	if err != nil {
		return Report{}, err
	}
	for _, code := range sortedCodes(trial) {
		cells := trial[code]
		for _, asset := range sortedCellAssets(cells) {
			balance := cells[asset]
			pp, err := v.pricePoint(ctx, asset, ts, cache)
			if err != nil {
				return Report{}, err
			}
			value := new(big.Int).Mul(balance, pp.price)
			value.Div(value, pp.unit)

			memo := code == v.cfg.MarkAsset || code == v.cfg.MarkEquity
			rep.Positions = append(rep.Positions, Position{
				Account: code,
				Type:    types[code],
				Asset:   asset,
				Balance: new(big.Int).Set(balance),
				Price:   new(big.Int).Set(pp.price),
				Value:   value,
				Memo:    memo,
			})

			if hasCode(v.cfg.ConversionAccounts, code) {
				rep.Conversion.Add(rep.Conversion, value)
			}
			if code == v.cfg.MarkAsset {
				rep.Booked.Add(rep.Booked, value)
			}
			if memo {
				continue
			}
			switch types[code] {
			case ledger.TypeAsset:
				rep.Assets.Add(rep.Assets, value)
			case ledger.TypeLiability:
				rep.Liabilities.Add(rep.Liabilities, value)
			case ledger.TypeEquity:
				rep.Equity.Add(rep.Equity, value)
			}
		}
	}

	rep.NAV = new(big.Int).Sub(rep.Assets, rep.Liabilities)
	rep.Residual = new(big.Int).Sub(rep.NAV, rep.Equity)
	return rep, nil
}

// pricePoint is a resolved price plus the decimal scale of the token.
type pricePoint struct {
	price *big.Int // WAD, 1 whole token -> numeraire
	unit  *big.Int // 10^decimals
}

func (v *Valuation) pricePoint(ctx context.Context, asset ledger.Asset, ts time.Time, cache map[ledger.Asset]pricePoint) (pricePoint, error) {
	if pp, ok := cache[asset]; ok {
		return pp, nil
	}

	price, err := v.pricer.Price(ctx, asset, ts)
	if err != nil {
		return pricePoint{}, fmt.Errorf("%w: price of %s at %s: %w",
			ErrNoPrice, asset, ts.UTC().Format(time.RFC3339), err)
	}
	decimals, err := v.pricer.Decimals(asset)
	if err != nil {
		return pricePoint{}, fmt.Errorf("%w: decimals of %s: %w", ErrNoPrice, asset, err)
	}
	if price == nil || price.Sign() < 0 {
		return pricePoint{}, fmt.Errorf("%w: %s has a nil or negative price", ErrNoPrice, asset)
	}
	if decimals < 0 || decimals > 36 {
		return pricePoint{}, fmt.Errorf("%w: %s has implausible decimals %d", ErrNoPrice, asset, decimals)
	}

	pp := pricePoint{
		price: new(big.Int).Set(price),
		unit:  new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil),
	}
	cache[asset] = pp
	return pp, nil
}

// trialBalance resolves the balance source: the configured overlay or the
// engine's own trial balance.
func (v *Valuation) trialBalance(ctx context.Context, ts time.Time) (ledger.TrialBalance, error) {
	if v.cfg.Balances == nil {
		return v.engine.TrialBalance(), nil
	}
	trial, err := v.cfg.Balances(ctx, ts)
	if err != nil {
		return nil, err
	}
	if trial == nil {
		return nil, fmt.Errorf("%w: Balances returned no trial balance", ErrConfig)
	}
	return trial, nil
}

// normalizeTs applies the single timestamp rule of the whole system:
// block timestamp when given, time.Now().UTC() as fallback, UTC always.
func normalizeTs(ts time.Time) time.Time {
	if ts.IsZero() {
		return time.Now().UTC()
	}
	return ts.UTC()
}

func hasCode(codes []ledger.AccountCode, code ledger.AccountCode) bool {
	for _, c := range codes {
		if c == code {
			return true
		}
	}
	return false
}

// sortedCodes/sortedCellAssets fix the iteration order so that a report for
// the same state is always byte-for-byte identical.
func sortedCodes(trial ledger.TrialBalance) []ledger.AccountCode {
	out := make([]ledger.AccountCode, 0, len(trial))
	for code := range trial {
		out = append(out, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedCellAssets(cells map[ledger.Asset]*big.Int) []ledger.Asset {
	out := make([]ledger.Asset, 0, len(cells))
	for asset := range cells {
		out = append(out, asset)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

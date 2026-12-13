package valuation

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
	"github.com/elishazesdev/irisscan/internal/calc"
)

// ErrNoPrice reports that an asset could not be priced at the requested
// moment. Errors from the underlying oracle are wrapped with %w as well, so
// callers can match both this sentinel and the oracle's own error.
var ErrNoPrice = errors.New("valuation: no price")

// Pricer prices assets in the numeraire at a given point in time.
//
// It is the only way the valuation module learns about the outside world:
// it never calls time.Now() on its own, it always asks for a price at the
// block timestamp it was given (the fallback to now happens before the
// pricer is consulted, see normalizeTs).
//
// Contract:
//
//   - Price returns the WAD-scaled (1e18, see calc.WAD) price of ONE WHOLE
//     token of asset denominated in the numeraire. The pricer is responsible
//     for the token's decimals (USDC has 6, WBTC 8, WETH 18): valuation
//     divides by 10^Decimals(asset) itself, so tokens of different
//     denominations never mix inside the math.
//   - Decimals returns the token's decimals (its smallest unit), e.g. 18 for
//     WETH, 6 for USDC.
//   - The numeraire itself must be priced as Price == calc.WAD and
//     Decimals == 18, i.e. numeraire amounts in the ledger are WAD-scaled.
//   - Price must be deterministic for a given (asset, ts): a re-run of the
//     same block must produce byte-for-byte the same report.
type Pricer interface {
	Price(ctx context.Context, asset ledger.Asset, ts time.Time) (*big.Int, error)
	Decimals(asset ledger.Asset) (int, error)
}

// WadPrice converts a whole-token price (e.g. 2000 numeraire per unit) into
// the WAD scale required by Pricer.
func WadPrice(whole int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(whole), calc.WAD)
}

// Price is one entry of a StaticPricer table.
type Price struct {
	// Value is the WAD price of one whole token in the numeraire.
	Value *big.Int
	// Decimals is the number of decimals of the token.
	Decimals int
}

// StaticPricer serves fixed prices and ignores ts entirely.
//
// It is meant for tests, dry runs and backfills over an already prepared
// price table. Production pricing against historical blocks needs an oracle
// implementation that actually varies with ts.
type StaticPricer struct {
	Prices map[ledger.Asset]Price
}

// Price implements Pricer.
func (p StaticPricer) Price(ctx context.Context, asset ledger.Asset, ts time.Time) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	price, ok := p.Prices[asset]
	if !ok || price.Value == nil {
		return nil, fmt.Errorf("%w: %s at %s", ErrNoPrice, asset, ts.UTC().Format(time.RFC3339))
	}
	return new(big.Int).Set(price.Value), nil
}

// Decimals implements Pricer.
func (p StaticPricer) Decimals(asset ledger.Asset) (int, error) {
	price, ok := p.Prices[asset]
	if !ok {
		return 0, fmt.Errorf("%w: decimals for %s", ErrNoPrice, asset)
	}
	return price.Decimals, nil
}

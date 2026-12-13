package iris

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// IndicesProvider supplies venue indices for a moment — the equivalent of
// IVenueAdapter.indices() at block.timestamp, implemented by an adapter/oracle
// feed in the application layer.
type IndicesProvider interface {
	Indices(ctx context.Context, pod string, loan Loan, pos Position, ts time.Time) (collateralIndex, debtIndex *big.Int, err error)
}

// BalancesAt returns the engine's trial balance with every pod's legs
// virtually accrued to ts.
//
// In storage the legs (fixedLeg/floatingLeg/surplus) are NOT updated in the
// background: they only move when an on-chain action calls _accrueLegs. For a
// fair valuation at an arbitrary blockTimestamp the module therefore replays
// _accrueLegsView over the saved Position(lastUpdate) and overlays the deltas
// onto the aggregate cells — the engine itself is never mutated.
//
// With includeResidual the fixed leg also carries the residual interest
// through maturity (the _settleLegs part), which is what an early-close
// valuation needs.
func (p *Processor) BalancesAt(ctx context.Context, ts time.Time, idx IndicesProvider, includeResidual bool) (ledger.TrialBalance, error) {
	if idx == nil {
		return nil, fmt.Errorf("%w: indices provider is required", ErrConfig)
	}
	ts = normalizeTS(ts)
	if ts.Unix() < 0 || ts.Unix() > 0xffffffff {
		return nil, fmt.Errorf("%w: valuation timestamp out of uint32 range: %s", ErrConfig, ts)
	}
	now := uint32(ts.Unix())

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()

	trial := p.engine.TrialBalance()
	for _, pod := range p.store.sortedPods() {
		loan, pos, ok := p.store.Pod(pod)
		if !ok || pos.LastUpdate == 0 || now <= pos.LastUpdate {
			continue // nothing accrued since the last sync
		}
		collateralIndex, debtIndex, err := idx.Indices(ctx, pod, loan, *pos, ts)
		if err != nil {
			return nil, fmt.Errorf("iris: venue indices for %s at %s: %w", pod, ts, err)
		}
		legs, err := AccrueLegsView(loan, *pos, now, collateralIndex, debtIndex)
		if err != nil {
			return nil, fmt.Errorf("iris: virtual accrual for %s: %w", pod, err)
		}
		fixed := copyInt(legs.FixedLeg)
		if includeResidual {
			settlement, err := SettleLegs(loan, *pos, now)
			if err != nil {
				return nil, fmt.Errorf("iris: residual for %s: %w", pod, err)
			}
			fixed.Add(fixed, settlement.Residual)
		}

		debtToken := ledger.Asset(normalize(loan.DebtToken))
		collToken := ledger.Asset(normalize(loan.CollateralToken))
		// The overlay mirrors exactly what an Accrue posting would book.
		bump(trial, AccFixedLegReceivable, debtToken, fixed)
		bump(trial, AccFixedLegPayable, debtToken, fixed)
		// A debit DECREASES an equity balance: the venue interest accrual
		// lowers equity, so the cell must move down, not up.
		bump(trial, AccVenueInterest, debtToken, new(big.Int).Neg(legs.FloatingLeg))
		bump(trial, AccFloatingLeg, debtToken, legs.FloatingLeg)
		bump(trial, AccSurplusAtVenue, collToken, legs.Surplus)
		bump(trial, AccDueToSolvers, collToken, legs.Surplus)
	}
	return trial, nil
}

// BalancesFunc adapts BalancesAt to valuation.Config.Balances.
func (p *Processor) BalancesFunc(idx IndicesProvider, includeResidual bool) func(context.Context, time.Time) (ledger.TrialBalance, error) {
	return func(ctx context.Context, ts time.Time) (ledger.TrialBalance, error) {
		return p.BalancesAt(ctx, ts, idx, includeResidual)
	}
}

// bump adds a delta to one trial-balance cell (the cells are already copies
// owned by the caller).
func bump(trial ledger.TrialBalance, acc ledger.AccountCode, token ledger.Asset, delta *big.Int) {
	if delta == nil || delta.Sign() == 0 {
		return
	}
	cells := trial[acc]
	if cells == nil {
		cells = make(map[ledger.Asset]*big.Int)
		trial[acc] = cells
	}
	cur := cells[token]
	if cur == nil {
		cur = new(big.Int)
		cells[token] = cur
	}
	cur.Add(cur, delta)
}

// normalizeTS applies the system-wide rule: block timestamp when given,
// time.Now().UTC() as fallback, UTC always.
func normalizeTS(ts time.Time) time.Time {
	if ts.IsZero() {
		return time.Now().UTC()
	}
	return ts.UTC()
}

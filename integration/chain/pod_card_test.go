//go:build integration

package integration_chain

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/integration"
	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

func TestPodCardWithBalance(t *testing.T) {
	r := require.New(t)

	want := integration.ChainTakePods(t)
	r.GreaterOrEqualf(len(want), 2,
		"fixture range %d..%d has too few Take events to be meaningful",
		integration.GetEnvChain(t).Cfg.Network.StartBlock, integration.GetEnvChain(t).Cfg.Indexer.EndBlock)

	card := setupCard(t)

	r.Equal(int64(len(want)), integration.CountPods(t), "count pods mismatch")
	r.Equal(len(want), len(card.pods), "pods from events != Take events on chain")
	for pod := range want {
		r.Contains(card.pods, pod, "pod %s has no snapshot", pod)
	}

	// --- 1. what the card shows: state, postings, metrics ------------------
	t.Run("pod card", func(t *testing.T) {
		for _, pod := range sortedPods(card.pods) {
			pod := pod
			t.Run(pod, func(t *testing.T) {
				r := require.New(t)

				// State: the replayed position the card renders from.
				loan, pos, ok := card.store.Pod(pod)
				r.True(ok, "replay produced no state for %s", pod)

				// Postings: every entry bound to one of the pod's events.
				entries, takeEntries := 0, 0
				for _, row := range rowsOfPod(card.events, pod) {
					ids := card.store.EntryIDs(iris.EventKey{
						BlockNumber: uint64(row.BlockNumber),
						LogIndex:    uint(row.LogIndex),
					})
					if row.Kind == "Take" {
						takeEntries = len(ids)
					}
					for _, id := range ids {
						entry, found := card.engine.EntryByID(id)
						r.True(found, "entry %d of %s @%d/%d is not in the journal",
							id, row.Kind, row.BlockNumber, row.LogIndex)
						r.NoError(entryBalanced(entry), "entry %d (%s) is not balanced", id, entry.IdempotencyKey)
						r.Contains(entry.IdempotencyKey,
							fmt.Sprintf("%d:iris:%s:%d:", integration.GetEnvChain(t).ChainID(), hex0x(row.TxHash), row.LogIndex),
							"entry %d is not keyed to its log", id)
						entries++
					}
				}
				r.NotZero(entries, "pod %s produced no postings at all", pod)
				// A Take always posts collateral/debt/bond (all non-zero by the
				// contract's take() preconditions).
				r.GreaterOrEqual(takeEntries, 3, "Take of %s must post 3 entries", pod)

				// Metrics the card renders next to the postings.
				settlement, err := iris.SettleLegs(loan, *pos, pos.LastUpdate)
				r.NoError(err, "SettleLegs")
				r.Equal(0, settlement.Net.Cmp(zeroFloor(settlement.FixedLeg, pos.FloatingLeg)),
					"net must be zeroFloorSub(settled fixed, floating)")
				r.Equal(zeroFloor(settlement.Net, settlement.PerformanceFee).String(),
					settlement.ClaimSolverDebt.String(),
					"solver share + performance fee must split the net exactly")
				r.Equal(zeroFloor(pos.Surplus, settlement.SurplusFee).String(),
					settlement.ClaimSolverCollat.String(),
					"solver share + surplus fee must split the surplus exactly")
				if pos.LastUpdate < loan.Maturity && pos.Debt.Sign() != 0 {
					r.Positive(settlement.Residual.Sign(),
						"residual to maturity must be charged while the loan is open")
				}

				healthy, err := iris.IsHealthyBond(loan, *pos)
				r.NoError(err, "IsHealthyBond")
				if pos.BondRequirement.Sign() == 0 {
					r.True(healthy, "no bond obligation means the bond is not at risk")
				}
			})
		}
	})

	// --- 2. the tie-in: replayed state == stored snapshot ------------------
	t.Run("snapshot converges with replay", func(t *testing.T) {
		for _, pod := range sortedPods(card.pods) {
			pod := pod
			t.Run(pod, func(t *testing.T) {
				r := require.New(t)

				snap := card.pods[pod]
				loan, pos, ok := card.store.Pod(pod)
				r.True(ok, "replay produced no state for %s", pod)

				diffs := diffSnapshot(snap, loan, pos)
				r.Empty(diffs, "snapshot != replay for %s:\n  %s\n"+
					"  the replay follows Iris.sol to the wei; a mismatch here means the "+
					"reducer's event -> field mapping (reducer.go overlayDynamic/deltaEvents) "+
					"disagrees with the contract",
					pod, strings.Join(diffs, "\n  "))

				if snap.BondRequirement == "0" && pos.BondRequirement.Sign() > 0 {
					t.Logf("bondRequirement: snapshot=%s (no event carries it) replay=%s (Blm call)",
						snap.BondRequirement, pos.BondRequirement)
				}
			})
		}
	})

	// --- 3. the ledger agrees with the per-pod store -----------------------
	t.Run("ledger converges with aggregates", func(t *testing.T) {
		r := require.New(t)

		r.NoError(card.engine.VerifyAccountingEquation(), "assets != liabilities + equity")

		agg := card.store.Aggregates()
		trial := card.engine.TrialBalance()
		for _, c := range []struct {
			label string
			acc   ledger.AccountCode
			sum   map[ledger.Asset]*big.Int
		}{
			{"collateral", iris.AccCollateralAtVenue, agg.Collateral},
			{"surplus", iris.AccSurplusAtVenue, agg.Surplus},
			{"fixedLeg (receivable)", iris.AccFixedLegReceivable, agg.FixedLeg},
			{"fixedLeg (payable)", iris.AccFixedLegPayable, agg.FixedLeg},
			{"bond", iris.AccBondPool, agg.Bond},
			{"debt", iris.AccVenueDebt, agg.Debt},
			{"floatingLeg", iris.AccFloatingLeg, agg.FloatingLeg},
			{"claimable", iris.AccClaimablePool, agg.Claimable},
		} {
			for asset, sum := range c.sum {
				r.Equalf(sum.String(), cellString(trial, c.acc, asset),
					"Σ pods (%s) != ledger %s for %s", c.label, c.acc, asset)
			}
		}
		// The claimable pool is exercised: the fixture settles loans.
		r.NotEmpty(agg.Claimable, "no claimable was booked — the close postings would be incomplete")
	})

	// --- 4. the balance the card opens with --------------------------------
	t.Run("balance at", func(t *testing.T) {
		runBalancesAt(t, card)
	})
}

func TestPodCardReplayIsIdempotent(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	card := setupCard(t)

	journalBefore := card.engine.LastEntryID()
	trialBefore := card.engine.TrialBalance()
	r.Positive(journalBefore, "the fixture must produce entries")

	for i := range card.txs {
		err := card.proc.ProcessTx(ctx, card.txs[i])
		r.ErrorIsf(err, iris.ErrDuplicateTx, "redelivery of tx #%d (%s) must be rejected", i, card.txs[i].TxHash)
	}
	r.Equal(journalBefore, card.engine.LastEntryID(), "a rejected redelivery must not extend the journal")
	r.True(sameTrial(trialBefore, card.engine.TrialBalance()), "a rejected redelivery must not move balances")

	// Incremental refresh: nothing new since the last id, everything from 0.
	r.Empty(card.engine.EntriesSince(journalBefore), "no entries appeared since the last id")
	all := card.engine.EntriesSince(0)
	r.Len(all, journalBefore, "EntriesSince(0) must return the whole journal")
	for i, entry := range all {
		r.Equal(i+1, entry.ID, "journal must be read in posting order")
	}
}

func TestPodCardReorgAndReplay(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	card := setupCard(t)

	// The reorg point: the block of the first Repay — that transaction carries
	// Accrue + Claimable + Repay + Escape, i.e. the richest undo case.
	var fromBlock uint64
	for _, row := range card.events {
		if row.Kind == "Repay" {
			fromBlock = uint64(row.BlockNumber)
			break
		}
	}
	r.NotZero(fromBlock, "the fixture range must contain a Repay event")

	var prefix, suffix []iris.Tx
	for i := range card.txs {
		if card.txs[i].BlockNumber < fromBlock {
			prefix = append(prefix, card.txs[i])
		} else {
			suffix = append(suffix, card.txs[i])
		}
	}
	r.NotEmpty(prefix, "no transactions before the reorg point")
	r.NotEmpty(suffix, "no transactions at/after the reorg point")

	// Ground truth for the state after the rollback: replay only the prefix.
	prefixProc, prefixEngine, _ := newLedger(t)
	replayTxs(t, prefixProc, prefix)
	wantAfterReorg := prefixEngine.TrialBalance()
	wantAfterReplay := card.engine.TrialBalance()

	// A pod whose Take sits at/after the reorg point must disappear from the
	// store: its undo record says it did not exist before the rolled-back block.
	var orphan string
	for _, pod := range sortedPods(card.pods) {
		rows := rowsOfPod(card.events, pod)
		if len(rows) > 0 && uint64(rows[0].BlockNumber) >= fromBlock {
			orphan = pod
			break
		}
	}
	r.NotEmpty(orphan, "expected a pod whose events start at/after the reorg point")

	reversed, err := card.proc.Reorg(ctx, fromBlock, time.Now(), "test reorg")
	r.NoError(err)
	r.Positive(reversed, "no entries were reversed")

	r.True(sameTrial(wantAfterReorg, card.engine.TrialBalance()),
		"after the reorg the ledger must equal the state before block %d:\n  got  %s\n  want %s",
		fromBlock, trialString(card.engine.TrialBalance()), trialString(wantAfterReorg))
	_, _, stillThere := card.store.Pod(orphan)
	r.False(stillThere, "pod %s must be rolled back with its block", orphan)

	// Replay the canonical chain: the reversed keys are free again.
	replayTxs(t, card.proc, suffix)
	r.True(sameTrial(wantAfterReplay, card.engine.TrialBalance()),
		"replaying the canonical transactions must restore the balances exactly:\n  got  %s\n  want %s",
		trialString(card.engine.TrialBalance()), trialString(wantAfterReplay))
	_, _, restored := card.store.Pod(orphan)
	r.True(restored, "pod %s must be recreated by the replay", orphan)
	r.NoError(card.engine.VerifyAccountingEquation())
}

func runBalancesAt(t *testing.T, card *cardReplay) {
	r := require.New(t)
	ctx := t.Context()

	frozen := &frozenIndices{store: card.store}
	engineTrial := card.engine.TrialBalance()

	// 1. Nothing has accrued before the earliest sync point: the card's
	//    balance is then exactly the posted one and the provider is not even
	//    consulted.
	var minLastUpdate, maxLastUpdate uint32 = 0xffffffff, 0
	for _, pod := range sortedPods(card.pods) {
		_, pos, ok := card.store.Pod(pod)
		r.True(ok, "no state for %s", pod)
		if pos.LastUpdate == 0 {
			continue
		}
		if pos.LastUpdate < minLastUpdate {
			minLastUpdate = pos.LastUpdate
		}
		if pos.LastUpdate > maxLastUpdate {
			maxLastUpdate = pos.LastUpdate
		}
	}
	r.NotZero(maxLastUpdate, "no pod has a lastUpdate")

	atSync, err := card.proc.BalancesAt(ctx, time.Unix(int64(minLastUpdate), 0), frozen, false)
	r.NoError(err, "BalancesAt(lastUpdate)")
	r.Zero(frozen.calls, "no pod had accrued before the earliest lastUpdate")
	r.True(sameTrial(atSync, engineTrial), "at the sync point the card balance must equal the ledger:\n  got  %s\n  want %s",
		trialString(atSync), trialString(engineTrial))

	// 2. A week after the last event: the legs accrue virtually, the engine
	//    stays untouched and the overlaid balance is still a balanced ledger.
	future := time.Unix(int64(maxLastUpdate)+7*24*3600, 0)
	atFuture, err := card.proc.BalancesAt(ctx, future, frozen, false)
	r.NoError(err, "BalancesAt(+7d)")
	r.Positive(frozen.calls, "the indices provider must be consulted for every synced pod")
	r.True(sameTrial(engineTrial, card.engine.TrialBalance()),
		"BalancesAt must not mutate the engine:\n  got  %s\n  want %s",
		trialString(card.engine.TrialBalance()), trialString(engineTrial))
	r.NoError(equationBroken(atFuture), "the valuation overlay must stay balanced")
	r.False(sameTrial(atFuture, engineTrial), "a week of accrual must move the valuation")
	// The fixed-leg mirror (1300/2400) survives the overlay.
	for _, token := range sortedAssets(atFuture[iris.AccFixedLegReceivable]) {
		r.Equal(cellString(atFuture, iris.AccFixedLegReceivable, token),
			cellString(atFuture, iris.AccFixedLegPayable, token),
			"fixed leg mirror broken for %s", token)
	}

	// 3. includeResidual adds the interest due through maturity — the cost of
	//    closing the loan early.
	atResidual, err := card.proc.BalancesAt(ctx, future, frozen, true)
	r.NoError(err, "BalancesAt(+7d, residual)")
	r.True(residualCovers(atResidual, atFuture, iris.AccFixedLegReceivable),
		"the residual valuation must not be below the plain one")

	// 4. Same inputs, same output: the card is a pure function of the store.
	again, err := card.proc.BalancesAt(ctx, future, frozen, false)
	r.NoError(err)
	r.True(sameTrial(atFuture, again), "BalancesAt must be deterministic")
}

func diffSnapshot(snap models.PodUpsert, loan iris.Loan, pos *iris.Position) []string {
	var diffs []string
	chk := func(field, want, got string) {
		if want != got {
			diffs = append(diffs, fmt.Sprintf("%-16s snapshot=%-26s replay=%s", field, want, got))
		}
	}

	// Statics (the immutable part of the card).
	chk("borrower", snap.Borrower, loan.Borrower)
	chk("solver", snap.Solver, loan.Solver)
	chk("collateralToken", snap.CollateralToken, loan.CollateralToken)
	chk("debtToken", snap.DebtToken, loan.DebtToken)
	chk("maturity", fmt.Sprint(snap.Maturity), fmt.Sprint(loan.Maturity))
	chk("overduePeriod", fmt.Sprint(snap.OverduePeriod), fmt.Sprint(loan.OverduePeriod))
	chk("fixedRate", wadToBp(snap.FixedRate), fmt.Sprint(loan.FixedRate))
	chk("overdueRate", wadToBp(snap.OverdueRate), fmt.Sprint(loan.OverdueRate))
	chk("bondLltv", wadToBp(snap.BondLltv), fmt.Sprint(loan.BondLltv))
	chk("fee", wadToBp(snap.Fee), fmt.Sprint(loan.Fee))
	chk("venueBitmap", snap.VenueBitmap, bigString(loan.VenueBitmap))

	// Dynamics (the mutable part of the card).
	chk("collateral", snap.Collateral, bigString(pos.Collateral))
	chk("debt", snap.Debt, bigString(pos.Debt))
	chk("bond", snap.Bond, bigString(pos.Bond))
	chk("collateralIndex", snap.CollateralIndex, bigString(pos.CollateralIndex))
	chk("debtIndex", snap.DebtIndex, bigString(pos.DebtIndex))
	chk("fixedLeg", snap.FixedLeg, bigString(pos.FixedLeg))
	chk("floatingLeg", snap.FloatingLeg, bigString(pos.FloatingLeg))
	chk("surplus", snap.Surplus, bigString(pos.Surplus))
	chk("lastUpdate", fmt.Sprint(snap.LastUpdate), fmt.Sprint(pos.LastUpdate))

	venue := "nil"
	if snap.VenueID != nil {
		venue = fmt.Sprint(*snap.VenueID)
	}
	chk("venueId", venue, fmt.Sprint(pos.VenueID))
	data := "nil"
	if snap.VenueData != nil {
		data = *snap.VenueData
	}
	chk("venueData", data, hex0x(pos.Data))
	return diffs
}

func rowsOfPod(rows []models.EventRow, pod string) []models.EventRow {
	out := make([]models.EventRow, 0, 4)
	for _, row := range rows {
		if row.Pod == pod {
			out = append(out, row)
		}
	}
	return out
}

func sortedPods(pods map[string]models.PodUpsert) []string {
	out := make([]string, 0, len(pods))
	for pod := range pods {
		out = append(out, pod)
	}
	sort.Strings(out)
	return out
}

func cellString(t ledger.TrialBalance, acc ledger.AccountCode, asset ledger.Asset) string {
	if cells := t[acc]; cells != nil {
		if v := cells[asset]; v != nil {
			return v.String()
		}
	}
	return "0"
}

func wadToBp(s string) string {
	if s == "" {
		return "<empty>"
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return "<not decimal: " + s + ">"
	}
	return new(big.Int).Div(v, iris.BP).String()
}

func bigString(v *big.Int) string {
	if v == nil {
		return "<nil>"
	}
	return v.String()
}

func zeroFloor(x, y *big.Int) *big.Int {
	if x.Cmp(y) <= 0 {
		return new(big.Int)
	}
	return new(big.Int).Sub(x, y)
}

func residualCovers(a, b ledger.TrialBalance, acc ledger.AccountCode) bool {
	for asset, want := range b[acc] {
		got := a[acc][asset]
		if got == nil || got.Cmp(want) < 0 {
			return false
		}
	}
	return true
}

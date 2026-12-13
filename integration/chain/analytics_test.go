//go:build integration

package integration_chain

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/integration"
	"github.com/elishazesdev/irisscan/internal/analytics"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestAnalyticsPodCard(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	want := integration.ChainTakePods(t)
	r.GreaterOrEqualf(len(want), 2,
		"fixture range %d..%d has too few Take events to be meaningful",
		integration.EnvChain.Cfg.Network.StartBlock, integration.GetEnvChain(t).Cfg.Indexer.EndBlock)

	runAnalyticsPipeline(t)

	firstPass := make(map[string]models.PodCard, len(want))
	for _, pod := range sortedPodSet(want) {
		card := readCard(t, pod)
		checkCard(t, pod, card)
		firstPass[pod] = *card
	}
	r.Equal(int64(len(want)), integration.CountPods(t), "count pods mismatch")

	missing, err := integration.GetEnvChain(t).Store.PodByIdFull(ctx, integration.GetEnvChain(t).ChainID(), "0x0000000000000000000000000000000000000001")
	r.NoError(err)
	r.Nil(missing, "an unknown pod must read as nil, nil")

	rows := readEvents(t)
	r.NotEmpty(rows)

	feed2 := indexer.NewFeed(indexer.FeedConfig{Interval: 100 * time.Millisecond})
	svc2 := newAnalyticsService(t)
	run2 := make(chan error, 1)
	go func() { run2 <- svc2.Run(context.Background(), feed2.Batches()) }()

	r.NoError(indexer.PublishRows(ctx, feed2, rows), "publish the stored history")
	drainFeed(t, ctx, feed2, run2)

	for _, pod := range sortedPodSet(want) {
		card := readCard(t, pod)
		checkCard(t, pod, card)

		before, after := firstPass[pod].Analytics, card.Analytics
		before.UpdatedAt, after.UpdatedAt = time.Time{}, time.Time{}
		r.Equal(before, after,
			"rebuild from history must reproduce the analytics of pod %s", pod)
		r.Equal(firstPass[pod].Entries, card.Entries,
			"rebuild from history must reproduce the postings of pod %s", pod)
	}
}

func runAnalyticsPipeline(t *testing.T) {
	t.Helper()
	ctx := t.Context()

	integration.GetEnvChain(t).ResetStore(t)

	feed := indexer.NewFeed(indexer.FeedConfig{Interval: 100 * time.Millisecond})
	svc := newAnalyticsService(t)

	backfill := integration.NewTestBackfill(t)
	backfill.AttachFeed(feed)

	done := make(chan error, 1)
	go func() { done <- svc.Run(context.Background(), feed.Batches()) }()

	require.NoError(t, backfill.Run(ctx), "backfill over the local fork")
	drainFeed(t, ctx, feed, done)
}

func newAnalyticsService(t *testing.T) *analytics.Service {
	t.Helper()

	enricher, err := analytics.NewChainEnricher(
		integration.GetEnvChain(t).Anvil.Eth,
		common.HexToAddress(integration.GetEnvChain(t).Cfg.Contracts.IrisCore),
		common.HexToAddress(integration.GetEnvChain(t).Cfg.Contracts.Multicall3))
	require.NoError(t, err, "bind the chain enricher")

	svc, err := analytics.New(analytics.Config{
		ChainID:  integration.GetEnvChain(t).ChainID(),
		Sink:     integration.GetEnvChain(t).Store,
		Enricher: enricher,
	})
	require.NoError(t, err, "create the analytics service")
	return svc
}

func drainFeed(t *testing.T, ctx context.Context, feed *indexer.Feed, done <-chan error) {
	t.Helper()

	timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	closeErr := make(chan error, 1)
	go func() { closeErr <- feed.Close(timeout) }()

	select {
	case err := <-done:
		require.NoError(t, err, "analytics replay and persist")
	case <-timeout.Done():
		t.Fatal("the analytics service did not stop after the feed was closed")
	}
	require.NoError(t, <-closeErr, "flush the last window")
}

func readCard(t *testing.T, pod string) *models.PodCard {
	t.Helper()
	card, err := integration.GetEnvChain(t).Store.PodByIdFull(t.Context(), integration.GetEnvChain(t).ChainID(), pod)
	require.NoErrorf(t, err, "PodByIdFull(%s)", pod)
	require.NotNilf(t, card, "pod %s has no card", pod)
	return card
}

func checkCard(t *testing.T, pod string, card *models.PodCard) {
	r := require.New(t)

	r.Equal(pod, models.NormalizeAddress(card.Pod.Pod), "card address")

	r.NotZero(card.Analytics.StateBlock, "pod %s: analytics was never written", pod)
	r.Equal(card.Pod.StateBlock, card.Analytics.StateBlock, "state block")
	r.Equal(card.Pod.LastUpdate, card.Analytics.LastUpdate, "last update")
	for _, f := range []struct{ name, snapshot, computed string }{
		{"collateral", card.Pod.Collateral, card.Analytics.Collateral},
		{"debt", card.Pod.Debt, card.Analytics.Debt},
		{"bond", card.Pod.Bond, card.Analytics.Bond},
		{"fixedLeg", card.Pod.FixedLeg, card.Analytics.FixedLeg},
		{"floatingLeg", card.Pod.FloatingLeg, card.Analytics.FloatingLeg},
		{"surplus", card.Pod.Surplus, card.Analytics.Surplus},
		{"collateralIndex", card.Pod.CollateralIndex, card.Analytics.CollateralIndex},
		{"debtIndex", card.Pod.DebtIndex, card.Analytics.DebtIndex},
	} {
		r.Equalf(f.snapshot, f.computed, "pod %s: analytics %s diverges from the snapshot", pod, f.name)
	}

	net := decBig(r, card.Analytics.Net)
	solver := decBig(r, card.Analytics.ClaimSolverDebt)
	fee := decBig(r, card.Analytics.ClaimFeeDebt)
	r.True(new(big.Int).Add(solver, fee).Cmp(net) == 0,
		"pod %s: solver %s + fee %s != net %s", pod, solver, fee, net)
	r.False(card.Analytics.BondHealthy == false && card.Analytics.BondRequirement == "0",
		"pod %s: no bond obligation means nothing to liquidate", pod)

	if card.Pod.Debt != "0" && card.Pod.Debt != "" {
		r.NotEqual("0", card.Analytics.BondRequirement,
			"pod %s: open loan must carry its bond requirement", pod)
		r.True(card.Analytics.BondHealthy, "pod %s: fixture bonds are healthy", pod)
		r.NotEqual("0", card.Analytics.Residual,
			"pod %s: an open loan has interest due through maturity", pod)
	}

	r.Equal(card.Analytics.EntryCount, len(card.Entries),
		"pod %s: entry_count disagrees with the stored postings", pod)
	r.NotZero(card.Analytics.EntryCount, "pod %s: no postings at all", pod)

	takePostings := 0
	prevBlock, prevLog := int64(-1), int32(-1)
	for _, e := range card.Entries {
		r.Equal(pod, models.NormalizeAddress(e.Pod), "posting of another pod")
		r.NoError(podEntryBalanced(e), "pod %s: entry %d is not balanced", pod, e.EntryID)
		r.Contains(e.IdempotencyKey,
			fmt.Sprintf("%d:iris:%s:%d:", integration.GetEnvChain(t).ChainID(), hex0x(e.TxHash), e.LogIndex),
			"pod %s: entry %d is not keyed to its log", pod, e.EntryID)
		r.NotEmpty(e.Lines, "pod %s: entry %d has no lines", pod, e.EntryID)
		if prevBlock >= 0 {
			r.False(e.BlockNumber < prevBlock || (e.BlockNumber == prevBlock && e.LogIndex < prevLog),
				"pod %s: postings are not in chain order", pod)
		}
		prevBlock, prevLog = e.BlockNumber, e.LogIndex
		if strings.HasPrefix(e.EventType, "take") {
			takePostings++
		}
	}
	r.GreaterOrEqual(takePostings, 3,
		"pod %s: a Take must post collateral/debt/bond", pod)
}

func podEntryBalanced(e models.PodEntry) error {
	perAsset := map[string]*big.Int{}
	for _, l := range e.Lines {
		amount, ok := new(big.Int).SetString(l.Amount, 10)
		if !ok {
			return fmt.Errorf("line amount %q is not decimal", l.Amount)
		}
		if perAsset[l.Asset] == nil {
			perAsset[l.Asset] = new(big.Int)
		}
		if l.IsDebit {
			perAsset[l.Asset].Add(perAsset[l.Asset], amount)
		} else {
			perAsset[l.Asset].Sub(perAsset[l.Asset], amount)
		}
	}
	for asset, diff := range perAsset {
		if diff.Sign() != 0 {
			return fmt.Errorf("asset %s off by %s", asset, diff)
		}
	}
	return nil
}

func decBig(r *require.Assertions, s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	r.Truef(ok, "amount %q is not decimal", s)
	return v
}

func sortedPodSet(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for pod := range set {
		out = append(out, pod)
	}
	sort.Strings(out)
	return out
}

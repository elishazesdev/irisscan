//go:build integration

package integration_chain

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/integration"
	"github.com/elishazesdev/irisscan/internal/analytics"
	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

type cardReplay struct {
	proc   *iris.Processor
	engine *ledger.Engine
	store  *iris.Store
	pods   map[string]models.PodUpsert
	events []models.EventRow
	txs    []iris.Tx
}

func setupCard(t *testing.T) *cardReplay {
	t.Helper()
	ctx := t.Context()

	integration.GetEnvChain(t).ResetStore(t)

	backfill := integration.NewTestBackfill(t)
	require.NoError(t, backfill.Run(ctx), "backfill over the local fork")

	rows := readEvents(t)
	proc, engine, store := newLedger(t)
	txs := buildTxs(t, rows)
	replayTxs(t, proc, txs)

	pods := make(map[string]models.PodUpsert, len(txs))
	for _, row := range rows {
		if row.Pod == "" {
			continue // Claim/Claimable: no pod to load
		}
		if _, done := pods[row.Pod]; done {
			continue
		}
		p, _, err := integration.GetEnvChain(t).Store.GetPod(ctx, integration.GetEnvChain(t).ChainID(), row.Pod)
		require.NoError(t, err, "load pod %s", row.Pod)
		require.NotNil(t, p, "pod %s is missing from the pods table", row.Pod)
		pods[row.Pod] = *p
	}

	return &cardReplay{proc: proc, engine: engine, store: store,
		pods: pods, events: rows, txs: txs}
}

func newLedger(t *testing.T) (*iris.Processor, *ledger.Engine, *iris.Store) {
	t.Helper()

	store := iris.NewStore()
	engine, err := iris.NewEngine()
	require.NoError(t, err, "create iris engine")

	proc, err := iris.NewProcessor(iris.Config{
		Engine:  engine,
		Store:   store,
		ChainID: uint64(integration.GetEnvChain(t).ChainID()),
	})
	require.NoError(t, err, "create iris processor")
	return proc, engine, store
}

func readEvents(t *testing.T) []models.EventRow {
	t.Helper()

	var rows []models.EventRow
	err := integration.GetEnvChain(t).Store.Events(t.Context(), integration.GetEnvChain(t).ChainID(), func(e models.EventRow) error {
		rows = append(rows, e)
		return nil
	})
	require.NoError(t, err, "stream position_events")
	require.NotEmpty(t, rows, "position_events is empty — did the backfill run?")
	return rows
}

func cardConverter(t *testing.T) *analytics.Converter {
	t.Helper()

	enricher, err := analytics.NewChainEnricher(
		integration.GetEnvChain(t).Anvil.Eth,
		common.HexToAddress(integration.GetEnvChain(t).Cfg.Contracts.IrisCore),
		common.HexToAddress(integration.GetEnvChain(t).Cfg.Contracts.Multicall3))
	require.NoError(t, err, "bind the chain enricher")
	return analytics.NewConverter(enricher)
}

func buildTxs(t *testing.T, rows []models.EventRow) []iris.Tx {
	t.Helper()
	ctx := t.Context()
	conv := cardConverter(t)

	type txKey struct {
		block  uint64
		txHash string
	}
	grouped := map[txKey][]models.EventRow{}
	firstLog := map[txKey]uint64{}
	var order []txKey

	for _, row := range rows {
		k := txKey{block: uint64(row.BlockNumber), txHash: hex0x(row.TxHash)}
		if _, ok := grouped[k]; !ok {
			order = append(order, k)
			firstLog[k] = uint64(row.LogIndex)
		}
		grouped[k] = append(grouped[k], row)
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].block != order[j].block {
			return order[i].block < order[j].block
		}
		return firstLog[order[i]] < firstLog[order[j]]
	})

	txs := make([]iris.Tx, 0, len(order))
	for _, k := range order {
		group := grouped[k]
		tx := iris.Tx{
			ChainID:        uint64(integration.GetEnvChain(t).ChainID()),
			BlockNumber:    k.block,
			BlockTimestamp: uint64(group[0].Timestamp),
			TxHash:         k.txHash,
		}
		for _, row := range group {
			ev, err := conv.Event(ctx, row)
			require.NoErrorf(t, err, "convert %s @%d/%d", row.Kind, row.BlockNumber, row.LogIndex)
			tx.Events = append(tx.Events, ev)
		}
		sort.Slice(tx.Events, func(i, j int) bool { return tx.Events[i].LogIndex < tx.Events[j].LogIndex })
		txs = append(txs, tx)
	}
	return txs
}

func replayTxs(t *testing.T, proc *iris.Processor, txs []iris.Tx) {
	t.Helper()
	ctx := t.Context()
	for i := range txs {
		require.NoErrorf(t, proc.ProcessTx(ctx, txs[i]),
			"ProcessTx #%d block %d (%s)", i, txs[i].BlockNumber, txSignature(txs[i]))
	}
}

func txSignature(tx iris.Tx) string {
	parts := make([]string, 0, len(tx.Events))
	for _, e := range tx.Events {
		parts = append(parts, fmt.Sprintf("%d:%s", e.LogIndex, e.Kind))
	}
	return strings.Join(parts, ",")
}

func entryBalanced(e ledger.Entry) error {
	perAsset := map[ledger.Asset]*big.Int{}
	for _, l := range e.Lines {
		if perAsset[l.Asset] == nil {
			perAsset[l.Asset] = new(big.Int)
		}
		if l.IsDebit {
			perAsset[l.Asset].Add(perAsset[l.Asset], l.Amount)
		} else {
			perAsset[l.Asset].Sub(perAsset[l.Asset], l.Amount)
		}
	}
	for asset, diff := range perAsset {
		if diff.Sign() != 0 {
			return fmt.Errorf("asset %s off by %s", asset, diff)
		}
	}
	return nil
}

func sameTrial(a, b ledger.TrialBalance) bool {
	if len(a) != len(b) {
		return false
	}
	for acc, cells := range a {
		other, ok := b[acc]
		if !ok || len(cells) != len(other) {
			return false
		}
		for token, bal := range cells {
			got, ok := other[token]
			if !ok || bal.Cmp(got) != 0 {
				return false
			}
		}
	}
	return true
}

func trialString(t ledger.TrialBalance) string {
	parts := make([]string, 0, len(t))
	for _, acc := range sortedAccountCodes(t) {
		for _, token := range sortedAssets(t[acc]) {
			parts = append(parts, fmt.Sprintf("%s/%s=%s", acc, token, t[acc][token]))
		}
	}
	return strings.Join(parts, " ")
}

func sortedAccountCodes(t ledger.TrialBalance) []ledger.AccountCode {
	out := make([]ledger.AccountCode, 0, len(t))
	for acc := range t {
		out = append(out, acc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedAssets(cells map[ledger.Asset]*big.Int) []ledger.Asset {
	out := make([]ledger.Asset, 0, len(cells))
	for asset := range cells {
		out = append(out, asset)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func equationBroken(t ledger.TrialBalance) error {
	assets := map[ledger.Asset]*big.Int{}
	liabilities := map[ledger.Asset]*big.Int{}
	equity := map[ledger.Asset]*big.Int{}

	for _, account := range iris.Chart() {
		dst := assets
		switch account.Type {
		case ledger.TypeLiability:
			dst = liabilities
		case ledger.TypeEquity:
			dst = equity
		}
		for token, value := range t[account.Code] {
			if dst[token] == nil {
				dst[token] = new(big.Int)
			}
			dst[token].Add(dst[token], value)
		}
	}

	for token, left := range assets {
		right := new(big.Int)
		if liabilities[token] != nil {
			right.Add(right, liabilities[token])
		}
		if equity[token] != nil {
			right.Add(right, equity[token])
		}
		if left.Cmp(right) != 0 {
			return fmt.Errorf("asset %s: %s != %s (liabilities + equity)", token, left, right)
		}
	}
	return nil
}

type frozenIndices struct {
	store *iris.Store
	calls int
}

func (f *frozenIndices) Indices(_ context.Context, pod string, _ iris.Loan, pos iris.Position, _ time.Time) (*big.Int, *big.Int, error) {
	f.calls++
	if pos.CollateralIndex == nil || pos.DebtIndex == nil {
		return nil, nil, fmt.Errorf("pod %s has no stored indices", pod)
	}
	return pos.CollateralIndex, pos.DebtIndex, nil
}

var _ iris.IndicesProvider = (*frozenIndices)(nil)

func hex0x(b []byte) string { return "0x" + hex.EncodeToString(b) }

//go:build integration

package integration_chain

import (
	"math/big"
	"testing"

	"github.com/elishazesdev/irisscan/integration"
	"github.com/elishazesdev/irisscan/internal/models"

	irisabi "github.com/elishazesdev/irisscan/internal/provider/abi/iris-core-abi"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

const knownPod = "0x2d4f5498d5ef6069c7e97062d846e5053ce633ff"

func TestGraphQLStubLoanMatchesChain(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	loan, err := integration.GetEnvChain(t).GQL.LoanById(ctx, knownPod)
	r.NoError(err, "LoanById through the stub")
	r.Equal(1, loan.ChainId)
	r.Equal(knownPod, loan.Pod)

	caller, err := irisabi.NewIrisCaller(common.HexToAddress(integration.GetEnvChain(t).Cfg.Contracts.IrisCore), integration.GetEnvChain(t).Anvil.Eth)
	r.NoError(err)
	terms, err := caller.GetLoan(&bind.CallOpts{Context: ctx}, common.HexToAddress(knownPod))
	r.NoError(err)

	r.Equal(integration.ToWad(terms.Fee), loan.Fee, "fee must be uint16 -> WAD (x1e14)")
	r.Equal(integration.ToWad(terms.FixedRate), loan.FixedRate)
	r.Equal(integration.ToWad(terms.OverdueRate), loan.OverdueRate)
	r.Equal(integration.ToWad(terms.BondLltv), loan.BondLltv)
	r.Equal(terms.VenueBitmap.String(), loan.VenueBitmap)
	r.Equal(int64(terms.Maturity), int64(loan.Maturity))
	r.Equal(int64(terms.OverduePeriod), int64(loan.OverduePeriod))
	r.Equal(models.NormalizeAddress(terms.Borrower.Hex()), loan.Borrower)
	r.Equal(models.NormalizeAddress(terms.Solver.Hex()), loan.Solver)
	r.Equal(models.NormalizeAddress(terms.CollateralToken.Hex()), loan.CollateralToken.Address)
	r.Equal(models.NormalizeAddress(terms.DebtToken.Hex()), loan.DebtToken.Address)

	// Token metadata comes from the config registry, not from IRIS state.
	r.Equal("wstETH", loan.CollateralToken.Symbol)
	r.Equal(18, loan.CollateralToken.Decimals)
	r.Equal("USDC", loan.DebtToken.Symbol)
	r.Equal(6, loan.DebtToken.Decimals)

	// duration exists only in the Take event; maturity = takeTimestamp + duration.
	r.Positive(int64(loan.Duration), "duration must come from the pod's Take quote")
	take := integration.TakeLogForPod(t, knownPod)
	header, err := integration.GetEnvChain(t).Anvil.Eth.HeaderByNumber(ctx, new(big.Int).SetUint64(take.BlockNumber))
	r.NoError(err)
	r.Equal(header.Time+uint64(loan.Duration), uint64(loan.Maturity),
		"maturity must equal the Take block timestamp plus duration")
}

func TestBackfill_PodCountMatchesChain(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	integration.GetEnvChain(t).ResetStore(t)

	want := integration.ChainTakePods(t)
	r.GreaterOrEqualf(len(want), 2,
		"fixture range %d..%d has too few Take events to be meaningful",
		integration.GetEnvChain(t).Cfg.Network.StartBlock, integration.GetEnvChain(t).Cfg.Indexer.EndBlock)

	// Run the real backfill over the fork.
	backfill := integration.NewTestBackfill(t)
	r.NoError(backfill.Run(ctx), "backfill over the local fork")

	// 1. Pod count agrees with an independent reading of the chain.
	got := integration.CountPods(t)
	r.Equal(int64(len(want)), got, "pods table disagrees with Take events on chain")

	// 2. The cursor reached the configured boundary.
	sc, err := integration.GetEnvChain(t).Store.StatusCounts(ctx, integration.GetEnvChain(t).ChainID())
	r.NoError(err)
	r.Equal(int64(integration.GetEnvChain(t).Cfg.Indexer.EndBlock), sc.CursorBlock, "cursor did not reach end_block")
	r.Positive(sc.Events, "no position_events were persisted")

	// 3. Every expected pod is present with complete statics. "fee" is absent
	//    from the Take event, so a non-empty value proves the reducer resolved
	//    it — and fee_source says HOW.
	//
	//    The reducer reads fee_eras FIRST (the SetFee at 26375841 is inside
	//    this range, so every Take here is covered) and only falls back to the
	//    GraphQL LoanById when no era covers a Take. That is why the stub is
	//    not queried on this path any more; the fallback itself is exercised by
	//    TestGraphQLStubLoanMatchesChain, which calls LoanById directly.
	for pod := range want {
		p, _, err := integration.GetEnvChain(t).Store.GetPod(ctx, integration.GetEnvChain(t).ChainID(), pod)
		r.NoError(err, "load pod %s", pod)
		r.NotNil(p, "pod %s is missing from the pods table", pod)
		r.NotEmpty(p.Fee, "pod %s: fee was not resolved", pod)
		r.Equal(models.FeeSourceEvent, p.FeeSource,
			"pod %s: fee_source = %q, want %q (fee_eras covers every Take in this range)",
			pod, p.FeeSource, models.FeeSourceEvent)
		r.NotZero(p.Maturity, "pod %s: maturity", pod)
		r.NotZero(p.Duration, "pod %s: duration", pod)
		r.NotEmpty(p.Borrower, "pod %s: borrower", pod)
	}
}

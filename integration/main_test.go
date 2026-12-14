//go:build integration

package integration

import (
	"context"
	_ "embed"
	"log"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	teardown, err := Boot()
	if err != nil {
		log.Fatalf("integration: boot: %v", err)
	}
	code := m.Run()
	teardown()
	os.Exit(code)
}

func TestForkHarnessIsUsable(t *testing.T) {
	require.NotNil(t, EnvChain, "TestMain did not assemble the environment")

	ctx := context.Background()

	head, err := EnvChain.Anvil.Eth.BlockNumber(ctx)
	require.NoError(t, err)
	require.Equal(t, EnvChain.Cfg.Fork.Block, head, "fork head differs from fork.block")

	code, err := EnvChain.Anvil.Eth.CodeAt(ctx, common.HexToAddress(EnvChain.Cfg.Contracts.IrisCore), nil)
	require.NoError(t, err)
	require.NotEmpty(t, code, "iris_core has no bytecode on the fork")

	hdr, err := EnvChain.Anvil.Eth.HeaderByNumber(ctx, new(big.Int).SetUint64(EnvChain.Cfg.Network.StartBlock))
	require.NoError(t, err)
	require.Equal(t, EnvChain.Cfg.Network.StartBlock, hdr.Number.Uint64())

	require.NoError(t, EnvChain.Pool.Ping(ctx))
}

func TestStateIsolation_DirtyMutations(t *testing.T) {
	_ = godotenv.Load()

	r := require.New(t)
	testEnv := EnvChain.Anvil
	testEnv.Isolate(t)

	ctx := context.Background()
	target := common.HexToAddress("0x873cC403E5f13C7a7DBd3772Da9D79C6bC3732cc")

	testEnv.SetBalance(t, target, big.NewInt(777))
	testEnv.TimeTravel(t, 30*24*time.Hour)

	bal, err := testEnv.Eth.BalanceAt(ctx, target, nil)
	r.NoError(err, "failed to get balance")
	r.Equal(int64(777), bal.Int64())
}

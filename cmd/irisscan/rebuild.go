package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/elishazesdev/irisscan/internal/config"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/storage/postgres"

	irisapi "github.com/elishazesdev/irisscan/internal/provider/graphql"
)

// runRebuildPods replays every pod's position_events through the reducer to
// recompute pod statuses — a one-shot, like -health-check: it branches before
// newApp, touches the database only to rewrite the rebuilt pods, then exits.
// It exists so a guard change in statusAt reaches rows that were written under
// the old logic without a manual SQL pass.
//
// The reducer is the production one (strict, StaticsLookup from GraphQL) so
// the replay matches what the backfill would produce today; RebuildPods reads
// the events (the only source of truth), groups them per pod and folds them
// through reducer.Folder().
func runRebuildPods(ctx context.Context, cfg *config.Config, lg *slog.Logger) error {
	gqlClient, err := irisapi.New(
		irisapi.WithEndpoint(cfg.GraphQL.Endpoint),
		irisapi.WithRequestsPerSecond(cfg.GraphQL.RequestsPerSecond),
		irisapi.WithBurst(cfg.GraphQL.Burst),
		irisapi.WithMaxRetries(cfg.GraphQL.MaxRetries),
		irisapi.WithHttpTimeout(cfg.GraphQL.Timeout),
		irisapi.WithLogger(lg),
	)
	if err != nil {
		return fmt.Errorf("init graphql client: %w", err)
	}

	dsn, err := postgresDSN(cfg.Postgres)
	if err != nil {
		return err
	}
	store, err := postgres.NewByDSN(ctx, dsn)
	if err != nil {
		return fmt.Errorf("init database conn: %w", err)
	}

	reducer := indexer.NewReducer(true)
	reducer.StaticsLookup = indexer.NewLoanStaticsLookup(ctx, gqlClient.LoanById)

	n, err := store.RebuildPods(ctx, int32(cfg.Network.ChainId), reducer.Folder())
	if err != nil {
		return fmt.Errorf("rebuild pods: %w", err)
	}
	lg.Info("pods rebuilt", "count", n)
	fmt.Printf("rebuild-pods: %d pods rewritten\n", n)
	return nil
}

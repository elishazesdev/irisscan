// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/elishazesdev/irisscan/internal/analytics"

	"github.com/elishazesdev/irisscan"
	"github.com/elishazesdev/irisscan/internal/api"
	"github.com/elishazesdev/irisscan/internal/config"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider"
	irisabi "github.com/elishazesdev/irisscan/internal/provider/abi/iris-core-abi"
	"github.com/elishazesdev/irisscan/internal/provider/eth"
	irisapi "github.com/elishazesdev/irisscan/internal/provider/graphql"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"
	"github.com/elishazesdev/irisscan/internal/provider/venue"
	"github.com/elishazesdev/irisscan/internal/storage/postgres"
	"github.com/elishazesdev/irisscan/pkg/logging"

	"github.com/ethereum/go-ethereum/common"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joho/godotenv"
	testpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

type Env string

const (
	ProdEnv  Env = "prod"
	DevEnv   Env = "dev"
	LocalEnv Env = "local"
	TestEnv  Env = "test"
)

func main() {
	_ = godotenv.Load()

	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "irisscan:", err)
		os.Exit(1)
	}
}

type app struct {
	cfg       *config.Config
	logger    *slog.Logger
	eth       *eth.Client
	gql       *irisapi.Client
	store     *postgres.Database
	engine    *provider.Engine
	feed      *indexer.Feed
	analytics *analytics.Service

	venue     *venue.Reader
	venues    *venue.Registry
	venueStop context.CancelFunc
	venueDone <-chan struct{}
}

func newApp(ctx context.Context, cfg *config.Config, lg *slog.Logger, newDB bool) (*app, error) {
	ethClient, err := eth.New(ctx, cfg, lg)
	if err != nil {
		return nil, fmt.Errorf("init eth client: %w", err)
	}

	gqlClient, err := irisapi.New(
		irisapi.WithEndpoint(cfg.GraphQL.Endpoint),
		irisapi.WithRequestsPerSecond(cfg.GraphQL.RequestsPerSecond),
		irisapi.WithBurst(cfg.GraphQL.Burst),
		irisapi.WithMaxRetries(cfg.GraphQL.MaxRetries),
		irisapi.WithHttpTimeout(cfg.GraphQL.Timeout),
		irisapi.WithLogger(lg),
	)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init graphql client: %w", err)
	}

	dsn, err := postgresDSN(cfg.Postgres)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("build postgres dsn: %w", err)
	}
	store, err := postgres.NewByDSN(ctx, dsn)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init database conn: %w", err)
	}

	// Schema first: the backfill, the health worker and the analytics sink all
	// touch tables that only exist after the migrations.
	if newDB {
		if err := store.ResetSchema(ctx); err != nil {
			ethClient.Close()
			return nil, fmt.Errorf("-new-db: %w", err)
		}
		lg.Info("database schema dropped", "flag", "-new-db")
	}
	migrations, err := migrationsFS()
	if err != nil {
		ethClient.Close()
		return nil, err
	}
	applied, err := store.Migrate(ctx, migrations)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	if len(applied) > 0 {
		lg.Info("migrations applied", "files", applied)
	}

	// Production constructors of the monitoring engine: decoder (iris-core ABI,
	// strict UnknownError, AssumeEmitterPod off) + reducer with StaticsLookup
	// from GraphQL (fee and statics missing from the Take event).
	decoder, err := newProtocolDecoder(cfg, lg, indexer.NewHeaderTimestamps(ethClient), false)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init decoder: %w", err)
	}
	reducer := indexer.NewReducer(true)
	reducer.StaticsLookup = indexer.NewLoanStaticsLookup(ctx, gqlClient.LoanById)

	backfill := indexer.NewBackfill(indexer.BackfillConfig{
		ChainID:       int32(cfg.Network.ChainId),
		DeployBlock:   cfg.Network.StartBlock,
		EndBlock:      cfg.Indexer.EndBlock,
		ChunkSize:     cfg.Indexer.ChunkSize,
		Confirmations: cfg.Indexer.Confirmations,
		// Addresses are mandatory: the SetAuthorization topic0 collides with Morpho Blue.
		Addresses: protocolAddresses(cfg),
	}, ethClient, ethClient, ethClient, decoder, reducer, store, lg)

	// The forever-cache of Iris.isDataEnabled is shared: the backfill
	// invalidates it when config_events carries an EnableData, the health worker
	// fills it (one call per market, never per pod).
	dataEnabled := venue.NewEnabledCache()
	backfill.DataEnabled = dataEnabled

	// Analytics layer: the backfill publishes every committed chunk into the
	// feed (time-batched), the service replays it into the ledger and writes
	// the cards back through the storage sink.
	feed := indexer.NewFeed(indexer.FeedConfig{Interval: analyticsBatchInterval})
	backfill.AttachFeed(feed)

	enricher, err := analytics.NewChainEnricher(ethClient,
		common.HexToAddress(cfg.Contracts.IrisCore),
		common.HexToAddress(cfg.Contracts.Multicall3))
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init analytics enricher: %w", err)
	}
	// The fee recipient is block-aware (V6.2): newAnalyticsConfig reads the
	// SetFeeRecipient timeline from config_events and resolves it per
	// transaction, so a claimable is never attributed to a recipient that did
	// not exist at its block. An empty timeline leaves the resolver nil →
	// everything stays in the pool.
	analyticsCfg, err := newAnalyticsConfig(ctx, int32(cfg.Network.ChainId),
		store, store, enricher, lg)
	if err != nil {
		ethClient.Close()
		return nil, err
	}
	analyticsSvc, err := analytics.New(analyticsCfg)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init analytics: %w", err)
	}

	// Multicall3 + the venue/ABI registry are built unconditionally: the venue
	// reader needs both, and it exists whether or not the health worker is on.
	// The registry is the single place that maps a venue onto its adapter ABI
	// and its address — no venue-name comparison and no ABI file name lives in
	// this file.
	mc, err := multicall.New(ethClient, common.HexToAddress(cfg.Contracts.Multicall3))
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init multicall3: %w", err)
	}
	reg, err := venue.NewRegistry(cfg.Venues)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init venue registry: %w", err)
	}
	// The oracle itself. Config is passed through untouched: the defaults live
	// in venue.Config.applyDefaults, the one place that knows them.
	venueReader, err := venue.NewReader(reg, mc,
		common.HexToAddress(cfg.Contracts.IrisCore),
		common.HexToAddress(cfg.Contracts.Blm),
		venue.Config{
			BatchSize:       cfg.Venue.BatchSize,
			CacheTTL:        cfg.Venue.CacheTTL,
			RefreshInterval: cfg.Venue.RefreshInterval,
			StaleAfter:      cfg.Venue.StaleAfter,
			RetryAttempts:   cfg.Venue.RetryAttempts,
			RetryBackoff:    cfg.Venue.RetryBackoff,
		},
		lg,
	)
	if err != nil {
		ethClient.Close()
		return nil, fmt.Errorf("init venue reader: %w", err)
	}

	// Health worker: health_interval > 0 → enabled; 0 → disabled (live only).
	var worker *indexer.Worker
	if cfg.Indexer.HealthInterval != nil && *cfg.Indexer.HealthInterval > 0 {
		retentionDays := 0
		if cfg.Indexer.PodHealthRetentionDays != nil {
			retentionDays = *cfg.Indexer.PodHealthRetentionDays
		}
		worker, err = indexer.NewWorker(indexer.WorkerConfig{
			ChainID:                 int32(cfg.Network.ChainId),
			HealthInterval:          *cfg.Indexer.HealthInterval,
			SnapshotInterval:        cfg.Indexer.HealthSnapshotInterval,
			BatchSize:               cfg.Indexer.MulticallBatchSize,
			MaxBondHealthFactor:     cfg.Indexer.MaxBondHealthFactor,
			Iris:                    common.HexToAddress(cfg.Contracts.IrisCore),
			Blm:                     common.HexToAddress(cfg.Contracts.Blm),
			Venues:                  reg,
			PodHealthRetentionDays:  retentionDays,
			HealthRetentionInterval: cfg.Indexer.HealthRetentionInterval,
			DataEnabled:             dataEnabled,
		}, store, mc, ethClient, gqlHealthSource{gql: gqlClient}, lg)
		if err != nil {
			ethClient.Close()
			return nil, fmt.Errorf("init health worker: %w", err)
		}
	}

	return &app{
		cfg:       cfg,
		logger:    lg,
		eth:       ethClient,
		gql:       gqlClient,
		store:     store,
		feed:      feed,
		analytics: analyticsSvc,
		venue:     venueReader,
		venues:    reg,
		engine: provider.New(gqlClient, store, backfill, provider.EngineConfig{
			EndBlock:     cfg.Indexer.EndBlock,
			PollInterval: cfg.Indexer.PollInterval,
			Logger:       lg,
			Worker:       worker,
		}),
	}, nil
}

// analyticsBatchInterval is the batching window of the indexer -> analytics
// feed: the service receives one digest per interval, not per chunk.
const analyticsBatchInterval = 4 * time.Second

// bootstrapAnalytics streams the stored event history through the feed so the
// in-memory analytics ledger is rebuilt after a restart — the service itself
// never reads the database. Rows are published in whole transactions (the
// replay unit of the consumer); an empty history is a no-op and the backfill
// feeds the service as it goes.
func (a *app) bootstrapAnalytics(ctx context.Context) error {
	var pending []models.EventRow

	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		err := a.feed.Publish(ctx, pending)
		pending = nil
		return err
	}

	if err := a.store.Events(ctx, int32(a.cfg.Network.ChainId), func(row models.EventRow) error {
		// analytics.SameTx is the shared split predicate: the V7.1 bootstrap
		// test replays the same history in the same chunks.
		if len(pending) > 0 && !analytics.SameTx(pending[0], row) {
			if err := flush(); err != nil {
				return err
			}
		}
		pending = append(pending, row)
		return nil
	}); err != nil {
		return err
	}
	return flush()
}

// startAnalyticsConsumer starts the analytics consumer goroutine and replays
// the stored history into the feed — in that order, which is a correctness
// requirement and not a style preference.
//
// The feed's Publish blocks once the output channel (16 batches) and the
// pending window (64) are full, and the batching ticker blocks on the same
// channel while holding flushMu. Replaying first therefore deadlocks the
// startup as soon as the stored history exceeds ~80 transaction groups — with
// no log line at all, because nothing has been printed yet.
//
// run is the consumer loop (analytics.Service.Run), replay rebuilds the
// in-memory ledger from the stored history (app.bootstrapAnalytics) and onStop
// is invoked with the consumer's fatal error (returned error or panic) so the
// caller can cancel the rest of the process.
//
// On a replay failure the consumer is shut down here (feed closed and drained),
// so the caller can return the error without leaking the goroutine. On success
// the caller owns the feed: it must Close it during shutdown and wait for the
// returned channel, which receives the consumer's exit error (nil on a clean
// close).
func startAnalyticsConsumer(
	feed *indexer.Feed,
	run func(context.Context, <-chan indexer.Batch) error,
	replay func(context.Context) error,
	onStop func(error),
) (<-chan error, error) {
	done := make(chan error, 2) // 2: the panic path may also report

	// A panic in the layer must not take the process down silently: turn it
	// into the same fatal path as a returned error (mirrors the health
	// worker's goroutine).
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				err := fmt.Errorf("analytics panic: %v", rec)
				onStop(err)
				done <- err
			}
		}()

		err := run(context.Background(), feed.Batches())
		if err != nil {
			onStop(err)
			// Keep draining the feed so the indexer's flush never blocks on a
			// full channel while the process is shutting down.
			for range feed.Batches() {
			}
		}
		done <- err
	}()

	// The consumer is already reading when the history is replayed: publishing
	// into a feed with no consumer blocks as soon as buffer+window are full.
	if err := replay(context.Background()); err != nil {
		closeCtx, cancelClose := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelClose()
		_ = feed.Close(closeCtx)
		<-done
		return nil, fmt.Errorf("analytics bootstrap: %w", err)
	}
	return done, nil
}

// migrationsFS is the embedded migrations directory (see embed.go), rooted at
// the *.up.sql files postgres.Migrate globs.
func migrationsFS() (fs.FS, error) {
	sub, err := fs.Sub(irisscan.FS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("migrations fs: %w", err)
	}
	return sub, nil
}

// gqlHealthSource adapts GraphQL positionHealths to the worker's HealthSource:
// map[pod]venueLiquidated (the only signal of external liquidations). The
// worker silently ignores extra pods in the map.
type gqlHealthSource struct{ gql *irisapi.Client }

func (s gqlHealthSource) VenueLiquidatedByPod(ctx context.Context) (map[string]bool, error) {
	hs, err := s.gql.AllPositionHealths(ctx, irisapi.MaxGraphQLLimit)
	if err != nil {
		return nil, err
	}
	m := make(map[string]bool, len(hs))
	for _, h := range hs {
		m[models.NormalizeAddress(h.Pod)] = h.VenueLiquidated
	}
	return m, nil
}

// postgresDSN builds the DSN from the postgres config section; the password
// comes from ${POSTGRES_PASSWORD} (expanded by config.Parse) and is never logged.
func postgresDSN(p config.PostgresConfig) (string, error) {
	if p.Host == "" || p.Database == "" {
		return "", fmt.Errorf("postgres section is missing in the config")
	}
	port := p.Port
	if port == 0 {
		port = 5432
	}
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(p.User, p.Password),
		Host:   net.JoinHostPort(p.Host, strconv.Itoa(port)),
		Path:   "/" + p.Database,
	}
	q := url.Values{}
	if p.SSLMode != "" {
		q.Set("sslmode", p.SSLMode)
	}
	if p.ConnectTimeout > 0 {
		q.Set("connect_timeout", strconv.Itoa(p.ConnectTimeout))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Close releases every resource acquired by newApp: it stops the venue
// refresh loop and waits for the goroutine to exit before tearing the RPC pool
// down (the loop reads through it), then closes the pool. Both loop handles are
// nil in the read-only modes, which never reach newApp.
func (a *app) Close() {
	if a.venueStop != nil {
		a.venueStop()
	}
	if a.venueDone != nil {
		<-a.venueDone
	}
	a.eth.Close()
}

func run(args []string) error {
	fs := flag.NewFlagSet("scanner", flag.ContinueOnError)
	configPath := fs.String("config", "", "path to a yaml config (defaults to the config embedded into the binary)")
	envFlag := fs.String("env", string(DevEnv), "environment: dev|local|test|prod (default dev; prod = production)")
	// One-shot read-only health-check of a single pod (stage D): multicall3 →
	// calc → chain/DB/GraphQL comparison. Engine integration is a separate stage.
	healthCheck := fs.Bool("health-check", false, "read-only: one-shot pod health-check (multicall3 + calc vs DB vs GraphQL); no tx, no Commit")
	podFlag := fs.String("pod", "", "with -health-check: pod address (default: latest active pod with debt from DB)")
	// One-shot replay of position_events through the reducer to recompute pod
	// statuses after a guard change; writes pods then exits (like -health-check,
	// it branches before newApp).
	rebuildPods := fs.Bool("rebuild-pods", false, "replay position_events through the reducer to recompute pod statuses; writes pods then exits")
	// Destructive dev helper: drop the whole schema and re-apply every
	// migration, so a local database can be rebuilt from zero in one command.
	newDB := fs.Bool("new-db", false, "drop the public schema and re-apply every migration before starting (dev only — the data is discarded)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *podFlag != "" && !*healthCheck {
		return fmt.Errorf("-pod requires -health-check")
	}

	var (
		cfg *config.Config
		err error
	)
	if *configPath != "" {
		cfg, err = config.Load(*configPath)
	} else {
		cfg, err = config.Parse(irisscan.ExampleConfig)
	}
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	env := Env(*envFlag)
	switch env {
	case DevEnv, LocalEnv, TestEnv, ProdEnv:
	default:
		return fmt.Errorf("invalid -env %q: want dev|local|test|prod", *envFlag)
	}
	if *newDB {
		if env == ProdEnv {
			return fmt.Errorf("-new-db drops the whole schema and is refused with -env prod")
		}
		if *healthCheck || *rebuildPods {
			return fmt.Errorf("-new-db only applies to the full run, not to this mode")
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	lg := newLogger(env, logLevel(env), cfg.ServiceName)

	// Isolated read-only paths: same config/logger/eth constructors as the
	// normal run, but they exit before storage and the indexing engine.
	if *healthCheck {
		return runHealthCheck(ctx, cfg, lg, *podFlag)
	}
	if *rebuildPods {
		return runRebuildPods(ctx, cfg, lg)
	}

	application, err := newApp(ctx, cfg, lg, *newDB)
	if err != nil {
		return err
	}
	defer application.Close()

	verifyCtx, cancelVerify := context.WithTimeout(ctx, 30*time.Second)
	defer cancelVerify()
	if err := application.eth.VerifyContractsCode(verifyCtx, nil); err != nil {
		return fmt.Errorf("contract code verification failed: %w", err)
	}

	lg.Info("contracts verified, starting indexer",
		"network", cfg.Network.Name,
		"chain_id", cfg.Network.ChainId,
		"start_block", cfg.Network.StartBlock,
		"rpc_providers", len(cfg.Network.RPCUrls),
		"ws_providers", len(cfg.Network.WSRPCUrls),
	)

	// Run the indexing engine and (when enabled) the read-only API in parallel.
	// Whichever finishes first cancels runCtx so the other shuts down gracefully;
	// a signal cancels ctx and both stop cleanly (exit 0).
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	// Rebuild the in-memory analytics ledger from the stored history — but only
	// once the consumer goroutine is reading the feed (the service never reads
	// the database itself, so the indexer hands it everything it already has).
	// On a fresh database this is a no-op and the backfill feeds the service as
	// it goes.
	analyticsDone, err := startAnalyticsConsumer(
		application.feed,
		application.analytics.Run,
		application.bootstrapAnalytics,
		func(err error) {
			application.logger.Error("analytics stopped", "error", err)
			cancelRun()
		},
	)
	if err != nil {
		return err
	}

	// Graceful shutdown: publishing stops with the engine, then the last window
	// is flushed and drained so the cards on disk match the ledger.
	defer func() {
		closeCtx, cancelClose := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelClose()
		if err := application.feed.Close(closeCtx); err != nil {
			application.logger.Error("analytics feed close", "error", err)
		}
		if err := <-analyticsDone; err != nil {
			application.logger.Error("analytics drain", "error", err)
		}
	}()

	// The venue oracle's refresh loop: it pins the head block and keeps the
	// reader's cache warm so the card and the valuation never fall back to one
	// eth_call per pod. It joins the shutdown select below through venueDone.
	venueDone := application.startVenueRefresh(runCtx)

	engineDone := make(chan error, 1)
	go func() { engineDone <- application.engine.Run(runCtx) }()

	var apiDone chan error
	if cfg.API.Enabled != nil && *cfg.API.Enabled {
		rps := 10.0
		if cfg.API.RateLimitRPS != nil {
			rps = *cfg.API.RateLimitRPS
		}
		burst := 20
		if cfg.API.RateLimitBurst != nil {
			burst = *cfg.API.RateLimitBurst
		}
		// Build token metadata for the API: address → symbol and address → decimals.
		// Keys are normalized to lowercase to match stored addresses.
		tokenSymbols := make(map[string]string, len(cfg.Tokens))
		tokenDecimals := make([]config.TokenConfig, 0, len(cfg.Tokens))
		for _, t := range cfg.Tokens {
			normalizedAddr := models.NormalizeAddress(t.Address)
			tokenSymbols[normalizedAddr] = t.Symbol
			// Create a copy with normalized address
			tokenDecimals = append(tokenDecimals, config.TokenConfig{
				Address:  normalizedAddr,
				Symbol:   t.Symbol,
				Decimals: t.Decimals,
			})
		}
		apiSrv := api.New(application.store, venueOracle{reader: application.venue}, api.Config{
			ServerName:             cfg.API.ServerName,
			Mode:                   ginRunMode(env),
			Address:                cfg.API.Address,
			SecretKey:              cfg.API.SecretKey,
			SSEInterval:            *cfg.API.SSEInterval,
			SSEMaxConnections:      cfg.API.SSEMaxConnections,
			SSEMaxConnectionsPerIP: cfg.API.SSEMaxConnectionsPerIP,
			MaxConcurrent:          cfg.API.MaxConcurrent,
			WriteTimeout:           cfg.API.WriteTimeout,
			Tokens:                 tokenDecimals,
			RateLimitRPS:           rps,
			RateLimitBurst:         burst,
			CORSOrigins:            cfg.API.CORSOrigins,
			TrustedProxies:         cfg.API.TrustedProxies,
			TrustedPlatform:        cfg.API.TrustedPlatform,
			AllowNoOrigin:          cfg.API.AllowNoOrigin,
			ReadTimeout:            cfg.API.ReadTimeout,
			IdleTimeout:            cfg.API.IdleTimeout,
			ShutdownTimeout:        cfg.API.ShutdownTimeout,
			// The card splits pod_health into observation sessions on a gap
			// greater than 2× this cadence — the same value the worker writes at.
			HealthSnapshotInterval: cfg.Indexer.HealthSnapshotInterval,
		}, int32(cfg.Network.ChainId), lg)
		apiDone = make(chan error, 1)
		go func() { apiDone <- apiSrv.ListenAndServe(runCtx) }()
	}

	select {
	case eerr := <-engineDone:
		cancelRun()
		if apiDone != nil {
			if aerr := <-apiDone; aerr != nil && eerr == nil {
				eerr = aerr
			}
		}
		if eerr != nil {
			return fmt.Errorf("engine: %w", eerr)
		}
		return nil
	case aerr := <-apiDone:
		cancelRun()
		eerr := <-engineDone
		if aerr != nil {
			return fmt.Errorf("api: %w", aerr)
		}
		if eerr != nil {
			return fmt.Errorf("engine: %w", eerr)
		}
		return nil
	case <-venueDone:
		// The refresh loop only closes this channel when its context is
		// cancelled, so this branch means the run context went away (a signal):
		// shut the engine and the API down the same way the other branches do.
		cancelRun()
		eerr := <-engineDone
		if apiDone != nil {
			if aerr := <-apiDone; aerr != nil && eerr == nil {
				eerr = aerr
			}
		}
		if eerr != nil {
			return fmt.Errorf("engine: %w", eerr)
		}
		return nil
	}
}

func logLevel(env Env) slog.Level {
	if env == ProdEnv {
		return slog.LevelInfo
	}
	return slog.LevelDebug
}

// envIsProd reports whether the environment is production. The dev/prod split
// (gin run mode, log format/level, template + asset loading) keys off this one
// predicate — business logic never branches on the environment.
func envIsProd(env Env) bool {
	return env == ProdEnv
}

// ginRunMode maps the environment onto the gin run mode string consumed by
// api.Config.Mode: production runs release (quiet), everything else debug.
func ginRunMode(env Env) string {
	if envIsProd(env) {
		return "release"
	}
	return "debug"
}

func newLogger(env Env, logLevel slog.Level, serviceName string) *slog.Logger {
	format := logging.FormatText
	if env == ProdEnv {
		format = logging.FormatJSON
	}

	return logging.New(os.Stdout, logging.Options{
		Level:       logLevel,
		Format:      format,
		AddSource:   env == LocalEnv || env == DevEnv,
		ServiceName: serviceName,
		Env:         string(env),
	})
}

type testDb struct {
	pool      *pgxpool.Pool
	container *testpostgres.PostgresContainer
}

func setupTestPostgres(ctx context.Context, cfg *config.PostgresConfig) (*testDb, error) {
	pgContainer, err := testpostgres.Run(
		context.TODO(),
		"postgres:16-alpine",
		testpostgres.WithDatabase(cfg.Database),
		testpostgres.WithUsername(cfg.User),
		testpostgres.WithPassword(cfg.Password),
		testpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, err
	}

	host, err := pgContainer.Host(ctx)
	if err != nil {
		return nil, err
	}

	port, err := pgContainer.MappedPort(ctx, fmt.Sprintf("%d", cfg.Port))
	if err != nil {
		return nil, err
	}

	connStr := "postgres://" + cfg.User + ":" + cfg.Password + "@" + host + ":" + port.Port() + "/" + cfg.Database + "?sslmode=" + cfg.SSLMode

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	// Same runner as the app: the init scripts used to be listed here (and
	// applied the .down.sql right after the .up.sql), which left this database
	// without any tables.
	migrations, err := migrationsFS()
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := postgres.New(pool).Migrate(ctx, migrations); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate test database: %w", err)
	}

	return &testDb{
		pool:      pool,
		container: pgContainer,
	}, nil
}

// newProtocolDecoder builds the production decoder configuration shared by
// backfill: all iris-core ABIs, roles from config and the
// strict UnknownError policy. AssumeEmitterPod is always false in production:
// pods do not emit their own logs (proven by the dry-run).
func newProtocolDecoder(
	cfg *config.Config,
	lg *slog.Logger,
	ts indexer.TimestampSource,
	assumeEmitterPod bool,
) (*indexer.Decoder, error) {
	primary, extras, err := loadABIs()
	if err != nil {
		return nil, err
	}
	return indexer.NewDecoder(indexer.DecoderConfig{
		ChainId:          int32(cfg.Network.ChainId),
		ABIJson:          primary,
		ExtraABI:         extras,
		Roles:            parseRolesIntoMap(cfg),
		AssumeEmitterPod: assumeEmitterPod,
		Unknown:          indexer.UnknownError, // unknown topic = signal to extend the ABI
		Logger:           lg,
	}, ts)
}

var abiFileNames = []string{
	"Iris.abi.json",
	"Pod.abi.json",
	"Blm.abi.json",
	"WhitelistBlm.abi.json",
	"AaveV3Adapter.abi.json",
	"MorphoBlueAdapter.abi.json",
	"Bundler3.abi.json",
	"EthereumGeneralAdapter1.abi.json",
}

// loadABIs reads the embedded ABI files: the first entry (Iris) becomes the
// primary ABI, the rest are returned as extras.
func loadABIs() (primary []byte, extras [][]byte, err error) {
	for i, name := range abiFileNames {
		raw, err := irisabi.ABIFiles.ReadFile(name)
		if err != nil {
			return nil, nil, fmt.Errorf("read embedded abi %s: %w", name, err)
		}
		if i == 0 {
			primary = raw
			continue
		}
		extras = append(extras, raw)
	}
	return primary, extras, nil
}

// protocolAddresses are the emitters the dry-run filters eth_getLogs by: every
// contract deployed from the iris-core sources. Excluded on purpose:
// multicall3 and timelock (not iris-core artifacts, their events are out of
// the position_events scope) plus external tokens/venue markets.
func protocolAddresses(cfg *config.Config) []common.Address {
	addrs := []common.Address{
		common.HexToAddress(cfg.Contracts.IrisCore),
		common.HexToAddress(cfg.Contracts.PodImpl),
		common.HexToAddress(cfg.Contracts.Blm),
		common.HexToAddress(cfg.Contracts.WhitelistBlm),
		common.HexToAddress(cfg.Contracts.Bundler3),
		common.HexToAddress(cfg.Contracts.GeneralAdapter),
	}
	for _, v := range cfg.Venues {
		addrs = append(addrs, common.HexToAddress(v.Adapter))
	}
	return addrs
}

func parseRolesIntoMap(cfg *config.Config) map[string]string {
	roles := map[string]string{
		cfg.Contracts.IrisCore:       indexer.RoleIris,
		cfg.Contracts.PodImpl:        indexer.RolePod,
		cfg.Contracts.Blm:            indexer.RoleBLM,
		cfg.Contracts.WhitelistBlm:   indexer.RoleBLM,
		cfg.Contracts.GeneralAdapter: indexer.RoleAdapter,
	}
	for _, v := range cfg.Venues {
		roles[v.Adapter] = indexer.RoleAdapter
	}
	return roles
}

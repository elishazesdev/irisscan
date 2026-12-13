package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	indexerpkg "github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"
)

// Engine owns the indexing loop: it glues an IndexerProvider (data source)
// to an IndexerStorage (cursor persistence), the historical backfill and the
// health worker.
type Engine struct {
	indexer *indexer
}

// Backfiller catches history up to the safe head (implementation —
// indexer.Backfill).
type Backfiller interface {
	Run(ctx context.Context) error
}

// EngineConfig holds the parameters of the indexer live loop.
type EngineConfig struct {
	// EndBlock > 0 selects backfill mode (env BACKFILL_END_BLOCK,
	// tests/debug): once the catch-up reaches the explicit boundary the loop
	// is not needed and the process waits for a signal.
	// EndBlock == 0 selects the production live mode: the loop
	// "catch up to safe head → sleep".
	EndBlock uint64
	// PollInterval is the pause between live loop iterations; 0 -> 6s.
	PollInterval time.Duration
	// Worker runs the health worker in a goroutine (nil → disabled, live only).
	Worker *indexerpkg.Worker
	Logger *slog.Logger
}

// defaultPollInterval is used when EngineConfig.PollInterval is not set.
const defaultPollInterval = 6 * time.Second

// New wires an Engine over the given provider, storage, backfill and worker.
// backfill may be nil (live path only, e.g. in tests).
func New(
	indexerProvider IndexerProvider,
	indexerStorage IndexerStorage,
	backfill Backfiller,
	cfg EngineConfig,
) *Engine {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultPollInterval
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Engine{
		indexer: newIndexer(indexerProvider, indexerStorage, backfill, cfg),
	}
}

// Run starts the indexing loop and blocks until ctx is canceled.
func (e *Engine) Run(ctx context.Context) error {
	return e.indexer.start(ctx)
}

// IndexerStorage reads the sync cursor the indexing loop resumes from.
type IndexerStorage interface {
	Cursor(ctx context.Context, chainID int32) (*models.Cursor, error)
}

// IndexerProvider supplies the batch reads the indexer consumes: loans,
// positions, position events, health snapshots and bond curve params.
type IndexerProvider interface {
	Loans(ctx context.Context, limit int) ([]models.Loan, error)
	LoanById(ctx context.Context, pod string) (*models.Loan, error)

	AllOpenPositions(ctx context.Context, limit int) ([]models.Position, error)
	AllHistoricalPositions(ctx context.Context, limit int) ([]models.Position, error)
	PositionById(ctx context.Context, pod string) (*models.Position, error)

	PositionEvents(ctx context.Context, pod string, limit int) ([]models.PositionEvent, error)
	Liquidations(ctx context.Context, limit int) ([]models.PositionEvent, error)
	AllPositionHealths(ctx context.Context, limit int) ([]models.PositionHealth, error)

	LiquidationCandidates(
		ctx context.Context,
		maxBondHealthFactor float64,
		nowUnix int64,
		limit int,
	) ([]models.PositionHealth, error)

	BlmParams(ctx context.Context, limit int) ([]models.BlmParam, error)
}

// indexer runs the backfill/live loop behind Engine.
type indexer struct {
	provider IndexerProvider
	storage  IndexerStorage
	backfill Backfiller
	cfg      EngineConfig
}

// newIndexer assembles an indexer from its dependencies.
func newIndexer(prv IndexerProvider, s IndexerStorage, bf Backfiller, cfg EngineConfig) *indexer {
	return &indexer{
		provider: prv,
		storage:  s,
		backfill: bf,
		cfg:      cfg,
	}
}

// start runs the indexing loop until ctx is canceled. Starting it from the
// constructor with context.TODO() would detach the workers from the caller's
// cancellation, so it is only invoked from Engine.Run.
func (i *indexer) start(ctx context.Context) error {
	if i.backfill == nil {
		<-ctx.Done()
		return nil
	}

	var workerDone <-chan error
	var cancelWorker func()
	if i.cfg.Worker != nil {
		wctx, cancel := context.WithCancel(ctx)
		cancelWorker = cancel
		ch := make(chan error, 1)
		workerDone = ch
		i.cfg.Logger.Info("health worker enabled",
			"interval", i.cfg.Worker.Interval(),
			"batch", i.cfg.Worker.BatchSize())
		go func() {
			defer func() {
				if r := recover(); r != nil {
					ch <- fmt.Errorf("health worker panic: %v", r)
				}
			}()
			ch <- i.cfg.Worker.Run(wctx)
		}()
	}

	err := i.drive(ctx, workerDone)
	if cancelWorker != nil {
		cancelWorker()
	}
	if err != nil {
		return err
	}
	if workerDone != nil {
		if werr := <-workerDone; werr != nil {
			return werr
		}
	}
	return nil
}

// drive is the main flow: catch-up, then the live loop.
func (i *indexer) drive(ctx context.Context, workerDone <-chan error) error {
	if err := i.backfill.Run(ctx); err != nil {
		if i.interrupted(ctx, err, "backfill") {
			return nil
		}
		return fmt.Errorf("backfill: %w", err)
	}

	if i.cfg.EndBlock > 0 {
		return waitDone(ctx, workerDone, i.cfg.Logger)
	}

	i.cfg.Logger.Info("live polling engaged", "poll_interval", i.cfg.PollInterval)

	for {
		select {
		case <-ctx.Done():
			return nil
		case werr := <-workerDone:
			if werr != nil {
				return fmt.Errorf("health worker: %w", werr)
			}
			return nil
		case <-time.After(i.cfg.PollInterval):
		}
		if ctx.Err() != nil {
			return nil
		}
		if err := i.backfill.Run(ctx); err != nil {
			if i.interrupted(ctx, err, "live poll") {
				return nil
			}
			return fmt.Errorf("live poll: %w", err)
		}
	}
}

// interrupted reports a signal-driven stop.
func (i *indexer) interrupted(ctx context.Context, err error, stage string) bool {
	if errors.Is(err, indexerpkg.ErrInterrupted) || ctx.Err() != nil {
		i.cfg.Logger.Info("interrupted by shutdown", "stage", stage, "error", err)
		return true
	}
	return false
}

// waitDone waits for ctx in backfill mode while also watching the worker
func waitDone(ctx context.Context, workerDone <-chan error, lg *slog.Logger) error {
	select {
	case <-ctx.Done():
		return nil
	case werr := <-workerDone:
		if werr != nil {
			return fmt.Errorf("health worker: %w", werr)
		}
		return nil
	}
}

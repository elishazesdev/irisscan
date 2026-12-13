package indexer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/venue"
	"github.com/elishazesdev/irisscan/internal/storage/postgres"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

const (
	// DefaultChunkSize / DefaultConfirmations are the default chunk size and
	// safe-head offset; overridden by the config (indexer.chunk_size / confirmations).
	DefaultChunkSize     = 2000
	DefaultConfirmations = 12
	// minChunkSize is the lower bound for auto-splitting a chunk on a provider
	// "block range" error.
	minChunkSize = 100
	// progressEveryBlocks is the interval of the backfill progress INFO log.
	progressEveryBlocks = 1000
)

type LogFetcher interface {
	FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error)
}

type HeadBackend interface {
	BlockNumber(ctx context.Context) (uint64, error)
}

type BackfillStore interface {
	Cursor(ctx context.Context, chainID int32) (*models.Cursor, error)
	InitCursor(ctx context.Context, chainID int32, block int64, hash []byte) error
	LoadPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodUpsert, error)
	Commit(ctx context.Context, prev, next models.Cursor, events []models.EventRow, pods []models.PodUpsert) error

	// Reorg rollback (see reorg.go): always called as a pair — RollbackTo
	// leaves the pods snapshot inconsistent until RebuildPods is called.
	RollbackTo(ctx context.Context, chainID int32, fromBlock int64, fromBlockHash []byte) error
	RebuildPods(ctx context.Context, chainID int32, reduce func(models.EventRow) (*models.PodUpsert, error)) (int, error)
	LastEventBlockAtOrBefore(ctx context.Context, chainID int32, upto int64) (block int64, hash []byte, ok bool, err error)

	// Config-event stream (migration 0004): written BEFORE the pods of the same
	// chunk so fee_eras covers a setFee and a take in one block; FeeAt reads it
	// back for the reducer's fee resolution.
	CommitConfigEvents(ctx context.Context, chainID int32, config []models.ConfigEvent, unrouted []models.UnroutedEvent) error
	FeeAt(ctx context.Context, chainID int32, block int64, logIndex int32) (models.FeeEra, bool, error)
}

// BackfillConfig holds the backfill tunables: chain, block range, chunking
// and the iris-core address filter.
type BackfillConfig struct {
	ChainID       int32
	DeployBlock   uint64
	EndBlock      uint64 // 0 = catch up to head-confirmations
	ChunkSize     uint64 // 0 -> DefaultChunkSize
	Confirmations uint64 // 0 -> DefaultConfirmations

	// Addresses MUST list ALL iris-core addresses: the filter is by address
	// only, without topics. The reason is a topic0 collision: SetAuthorization
	// exists both in IRIS and in Morpho Blue; a topic-only filter catches foreign
	// logs. An unknown topic under UnknownError
	// is a signal to extend the ABI, not to skip.
	Addresses []common.Address
}

// Backfill is the production backfill: cursor -> eth_getLogs chunks ->
// DecodeLogs -> pod event filter -> LoadPods -> ReduceChunk -> Commit. Stops
// cleanly on ctx: the chunk Commit is atomic, the cursor is never lost.
type Backfill struct {
	cfg     BackfillConfig
	logs    LogFetcher
	head    HeadBackend
	headers HeaderBackend
	decoder *Decoder
	reducer *Reducer
	store   BackfillStore
	logger  *slog.Logger

	// feed (optional) receives every committed chunk and every reorg so a
	// consumer above the indexer (analytics) never has to read the database.
	feed *Feed

	// DataEnabled is the forever-cache of Iris.isDataEnabled; an EnableData in
	// config_events invalidates it (nil = no cache wired, e.g. in tests).
	DataEnabled *venue.EnabledCache
}

// AttachFeed hands committed rows to a consumer through a Feed. It must be
// called before Run: publishing starts with the first chunk.
func (b *Backfill) AttachFeed(f *Feed) {
	b.feed = f
}

// NewBackfill builds a Backfill, substituting defaults for a zero chunk size,
// a zero confirmation depth and a nil logger.
func NewBackfill(
	cfg BackfillConfig,
	logs LogFetcher,
	head HeadBackend,
	headers HeaderBackend,
	decoder *Decoder,
	reducer *Reducer,
	store BackfillStore,
	logger *slog.Logger,
) *Backfill {
	if cfg.ChunkSize == 0 {
		cfg.ChunkSize = DefaultChunkSize
	}
	if cfg.Confirmations == 0 {
		cfg.Confirmations = DefaultConfirmations
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Backfill{
		cfg:     cfg,
		logs:    logs,
		head:    head,
		headers: headers,
		decoder: decoder,
		reducer: reducer,
		store:   store,
		logger:  logger,
	}
}

// ErrInterrupted marks a clean ctx stop during an iteration's network work.
// It differs from a fatal error: the engine maps it to a graceful exit 0
// ("interrupted by shutdown"), not to "context canceled -> exit 1".
var ErrInterrupted = errors.New("indexer: interrupted by shutdown")

// Run catches the chain up to min(EndBlock, head-confirmations) and returns
// nil once the cursor reaches the target. A ctx stop yields ErrInterrupted
// (graceful). Commit boundary: all guards run BEFORE processChunk, so after a
// stop signal no new chunk/transaction starts; if cancellation lands in the
// middle of Commit — the pgx transaction either fully committed or rolled
// back, and the cursor is consistent in both cases.
func (b *Backfill) Run(ctx context.Context) error {
	started := time.Now()
	chainID := b.cfg.ChainID

	// The reducer resolves a Take's fee from fee_eras (source = event) before
	// falling back to the subgraph — see Reducer.FeeLookup.
	b.reducer.FeeLookup = func(ev models.EventRow) (string, error) { return b.feeAt(ctx, ev) }

	cur, err := b.store.Cursor(ctx, chainID)
	if err != nil {
		if ctx.Err() != nil {
			return ErrInterrupted
		}
		return fmt.Errorf("read cursor: %w", err)
	}
	if cur == nil {
		// Bootstrap: the cursor is set to deployBlock, the first chunk starts at
		// deployBlock+1 (deploy-block logs are config events without a pod).
		if err := ctx.Err(); err != nil {
			return ErrInterrupted
		}
		hdr, err := b.headers.HeaderByNumber(ctx, new(big.Int).SetUint64(b.cfg.DeployBlock))
		if err != nil {
			return fmt.Errorf("header of deploy block %d: %w", b.cfg.DeployBlock, err)
		}
		hash := hdr.Hash().Bytes()
		if err := b.store.InitCursor(ctx, chainID, int64(b.cfg.DeployBlock), hash); err != nil {
			return fmt.Errorf("init cursor at deploy block %d: %w", b.cfg.DeployBlock, err)
		}
		cur = &models.Cursor{ChainID: chainID, LastBlock: int64(b.cfg.DeployBlock), Hash: hash}
		b.logger.Info("backfill cursor bootstrapped",
			"deploy_block", b.cfg.DeployBlock, "hash", hdr.Hash().Hex())
	}

	lastLogged := uint64(cur.LastBlock)
	for {
		// Guard BEFORE the iteration's network calls (and after each of them):
		// after the guard no chunk starts — Commit cannot begin on a stop signal
		// (see the doc on Run).
		if err := ctx.Err(); err != nil {
			b.logger.Info("backfill interrupted", "cursor", cur.LastBlock, "reason", err)
			return ErrInterrupted
		}

		// Light check of the cursor's parent hash before the iteration: on a
		// mismatch — reorg rollback (RollbackTo+RebuildPods) and re-reading from
		// the ancestor.
		fresh, err := handleReorg(ctx, b.store, b.headers, b.logger,
			b.cfg.ChainID, b.cfg.DeployBlock, *cur, b.reducer)
		if err != nil {
			if ctx.Err() != nil {
				b.logger.Info("backfill interrupted", "cursor", cur.LastBlock, "reason", ctx.Err())
				return ErrInterrupted
			}
			return fmt.Errorf("reorg check: %w", err)
		}

		// A rollback on THIS main path has to reach the feed as well: the
		// database has already lost the orphaned branch (RollbackTo +
		// RebuildPods), and a consumer that is not told keeps the rolled-back
		// state until the next restart. Only the second ErrReorg attempt inside
		// processChunk used to publish a marker; the beginning of every Run
		// iteration published nothing.
		if fresh.LastBlock != cur.LastBlock || !bytes.Equal(fresh.Hash, cur.Hash) {
			if b.feed != nil {
				if ferr := b.feed.PublishReorg(ctx, fresh.LastBlock+1); ferr != nil {
					return fmt.Errorf("publish reorg to feed: %w", ferr)
				}
			}
		}
		*cur = fresh

		if err := ctx.Err(); err != nil {
			b.logger.Info("backfill interrupted", "cursor", cur.LastBlock, "reason", err)
			return ErrInterrupted
		}
		head, err := b.head.BlockNumber(ctx)
		if err != nil {
			if ctx.Err() != nil {
				b.logger.Info("backfill interrupted", "cursor", cur.LastBlock, "reason", ctx.Err())
				return ErrInterrupted
			}
			return fmt.Errorf("current block: %w", err)
		}
		var safe uint64
		if head > b.cfg.Confirmations {
			safe = head - b.cfg.Confirmations
		}
		target := safe
		if b.cfg.EndBlock != 0 && b.cfg.EndBlock < target {
			target = b.cfg.EndBlock
		}
		if uint64(cur.LastBlock) >= target {
			b.logger.Info("backfill up to date",
				"cursor", cur.LastBlock, "target", target,
				"elapsed", time.Since(started).Round(time.Millisecond))
			return nil
		}

		wantEnd := uint64(cur.LastBlock) + b.cfg.ChunkSize
		if wantEnd > target {
			wantEnd = target
		}
		if err := b.processChunk(ctx, cur, wantEnd, &lastLogged, started); err != nil {
			if ctx.Err() != nil {
				// Clean stop mid-chunk: Commit either completed fully or was rolled
				// back by the transaction — the cursor is consistent.
				b.logger.Info("backfill interrupted", "cursor", cur.LastBlock, "reason", ctx.Err())
				return ErrInterrupted
			}
			return err
		}
	}
}

// processChunk handles one chunk [cur.LastBlock+1 .. wantEnd] with
// auto-splitting on a "block range" error and one retry on reorg.
func (b *Backfill) processChunk(
	ctx context.Context,
	cur *models.Cursor,
	wantEnd uint64,
	lastLogged *uint64,
	started time.Time,
) error {
	const maxReorgRetries = 1

	for attempt := 0; ; attempt++ {
		from := uint64(cur.LastBlock) + 1
		if from > wantEnd {
			return nil // chunk already committed (re-read after reorg)
		}

		rows, end, err := b.fetchChunk(ctx, from, wantEnd)
		if err != nil {
			return err
		}

		podRows, configRows, unroutedRows := RouteEvents(rows)
		// Claim/Claimable carry no pod but are part of the replayable
		// history: the ledger books the close split from them. They are
		// stored (and published) alongside the pod events, in chain order.
		stored := ReplayableEvents(rows)

		// Protocol configuration first: fee_eras must already contain this
		// chunk's setFee when a Take of the SAME block asks for its fee. Both
		// writes are idempotent, so a chunk re-read after a failure re-writes
		// the same rows, and RollbackTo removes them on a reorg.
		if err := b.store.CommitConfigEvents(ctx, b.cfg.ChainID,
			ToConfigEvents(configRows), ToUnroutedEvents(unroutedRows)); err != nil {
			return fmt.Errorf("commit config events %d..%d: %w", from, end, err)
		}
		if b.DataEnabled != nil && hasKind(configRows, "EnableData") {
			b.DataEnabled.Invalidate()
			b.logger.Info("isDataEnabled cache invalidated by EnableData", "from", from, "to", end)
		}
		if n := len(configRows) + len(unroutedRows); n > 0 {
			b.logger.Debug("config events routed",
				"config", len(configRows), "unrouted", len(unroutedRows),
				"from", from, "to", end)
		}

		prevPods, err := b.store.LoadPods(ctx, b.cfg.ChainID, CollectPods(podRows))
		if err != nil {
			return fmt.Errorf("load pods for chunk %d..%d: %w", from, end, err)
		}
		// RoutePod also carries Claim/Claimable — they must be STORED, and
		// CollectPods ignores their empty pod — but the state reducer folds the
		// pod lifecycle only (see ReducerEvents).
		touched, err := b.reducer.ReduceChunk(prevPods, ReducerEvents(podRows))
		if err != nil {
			return fmt.Errorf("reduce chunk %d..%d: %w", from, end, err)
		}
		pods := make([]models.PodUpsert, 0, len(touched))
		for _, p := range touched {
			pods = append(pods, p)
		}

		hdr, err := b.headers.HeaderByNumber(ctx, new(big.Int).SetUint64(end))
		if err != nil {
			return fmt.Errorf("header of chunk end %d: %w", end, err)
		}
		next := models.Cursor{ChainID: b.cfg.ChainID, LastBlock: int64(end), Hash: hdr.Hash().Bytes()}

		if err := b.store.Commit(ctx, *cur, next, stored, pods); err != nil {
			switch {
			case errors.Is(err, postgres.ErrReorg):
				if attempt >= maxReorgRetries {
					// Two attempts in a row hit the cursor — this is a reorg, not a
					// race: rollback to the common ancestor + rebuild pods, then
					// re-read the chunk from ancestor+1 (the single retry above is
					// race protection and stays).
					newCur, herr := handleReorg(ctx, b.store, b.headers, b.logger,
						b.cfg.ChainID, b.cfg.DeployBlock, *cur, b.reducer)
					if herr != nil {
						return fmt.Errorf("chunk %d..%d: reorg handling: %w", from, end, herr)
					}
					if newCur.LastBlock == cur.LastBlock && bytes.Equal(newCur.Hash, cur.Hash) {
						// The cursor is canonical — the mismatch is not explained by a
						// reorg (race/foreign writer): the error is fatal.
						return fmt.Errorf("reorg while committing chunk %d..%d after %d attempt(s): %w",
							from, end, attempt+1, err)
					}
					b.logger.Info("reorg rolled back, re-reading chunk",
						"from", from, "to", end,
						"new_cursor", newCur.LastBlock)
					// Everything >= newCur.LastBlock+1 was rolled back in the
					// database — tell the feed so its consumer can too.
					if b.feed != nil {
						if ferr := b.feed.PublishReorg(ctx, newCur.LastBlock+1); ferr != nil {
							return fmt.Errorf("publish reorg to feed: %w", ferr)
						}
					}
					*cur = newCur
					continue
				}
				b.logger.Warn("reorg detected, re-reading chunk",
					"from", from, "to", end, "attempt", attempt+1)
				fresh, cerr := b.store.Cursor(ctx, b.cfg.ChainID)
				if cerr != nil {
					return fmt.Errorf("re-read cursor after reorg: %w", cerr)
				}
				if fresh == nil {
					return fmt.Errorf("cursor disappeared after reorg: %w", postgres.ErrCursorNotInitialized)
				}
				*cur = *fresh
				continue
			default:
				return fmt.Errorf("commit chunk %d..%d: %w", from, end, err)
			}
		}

		*cur = next
		// Hand the committed rows to the consumer (analytics) — only after the
		// Commit succeeded, so the feed never carries rows the database does
		// not have.
		if b.feed != nil {
			if err := PublishRows(ctx, b.feed, stored); err != nil {
				return fmt.Errorf("publish chunk %d..%d to feed: %w", from, end, err)
			}
		}
		if uint64(cur.LastBlock)-*lastLogged >= progressEveryBlocks {
			b.logger.Info("backfill",
				"from", from, "to", cur.LastBlock,
				"rows", len(podRows), "pods", len(pods),
				"elapsed", time.Since(started).Round(time.Millisecond))
			*lastLogged = uint64(cur.LastBlock)
		} else {
			b.logger.Debug("backfill chunk committed",
				"from", from, "to", cur.LastBlock, "rows", len(podRows), "pods", len(pods))
		}
		return nil
	}
}

// fetchChunk: FilterLogs(iris-core addresses, no topics) -> DecodeLogs.
// Provider "block range" errors halve the chunk (down to minChunkSize); a
// decode error is fatal — the decoder message already carries block/logIndex/event.
func (b *Backfill) fetchChunk(ctx context.Context, from, wantEnd uint64) ([]models.EventRow, uint64, error) {
	size := wantEnd - from + 1
	for {
		end := from + size - 1
		q := ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(from),
			ToBlock:   new(big.Int).SetUint64(end),
			Addresses: b.cfg.Addresses,
		}
		logs, err := b.logs.FilterLogs(ctx, q)
		if err != nil {
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			if isBlockRangeError(err) && size/2 >= minChunkSize {
				b.logger.Warn("provider rejected block range, splitting chunk",
					"from", from, "size", size, "error", err)
				size /= 2
				continue
			}
			return nil, 0, fmt.Errorf("eth_getLogs %d..%d: %w", from, end, err)
		}
		ptrs := make([]*types.Log, len(logs))
		for i := range logs {
			ptrs[i] = &logs[i]
		}
		rows, err := b.decoder.DecodeLogs(ctx, ptrs)
		if err != nil {
			return nil, 0, fmt.Errorf("decode chunk %d..%d: %w", from, end, err)
		}
		return rows, end, nil
	}
}

// hasKind reports whether any row of the chunk carries the given event kind
// (exact name, case-insensitive).
func hasKind(rows []models.EventRow, kind string) bool {
	for _, r := range rows {
		if strings.EqualFold(strings.TrimSpace(r.Kind), kind) {
			return true
		}
	}
	return false
}

// errNoFeeEra means fee_eras has no era covering the Take yet — the Take
// predates the first SetFee the indexer has seen. The reducer then falls back
// to the subgraph with an explicit static_fallback=subgraph log.
var errNoFeeEra = errors.New("no fee era covers this Take")

// feeBPToWAD converts the contract's BP compact back to the WAD the pods.fee
// column stores: ConstantsLib.BP = 1e14, Iris.sol:288 (fee = uint16(newFee/BP)).
var feeBPToWAD = new(big.Int).Exp(big.NewInt(10), big.NewInt(14), nil)

// feeAt resolves the protocol fee of a Take from fee_eras — the Take's own
// (block, logIndex) pair, so a setFee in the same block wins only if it comes
// first. Source of the value: event.
func (b *Backfill) feeAt(ctx context.Context, ev models.EventRow) (string, error) {
	era, ok, err := b.store.FeeAt(ctx, b.cfg.ChainID, ev.BlockNumber, ev.LogIndex)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errNoFeeEra
	}
	wad := new(big.Int).SetInt64(int64(era.FeeBP))
	return wad.Mul(wad, feeBPToWAD).String(), nil
}

// isBlockRangeError reports that the provider refused too large a block
// range (wording differs between providers).
func isBlockRangeError(err error) bool {
	m := strings.ToLower(err.Error())
	for _, s := range []string{"block range", "too many blocks", "range too large", "exceeds max block"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func kindCounts(rows []models.EventRow) map[string]int {
	out := make(map[string]int)
	for _, r := range rows {
		out[strings.ToLower(r.Kind)]++
	}
	return out
}

// LoanByIDFunc is the GraphQL LoanById query (see irisapi.Client.LoanById).
type LoanByIDFunc func(ctx context.Context, pod string) (*models.Loan, error)

// NewLoanStaticsLookup builds Reducer.StaticsLookup: it fetches the loan from
// the subgraph by pod and returns the full TakeArgs. This is how fields absent
// from the Take event are recovered: fee (Iris state) — mandatory, the rest are
// taken as-is from the Loan model. A GraphQL error is wrapped by the reducer
// into the take error text (current behavior of reducer.takeArgs) and fails the
// chunk — silently zero-filling would distort the pod's statics.
func NewLoanStaticsLookup(ctx context.Context, loanByID LoanByIDFunc) func(string) (*TakeArgs, error) {
	return func(pod string) (*TakeArgs, error) {
		loan, err := loanByID(ctx, pod)
		if err != nil {
			return nil, err
		}
		return TakeArgsFromLoan(loan), nil
	}
}

// TakeArgsFromLoan assembles TakeArgs from the GraphQL Loan model (loan_by_id
// selects all needed fields: fee, venueBitmap, rates, tokens, terms).
func TakeArgsFromLoan(l *models.Loan) *TakeArgs {
	return &TakeArgs{
		Pod:             l.Pod,
		Borrower:        l.Borrower,
		Solver:          l.Solver,
		CollateralToken: l.CollateralToken.Address,
		DebtToken:       l.DebtToken.Address,
		Maturity:        strconv.FormatInt(int64(l.Maturity), 10),
		Duration:        strconv.FormatInt(int64(l.Duration), 10),
		OverduePeriod:   strconv.FormatInt(int64(l.OverduePeriod), 10),
		FixedRate:       l.FixedRate,
		OverdueRate:     l.OverdueRate,
		BondLltv:        l.BondLltv,
		Fee:             l.Fee,
		VenueBitmap:     l.VenueBitmap,
	}
}

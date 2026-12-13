package analytics

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/balance/ledger"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/venue"

	"github.com/ethereum/go-ethereum/common"
)

// Sink persists the computed card data. It is the only database dependency of
// the layer — and it belongs to the analytics service, never to the ledger or
// to the iris business package (those stay pure and only expose read methods).
//
// Implemented by *postgres.Database.
type Sink interface {
	// SavePodCard upserts one pod's analytics and upserts the postings it is
	// handed — the delta the service has not written yet, not the whole list.
	// Removing postings is DeletePodCard's job.
	SavePodCard(ctx context.Context, chainID int32, card models.PodAnalytics, entries []models.PodEntry) error
	// DeletePodCard drops a pod that no longer exists after a rollback.
	DeletePodCard(ctx context.Context, chainID int32, pod string) error
}

// Config wires a Service.
type Config struct {
	// ChainID of the indexed chain (keys of the persisted rows).
	ChainID int32
	// Sink persists the computed cards.
	Sink Sink
	// Enricher resolves the two values a Take event does not carry
	// (production: ChainEnricher over the fork/mainnet node).
	Enricher TakeEnricher
	// FeeRecipientAt resolves the protocol fee recipient for a BLOCK from the
	// SetFeeRecipient timeline (V6.2). nil → no recipient anywhere: every
	// claimable stays in 2120_Iris_Claimable_Pool.
	FeeRecipientAt func(block uint64) string
	// Logger (optional) → slog.Default().
	Logger *slog.Logger
}

// Service is the layer above the indexer: it replays the event stream into an
// in-memory ledger (ledger.Engine + the iris business package) and persists
// what a loan card needs — state, settlement metrics and the postings.
//
// It never reads the database for input: events arrive through the indexer's
// Feed, batched by time. On shutdown the feed closes its channel and Run
// returns after the last batch has been applied and written.
type Service struct {
	chainID int32
	sink    Sink
	logger  *slog.Logger
	conv    *Converter
	// enricher is kept beside the converter so a batch can be prewarmed in one
	// round trip before any row is converted (see TakeEnricher.Prewarm).
	enricher TakeEnricher

	proc   *iris.Processor
	engine *ledger.Engine
	store  *iris.Store

	// keys maps a pod onto the event keys that produced its postings. It is
	// bounded: only the keys inside eventRetentionBlocks are kept, plus the
	// newest key below that window (the floor a reorg needs to recompute
	// state_block). The full entry list lives in entryIDs, not here.
	keys map[string][]iris.EventKey
	// entryIDs is the append-only list of ledger entry ids a pod's card is
	// built from — the authoritative, O(1) replacement for rebuilding the list
	// from every event key on each save (which was O(n²) over a batch stream).
	// Reorged originals stay in it: they are the half of the audit chain the
	// reversal links back to.
	entryIDs map[string][]int
	// persisted counts the entry ids of a pod already written to the sink, so
	// each save only ships the delta instead of rewriting the whole table.
	persisted map[string]int
	// lastBlock is the block of the last event applied to a pod (provenance).
	lastBlock map[string]int64
	// prunedTo is the highest cutoff already applied to the indexes (monotonic,
	// so a reorg that moves the head backwards never un-prunes anything).
	prunedTo uint64
}

// eventRetentionBlocks is how far behind the head the replay indexes keep
// their history. It has to cover the indexer's reorg window (128 blocks, see
// indexer.reorgWindow) with a wide margin: a pruned key would make the store
// forget it already applied an event. Everything older can never be re-read or
// rolled back, so its undo records and event index are pure memory growth.
const eventRetentionBlocks = 1024

// New builds a Service over a fresh ledger.
func New(cfg Config) (*Service, error) {
	if cfg.Sink == nil {
		return nil, fmt.Errorf("analytics: sink is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	store := iris.NewStore()
	engine, err := iris.NewEngine()
	if err != nil {
		return nil, fmt.Errorf("analytics: create engine: %w", err)
	}
	proc, err := iris.NewProcessor(iris.Config{
		Engine:         engine,
		Store:          store,
		ChainID:        uint64(cfg.ChainID),
		FeeRecipientAt: cfg.FeeRecipientAt,
	})
	if err != nil {
		return nil, fmt.Errorf("analytics: create processor: %w", err)
	}

	return &Service{
		chainID:   cfg.ChainID,
		sink:      cfg.Sink,
		logger:    cfg.Logger,
		conv:      NewConverter(cfg.Enricher),
		enricher:  cfg.Enricher,
		proc:      proc,
		engine:    engine,
		store:     store,
		keys:      make(map[string][]iris.EventKey),
		entryIDs:  make(map[string][]int),
		persisted: make(map[string]int),
		lastBlock: make(map[string]int64),
	}, nil
}

// Run consumes batches until the feed closes its channel or ctx is canceled.
// Every batch is applied and written synchronously, so a clean channel close
// means the ledger and the database agree.
func (s *Service) Run(ctx context.Context, in <-chan indexer.Batch) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case b, ok := <-in:
			if !ok {
				return nil
			}
			if err := s.Apply(ctx, b); err != nil {
				return err
			}
		}
	}
}

// VenueOracle is what the ledger-wide valuation needs from the venue reader:
// the indices themselves plus the chunked prewarm that keeps Reader.Indices off
// its per-pod aggregate3 fallback. It is declared here, on the consumer side,
// so a test can fake the whole thing without importing the reader.
type VenueOracle interface {
	iris.IndicesProvider
	// Refresh pins the reader to block and fills its cache for the given pods
	// in chunks; the per-item failures it returns are logged, never fatal.
	Refresh(ctx context.Context, block int64, pods []venue.PodState) []*venue.ItemError
	// Head is the block the reader is pinned to; 0 means "never refreshed".
	Head() int64
}

// BalancesAt is the valuation entry point of the service: it prewarms the
// venue oracle for every live pod at the oracle's pinned block and only then
// runs the ledger-wide virtual accrual (iris.Processor.BalancesAt).
//
// The prewarm is a precondition, not an optimisation: Reader.Indices falls
// back to its own aggregate3 on a cache miss, so an unprewarmed call would cost
// one eth_call per pod. An oracle that was never pinned (Head() == 0) is
// therefore rejected outright — the refresh loop is what pins it, and valuing
// against an unpinned "latest" would mix blocks anyway.
//
// This is the narrow accessor that makes BalancesAt reachable from outside the
// package (proc/engine/store stay private). It does NOT start running valuation
// in production: nothing in cmd/irisscan calls it yet.
func (s *Service) BalancesAt(
	ctx context.Context,
	ts time.Time,
	oracle VenueOracle,
	includeResidual bool,
) (ledger.TrialBalance, error) {
	if oracle == nil {
		return nil, fmt.Errorf("analytics: venue oracle is required")
	}
	block := oracle.Head()
	if block <= 0 {
		return nil, fmt.Errorf("analytics: venue oracle is not pinned to a block — start the refresh loop before valuing")
	}
	for _, e := range oracle.Refresh(ctx, block, s.podStates()) {
		s.logger.Warn("venue prewarm failed", "error", e)
	}
	return s.proc.BalancesAt(ctx, ts, oracle, includeResidual)
}

// podStates is the ledger's live pods as venue read requests — the same set
// BalancesAt iterates, so the prewarm covers exactly the reads that follow.
func (s *Service) podStates() []venue.PodState {
	pods := s.store.Pods()
	out := make([]venue.PodState, 0, len(pods))
	for _, pod := range pods {
		loan, pos, ok := s.store.Pod(pod)
		if !ok || pos == nil {
			continue
		}
		out = append(out, venue.PodStateFromIris(pod, loan, *pos))
	}
	return out
}

// Apply replays one batch and persists every pod it touched.
func (s *Service) Apply(ctx context.Context, b indexer.Batch) error {
	if b.ReorgFrom > 0 {
		return s.applyReorg(ctx, b.ReorgFrom)
	}
	if len(b.Events) == 0 {
		return nil
	}

	// Resolve the two Take values for the whole batch in one round trip before
	// touching a single row: a per-pod burst here starves the shared RPC pool.
	// A failure here is deliberately NOT fatal — TakeInfo retries per row while
	// the batch converts, and rows that still fail are dead-lettered below
	// instead of taking the indexer down with them.
	if s.enricher != nil {
		if err := s.enricher.Prewarm(ctx, b.Events); err != nil {
			s.logger.Error("analytics prewarm failed, falling back to per-row enrichment",
				"block", b.Events[0].BlockNumber, "error", err)
		}
	}

	groups := s.groupTxs(b.Events)

	touched := make(map[string]struct{}, len(groups))
	var maxBlock uint64
	for _, g := range groups {
		tx, err := s.convertTx(ctx, g)
		if err != nil {
			s.deadLetter(g, err)
			continue
		}
		if err := s.proc.ProcessTx(ctx, tx); err != nil {
			if errors.Is(err, iris.ErrDuplicateTx) {
				// The row was already applied (a re-read after a cursor race):
				// nothing changed, so nothing is re-persisted.
				continue
			}
			s.deadLetter(g, fmt.Errorf("replay block %d (%s): %w", tx.BlockNumber, txSignature(tx), err))
			continue
		}
		for _, row := range g.rows {
			if uint64(row.BlockNumber) > maxBlock {
				maxBlock = uint64(row.BlockNumber)
			}
			if row.Pod == "" {
				continue // Claim/Claimable: booked, but not attributable to a pod
			}
			key := iris.EventKey{BlockNumber: uint64(row.BlockNumber), LogIndex: uint(row.LogIndex)}
			s.keys[row.Pod] = append(s.keys[row.Pod], key)
			s.lastBlock[row.Pod] = row.BlockNumber
			// The ids are read right after the batch is booked, while the key is
			// still inside the retention window — from then on the pod carries
			// them itself and never has to walk its keys again.
			if ids := s.store.EntryIDs(key); len(ids) > 0 {
				s.entryIDs[row.Pod] = append(s.entryIDs[row.Pod], ids...)
			}
			touched[row.Pod] = struct{}{}
		}
	}

	for pod := range touched {
		if err := s.savePod(ctx, pod); err != nil {
			return err
		}
	}

	// Bound the replay indexes once the head has moved past the retention
	// window (see eventRetentionBlocks).
	if maxBlock > eventRetentionBlocks {
		if cutoff := maxBlock - eventRetentionBlocks; cutoff > s.prunedTo {
			s.prune(cutoff)
			s.prunedTo = cutoff
		}
	}
	return nil
}

// prune shrinks the replay indexes to the retention window: the store drops
// undo records and event keys it can no longer roll back, and every pod keeps
// only its in-window keys plus the newest key below the window. That floor is
// what lets a reorg recompute state_block for a pod whose remaining events are
// older than the window.
func (s *Service) prune(cutoff uint64) {
	s.store.PruneEvents(cutoff)
	for pod, keys := range s.keys {
		// keys are in chain order, so the first index at or above the cutoff
		// splits them into "below" and "inside" in one binary search.
		i := sort.Search(len(keys), func(i int) bool { return keys[i].BlockNumber >= cutoff })
		if i <= 1 {
			continue // nothing below the window, or only the floor itself
		}
		kept := make([]iris.EventKey, 0, len(keys)-i+1)
		kept = append(kept, keys[i-1]) // the floor: newest key below the cutoff
		kept = append(kept, keys[i:]...)
		s.keys[pod] = kept
	}
}

// applyReorg rolls the ledger back to the state before fromBlock and rewrites
// every pod whose postings changed — the ledger-side counterpart of the
// indexer's RollbackTo + RebuildPods.
func (s *Service) applyReorg(ctx context.Context, fromBlock int64) error {
	reversed, err := s.proc.Reorg(ctx, uint64(fromBlock), time.Now(), "indexer reorg")
	if err != nil {
		return fmt.Errorf("reorg from %d: %w", fromBlock, err)
	}
	s.logger.Warn("analytics rolled back", "from_block", fromBlock, "reversed_entries", reversed)

	// The reversals just booked belong to the pods whose entries they undo;
	// draining them here is what puts the audit link (reversal -> original)
	// into pod_entries instead of leaving it in memory.
	reversals := s.store.DrainReversals()

	affected := make(map[string]struct{})
	for pod, keys := range s.keys {
		kept := keys[:0]
		for _, k := range keys {
			if k.BlockNumber >= uint64(fromBlock) {
				continue
			}
			kept = append(kept, k)
		}
		if len(kept) != len(keys) {
			s.keys[pod] = kept
			affected[pod] = struct{}{}
		}
		// state_block provenance: the block of the pod's LAST LIVE event, which
		// is exactly what pods.state_block holds after RebuildPods. Deleting the
		// value (the old behaviour) made savePod write StateBlock: 0.
		if len(kept) > 0 {
			s.lastBlock[pod] = int64(kept[len(kept)-1].BlockNumber)
		} else {
			delete(s.lastBlock, pod)
		}
	}
	for pod := range reversals {
		affected[pod] = struct{}{}
	}
	for pod := range affected {
		// The originals stay in entryIDs — they are the target the reversal
		// points at — only the reversal ids are new.
		s.entryIDs[pod] = append(s.entryIDs[pod], reversals[pod]...)
		if err := s.savePod(ctx, pod); err != nil {
			return err
		}
	}
	return nil
}

// savePod writes the current ledger state of one pod: analytics + postings.
func (s *Service) savePod(ctx context.Context, pod string) error {
	loan, pos, ok := s.store.Pod(pod)
	if !ok {
		// Rolled back out of existence (its Take was on the removed branch).
		delete(s.keys, pod)
		delete(s.entryIDs, pod)
		delete(s.persisted, pod)
		delete(s.lastBlock, pod)
		return s.sink.DeletePodCard(ctx, s.chainID, pod)
	}

	settlement, err := iris.SettleLegs(loan, *pos, pos.LastUpdate)
	if err != nil {
		return fmt.Errorf("SettleLegs(%s): %w", pod, err)
	}
	healthy, err := iris.IsHealthyBond(loan, *pos)
	if err != nil {
		return fmt.Errorf("IsHealthyBond(%s): %w", pod, err)
	}

	// Only the postings that are not on disk yet. Entries are immutable, so an
	// upsert of the delta replaces the previous "delete everything + insert
	// everything", which cost O(n) writes per batch and O(n²) over a run — and
	// it is what keeps the reorged originals (the half of the audit chain the
	// reversal points at) in pod_entries instead of rewriting them away.
	ids := s.entryIDs[pod]
	done := s.persisted[pod]
	if done > len(ids) {
		done = 0 // defensive: the list shrank under us, rewrite it whole
	}
	fresh := ids[done:]
	entries := make([]models.PodEntry, 0, len(fresh))
	for _, id := range fresh {
		entry, found := s.engine.EntryByID(id)
		if !found {
			continue
		}
		entries = append(entries, podEntry(s.chainID, pod, entry))
	}

	venueID := int16(pos.VenueID)
	var venueData *string
	if pos.Data != nil {
		s := "0x" + hex.EncodeToString(pos.Data)
		venueData = &s
	}

	card := models.PodAnalytics{
		ChainID: s.chainID,
		Pod:     pod,

		Collateral:      bigStr(pos.Collateral),
		Debt:            bigStr(pos.Debt),
		Bond:            bigStr(pos.Bond),
		BondRequirement: bigStr(pos.BondRequirement),
		FixedLeg:        bigStr(pos.FixedLeg),
		FloatingLeg:     bigStr(pos.FloatingLeg),
		Surplus:         bigStr(pos.Surplus),
		CollateralIndex: bigStr(pos.CollateralIndex),
		DebtIndex:       bigStr(pos.DebtIndex),
		LastUpdate:      int64(pos.LastUpdate),
		VenueID:         &venueID,
		VenueData:       venueData,

		Residual:              bigStr(settlement.Residual),
		Net:                   bigStr(settlement.Net),
		PerformanceFee:        bigStr(settlement.PerformanceFee),
		SurplusFee:            bigStr(settlement.SurplusFee),
		ClaimSolverDebt:       bigStr(settlement.ClaimSolverDebt),
		ClaimFeeDebt:          bigStr(settlement.ClaimFeeDebt),
		ClaimSolverCollateral: bigStr(settlement.ClaimSolverCollat),
		ClaimFeeCollateral:    bigStr(settlement.ClaimFeeCollat),

		BondHealthy: healthy,

		StateBlock: s.lastBlock[pod],
		EntryCount: len(ids),
	}
	if err := s.sink.SavePodCard(ctx, s.chainID, card, entries); err != nil {
		return fmt.Errorf("save card of %s: %w", pod, err)
	}
	// Only advance once the write is durable, so a failed save is retried whole.
	s.persisted[pod] = len(ids)
	return nil
}

// txGroup is one transaction of a batch: its chain coordinates plus the rows
// it came from. The typed iris.Tx is built separately by convertTx, so a row
// that fails to convert can still be dead-lettered with its transaction.
type txGroup struct {
	block  uint64
	txHash string
	rows   []models.EventRow
}

// groupTxs splits a batch into transactions in chain order. Rows of one
// transaction are always contiguous (log indices are block-wide), and a batch
// never splits a transaction — the feed publishes in whole-transaction units.
// Conversion is deliberately NOT done here: it can fail on a single malformed
// row, and the failure has to be attributable to one transaction.
func (s *Service) groupTxs(rows []models.EventRow) []txGroup {
	type key struct {
		block  uint64
		txHash string
	}
	var order []key
	grouped := map[key][]models.EventRow{}
	// The position of a transaction inside its block: rows arrive ordered, so
	// the first row of a group carries the lowest log index. Kept out of the
	// key itself — a mutated key would no longer find its own group.
	firstLog := map[key]uint64{}

	for _, row := range rows {
		k := key{block: uint64(row.BlockNumber), txHash: hex0x(row.TxHash)}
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

	out := make([]txGroup, 0, len(order))
	for _, k := range order {
		out = append(out, txGroup{block: k.block, txHash: k.txHash, rows: grouped[k]})
	}
	return out
}

// convertTx turns the stored rows of one transaction into the typed iris.Tx
// the processor replays. Every failure (malformed payload, unresolved Take)
// is returned so the caller can dead-letter the whole transaction.
func (s *Service) convertTx(ctx context.Context, g txGroup) (iris.Tx, error) {
	tx := iris.Tx{
		ChainID:        uint64(s.chainID),
		BlockNumber:    g.block,
		BlockTimestamp: uint64(g.rows[0].Timestamp),
		TxHash:         g.txHash,
	}
	for _, row := range g.rows {
		ev, err := s.conv.Event(ctx, row)
		if err != nil {
			return iris.Tx{}, fmt.Errorf("convert %s @%d/%d: %w", row.Kind, row.BlockNumber, row.LogIndex, err)
		}
		tx.Events = append(tx.Events, ev)
	}
	sort.Slice(tx.Events, func(i, j int) bool { return tx.Events[i].LogIndex < tx.Events[j].LogIndex })
	return tx, nil
}

// deadLetter quarantines one transaction the replay could not apply: the row
// is logged with everything needed to find it again and the batch continues.
// A single unrecoverable row must never stop the indexer — returning the error
// used to cancel runCtx and shut the whole process down. The rows stay in
// position_events, so a restart replays them once more.
func (s *Service) deadLetter(g txGroup, err error) {
	if len(g.rows) == 0 {
		return
	}
	kinds := make([]string, 0, len(g.rows))
	for _, r := range g.rows {
		kinds = append(kinds, r.Kind)
	}
	s.logger.Error("analytics dead-letter",
		"block", g.block,
		"tx", g.txHash,
		"log_index", g.rows[0].LogIndex,
		"pod", g.rows[0].Pod,
		"kinds", strings.Join(kinds, ","),
		"error", err,
	)
}

// podEntry flattens a ledger entry into its storage row.
func podEntry(chainID int32, pod string, e ledger.Entry) models.PodEntry {
	lines := make([]models.PodEntryLine, 0, len(e.Lines))
	for _, l := range e.Lines {
		amount := "0"
		if l.Amount != nil {
			amount = l.Amount.String()
		}
		lines = append(lines, models.PodEntryLine{
			Account: string(l.Account),
			Asset:   string(l.Asset),
			IsDebit: l.IsDebit,
			Amount:  amount,
		})
	}
	return models.PodEntry{
		ChainID:         chainID,
		Pod:             pod,
		EntryID:         e.ID,
		BlockNumber:     int64(e.Event.Block),
		LogIndex:        int32(e.Event.LogIndex),
		TxHash:          common.HexToHash(e.Event.TxHash).Bytes(),
		EventType:       e.Event.EventType,
		Ts:              e.Ts,
		IdempotencyKey:  e.IdempotencyKey,
		Descr:           e.Desc,
		ReversesEntryID: e.ReversesEntryID,
		Lines:           lines,
	}
}

// txSignature lists the events of one transaction for error messages.
func txSignature(tx iris.Tx) string {
	parts := make([]string, 0, len(tx.Events))
	for _, e := range tx.Events {
		parts = append(parts, fmt.Sprintf("%d:%s", e.LogIndex, e.Kind))
	}
	return strings.Join(parts, ",")
}

func bigStr(v *big.Int) string {
	if v == nil {
		return "0"
	}
	return v.String()
}

func hex0x(b []byte) string { return "0x" + hex.EncodeToString(b) }

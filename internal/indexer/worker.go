package indexer

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"
	"github.com/elishazesdev/irisscan/internal/provider/venue"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

const (
	// DefaultHealthInterval/DefaultSnapshotInterval/DefaultHealthBatchSize/
	// DefaultMaxBondHealthFactor are the defaults (duplicated in config.Parse).
	DefaultHealthInterval      = 60 * time.Second
	DefaultSnapshotInterval    = 60 * time.Second
	DefaultHealthBatchSize     = 20
	DefaultMaxBondHealthFactor = 1.05
	// podViewCalls is the number of view calls per pod in a batch (getPosition,
	// getLoan, accrueLegsView, indices, price, lltv, positionAssets); Blm
	// slope/intercept are above, at the chunk level. It mirrors venue.PodViewLabels.
	podViewCalls = 7
)

type HealthStore interface {
	AllNonResolved(ctx context.Context, chainID int32) ([]models.PodUpsert, error)
	UpsertPodHealth(ctx context.Context, rows []models.PodHealth) error
	// UpsertVenueState writes the latest venue snapshot (latest-only by PK).
	UpsertVenueState(ctx context.Context, rows []models.VenueStateLatest) error
	// UpsertMarketRegistry writes the markets seen in this cycle.
	UpsertMarketRegistry(ctx context.Context, rows []models.MarketRegistry) error
	// PrunePodHealth deletes pod_health rows older than olderThanDays and
	// returns how many were removed (retention; 0 days = no-op).
	PrunePodHealth(ctx context.Context, olderThanDays int) (int64, error)
}

type HealthSource interface {
	VenueLiquidatedByPod(ctx context.Context) (map[string]bool, error)
}

type CallRunner interface {
	Aggregate3(ctx context.Context, calls []multicall.Call, blockNumber *big.Int) ([]multicall.Result, error)
}

type WorkerConfig struct {
	ChainID             int32
	HealthInterval      time.Duration // tick; 0 -> 60s
	SnapshotInterval    time.Duration // snapshot write; 0 -> 60s
	BatchSize           int           // pods per aggregate3; 0 -> 20
	MaxBondHealthFactor float64       // candidate threshold; 0 -> 1.05
	Iris                common.Address
	Blm                 common.Address
	// Venues is the shared venue/ABI registry (internal/provider/venue): it
	// resolves venue_id -> adapter address + ABI and owns the Iris/Blm ABIs,
	// so this package neither loads ABIs nor matches venue names.
	Venues *venue.Registry
	// PodHealthRetentionDays is how long pod_health snapshots are kept before
	// pruning; 0 disables pruning (indexer.pod_health_retention_days).
	PodHealthRetentionDays int
	// HealthRetentionInterval is how often pruning runs inside the cycle,
	// measured from the previous prune; 0 -> 1h (indexer.health_retention_interval).
	HealthRetentionInterval time.Duration
	// DataEnabled is the shared forever-cache of Iris.isDataEnabled: one call
	// per MARKET (never per pod), invalidated by EnableData in config_events.
	// nil disables the check (market_enabled stays NULL).
	DataEnabled *venue.EnabledCache
}

// Worker periodically takes live chain snapshots of non-resolved pods and
// writes them to pod_health.
type Worker struct {
	cfg      WorkerConfig
	store    HealthStore
	calls    CallRunner
	headers  HeaderBackend
	source   HealthSource
	logger   *slog.Logger
	venues   *venue.Registry
	irisABI  abi.ABI
	blmABI   abi.ABI
	maxHFRat *big.Rat

	// dataEnabled is the shared isDataEnabled cache (nil = disabled).
	dataEnabled *venue.EnabledCache

	lastSnapshot  time.Time
	lastRetention time.Time
}

// healthPosition/healthLoan mirror the ABI field order of Position/Loan
// (IIris.sol:4-31); a mirror of chainPosition/chainLoan from
// cmd/irisscan/healthcheck.go (same contract, different package — the
// duplication is documented).
type healthPosition struct {
	Collateral      *big.Int `json:"collateral"`
	Debt            *big.Int `json:"debt"`
	Bond            *big.Int `json:"bond"`
	BondRequirement *big.Int `json:"bondRequirement"`
	CollateralIndex *big.Int `json:"collateralIndex"`
	DebtIndex       *big.Int `json:"debtIndex"`
	FixedLeg        *big.Int `json:"fixedLeg"`
	FloatingLeg     *big.Int `json:"floatingLeg"`
	Surplus         *big.Int `json:"surplus"`
	LastUpdate      uint32   `json:"lastUpdate"`
	VenueID         uint8    `json:"venueId"`
	Data            []byte   `json:"data"`
}

type healthLoan struct {
	Borrower        common.Address `json:"borrower"`
	Solver          common.Address `json:"solver"`
	CollateralToken common.Address `json:"collateralToken"`
	DebtToken       common.Address `json:"debtToken"`
	VenueBitmap     *big.Int       `json:"venueBitmap"`
	Maturity        uint32         `json:"maturity"`
	OverduePeriod   uint32         `json:"overduePeriod"`
	FixedRate       uint16         `json:"fixedRate"`
	OverdueRate     uint16         `json:"overdueRate"`
	BondLltv        uint16         `json:"bondLltv"`
	Fee             uint16         `json:"fee"`
}

func NewWorker(
	cfg WorkerConfig,
	store HealthStore,
	calls CallRunner,
	headers HeaderBackend,
	source HealthSource,
	logger *slog.Logger,
) (*Worker, error) {
	if cfg.HealthInterval <= 0 {
		cfg.HealthInterval = DefaultHealthInterval
	}
	if cfg.SnapshotInterval <= 0 {
		cfg.SnapshotInterval = DefaultSnapshotInterval
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = DefaultHealthBatchSize
	}
	if cfg.MaxBondHealthFactor <= 0 {
		cfg.MaxBondHealthFactor = DefaultMaxBondHealthFactor
	}
	if cfg.HealthRetentionInterval <= 0 {
		cfg.HealthRetentionInterval = time.Hour
	}
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Venues == nil {
		return nil, fmt.Errorf("indexer: venue registry is required")
	}

	return &Worker{
		cfg:         cfg,
		store:       store,
		calls:       calls,
		headers:     headers,
		source:      source,
		logger:      logger,
		venues:      cfg.Venues,
		irisABI:     cfg.Venues.IrisABI(),
		blmABI:      cfg.Venues.BlmABI(),
		maxHFRat:    new(big.Rat).SetFloat64(cfg.MaxBondHealthFactor),
		dataEnabled: cfg.DataEnabled,
	}, nil
}

func (w *Worker) Interval() time.Duration {
	return w.cfg.HealthInterval
}

func (w *Worker) BatchSize() int {
	return w.cfg.BatchSize
}

// Run is the tick loop: the first pass runs immediately, then on each tick;
// exiting on ctx is graceful (nil), unlike ErrInterrupted in the backfill.
// Cycle errors (RPC/DB) → WARN and the next tick: the worker does not kill
// the live stream.
func (w *Worker) Run(ctx context.Context) error {
	w.logger.Info("health worker started",
		"interval", w.cfg.HealthInterval, "batch", w.cfg.BatchSize,
		"snapshot_interval", w.cfg.SnapshotInterval,
		"max_bond_health_factor", w.cfg.MaxBondHealthFactor)

	if err := w.cycle(ctx); err != nil {
		if ctx.Err() != nil {
			w.logger.Info("health worker stopped")
			return nil
		}
		w.logger.Warn("health cycle failed", "error", err)
	}

	ticker := time.NewTicker(w.cfg.HealthInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			w.logger.Info("health worker stopped")
			return nil
		case <-ticker.C:
			if err := w.cycle(ctx); err != nil {
				if ctx.Err() != nil {
					w.logger.Info("health worker stopped")
					return nil
				}
				w.logger.Warn("health cycle failed", "error", err)
			}
		}
	}
}

// splitBatches splits pods into chunks of size (the last one is the
// remainder): 45 at size=20 → [20, 20, 5].
func splitBatches(pods []models.PodUpsert, size int) [][]models.PodUpsert {
	if size <= 0 {
		size = DefaultHealthBatchSize
	}
	var out [][]models.PodUpsert
	for len(pods) > 0 {
		n := size
		if n > len(pods) {
			n = len(pods)
		}
		out = append(out, pods[:n:n])
		pods = pods[n:]
	}
	return out
}

// cycle runs one health pass: it loads the non-resolved pods, pins a single
// chain block, batches the view calls and applies the snapshot write policy.
// maybePrune deletes pod_health snapshots older than the retention window. It
// runs at most once per HealthRetentionInterval (measured from the previous
// prune inside the cycle — not a separate goroutine) and is best-effort: a
// failure logs a WARN and does not fail the health cycle.
func (w *Worker) maybePrune(ctx context.Context) {
	if w.cfg.PodHealthRetentionDays <= 0 {
		return // retention disabled (indexer.pod_health_retention_days = 0)
	}
	if !w.lastRetention.IsZero() && time.Since(w.lastRetention) < w.cfg.HealthRetentionInterval {
		return // not due yet
	}
	w.lastRetention = time.Now()
	n, err := w.store.PrunePodHealth(ctx, w.cfg.PodHealthRetentionDays)
	if err != nil {
		w.logger.Warn("prune pod_health failed", "error", err)
		return
	}
	if n > 0 {
		w.logger.Info("pruned pod_health", "pruned", n, "older_than_days", w.cfg.PodHealthRetentionDays)
	}
}

func (w *Worker) cycle(ctx context.Context) error {
	started := time.Now()

	// Retention: prune old pod_health rows at most once per retention interval
	// (best-effort, see maybePrune). Runs before the pods check so it also fires
	// when every pod is already resolved.
	w.maybePrune(ctx)

	pods, err := w.store.AllNonResolved(ctx, w.cfg.ChainID)
	if err != nil {
		return fmt.Errorf("load pods: %w", err)
	}
	if len(pods) == 0 {
		w.logger.Info("health cycle",
			"pods_checked", 0, "batches", 0, "failed_calls", 0,
			"skipped_pods", 0, "candidates", 0,
			"elapsed", time.Since(started).Round(time.Millisecond), "chain_block", 0)
		return nil
	}

	// One block per cycle: eth_call and the slice come from the same block.
	if err := ctx.Err(); err != nil {
		return err
	}
	hdr, err := w.headers.HeaderByNumber(ctx, nil)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("latest header: %w", err)
	}
	now := hdr.Time
	block := hdr.Number.Int64()

	// venueLiquidated: ONE GraphQL request per cycle; an error → degraded: the
	// map is empty, the venue reason does not fire (unknown ≠ true). Extra pods
	// in the map are silently ignored by the lookup.
	venueLiq := map[string]bool{}
	if w.source != nil {
		m, err := w.source.VenueLiquidatedByPod(ctx)
		if err != nil {
			w.logger.Warn("graphql positionHealths недоступен: degraded, venue_liquidated=unknown",
				"error", err)
		} else {
			venueLiq = m
		}
	}

	batches := splitBatches(pods, w.cfg.BatchSize)
	tokenCache := venue.NewBlmCache() // per cycle (slope/intercept are constant)

	var (
		failedCalls int
		skippedPods int
		candidates  int
		rows        []models.PodHealth
		venueRows   []models.VenueStateLatest
		marketRows  []models.MarketRegistry
	)
	for _, batch := range batches {
		res, err := w.processBatch(ctx, batch, hdr, now, venueLiq, tokenCache)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err // wave (node) failure — WARN outside, next tick
		}
		failedCalls += res.failedCalls
		skippedPods += res.skippedPods
		candidates += res.candidates
		rows = append(rows, res.health...)
		venueRows = append(venueRows, res.venue...)
		marketRows = append(marketRows, res.markets...)
	}

	// Venue state and markets are written every cycle: they are latest-only
	// (PK chain_id, pod / chain_id, data_hash) and tiny, so the snapshot
	// interval that governs pod_health history does not apply to them.
	if err := w.store.UpsertVenueState(ctx, venueRows); err != nil {
		return fmt.Errorf("write venue_state_latest: %w", err)
	}
	if err := w.store.UpsertMarketRegistry(ctx, marketRows); err != nil {
		return fmt.Errorf("write market_registry: %w", err)
	}

	// Write policy: a snapshot every snapshot_interval; candidates are always
	// written (same tick, one INSERT). Retention pruning runs separately at the
	// top of the cycle (maybePrune).
	snapshotDue := w.lastSnapshot.IsZero() ||
		time.Since(w.lastSnapshot) >= w.cfg.SnapshotInterval
	if len(rows) > 0 && (snapshotDue || candidates > 0) {
		if err := w.store.UpsertPodHealth(ctx, rows); err != nil {
			return fmt.Errorf("write pod_health: %w", err)
		}
		w.lastSnapshot = time.Now()
	}

	w.logger.Info("health cycle",
		"pods_checked", len(pods), "batches", len(batches),
		"failed_calls", failedCalls, "skipped_pods", skippedPods,
		"candidates", candidates,
		"elapsed", time.Since(started).Round(time.Millisecond),
		"chain_block", block)
	return nil
}

// batchOut is everything one aggregate3 produced: the health rows plus the
// venue/market rows derived from the same pinned block.
type batchOut struct {
	health  []models.PodHealth
	venue   []models.VenueStateLatest
	markets []models.MarketRegistry

	failedCalls int
	skippedPods int
	candidates  int
}

// processBatch issues one aggregate3 per chunk: 7 view calls per pod plus 2
// per new debt token (Blm slope/intercept, cached per cycle) plus one
// Iris.isDataEnabled per MARKET that is not in the cache yet. All sub-calls
// are allowFailure=true and identical sub-calls are deduplicated across the
// chunk by venue.Batch. podStart[i] is the index of the pod's 7-call block in
// the EXPANDED results (−1 = the pod was skipped at the config check/packing
// stage).
func (w *Worker) processBatch(
	ctx context.Context,
	batch []models.PodUpsert,
	hdr *types.Header,
	now uint64,
	venueLiq map[string]bool,
	tokenCache *venue.BlmCache,
) (batchOut, error) {
	var out batchOut
	var tokenIdx []tokenSlot // positions of slope/intercept in this batch

	calls := venue.NewBatch()
	podStart := make([]int, len(batch))
	seenTokens := map[common.Address]bool{}
	marketByHash := map[string]models.MarketRegistry{}
	var marketHashes []string

	for i, p := range batch {
		podStart[i] = -1
		ven, err := w.venues.VenueOf(p)
		if err != nil {
			w.logger.Warn("health pod skipped: venue", "pod", p.Pod, "error", err)
			out.skippedPods++
			continue
		}
		state := venue.PodStateFromRow(p, ven)
		debt := common.HexToAddress(p.DebtToken)

		// Market identity comes from position.data and is decoded BEFORE the
		// batch is packed: isDataEnabled is one call per MARKET (never per pod)
		// and has to ride the same aggregate3.
		m := venue.DecodeMarket(ven.ID, venue.DataBytes(p.VenueData), p.CollateralToken, p.DebtToken)
		if _, dup := marketByHash[m.DataHash]; !dup {
			marketByHash[m.DataHash] = models.MarketRegistry{
				ChainID:         w.cfg.ChainID,
				DataHash:        strings.ToLower(m.DataHash),
				VenueID:         int16(m.VenueID),
				LoanToken:       m.LoanToken,
				CollateralToken: m.CollateralToken,
				Oracle:          m.Oracle,
				Irm:             m.Irm,
				Lltv:            m.Lltv,
				FirstSeenBlock:  hdr.Number.Int64(),
			}
			marketHashes = append(marketHashes, m.DataHash)
		}

		podCalls, perr := w.venues.PodViewCalls(w.cfg.Iris, ven, state)
		if perr != nil {
			w.logger.Warn("health pod skipped: pack view call failed (битая строка БД?)", "pod", p.Pod, "error", perr)
			out.skippedPods++
			continue
		}
		start := calls.Len()
		for _, c := range podCalls {
			calls.Add(c)
		}
		podStart[i] = start

		// Blm slope/intercept: one set per distinct debt token, cached per cycle.
		t := debt
		if _, cached := tokenCache.Get(t); !cached && !seenTokens[t] {
			seenTokens[t] = true
			blmCalls, berr := w.venues.BlmCalls(w.cfg.Blm, t)
			if berr == nil {
				slopeIdx := calls.Len()
				for _, c := range blmCalls {
					calls.Add(c)
				}
				// results are parsed after Aggregate3 by slopeIdx
				tokenIdx = append(tokenIdx, tokenSlot{token: t, slopeIdx: slopeIdx})
			}
		}
	}

	// Iris.isDataEnabled per market the cache has not answered yet. The flag is
	// append-only on chain, so the cache lives for the whole process and is only
	// invalidated by an EnableData (Backfill.DataEnabled).
	var enabledIdx []enabledSlot
	if w.dataEnabled != nil {
		for _, h := range w.dataEnabled.Pending(marketHashes) {
			call, err := multicall.Pack(w.irisABI, w.cfg.Iris, "isDataEnabled", common.HexToHash(h))
			if err != nil {
				w.logger.Warn("pack isDataEnabled failed", "market", h, "error", err)
				continue
			}
			call.AllowFailure = true
			enabledIdx = append(enabledIdx, enabledSlot{hash: h, idx: calls.Len()})
			calls.Add(call)
		}
	}

	if calls.Len() == 0 {
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	results, err := w.calls.Aggregate3(ctx, calls.Calls(), hdr.Number)
	if err != nil {
		return out, fmt.Errorf("aggregate3: %w", err)
	}
	// Deduplication is invisible from here on: the results are indexed by the
	// logical call order the pods were packed in.
	results = calls.Expand(results)

	// Token cache (not used by calc — part of the call list for completeness).
	for _, ts := range tokenIdx {
		sr, ir := results[ts.slopeIdx], results[ts.slopeIdx+1]
		if !sr.Success {
			out.failedCalls++
		}
		if !ir.Success {
			out.failedCalls++
		}
		if !sr.Success || !ir.Success {
			continue
		}
		if params, derr := w.venues.DecodeBlm(sr, ir); derr == nil {
			tokenCache.Put(ts.token, params)
		}
	}

	// isDataEnabled answers, one per market: cached forever (append-only flag).
	for _, s := range enabledIdx {
		r := results[s.idx]
		if !r.Success {
			out.failedCalls++
			continue
		}
		enabled, derr := multicall.DecodeResult[bool](w.irisABI, "isDataEnabled", r)
		if derr != nil {
			out.failedCalls++
			continue
		}
		w.dataEnabled.Put(s.hash, venue.EnabledEntry{Enabled: enabled, CheckedAt: hdr.Number.Int64()})
	}

	// --- pods: decode -> calc -> candidate -> slice ---
	block := hdr.Number.Int64()

	for i, p := range batch {
		if podStart[i] < 0 {
			continue
		}
		sub := results[podStart[i] : podStart[i]+podViewCalls]

		// A failed sub-call → only this pod is skipped (WARN), the wave stays alive.
		podFailed := false
		for j, r := range sub {
			if !r.Success {
				out.failedCalls++
				w.logger.Warn("health pod skipped: view call reverted",
					"pod", p.Pod, "call_index", j, "call", venue.PodViewLabels[j])
				podFailed = true
			}
		}
		if podFailed {
			out.skippedPods++
			continue
		}

		pos, err := multicall.DecodeResult[healthPosition](w.irisABI, "getPosition", sub[0])
		if err != nil {
			w.logger.Warn("health pod skipped: decode getPosition", "pod", p.Pod, "error", err)
			out.skippedPods++
			continue
		}
		loan, err := multicall.DecodeResult[healthLoan](w.irisABI, "getLoan", sub[1])
		if err != nil {
			w.logger.Warn("health pod skipped: decode getLoan", "pod", p.Pod, "error", err)
			out.skippedPods++
			continue
		}
		accrueOut, err := multicall.DecodeResults(w.irisABI, "accrueLegsView", sub[2])
		if err != nil || len(accrueOut) != 5 {
			w.logger.Warn("health pod skipped: decode accrueLegsView", "pod", p.Pod, "error", err)
			out.skippedPods++
			continue
		}
		// The venue of the CHAIN position, which may differ from the row's.
		ven, ok := w.venues.ByID(uint8(pos.VenueID))
		if !ok {
			w.logger.Warn("health pod skipped: venue из ЦЕПИ отсутствует в конфиге",
				"pod", p.Pod, "venue_id", pos.VenueID)
			out.skippedPods++
			continue
		}
		collIdx, debtIdx, err := w.venues.DecodeIndices(ven, sub[3])
		if err != nil {
			w.logger.Warn("health pod skipped: decode indices", "pod", p.Pod, "error", err)
			out.skippedPods++
			continue
		}
		// Venue price / LLTV / balances: the input of the venue derivations.
		price, perr := multicall.DecodeResult[*big.Int](ven.ABI, "price", sub[4])
		if perr != nil {
			w.logger.Warn("health: decode price failed", "pod", p.Pod, "error", perr)
			price = nil
		}
		adapterLltv, lerr := multicall.DecodeResult[*big.Int](ven.ABI, "lltv", sub[5])
		if lerr != nil {
			w.logger.Warn("health: decode lltv failed", "pod", p.Pod, "error", lerr)
			adapterLltv = nil
		}
		venueColl, venueDebt, aerr := decodePositionAssets(ven, sub[6])
		if aerr != nil {
			w.logger.Warn("health: decode positionAssets failed", "pod", p.Pod, "error", aerr)
			venueColl, venueDebt = nil, nil
		}

		view, err := calc.AccrueLegsView(
			calc.PositionState{
				Collateral: pos.Collateral, Debt: pos.Debt, Bond: pos.Bond,
				BondRequirement: pos.BondRequirement, CollateralIndex: pos.CollateralIndex,
				DebtIndex: pos.DebtIndex, FixedLeg: pos.FixedLeg, FloatingLeg: pos.FloatingLeg,
				Surplus: pos.Surplus, LastUpdate: uint64(pos.LastUpdate),
			},
			calc.LoanParams{
				Maturity: uint64(loan.Maturity), OverduePeriod: uint64(loan.OverduePeriod),
				FixedRate: uint64(loan.FixedRate), OverdueRate: uint64(loan.OverdueRate),
				BondLltv: uint64(loan.BondLltv),
			},
			calc.VenueIndices{
				CollateralIndex: collIdx,
				DebtIndex:       debtIdx,
			},
			now,
		)
		if err != nil {
			w.logger.Warn("health pod skipped: calc.AccrueLegsView", "pod", p.Pod, "error", err)
			out.skippedPods++
			continue
		}
		_ = accrueOut // contract accrual — checked in -health-check; here the calc input is fresh

		// HF: nil (bondRequirement==0/unknown) | +Inf (NoDrawdown, Iris.sol:728 →
		// known-healthy, DB NULL) | finite ratio.
		var hfRat *big.Rat
		var hfDB *float64
		noDrawdown := false
		switch f := view.BondHealthFactor; {
		case f == nil:
			// obligation closed — the HF reason will not fire
		case math.IsInf(*f, 1):
			noDrawdown = true
		default:
			hfDB = f
			if r := new(big.Rat).SetFloat64(*f); r != nil { // nil only for ±Inf
				hfRat = r
			}
		}

		var venueFlag *bool
		if v, ok := venueLiq[p.Pod]; ok {
			vv := v
			venueFlag = &vv
		}

		isCand, reasons := calc.IsLiquidationCandidate(calc.HealthInput{
			BondHealthFactor:    hfRat,
			NoDrawdown:          noDrawdown,
			LiquidatableAt:      view.LiquidatableAt,
			VenueLiquidated:     venueFlag,
			MaxBondHealthFactor: w.maxHFRat,
			// Iris.sol:528 guard terms: the stored position (pre-accrual), the
			// same values that feed calc.AccrueLegsView — no extra RPC call.
			Debt:            pos.Debt,
			FixedLeg:        pos.FixedLeg,
			BondRequirement: pos.BondRequirement,
			Surplus:         pos.Surplus,
			Now:             int64(now),
		})
		if isCand {
			out.candidates++
			w.logger.Info("liquidation candidate",
				"pod", p.Pod, "reasons", reasons,
				"hf", fmtHF(hfRat, noDrawdown), "liquidatable_at", view.LiquidatableAt,
				"debt", pos.Debt, "bond", pos.Bond, "chain_block", block)
		}

		// --- venue risk + market identity ---
		market := venue.DecodeMarket(uint8(pos.VenueID), pos.Data, p.CollateralToken, p.DebtToken)
		lltv, lltvSource, mismatch := resolveLltv(market, adapterLltv)
		if mismatch {
			w.logger.Warn("lltv_mismatch: market_data != adapter.lltv",
				"pod", p.Pod, "market_data", market.Lltv,
				"adapter_call", adapterLltv.String(), "chain_block", block)
		}
		risk := calc.VenueRisk{Collateral: venueColl, Debt: venueDebt, Price: price, Lltv: lltv}
		venueHF := calc.VenueHF(risk)
		venueLiqPrice := calc.VenueLiquidationPrice(risk)
		irisHF := calc.IrisHF(calc.IrisRisk{
			Debt: pos.Debt, Collateral: pos.Collateral,
			FixedLeg: pos.FixedLeg, FloatingLeg: pos.FloatingLeg, Bond: pos.Bond,
			Maturity: uint64(loan.Maturity), OverduePeriod: uint64(loan.OverduePeriod),
			FixedRate: uint64(loan.FixedRate), OverdueRate: uint64(loan.OverdueRate),
			Now: now, Price: price, Lltv: lltv,
		})
		out.venue = append(out.venue, models.VenueStateLatest{
			ChainID: w.cfg.ChainID, Pod: p.Pod,
			BlockNumber: block, BlockTs: int64(now),
			VenueID: int16(pos.VenueID), Adapter: strings.ToLower(ven.Adapter.Hex()),
			Lltv: bigStrPtr(lltv), LltvSource: strPtr(lltvSource), LltvMismatch: mismatch,
			Price: bigStrPtr(price), PriceScale: strPtr(oraclePriceScaleStr),
			VenueDebt: bigStrPtr(venueDebt), VenueCollateral: bigStrPtr(venueColl),
			CollateralIndex: bigStrPtr(collIdx), DebtIndex: bigStrPtr(debtIdx),
			VenueHF: bigStrPtr(venueHF), VenueLiquidationPrice: bigStrPtr(venueLiqPrice),
			IrisHF: bigStrPtr(irisHF),
			// ABSENT by design: IVenueAdapter has no ltv()/apy()/utilization().
			BorrowApy: nil, Utilization: nil,
			FormulaVersion: venueFormulaVersion,
		})

		// bond_drawdown: NULL = no obligation (Iris.sol:727), 0 = measured and
		// there is none (Iris.sol:728) — without the raw value a NULL bond_hf
		// would be indistinguishable from "no data".
		var bondDrawdown *string
		if view.Drawdown != nil {
			bondDrawdown = bigStrPtr(view.Drawdown)
		} else if pos.BondRequirement.Sign() > 0 {
			bondDrawdown = strPtr("0")
		}

		out.health = append(out.health, models.PodHealth{
			ChainID:          w.cfg.ChainID,
			Pod:              p.Pod,
			BlockNumber:      block,
			SnapshotAt:       time.Now(),
			Collateral:       pos.Collateral.String(),
			Debt:             pos.Debt.String(),
			Bond:             pos.Bond.String(),
			BondRequirement:  view.BondRequirement.String(),
			FixedLeg:         view.FixedLeg.String(),
			FloatingLeg:      view.FloatingLeg.String(),
			Surplus:          view.Surplus.String(),
			CollateralIndex:  view.CollateralIndex.String(),
			DebtIndex:        view.DebtIndex.String(),
			BondHealthFactor: hfDB,
			BondHF:           hfDB,
			BondDrawdown:     bondDrawdown,
			LiquidatableAt:   view.LiquidatableAt,
			VenueLiquidated:  venueFlag,
			Candidate:        isCand,
			CandidateReasons: reasons,
		})
	}

	// market_registry: one row per distinct data hash of this batch, with the
	// isDataEnabled answer that the same aggregate3 just produced.
	for hash, m := range marketByHash {
		if w.dataEnabled != nil {
			if e, ok := w.dataEnabled.Get(hash); ok {
				en, at := e.Enabled, e.CheckedAt
				m.Enabled, m.EnabledCheckedAt = &en, &at
			}
		}
		out.markets = append(out.markets, m)
	}
	return out, nil
}

// enabledSlot is one Iris.isDataEnabled sub-call in the batch.
type enabledSlot struct {
	hash string
	idx  int
}

// oraclePriceScaleStr is ConstantsLib.ORACLE_PRICE_SCALE = 1e36 — the scale of
// IVenueAdapter.price (IVenueAdapter.sol:20-23). Stored as provenance, never
// used as a value of ours.
const oraclePriceScaleStr = "1000000000000000000000000000000000000"

// venueFormulaVersion names the formulas behind the derived columns of
// venue_state_latest.
const venueFormulaVersion = "1:venue_hf=Venue.healthFactor;liq=Venue.liquidationPrice;iris_hf=Iris.sol:622-634"

// resolveLltv picks the primary source of the collateral threshold: the 5th
// word of position.data for Morpho (market_data), the adapter call otherwise
// (adapter_call). For Morpho the adapter call is a cross-check — a difference
// is reported as a mismatch, never silently absorbed.
func resolveLltv(m venue.MarketInfo, adapterLltv *big.Int) (*big.Int, string, bool) {
	if marketLltv := m.MarketLltv(); marketLltv != nil {
		mismatch := adapterLltv != nil && adapterLltv.Cmp(marketLltv) != 0
		return marketLltv, models.LltvSourceMarketData, mismatch
	}
	return adapterLltv, models.LltvSourceAdapterCall, false
}

// decodePositionAssets unpacks IVenueAdapter.positionAssets(pod, coll, debt,
// data) — the venue's own balances of the pod.
func decodePositionAssets(v venue.Venue, r multicall.Result) (*big.Int, *big.Int, error) {
	out, err := multicall.DecodeResults(v.ABI, "positionAssets", r)
	if err != nil {
		return nil, nil, err
	}
	if len(out) != 2 {
		return nil, nil, fmt.Errorf("positionAssets: %d outputs, want 2", len(out))
	}
	coll, ok := out[0].(*big.Int)
	if !ok {
		return nil, nil, fmt.Errorf("positionAssets: collateral is %T, want *big.Int", out[0])
	}
	debt, ok := out[1].(*big.Int)
	if !ok {
		return nil, nil, fmt.Errorf("positionAssets: debt is %T, want *big.Int", out[1])
	}
	return coll, debt, nil
}

func bigStrPtr(v *big.Int) *string {
	if v == nil {
		return nil
	}
	return strPtr(v.String())
}

func strPtr(s string) *string {
	return &s
}

type tokenSlot struct {
	token    common.Address
	slopeIdx int
}

func fmtHF(r *big.Rat, noDrawdown bool) string {
	if noDrawdown {
		return "+Inf"
	}
	if r == nil {
		return "unknown"
	}
	return r.FloatString(6)
}

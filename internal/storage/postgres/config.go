package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/jackc/pgx/v5"
)

// bpDivisor is ConstantsLib.BP = 1e14 (iris-core/src/libraries/ConstantsLib.sol:4).
// SetFee emits the fee in WAD; the contract stores uint16(newFee / BP)
// (Iris.sol:288), which is what fee_eras keeps.
var bpDivisor = new(big.Int).Exp(big.NewInt(10), big.NewInt(14), nil)

const insertConfigEventSQL = `
INSERT INTO config_events (
  chain_id, block_number, log_index, block_ts, tx_hash, kind, payload, topic0
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (chain_id, block_number, log_index) DO NOTHING`

const insertUnroutedSQL = `
INSERT INTO unrouted_events (chain_id, block_number, log_index, topic0, raw)
VALUES ($1,$2,$3,$4,$5)
ON CONFLICT (chain_id, block_number, log_index) DO NOTHING`

const insertFeeEraSQL = `
INSERT INTO fee_eras (chain_id, effective_from_block, effective_from_log_index, fee_bp)
VALUES ($1,$2,$3,$4)
ON CONFLICT (chain_id, effective_from_block, effective_from_log_index) DO UPDATE SET
  fee_bp = EXCLUDED.fee_bp`

// Registries fed by config_events (T3.6). All three are append-only.
const upsertVenueAdapterSQL = `
INSERT INTO venue_adapters (chain_id, venue_id, adapter, name, enabled)
VALUES ($1,$2,$3,NULL,true)
ON CONFLICT (chain_id, venue_id) DO UPDATE SET
  adapter = EXCLUDED.adapter,
  enabled = true`

const insertBlmSQL = `
INSERT INTO blms (chain_id, blm, enabled_from_block) VALUES ($1,$2,$3)
ON CONFLICT (chain_id, blm) DO UPDATE SET
  enabled_from_block = LEAST(blms.enabled_from_block, EXCLUDED.enabled_from_block)`

const insertBondLltvSQL = `
INSERT INTO bond_lltvs (chain_id, lltv, enabled_from_block) VALUES ($1,$2,$3)
ON CONFLICT (chain_id, lltv) DO UPDATE SET
  enabled_from_block = LEAST(bond_lltvs.enabled_from_block, EXCLUDED.enabled_from_block)`

// enableMarketSQL flips market_registry.enabled as soon as the chain says so —
// the worker's isDataEnabled answer is only the fallback for markets whose
// EnableData has not been indexed yet.
const enableMarketSQL = `
UPDATE market_registry
SET enabled = true, enabled_checked_at = $3, updated_at = now()
WHERE chain_id = $1 AND data_hash = $2`

// CommitConfigEvents writes one chunk's protocol logs: config_events (append,
// idempotent), unrouted_events (the unknown-topic0 safety net) and the fee_eras
// derived from SetFee. It runs BEFORE the pods of the same chunk are reduced,
// so a setFee and a take in one block resolve against the right era.
//
// Idempotent by construction: every insert is ON CONFLICT DO NOTHING/UPDATE,
// so a chunk that is re-read after a failure re-writes the same rows.
func (d *Database) CommitConfigEvents(
	ctx context.Context,
	chainID int32,
	config []models.ConfigEvent,
	unrouted []models.UnroutedEvent,
) error {
	if len(config) == 0 && len(unrouted) == 0 {
		return nil
	}
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for i := range config {
		c := &config[i]
		if _, err := tx.Exec(ctx, insertConfigEventSQL,
			c.ChainID, c.BlockNumber, c.LogIndex, c.BlockTs, c.TxHash,
			c.Kind, c.Payload, c.Topic0,
		); err != nil {
			return fmt.Errorf("insert config_event %s@%d/%d: %w", c.Kind, c.BlockNumber, c.LogIndex, err)
		}
		if strings.EqualFold(c.Kind, "SetFee") {
			era, err := feeEraFromPayload(*c)
			if err != nil {
				return fmt.Errorf("fee era at %d/%d: %w", c.BlockNumber, c.LogIndex, err)
			}
			if _, err := tx.Exec(ctx, insertFeeEraSQL,
				era.ChainID, era.EffectiveFromBlock, era.EffectiveFromLogIndex, era.FeeBP,
			); err != nil {
				return fmt.Errorf("insert fee_era @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
			}
		}
		if err := applyRegistryEvent(ctx, tx, *c); err != nil {
			return err
		}
	}
	for i := range unrouted {
		u := &unrouted[i]
		if _, err := tx.Exec(ctx, insertUnroutedSQL,
			u.ChainID, u.BlockNumber, u.LogIndex, u.Topic0, u.Raw,
		); err != nil {
			return fmt.Errorf("insert unrouted @%d/%d: %w", u.BlockNumber, u.LogIndex, err)
		}
	}
	return tx.Commit(ctx)
}

// feeEraFromPayload converts a SetFee row into the era it starts: the event
// carries WAD (Iris.sol SetFee(uint256 newFee)), the table stores the
// contract's BP compact.
func feeEraFromPayload(c models.ConfigEvent) (models.FeeEra, error) {
	var p struct {
		NewFee string `json:"newFee"`
	}
	if err := json.Unmarshal(c.Payload, &p); err != nil {
		return models.FeeEra{}, fmt.Errorf("unmarshal payload: %w", err)
	}
	wad, ok := new(big.Int).SetString(strings.TrimSpace(p.NewFee), 10)
	if !ok {
		return models.FeeEra{}, fmt.Errorf("newFee is not a decimal: %q", p.NewFee)
	}
	bp := new(big.Int).Div(wad, bpDivisor)
	if !bp.IsInt64() || bp.Int64() > int64(^uint32(0)>>1) {
		return models.FeeEra{}, fmt.Errorf("fee %s out of uint16 range after /BP", wad)
	}
	return models.FeeEra{
		ChainID:               c.ChainID,
		EffectiveFromBlock:    c.BlockNumber,
		EffectiveFromLogIndex: c.LogIndex,
		FeeBP:                 int32(bp.Int64()),
	}, nil
}

// applyRegistryEvent folds one configuration event into the protocol
// registries that nothing else updates (T3.6):
//
//	SetVenueAdapter → venue_adapters.adapter
//	EnableBlm       → blms
//	EnableBondLltv  → bond_lltvs
//	EnableData      → market_registry.enabled = true (the event carries the hash)
//
// Every write is idempotent and monotonic (LEAST for the "from" block), so a
// chunk re-read after a failure cannot move a registry backwards.
func applyRegistryEvent(ctx context.Context, tx pgx.Tx, c models.ConfigEvent) error {
	switch {
	case strings.EqualFold(c.Kind, "SetVenueAdapter"):
		var p struct {
			VenueID string `json:"venueId"`
			Adapter string `json:"adapter"`
		}
		if err := json.Unmarshal(c.Payload, &p); err != nil {
			return fmt.Errorf("SetVenueAdapter @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}
		id, err := strconv.ParseInt(strings.TrimSpace(p.VenueID), 10, 16)
		if err != nil || id < 0 {
			return fmt.Errorf("SetVenueAdapter @%d/%d: venueId %q", c.BlockNumber, c.LogIndex, p.VenueID)
		}
		if _, err := tx.Exec(ctx, upsertVenueAdapterSQL,
			c.ChainID, int16(id), strings.ToLower(p.Adapter)); err != nil {
			return fmt.Errorf("upsert venue_adapters @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}

	case strings.EqualFold(c.Kind, "EnableBlm"):
		var p struct {
			Blm string `json:"blm"`
		}
		if err := json.Unmarshal(c.Payload, &p); err != nil {
			return fmt.Errorf("EnableBlm @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}
		if _, err := tx.Exec(ctx, insertBlmSQL,
			c.ChainID, strings.ToLower(p.Blm), c.BlockNumber); err != nil {
			return fmt.Errorf("insert blms @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}

	case strings.EqualFold(c.Kind, "EnableBondLltv"):
		var p struct {
			Lltv string `json:"lltv"`
		}
		if err := json.Unmarshal(c.Payload, &p); err != nil {
			return fmt.Errorf("EnableBondLltv @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}
		if _, err := tx.Exec(ctx, insertBondLltvSQL,
			c.ChainID, p.Lltv, c.BlockNumber); err != nil {
			return fmt.Errorf("insert bond_lltvs @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}

	case strings.EqualFold(c.Kind, "EnableData"):
		var p struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(c.Payload, &p); err != nil {
			return fmt.Errorf("EnableData @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}
		if _, err := tx.Exec(ctx, enableMarketSQL,
			c.ChainID, strings.ToLower(p.Data), c.BlockNumber); err != nil {
			return fmt.Errorf("enable market @%d/%d: %w", c.BlockNumber, c.LogIndex, err)
		}
	}
	return nil
}

// FeeAt returns the protocol fee era covering (block, logIndex): the era with
// the greatest (effective_from_block, effective_from_log_index) that is <= the
// argument pair. Ordering by the PAIR, not by the block alone — setFee and
// take occur in the same block.
//
// ok=false means no era covers the Take yet (it predates the first SetFee the
// indexer has seen); the caller decides on an explicit fallback.
func (d *Database) FeeAt(ctx context.Context, chainID int32, block int64, logIndex int32) (models.FeeEra, bool, error) {
	var era models.FeeEra
	err := d.pool.QueryRow(ctx, `
		SELECT chain_id, effective_from_block, effective_from_log_index, fee_bp
		FROM fee_eras
		WHERE chain_id = $1
		  AND (effective_from_block < $2
		       OR (effective_from_block = $2 AND effective_from_log_index <= $3))
		ORDER BY effective_from_block DESC, effective_from_log_index DESC
		LIMIT 1`,
		chainID, block, logIndex,
	).Scan(&era.ChainID, &era.EffectiveFromBlock, &era.EffectiveFromLogIndex, &era.FeeBP)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.FeeEra{}, false, nil
	}
	if err != nil {
		return models.FeeEra{}, false, fmt.Errorf("fee at %d/%d: %w", block, logIndex, err)
	}
	return era, true, nil
}

const upsertVenueStateSQL = `
INSERT INTO venue_state_latest (
  chain_id, pod, block_number, block_ts, venue_id, adapter,
  lltv, lltv_source, lltv_mismatch, price, price_scale,
  venue_debt, venue_collateral, collateral_index, debt_index,
  venue_hf, venue_liquidation_price, iris_hf,
  borrow_apy, utilization, formula_version, updated_at
) VALUES (
  $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21, now()
)
ON CONFLICT (chain_id, pod) DO UPDATE SET
  block_number            = EXCLUDED.block_number,
  block_ts                = EXCLUDED.block_ts,
  venue_id                = EXCLUDED.venue_id,
  adapter                 = EXCLUDED.adapter,
  lltv                    = EXCLUDED.lltv,
  lltv_source             = EXCLUDED.lltv_source,
  lltv_mismatch           = EXCLUDED.lltv_mismatch,
  price                   = EXCLUDED.price,
  price_scale             = EXCLUDED.price_scale,
  venue_debt              = EXCLUDED.venue_debt,
  venue_collateral        = EXCLUDED.venue_collateral,
  collateral_index        = EXCLUDED.collateral_index,
  debt_index              = EXCLUDED.debt_index,
  venue_hf                = EXCLUDED.venue_hf,
  venue_liquidation_price = EXCLUDED.venue_liquidation_price,
  iris_hf                 = EXCLUDED.iris_hf,
  borrow_apy              = EXCLUDED.borrow_apy,
  utilization             = EXCLUDED.utilization,
  formula_version         = EXCLUDED.formula_version,
  updated_at              = now()
WHERE venue_state_latest.block_number <= EXCLUDED.block_number`

// UpsertVenueState writes the freshest venue snapshot of every pod (latest-only
// by PK; an older block never overwrites a newer one).
func (d *Database) UpsertVenueState(ctx context.Context, rows []models.VenueStateLatest) error {
	if len(rows) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for i := range rows {
		r := &rows[i]
		b.Queue(upsertVenueStateSQL,
			r.ChainID, r.Pod, r.BlockNumber, r.BlockTs, r.VenueID, r.Adapter,
			r.Lltv, r.LltvSource, r.LltvMismatch, r.Price, r.PriceScale,
			r.VenueDebt, r.VenueCollateral, r.CollateralIndex, r.DebtIndex,
			r.VenueHF, r.VenueLiquidationPrice, r.IrisHF,
			r.BorrowApy, r.Utilization, r.FormulaVersion,
		)
	}
	br := d.pool.SendBatch(ctx, b)
	for range rows {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("upsert venue_state_latest: %w", err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("upsert venue_state_latest batch: %w", err)
	}
	return nil
}

const upsertMarketSQL = `
INSERT INTO market_registry (
  chain_id, data_hash, venue_id, loan_token, collateral_token, oracle, irm, lltv,
  enabled, enabled_checked_at, first_seen_block, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11, now())
ON CONFLICT (chain_id, data_hash) DO UPDATE SET
  venue_id          = EXCLUDED.venue_id,
  loan_token        = COALESCE(EXCLUDED.loan_token, market_registry.loan_token),
  collateral_token  = COALESCE(EXCLUDED.collateral_token, market_registry.collateral_token),
  oracle            = COALESCE(EXCLUDED.oracle, market_registry.oracle),
  irm               = COALESCE(EXCLUDED.irm, market_registry.irm),
  lltv              = COALESCE(EXCLUDED.lltv, market_registry.lltv),
  enabled           = COALESCE(EXCLUDED.enabled, market_registry.enabled),
  enabled_checked_at = COALESCE(EXCLUDED.enabled_checked_at, market_registry.enabled_checked_at),
  first_seen_block  = LEAST(market_registry.first_seen_block, EXCLUDED.first_seen_block),
  updated_at        = now()`

// UpsertMarketRegistry writes the markets seen in this cycle. The empty-data
// key (keccak256("")) is shared by Aave and Spark, so one row covers both —
// venue_id then records the venue that introduced it.
func (d *Database) UpsertMarketRegistry(ctx context.Context, rows []models.MarketRegistry) error {
	if len(rows) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for i := range rows {
		r := &rows[i]
		b.Queue(upsertMarketSQL,
			r.ChainID, r.DataHash, r.VenueID, r.LoanToken, r.CollateralToken,
			r.Oracle, r.Irm, r.Lltv, r.Enabled, r.EnabledCheckedAt, r.FirstSeenBlock,
		)
	}
	br := d.pool.SendBatch(ctx, b)
	for range rows {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("upsert market_registry: %w", err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("upsert market_registry batch: %w", err)
	}
	return nil
}

// VenueStateByPods returns the freshest venue snapshot of each requested pod.
func (d *Database) VenueStateByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.VenueStateLatest, error) {
	out := make(map[string]models.VenueStateLatest, len(pods))
	if len(pods) == 0 {
		return out, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT chain_id, pod, block_number, block_ts, venue_id, adapter,
		       lltv, lltv_source, lltv_mismatch, price, price_scale,
		       venue_debt, venue_collateral, collateral_index, debt_index,
		       venue_hf, venue_liquidation_price, iris_hf,
		       borrow_apy, utilization, formula_version, updated_at
		FROM venue_state_latest
		WHERE chain_id = $1 AND pod = ANY($2)`, chainID, pods)
	if err != nil {
		return nil, fmt.Errorf("select venue_state_latest: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v models.VenueStateLatest
		if err := rows.Scan(
			&v.ChainID, &v.Pod, &v.BlockNumber, &v.BlockTs, &v.VenueID, &v.Adapter,
			&v.Lltv, &v.LltvSource, &v.LltvMismatch, &v.Price, &v.PriceScale,
			&v.VenueDebt, &v.VenueCollateral, &v.CollateralIndex, &v.DebtIndex,
			&v.VenueHF, &v.VenueLiquidationPrice, &v.IrisHF,
			&v.BorrowApy, &v.Utilization, &v.FormulaVersion, &v.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan venue_state_latest: %w", err)
		}
		out[v.Pod] = v
	}
	return out, rows.Err()
}

// MarketByHash returns one market_registry row, or nil when unknown.
func (d *Database) MarketByHash(ctx context.Context, chainID int32, dataHash string) (*models.MarketRegistry, error) {
	var m models.MarketRegistry
	err := d.pool.QueryRow(ctx, `
		SELECT chain_id, data_hash, venue_id, loan_token, collateral_token, oracle,
		       irm, lltv, enabled, enabled_checked_at, first_seen_block
		FROM market_registry
		WHERE chain_id = $1 AND data_hash = $2`, chainID, strings.ToLower(dataHash),
	).Scan(&m.ChainID, &m.DataHash, &m.VenueID, &m.LoanToken, &m.CollateralToken,
		&m.Oracle, &m.Irm, &m.Lltv, &m.Enabled, &m.EnabledCheckedAt, &m.FirstSeenBlock)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select market_registry: %w", err)
	}
	return &m, nil
}

// PodAnalyticsByPods returns the stored analytics card of each pod (nil when
// the analytics layer has not written it yet).
func (d *Database) PodAnalyticsByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodAnalytics, error) {
	out := make(map[string]models.PodAnalytics, len(pods))
	if len(pods) == 0 {
		return out, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT chain_id, pod, bond_requirement, state_block, updated_at
		FROM pod_analytics
		WHERE chain_id = $1 AND pod = ANY($2)`, chainID, pods)
	if err != nil {
		return nil, fmt.Errorf("select pod_analytics: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var a models.PodAnalytics
		if err := rows.Scan(&a.ChainID, &a.Pod, &a.BondRequirement, &a.StateBlock, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan pod_analytics: %w", err)
		}
		out[a.Pod] = a
	}
	return out, rows.Err()
}

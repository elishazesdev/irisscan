package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/jackc/pgx/v5"
)

// upsertPodAnalyticsSQL writes one pod's computed card data. The row is owned
// by internal/analytics (replay of the event stream), so every column is
// replaced on conflict — the analytics layer is the only writer.
const upsertPodAnalyticsSQL = `
INSERT INTO pod_analytics (
  chain_id, pod,
  collateral, debt, bond, bond_requirement, fixed_leg, floating_leg, surplus,
  collateral_index, debt_index, last_update, venue_id, venue_data,
  residual, net, performance_fee, surplus_fee,
  claim_solver_debt, claim_fee_debt, claim_solver_collateral, claim_fee_collateral,
  bond_healthy, state_block, entry_count, updated_at
) VALUES (
  $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,
  $15,$16,$17,$18,$19,$20,$21,$22,$23,$24,
  -- entry_count is derived from the postings table inside this transaction:
  -- the in-memory count can lag the rows after a restart, when postings
  -- written by a previous process are no longer part of the replayed ledger.
  (SELECT count(*) FROM pod_entries WHERE chain_id = $1 AND pod = $2)::int, now()
)
ON CONFLICT (chain_id, pod) DO UPDATE SET
  collateral             = EXCLUDED.collateral,
  debt                   = EXCLUDED.debt,
  bond                   = EXCLUDED.bond,
  bond_requirement       = EXCLUDED.bond_requirement,
  fixed_leg              = EXCLUDED.fixed_leg,
  floating_leg           = EXCLUDED.floating_leg,
  surplus                = EXCLUDED.surplus,
  collateral_index       = EXCLUDED.collateral_index,
  debt_index             = EXCLUDED.debt_index,
  last_update            = EXCLUDED.last_update,
  venue_id               = EXCLUDED.venue_id,
  venue_data             = EXCLUDED.venue_data,
  residual               = EXCLUDED.residual,
  net                    = EXCLUDED.net,
  performance_fee        = EXCLUDED.performance_fee,
  surplus_fee            = EXCLUDED.surplus_fee,
  claim_solver_debt      = EXCLUDED.claim_solver_debt,
  claim_fee_debt         = EXCLUDED.claim_fee_debt,
  claim_solver_collateral = EXCLUDED.claim_solver_collateral,
  claim_fee_collateral   = EXCLUDED.claim_fee_collateral,
  bond_healthy           = EXCLUDED.bond_healthy,
  state_block            = EXCLUDED.state_block,
  entry_count            = EXCLUDED.entry_count,
  updated_at             = now()`

const insertEntrySQL = `
INSERT INTO pod_entries (
  chain_id, pod, entry_id, block_number, log_index, tx_hash,
  event_type, ts, idempotency_key, descr, reverses_entry_id, lines, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12, now())
ON CONFLICT (chain_id, pod, entry_id) DO UPDATE SET
  block_number      = EXCLUDED.block_number,
  log_index         = EXCLUDED.log_index,
  tx_hash           = EXCLUDED.tx_hash,
  event_type        = EXCLUDED.event_type,
  ts                = EXCLUDED.ts,
  idempotency_key   = EXCLUDED.idempotency_key,
  descr             = EXCLUDED.descr,
  reverses_entry_id = EXCLUDED.reverses_entry_id,
  lines             = EXCLUDED.lines,
  updated_at        = now()`

const podAnalyticsColumns = `chain_id, pod,
       collateral::text, debt::text, bond::text, bond_requirement::text,
       fixed_leg::text, floating_leg::text, surplus::text,
       collateral_index::text, debt_index::text, last_update, venue_id, venue_data,
       residual::text, net::text, performance_fee::text, surplus_fee::text,
       claim_solver_debt::text, claim_fee_debt::text,
       claim_solver_collateral::text, claim_fee_collateral::text,
       bond_healthy, state_block, entry_count, updated_at`

// SavePodCard persists one pod's analytics and upserts the postings the
// analytics layer has not written yet, in a single transaction: a card is
// either fully written or not visible at all. It implements analytics.Sink.
//
// The postings are INCREMENTAL — entries are immutable, so there is no
// "delete everything and re-insert" anymore: a save costs O(new entries)
// instead of O(all entries), and the reorged originals (the target of
// reverses_entry_id) stay in the table instead of being rewritten away.
// Removing a pod's postings is DeletePodCard's job.
func (d *Database) SavePodCard(
	ctx context.Context,
	chainID int32,
	card models.PodAnalytics,
	entries []models.PodEntry,
) error {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Postings first: the card's entry_count is counted from them below, so
	// the upsert has to see the rows this very transaction just wrote.
	if len(entries) > 0 {
		b := &pgx.Batch{}
		for i := range entries {
			e := &entries[i]
			lines, err := json.Marshal(e.Lines)
			if err != nil {
				return fmt.Errorf("marshal lines of entry %d: %w", e.EntryID, err)
			}
			b.Queue(insertEntrySQL,
				chainID, e.Pod, e.EntryID, e.BlockNumber, e.LogIndex, e.TxHash,
				e.EventType, e.Ts, e.IdempotencyKey, e.Descr, e.ReversesEntryID,
				string(lines),
			)
		}
		br := tx.SendBatch(ctx, b)
		for range entries {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return fmt.Errorf("insert pod_entries: %w", err)
			}
		}
		if err := br.Close(); err != nil {
			return fmt.Errorf("insert pod_entries: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, upsertPodAnalyticsSQL,
		chainID, card.Pod,
		numOrZero(card.Collateral), numOrZero(card.Debt), numOrZero(card.Bond),
		numOrZero(card.BondRequirement), numOrZero(card.FixedLeg),
		numOrZero(card.FloatingLeg), numOrZero(card.Surplus),
		numOrZero(card.CollateralIndex), numOrZero(card.DebtIndex),
		card.LastUpdate, card.VenueID, card.VenueData,
		numOrZero(card.Residual), numOrZero(card.Net),
		numOrZero(card.PerformanceFee), numOrZero(card.SurplusFee),
		numOrZero(card.ClaimSolverDebt), numOrZero(card.ClaimFeeDebt),
		numOrZero(card.ClaimSolverCollateral), numOrZero(card.ClaimFeeCollateral),
		card.BondHealthy, card.StateBlock,
	); err != nil {
		return fmt.Errorf("upsert pod_analytics: %w", err)
	}

	return tx.Commit(ctx)
}

// DeletePodCard removes a pod's analytics and postings (the pod was rolled
// back out of existence). It implements analytics.Sink.
func (d *Database) DeletePodCard(ctx context.Context, chainID int32, pod string) error {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`DELETE FROM pod_entries WHERE chain_id = $1 AND pod = $2`, chainID, pod); err != nil {
		return fmt.Errorf("delete pod_entries: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM pod_analytics WHERE chain_id = $1 AND pod = $2`, chainID, pod); err != nil {
		return fmt.Errorf("delete pod_analytics: %w", err)
	}
	return tx.Commit(ctx)
}

// PodByIdFull is the one read behind GET /pods/:addr: the indexed snapshot,
// the computed analytics and every ledger posting of the pod, in chain order.
// A missing pod yields nil, nil (like GetPod).
//
// The handler stays a passthrough: everything the card renders — state,
// settlement metrics, bond health and the postings — comes from this call.
func (d *Database) PodByIdFull(
	ctx context.Context,
	chainID int32,
	pod string,
) (*models.PodCard, error) {
	snapshot, _, err := d.GetPod(ctx, chainID, pod)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, nil
	}

	card := &models.PodCard{Pod: *snapshot}

	err = d.pool.QueryRow(ctx,
		`SELECT `+podAnalyticsColumns+` FROM pod_analytics WHERE chain_id = $1 AND pod = $2`,
		chainID, pod,
	).Scan(
		&card.Analytics.ChainID, &card.Analytics.Pod,
		&card.Analytics.Collateral, &card.Analytics.Debt, &card.Analytics.Bond,
		&card.Analytics.BondRequirement, &card.Analytics.FixedLeg,
		&card.Analytics.FloatingLeg, &card.Analytics.Surplus,
		&card.Analytics.CollateralIndex, &card.Analytics.DebtIndex,
		&card.Analytics.LastUpdate, &card.Analytics.VenueID, &card.Analytics.VenueData,
		&card.Analytics.Residual, &card.Analytics.Net,
		&card.Analytics.PerformanceFee, &card.Analytics.SurplusFee,
		&card.Analytics.ClaimSolverDebt, &card.Analytics.ClaimFeeDebt,
		&card.Analytics.ClaimSolverCollateral, &card.Analytics.ClaimFeeCollateral,
		&card.Analytics.BondHealthy, &card.Analytics.StateBlock,
		&card.Analytics.EntryCount, &card.Analytics.UpdatedAt,
	)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// The analytics layer has not caught up with this pod yet: the card is
		// still renderable from the snapshot alone.
		return card, nil
	case err != nil:
		return nil, fmt.Errorf("get pod_analytics: %w", err)
	}
	card.HasAnalytics = true

	entries, err := d.podEntries(ctx, chainID, pod)
	if err != nil {
		return nil, err
	}
	card.Entries = entries
	return card, nil
}

// podEntries reads the postings of one pod in chain order.
func (d *Database) podEntries(ctx context.Context, chainID int32, pod string) ([]models.PodEntry, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT chain_id, pod, entry_id, block_number, log_index, tx_hash,
		       event_type, ts, idempotency_key, descr, reverses_entry_id, lines
		FROM pod_entries
		WHERE chain_id = $1 AND pod = $2
		ORDER BY block_number, log_index, entry_id`,
		chainID, pod,
	)
	if err != nil {
		return nil, fmt.Errorf("select pod_entries: %w", err)
	}
	defer rows.Close()

	out := make([]models.PodEntry, 0, 8)
	for rows.Next() {
		var e models.PodEntry
		var lines []byte
		if err := rows.Scan(
			&e.ChainID, &e.Pod, &e.EntryID, &e.BlockNumber, &e.LogIndex, &e.TxHash,
			&e.EventType, &e.Ts, &e.IdempotencyKey, &e.Descr, &e.ReversesEntryID, &lines,
		); err != nil {
			return nil, fmt.Errorf("scan pod_entries: %w", err)
		}
		if len(lines) > 0 {
			if err := json.Unmarshal(lines, &e.Lines); err != nil {
				return nil, fmt.Errorf("unmarshal lines of entry %d: %w", e.EntryID, err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// static check: the database is the analytics sink.
var _ interface {
	SavePodCard(context.Context, int32, models.PodAnalytics, []models.PodEntry) error
	DeletePodCard(context.Context, int32, string) error
} = (*Database)(nil)

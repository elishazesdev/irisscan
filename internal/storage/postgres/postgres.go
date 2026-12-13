// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package postgres persists indexer state in PostgreSQL: the reorg-aware
// sync cursor, raw position events and pod snapshots, with conflict-safe
// upserts on top of pgx/v5.
package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrReorg — the cursor in the database did not match the expected prev (reorg or someone else's writer).
	// Treatment: RollbackTo(forkBlock, hashOf(forkBlock-1)) -> RebuildPods -> replay.
	ErrReorg = errors.New("reorg detected")
	// ErrCursorNotInitialized — sync_cursor empty; call InitCursor(deployBlock, hash).
	ErrCursorNotInitialized = errors.New("sync cursor not initialized")
	// ErrInvalidCursorRange — next. LastBlock must be strictly larger than prev. LastBlock.
	ErrInvalidCursorRange = errors.New("invalid cursor range")
)

// Database persists the indexer state — sync cursor, events, pod snapshots
// and health rows — on top of a pgx pool.
type Database struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Database {
	return &Database{
		pool: pool,
	}
}

func NewByDSN(ctx context.Context, dsn string) (*Database, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	cfg.MaxConns = 4 // 1 writer + readers

	return newByConfig(ctx, cfg)
}

func newByConfig(ctx context.Context, cfg *pgxpool.Config) (*Database, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		// fallback: change host
		if cfg.ConnConfig.Host != "postgres" {
			cfg.ConnConfig.Host = "postgres"
			return newByConfig(ctx, cfg)
		} else {
			return nil, fmt.Errorf("pool: %w", err)
		}
	}
	return &Database{pool: pool}, nil
}

// InitCursor seeds the sync cursor for a chain; an existing row is left as is.
func (d *Database) InitCursor(ctx context.Context, chainID int32, block int64, hash []byte) error {
	if len(hash) != 32 {
		return fmt.Errorf("init cursor: hash must be 32 bytes, got %d", len(hash))
	}
	_, err := d.pool.Exec(ctx, `
		INSERT INTO sync_cursor (chain_id, last_block, last_block_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (chain_id) DO NOTHING`,
		chainID, block, hash,
	)
	return err
}

// Cursor reads the sync cursor for a chain; a missing row yields nil, nil.
func (d *Database) Cursor(ctx context.Context, chainID int32) (*models.Cursor, error) {
	var c models.Cursor
	err := d.pool.QueryRow(ctx,
		`SELECT chain_id, last_block, last_block_hash FROM sync_cursor WHERE chain_id = $1`,
		chainID,
	).Scan(&c.ChainID, &c.LastBlock, &c.Hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// insertEventSQL inserts an event row, skipping duplicates on
// (chain_id, block_number, log_index).
const insertEventSQL = `
INSERT INTO position_events
  (chain_id, block_number, log_index, block_hash, tx_hash, emitter,
   pod, kind, timestamp, collateral, debt, bond, bond_requirement,
   collateral_index, debt_index, fixed_leg, floating_leg, surplus,
   venue_id, data, payload)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
ON CONFLICT (chain_id, block_number, log_index) DO NOTHING`

// upsertPodSQL inserts a pod snapshot and refreshes an existing one only when
// the incoming state_block is not older.
const upsertPodSQL = `
INSERT INTO pods (
  chain_id, pod, borrower, solver, collateral_token, debt_token,
  maturity, duration, overdue_period, fixed_rate, overdue_rate, bond_lltv, fee,
  venue_bitmap, opened_block, opened_log_index, opened_tx,
  status, collateral, debt, bond, bond_requirement, fixed_leg, floating_leg,
  surplus, collateral_index, debt_index, venue_id, venue_data, last_update,
  state_block, fee_source, updated_at
) VALUES (
  $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,
  $18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32, now()
)
ON CONFLICT (chain_id, pod) DO UPDATE SET
  status           = EXCLUDED.status,
  collateral       = EXCLUDED.collateral,
  debt             = EXCLUDED.debt,
  bond             = EXCLUDED.bond,
  bond_requirement = EXCLUDED.bond_requirement,
  fixed_leg        = EXCLUDED.fixed_leg,
  floating_leg     = EXCLUDED.floating_leg,
  surplus          = EXCLUDED.surplus,
  collateral_index = EXCLUDED.collateral_index,
  debt_index       = EXCLUDED.debt_index,
  venue_id         = EXCLUDED.venue_id,
  venue_data       = EXCLUDED.venue_data,
  last_update      = EXCLUDED.last_update,
  state_block      = EXCLUDED.state_block,
  updated_at       = now()
WHERE pods.state_block <= EXCLUDED.state_block`

// Commit atomically applies a stack of logs: events -> pod snapshots -> cursor.
// The cursor moves only if last_block matches the expected (optimistic blocking against race and reorg).
func (d *Database) Commit(
	ctx context.Context,
	prev models.Cursor,
	next models.Cursor,
	events []models.EventRow,
	pods []models.PodUpsert,
) error {
	if prev.ChainID != next.ChainID {
		return fmt.Errorf("chain id mismatch: prev=%d next=%d", prev.ChainID, next.ChainID)
	}
	if next.LastBlock <= prev.LastBlock {
		return fmt.Errorf("%w: prev=%d next=%d", ErrInvalidCursorRange, prev.LastBlock, next.LastBlock)
	}
	if len(prev.Hash) != 32 || len(next.Hash) != 32 {
		return fmt.Errorf("cursor hash must be 32 bytes (prev=%d, next=%d)", len(prev.Hash), len(next.Hash))
	}

	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var dbBlock int64
	var dbHash []byte
	err = tx.QueryRow(ctx,
		`SELECT last_block, last_block_hash FROM sync_cursor WHERE chain_id = $1 FOR UPDATE`,
		prev.ChainID,
	).Scan(&dbBlock, &dbHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCursorNotInitialized
	}
	if err != nil {
		return err
	}
	if dbBlock != prev.LastBlock || !bytes.Equal(dbHash, prev.Hash) {
		return fmt.Errorf("%w: db=(%d,%x..) prev=(%d,%x..)",
			ErrReorg, dbBlock, dbHash[:4], prev.LastBlock, prev.Hash[:4])
	}

	if len(events) > 0 {
		if err := insertEvents(ctx, tx, events); err != nil {
			return err
		}
	}

	if len(pods) > 0 {
		if err := upsertPods(ctx, tx, pods); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sync_cursor
		SET last_block = $2, last_block_hash = $3, updated_at = now()
		WHERE chain_id = $1`,
		next.ChainID, next.LastBlock, next.Hash,
	); err != nil {
		return fmt.Errorf("advance cursor: %w", err)
	}

	return tx.Commit(ctx)
}

// podColumns is the shared pods projection for the scans (LoadPods,
// LatestPodWithDebt): numeric columns are cast to text (::text) so rows scan
// into plain strings without depending on the pgx numeric codec.
const podColumns = `chain_id, pod, borrower, solver, collateral_token, debt_token,
       maturity, duration, overdue_period,
       fixed_rate::text, overdue_rate::text, bond_lltv::text, fee::text,
       venue_bitmap::text, opened_block, opened_log_index, opened_tx,
       status, collateral::text, debt::text, bond::text, bond_requirement::text,
       fixed_leg::text, floating_leg::text, surplus::text,
       collateral_index::text, debt_index::text,
       		venue_id, venue_data, last_update, state_block, fee_source`

// loadPodsSQL selects the requested pods of a chain.
const loadPodsSQL = `SELECT ` + podColumns + `
FROM pods
WHERE chain_id = $1 AND pod = ANY($2)`

// latestPodWithDebtSQL selects a pod with non-empty debt; active
// (status='active') rows win in ORDER BY — the -health-check default when no
// explicit -pod is given.
const latestPodWithDebtSQL = `SELECT ` + podColumns + `
FROM pods
WHERE chain_id = $1 AND debt > 0
ORDER BY (status = 'active') DESC, last_update DESC
LIMIT 1`

// LoadPods returns the current snapshots of the given pods (pods missing
// from the DB are absent from the map — normal for a new pod before its first
// Take). The backfill calls it before ReduceChunk as the base state of the chunk.
func (d *Database) LoadPods(
	ctx context.Context,
	chainID int32,
	pods []string,
) (map[string]models.PodUpsert, error) {
	out := make(map[string]models.PodUpsert, len(pods))
	if len(pods) == 0 {
		return out, nil
	}

	rows, err := d.pool.Query(ctx, loadPodsSQL, chainID, pods)
	if err != nil {
		return nil, fmt.Errorf("select pods: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		p, err := scanPod(rows)
		if err != nil {
			return nil, err
		}
		out[p.Pod] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// scanner unifies pgx.Row and pgx.Rows behind the same Scan.
type scanner interface {
	Scan(dest ...any) error
}

// scanPod scans one podColumns row into a PodUpsert.
func scanPod(s scanner) (models.PodUpsert, error) {
	var p models.PodUpsert
	var feeSource *string
	err := s.Scan(
		&p.ChainID, &p.Pod, &p.Borrower, &p.Solver, &p.CollateralToken, &p.DebtToken,
		&p.Maturity, &p.Duration, &p.OverduePeriod,
		&p.FixedRate, &p.OverdueRate, &p.BondLltv, &p.Fee,
		&p.VenueBitmap, &p.OpenedBlock, &p.OpenedLogIndex, &p.OpenedTx,
		&p.Status, &p.Collateral, &p.Debt, &p.Bond, &p.BondRequirement,
		&p.FixedLeg, &p.FloatingLeg, &p.Surplus,
		&p.CollateralIndex, &p.DebtIndex,
		&p.VenueID, &p.VenueData, &p.LastUpdate, &p.StateBlock,
		&feeSource,
	)
	if err != nil {
		return p, fmt.Errorf("scan pod: %w", err)
	}
	if feeSource != nil {
		p.FeeSource = *feeSource
	}
	return p, nil
}

// LatestPodWithDebt returns a pod with non-empty debt (active ones first):
// the default pod for -health-check when no explicit -pod is given.
// nil, nil means no such pod exists.
func (d *Database) LatestPodWithDebt(ctx context.Context, chainID int32) (*models.PodUpsert, error) {
	p, err := scanPod(d.pool.QueryRow(ctx, latestPodWithDebtSQL, chainID))
	if errors.Is(err, pgx.ErrNoRows) { // scanPod wraps it with %w
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest pod with debt: %w", err)
	}
	return &p, nil
}

// allNonResolvedSQL selects pods still alive by status (resolved is not
// checked): the selection for the health worker.
const allNonResolvedSQL = `SELECT ` + podColumns + `
FROM pods
WHERE chain_id = $1 AND status IN ('active', 'overdue', 'liquidatable')
ORDER BY last_update DESC`

// AllNonResolved returns pods with status active/overdue/liquidatable (for
// the health worker).
func (d *Database) AllNonResolved(ctx context.Context, chainID int32) ([]models.PodUpsert, error) {
	rows, err := d.pool.Query(ctx, allNonResolvedSQL, chainID)
	if err != nil {
		return nil, fmt.Errorf("select non-resolved pods: %w", err)
	}
	defer rows.Close()

	var out []models.PodUpsert
	for rows.Next() {
		p, err := scanPod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// insertPodHealthSQL inserts a single health worker snapshot row.
const insertPodHealthSQL = `
INSERT INTO pod_health
  (chain_id, pod, block_number, snapshot_at,
   collateral, debt, bond, bond_requirement,
   fixed_leg, floating_leg, surplus,
   collateral_index, debt_index,
   bond_health_factor, liquidatable_at, venue_liquidated,
   candidate, candidate_reasons,
   bond_drawdown, bond_hf)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`

// UpsertPodHealth batch-inserts health worker snapshots. There is no conflict
// clause: the PK (chain_id, pod, snapshot_at) is unique per write moment. An
// empty numeric field string → NULL (0002 semantics); +Inf/unknown HF → NULL —
// the worker passes nil.
func (d *Database) UpsertPodHealth(ctx context.Context, rows []models.PodHealth) error {
	if len(rows) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for i := range rows {
		r := &rows[i]
		var hf any
		if r.BondHealthFactor != nil {
			hf = fmt.Sprintf("%.10f", *r.BondHealthFactor)
		}
		// bond_hf is the canon-named twin of bond_health_factor: same value,
		// same NULL semantics (nil = no obligation / no drawdown).
		var bondHF any
		if r.BondHF != nil {
			bondHF = fmt.Sprintf("%.10f", *r.BondHF)
		}
		b.Queue(insertPodHealthSQL,
			r.ChainID, r.Pod, r.BlockNumber, r.SnapshotAt,
			numOrZeroOrNull(r.Collateral), numOrZeroOrNull(r.Debt),
			numOrZeroOrNull(r.Bond), numOrZeroOrNull(r.BondRequirement),
			numOrZeroOrNull(r.FixedLeg), numOrZeroOrNull(r.FloatingLeg),
			numOrZeroOrNull(r.Surplus), numOrZeroOrNull(r.CollateralIndex),
			numOrZeroOrNull(r.DebtIndex),
			hf, r.LiquidatableAt, r.VenueLiquidated,
			r.Candidate, r.CandidateReasons,
			r.BondDrawdown, bondHF,
		)
	}

	br := d.pool.SendBatch(ctx, b)
	for range rows {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("insert pod_health: %w", err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("insert pod_health batch: %w", err)
	}
	return nil
}

func numOrZeroOrNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// LastEventBlockAtOrBefore returns the last block_number (<= upto) that has
// events and its block_hash — an anchor for finding the common ancestor on a
// reorg (compared against the chain header hash; see indexer.handleReorg).
// ok=false means there are no events for chain_id up to upto at all.
func (d *Database) LastEventBlockAtOrBefore(
	ctx context.Context,
	chainID int32,
	upto int64,
) (int64, []byte, bool, error) {
	var block int64
	var hash []byte
	err := d.pool.QueryRow(ctx, `
		SELECT block_number, block_hash
		FROM position_events
		WHERE chain_id = $1 AND block_number <= $2
		ORDER BY block_number DESC
		LIMIT 1`,
		chainID, upto,
	).Scan(&block, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, false, nil
	}
	if err != nil {
		return 0, nil, false, err
	}
	return block, hash, true, nil
}

// insertEvents queues every event into a single batch inside tx.
func insertEvents(ctx context.Context, tx pgx.Tx, events []models.EventRow) error {
	b := &pgx.Batch{}
	for i := range events {
		e := &events[i]
		b.Queue(insertEventSQL,
			e.ChainID, e.BlockNumber, e.LogIndex, e.BlockHash, e.TxHash, e.Emitter,
			e.Pod, e.Kind, e.Timestamp, e.Collateral, e.Debt, e.Bond, e.BondRequirement,
			e.CollateralIndex, e.DebtIndex, e.FixedLeg, e.FloatingLeg, e.Surplus,
			e.VenueID, e.Data, e.Payload,
		)
	}

	br := tx.SendBatch(ctx, b)
	for range events {
		// RowsAffected == 0 is fine: this is a replay of an already inserted event.
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("insert event: %w", err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("insert events: %w", err)
	}
	return nil
}

func numOrZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

func feeSourceArg(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// upsertPods queues every pod snapshot into a single batch inside tx,
// normalizing empty numerics with numOrZero.
func upsertPods(ctx context.Context, tx pgx.Tx, pods []models.PodUpsert) error {
	b := &pgx.Batch{}
	for i := range pods {
		p := &pods[i]
		b.Queue(upsertPodSQL,
			p.ChainID, p.Pod, p.Borrower, p.Solver, p.CollateralToken, p.DebtToken,
			p.Maturity, p.Duration, p.OverduePeriod,
			numOrZero(p.FixedRate), numOrZero(p.OverdueRate), numOrZero(p.BondLltv), numOrZero(p.Fee),
			numOrZero(p.VenueBitmap), p.OpenedBlock, p.OpenedLogIndex, p.OpenedTx,
			p.Status, numOrZero(p.Collateral), numOrZero(p.Debt), numOrZero(p.Bond),
			numOrZero(p.BondRequirement), numOrZero(p.FixedLeg), numOrZero(p.FloatingLeg),
			numOrZero(p.Surplus), numOrZero(p.CollateralIndex), numOrZero(p.DebtIndex),
			p.VenueID, p.VenueData, p.LastUpdate, p.StateBlock,
			feeSourceArg(p.FeeSource),
		)
	}

	br := tx.SendBatch(ctx, b)
	for range pods {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("upsert pod: %w", err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("upsert pods: %w", err)
	}
	return nil
}

// RollbackTo removes the events of the >=fromBlock branch and places the cursor on fromBlock-1.
// Called after ErrReorg: reread the range.
func (d *Database) RollbackTo(
	ctx context.Context,
	chainID int32,
	fromBlock int64,
	fromBlockHash []byte,
) error {
	if fromBlock <= 1 {
		return fmt.Errorf("rollback: fromBlock must be >= 1, got %d", fromBlock)
	}
	if len(fromBlockHash) != 32 {
		return fmt.Errorf("rollback: hash must be 32 bytes, got %d", len(fromBlockHash))
	}

	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var cur int64
	err = tx.QueryRow(ctx,
		`SELECT last_block FROM sync_cursor WHERE chain_id = $1 FOR UPDATE`,
		chainID,
	).Scan(&cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCursorNotInitialized
	}
	if err != nil {
		return err
	}

	if fromBlock-1 > cur {
		return fmt.Errorf("%w: rollback target %d above cursor %d", ErrInvalidCursorRange, fromBlock, cur)
	}

	if _, err := tx.Exec(ctx,
		`DELETE FROM position_events WHERE chain_id = $1 AND block_number >= $2`,
		chainID, fromBlock,
	); err != nil {
		return fmt.Errorf("delete events: %w", err)
	}

	// The config-event stream is block-keyed like position_events and must roll
	// back with it: fee_eras is derived from it, and a re-read chunk re-inserts
	// both idempotently. venue_state_latest is a snapshot pinned to a block —
	// anything at or above the fork is stale and gets re-sampled.
	for _, q := range []string{
		`DELETE FROM config_events WHERE chain_id = $1 AND block_number >= $2`,
		`DELETE FROM fee_eras WHERE chain_id = $1 AND effective_from_block >= $2`,
		`DELETE FROM unrouted_events WHERE chain_id = $1 AND block_number >= $2`,
		`DELETE FROM venue_state_latest WHERE chain_id = $1 AND block_number >= $2`,
	} {
		if _, err := tx.Exec(ctx, q, chainID, fromBlock); err != nil {
			return fmt.Errorf("delete config state: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sync_cursor
		SET last_block = $2, last_block_hash = $3, updated_at = now()
		WHERE chain_id = $1 AND last_block >= $2`,
		chainID, fromBlock-1, fromBlockHash,
	); err != nil {
		return fmt.Errorf("rewind cursor: %w", err)
	}

	return tx.Commit(ctx)
}

// RebuildPods completely rebuilds the pods replay position_events (the only source of truth).
// reduce — the same reducer function as In the live pipeline of the indexer: the snapshot after reassembly is identical to the naive one.
// pass through the chain. Returns the number of pods. // Locks: reads through the pool, writes in a single transaction. In single-writer
// The MVP is called only after RollbackTo, outside parallel Commits.
func (d *Database) RebuildPods(
	ctx context.Context,
	chainID int32,
	reduce func(models.EventRow) (*models.PodUpsert, error),
) (int, error) {
	states := make(map[string]models.PodUpsert)

	rows, err := d.pool.Query(ctx, `
		SELECT chain_id, block_number, log_index, block_hash, tx_hash, emitter,
		       pod, kind, timestamp, collateral, debt, bond, bond_requirement,
		       collateral_index, debt_index, fixed_leg, floating_leg, surplus,
		       venue_id, data, payload
		FROM position_events
		WHERE chain_id = $1
		ORDER BY block_number, log_index`,
		chainID,
	)
	if err != nil {
		return 0, fmt.Errorf("select events: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return 0, err
		}
		// Claim/Claimable rows are stored for the ledger replay but carry no
		// pod: the reducer folds pod events only.
		if ev.Pod == "" {
			continue
		}
		p, err := reduce(ev)
		if err != nil {
			return 0, fmt.Errorf("reduce %s @%d/%d: %w", ev.Kind, ev.BlockNumber, ev.LogIndex, err)
		}
		if p != nil {
			states[p.Pod] = *p
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM pods WHERE chain_id = $1`, chainID); err != nil {
		return 0, fmt.Errorf("clear pods: %w", err)
	}
	if len(states) > 0 {
		pods := make([]models.PodUpsert, 0, len(states))
		for _, p := range states {
			pods = append(pods, p)
		}
		if err := upsertPods(ctx, tx, pods); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(states), nil
}

// Events iterates events in chain order (for debugging/reconciliation).
func (d *Database) Events(
	ctx context.Context,
	chainID int32,
	fn func(models.EventRow) error,
) error {
	rows, err := d.pool.Query(ctx, `
		SELECT chain_id, block_number, log_index, block_hash, tx_hash, emitter,
		       pod, kind, timestamp, collateral, debt, bond, bond_requirement,
		       collateral_index, debt_index, fixed_leg, floating_leg, surplus,
		       venue_id, data, payload
		FROM position_events
		WHERE chain_id = $1
		ORDER BY block_number, log_index`,
		chainID,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return err
		}
		if err := fn(ev); err != nil {
			return err
		}
	}
	return rows.Err()
}

// scanEvent scans one position_events row into an EventRow.
func scanEvent(rows pgx.Rows) (models.EventRow, error) {
	var e models.EventRow
	err := rows.Scan(
		&e.ChainID, &e.BlockNumber, &e.LogIndex, &e.BlockHash, &e.TxHash, &e.Emitter,
		&e.Pod, &e.Kind, &e.Timestamp, &e.Collateral, &e.Debt, &e.Bond, &e.BondRequirement,
		&e.CollateralIndex, &e.DebtIndex, &e.FixedLeg, &e.FloatingLeg, &e.Surplus,
		&e.VenueID, &e.Data, &e.Payload,
	)
	if err != nil {
		return e, fmt.Errorf("scan event: %w", err)
	}
	return e, nil
}

// ---- Read-only queries backing GET /v1/* (internal/api). ----
// These read PostgreSQL only — never the chain. List methods fetch limit+1
// rows to report hasMore, from which the API derives next_cursor.

// podHealthColumns selects one pod_health row, coercing NULLs so the values
// scan into models.PodHealth: numerics become text ('0' when NULL),
// bond_health_factor becomes float8 (NULL stays NULL -> nil pointer),
// liquidatable_at defaults to 0 and candidate_reasons to an empty array.
const podHealthColumns = `chain_id, pod, block_number, snapshot_at,
       COALESCE(collateral::text, '0'), COALESCE(debt::text, '0'),
       COALESCE(bond::text, '0'), COALESCE(bond_requirement::text, '0'),
       COALESCE(fixed_leg::text, '0'), COALESCE(floating_leg::text, '0'),
       COALESCE(surplus::text, '0'), COALESCE(collateral_index::text, '0'),
       COALESCE(debt_index::text, '0'),
       bond_health_factor::float8, COALESCE(liquidatable_at, 0),
       venue_liquidated, candidate, COALESCE(candidate_reasons, '{}'::text[])`

// scanPodHealth scans one podHealthColumns row into a PodHealth.
func scanPodHealth(s scanner) (models.PodHealth, error) {
	var h models.PodHealth
	err := s.Scan(
		&h.ChainID, &h.Pod, &h.BlockNumber, &h.SnapshotAt,
		&h.Collateral, &h.Debt, &h.Bond, &h.BondRequirement,
		&h.FixedLeg, &h.FloatingLeg, &h.Surplus,
		&h.CollateralIndex, &h.DebtIndex,
		&h.BondHealthFactor, &h.LiquidatableAt, &h.VenueLiquidated,
		&h.Candidate, &h.CandidateReasons,
	)
	if err != nil {
		return h, fmt.Errorf("scan pod_health: %w", err)
	}
	return h, nil
}

// StatusCounts returns the sync-cursor position, the log-ingestion progress
// (max indexed event block) and the row counts for GET /v1/status. It never
// queries the chain.
func (d *Database) StatusCounts(ctx context.Context, chainID int32) (models.StatusCounts, error) {
	var sc models.StatusCounts
	err := d.pool.QueryRow(ctx,
		`SELECT last_block, updated_at FROM sync_cursor WHERE chain_id = $1`,
		chainID,
	).Scan(&sc.CursorBlock, &sc.CursorUpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sc, fmt.Errorf("status cursor: %w", err)
	}
	if err := d.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(block_number), 0), COUNT(*) FROM position_events WHERE chain_id = $1`,
		chainID,
	).Scan(&sc.LastEventBlock, &sc.Events); err != nil {
		return sc, fmt.Errorf("status events: %w", err)
	}
	if err := d.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM pods WHERE chain_id = $1`,
		chainID,
	).Scan(&sc.Pods); err != nil {
		return sc, fmt.Errorf("status pods: %w", err)
	}
	return sc, nil
}

// StatusBreakdown returns the pod count per status (capacity bar + the SSE
// tick payload). HTML/SSE only — the JSON /v1 handlers must NOT call it; they
// use StatusCounts. chainID is included for consistency with every other store
// method (the query filters by it).
func (d *Database) StatusBreakdown(ctx context.Context, chainID int32) (map[string]int64, error) {
	rows, err := d.pool.Query(ctx,
		`SELECT status, COUNT(*) FROM pods WHERE chain_id = $1 GROUP BY status`,
		chainID,
	)
	if err != nil {
		return nil, fmt.Errorf("status breakdown: %w", err)
	}
	defer rows.Close()

	out := make(map[string]int64)
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, fmt.Errorf("status breakdown scan: %w", err)
		}
		out[status] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// exposureSplitSQL counts the pods per exposure bucket from the BALANCES —
// never from pods.status, which is a lifecycle marker frozen at event time.
const exposureSplitSQL = `
SELECT count(*) FILTER (WHERE debt > 0),
       count(*) FILTER (WHERE debt = 0 AND bond > 0),
       count(*) FILTER (WHERE debt = 0 AND bond = 0 AND surplus = 0)
FROM pods
WHERE chain_id = $1`

// ExposureSplit returns the pod counts behind the summary line
// "N with debt · M bond only · K empty" (V4.3.3). HTML only — the JSON
// /v1 handlers must NOT call it.
func (d *Database) ExposureSplit(ctx context.Context, chainID int32) (models.ExposureSplit, error) {
	var s models.ExposureSplit
	if err := d.pool.QueryRow(ctx, exposureSplitSQL, chainID).
		Scan(&s.Debt, &s.BondOnly, &s.Empty); err != nil {
		return models.ExposureSplit{}, fmt.Errorf("exposure split: %w", err)
	}
	return s, nil
}

// feeRecipientTimelineSQL reads the SetFeeRecipient history in chain order —
// the source of the block-aware fee recipient (V6.2).
const feeRecipientTimelineSQL = `
SELECT block_number, payload->>'newFeeRecipient'
FROM config_events
WHERE chain_id = $1 AND kind = 'SetFeeRecipient'
ORDER BY block_number`

// FeeRecipientTimeline returns every SetFeeRecipient of the chain, oldest
// first. An empty result means the protocol never set one — callers then keep
// every claimable in the pool.
func (d *Database) FeeRecipientTimeline(ctx context.Context, chainID int32) ([]models.FeeRecipientChange, error) {
	rows, err := d.pool.Query(ctx, feeRecipientTimelineSQL, chainID)
	if err != nil {
		return nil, fmt.Errorf("fee recipient timeline: %w", err)
	}
	defer rows.Close()

	var out []models.FeeRecipientChange
	for rows.Next() {
		var c models.FeeRecipientChange
		var addr *string
		if err := rows.Scan(&c.Block, &addr); err != nil {
			return nil, fmt.Errorf("fee recipient timeline scan: %w", err)
		}
		if addr != nil {
			c.Address = strings.ToLower(*addr)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PodHealthByPods returns the freshest pod_health row for each of the given
// pods (registry HF column). HTML/SSE only — the JSON /v1
// handlers must NOT call it. An empty input returns an empty map without a
// query.
func (d *Database) PodHealthByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodHealth, error) {
	out := make(map[string]models.PodHealth, len(pods))
	if len(pods) == 0 {
		return out, nil
	}
	rows, err := d.pool.Query(ctx,
		`SELECT DISTINCT ON (pod) `+podHealthColumns+`
		 FROM pod_health
		 WHERE chain_id = $1 AND pod = ANY($2)
		 ORDER BY pod, snapshot_at DESC`,
		chainID, pods,
	)
	if err != nil {
		return nil, fmt.Errorf("pod health by pods: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		h, err := scanPodHealth(rows)
		if err != nil {
			return nil, err
		}
		out[h.Pod] = h
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// listPodsSQL selects a page of pods ordered by (state_block DESC, pod DESC).
// hasCursor=false disables the keyset predicate (first page).
const listPodsSQL = `SELECT ` + podColumns + `
FROM pods
WHERE chain_id = $1
  AND ($2 = '' OR status = $2)
  AND (NOT $3 OR (state_block, pod) < ($4, $5))
ORDER BY state_block DESC, pod DESC
LIMIT $6`

// ListPods returns up to limit pods (optionally filtered by status) after the
// given keyset position; hasMore reports whether another page exists.
func (d *Database) ListPods(
	ctx context.Context,
	chainID int32,
	status string,
	limit int,
	hasCursor bool,
	afterStateBlock int64,
	afterPod string,
) ([]models.PodUpsert, bool, error) {
	rows, err := d.pool.Query(ctx, listPodsSQL, chainID, status, hasCursor, afterStateBlock, afterPod, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list pods: %w", err)
	}
	defer rows.Close()

	var out []models.PodUpsert
	for rows.Next() {
		p, err := scanPod(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// GetPod returns a pod with its freshest pod_health snapshot. health is nil
// when the pod has no snapshots; both are nil when the pod does not exist.
func (d *Database) GetPod(ctx context.Context, chainID int32, pod string) (*models.PodUpsert, *models.PodHealth, error) {
	p, err := scanPod(d.pool.QueryRow(ctx,
		`SELECT `+podColumns+` FROM pods WHERE chain_id = $1 AND pod = $2`,
		chainID, pod))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get pod: %w", err)
	}

	h, err := scanPodHealth(d.pool.QueryRow(ctx,
		`SELECT `+podHealthColumns+` FROM pod_health
		 WHERE chain_id = $1 AND pod = $2
		 ORDER BY snapshot_at DESC LIMIT 1`,
		chainID, pod))
	if errors.Is(err, pgx.ErrNoRows) {
		return &p, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get pod health: %w", err)
	}
	return &p, &h, nil
}

// eventColumns lists the position_events columns read by the API (same order
// as models.EventRow / scanEvent).
const eventColumns = `chain_id, block_number, log_index, block_hash, tx_hash, emitter,
       pod, kind, timestamp, collateral, debt, bond, bond_requirement,
       collateral_index, debt_index, fixed_leg, floating_leg, surplus,
       venue_id, data, payload`

// listPodEventsSQL selects a page of a pod's events ordered by
// (block_number DESC, log_index DESC); hasCursor=false disables the keyset.
const listPodEventsSQL = `SELECT ` + eventColumns + `
FROM position_events
WHERE chain_id = $1 AND pod = $2
  AND (NOT $3 OR (block_number, log_index) < ($4, $5))
ORDER BY block_number DESC, log_index DESC
LIMIT $6`

// ListPodEvents returns up to limit events for a pod after the given keyset
// position; hasMore reports whether another page exists.
func (d *Database) ListPodEvents(
	ctx context.Context,
	chainID int32,
	pod string,
	limit int,
	hasCursor bool,
	afterBlock int64,
	afterLogIndex int32,
) ([]models.EventRow, bool, error) {
	rows, err := d.pool.Query(ctx, listPodEventsSQL, chainID, pod, hasCursor, afterBlock, afterLogIndex, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list pod events: %w", err)
	}
	defer rows.Close()

	var out []models.EventRow
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// latestPodHealthSQL returns the freshest pod_health row per pod (DISTINCT ON),
// optionally restricted to candidates, ordered by pod DESC for a stable keyset.
const latestPodHealthSQL = `SELECT ` + podHealthColumns + `
FROM (
  SELECT DISTINCT ON (pod) *
  FROM pod_health
  WHERE chain_id = $1
  ORDER BY pod DESC, snapshot_at DESC
) freshest
WHERE (NOT $2 OR candidate)
  AND (NOT $3 OR pod < $4)
ORDER BY pod DESC
LIMIT $5`

// LatestPodHealth returns the freshest snapshot per pod (optionally only
// candidates) after the given keyset position; hasMore reports another page.
func (d *Database) LatestPodHealth(
	ctx context.Context,
	chainID int32,
	candidateOnly bool,
	limit int,
	hasCursor bool,
	afterPod string,
) ([]models.PodHealth, bool, error) {
	rows, err := d.pool.Query(ctx, latestPodHealthSQL, chainID, candidateOnly, hasCursor, afterPod, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("latest pod health: %w", err)
	}
	defer rows.Close()

	var out []models.PodHealth
	for rows.Next() {
		h, err := scanPodHealth(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// podHealthHistorySQL selects a pod's snapshots newest-first, optionally
// bounded by from/to (unix seconds, nil = unbounded).
const podHealthHistorySQL = `SELECT ` + podHealthColumns + `
FROM pod_health
WHERE chain_id = $1 AND pod = $2
  AND ($3::timestamptz IS NULL OR snapshot_at >= $3)
  AND ($4::timestamptz IS NULL OR snapshot_at <= $4)
ORDER BY snapshot_at DESC
LIMIT $5`

// PodHealthHistory returns a pod's health snapshots newest-first within
// [from, to] (unix seconds; nil = unbounded), up to limit rows.
func (d *Database) PodHealthHistory(
	ctx context.Context,
	chainID int32,
	pod string,
	from, to *int64,
	limit int,
) ([]models.PodHealth, error) {
	// Typed *time.Time (not any) so pgx always sends a timestamptz param:
	// an untyped nil made PostgreSQL fail with 42P08 "could not determine data
	// type of parameter $3". nil stays NULL (unbounded side of the window).
	var fromArg, toArg *time.Time
	if from != nil {
		t := time.Unix(*from, 0).UTC()
		fromArg = &t
	}
	if to != nil {
		t := time.Unix(*to, 0).UTC()
		toArg = &t
	}

	rows, err := d.pool.Query(ctx, podHealthHistorySQL, chainID, pod, fromArg, toArg, limit)
	if err != nil {
		return nil, fmt.Errorf("pod health history: %w", err)
	}
	defer rows.Close()

	var out []models.PodHealth
	for rows.Next() {
		h, err := scanPodHealth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// PrunePodHealth deletes pod_health snapshots older than olderThanDays and
// returns the number of rows removed. It backs the health worker's retention
// step (indexer.pod_health_retention_days); olderThanDays <= 0 is a no-op.
func (d *Database) PrunePodHealth(ctx context.Context, olderThanDays int) (int64, error) {
	if olderThanDays <= 0 {
		return 0, nil
	}
	tag, err := d.pool.Exec(ctx,
		`DELETE FROM pod_health WHERE snapshot_at < now() - ($1 * interval '1 day')`,
		olderThanDays,
	)
	if err != nil {
		return 0, fmt.Errorf("prune pod_health: %w", err)
	}
	return tag.RowsAffected(), nil
}

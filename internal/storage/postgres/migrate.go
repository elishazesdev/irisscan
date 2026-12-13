package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
)

const schemaMigrationsTable = "schema_migrations"

const createMigrationsTableSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version    text PRIMARY KEY,
	applied_at timestamptz NOT NULL DEFAULT now()
)`

const recordMigrationSQL = `
INSERT INTO schema_migrations (version) VALUES ($1)
ON CONFLICT (version) DO NOTHING`

// Migrate applies every pending <name>.up.sql of fsys in filename order and
// returns the files it applied (empty when the schema was already current).
//
// fsys must be rooted at the migration files (see cmd/irisscan.migrationsFS):
// the glob is "*.up.sql", so the .down.sql files are never touched.
//
// Guarantees:
//   - idempotent: an already recorded file is skipped, and every statement of
//     the files is guarded with IF NOT EXISTS, so a database migrated by an
//     external tool (the test container, a manual psql run) is adopted rather
//     than broken;
//   - atomic per file: a failing migration rolls back and is not recorded, so
//     the next start retries it instead of half-applying the schema.
func (d *Database) Migrate(ctx context.Context, fsys fs.FS) ([]string, error) {
	names, err := fs.Glob(fsys, "*.up.sql")
	if err != nil {
		return nil, fmt.Errorf("glob migrations: %w", err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no *.up.sql migrations in the source")
	}
	sort.Strings(names)

	if _, err := d.pool.Exec(ctx, createMigrationsTableSQL); err != nil {
		return nil, fmt.Errorf("create %s: %w", schemaMigrationsTable, err)
	}
	applied, err := d.appliedMigrations(ctx)
	if err != nil {
		return nil, err
	}

	done := make([]string, 0, len(names))
	for _, name := range names {
		if _, ok := applied[name]; ok {
			continue
		}
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		if err := d.applyMigration(ctx, name, string(body)); err != nil {
			return nil, err
		}
		done = append(done, name)
	}
	return done, nil
}

func (d *Database) appliedMigrations(ctx context.Context) (map[string]struct{}, error) {
	rows, err := d.pool.Query(ctx, `SELECT version FROM `+schemaMigrationsTable)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", schemaMigrationsTable, err)
	}
	defer rows.Close()

	out := make(map[string]struct{})
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scan %s: %w", schemaMigrationsTable, err)
		}
		out[version] = struct{}{}
	}
	return out, rows.Err()
}

func (d *Database) applyMigration(ctx context.Context, version, body string) error {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin %s: %w", version, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Conn().PgConn().Exec(ctx, body).ReadAll(); err != nil {
		return fmt.Errorf("apply %s: %w", version, err)
	}
	if _, err := tx.Exec(ctx, recordMigrationSQL, version); err != nil {
		return fmt.Errorf("record %s: %w", version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit %s: %w", version, err)
	}
	return nil
}

// ResetSchema drops and recreates the public schema.
func (d *Database) ResetSchema(ctx context.Context) error {
	err := func() error {
		conn, err := d.pool.Acquire(ctx)
		if err != nil {
			return err
		}
		defer conn.Release()

		// One simple-protocol round trip: the three statements run as a single
		// implicit transaction, so a failure cannot leave a half-dropped schema.
		if _, err := conn.Conn().PgConn().Exec(ctx, `
DROP SCHEMA public CASCADE;
CREATE SCHEMA public;
GRANT ALL ON SCHEMA public TO public;
`).ReadAll(); err != nil {
			return err
		}
		return nil
	}()
	if err != nil {
		return fmt.Errorf("reset schema: %w", err)
	}

	d.pool.Reset()
	return nil
}

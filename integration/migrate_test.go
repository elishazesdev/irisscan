//go:build integration

package integration

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigrateIsIdempotentAndRebuilds(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	migrations := migrationsFS()

	applied, err := EnvChain.Store.Migrate(ctx, migrations)
	r.NoError(err)
	r.Empty(applied, "migrations must be idempotent, got %v", applied)

	r.NoError(EnvChain.Store.ResetSchema(ctx))
	for _, table := range []string{"pods", "position_events", "pod_analytics", "schema_migrations"} {
		r.False(tableExists(t, table), "%s must be gone after ResetSchema", table)
	}

	applied, err = EnvChain.Store.Migrate(ctx, migrations)
	r.NoError(err)
	r.NotEmpty(applied, "a fresh schema must apply every migration")
	for _, table := range []string{
		"pods", "position_events", "pod_analytics", "pod_entries",
		"pod_health", "sync_cursor", "schema_migrations",
	} {
		r.True(tableExists(t, table), "%s must exist after Migrate", table)
	}

	r.NoError(NewTestBackfill(t).Run(ctx), "restore the fixture data")
}

func tableExists(t *testing.T, name string) bool {
	t.Helper()
	var reg *string
	err := EnvChain.Pool.QueryRow(t.Context(), "SELECT to_regclass($1)", name).Scan(&reg)
	require.NoErrorf(t, err, "to_regclass(%s)", name)
	return reg != nil
}

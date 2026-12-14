//go:build integration

package integration_postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/integration"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPodHealthByPods_AllPaths(t *testing.T) {
	env := integration.GetEnvChain(t)
	ResetDatabase(t, env.Pool)
	ctx := t.Context()
	r := require.New(t)

	const (
		chainID     = 1
		zeroPod     = "0x0000000000000000000000000000000000000001"
		positivePod = "0x0000000000000000000000000000000000000002"
		inactivePod = "0x0000000000000000000000000000000000000003"
		venueIndex  = "1000000000000000000000000000"
	)

	now := time.Now().UTC().Truncate(time.Microsecond)
	zeroDrawdown := "0"
	positiveDrawdown := "500000000000000000"
	finiteHF := 1.8 // 90% threshold / 50% drawdown

	base := models.PodHealth{
		ChainID:         chainID,
		BlockNumber:     100,
		SnapshotAt:      now,
		Collateral:      "20000",
		Debt:            "10000",
		Bond:            "1000",
		BondRequirement: "1000",
		FixedLeg:        "100",
		FloatingLeg:     "100",
		Surplus:         "0",
		CollateralIndex: venueIndex,
		DebtIndex:       venueIndex,
	}

	zero := base
	zero.Pod = zeroPod
	zero.BondDrawdown = &zeroDrawdown
	// BondHF is nil: measured zero drawdown has no finite HF.

	positive := base
	positive.Pod = positivePod
	positive.FloatingLeg = "600"
	positive.BondDrawdown = &positiveDrawdown
	positive.BondHF = &finiteHF
	positive.BondHealthFactor = &finiteHF

	inactive := base
	inactive.Pod = inactivePod
	inactive.Debt = "0"
	inactive.Bond = "0"
	inactive.BondRequirement = "0"
	inactive.FixedLeg = "0"
	inactive.FloatingLeg = "0"
	// Both BondDrawdown and BondHF are nil.

	older := positive
	older.Pod = zeroPod
	older.BlockNumber = 99
	older.SnapshotAt = now.Add(-time.Minute)

	r.NoError(env.Store.UpsertPodHealth(ctx, []models.PodHealth{
		zero, positive, inactive, older, // Insert the older snapshot last.
	}), "failed upsert pod health")

	got, err := env.Store.PodHealthByPods(
		ctx, chainID, []string{zeroPod, positivePod, inactivePod},
	)
	r.NoError(err, "failed pod health by pods")
	r.Len(got, 3)
	r.Contains(got, zeroPod)
	r.Contains(got, positivePod)
	r.Contains(got, inactivePod)

	zeroRow := got[zeroPod]
	r.Equal(zero.BlockNumber, zeroRow.BlockNumber)
	r.NotNil(zeroRow.BondDrawdown)
	r.Equal("0", *zeroRow.BondDrawdown)
	r.Nil(zeroRow.BondHF)

	positiveRow := got[positivePod]
	r.NotNil(positiveRow.BondDrawdown)
	r.Equal(positiveDrawdown, *positiveRow.BondDrawdown)
	r.NotNil(positiveRow.BondHF)
	r.InDelta(finiteHF, *positiveRow.BondHF, 1e-10)

	inactiveRow := got[inactivePod]
	r.Equal("0", inactiveRow.BondRequirement)
	r.Nil(inactiveRow.BondDrawdown)
	r.Nil(inactiveRow.BondHF)
}

func ResetDatabase(t *testing.T, pool *pgxpool.Pool) {
	rows, err := pool.Query(t.Context(), `
		SELECT schemaname, tablename
		FROM pg_tables
		WHERE schemaname = 'public'
	`)
	if err != nil {
		t.Fatalf("failed execute query: %v", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var schema, table string
		if err := rows.Scan(&schema, &table); err != nil {
			t.Fatalf("failed scan rows: %v", err)
		}
		tables = append(tables, pgx.Identifier{schema, table}.Sanitize())
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows scanner failed: %v", err)
	}
	if len(tables) == 0 {
		t.Fatalf("tables is empty")
	}

	sql := "TRUNCATE TABLE " + strings.Join(tables, ", ") +
		" RESTART IDENTITY CASCADE"

	_, err = pool.Exec(t.Context(), sql)
	if err != nil {
		t.Fatalf("failed execute: %v", err)
	}
}

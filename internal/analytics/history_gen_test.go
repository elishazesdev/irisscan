package analytics

// One-shot dump of the two tables the V7.1 bootstrap test replays:
// position_events (the whole history) and config_events (the SetFeeRecipient
// timeline). The committed file is what makes the test hermetic — it must be
// the REAL rows, so the test proves the production wiring on production data
// without needing the database.
//
// Skipped unless IRIS_GEN=1.

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const (
	historyFile = "testdata/history_chain1.json"
	historyDSN  = "host=127.0.0.1 port=5432 user=iris_test dbname=iris_db sslmode=disable"
)

// historyDoc is testdata/history_chain1.json.
type historyDoc struct {
	ChainID      int32                `json:"chainId"`
	ConfigEvents []models.ConfigEvent `json:"configEvents"`
	Events       []models.EventRow    `json:"events"`
}

// TestGenHistoryFixture dumps position_events + config_events.
func TestGenHistoryFixture(t *testing.T) {
	if os.Getenv("IRIS_GEN") == "" {
		t.Skip("set IRIS_GEN=1 to regenerate")
	}
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, historyDSN)
	require.NoError(t, err, "connect to the indexer database")
	defer func() { _ = conn.Close(ctx) }()

	doc := historyDoc{ChainID: 1}

	rows, err := conn.Query(ctx, `
		SELECT chain_id, block_number, log_index, block_hash, tx_hash, emitter,
		       pod, kind, timestamp, collateral, debt, bond, bond_requirement,
		       collateral_index, debt_index, fixed_leg, floating_leg, surplus,
		       venue_id, data, payload
		FROM position_events WHERE chain_id = 1
		ORDER BY block_number, log_index`)
	require.NoError(t, err)
	for rows.Next() {
		var e models.EventRow
		require.NoError(t, rows.Scan(
			&e.ChainID, &e.BlockNumber, &e.LogIndex, &e.BlockHash, &e.TxHash, &e.Emitter,
			&e.Pod, &e.Kind, &e.Timestamp, &e.Collateral, &e.Debt, &e.Bond, &e.BondRequirement,
			&e.CollateralIndex, &e.DebtIndex, &e.FixedLeg, &e.FloatingLeg, &e.Surplus,
			&e.VenueID, &e.Data, &e.Payload))
		doc.Events = append(doc.Events, e)
	}
	require.NoError(t, rows.Err())
	rows.Close()
	require.NotEmpty(t, doc.Events)

	ce, err := conn.Query(ctx, `
		SELECT chain_id, block_number, log_index, block_ts, tx_hash, kind, payload, topic0
		FROM config_events WHERE chain_id = 1
		ORDER BY block_number, log_index`)
	require.NoError(t, err)
	for ce.Next() {
		var c models.ConfigEvent
		require.NoError(t, ce.Scan(&c.ChainID, &c.BlockNumber, &c.LogIndex, &c.BlockTs,
			&c.TxHash, &c.Kind, &c.Payload, &c.Topic0))
		doc.ConfigEvents = append(doc.ConfigEvents, c)
	}
	require.NoError(t, ce.Err())
	ce.Close()

	raw, err := json.MarshalIndent(doc, "", " ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(historyFile, append(raw, '\n'), 0o644))
	t.Logf("wrote %s: %d events, %d config events",
		historyFile, len(doc.Events), len(doc.ConfigEvents))
}

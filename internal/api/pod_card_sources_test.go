package api

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

func cardSection(t *testing.T, body, start, end string) string {
	t.Helper()
	if !strings.Contains(body, start) {
		t.Fatalf("card is missing the %q marker", start)
	}
	got := between(body, start, end)
	if got == "" && end != "" && strings.Contains(body, end) && strings.Index(body, end) < strings.Index(body, start) {
		t.Fatalf("marker %q comes before %q — the sections are out of order", end, start)
	}
	return got
}

func metricValue(block, label string) string {
	i := strings.Index(block, label)
	if i < 0 {
		return ""
	}
	rest := block[i:]
	const open = `<span class="tabular">`
	j := strings.Index(rest, open)
	if j < 0 {
		return ""
	}
	rest = rest[j+len(open):]
	k := strings.Index(rest, "</span>")
	if k < 0 {
		return ""
	}
	return rest[:k]
}

func strPtr(s string) *string   { return &s }
func f64Ptr(f float64) *float64 { return &f }
func i16Ptr(v int16) *int16     { return &v }

func freshVenueRow(pod string) models.VenueStateLatest {
	return models.VenueStateLatest{
		Pod:         pod,
		BlockNumber: 2_222_222,
		BlockTs:     time.Now().Unix(),
		VenueID:     1,
		Adapter:     "0xd64667d3162c49149cf455780d1e002664232f67",
		Lltv:        strPtr("860000000000000000"),
		LltvSource:  strPtr("market_data"),
		VenueDebt:   strPtr("9611550000"),
		VenueHF:     strPtr("1689401072531970408"),
		UpdatedAt:   time.Now(),
	}
}

func renderCard(t *testing.T, store Store, oracle VenueIndices) string {
	t.Helper()
	srv := newTestServer(store, oracle, Config{
		Mode:                   string(ModeRelease),
		Tokens:                 mainnetTokens(),
		HealthSnapshotInterval: time.Minute, // → stale after 3 minutes
	})
	return assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)
}

func withHealth(store *mockStore, row *models.PodHealth, err error) *mockStore {
	store.podHealthByPods = func(context.Context, int32, []string) (map[string]models.PodHealth, error) {
		if err != nil {
			return nil, err
		}
		out := map[string]models.PodHealth{}
		if row != nil {
			out[podA] = *row
		}
		return out, nil
	}
	return store
}

func withVenue(store *mockStore, row *models.VenueStateLatest, err error) *mockStore {
	store.venueStateByPods = func(context.Context, int32, []string) (map[string]models.VenueStateLatest, error) {
		if err != nil {
			return nil, err
		}
		out := map[string]models.VenueStateLatest{}
		if row != nil {
			out[podA] = *row
		}
		return out, nil
	}
	return store
}

func TestPodCardBondMetricStates(t *testing.T) {
	zero, positive := "0", "500000000000000000"

	for _, tc := range []struct {
		name string
		row  *models.PodHealth
		hf   string
		dd   string
	}{
		{
			// The field-report example: drawdown measured 0, no finite HF,
			// an active bond requirement.
			name: "measured zero drawdown with an active obligation",
			row: &models.PodHealth{
				Pod: podA, BondRequirement: "1000",
				BondDrawdown: &zero, SnapshotAt: time.Now(), BlockNumber: 1111111,
			},
			hf: "No drawdown", dd: "0.00%",
		},
		{
			name: "positive drawdown with a finite HF",
			row: &models.PodHealth{
				Pod: podA, BondRequirement: "1000",
				BondDrawdown: &positive, BondHF: f64Ptr(1.8),
				SnapshotAt: time.Now(), BlockNumber: 1111111,
			},
			hf: "1.8", dd: "50.00%",
		},
		{
			name: "confirmed absence of a bond obligation",
			row: &models.PodHealth{
				Pod: podA, BondRequirement: "0",
				SnapshotAt: time.Now(), BlockNumber: 1111111,
			},
			hf: "Not applicable", dd: "Not applicable",
		},
		{
			name: "active obligation but the metric is missing",
			row: &models.PodHealth{
				Pod: podA, BondRequirement: "1000",
				SnapshotAt: time.Now(), BlockNumber: 1111111,
			},
			hf: "Unavailable", dd: "Unavailable",
		},
		{
			name: "positive drawdown without a finite HF",
			row: &models.PodHealth{
				Pod: podA, BondRequirement: "1000",
				BondDrawdown: &positive,
				SnapshotAt:   time.Now(), BlockNumber: 1111111,
			},
			hf: "Unavailable", dd: "50.00%",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := renderCard(t, withHealth(cardStore(samplePodCard(podA), nil), tc.row, nil), nil)
			bond := cardSection(t, body, `id="risk-bond"`, `id="settlement"`)

			require.Equal(t, tc.hf, metricValue(bond, "BOND HF"), "BOND HF row")
			require.Equal(t, tc.dd, metricValue(bond, "BOND DRAWDOWN"), "BOND DRAWDOWN row")
			// The text must never travel through a numeric formatter.
			require.NotContains(t, bond, "No drawdown%", "a status word must not get a percent sign")
			require.NotContains(t, bond, "—%", "a status word must not get a percent sign")
		})
	}

	t.Run("successful query with no row", func(t *testing.T) {
		body := renderCard(t, withHealth(cardStore(samplePodCard(podA), nil), nil, nil), nil)
		bond := cardSection(t, body, `id="risk-bond"`, `id="settlement"`)

		require.Equal(t, "No health snapshot available", metricValue(bond, "BOND HF"))
		require.Equal(t, "No health snapshot available", metricValue(bond, "BOND DRAWDOWN"))
		require.NotContains(t, bond, "No drawdown",
			"an absent snapshot must not be reported as a measured zero")
	})

	t.Run("failed query", func(t *testing.T) {
		store := withHealth(cardStore(samplePodCard(podA), nil), nil,
			errors.New(`pq: relation "pod_health" does not exist`))
		body := renderCard(t, store, nil)
		bond := cardSection(t, body, `id="risk-bond"`, `id="settlement"`)

		require.Equal(t, "Unavailable", metricValue(bond, "BOND HF"))
		require.Equal(t, "Unavailable", metricValue(bond, "BOND DRAWDOWN"))
		require.NotContains(t, body, "pq:", "a raw SQL error must never reach the user")
	})
}

func TestPodCardVenueMetricStates(t *testing.T) {
	t.Run("finite HF", func(t *testing.T) {
		row := freshVenueRow(podA)
		body := renderCard(t, withVenue(cardStore(samplePodCard(podA), nil), &row, nil), nil)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Equal(t, "1.6894", metricValue(venue, "VENUE HF"))
		require.Equal(t, "86.00%", metricValue(venue, "VENUE LLTV"))
		require.Contains(t, venue, "LLTV source · market_data")
	})

	t.Run("zero venue debt confirmed by the venue slice", func(t *testing.T) {
		row := freshVenueRow(podA)
		row.VenueDebt = strPtr("0")
		row.VenueHF = nil // a ratio over zero debt is undefined
		body := renderCard(t, withVenue(cardStore(samplePodCard(podA), nil), &row, nil), nil)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Equal(t, "No venue debt", metricValue(venue, "VENUE HF"))
		require.Equal(t, "86.00%", metricValue(venue, "VENUE LLTV"),
			"the threshold is independent of the debt and stays a number")
	})

	t.Run("row without an HF", func(t *testing.T) {
		row := freshVenueRow(podA)
		row.VenueHF = nil
		body := renderCard(t, withVenue(cardStore(samplePodCard(podA), nil), &row, nil), nil)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Equal(t, "Unavailable", metricValue(venue, "VENUE HF"))
		require.NotContains(t, venue, "venue state not sampled",
			"an empty field must not be reported as an unsampled venue")
	})

	t.Run("successful query with no row", func(t *testing.T) {
		body := renderCard(t, withVenue(cardStore(samplePodCard(podA), nil), nil, nil), nil)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Equal(t, "No venue snapshot available", metricValue(venue, "VENUE HF"))
		require.Equal(t, "No venue snapshot available", metricValue(venue, "VENUE LLTV"))
	})

	t.Run("failed query", func(t *testing.T) {
		store := withVenue(cardStore(samplePodCard(podA), nil), nil,
			errors.New("connection refused by the database"))
		body := renderCard(t, store, nil)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Equal(t, "Unavailable", metricValue(venue, "VENUE HF"))
		require.Equal(t, "Unavailable", metricValue(venue, "VENUE LLTV"))
		require.NotContains(t, body, "connection refused", "no raw error reaches the user")
	})
}

func TestPodCardStaleBadgeIsPerSource(t *testing.T) {
	stale := time.Now().Add(-2 * time.Hour)

	t.Run("stale bond, fresh venue", func(t *testing.T) {
		row := freshVenueRow(podA)
		health := &models.PodHealth{
			Pod: podA, BondRequirement: "1000",
			BondDrawdown: strPtr("500000000000000000"), BondHF: f64Ptr(1.8),
			SnapshotAt: stale, BlockNumber: 1111111,
		}
		store := withVenue(withHealth(cardStore(samplePodCard(podA), nil), health, nil), &row, nil)
		body := renderCard(t, store, nil)

		bond := cardSection(t, body, `id="risk-bond"`, `id="settlement"`)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Contains(t, bond, "Stale snapshot")
		require.Contains(t, bond, "1.8", "the last known value stays on the card")
		require.Contains(t, bond, "Last sampled")
		require.Contains(t, bond, "Block #1,111,111")
		require.NotContains(t, venue, "Stale snapshot", "the fresh side must not be marked")
		require.Contains(t, venue, "1.6894")
	})

	t.Run("fresh bond, stale venue", func(t *testing.T) {
		row := freshVenueRow(podA)
		row.BlockTs = stale.Unix()
		health := &models.PodHealth{
			Pod: podA, BondRequirement: "1000",
			BondDrawdown: strPtr("0"),
			SnapshotAt:   time.Now(), BlockNumber: 1111111,
		}
		store := withVenue(withHealth(cardStore(samplePodCard(podA), nil), health, nil), &row, nil)
		body := renderCard(t, store, nil)

		bond := cardSection(t, body, `id="risk-bond"`, `id="settlement"`)
		venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

		require.Contains(t, venue, "Stale snapshot")
		require.Contains(t, venue, "1.6894", "the last known value stays on the card")
		require.Contains(t, venue, "Block #2,222,222")
		require.NotContains(t, bond, "Stale snapshot", "the fresh side must not be marked")
		require.Contains(t, bond, "No drawdown")
	})
}

func TestPodCardSourcesLabelTheirOwnBlock(t *testing.T) {
	card := samplePodCard(podA)
	card.Pod.StateBlock = 1_111_111
	card.Analytics.StateBlock = 3_333_333

	row := freshVenueRow(podA) // BlockNumber 2_222_222
	store := withVenue(cardStore(card, nil), &row, nil)
	body := renderCard(t, store, nil)

	balances := cardSection(t, body, `id="balances"`, `id="risk"`)
	venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)
	settlement := cardSection(t, body, `id="settlement"`, `EVENTS`)

	require.Contains(t, balances, "#1,111,111", "the balances block carries the indexed event block")
	require.NotContains(t, balances, "2,222,222")
	require.NotContains(t, balances, "3,333,333")

	require.Contains(t, venue, "Block #2,222,222", "the risk block carries the slice's own block")
	require.NotContains(t, venue, "1,111,111")
	require.NotContains(t, venue, "3,333,333")

	require.Contains(t, settlement, "REPLAYED TO BLOCK #3,333,333",
		"the settlement block is dated by the analytics replay")
	require.NotContains(t, settlement, "1,111,111")
	require.NotContains(t, settlement, "2,222,222")
	require.NotContains(t, settlement, "AS OF", "no borrowed timestamp may date the estimate")
}

func TestPodCardVenueSliceForAnotherVenue(t *testing.T) {
	card := samplePodCard(podA)
	card.Pod.VenueID = i16Ptr(2) // the pod has moved on

	row := freshVenueRow(podA) // still venue 1
	store := withVenue(cardStore(card, nil), &row, nil)
	body := renderCard(t, store, nil)
	venue := cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`)

	require.Contains(t, venue, "VENUE 1", "the slice must be labelled with ITS venue")
	require.Contains(t, venue,
		"Snapshot is for venue 1; the last indexed event points at venue 2.")
	require.Equal(t, "1.6894", metricValue(venue, "VENUE HF"),
		"the last known value stays, attributed to the venue it came from")

	// Same venue → no mismatch note.
	same := freshVenueRow(podA)
	body = renderCard(t, withVenue(cardStore(samplePodCard(podA), nil), &same, nil), nil)
	require.NotContains(t,
		cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`),
		"Snapshot is for venue")
}

func TestPodCardOptionalSourceFailuresKeepTheCard(t *testing.T) {
	store := cardStore(samplePodCard(podA), nil)
	store.venueStateByPods = func(context.Context, int32, []string) (map[string]models.VenueStateLatest, error) {
		return nil, errors.New("pq: canceling statement due to statement timeout")
	}
	store.podHealthByPods = func(context.Context, int32, []string) (map[string]models.PodHealth, error) {
		return nil, errors.New("rpc error: code = DeadlineExceeded")
	}
	store.podHealthHistory = func(context.Context, int32, string, *int64, *int64, int) ([]models.PodHealth, error) {
		return nil, errors.New("i/o timeout")
	}

	body := renderCard(t, store, nil) // assertHTML already requires 200

	require.Equal(t, "Unavailable",
		metricValue(cardSection(t, body, `id="risk-venue"`, `id="risk-bond"`), "VENUE HF"))
	require.Equal(t, "Unavailable",
		metricValue(cardSection(t, body, `id="risk-bond"`, `id="settlement"`), "BOND HF"))
	require.Contains(t, cardSection(t, body, `id="candidate"`, `id="guard"`), "Unavailable")
	require.Contains(t, body, "HISTORY UNAVAILABLE")

	for _, leak := range []string{"pq:", "rpc error", "i/o timeout", "DeadlineExceeded", "statement timeout"} {
		require.NotContains(t, body, leak, "a raw source error must never reach the user")
	}
}

func TestPodCardCandidateComesFromTheHealthSlice(t *testing.T) {
	candidateBlock := func(t *testing.T, store *mockStore) string {
		t.Helper()
		body := renderCard(t, store, nil)
		return cardSection(t, body, `id="candidate"`, `id="guard"`)
	}

	t.Run("flagged with reasons", func(t *testing.T) {
		row := &models.PodHealth{
			Pod: podA, Candidate: true,
			CandidateReasons: []string{"bond_hf<=max", "past_liquidatable_at"},
			SnapshotAt:       time.Now(), BlockNumber: 1111111,
		}
		got := candidateBlock(t, withHealth(cardStore(samplePodCard(podA), nil), row, nil))
		require.Contains(t, got, "[ LIQUIDATION CANDIDATE ]")
		// The reasons are joined in order. The template escapes them, so the
		// assertion stays on the parts that survive escaping unchanged.
		require.Contains(t, got, "WHY · bond_hf")
		require.Contains(t, got, "past_liquidatable_at")
		require.NotContains(t, got, "bond_hf<",
			"the reason text must reach the page HTML-escaped")
		require.Contains(t, got, "Last sampled")
		require.Contains(t, got, "Block #1,111,111")
	})

	t.Run("flag cleared by the slice", func(t *testing.T) {
		row := &models.PodHealth{Pod: podA, SnapshotAt: time.Now(), BlockNumber: 1111111}
		got := candidateBlock(t, withHealth(cardStore(samplePodCard(podA), nil), row, nil))
		require.Contains(t, got, "[ NOT A CANDIDATE ]")
		require.NotContains(t, got, "WHY ·")
	})

	t.Run("no slice is not a negative answer", func(t *testing.T) {
		got := candidateBlock(t, withHealth(cardStore(samplePodCard(podA), nil), nil, nil))
		require.Contains(t, got, "No health snapshot available")
		require.NotContains(t, got, "[ NOT A CANDIDATE ]")
	})

	t.Run("failed read is not a negative answer", func(t *testing.T) {
		got := candidateBlock(t, withHealth(cardStore(samplePodCard(podA), nil), nil,
			errors.New("boom")))
		require.Contains(t, got, "Unavailable")
		require.NotContains(t, got, "[ NOT A CANDIDATE ]")
		require.NotContains(t, got, "boom")
	})

	t.Run("guard members never decide candidacy", func(t *testing.T) {
		// 0xa384 holds a bond and a surplus, but no health slice was read.
		store := cardStore(exposureCard(podBondDust, "active", "0", "1404", "50081836",
			1_794_572_255, 86_400), nil)
		got := candidateBlock(t, store)
		require.NotContains(t, got, "[ LIQUIDATION CANDIDATE ]")
		require.NotContains(t, got, "[ NOT A CANDIDATE ]")
	})
}

func TestPodCardObservationDistinguishesErrorFromEmpty(t *testing.T) {
	t.Run("failed read", func(t *testing.T) {
		store := cardStore(samplePodCard(podA), nil)
		store.podHealthHistory = func(context.Context, int32, string, *int64, *int64, int) ([]models.PodHealth, error) {
			return nil, errors.New("relation does not exist")
		}
		body := renderCard(t, store, nil)
		require.Contains(t, body, "HISTORY UNAVAILABLE")
		require.NotContains(t, body, "NO SNAPSHOTS STORED")
		require.NotContains(t, body, "relation does not exist")
	})

	t.Run("empty history", func(t *testing.T) {
		store := cardStore(samplePodCard(podA), nil)
		store.podHealthHistory = func(context.Context, int32, string, *int64, *int64, int) ([]models.PodHealth, error) {
			return nil, nil
		}
		body := renderCard(t, store, nil)
		require.Contains(t, body, "NO SNAPSHOTS STORED")
		require.Contains(t, body, "retention",
			"an empty history must not be presented as never sampled")
		require.NotContains(t, body, "HISTORY UNAVAILABLE")
	})
}

func TestPodCardExposureBadge(t *testing.T) {
	t.Run("debt outstanding is neutral", func(t *testing.T) {
		store := cardStore(exposureCard(podWithDebt, "active", "9611550000", "72196196", "0",
			1_803_901_511, 86_400), nil)
		body := renderCard(t, store, nil)
		require.Contains(t, body, `class="text-neutral-300">[ DEBT OUTSTANDING ]`)
		require.NotContains(t, body, "text-red-400\">[ DEBT OUTSTANDING ]",
			"open debt is not a danger signal")
	})

	t.Run("resolved is explicit", func(t *testing.T) {
		store := cardStore(exposureCard(podA, "resolved", "0", "0", "0",
			1_794_000_000, 86_400), nil)
		body := renderCard(t, store, nil)
		require.Contains(t, body, "[ RESOLVED ]")
	})

	t.Run("unknown never becomes resolved", func(t *testing.T) {
		got := exposureView("")
		require.Equal(t, "[ UNKNOWN ]", got.Label)
		require.Equal(t, "text-neutral-400", got.Tone)
		require.NotEqual(t, exposureView(string(calc.ExposureResolved)).Label, got.Label,
			"an unrecognised state must not fall back to RESOLVED")
	})
}

func TestPodCardVenueIndicesStates(t *testing.T) {
	store := cardStore(samplePodCard(podA), nil)

	t.Run("configured but failed", func(t *testing.T) {
		oracle := &mockOracle{fresh: func(context.Context, models.PodUpsert) (*big.Int, *big.Int, int64, bool) {
			return nil, nil, 0, false
		}}
		body := renderCard(t, store, oracle)
		block := cardSection(t, body, `id="venue-indices"`, "OBSERVATION")
		require.Contains(t, block, "UNAVAILABLE")
		require.NotContains(t, block, "NOT CONFIGURED")
		require.NotContains(t, block, "AT BLOCK #")
	})

	t.Run("pod without a venue is not a failed read", func(t *testing.T) {
		card := samplePodCard(podA)
		card.Pod.VenueID = nil
		oracle := &mockOracle{fresh: func(context.Context, models.PodUpsert) (*big.Int, *big.Int, int64, bool) {
			return big.NewInt(1), big.NewInt(2), 42, true
		}}
		body := renderCard(t, cardStore(card, nil), oracle)
		block := cardSection(t, body, `id="venue-indices"`, "OBSERVATION")
		require.Contains(t, block, "NOT CONFIGURED")
		require.NotContains(t, block, "UNAVAILABLE")
		require.NotContains(t, block, "AT BLOCK #")
	})
}

func TestPodCardTagsBalance(t *testing.T) {
	body := renderCard(t, cardStore(samplePodCard(podA), nil), nil)

	require.Equal(t, strings.Count(body, "<div"), strings.Count(body, "</div>"),
		"unbalanced <div> tags in the rendered card")
	require.NotContains(t, body, "</div>-->", "a leftover comment marker must not reach the page")
}

func TestSnapshotStaleAfterFollowsTheConfig(t *testing.T) {
	require.Equal(t, 3*time.Minute, snapshotStaleAfter(time.Minute))
	require.Equal(t, 30*time.Minute, snapshotStaleAfter(10*time.Minute))
	require.Equal(t, 3*defaultSnapshotInterval, snapshotStaleAfter(0),
		"an unset interval falls back to the server default")
}

func TestPercentHelpersNeverLie(t *testing.T) {
	require.Equal(t, "", wadPercentText("not-a-number"))
	require.Equal(t, "", wadPercentText(""))
	require.Equal(t, "50.00%", wadPercentText("500000000000000000"))
	require.Equal(t, "—", wadPct("not-a-number"))
	require.Equal(t, "5.00%", wadPct("50000000000000000"))
	require.NotContains(t, wadPct("not-a-number"), "%")
}

func TestDecimalZeroNeedsAParsedValue(t *testing.T) {
	require.True(t, decimalIsZero("0"))
	require.True(t, decimalIsZero(" 000 "))
	require.False(t, decimalIsZero(""))
	require.False(t, decimalIsZero("abc"))
	require.True(t, decimalNonZero("1"))
	require.False(t, decimalNonZero(""))
	require.False(t, decimalNonZero("0"))
}

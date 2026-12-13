package api

// V4 — status stays a lifecycle marker; exposure_state is what the UI trusts.

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

// The two pods the specification names, with their real balances.
const (
	podBondOnly = "0x77b216949d78df0952037142d1bd78184c954862" // debt 0, bond 3844
	podBondDust = "0xa384e23198d7070659aafb0f07233f8f594a2ac6" // debt 0, bond 1404, surplus 50081836
	podWithDebt = "0x6e1367212479d7ca9f20ddb78e75494187312a05" // debt 9611550000
)

// exposurePod builds a pod row with the given balances and lifecycle marker.
func exposurePod(pod, status, debt, bond, surplus string, maturity, overdue int64) models.PodUpsert {
	return models.PodUpsert{
		ChainID: 1, Pod: pod, Status: status,
		Debt: debt, Bond: bond, Surplus: surplus,
		FixedLeg: "0", Collateral: "0",
		Maturity: maturity, OverduePeriod: int32(overdue),
		CollateralToken: "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0",
		DebtToken:       "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48",
	}
}

// TestExposureDTO is V4.4: the DTO carries the exposure reading, the legacy
// marker flag and the guard — and never changes the stored status.
func TestExposureDTO(t *testing.T) {
	r := require.New(t)

	// 0xa384: status stays "active" (it was written at the last event, 11-13),
	// the exposure reading is bond_pending by the 4.1 rule, and the pod is NOT
	// overdue-debt because it owes nothing.
	a384 := exposurePod(podBondDust, "active", "0", "1404", "50081836", 1_794_572_255, 86_400)
	dto := newPodResponseAt(a384, 1_796_818_371)
	r.Equal("active", dto.Status, "status must not be rewritten")
	r.True(dto.StatusLegacy, "status must be marked as the event-time marker")
	r.Equal(string(calc.ExposureBondPending), dto.ExposureState)
	r.False(dto.OverdueDebt, "debt = 0 can never be overdue_debt")
	r.Equal(map[string]bool{
		"bond": true, "bond_requirement": false, "debt": false,
		"fixed_leg": false, "surplus": true, "collateral": false,
	}, dto.CandidateGuard)
	r.NotNil(dto.PendingWithdrawal, "a debt-free pod must advertise what can be taken out")

	// 0x77b2: status stays "overdue" (the lifecycle marker written at the
	// first event after the deadline), exposure is bond_pending.
	b77b2 := exposurePod(podBondOnly, "overdue", "0", "3844", "0", 1_794_918_059, 86_400)
	dto = newPodResponseAt(b77b2, 1_796_818_371)
	r.Equal("overdue", dto.Status, "status must not be reclassified")
	r.Equal(string(calc.ExposureBondPending), dto.ExposureState)
	r.False(dto.OverdueDebt)
	r.Equal(map[string]bool{
		"bond": true, "bond_requirement": false, "debt": false,
		"fixed_leg": false, "surplus": false, "collateral": false,
	}, dto.CandidateGuard)

	// Fixture: debt > 0 and the deadline passed → overdue_debt fires.
	debted := exposurePod(podWithDebt, "active", "9611550000", "72196196", "1301314835",
		1_794_000_000, 86_400)
	dto = newPodResponseAt(debted, 1_796_818_371)
	r.True(dto.OverdueDebt, "debt>0 past liquidatableAt must be overdue_debt")
	r.Equal(int64(1_794_000_000+86_400+1), dto.LiquidatableAt)
	r.Equal(string(calc.ExposureDebtOutstanding), dto.ExposureState)
	r.True(dto.CandidateGuard["debt"])
	r.Nil(dto.PendingWithdrawal, "a pod with venue debt advertises no withdrawal")

	// The same pod BEFORE the deadline is not overdue-debt.
	r.False(newPodResponseAt(debted, 1_794_000_000).OverdueDebt)
}

// TestV1MarksStatusLegacy is V4.3.4: /v1 must say that status is frozen at
// event time, so a consumer cannot read it as a risk signal.
func TestV1MarksStatusLegacy(t *testing.T) {
	r := require.New(t)
	store := &mockStore{
		getPod: func(context.Context, int32, string) (*models.PodUpsert, *models.PodHealth, error) {
			p := exposurePod(podBondOnly, "overdue", "0", "3844", "0", 1_794_918_059, 86_400)
			return &p, nil, nil
		},
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeTest)})

	raw := decodeObject(t, do(srv, "/v1/pods/"+podBondOnly))
	r.Equal("true", string(raw["status_legacy"]), "status must be marked legacy")
	r.Equal(`"overdue"`, string(raw["status"]), "the stored value itself must not change")
	r.Equal(`"bond_pending"`, string(raw["exposure_state"]))
	r.Equal("false", string(raw["overdue_debt"]))
}

// TestSummaryExposureSplit is V4.3.3: the summary line the UI must print.
func TestSummaryExposureSplit(t *testing.T) {
	got := exposureSummary(models.ExposureSplit{Debt: 7, BondOnly: 10, Empty: 3})
	want := "7 with debt · 10 bond only · 3 empty"
	if got != want {
		t.Errorf("exposureSummary = %q, want %q", got, want)
	}
}

// TestMainPagePrintsExposureSplit renders the summary and forbids the bare
// status form ("4 overdue") in its place.
func TestMainPagePrintsExposureSplit(t *testing.T) {
	r := require.New(t)
	store := &mockStore{
		statusCounts: func(context.Context, int32) (models.StatusCounts, error) {
			return models.StatusCounts{Pods: 20, Events: 117, CursorBlock: 26595084,
				LastEventBlock: 26595084, CursorUpdatedAt: time.Now()}, nil
		},
		statusBreakdown: func(context.Context, int32) (map[string]int64, error) {
			return map[string]int64{"active": 13, "overdue": 4, "resolved": 3}, nil
		},
		exposureSplit: func(context.Context, int32) (models.ExposureSplit, error) {
			return models.ExposureSplit{Debt: 7, BondOnly: 10, Empty: 3}, nil
		},
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/"), http.StatusOK)
	r.Contains(body, "7 with debt · 10 bond only · 3 empty",
		"the summary must print the exposure split")
	// A bare status count in place of the split is what the rule forbids.
	r.NotContains(body, "4 overdue", "a status count is not an exposure reading")
}

// exposureCard builds a pod card for the CANDIDATE block tests.
func exposureCard(pod, status, debt, bond, surplus string, maturity, overdue int64) *models.PodCard {
	return &models.PodCard{
		Pod:     exposurePod(pod, status, debt, bond, surplus, maturity, overdue),
		Entries: []models.PodEntry{},
	}
}

// TestPodCardCandidateBlock is V4.3.2 / V7.2.2: the block enumerates EVERY
// non-zero guard member with its label and value, then the caption of each.
func TestPodCardCandidateBlock(t *testing.T) {
	t.Run("surplus residue", func(t *testing.T) {
		// 0xa384: bond AND surplus are non-zero — both must be listed.
		store := cardStore(exposureCard(podBondDust, "active", "0", "1404", "50081836",
			1_794_572_255, 86_400), nil)
		srv := newTestServer(store, nil, Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
		body := assertHTML(t, do(srv, "/pods/"+podBondDust), http.StatusOK)

		require.Contains(t, body, "CANDIDATE")
		require.Contains(t, body, "RESIDUAL DUST 50 081 836 wei + BOND 1 404 — no venue debt")
		require.Contains(t, body, "residual dust · solver bond not withdrawn")
		require.Contains(t, body, "[ DEBT 0 ]")
		require.Contains(t, body, "LIFECYCLE")
		require.Contains(t, body, "EXPOSURE")
		require.Contains(t, body, "[ SETTLED · BOND PENDING ]")
		require.Contains(t, body, "PENDING WITHDRAWAL")
	})

	t.Run("bond only", func(t *testing.T) {
		// 0x77b2: the bond is the only member left, and the lifecycle marker
		// must NOT read OVERDUE — the pod owes nothing (V7.2.1).
		store := cardStore(exposureCard(podBondOnly, "overdue", "0", "3844", "0",
			1_794_918_059, 86_400), nil)
		srv := newTestServer(store, nil, Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
		body := assertHTML(t, do(srv, "/pods/"+podBondOnly), http.StatusOK)

		require.Contains(t, body, "BOND 3 844 — no venue debt")
		require.Contains(t, body, "solver bond not withdrawn")
		require.NotContains(t, body, "RESIDUAL DUST")
		require.Contains(t, body, "[ SETTLED · BOND PENDING ]",
			"a debt-free pod is settled, not overdue")
		require.NotContains(t, body, "[ OVERDUE ]")
	})

	t.Run("no member", func(t *testing.T) {
		store := cardStore(exposureCard(podA, "resolved", "0", "0", "0",
			1_794_000_000, 86_400), nil)
		srv := newTestServer(store, nil, Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
		body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)
		require.Contains(t, body, "NO GUARD MEMBER")
	})
}

// TestGroupDecimal pins the digit grouping the candidate caption prints.
func TestGroupDecimal(t *testing.T) {
	for in, want := range map[string]string{
		"50081836":   "50 081 836",
		"1404":       "1 404",
		"0":          "0",
		"":           "0",
		"9611550000": "9 611 550 000",
		"-1234":      "-1 234",
	} {
		if got := groupDecimal(in); got != want {
			t.Errorf("groupDecimal(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestGuardCaptionsCoverEveryMember: each guard member has its own label and
// its own exact caption, and the four the specification names are pinned
// verbatim (V7.2.2).
func TestGuardCaptionsCoverEveryMember(t *testing.T) {
	for _, name := range calc.GuardNames {
		spec, ok := guardSpec[name]
		if !ok {
			t.Errorf("guardSpec has no entry for guard member %q", name)
			continue
		}
		if spec.label == "" || spec.caption == "" {
			t.Errorf("guardSpec[%q] = %+v, both label and caption are required", name, spec)
		}
	}
	for name := range guardSpec {
		found := false
		for _, n := range calc.GuardNames {
			if n == name {
				found = true
			}
		}
		if !found {
			t.Errorf("guardSpec has %q, which is not a guard member", name)
		}
	}

	want := map[string][2]string{
		"bond":       {"BOND", "solver bond not withdrawn"},
		"surplus":    {"RESIDUAL DUST", "residual dust"},
		"fixed_leg":  {"RESIDUAL FIXED LEG", "residual fixed leg"},
		"collateral": {"COLLATERAL", "withdrawable collateral"},
	}
	for name, w := range want {
		spec := guardSpec[name]
		if spec.label != w[0] || spec.caption != w[1] {
			t.Errorf("guardSpec[%q] = %+v, want label %q caption %q", name, spec, w[0], w[1])
		}
	}
}

// TestGuardValueUnits: the two venue-side balances get a ticker, the position
// fields stay raw — the units the specification writes.
func TestGuardValueUnits(t *testing.T) {
	a := calc.PodAmounts{
		Collateral: "507901673231880", Debt: "9611550000", Bond: "1404",
		BondRequirement: "72196196", FixedLeg: "4620", Surplus: "50081836",
		CollateralToken: wstETHMainnet, DebtToken: usdcMainnet,
	}
	decimals := tokenDecimals(mainnetTokens())
	symbol := symbolFunc(mainnetTokens())

	for name, want := range map[string]string{
		"debt":             "9611.55 USDC",
		"collateral":       "0.00050790 wstETH", // W2: 8 decimal places, was 0.00050790167323188
		"surplus":          "50 081 836 wei",
		"fixed_leg":        "4 620 wei",
		"bond":             "1 404",
		"bond_requirement": "72 196 196",
	} {
		m := calc.GuardMember{Name: name, NonZero: true, Value: map[string]string{
			"debt": a.Debt, "collateral": a.Collateral, "surplus": a.Surplus,
			"fixed_leg": a.FixedLeg, "bond": a.Bond, "bond_requirement": a.BondRequirement,
		}[name]}
		if got := guardValue(m, a, decimals, symbol); got != want {
			t.Errorf("guardValue(%s) = %q, want %q", name, got, want)
		}
	}
}

// TestRegistryExposureColumn: the table shows the exposure reading beside the
// lifecycle marker and the [ DEBT 0 ] badge.
func TestRegistryExposureColumn(t *testing.T) {
	r := require.New(t)
	store := &mockStore{
		listPods: func(context.Context, int32, string, int, bool, int64, string) ([]models.PodUpsert, bool, error) {
			return []models.PodUpsert{
				exposurePod(podBondOnly, "overdue", "0", "3844", "0", 1_794_918_059, 86_400),
				exposurePod(podWithDebt, "active", "9611550000", "72196196", "0", 1_794_000_000, 86_400),
			}, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})
	body := assertHTML(t, do(srv, "/partials/registry"), http.StatusOK)

	r.Contains(body, "LIFECYCLE / EXPOSURE")
	r.Contains(body, "bond_pending")
	r.Contains(body, "debt_outstanding")
	r.Contains(body, "[ DEBT 0 ]", "the debt-zero badge must be present")
}

package api

// V5 — regression guards for the display path: the amount formatter, the
// golden render of the reference pod, the AS OF signature and the
// bond_requirement agreement between the list and the card.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

const (
	usdcMainnet = "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"
	pod6e13     = "0x6e1367212479d7ca9f20ddb78e75494187312a05"
	podFfb7     = "0xffb7144d3536e49ca6fb76c3d1e3b48989dd637e"
)

// TestFormatUnitsGuard pins the five values of the specification directly on
// calc.FormatUnits — the single formatter every template entry point goes
// through.
func TestFormatUnitsGuard(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		dec  int
		want string
	}{
		{"1301314835", 18, "0.000000001301314835"},
		{"623822299", 18, "0.000000000623822299"},
		{"9611550000", 6, "9611.55"},
		{"72196196", 6, "72.196196"},
		{"288", 6, "0.000288"},
	} {
		if got := calc.FormatUnits(tc.raw, tc.dec); got != tc.want {
			t.Errorf("FormatUnits(%q, %d) = %q, want %q", tc.raw, tc.dec, got, tc.want)
		}
	}
}

// pod6e13Card is the reference pod with its real balances: the golden input of
// the render guards below.
func pod6e13Card() *models.PodCard {
	card := samplePodCard(pod6e13)
	card.Pod.CollateralToken = wstETHMainnet
	card.Pod.DebtToken = usdcMainnet
	card.Pod.Collateral = "10387800250000000000"
	card.Pod.Debt = "9611550000"
	card.Pod.Bond = "72196196"
	card.Pod.Surplus = "1301314835"
	card.Pod.FixedLeg = "5322134"
	card.Pod.FloatingLeg = "4348655"
	card.Pod.CollateralIndex = "1000000000000000000000000000"
	card.Pod.DebtIndex = "1178154633091623657588661474"
	card.Pod.Maturity = 1_803_901_511
	// The timestamp of the last EVENT that touched the pod — what AS OF must
	// show. samplePodCard's analytics UpdatedAt is 2026-11-28 15:04, i.e. a
	// write time; if the template ever regresses to it, the assertion below
	// fails.
	card.Pod.LastUpdate = 1_796_491_595
	card.Analytics.BondRequirement = "72196196"
	for i := range card.Entries {
		card.Entries[i].Lines[0].Asset = usdcMainnet
		card.Entries[i].Lines[1].Asset = usdcMainnet
	}
	return card
}

// TestGoldenPodCard0x6e13 is the golden render of the reference pod: every
// number in SETTLEMENT carries a ticker, nothing falls back to the
// "NO DECIMALS" marker, and AS OF is the pod's lastUpdate.
func TestGoldenPodCard0x6e13(t *testing.T) {
	r := require.New(t)
	srv := newTestServer(cardStore(pod6e13Card(), nil), nil,
		Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	body := assertHTML(t, do(srv, "/pods/"+pod6e13), http.StatusOK)

	r.NotContains(body, "⚠ NO DECIMALS",
		"every token of the reference pod is in the decimals map")
	r.NotContains(body, "NO DECIMALS", "the marker must not appear at all")

	// Every number of the SETTLEMENT block has a unit next to it.
	for _, want := range []string{
		"BOND REQUIREMENT", "RESIDUAL TO MATURITY", "NET AFTER FLOATING",
		"PERFORMANCE FEE", "SURPLUS FEE",
		"SOLVER · DEBT", "FEE RECIPIENT · DEBT",
		"SOLVER · COLLATERAL", "FEE RECIPIENT · COLLATERAL",
	} {
		i := strings.Index(body, want)
		r.GreaterOrEqualf(i, 0, "row %q missing", want)
		row := body[i:]
		if len(row) > 400 {
			row = row[:400]
		}
		r.Truef(strings.Contains(row, "USDC") || strings.Contains(row, "wstETH"),
			"row %q has no ticker: %s", want, strings.TrimSpace(row))
	}

	// The reference values themselves.
	r.Contains(body, "9611.55 USDC", "debt")
	r.Contains(body, "72.196196 USDC", "bond_requirement")
	r.Contains(body, "0.000000001301314835 wstETH", "surplus")
}

// TestAsOfIsLastUpdate: the SETTLEMENT signature must be the timestamp of the
// last event that touched the pod, never the row's write time.
func TestAsOfIsLastUpdate(t *testing.T) {
	r := require.New(t)
	srv := newTestServer(cardStore(pod6e13Card(), nil), nil,
		Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	body := assertHTML(t, do(srv, "/pods/"+pod6e13), http.StatusOK)

	r.Contains(body, "AS OF 2026-12-05 17:26", "lastUpdate = 1796491595 (UTC)")
	r.NotContains(body, "AS OF 2026-11-28 15:04",
		"the analytics write time must never be shown as AS OF")
}

// bondRequirementFixture wires a store where the health snapshot carries the
// chain value for both reference pods.
func bondRequirementFixture() *mockStore {
	health := map[string]models.PodHealth{
		pod6e13: {Pod: pod6e13, BondRequirement: "72196196"},
		podFfb7: {Pod: podFfb7, BondRequirement: "288"},
	}
	return &mockStore{
		getPod: func(_ context.Context, _ int32, pod string) (*models.PodUpsert, *models.PodHealth, error) {
			h, ok := health[pod]
			if !ok {
				return nil, nil, nil
			}
			p := exposurePod(pod, "active", "9611550000", "72196196", "0", 1_803_901_511, 86_400)
			return &p, &h, nil
		},
		listPods: func(context.Context, int32, string, int, bool, int64, string) ([]models.PodUpsert, bool, error) {
			return []models.PodUpsert{
				exposurePod(pod6e13, "active", "9611550000", "72196196", "0", 1_803_901_511, 86_400),
				exposurePod(podFfb7, "active", "3460000", "288", "0", 1_796_281_955, 604_800),
			}, false, nil
		},
		podHealthByPods: func(_ context.Context, _ int32, pods []string) (map[string]models.PodHealth, error) {
			out := map[string]models.PodHealth{}
			for _, p := range pods {
				if h, ok := health[p]; ok {
					out[p] = h
				}
			}
			return out, nil
		},
	}
}

// TestBondRequirementAgreesBetweenListAndCard: the same pod must report the
// same bond_requirement in GET /v1/pods and GET /v1/pods/{addr} — the value
// comes from the health snapshot in both paths, never from the structurally
// zero pods column.
func TestBondRequirementAgreesBetweenListAndCard(t *testing.T) {
	r := require.New(t)
	srv := newTestServer(bondRequirementFixture(), nil, Config{Mode: string(ModeTest)})

	want := map[string]string{pod6e13: "72196196", podFfb7: "288"}

	list, _ := decodeEnvelope(t, do(srv, "/v1/pods?limit=50"))
	listed := map[string]string{}
	for _, item := range list {
		pod, _ := item["pod"].(string)
		br, _ := item["bond_requirement"].(string)
		listed[pod] = br
	}
	for pod, br := range want {
		r.Equalf(br, listed[pod], "list: bond_requirement of %s", pod)

		card := decodeObject(t, do(srv, "/v1/pods/"+pod))
		r.Equalf(`"`+br+`"`, string(card["bond_requirement"]),
			"card: bond_requirement of %s must match the list", pod)
	}
}

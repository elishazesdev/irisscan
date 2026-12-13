package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/config"
)

// wstETHMainnet is the collateral token of pod 0x6e13… (40 hex chars).
const wstETHMainnet = "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0"

// mainnetTokens is the tokens section of cmd/irisscan/config.mainnet.yaml —
// the decimals map the production server builds api.Config.Tokens from.
func mainnetTokens() []config.TokenConfig {
	return []config.TokenConfig{
		{Address: "0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2", Symbol: "WETH", Decimals: 18},
		{Address: "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", Symbol: "USDC", Decimals: 6},
		{Address: "0x2260FAC5E5542a773Aa44fBCfeDf7C193bc2C599", Symbol: "WBTC", Decimals: 8},
		{Address: "0x7f39C581F595B53c5cb19bD0b3f8dA6c935E2Ca0", Symbol: "wstETH", Decimals: 18},
		{Address: "0xcbB7C0000aB88B473b1f5aFd9ef808440eed33Bf", Symbol: "cbBTC", Decimals: 8},
	}
}

// TestPodCardSurplusRenderedWithTokenDecimals is the golden render of the
// SURPLUS row with the real fixture from the field report:
// surplus = 1301314835 (18 decimals), collateral = wstETH.
//
// It is the deterministic equivalent of
//
//	curl -s localhost:8080/pods/0x6e13… | grep -A2 SURPLUS
//
// (no server runs on the dev box), and it pins BOTH directions of the defect:
// the value must be raw/10^decimals, and the 19-digit variant
// (0.0000000001301314835) must never appear.
func TestPodCardSurplusRenderedWithTokenDecimals(t *testing.T) {
	card := samplePodCard(podA)
	card.Pod.CollateralToken = wstETHMainnet
	card.Pod.Surplus = "1301314835"
	for i := range card.Entries {
		card.Entries[i].Lines[0].Asset = wstETHMainnet
		card.Entries[i].Lines[1].Asset = wstETHMainnet
	}

	srv := newTestServer(cardStore(card, nil), nil,
		Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

	if !strings.Contains(body, "0.000000001301314835 wstETH") {
		t.Errorf("SURPLUS must render as \"0.000000001301314835 wstETH\" (1301314835 / 10^18 + ticker)")
	}
	if strings.Contains(body, "0.0000000001301314835") {
		t.Errorf("SURPLUS rendered with 19 fractional digits (decimals+1): off-by-one in the amount path")
	}
	if strings.Contains(body, "1301314835 ?") || strings.Contains(body, "1301314835 ⚠") {
		t.Errorf("collateral token not found in the decimals map — amount rendered unformatted")
	}
}

// TestEverySettlementAmountCarriesATicker: a number without a unit is a
// screenshot lie — SURPLUS is in the collateral token, everything else in the
// SETTLEMENT block is in the debt token.
func TestEverySettlementAmountCarriesATicker(t *testing.T) {
	card := samplePodCard(podA)
	card.Pod.CollateralToken = wstETHMainnet
	for i := range card.Entries {
		card.Entries[i].Lines[0].Asset = wstETHMainnet
		card.Entries[i].Lines[1].Asset = wstETHMainnet
	}
	srv := newTestServer(cardStore(card, nil), nil,
		Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)

	for _, want := range []string{
		"BOND REQUIREMENT", "RESIDUAL TO MATURITY", "NET AFTER FLOATING",
		"PERFORMANCE FEE", "SURPLUS FEE",
		"SOLVER · DEBT", "FEE RECIPIENT · DEBT",
		"SOLVER · COLLATERAL", "FEE RECIPIENT · COLLATERAL",
	} {
		i := strings.Index(body, want)
		if i < 0 {
			t.Errorf("row %q missing", want)
			continue
		}
		row := body[i:]
		if len(row) > 400 {
			row = row[:400]
		}
		if !strings.Contains(row, "USDC") && !strings.Contains(row, "wstETH") {
			t.Errorf("row %q has no ticker: %s", want, strings.TrimSpace(row))
		}
	}
}

// TestFormatUnitsFixtureValues pins calc.FormatUnits against the field
// fixtures, so any future change to the amount path is caught here rather
// than on a screenshot.
func TestFormatUnitsFixtureValues(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		dec  int
		want string
	}{
		{"1301314835", 18, "0.000000001301314835"},
		{"623822299", 18, "0.000000000623822299"},
		{"9611550000", 6, "9611.55"},
		{"10387800250000000000", 18, "10.38780025"},
		{"72196196", 6, "72.196196"},
		{"288", 6, "0.000288"},
	} {
		if got := formatAmount(tc.raw, addrOf(tc.dec), map[string]int{addrOf(tc.dec): tc.dec}); got != tc.want {
			t.Errorf("formatAmount(%q, %d) = %q, want %q", tc.raw, tc.dec, got, tc.want)
		}
	}
}

// addrOf returns a stable fake address per decimals so the table above can
// drive the map without repeating literals.
func addrOf(decimals int) string {
	switch decimals {
	case 6:
		return "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"
	case 18:
		return "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0"
	default:
		return "0x2260fac5e5542a773aa44fbcfedf7c193bc2c599"
	}
}

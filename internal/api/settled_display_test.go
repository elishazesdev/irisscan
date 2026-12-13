package api

// V7.2 — lifecycle marker ≠ risk.
//
// The ten pods below are the real rows of chain 1 that owe no venue debt.
// Whatever their stored status says (six are "active", four are "overdue"),
// the card must never call them OVERDUE: the marker is frozen at event time
// and says nothing about risk. The mapping lives in statusLabel/statusTone —
// the template layer — and never touches the database.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

const (
	collWBTC   = "0x2260fac5e5542a773aa44fbcfedf7c193bc2c599"
	collWstETH = "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0"
	collCbBTC  = "0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf"
	debtUSDC   = "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"
	debtUSDT   = "0xdac17f958d2ee523a2206206994597c13d831ec7"
)

// debtZeroPod is one real pod with debt = 0 and bond > 0.
type debtZeroPod struct {
	pod, status             string
	collateral, collToken   string
	debt, debtToken         string
	bond, surplus, fixedLeg string
	maturity, overdue       int64
}

// debtZeroPods is the reference set: six active, four overdue, all settled.
var debtZeroPods = []debtZeroPod{
	{"0x09d8f45683690e2078fc374bf50823b809396055", "active",
		"0", collWBTC, "0", debtUSDC, "51352", "0", "0", 1_796_957_195, 86_400},
	{"0x2f3c39aaba6f192f6faacbabdb55871fff9490d4", "active",
		"2999678826748251", collWstETH, "0", debtUSDC, "338630", "389787545", "0", 1_802_165_915, 86_400},
	{"0x2fc8e7165fa558c31bbec821909f210b6d8a0d86", "active",
		"0", collCbBTC, "0", debtUSDC, "6176", "0", "0", 1_797_511_139, 86_400},
	{"0x7bbcea5e1aa5fc581d726f84a0efbdf47e970c53", "active",
		"3008", collWBTC, "0", debtUSDT, "33721", "0", "4620", 1_796_905_139, 86_400},
	{"0xa384e23198d7070659aafb0f07233f8f594a2ac6", "active",
		"507901673231880", collWstETH, "0", debtUSDC, "1404", "50081836", "0", 1_794_572_255, 86_400},
	{"0xe18e2fe62e5d5cd182bb65c9434f51c44be7e595", "active",
		"4648406090017822", collWstETH, "0", debtUSDC, "472640", "587735128", "0", 1_802_165_747, 86_400},
	{"0x77b216949d78df0952037142d1bd78184c954862", "overdue",
		"999444440628197", collWstETH, "0", debtUSDC, "3844", "0", "0", 1_794_918_059, 86_400},
	{"0x7f9f64982def4bfc6f4f4616c0ea5465933abc52", "overdue",
		"4946", collCbBTC, "0", debtUSDC, "1517", "0", "0", 1_794_572_015, 86_400},
	{"0x9bd1f127cf692d9ea458000fbb62460b3d40ddf0", "overdue",
		"6794", collCbBTC, "0", debtUSDT, "1321", "0", "0", 1_795_001_879, 86_400},
	{"0xf21f5da7b520a3d2afdadab196e8be7ffb3b2792", "overdue",
		"782", collCbBTC, "0", debtUSDT, "9411", "0", "0", 1_795_522_607, 86_400},
}

// debtZeroCard builds the pod card for one of the rows above.
func debtZeroCard(p debtZeroPod) *models.PodCard {
	return &models.PodCard{
		Pod: models.PodUpsert{
			ChainID: 1, Pod: p.pod, Status: p.status,
			Collateral: p.collateral, CollateralToken: p.collToken,
			Debt: p.debt, DebtToken: p.debtToken,
			Bond: p.bond, Surplus: p.surplus, FixedLeg: p.fixedLeg,
			Maturity: p.maturity, OverduePeriod: int32(p.overdue),
		},
		Entries: []models.PodEntry{},
	}
}

// renderDebtZeroCard renders one card with the mainnet token table.
func renderDebtZeroCard(t *testing.T, p debtZeroPod) string {
	t.Helper()
	srv := newTestServer(cardStore(debtZeroCard(p), nil), nil,
		Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	return assertHTML(t, do(srv, "/pods/"+p.pod), http.StatusOK)
}

// between returns the slice of s from the first occurrence of start to the
// next occurrence of end — used to scope an assertion to one block of the
// page instead of the whole document (the card legitimately carries
// OVERDUE RATE / OVERDUE WINDOW as passport field names).
func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i:]
	if j := strings.Index(s, end); j >= 0 {
		return s[:j]
	}
	return s
}

// TestNoDebtZeroPodIsRenderedOverdue is V7.2.1 + V7.2.4: not one of the ten
// debt-free pods may show OVERDUE in its lifecycle line, whatever its stored
// status is.
func TestNoDebtZeroPodIsRenderedOverdue(t *testing.T) {
	for _, p := range debtZeroPods {
		t.Run(p.pod, func(t *testing.T) {
			r := require.New(t)
			body := renderDebtZeroCard(t, p)

			lifecycle := between(body, ">LIFECYCLE<", "EXPOSURE")
			r.NotEmpty(lifecycle, "the lifecycle line is missing")
			r.NotContains(lifecycle, "OVERDUE",
				"pod %s owes no venue debt — its lifecycle line must not read OVERDUE", p.pod)
			r.Contains(lifecycle, "[ SETTLED", "pod %s must be labelled SETTLED", p.pod)
			r.Contains(lifecycle, "[ DEBT 0 ]")

			r.Contains(body, "— no venue debt")
			r.Contains(body, "PENDING WITHDRAWAL",
				"pod %s must list what can be taken out", p.pod)
			r.NotContains(body, "[ OVERDUE ]", "no overdue badge anywhere on the card")
		})
	}
}

// TestRegistryNeverShowsOverdueForSettledPods: the same mapping applies to the
// table, which is where a reader scans statuses in bulk. The assertion is
// scoped to the tbody — the filter bar legitimately offers an [ OVERDUE ]
// link.
func TestRegistryNeverShowsOverdueForSettledPods(t *testing.T) {
	r := require.New(t)
	rows := make([]models.PodUpsert, 0, len(debtZeroPods))
	for _, p := range debtZeroPods {
		rows = append(rows, debtZeroCard(p).Pod)
	}
	store := &mockStore{
		listPods: func(context.Context, int32, string, int, bool, int64, string) ([]models.PodUpsert, bool, error) {
			return rows, false, nil
		},
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	body := assertHTML(t, do(srv, "/partials/registry"), http.StatusOK)

	tbody := between(body, "<tbody>", "</tbody>")
	r.NotEmpty(tbody, "the registry rendered no rows")
	r.NotContains(tbody, "OVERDUE", "no settled pod may be listed as overdue")
	r.Contains(tbody, "[ SETTLED · BOND PENDING ]", "all ten hold a bond")
	r.Contains(tbody, "bond_pending")
}

// findPod returns the reference row with the given prefix.
func findPod(t *testing.T, prefix string) debtZeroPod {
	t.Helper()
	for _, p := range debtZeroPods {
		if strings.HasPrefix(p.pod, prefix) {
			return p
		}
	}
	t.Fatalf("%s is missing from the reference set", prefix)
	return debtZeroPod{}
}

// TestCandidateListsEveryMemberOf2f3c is V7.2.2: 0x2f3c holds three members
// (surplus, bond, collateral) and all three must be on the line.
func TestCandidateListsEveryMemberOf2f3c(t *testing.T) {
	r := require.New(t)
	body := renderDebtZeroCard(t, findPod(t, "0x2f3c"))

	r.Contains(body, "RESIDUAL DUST 389 787 545 wei + BOND 338 630 + "+
		"COLLATERAL 0.00299967 wstETH — no venue debt",
		"the whole line, all three members joined with + (W2: collateral capped at 8 decimal places)")
	r.Contains(body, "RESIDUAL DUST 389 787 545 wei")
	r.Contains(body, "BOND 338 630")
	r.Contains(body, "COLLATERAL 0.00299967 wstETH")
	r.Contains(body, "residual dust · solver bond not withdrawn · withdrawable collateral",
		"all three captions, in the guard's fixed order")
	r.NotContains(body, "RESIDUAL FIXED LEG", "0x2f3c has no fixed leg left")
}

// TestCandidateShowsResidualFixedLegOf7bbc is V7.2.2: 0x7bbc owes nothing but
// still carries a fixed leg — that member must be named, not swallowed.
func TestCandidateShowsResidualFixedLegOf7bbc(t *testing.T) {
	r := require.New(t)
	body := renderDebtZeroCard(t, findPod(t, "0x7bbc"))

	r.Contains(body, "RESIDUAL FIXED LEG 4 620 wei")
	r.Contains(body, "BOND 33 721")
	r.Contains(body, "COLLATERAL 0.00003008 WBTC")
	r.Contains(body, "residual fixed leg · solver bond not withdrawn · withdrawable collateral")
	r.Contains(body, "— no venue debt")
}

// TestCandidateLineOfA384MatchesTheSpecification is the worked example of
// V7.2.2: all three members on one line, then "— no venue debt".
func TestCandidateLineOfA384MatchesTheSpecification(t *testing.T) {
	r := require.New(t)
	body := renderDebtZeroCard(t, findPod(t, "0xa384"))

	r.Contains(body, "RESIDUAL DUST 50 081 836 wei + BOND 1 404 + "+
		"COLLATERAL 0.00050790 wstETH — no venue debt")
	r.Contains(body, "residual dust · solver bond not withdrawn · withdrawable collateral")
	r.Contains(body, "PENDING WITHDRAWAL")
	r.Contains(body, "collateral 0.00050790 wstETH")
	r.Contains(body, "surplus 50 081 836 wei")
	r.Contains(body, "bond 0.001404 USDC")
}

// TestPendingWithdrawalListsRealPods is V7.2.3: the card carries what a
// debt-free pod still holds, and nothing at all for a pod with venue debt.
func TestPendingWithdrawalListsRealPods(t *testing.T) {
	r := require.New(t)
	handler := func() *MainHandler {
		return &MainHandler{&deps{
			store:   &mockStore{},
			cfg:     Config{Tokens: mainnetTokens()},
			chainID: 1,
		}}
	}

	// 0xa384: collateral + surplus (collateral token) and the bond (debt token).
	view, err := handler().buildPodCard(context.Background(), *debtZeroCard(findPod(t, "0xa384")))
	r.NoError(err)
	members := make([]string, 0, 3)
	for _, w := range view.PendingWithdrawal {
		members = append(members, w.Member)
	}
	r.Equal([]string{"collateral", "surplus", "bond"}, members)

	// A pod with venue debt advertises nothing.
	indebted := exposurePod(podWithDebt, "active", "9611550000", "72196196", "0",
		1_803_901_511, 86_400)
	view, err = handler().buildPodCard(context.Background(), models.PodCard{Pod: indebted})
	r.NoError(err)
	r.Empty(view.PendingWithdrawal, "a pod with debt must not advertise a withdrawal")
}

package api

// W2 — the display cap, end to end: the helper's table lives in
// internal/calc (TestFormatUnitsShort); this file proves the three places the
// specification names actually go through it, and that no number on the
// reference card blows past 20 characters.

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

// numberRe matches a rendered number: either a decimal amount
// (0.00050790, 6268.081452) or a digit group separated by spaces
// (50 081 836).
var numberRe = regexp.MustCompile(`\d{1,3}( \d{3})+|\d[\d.,]*`)

// longWstETH is a real on-chain magnitude whose full precision is 21
// characters after the decimal point — the case the cap exists for.
const longWstETH = "10904372962979734152" // 10.904372962979734152

// renderPodCard renders a card with the mainnet token table.
func renderPodCard(t *testing.T, card *models.PodCard) string {
	t.Helper()
	srv := newTestServer(cardStore(card, nil), nil,
		Config{Mode: string(ModeRelease), Tokens: mainnetTokens()})
	return assertHTML(t, do(srv, "/pods/"+card.Pod.Pod), http.StatusOK)
}

// TestJournalRendersThroughTheCap: a wstETH posting must not print 21 digits
// after the decimal point.
func TestJournalRendersThroughTheCap(t *testing.T) {
	r := require.New(t)
	card := pod6e13Card()
	card.Entries = append(card.Entries, models.PodEntry{
		ChainID: 1, Pod: pod6e13, EntryID: 99, BlockNumber: 26535110, LogIndex: 1,
		TxHash: make([]byte, 32), EventType: "take:collateral",
		Ts: time.Unix(1_796_126_255, 0).UTC(), IdempotencyKey: "1:iris:x:1:take:collateral",
		Descr: "залог принят в venue",
		Lines: []models.PodEntryLine{
			{Account: "1200_Iris_Collateral_At_Venue", Asset: wstETHMainnet, IsDebit: true, Amount: longWstETH},
			{Account: "2100_Iris_Due_To_Borrowers", Asset: wstETHMainnet, IsDebit: false, Amount: longWstETH},
		},
	})

	body := renderPodCard(t, card)
	r.Contains(body, "10.904372", "the journal must show the capped value")
	r.NotContains(body, "10.904372962979734152",
		"full precision leaked into the journal — amountShort is not wired")
}

// TestNoNumberOnPodCardExceeds20Chars is the W2 regression on the reference
// card.
//
// The two raw index columns are excluded on purpose: COLl/DEBT INDEX are
// scaling factors rendered verbatim by numStr and pinned raw by
// TestPodCardVenueIndicesHTML — they are identifiers, not amounts, and
// shortening them would break that contract.
func TestNoNumberOnPodCardExceeds20Chars(t *testing.T) {
	card := pod6e13Card()
	card.Entries = append(card.Entries, models.PodEntry{
		ChainID: 1, Pod: pod6e13, EntryID: 99, BlockNumber: 26535110, LogIndex: 1,
		TxHash: make([]byte, 32), EventType: "take:collateral",
		Ts: time.Unix(1_796_126_255, 0).UTC(), IdempotencyKey: "1:iris:x:1:take:collateral",
		Descr: "залог принят в venue",
		Lines: []models.PodEntryLine{
			{Account: "1200_Iris_Collateral_At_Venue", Asset: wstETHMainnet, IsDebit: true, Amount: longWstETH},
			{Account: "2100_Iris_Due_To_Borrowers", Asset: wstETHMainnet, IsDebit: false, Amount: longWstETH},
		},
	})

	body := renderPodCard(t, card)
	text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(body, " ")

	checked := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "INDEX") {
			continue // raw scaling factor, pinned by another test
		}
		for _, num := range numberRe.FindAllString(line, -1) {
			checked++
			if len(num) > 20 {
				t.Errorf("number is %d chars, want <= 20: %q", len(num), num)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the card rendered no numbers at all — the regression checks nothing")
	}
	t.Logf("checked %d rendered numbers, none longer than 20 chars", checked)
}

// TestCandidateAndWithdrawalUseTheCap: the two blocks the specification names
// go through the helper rather than full precision.
func TestCandidateAndWithdrawalUseTheCap(t *testing.T) {
	r := require.New(t)

	// CANDIDATE: collateral of 0xa384 is 17 fractional digits at full
	// precision and must come out at 8. META is deliberately NOT capped (the
	// V5 golden pins full precision there), so the assertion is scoped to the
	// CANDIDATE block.
	body := renderPodCard(t, debtZeroCard(findPod(t, "0xa384")))
	candidate := between(body, "CANDIDATE", "META")
	r.NotEmpty(candidate)
	r.Contains(candidate, "COLLATERAL 0.00050790 wstETH")
	r.NotContains(candidate, "0.00050790167323188")

	// PENDING WITHDRAWAL: the surplus rounds to zero at 8 decimal places, so
	// it falls back to the raw value with its unit.
	r.Contains(candidate, "surplus 50 081 836 wei")
	r.NotContains(candidate, "0.000000000050081836")
}

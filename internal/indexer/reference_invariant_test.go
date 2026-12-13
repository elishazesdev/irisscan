package indexer

import (
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

const refFile = "testdata/reference_chain1.json"

type refDoc struct {
	ChainID      int32            `json:"chainId"`
	PodCount     int              `json:"podCount"`
	EventCount   int64            `json:"eventCount"`
	HeadBlock    int64            `json:"headBlock"`
	EventKinds   map[string]int64 `json:"eventKinds"`
	Pods         []refPod         `json:"pods"`
	TrialBalance []refBalance     `json:"trialBalance"`
	LedgerPhase  string           `json:"ledgerPhase"`
	Source       string           `json:"source"`
}

type refPod struct {
	Pod             string `json:"pod"`
	Status          string `json:"status"`
	Collateral      string `json:"collateral"`
	Debt            string `json:"debt"`
	Bond            string `json:"bond"`
	BondRequirement string `json:"bondRequirement"`
	FixedLeg        string `json:"fixedLeg"`
	Surplus         string `json:"surplus"`
	Maturity        int64  `json:"maturity"`
	OverduePeriod   int64  `json:"overduePeriod"`
	LastUpdate      int64  `json:"lastUpdate"`
	CollateralToken string `json:"collateralToken"`
	DebtToken       string `json:"debtToken"`
}

type refBalance struct {
	Account string `json:"account"`
	Asset   string `json:"asset"`
	Balance string `json:"balance"`
}

func loadReference(t *testing.T) refDoc {
	t.Helper()
	raw, err := os.ReadFile(refFile)
	require.NoError(t, err, "read %s (regenerate with testdata/export_reference.py)", refFile)
	var doc refDoc
	require.NoError(t, json.Unmarshal(raw, &doc))
	require.Equal(t, 20, len(doc.Pods), "the reference dataset is the 20 pods of chain 1")
	return doc
}

func (d refDoc) balance(account, asset string) *big.Int {
	for _, b := range d.TrialBalance {
		if b.Account == account && b.Asset == asset {
			v, ok := new(big.Int).SetString(b.Balance, 10)
			if !ok {
				return nil
			}
			return v
		}
	}
	return nil
}

func (d refDoc) sumBy(field func(refPod) string, token func(refPod) string) map[string]*big.Int {
	out := map[string]*big.Int{}
	for _, p := range d.Pods {
		k := token(p)
		v, ok := new(big.Int).SetString(field(p), 10)
		if !ok {
			continue
		}
		if out[k] == nil {
			out[k] = new(big.Int)
		}
		out[k].Add(out[k], v)
	}
	return out
}

func knownZero(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return true
}

func expectedStatus(p refPod) string {
	guard := []string{p.Collateral, p.Debt, p.Bond, p.BondRequirement, p.FixedLeg, p.Surplus}
	allZero := true
	for _, g := range guard {
		if !knownZero(g) {
			allZero = false
			break
		}
	}
	if allZero {
		return "resolved"
	}
	if p.LastUpdate <= p.Maturity {
		return "active"
	}
	if p.LastUpdate <= p.Maturity+p.OverduePeriod {
		return "overdue"
	}
	for _, g := range []string{p.Debt, p.FixedLeg, p.BondRequirement, p.Surplus} {
		if !knownZero(g) {
			return "liquidatable"
		}
	}
	return "overdue"
}

func TestStatusInvariantOnReferencePods(t *testing.T) {
	doc := loadReference(t)
	for _, p := range doc.Pods {
		got := expectedStatus(p)
		if got != p.Status {
			t.Errorf("pod %s: status = %q, recomputed %q "+
				"(collateral=%s debt=%s bond=%s bondRequirement=%s fixedLeg=%s surplus=%s "+
				"lastUpdate=%d maturity=%d overduePeriod=%d)",
				p.Pod, p.Status, got,
				p.Collateral, p.Debt, p.Bond, p.BondRequirement, p.FixedLeg, p.Surplus,
				p.LastUpdate, p.Maturity, p.OverduePeriod)
		}
	}
}

func assertMirror(t *testing.T, doc refDoc, sums map[string]*big.Int, account string) {
	t.Helper()
	r := require.New(t)
	for asset, sum := range sums {
		want := doc.balance(account, asset)
		if want == nil {
			r.Zerof(sum.Sign(), "Σ %s(%s) = %s but %s has no cell for it",
				account, asset, sum, account)
			continue
		}
		r.Equalf(0, sum.Cmp(want), "Σ %s(%s) = %s but %s = %s, Δ = %s",
			account, asset, sum, account, want, new(big.Int).Sub(sum, want))
	}
}

func TestExposureInvariant(t *testing.T) {
	r := require.New(t)
	doc := loadReference(t)

	// 2300 is a liability: its cell is the negated sum of the pod debts.
	debt := doc.sumBy(func(p refPod) string { return p.Debt },
		func(p refPod) string { return p.DebtToken })
	for asset, sum := range debt {
		want := doc.balance("2300_Iris_Venue_Debt", asset)
		r.NotNilf(want, "2300 has no cell for %s", asset)
		r.Equalf(0, sum.Cmp(new(big.Int).Neg(want)),
			"Σ pods.debt(%s) = %s but 2300 = %s", asset, sum, want)
	}

	assertMirror(t, doc,
		doc.sumBy(func(p refPod) string { return p.Collateral },
			func(p refPod) string { return p.CollateralToken }),
		"1200_Iris_Collateral_At_Venue")

	assertMirror(t, doc,
		doc.sumBy(func(p refPod) string { return p.Surplus },
			func(p refPod) string { return p.CollateralToken }),
		"1210_Iris_Surplus_At_Venue")

	// The reference numbers themselves, so a silent drift of the dataset is
	// caught too: 7 pods carry debt, 10 carry a bond without debt, 3 are empty.
	r.Equal(7, countWhere(doc.Pods, func(p refPod) bool { return !knownZero(p.Debt) }),
		"pods with debt")
	r.Equal(10, countWhere(doc.Pods, func(p refPod) bool {
		return knownZero(p.Debt) && !knownZero(p.Bond)
	}), "pods with a bond and no debt")
	r.Equal(3, countWhere(doc.Pods, func(p refPod) bool {
		return knownZero(p.Debt) && knownZero(p.Bond) && knownZero(p.Surplus)
	}), "empty pods")
}

func TestBondByAssetInvariant(t *testing.T) {
	r := require.New(t)
	doc := loadReference(t)

	bond := doc.sumBy(func(p refPod) string { return p.Bond },
		func(p refPod) string { return p.DebtToken })

	total := new(big.Int)
	for asset, sum := range bond {
		total.Add(total, sum)
		want := doc.balance("2200_Iris_Bond_Pool", asset)
		r.NotNilf(want, "2200 has no cell for %s", asset)
		r.Equalf(0, sum.Cmp(new(big.Int).Neg(want)),
			"Σ pods.bond(%s) = %s but 2200 = %s, Δ = %s",
			asset, sum, want, new(big.Int).Sub(sum, new(big.Int).Neg(want)))
	}

	// The cross-asset total, pinned so the arithmetic above stays honest.
	r.Equal("77062675", total.String(), "Σ pods.bond across assets")
	usdc := bond["0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"]
	r.Equal("76986710", usdc.String(), "Σ pods.bond in USDC")
	usdt := bond["0xdac17f958d2ee523a2206206994597c13d831ec7"]
	r.Equal("75965", usdt.String(), "Σ pods.bond in USDT")
	r.Equal(total.String(), new(big.Int).Add(usdc, usdt).String(),
		"the cross-asset total is exactly USDC + USDT")
}

// TestTrialBalanceReference pins the accounting baseline (V6.8). The numbers
// are the ledger AFTER the fee-recipient reclassification:
//
//	account                       asset     before V6      after V6
//	2120_Iris_Claimable_Pool      USDC      -71 098 930     -63 990 155
//	2150_Iris_Fee_Recipient_Pay.  USDC             —         -7 108 775
//	2120_Iris_Claimable_Pool      USDT          -1 883         -1 696
//	2150_Iris_Fee_Recipient_Pay.  USDT              —            -187
//	2120_Iris_Claimable_Pool      wstETH  -1 123 063 037  -1 010 756 735
//	2150_Iris_Fee_Recipient_Pay.  wstETH            —     -112 306 302
//
// Per asset 2150 + 2120 still equals the pre-change value (V6.4), the equity
// accounts 3100/3110/3120 stay empty (nothing has been recognized as income)
// and 3130/3140 are untouched by the reclassification.
func TestTrialBalanceReference(t *testing.T) {
	r := require.New(t)
	doc := loadReference(t)
	r.Equal("after-v6", doc.LedgerPhase,
		"the baseline must state which ledger phase it captures")

	const (
		usdc   = "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"
		usdt   = "0xdac17f958d2ee523a2206206994597c13d831ec7"
		wstETH = "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0"
	)

	cell := func(account, asset string) string {
		v := doc.balance(account, asset)
		if v == nil {
			return "0"
		}
		return v.String()
	}

	// Nothing recognized as income yet.
	for _, acc := range []string{"3100_Iris_Fees", "3110_Iris_Bad_Debt", "3120_Iris_Donation"} {
		for _, asset := range []string{usdc, usdt, wstETH} {
			r.Equalf("0", cell(acc, asset), "%s must be empty", acc)
		}
	}

	r.Equal("7286586", cell("3130_Iris_Venue_Interest", usdc), "3130 USDC")
	r.Equal("25512", cell("3130_Iris_Venue_Interest", usdt), "3130 USDT")
	r.Equal("-6484077931", cell("3140_Iris_Settlement", usdc), "3140 USDC")
	r.Equal("-23775486", cell("3140_Iris_Settlement", usdt), "3140 USDT")
	r.Equal("10906274011030626150", cell("1200_Iris_Collateral_At_Venue", wstETH), "1200 wstETH")

	// V6.8: the pool lost exactly the fee-recipient half, which now sits on
	// its own payable. 2150 + 2120 == the pre-change value (V6.4).
	pair := map[string][2]string{
		usdc:   {"-63990155", "-7108775"},
		usdt:   {"-1696", "-187"},
		wstETH: {"-1010756735", "-112306302"},
	}
	for asset, want := range pair {
		r.Equalf(want[0], cell("2120_Iris_Claimable_Pool", asset), "2120 after V6 (%s)", asset)
		r.Equalf(want[1], cell("2150_Iris_Fee_Recipient_Payable", asset), "2150 after V6 (%s)", asset)
		sum := new(big.Int)
		for _, v := range []string{want[0], want[1]} {
			n, ok := new(big.Int).SetString(v, 10)
			r.True(ok)
			sum.Add(sum, n)
		}
		r.Equalf(map[string]string{usdc: "-71098930", usdt: "-1883", wstETH: "-1123063037"}[asset],
			sum.String(), "2150 + 2120 must equal the pre-V6 value for %s", asset)
	}

	// Dr = Cr per asset over the whole trial balance.
	for _, asset := range []string{usdc, usdt, wstETH} {
		sum := new(big.Int)
		for _, b := range doc.TrialBalance {
			if b.Asset != asset {
				continue
			}
			v, ok := new(big.Int).SetString(b.Balance, 10)
			r.Truef(ok, "not a decimal: %q", b.Balance)
			sum.Add(sum, v)
		}
		r.Zerof(sum.Sign(), "Dr != Cr for %s: Σ balances = %s", asset, sum)
	}

	// Nothing has been claimed and nothing was reorged away.
	r.Zerof(doc.EventKinds["Claim"], "Claim events")
	r.Equalf(int64(27), doc.EventKinds["Claimable"], "Claimable events")
}

func countWhere(in []refPod, keep func(refPod) bool) int {
	n := 0
	for _, p := range in {
		if keep(p) {
			n++
		}
	}
	return n
}

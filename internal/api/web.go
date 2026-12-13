package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan"
	"github.com/elishazesdev/irisscan/internal/buildinfo"
	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/gin-gonic/gin/render"
)

// This file is the web presentation layer: the template data model, the
// FuncMap shared by every view, and the loader that decides where templates
// and static assets come from (disk in dev, the embedded irisscan.FS in
// prod). The JSON /v1 contract never touches any of this.

// Template paths, relative to the repository root (dev cwd) and to the root
// of irisscan.FS (prod embed).
const (
	layoutFile   = "views/layout.tmpl"
	mainPageFile = "views/main.tmpl"
	// notFoundPageFile is the 404 screen for browser requests to unknown routes.
	notFoundPageFile = "views/notfound.tmpl"
	// podCardFile is the loan card (GET /pods/:addr); it doubles as the
	// "pod not found" screen — see the {{if .error}} branch at its top.
	podCardFile = "views/pod_card.tmpl"
	// errorPageFile is the system-failure screen rendered by the error mapper
	// (wrapper.go) for HTML routes.
	errorPageFile = "views/error.tmpl"
	// partialPattern selects the {{define}} partials: rail, cards, registry and
	// the composite sse-frame used by the SSE default frame.
	partialPattern = "views/partials/*.tmpl"
)

// Page is the single struct passed to the templates (layout "content" slot
// and every partial). Full-page renders fill everything; partial renders fill
// only what their template reads.
type Page struct {
	Title   string
	ChainID uint64
	Env     string

	// SSE opts the page into the live zone of the layout: the SSE default
	// frame re-renders rail + cards + the preserve shell, so only pages whose
	// content IS that frame may enable it. The loan card and the error screens
	// keep it off — a tick would otherwise replace their content.
	SSE bool
	// SSERail opts the page into a rail-only live zone: the stream swaps the
	// status strip and nothing else, so the page body stays untouched.
	SSERail bool

	Rail     Rail
	Cards    Cards
	Registry Registry

	// StatusFilter and NextCursor mirror Registry.Filter/Registry.NextCursor
	// for templates that read them off the page root.
	StatusFilter string
	NextCursor   string
}

// Rail is the live status strip. Live=false on the initial full-page paint;
// SSE-rendered rail frames set it to true, which is what enables the .flash
// class on the values that moved (see layout/rail + static/js/app.js).
type Rail struct {
	Live    bool
	Head    string // cursor head block, grouped: "26,514,483"
	Idle    int64  // blocks since the last indexed event (cursor − last_event)
	IdleBar string // 20-cell idle bar over the 5000-block window
}

// Cards is the metric-card row: positions (capacity bar from the
// StatusBreakdown GROUP BY), cumulative events + idle span + last event
// block and the executable-candidate card.
type Cards struct {
	PodsTotal     string
	Active, Other int64
	CapacityBar   string
	// Exposure is the balance split the summary must print instead of a bare
	// status count: "7 with debt · 10 bond only · 3 empty" (V4.3.3).
	Exposure       string
	Events         string
	IdleSpan       int64
	LastEventBlock string
	ExecCount      int64
	ExecPod        string
	ExecHFP        string
}

// Registry is the filterable pod table page.
type Registry struct {
	Rows       []RegistryRow
	Filter     string // "", active, overdue, liquidatable, resolved
	NextCursor string // opaque pods keyset, "" = last page
}

// RegistryRow is one table row; addresses stay full here and are shortened
// by the shortAddr template func, so hx-get links keep the full address.
type RegistryRow struct {
	Pod, Borrower       string
	Pair                string // symbol(collateral) / symbol(debt)
	Rate                string // raw WAD — rendered via wadPercent
	Debt                string // raw integer — rendered via amountAbbrev
	DebtTokenAddr       string // token address for formatUnits
	Collateral          string // raw integer — rendered via amountShort
	CollateralTokenAddr string // token address for formatUnits
	HFP                 string // "1.023" or "—"
	HFBar               string // 10-cell bar or "----------"
	Status              string // active | overdue | liquidatable | resolved
	// ExposureState is the wall-clock reading (V4.1) shown beside the lifecycle
	// marker; DebtZero renders the [ DEBT 0 ] badge.
	ExposureState string
	DebtZero      bool
}

// FeedRow is one entry of an events timeline (the loan card's timeline).
type FeedRow struct {
	Block  int64
	Kind   string
	Deltas string // "debt 1,234 · bond 56" or "—"
}

// PodCardView is the render model of GET /pods/:addr: the loan passport, the
// computed settlement metrics, the event timeline and the ledger journal —
// everything the handler reads is pre-shaped here so the template only lays it
// out.
type PodCardView struct {
	Pod    string
	Status string

	// Meta is the indexed snapshot (pods): the loan's passport and balances.
	Meta PodMeta
	// Settlement is the computed card data (pod_analytics); nil when the
	// analytics layer has not written this pod yet — the template then says so
	// instead of rendering zeros.
	Settlement *PodSettlement
	// Events is the timeline (position_events), newest first.
	Events []FeedRow
	// Postings is the rendered window of the ledger journal (pod_entries),
	// oldest first — the newest podCardPostingsLimit entries of it. The journal
	// itself is append-only, so PostingsTotal (the full size) is what the
	// header reports; rendering all of them would grow the page forever.
	Postings      []PostingView
	PostingsTotal int
	// Venue is what the venue oracle read for this pod at its pinned block.
	// Nil when no oracle is wired to the server; empty fields mean "could not
	// be read". Either way the template renders "—", never a placeholder.
	Venue *VenueNow

	// VenueLltv / VenueLltvSource / VenueHF are the venue snapshot of
	// venue_state_latest (T2). Empty string = no snapshot yet → the template
	// prints "—" + "venue state not sampled".
	VenueLltv       string
	VenueLltvSource string
	VenueHF         string
	// BondHF / BondDrawdown are the bond side of the same health snapshot.
	// BondDrawdown is kept even when BondHF is empty: 0 = measured, no
	// drawdown; "" = no obligation / no snapshot.
	BondHF       string
	BondDrawdown string

	// --- V4: the authoritative reading next to the lifecycle marker ---
	// ExposureState is calc.ExposureOf of this pod's balances.
	ExposureState string
	// DebtZero renders the [ DEBT 0 ] badge: the pod owes nothing right now,
	// whatever its lifecycle marker says.
	DebtZero bool
	// Guard lists EVERY non-zero candidate_guard member in the fixed order of
	// calc.GuardNames — the block must show all of them, not just one (V7.2.2).
	Guard []GuardView
	// PendingWithdrawal is what a debt-free pod still holds for somebody
	// (V7.2.3); empty while there is venue debt.
	PendingWithdrawal []WithdrawalView

	// Observation is the pod_health history split into observation sessions
	// (see observation.go). Nil when the pod has no snapshots at all — the
	// template then says so instead of rendering a session count.
	Observation *Observation
}

// GuardView is one non-zero candidate_guard member, ready to print: the
// uppercase label, the value in the unit the member is kept in, and the exact
// lowercase caption the specification fixes per member.
type GuardView struct {
	Label   string // DEBT | RESIDUAL DUST | RESIDUAL FIXED LEG | BOND | BOND REQUIREMENT | COLLATERAL
	Value   string // formatted for display, unit included
	Caption string // venue debt still open | residual dust | residual fixed leg | …
}

// WithdrawalView is one line of the pending-withdrawal list: what can be
// taken out, already formatted with its ticker.
type WithdrawalView struct {
	Member string // collateral | surplus | fixed_leg | bond
	Value  string // formatted with the token's ticker
}

// VenueNow is the fresh venue state of the card: adapter.indices at the block
// the reader is pinned to. Amounts stay raw — the template prints them with
// numStr, exactly like the stored indices in the META block.
type VenueNow struct {
	CollateralIndex string // raw, "" = unavailable
	DebtIndex       string // raw, "" = unavailable
	Block           int64  // the block the indices were read at; 0 = unknown
}

// PodMeta is the loan passport: static terms plus the balances of the last
// indexed event. Amounts stay raw (formatUnits in the template), rates stay
// WAD (wadPercent), timestamps stay unix (fmtTime).
type PodMeta struct {
	Pod, Borrower, Solver string
	Status                string
	Pair                  string // symbol(collateral) / symbol(debt)

	Collateral, CollateralToken string
	Debt, DebtToken             string
	Bond                        string
	FixedLeg, FloatingLeg       string
	Surplus                     string
	CollateralIndex, DebtIndex  string

	FixedRate, OverdueRate string // raw WAD
	LLTV, Fee              string // raw WAD
	Maturity               int64  // unix
	Duration               int64  // seconds
	OverduePeriod          int64  // seconds
	OpenedBlock            int64
	OpenedTx               string // 0x…
	VenueID                string // "—" when the event never carried one
	LastUpdate             int64  // unix
	StateBlock             int64
}

// PodSettlement is the analytics row of the card: what closing the loan would
// settle right now (iris.SettleLegs at lastUpdate) plus the bond health.
type PodSettlement struct {
	BondRequirement string
	BondHealthy     bool

	Residual              string
	Net                   string
	PerformanceFee        string
	SurplusFee            string
	ClaimSolverDebt       string
	ClaimFeeDebt          string
	ClaimSolverCollateral string
	ClaimFeeCollateral    string

	EntryCount int
	StateBlock int64
	UpdatedAt  int64 // unix
}

// PostingView is one journal entry (posting) with its lines. An entry is
// balanced per asset and carries exactly one asset (every posting of the iris
// ledger is a single-token group), so the debit/credit totals are comparable.
type PostingView struct {
	ID       int
	Unix     int64
	Step     string // the posting step, e.g. "take:collateral"
	TxHash   string // 0x…
	LogIndex int32
	Key      string // idempotency key — the audit reference
	Descr    string
	Reversal bool

	Asset  string // token address of every line
	Debit  string // raw totals, equal by construction
	Credit string
	Lines  []PostingLineView
}

// PostingLineView is one side of a posting: the account, the amount and the
// direction (the template puts the amount in the DEBIT or the CREDIT column).
type PostingLineView struct {
	Account string // chart code, e.g. "1200_Iris_Collateral_At_Venue"
	Asset   string // token address
	Amount  string // raw
	IsDebit bool
}

// templateFuncs builds the FuncMap. symbol closes over Config.Tokens
// (address → symbol) because Page carries no token map — the template calls
// it with just the address.
// decimalsMap is built from Config.Tokens to map lowercase address -> decimals.
func templateFuncs(cfg Config) template.FuncMap {
	decimalsMap := tokenDecimals(cfg.Tokens)

	return template.FuncMap{
		"thousands":  thousands,
		"wadPercent": wadPercent,
		"wadRatio":   wadRatio,
		"shortAddr":  shortAddr,
		"addr":       addr,
		"symbol":     symbolFunc(cfg.Tokens),
		// statusLabel / statusTone render the LIFECYCLE marker. A pod that owes
		// nothing is never called OVERDUE, whatever its stored status says: the
		// mapping lives here, in the template layer, and never touches the
		// database (V7.2.1).
		"statusLabel": statusLabel,
		"statusTone":  statusTone,
		"fmtTime":     fmtTime,
		"fmtDur":      fmtDur,
		"numStr":      numStr,
		"tickBar":     tickBar,
		"hfBar":       hfBar,
		"idleBar":     idleBar,
		// buildStamp is the same string /v1/status reports: a screenshot without
		// it cannot be attributed to a build and is not admissible evidence.
		"buildStamp": func() string { return buildinfo.Line() },
		// amount / amountWithTicker / amountAbbrev are the ONLY amount entry
		// points a template may use; all three delegate to formatAmount, which
		// is the single place a raw integer is divided by 10^decimals. The name
		// `formatUnits` is banned in views/ (see `make lint`).
		"amount": func(raw, tokenAddr string) string {
			return formatAmount(raw, tokenAddr, decimalsMap)
		},
		// amountShort is amount with the W2 display cap: the fractional part is
		// cut to 8 decimal places, a value that would round to zero is printed as
		// "<raw> wei" and anything still longer than 8 significant digits is cut
		// to 8. It is what the JOURNAL uses — see calc.FormatUnitsShort.
		"amountShort": func(raw, tokenAddr string) string {
			return formatShort(raw, tokenAddr, decimalsMap)
		},
		"amountWithTicker": func(raw, tokenAddr string) string {
			return formatAmount(raw, tokenAddr, decimalsMap) + " " + symbolFunc(cfg.Tokens)(tokenAddr)
		},
		"amountAbbrev": func(raw, tokenAddr string) string {
			return calc.Abbreviate(formatAmount(raw, tokenAddr, decimalsMap)) + " " + symbolFunc(cfg.Tokens)(tokenAddr)
		},
		// index27 renders a venue index (pinned to 1e27 by both adapters) as
		// the plain ratio — "1.178154" instead of a 28-digit integer.
		"index27": index27,
		// shortRef elides the tx hash inside an idempotency key for display;
		// the full key rides in data-copy.
		"shortRef": shortRef,
		"abbrev": func(s string) string {
			return calc.Abbreviate(s)
		},
		// accNum/accName split a chart code ("1200_Iris_Collateral_At_Venue")
		// into its number and its name — the way a chart of accounts is printed.
		"accNum": func(code string) string {
			if i := strings.IndexByte(code, '_'); i > 0 {
				return code[:i]
			}
			return code
		},
		"accName": func(code string) string {
			if i := strings.IndexByte(code, '_'); i > 0 {
				return strings.ReplaceAll(code[i+1:], "_", " ")
			}
			return code
		},
	}
}

// tokenDecimals maps a lowercase token address onto its decimals — the same
// map formatAmount and the guard/withdrawal renderers read.
func tokenDecimals(tokens []config.TokenConfig) map[string]int {
	m := make(map[string]int, len(tokens))
	for _, t := range tokens {
		m[strings.ToLower(t.Address)] = t.Decimals
	}
	return m
}

// index27 divides a venue index by its 1e27 scale (Aave ray, MorphoBlue
// pinned) and trims the fraction to 6 digits: "1178154633091623675788661474"
// → "1.178154". Empty → "—", zero → "0".
func index27(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "—"
	}
	sign := ""
	if strings.HasPrefix(t, "-") {
		sign, t = "-", t[1:]
	}
	t = strings.TrimLeft(t, "0")
	if t == "" {
		return "0"
	}
	for len(t) <= 27 {
		t = "0" + t
	}
	frac := strings.TrimRight(t[len(t)-27:], "0")
	if len(frac) > 6 {
		frac = frac[:6]
	}
	if frac == "" {
		return sign + t[:len(t)-27]
	}
	return sign + t[:len(t)-27] + "." + frac
}

// shortRef elides the tx hash of an idempotency key
// ("1:iris:0xababab…cdef:263:take:collateral"); a key without one is cut in
// the middle. The full value stays in data-copy.
func shortRef(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "—"
	}
	parts := strings.Split(s, ":")
	for i, p := range parts {
		if len(p) > 16 && strings.HasPrefix(p, "0x") {
			parts[i] = p[:6] + "…" + p[len(p)-4:]
		}
	}
	out := strings.Join(parts, ":")
	if len(out) <= 44 {
		return out
	}
	return out[:20] + "…" + out[len(out)-20:]
}

// statusLabel is the LIFECYCLE text of a pod. The stored status is a marker
// frozen at event time; when the pod owes no venue debt the marker must not be
// read as risk, so active/overdue are re-labelled here — and only here:
//
//	active  + debt 0 + bond  → SETTLED · BOND PENDING
//	active  + debt 0         → SETTLED
//	overdue + debt 0         → SETTLED
//	anything else            → the status, uppercased
func statusLabel(status, exposure string) string {
	switch {
	case status == "":
		return "—"
	case (status == "active" || status == "overdue") &&
		exposure != string(calc.ExposureDebtOutstanding):
		if exposure == string(calc.ExposureBondPending) {
			return "SETTLED · BOND PENDING"
		}
		return "SETTLED"
	default:
		return strings.ToUpper(status)
	}
}

// statusTone is the colour class that goes with statusLabel.
func statusTone(status, exposure string) string {
	switch label := statusLabel(status, exposure); label {
	case "SETTLED":
		return "text-neutral-400"
	case "SETTLED · BOND PENDING":
		return "text-amber-400"
	case "ACTIVE":
		return "text-emerald-400"
	case "OVERDUE":
		return "text-amber-400"
	case "LIQUIDATABLE":
		return "text-red-400"
	default:
		return "text-neutral-400"
	}
}

// thousands formats a number with thousands separators: 26514483 → "26,514,483".
func thousands(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatInt(v, 10)
	var b strings.Builder
	b.Grow(len(s) + len(s)/3)
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// wadPercent renders a WAD integer string as a percentage with two decimals
// ("5.00"); an unparseable value renders as an em dash.
func wadPercent(wad string) string {
	p, err := calc.WadToPercent(wad)
	if err != nil {
		return "—"
	}
	return strconv.FormatFloat(p, 'f', 2, 64)
}

// wadRatio renders a WAD ratio (1e18 = 1.0) with four decimals — venue_hf and
// iris_hf are stored as integers in WAD. Empty or unparseable → em dash, so a
// missing snapshot renders as "—" and never as 0.
func wadRatio(w string) string {
	s := strings.TrimSpace(w)
	if s == "" {
		return "—"
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return "—"
	}
	f, _ := new(big.Float).Quo(new(big.Float).SetInt(v), new(big.Float).SetInt(wadOne)).Float64()
	return strconv.FormatFloat(f, 'f', 4, 64)
}

// wadOne is 1e18 — the denominator of every WAD ratio the UI prints.
var wadOne = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)

// shortAddr keeps the 0x prefix plus the first and last four hex characters:
// "0x1234…abcd". Shorter (non-address) input passes through unchanged.
func shortAddr(addr string) string {
	a := strings.TrimSpace(addr)
	if len(a) < 11 { // shorter than "0x1234…abcd"
		return a
	}
	return a[:6] + "…" + a[len(a)-4:]
}

// addr renders an address (or tx hash) as a copyable inline tag: the short
// form as the visible text, the FULL value in data-copy for the click-to-copy
// handler in static/js/app.js. Both sides are escaped here — html/template
// then treats the result as trusted markup, so nothing user-controlled reaches
// the DOM unescaped.
func addr(a string) template.HTML {
	v := strings.TrimSpace(a)
	if v == "" {
		return ""
	}
	return template.HTML(`<span class="addr" data-copy="` + template.HTMLEscapeString(v) +
		`" title="Click to copy">` + template.HTMLEscapeString(shortAddr(v)) + `</span>`)
}

// symbolFunc closes over the lowercased address → symbol map (Config.Tokens,
// inverted in main); an unknown address falls back to shortAddr.
func symbolFunc(tokens []config.TokenConfig) func(string) string {
	addrToSym := make(map[string]string, len(tokens))
	for _, t := range tokens {
		addrToSym[strings.ToLower(t.Address)] = t.Symbol
	}
	return func(addr string) string {
		key := strings.ToLower(strings.TrimSpace(addr))
		if sym, ok := addrToSym[key]; ok && sym != "" {
			return sym
		}
		return shortAddr(addr)
	}
}

// fmtTime renders unix seconds as "2026-11-28 15:04" (UTC); <= 0 (including
// the zero time.Time) renders as an em dash.
func fmtTime(unix int64) string {
	if unix <= 0 {
		return "—"
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04")
}

// fmtDur renders a duration in seconds the way loan terms are read:
// "90d", "90d 12h", "12h"; <= 0 renders as an em dash.
func fmtDur(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	switch {
	case d > 0 && h > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case d > 0:
		return fmt.Sprintf("%dd", d)
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

// tickBar renders filled/total as a bar of `|` (filled) and `.` (empty)
// cells across width characters; a non-positive total renders all dots.
func tickBar(filled, total int64, width int) string {
	if width < 0 {
		width = 0
	}
	n := 0
	if total > 0 {
		if filled < 0 {
			filled = 0
		}
		if filled > total {
			filled = total
		}
		n = int(filled * int64(width) / total)
	}
	return strings.Repeat("|", n) + strings.Repeat(".", width-n)
}

// hfBar renders the bond health factor as a 10-cell bar scaled linearly on
// [0, 2]: HF >= 2.0 fills all ten '#', a nil (unknown) factor renders
// "----------".
func hfBar(hf *float64) string {
	const cells = 10
	if hf == nil || math.IsNaN(*hf) || math.IsInf(*hf, 0) {
		return strings.Repeat("-", cells)
	}
	v := *hf
	if v >= 2 {
		return strings.Repeat("#", cells)
	}
	if v < 0 {
		v = 0
	}
	n := int(v / 2 * cells)
	return strings.Repeat("#", n) + strings.Repeat("-", cells-n)
}

// idleBar renders the idle block gap as a 20-cell bar over a 5000-block
// display window: the value is clamped to [0, 5000] and scaled linearly, so a
// gap of 5000 blocks or more fills all twenty cells. The window is a display
// choice (documented), not a data bound.
func idleBar(idle int64) string {
	const cells, window = 20, int64(5000)
	if idle < 0 {
		idle = 0
	}
	if idle > window {
		idle = window
	}
	n := int(idle * cells / window)
	return strings.Repeat("#", n) + strings.Repeat(".", cells-n)
}

// formatHF renders a health factor with three decimals (the candidate
// threshold sits near 1.05, so two would round across it); nil / NaN / Inf
// render as an em dash.
func formatHF(hf *float64) string {
	if hf == nil || math.IsNaN(*hf) || math.IsInf(*hf, 0) {
		return "—"
	}
	return strconv.FormatFloat(*hf, 'f', 3, 64)
}

// numStr groups an integer decimal string ("1234567" → "1,234,567"). Values
// that do not fit int64 (78-digit numeric max) pass through unchanged; an
// empty string renders as an em dash.
func numStr(s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return "—"
	}
	v, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return t
	}
	return thousands(v)
}

// formatAmount is the single formatter of raw on-chain integers: it divides by
// 10^decimals of the given token and nothing else. Every template entry point
// (amount, amountWithTicker, amountAbbrev) goes through it, so there is exactly
// one place where a decimal point can be placed wrong.
//
// An unknown token never renders as a bare integer that could be mistaken for a
// formatted amount: the marker is impossible to miss in a screenshot.
func formatAmount(raw, tokenAddr string, decimalsMap map[string]int) string {
	key := strings.ToLower(strings.TrimSpace(tokenAddr))
	if decimals, ok := decimalsMap[key]; ok {
		return calc.FormatUnits(raw, decimals)
	}
	return raw + " ⚠ NO DECIMALS"
}

// formatShort is formatAmount with the W2 display cap (calc.FormatUnitsShort)
// instead of full precision. An unknown token keeps the loud marker: without
// decimals there is nothing to divide by, and a bare integer would read as a
// formatted amount.
func formatShort(raw, tokenAddr string, decimalsMap map[string]int) string {
	key := strings.ToLower(strings.TrimSpace(tokenAddr))
	if decimals, ok := decimalsMap[key]; ok {
		return calc.FormatUnitsShort(raw, decimals)
	}
	return raw + " ⚠ NO DECIMALS"
}

// withTicker appends the token symbol to an amount — unless the amount
// already carries its own unit. The "<raw> wei" fallback of
// calc.FormatUnitsShort does, and "50 081 836 wei wstETH" would say it twice.
func withTicker(amount, symbol string) string {
	if strings.HasSuffix(amount, "wei") {
		return amount
	}
	return amount + " " + symbol
}

// web owns template loading and rendering for the HTML layer.
//
// Dev (Config.Mode != "release"): templates are read from disk on every
// render (paths relative to the process cwd: views/...), so edits show up
// without a restart. Prod (Config.Mode == "release"): everything comes from
// the embedded irisscan.FS and the base template set is parsed ONCE in
// newWeb; each render works on a Clone.
type web struct {
	prod   bool
	funcs  template.FuncMap
	base   *template.Template // release mode only: parsed once at startup
	srcFS  fs.FS              // template sources: disk (dev) or embed (prod)
	static http.FileSystem    // handler FS for GET /static/*
	logger *slog.Logger       // template failures of a render
}

// newWeb prepares the presentation layer. A release-mode parse failure is
// returned to New (which fails the process fast); dev never reads from disk
// until the first render.
func newWeb(cfg Config, logger *slog.Logger) (*web, error) {
	w := &web{funcs: templateFuncs(cfg), prod: cfg.Mode == "release", logger: logger}
	if w.prod {
		w.srcFS = irisscan.FS
		staticRoot, err := fs.Sub(irisscan.FS, "static")
		if err != nil {
			return nil, fmt.Errorf("static fs: %w", err)
		}
		w.static = http.FS(staticRoot)
	} else {
		w.srcFS = os.DirFS(".")
		w.static = http.Dir("static")
	}
	if w.prod {
		base, err := w.parse()
		if err != nil {
			return nil, err
		}
		w.base = base
	}
	return w, nil
}

// parse reads the layout and every partial from srcFS and returns the base
// template set named "layout". The layout is parsed first so its markup
// becomes the body of "layout"; partial files contribute only {{define}}
// blocks (whitespace outside a define is harmless).
func (w *web) parse() (*template.Template, error) {
	layout, err := fs.ReadFile(w.srcFS, layoutFile)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", layoutFile, err)
	}
	names, err := fs.Glob(w.srcFS, partialPattern)
	if err != nil {
		return nil, fmt.Errorf("glob %s: %w", partialPattern, err)
	}
	sort.Strings(names)
	var src strings.Builder
	src.Write(layout)
	for _, name := range names {
		raw, err := fs.ReadFile(w.srcFS, name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		src.WriteByte('\n')
		src.Write(raw)
	}
	t, err := template.New("layout").Funcs(w.funcs).Parse(src.String())
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	return t, nil
}

// acquire returns the template set for one render: a fresh Clone in release
// mode (so the base is safe for concurrent requests) or a fresh disk parse
// in dev.
func (w *web) acquire() (*template.Template, error) {
	if w.prod {
		return w.base.Clone()
	}
	return w.parse()
}

// renderPage writes a full HTML page: the "layout" skeleton with the
// "content" slot filled from file (main, pod card or error page).
func (w *web) renderPage(out io.Writer, file string, data any) error {
	t, err := w.acquire()
	if err != nil {
		return err
	}
	raw, err := fs.ReadFile(w.srcFS, file)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	if _, err := t.New("content").Parse(string(raw)); err != nil {
		return fmt.Errorf("parse %s: %w", file, err)
	}
	return t.ExecuteTemplate(out, "layout", data)
}

// renderPartial writes one named template — a {{define}} partial (HTMX swap
// endpoints) or the "sse-frame" composite (SSE default frame).
func (w *web) renderPartial(out io.Writer, name string, data any) error {
	t, err := w.acquire()
	if err != nil {
		return err
	}
	return t.ExecuteTemplate(out, name, data)
}

// htmlRender adapts the presentation layer to gin's render.HTMLRender, so a
// handler renders with the plain c.HTML(status, name, data) call: name is a
// page file (views/main.tmpl, views/stub.tmpl) or a {{define}} partial
// ("registry", "rail", "cards", "sse-frame"). Dev re-reads the
// sources from disk on every render, release uses the parsed-once embed — the
// call site does not care which.
type htmlRender struct {
	web *web
}

// Instance implements render.HTMLRender.
func (r htmlRender) Instance(name string, data any) render.Render {
	return htmlPage{web: r.web, name: name, data: data}
}

// htmlPage is one render: gin records the status first, then calls Render.
type htmlPage struct {
	web  *web
	name string
	data any
}

// Render writes into a buffer first: a template failure must not leak a
// half-rendered page. The status gin recorded has not been flushed at this
// point, so a failure can still be replaced by a 500 with the JSON error
// contract.
func (p htmlPage) Render(out http.ResponseWriter) error {
	var buf bytes.Buffer
	if err := p.render(&buf); err != nil {
		return p.fail(out, err)
	}
	p.WriteContentType(out)
	_, err := out.Write(buf.Bytes())
	return err
}

// WriteContentType implements render.Render: text/html is set only once the
// render succeeded, which keeps the failure path free to answer with JSON.
func (p htmlPage) WriteContentType(out http.ResponseWriter) {
	header := out.Header()
	if len(header["Content-Type"]) == 0 {
		header.Set("Content-Type", "text/html; charset=utf-8")
	}
}

// render dispatches on the name: the page files are full layouts, every
// other name is a {{define}} partial.
func (p htmlPage) render(out io.Writer) error {
	switch p.name {
	case mainPageFile, podCardFile, errorPageFile, notFoundPageFile:
		return p.web.renderPage(out, p.name, p.data)
	default:
		return p.web.renderPartial(out, p.name, p.data)
	}
}

// fail logs the template error and answers with the JSON error contract.
func (p htmlPage) fail(out http.ResponseWriter, err error) error {
	p.web.logger.Error("template render failed", "template", p.name, "err", err)
	body, _ := json.Marshal(errorBody{
		Error: errorDetail{Code: errorCode(http.StatusInternalServerError), Message: msgInternal},
	})
	out.Header().Set("Content-Type", contentTypeJSON)
	out.WriteHeader(http.StatusInternalServerError)
	_, _ = out.Write(append(body, '\n'))
	return err
}

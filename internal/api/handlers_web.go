package api

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/gin-gonic/gin"
)

// HTML presentation handlers: the full pages and the HTMX partial swaps.
// Everything here reads through the Store interface — the same
// data as the JSON /v1 endpoints, plus the two HTML-only aggregations
// (StatusBreakdown, PodHealthByPods) that the JSON handlers must not call.
//
// Handlers only return *ApiError (wrapper.go renders it) and render successes
// with the plain c.HTML(status, name, data) call — the render itself lives in
// web.go.

// Page limits of the HTML layer.
const (
	// execCardLimit bounds the LatestPodHealth(candidateOnly) read that feeds
	// the executable card.
	execCardLimit = 3
	// podCardEventsLimit is the events timeline depth of the loan card.
	podCardEventsLimit = 50
	// podCardPostingsLimit is the journal depth of the loan card. pod_entries
	// is append-only (every event posts), so an unbounded render would make the
	// page grow for the whole life of the loan; the header still reports the
	// full size of the journal.
	podCardPostingsLimit = 50
	// podCardHistoryLimit is the pod_health depth the observation sessions are
	// built from (newest-first). Bounded so a long-lived pod cannot make the
	// card query grow without limit; the sessions only need the recent bursts.
	podCardHistoryLimit = 500
	// capacityBarWidth is the width of the POSITIONS capacity bar.
	capacityBarWidth = 20
)

// MainHandler serves the full pages and the HTMX partial swaps.
type MainHandler struct {
	*deps
}

// venueHFTitle names the quantity the registry's HF column prints.
const venueHFTitle = "VENUE HF · collateral × lltv / venue debt"

// HandleMain serves GET / and GET /main (alias; "/" is canonical): the full
// overview page. Query: status (registry filter), cursor (registry page),
// mirrored into the HTMX partial endpoints.
func (h *MainHandler) HandleMain(c *gin.Context) *ApiError {
	status, err := statusParam(c)
	if err != nil {
		return toHTMLApiError(badRequest(err), mainPageFile, h.errorData("IRIS SCAN / ERROR"))
	}

	var (
		afterBlock int64
		afterPod   string

		hasCursor = false
	)

	if raw := c.Query("cursor"); raw != "" {
		afterBlock, afterPod, err = decodePodCursor(raw)
		if err != nil {
			return toHTMLApiError(badRequest(err, msgInvalidCursor), mainPageFile, h.errorData("IRIS SCAN / ERROR"))
		}
		hasCursor = true
	}
	page, err := h.buildMainPage(c.Request.Context(), status, hasCursor, afterBlock, afterPod)
	if err != nil {
		return toHTMLApiError(toApiError(err), mainPageFile, h.errorData("IRIS SCAN / ERROR"))
	}
	c.HTML(http.StatusOK, mainPageFile, page)
	return nil
}

// buildMainPage assembles the full-page data model: rail from StatusCounts,
// cards from the StatusBreakdown GROUP BY + the executable candidates and the
// registry page from ListPods merged with PodHealthByPods (HF column).
func (h *MainHandler) buildMainPage(ctx context.Context, status string, hasCursor bool, afterBlock int64, afterPod string) (Page, error) {
	page := Page{
		Title:        "IRIS SCAN / OVERVIEW",
		ChainID:      uint64(h.chainID),
		Env:          h.envLabel(),
		SSE:          true, // the overview IS the frame the SSE tick re-renders
		StatusFilter: status,
	}

	snap, err := h.liveSnapshot(ctx)
	if err != nil {
		return page, err
	}
	// Full-page paint: Live stays false — no .flash class is rendered until the
	// first SSE frame swaps it in.
	page.Rail = snap.rail
	page.Cards = snap.cards

	registry, err := h.buildRegistry(ctx, status, hasCursor, afterBlock, afterPod)
	if err != nil {
		return page, err
	}
	page.Registry = registry
	page.NextCursor = registry.NextCursor
	return page, nil
}

// HandleRegistryPartial serves GET /partials/registry (query status, cursor):
// the registry partial only, for the HTMX filter-tab / NEXT swaps into
// #registry-rows. The response keeps the selection in the query, so the
// active tab styling comes back with the rows.
func (h *MainHandler) HandleRegistryPartial(c *gin.Context) *ApiError {
	status, err := statusParam(c)
	if err != nil {
		return badRequest(err)
	}
	hasCursor := false
	var afterBlock int64
	var afterPod string
	if raw := c.Query("cursor"); raw != "" {
		afterBlock, afterPod, err = decodePodCursor(raw)
		if err != nil {
			return badRequest(err, msgInvalidCursor)
		}
		hasCursor = true
	}
	registry, err := h.buildRegistry(c.Request.Context(), status, hasCursor, afterBlock, afterPod)
	if err != nil {
		return toApiError(err)
	}
	page := Page{StatusFilter: status, Registry: registry, NextCursor: registry.NextCursor}
	c.HTML(http.StatusOK, "registry", page)
	return nil
}

// HandleRailPartial and HandleCardsPartial serve GET /partials/rail and
// GET /partials/cards: SSE-style re-renders of the two live partials (Live is
// set, so a client-side re-render flashes like an SSE frame).
func (h *MainHandler) HandleRailPartial(c *gin.Context) *ApiError {
	snap, err := h.liveSnapshot(c.Request.Context())
	if err != nil {
		return toApiError(err)
	}
	snap.rail.Live = true
	c.HTML(http.StatusOK, "rail", Page{Rail: snap.rail})
	return nil
}

func (h *MainHandler) HandleCardsPartial(c *gin.Context) *ApiError {
	snap, err := h.liveSnapshot(c.Request.Context())
	if err != nil {
		return toApiError(err)
	}
	// Rail.Live is the "SSE-rendered" flag templates gate .flash on.
	c.HTML(http.StatusOK, "cards", Page{Rail: Rail{Live: true}, Cards: snap.cards})
	return nil
}

// HandlePodCard serves GET /pods/:addr — the loan card: passport, balances,
// settlement metrics, the event timeline and the ledger journal.
//
// Failure routing:
//   - a malformed address and a store failure are classified by the error
//     mapper (toApiError/toHTMLApiError) and rendered by the wrapper on the
//     system-error page — the handler never formats a failure itself;
//   - an unknown pod is not a failure: the card template carries that state
//     itself ({{if .error}} → "POD NOT FOUND"), so the user still sees the
//     page chrome and a way back.
func (h *MainHandler) HandlePodCard(c *gin.Context) *ApiError {
	addr, err := addrParam(c)
	if err != nil {
		return toHTMLApiError(badRequest(err), errorPageFile, h.errorData("IRIS SCAN / ERROR"))
	}
	ctx := c.Request.Context()

	card, err := h.store.PodByIdFull(ctx, h.chainID, addr)
	if err != nil {
		return toHTMLApiError(toApiError(err), errorPageFile, h.errorData("IRIS SCAN / ERROR"))
	}

	data, err := h.podCardBase(ctx, addr)
	if err != nil {
		return toHTMLApiError(toApiError(err), errorPageFile, h.errorData("IRIS SCAN / ERROR"))
	}
	if card == nil {
		data["error"] = msgPodNotFound
		data["SSERail"] = false // a not-found screen has no live strip to update
		c.HTML(http.StatusNotFound, podCardFile, data)
		return nil
	}

	view, err := h.buildPodCard(ctx, *card)
	if err != nil {
		return toHTMLApiError(toApiError(err), errorPageFile, h.errorData("IRIS SCAN / ERROR"))
	}
	data["Card"] = view
	c.HTML(http.StatusOK, podCardFile, data)
	return nil
}

// podCardBase is the render data of the card page before the card itself is
// loaded: the keys the layout and the rail read off the root (gin.H, so the
// template can branch on the lowercase "error" the wrapper injects too) plus
// the addressed pod. The rail is a real read — a card page shows the same
// index telemetry as the rest of the site.
func (h *MainHandler) podCardBase(ctx context.Context, addr string) (gin.H, error) {
	counts, err := h.store.StatusCounts(ctx, h.chainID)
	if err != nil {
		return nil, fmt.Errorf("status counts: %w", err)
	}
	return gin.H{
		"Title":   "IRIS SCAN / POD " + addr,
		"ChainID": uint64(h.chainID),
		"Env":     h.envLabel(),
		"Rail":    railFrom(counts),
		// The card body stays outside the swap; only the rail is live.
		"SSERail": true,
		"Pod":     addr,
		"error":   "",
		"Card":    (*PodCardView)(nil),
	}, nil
}

// buildPodCard shapes one loaded card for the template: the passport and the
// balances from the snapshot, the settlement metrics from the analytics row
// (only when it exists — otherwise the template says so instead of showing
// zeros), the event timeline and the journal.
//
// Every source after ListPodEvents is OPTIONAL: venue_state_latest, pod_health,
// the venue oracle and the pod_health history are read independently, and a
// failure of any of them degrades exactly that block — it is logged with the
// pod and the source, the card still renders, and the raw error never reaches
// the user. "Query succeeded, no row" and "query failed" are kept apart all the
// way into the view model.
func (h *MainHandler) buildPodCard(ctx context.Context, card models.PodCard) (*PodCardView, error) {
	events, _, err := h.store.ListPodEvents(ctx, h.chainID, card.Pod.Pod, podCardEventsLimit, false, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list pod events: %w", err)
	}

	symbol := symbolFunc(h.cfg.Tokens)
	view := &PodCardView{
		Pod:    card.Pod.Pod,
		Status: card.Pod.Status,
		Meta:   metaFrom(card.Pod, symbol),
		Events: make([]FeedRow, 0, len(events)),
		// Defaults of a source that has not answered yet; each read below
		// replaces them with the state it actually observed.
		Venue:            venueRiskEmpty(),
		Bond:             bondRiskEmpty(),
		Candidate:        candidateEmpty(),
		ObservationState: "empty",
	}
	for _, e := range events {
		view.Events = append(view.Events, FeedRow{
			Block:  e.BlockNumber,
			Kind:   e.Kind,
			Deltas: eventDeltas(e),
		})
	}
	if card.HasAnalytics {
		view.Settlement = settlementFrom(card.Analytics)
	}
	view.PostingsTotal = len(card.Entries)
	view.Postings = postingsFrom(latestPostings(card.Entries, podCardPostingsLimit))

	view.VenueIndices.Configured = h.oracle != nil && card.Pod.VenueID != nil
	if view.VenueIndices.Configured {
		if ci, di, block, ok := h.oracle.FreshIndices(ctx, card.Pod); ok && (ci != nil || di != nil) {
			view.VenueIndices.OK = true
			view.VenueIndices.Block = block
			if ci != nil {
				view.VenueIndices.CollateralIndex = ci.String()
			}
			if di != nil {
				view.VenueIndices.DebtIndex = di.String()
			}
		}
	}

	staleAfter := snapshotStaleAfter(h.cfg.HealthSnapshotInterval)
	now := time.Now()

	// VENUE SLICE — venue_state_latest.
	if vs, verr := h.store.VenueStateByPods(ctx, h.chainID, []string{card.Pod.Pod}); verr != nil {
		h.logger.Warn("pod card: venue slice read failed",
			"pod", card.Pod.Pod, "source", "venue_state_latest", "err", verr)
		view.Venue = venueRiskFailed()
	} else if v, ok := vs[models.NormalizeAddress(card.Pod.Pod)]; ok {
		view.Venue = venueRiskFrom(v, card.Pod.VenueID, staleAfter, now)
	}

	var healthRow *models.PodHealth
	if hp, herr := h.store.PodHealthByPods(ctx, h.chainID, []string{card.Pod.Pod}); herr != nil {
		h.logger.Warn("pod card: health slice read failed",
			"pod", card.Pod.Pod, "source", "pod_health", "err", herr)
		view.Bond = bondRiskFailed()
		view.Candidate = candidateFailed()
	} else if hrow, ok := hp[models.NormalizeAddress(card.Pod.Pod)]; ok {
		hh := hrow
		view.Bond = bondRiskFrom(hh, staleAfter, now)
		view.Candidate = candidateFrom(hh)
		healthRow = &hh
	}

	exp := calc.ExposureOf(card.Pod.Debt, card.Pod.Bond, card.Pod.Surplus)
	view.ExposureState = string(exp)
	view.Exposure = exposureView(string(exp))
	view.DebtZero = exp != calc.ExposureDebtOutstanding
	var analyticsRow *models.PodAnalytics
	if card.HasAnalytics {
		a := card.Analytics
		analyticsRow = &a
	}

	br := bondRequirementFrom(healthRow, analyticsRow)
	amounts := calc.PodAmounts{
		Collateral:      card.Pod.Collateral,
		Debt:            card.Pod.Debt,
		Bond:            card.Pod.Bond,
		BondRequirement: deref(br),
		FixedLeg:        card.Pod.FixedLeg,
		Surplus:         card.Pod.Surplus,
		CollateralToken: card.Pod.CollateralToken,
		DebtToken:       card.Pod.DebtToken,
	}
	decimals := tokenDecimals(h.cfg.Tokens)
	view.Guard = guardView(calc.CandidateGuard(amounts), amounts, decimals, symbol)
	view.PendingWithdrawal = withdrawalView(calc.PendingWithdrawal(amounts), decimals, symbol)

	switch history, oerr := h.store.PodHealthHistory(ctx, h.chainID, card.Pod.Pod,
		nil, nil, podCardHistoryLimit); {
	case oerr != nil:
		h.logger.Warn("pod card: health history read failed",
			"pod", card.Pod.Pod, "source", "pod_health", "err", oerr)
		view.ObservationState = "error"
	case len(history) == 0:
		view.ObservationState = "empty"
	default:
		stamps := make([]time.Time, 0, len(history))
		for _, row := range history {
			stamps = append(stamps, row.SnapshotAt)
		}
		obs := BuildObservation(stamps, h.cfg.HealthSnapshotInterval, time.Now())
		view.Observation = &obs
		view.ObservationState = "ok"
	}
	return view, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func metaFrom(p models.PodUpsert, symbol func(string) string) PodMeta {
	venue := "—"
	if p.VenueID != nil {
		venue = strconv.Itoa(int(*p.VenueID))
	}
	return PodMeta{
		Pod:        p.Pod,
		Borrower:   p.Borrower,
		Solver:     p.Solver,
		Status:     p.Status,
		Pair:       symbol(p.CollateralToken) + " / " + symbol(p.DebtToken),
		Collateral: p.Collateral, CollateralToken: p.CollateralToken,
		Debt: p.Debt, DebtToken: p.DebtToken,
		Bond:            p.Bond,
		FixedLeg:        p.FixedLeg,
		FloatingLeg:     p.FloatingLeg,
		Surplus:         p.Surplus,
		CollateralIndex: p.CollateralIndex,
		DebtIndex:       p.DebtIndex,
		FixedRate:       p.FixedRate,
		OverdueRate:     p.OverdueRate,
		LLTV:            p.BondLltv,
		Fee:             p.Fee,
		Maturity:        p.Maturity,
		Duration:        int64(p.Duration),
		OverduePeriod:   int64(p.OverduePeriod),
		OpenedBlock:     p.OpenedBlock,
		OpenedTx:        hex0x(p.OpenedTx),
		VenueID:         venue,
		LastUpdate:      p.LastUpdate,
		StateBlock:      p.StateBlock,
	}
}

// settlementFrom maps the analytics row onto the settlement block. Amounts
// stay raw: debt-side values are formatted with the debt token, collateral-side
// ones with the collateral token (both live in Meta).
//
// BondHealthy is intentionally dropped: a positive drawdown is not an
// unhealthy bond, and the health slice carries no exact health status this
// block could show instead of it.
func settlementFrom(a models.PodAnalytics) *PodSettlement {
	return &PodSettlement{
		BondRequirement:       a.BondRequirement,
		Residual:              a.Residual,
		Net:                   a.Net,
		PerformanceFee:        a.PerformanceFee,
		SurplusFee:            a.SurplusFee,
		ClaimSolverDebt:       a.ClaimSolverDebt,
		ClaimFeeDebt:          a.ClaimFeeDebt,
		ClaimSolverCollateral: a.ClaimSolverCollateral,
		ClaimFeeCollateral:    a.ClaimFeeCollateral,
		EntryCount:            a.EntryCount,
		StateBlock:            a.StateBlock,
		UpdatedAt:             a.UpdatedAt.Unix(),
	}
}

// postingsFrom maps the ledger entries onto journal groups: one group per
// entry with its lines and the debit/credit totals (an entry is balanced per
// asset and carries exactly one asset, so the totals are comparable).
func postingsFrom(entries []models.PodEntry) []PostingView {
	out := make([]PostingView, 0, len(entries))
	for _, e := range entries {
		pv := PostingView{
			ID:       e.EntryID,
			Unix:     e.Ts.Unix(),
			Step:     e.EventType,
			TxHash:   hex0x(e.TxHash),
			LogIndex: e.LogIndex,
			Key:      e.IdempotencyKey,
			Descr:    e.Descr,
			Reversal: e.ReversesEntryID != nil,
			Lines:    make([]PostingLineView, 0, len(e.Lines)),
		}
		debit, credit := new(big.Int), new(big.Int)
		totals := true
		for _, l := range e.Lines {
			pv.Lines = append(pv.Lines, PostingLineView{
				Account: l.Account,
				Asset:   l.Asset,
				Amount:  l.Amount,
				IsDebit: l.IsDebit,
			})
			if pv.Asset == "" {
				pv.Asset = l.Asset
			}
			v, ok := new(big.Int).SetString(l.Amount, 10)
			if !ok {
				totals = false // never render a total we could not compute
				continue
			}
			if l.IsDebit {
				debit.Add(debit, v)
			} else {
				credit.Add(credit, v)
			}
		}
		if totals {
			pv.Debit, pv.Credit = debit.String(), credit.String()
		}
		out = append(out, pv)
	}
	return out
}

// latestPostings keeps the tail of the journal — the newest entries in chain
// order — so the card renders a bounded window while PodByIdFull still hands
// back the whole (append-only) journal. A non-positive limit or a journal that
// already fits is returned untouched.
func latestPostings(entries []models.PodEntry, limit int) []models.PodEntry {
	if limit <= 0 || len(entries) <= limit {
		return entries
	}
	return entries[len(entries)-limit:]
}

// snapshot is the combined read behind the SSE tick, the rail/cards partial
// helpers and the main page: StatusCounts + StatusBreakdown (the one GROUP
// BY, HTML-only) + the freshest executable candidates, plus the derived
// presentation fields. JSON /v1 handlers never reach this path.
type snapshot struct {
	counts     models.StatusCounts
	breakdown  map[string]int64
	split      models.ExposureSplit
	candidates []models.PodHealth
	rail       Rail
	cards      Cards
}

// liveSnapshot performs the single combined store read of a tick.
func (d *deps) liveSnapshot(ctx context.Context) (snapshot, error) {
	snap := snapshot{}
	counts, err := d.store.StatusCounts(ctx, d.chainID)
	if err != nil {
		return snap, fmt.Errorf("status counts: %w", err)
	}
	breakdown, err := d.store.StatusBreakdown(ctx, d.chainID)
	if err != nil {
		return snap, fmt.Errorf("status breakdown: %w", err)
	}
	candidates, _, err := d.store.LatestPodHealth(ctx, d.chainID, true, execCardLimit, false, "")
	if err != nil {
		return snap, fmt.Errorf("candidates: %w", err)
	}
	// The balance split is a separate read: it is derived from the balances,
	// not from the status GROUP BY, and the summary must print it (V4.3.3).
	split, err := d.store.ExposureSplit(ctx, d.chainID)
	if err != nil {
		return snap, fmt.Errorf("exposure split: %w", err)
	}
	snap.counts = counts
	snap.breakdown = breakdown
	snap.split = split
	snap.candidates = candidates
	snap.rail = railFrom(counts)
	snap.cards = cardsFrom(counts, breakdown, candidates, split)
	return snap, nil
}

// buildRegistry loads one registry page (ListPods) and merges the HF column
// from PodHealthByPods — the HTML-only join the JSON /v1/pods contract does
// not have.
func (d *deps) buildRegistry(ctx context.Context, status string, hasCursor bool, afterBlock int64, afterPod string) (Registry, error) {
	items, hasMore, err := d.store.ListPods(ctx, d.chainID, status, defaultListLimit, hasCursor, afterBlock, afterPod)
	if err != nil {
		return Registry{}, fmt.Errorf("list pods: %w", err)
	}
	addrs := make([]string, 0, len(items))
	for _, p := range items {
		addrs = append(addrs, p.Pod)
	}
	health, err := d.store.PodHealthByPods(ctx, d.chainID, addrs)
	if err != nil {
		return Registry{}, fmt.Errorf("pod health by pods: %w", err)
	}
	byPod := make(map[string]models.PodHealth, len(health))
	for k, v := range health {
		byPod[models.NormalizeAddress(k)] = v
	}

	venueByPod := make(map[string]models.VenueStateLatest, len(addrs))
	if vs, verr := d.store.VenueStateByPods(ctx, d.chainID, addrs); verr != nil {
		d.logger.Warn("venue state by pods", "err", verr)
	} else {
		for k, v := range vs {
			venueByPod[models.NormalizeAddress(k)] = v
		}
	}

	symbol := symbolFunc(d.cfg.Tokens)
	reg := Registry{Filter: status, Rows: make([]RegistryRow, 0, len(items))}
	for _, p := range items {
		exp := calc.ExposureOf(p.Debt, p.Bond, p.Surplus)
		row := RegistryRow{
			Pod:                 p.Pod,
			Borrower:            p.Borrower,
			Pair:                symbol(p.CollateralToken) + " / " + symbol(p.DebtToken),
			Rate:                p.FixedRate,
			Debt:                p.Debt,
			DebtTokenAddr:       p.DebtToken,
			Collateral:          p.Collateral,
			CollateralTokenAddr: p.CollateralToken,
			ExposureState:       string(exp),
			DebtZero:            exp != calc.ExposureDebtOutstanding,
			Status:              p.Status,
			Asof:                p.LastUpdate,
			HFP:                 "—",
			HFBar:               hfBar(nil),
			HFTitle:             venueHFTitle + " · no venue snapshot",
		}
		pod := models.NormalizeAddress(p.Pod)
		if v, ok := venueByPod[pod]; ok && v.VenueHF != nil {
			if ratio, ok := wadValue(*v.VenueHF); ok {
				row.HFP = strconv.FormatFloat(ratio, 'f', 4, 64)
				row.HFBar = hfBar(&ratio)
				row.HFTitle = venueHFTitle
			}
		}
		if h, ok := byPod[pod]; ok {
			if bond := formatHF(h.BondHealthFactor); bond != "—" {
				row.BondHFP = bond
				row.HFTitle += " · BOND HF " + bond + " (bondLltv / drawdown)"
			}
			if h.Candidate {
				row.Candidate = true
				if len(h.CandidateReasons) > 0 {
					row.CandidateReason = strings.Join(h.CandidateReasons, " · ")
				}
			}
		}
		reg.Rows = append(reg.Rows, row)
	}
	if hasMore && len(items) > 0 {
		reg.NextCursor = podCursor(items[len(items)-1])
	}
	return reg, nil
}

// errorData is the render data of an HTML error page: a zero Page (so every
// field the layout and the partials read resolves to a zero value instead of
// "<no value>") plus the chain/env badges. The wrapper injects "error" and
// "code" into it.
func (d *deps) errorData(title string) gin.H {
	p := Page{Title: title, ChainID: uint64(d.chainID), Env: d.envLabel()}
	return gin.H{
		"Title":        p.Title,
		"ChainID":      p.ChainID,
		"Env":          p.Env,
		"Rail":         p.Rail,
		"Cards":        p.Cards,
		"Registry":     p.Registry,
		"StatusFilter": p.StatusFilter,
		"NextCursor":   p.NextCursor,
	}
}

// eventDeltas condenses an event's non-null, non-zero numeric fields into a
// compact "debt 1,234 · bond 56" string; nothing to show → "—".
func eventDeltas(e models.EventRow) string {
	parts := make([]string, 0, 6)
	add := func(label string, v *string) {
		if v == nil {
			return
		}
		s := strings.TrimSpace(*v)
		if s == "" || s == "0" {
			return
		}
		parts = append(parts, label+" "+numStr(s))
	}
	add("coll", e.Collateral)
	add("debt", e.Debt)
	add("bond", e.Bond)
	add("fixed", e.FixedLeg)
	add("float", e.FloatingLeg)
	add("surr", e.Surplus)
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " · ")
}

// railFrom maps StatusCounts onto the status strip. Idle is the log-sparseness
// gap cursor_block − last_event_block (blocks since the last indexed event,
// clamped at 0), drawn as a 20-cell bar over a 5000-block window; Upd is the
// cursor age as an hh:mm:ss timer — the real "is the index alive" signal.
func railFrom(counts models.StatusCounts) Rail {
	idle := counts.CursorBlock - counts.LastEventBlock
	if idle < 0 {
		idle = 0
	}
	return Rail{
		Head:    thousands(counts.CursorBlock),
		Idle:    idle,
		IdleBar: idleBar(idle),
	}
}

// cardsFrom maps counts + the StatusBreakdown GROUP BY + the executable
// candidates onto the metric cards. IdleSpan is the same block gap as the rail
// (cursor_block − last_event_block): both block numbers are already in
// StatusCounts, so no extra query is needed.
func cardsFrom(counts models.StatusCounts, breakdown map[string]int64, candidates []models.PodHealth, split models.ExposureSplit) Cards {
	total := counts.Pods
	active := breakdown[string(models.PositionActive)]
	other := total - active
	if other < 0 {
		other = 0
	}
	idle := counts.CursorBlock - counts.LastEventBlock
	if idle < 0 {
		idle = 0
	}
	c := Cards{
		PodsTotal:      thousands(total),
		Active:         active,
		Other:          other,
		CapacityBar:    tickBar(active, total, capacityBarWidth),
		Exposure:       exposureSummary(split),
		Events:         thousands(counts.Events),
		IdleSpan:       idle,
		LastEventBlock: thousands(counts.LastEventBlock),
		ExecCount:      int64(len(candidates)),
	}
	if len(candidates) > 0 {
		c.ExecPod = candidates[0].Pod
		c.ExecHFP = formatHF(candidates[0].BondHealthFactor)
	}
	return c
}

// envLabel is the footer's environment badge derived from the gin run mode.
func (d *deps) envLabel() string {
	switch d.cfg.Mode {
	case "release":
		return "PROD"
	case "test":
		return "TEST"
	default:
		return "DEV"
	}
}

// --- V4: exposure reading beside the lifecycle marker ----------------------

// exposureSummary renders the mandatory split of the summary (V4.3.3):
// "7 with debt · 10 bond only · 3 empty". A bare status count ("4
// overdue") is not an exposure reading and is banned by the template test.
func exposureSummary(s models.ExposureSplit) string {
	return fmt.Sprintf("%d with debt · %d bond only · %d empty",
		s.Debt, s.BondOnly, s.Empty)
}

// guardSpec maps a candidate_guard member onto the uppercase label the
// CANDIDATE block prints and the exact lowercase caption the specification
// fixes for it (V7.2.2). Every non-zero member gets its own line fragment —
// the block must enumerate them all, not pick one.
var guardSpec = map[string]struct{ label, caption string }{
	"debt":             {"DEBT", "venue debt still open"},
	"surplus":          {"RESIDUAL DUST", "residual dust"},
	"fixed_leg":        {"RESIDUAL FIXED LEG", "residual fixed leg"},
	"bond":             {"BOND", "solver bond not withdrawn"},
	"bond_requirement": {"BOND REQUIREMENT", "withdrawal floor still open"},
	"collateral":       {"COLLATERAL", "withdrawable collateral"},
}

// guardValue renders one member's amount in the unit it is kept in. Debt and
// collateral are real token balances and get a ticker; the position fields are
// raw integers, grouped, with "wei" on the two the specification writes that
// way.
func guardValue(m calc.GuardMember, a calc.PodAmounts, decimals map[string]int, symbol func(string) string) string {
	switch m.Name {
	case "debt":
		// Token-denominated: the W2 cap applies (W2 — CANDIDATE).
		return withTicker(formatShort(m.Value, a.DebtToken, decimals), symbol(a.DebtToken))
	case "collateral":
		return withTicker(formatShort(m.Value, a.CollateralToken, decimals), symbol(a.CollateralToken))
	case "surplus", "fixed_leg":
		// Position fields stay raw with a wei unit — the wording V7.2 fixed.
		return groupDecimal(m.Value) + " wei"
	default: // bond, bond_requirement
		return groupDecimal(m.Value)
	}
}

// guardView keeps EVERY non-zero candidate_guard member, in the fixed order of
// calc.GuardNames, with its label, its formatted value and its caption.
func guardView(members []calc.GuardMember, a calc.PodAmounts, decimals map[string]int, symbol func(string) string) []GuardView {
	out := make([]GuardView, 0, len(members))
	for _, m := range members {
		if !m.NonZero {
			continue
		}
		spec := guardSpec[m.Name]
		out = append(out, GuardView{
			Label: spec.label, Value: guardValue(m, a, decimals, symbol), Caption: spec.caption,
		})
	}
	return out
}

// withdrawalView formats the pending-withdrawal list with each amount's
// ticker. Empty while the pod still owes venue debt.
func withdrawalView(items []calc.WithdrawalItem, decimals map[string]int, symbol func(string) string) []WithdrawalView {
	out := make([]WithdrawalView, 0, len(items))
	for _, it := range items {
		out = append(out, WithdrawalView{
			Member: it.Member,
			// W2: every withdrawal amount goes through the display cap.
			Value: withTicker(formatShort(it.Amount, it.Asset, decimals), symbol(it.Asset)),
		})
	}
	return out
}

// groupDecimal inserts a space every three digits from the right, the way the
// specification writes raw amounts (50 081 836). Non-digits pass through
// unchanged, so a malformed balance is shown as-is rather than reformatted.
func groupDecimal(s string) string {
	if s == "" {
		return "0"
	}
	neg := s[0] == '-'
	digits := s
	if neg {
		digits = s[1:]
	}
	var b strings.Builder
	b.Grow(len(digits) + len(digits)/3)
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 && r >= '0' && r <= '9' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

package api

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"
)

// JSON contract for GET /v1/* — every response is
// "Content-Type: application/json; charset=utf-8":
//
//   - Every numeric(78,0) value is a decimal STRING ("3850000"): models
//     already stores them as strings; the API passes them through unchanged.
//   - Addresses are lowercase 0x… (models.NormalizeAddress on output).
//   - Enums (status, kind, emitter) are exactly as in the DB.
//   - bond_health_factor is the ONLY float: JSON number or null (null =
//     unknown/NoDrawdown — models.PodHealth.BondHealthFactor is *float64,
//     nil → null).
//   - venue_liquidated is bool or null (models.PodHealth.VenueLiquidated is
//     *bool, nil → null).
//   - Lists use the envelope {"items": [...], "next_cursor": "…" or null};
//     single objects are bare (no envelope). GET /v1/pods/{addr}/health is
//     the one named wrapper: {"health": <object|null>} — health is null when
//     the pod has no snapshot. GET /v1/health/{addr}/history has no cursor
//     parameter, so its next_cursor is always null (windowing is via from/to).
//   - Errors: {"error": {"code": "bad_request|not_found|internal|rate_limited
//     (plus unauthorized|forbidden|payload_too_large|unprocessable_entity|
//     service_unavailable|method_not_allowed from the shared error classifier)", "message": "…"}}
//     with the matching status. A 500 message never leaks internals (fixed
//     "internal error"; the real cause goes to slog).
//   - /v1/status includes server_time and started_at (unix seconds).

// Error codes and fixed messages of the error contract.
const (
	contentTypeJSON = "application/json; charset=utf-8"

	codeBadRequest       = "bad_request"
	codeUnauthorized     = "unauthorized"
	codeForbidden        = "forbidden"
	codeNotFound         = "not_found"
	codeMethodNotAllowed = "method_not_allowed"
	codePayloadTooLarge  = "payload_too_large"
	codeUnprocessable    = "unprocessable_entity"
	codeInternal         = "internal"
	codeRateLimited      = "rate_limited"
	codeUnavailable      = "service_unavailable"

	// headerRejectedRequests exposes the load-shedding counter (429 + 503) on
	// GET /v1/health. The JSON body of /v1/* is a frozen byte-for-byte
	// contract, so the number rides in a header instead of a new field.
	headerRejectedRequests = "X-Rejected-Requests"

	msgInvalidCursor = "invalid cursor"
	msgPodNotFound   = "pod not found"
	msgRouteNotFound = "route not found"
	msgInternal      = "internal error"
	msgRateLimited   = "rate limit exceeded"
	// msgMethodNotAllowed answers any method outside the GET-only surface
	// (methodGuard); the response carries Allow: GET, HEAD, OPTIONS.
	msgMethodNotAllowed = "method not allowed"
	// msgCSRFRejected denies a non-safe request whose Origin/Referer does not
	// name this host, or that carries neither header (csrfGuard).
	msgCSRFRejected = "cross-origin request rejected"
	// msgServerBusy rejects a request over api.max_concurrent (503).
	msgServerBusy = "server too busy"
	// msgStreamLimit rejects a GET /v1/stream over the global connection cap
	// with 503, before any SSE header is written (sse.go).
	msgStreamLimit = "too many concurrent streams"
	// msgStreamIPLimit rejects a stream over the per-IP cap (sse_max_connections_per_ip).
	msgStreamIPLimit = "too many concurrent streams from this address"
)

// errorCode maps an HTTP status onto the machine-readable code of the JSON
// error contract. Statuses outside the documented set (401/403/413/422/503 are
// produced by toApiError, never by the route handlers) get their conventional
// slug; anything else 5xx is an internal error and anything else is a generic
// error.
func errorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return codeBadRequest
	case http.StatusUnauthorized:
		return codeUnauthorized
	case http.StatusForbidden:
		return codeForbidden
	case http.StatusNotFound:
		return codeNotFound
	case http.StatusMethodNotAllowed:
		return codeMethodNotAllowed
	case http.StatusRequestEntityTooLarge:
		return codePayloadTooLarge
	case http.StatusUnprocessableEntity:
		return codeUnprocessable
	case http.StatusTooManyRequests:
		return codeRateLimited
	case http.StatusServiceUnavailable:
		return codeUnavailable
	default:
		if status >= http.StatusInternalServerError {
			return codeInternal
		}
		return "error"
	}
}

// StatusResponse is the bare body of GET /v1/status.
type StatusResponse struct {
	// CursorBlock is sync_cursor.last_block.
	CursorBlock int64 `json:"cursor_block"`
	// CursorUpdatedAt is the RFC3339 form of sync_cursor.updated_at; "" when
	// the cursor row does not exist yet.
	CursorUpdatedAt string `json:"cursor_updated_at"`
	// LastEventBlock is max(position_events.block_number); 0 with no events.
	LastEventBlock int64 `json:"last_event_block"`
	// CursorAgeSeconds is now - cursor_updated_at: seconds since the cursor
	// last advanced — the real "is the index alive" signal for the frontend.
	// 0 when there is no cursor row yet (never advanced). Replaces the old
	// lag_blocks, whose negative values (cursor ahead of the last event) only
	// reflected log sparseness and misled readers.
	CursorAgeSeconds int64 `json:"cursor_age_seconds"`
	// Events and Pods are count(position_events) and count(pods).
	Events int64 `json:"events"`
	Pods   int64 `json:"pods"`
	// ServerTime is the unix second the response was produced.
	ServerTime int64 `json:"server_time"`
	// StartedAt is the unix second the server started.
	StartedAt int64 `json:"started_at"`
	// Build stamp (internal/buildinfo). A screenshot without it is not
	// admissible evidence, so the API always carries the three values — the
	// page footer deliberately does not print them.
	Version string `json:"version"`
	GitSHA  string `json:"git_sha"`
	BuiltAt string `json:"built_at"`
}

// PodResponse is the JSON form of models.PodUpsert (statics + dynamics). It
// is the item of GET /v1/pods and the base of PodCardResponse.
type PodResponse struct {
	Pod             string `json:"pod"`
	Borrower        string `json:"borrower"`
	Solver          string `json:"solver"`
	CollateralToken string `json:"collateral_token"`
	DebtToken       string `json:"debt_token"`

	Maturity      int64  `json:"maturity"`
	Duration      int32  `json:"duration"`
	OverduePeriod int32  `json:"overdue_period"`
	FixedRate     string `json:"fixed_rate"`
	OverdueRate   string `json:"overdue_rate"`
	// BondLltv is the SOLVER BOND liquidation threshold (90% on mainnet) —
	// NOT the collateral threshold. The collateral one is venue_lltv below.
	BondLltv string `json:"bond_lltv"`
	Fee      string `json:"fee"`
	// FeeSource is the provenance of fee: "event" (fee_eras, the SetFee
	// timeline) or "subgraph" (explicit fallback). Absent on rows written
	// before migration 0004.
	FeeSource      string `json:"fee_source,omitempty"`
	VenueBitmap    string `json:"venue_bitmap"`
	OpenedBlock    int64  `json:"opened_block"`
	OpenedLogIndex int32  `json:"opened_log_index"`
	OpenedTx       string `json:"opened_tx"`

	// venue-side snapshot and its derivations. Every one
	// of them is null until the health worker has sampled the pod — null means
	// "not sampled", never 0.
	VenueLltv             *string `json:"venue_lltv"`
	VenueLltvSource       *string `json:"venue_lltv_source"`
	VenueHF               *string `json:"venue_hf"`
	VenueLiquidationPrice *string `json:"venue_liquidation_price"`
	// bond_hf: dimensionless ratio of the WAD-scaled bond LLTV to
	// bond_drawdown. Null when bond_drawdown is null or zero.
	BondHF *string `json:"bond_hf"`
	// bond_drawdown: contract-rounded drawdown in WAD. Null if there is no
	// active bond obligation or the inputs are unavailable; zero if the
	// obligation is active and there is no positive net funding loss.
	BondDrawdown *string `json:"bond_drawdown"`
	// Market identity derived from position.data (keccak256 of it).
	MarketID      *string `json:"market_id"`
	MarketLltv    *string `json:"market_lltv"`
	MarketEnabled *bool   `json:"market_enabled"`

	Status string `json:"status"`
	// StatusLegacy marks status as the LIFECYCLE marker frozen at the timestamp
	// of the event that last touched the pod (V4.3.4). It never changes on its
	// own and it does not answer "is there risk" — exposure_state does.
	StatusLegacy bool `json:"status_legacy"`
	// ExposureState is the authoritative wall-clock reading (V4.1):
	// debt_outstanding | bond_pending | dust_only | resolved. When debt is 0 it
	// is never debt_outstanding, whatever status says.
	ExposureState string `json:"exposure_state"`
	// LiquidatableAt = maturity + overduePeriod + 1 (models.PositionHealth).
	LiquidatableAt int64 `json:"liquidatable_at"`
	// OverdueDebt = debt > 0 ∧ now >= liquidatableAt (V4.2). The only exposure
	// signal the risk metrics and the posts consume; a pod with debt = 0 is
	// never overdue-debt.
	OverdueDebt bool `json:"overdue_debt"`
	// CandidateGuard carries a ≠0 flag per guard member (V4.2), so a candidate
	// at debt = 0 shows WHICH member keeps the pod open instead of implying
	// there is debt to liquidate.
	CandidateGuard map[string]bool `json:"candidate_guard"`
	// PendingWithdrawal lists what a pod with NO venue debt still holds —
	// collateral, surplus, the residual fixed leg and the solver's bond, each
	// with the token it is denominated in (V7.2.3). null while debt > 0:
	// with an open loan nothing is free to take.
	PendingWithdrawal []calc.WithdrawalItem `json:"pending_withdrawal"`

	Collateral string `json:"collateral"`
	Debt       string `json:"debt"`
	Bond       string `json:"bond"`
	// BondRequirement is served from the LAST SNAPSHOT (pod_health, else
	// pod_analytics), never from pods: no event carries it, so the pods column
	// is structurally 0. null = no snapshot yet; "0" = the obligation really
	// ended (T4).
	BondRequirement *string `json:"bond_requirement"`
	FixedLeg        string  `json:"fixed_leg"`
	FloatingLeg     string  `json:"floating_leg"`
	Surplus         string  `json:"surplus"`
	CollateralIndex string  `json:"collateral_index"`
	DebtIndex       string  `json:"debt_index"`
	VenueID         *int16  `json:"venue_id"`
	VenueData       *string `json:"venue_data"`
	LastUpdate      int64   `json:"last_update"`
	StateBlock      int64   `json:"state_block"`
}

// PodCardResponse is the bare body of GET /v1/pods/{addr}: the pod row plus
// its freshest health snapshot (null when the pod has none).
type PodCardResponse struct {
	PodResponse
	Health *HealthResponse `json:"health"`
}

// PodHealthResponse is the bare body of GET /v1/pods/{addr}/health: only the
// freshest snapshot; health is null when the pod has no snapshot.
type PodHealthResponse struct {
	Health *HealthResponse `json:"health"`
}

// HealthResponse is the JSON form of models.PodHealth: the item of
// GET /v1/health, GET /v1/liquidations and GET /v1/health/{addr}/history.
type HealthResponse struct {
	Pod         string `json:"pod"`
	BlockNumber int64  `json:"block_number"`
	// SnapshotAt is the RFC3339 write time of the snapshot.
	SnapshotAt       string   `json:"snapshot_at"`
	Collateral       string   `json:"collateral"`
	Debt             string   `json:"debt"`
	Bond             string   `json:"bond"`
	BondRequirement  string   `json:"bond_requirement"`
	FixedLeg         string   `json:"fixed_leg"`
	FloatingLeg      string   `json:"floating_leg"`
	Surplus          string   `json:"surplus"`
	CollateralIndex  string   `json:"collateral_index"`
	DebtIndex        string   `json:"debt_index"`
	BondHealthFactor *float64 `json:"bond_health_factor"` // null = unknown/NoDrawdown
	LiquidatableAt   int64    `json:"liquidatable_at"`
	VenueLiquidated  *bool    `json:"venue_liquidated"` // null = unknown
	Candidate        bool     `json:"candidate"`
	CandidateReasons []string `json:"candidate_reasons"`
}

// EventResponse is the JSON form of models.EventRow (minus the raw payload
// bytes), the item of GET /v1/pods/{addr}/events. Nullable numeric columns
// stay pointers: nil → JSON null.
type EventResponse struct {
	BlockNumber int64  `json:"block_number"`
	LogIndex    int32  `json:"log_index"`
	BlockHash   string `json:"block_hash"`
	TxHash      string `json:"tx_hash"`
	Emitter     string `json:"emitter"`
	Pod         string `json:"pod"`
	Kind        string `json:"kind"`
	Timestamp   int64  `json:"timestamp"`

	Collateral      *string `json:"collateral"`
	Debt            *string `json:"debt"`
	Bond            *string `json:"bond"`
	BondRequirement *string `json:"bond_requirement"`
	CollateralIndex *string `json:"collateral_index"`
	DebtIndex       *string `json:"debt_index"`
	FixedLeg        *string `json:"fixed_leg"`
	FloatingLeg     *string `json:"floating_leg"`
	Surplus         *string `json:"surplus"`

	VenueID *int16  `json:"venue_id"`
	Data    *string `json:"data"`
}

// errorBody is the wrapper of every error response.
type errorBody struct {
	Error errorDetail `json:"error"`
}

// errorDetail carries the machine-readable code and the human message.
type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// envelope is the list wrapper: {"items": [...], "next_cursor": …}.
type envelope struct {
	Items any `json:"items"`
	// NextCursor is the encoded keyset of the last item, or null when the
	// store reported no further page.
	NextCursor *string `json:"next_cursor"`
}

// newEnvelope builds the list wrapper; an empty nextCursor becomes JSON null
// and a nil items slice becomes [] so "items" is always an array.
func newEnvelope[T any](items []T, nextCursor string) envelope {
	if items == nil {
		items = make([]T, 0)
	}
	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	return envelope{Items: items, NextCursor: next}
}

// hex0x renders a 32-byte hash as a lowercase 0x-hex string (fmt only — the
// package deliberately avoids encoding/hex to keep imports minimal).
func hex0x(b []byte) string {
	return fmt.Sprintf("0x%x", b)
}

// newPodResponse maps models.PodUpsert onto PodResponse, normalizing every
// address to lowercase.
func newPodResponse(p models.PodUpsert) PodResponse {
	return newPodResponseAt(p, time.Now().Unix())
}

// newPodResponseAt is newPodResponse with an explicit clock: the derived
// exposure fields are wall-clock readings, so tests pin the time instead of
// depending on when they run.
func newPodResponseAt(p models.PodUpsert, now int64) PodResponse {
	dto := PodResponse{
		Pod:             models.NormalizeAddress(p.Pod),
		Borrower:        models.NormalizeAddress(p.Borrower),
		Solver:          models.NormalizeAddress(p.Solver),
		CollateralToken: models.NormalizeAddress(p.CollateralToken),
		DebtToken:       models.NormalizeAddress(p.DebtToken),

		Maturity:       p.Maturity,
		Duration:       p.Duration,
		OverduePeriod:  p.OverduePeriod,
		FixedRate:      p.FixedRate,
		OverdueRate:    p.OverdueRate,
		BondLltv:       p.BondLltv,
		Fee:            p.Fee,
		FeeSource:      p.FeeSource,
		VenueBitmap:    p.VenueBitmap,
		OpenedBlock:    p.OpenedBlock,
		OpenedLogIndex: p.OpenedLogIndex,
		OpenedTx:       hex0x(p.OpenedTx),

		Status:     p.Status,
		Collateral: p.Collateral,
		Debt:       p.Debt,
		Bond:       p.Bond,
		// BondRequirement is deliberately NOT taken from pods (structurally 0):
		// the handlers fill it from the last health/analytics snapshot.
		BondRequirement: nil,
		FixedLeg:        p.FixedLeg,
		FloatingLeg:     p.FloatingLeg,
		Surplus:         p.Surplus,
		CollateralIndex: p.CollateralIndex,
		DebtIndex:       p.DebtIndex,
		VenueID:         p.VenueID,
		VenueData:       p.VenueData,
		LastUpdate:      p.LastUpdate,
		StateBlock:      p.StateBlock,
	}
	applyExposure(&dto, now)
	return dto
}

// applyExposure fills the derived, wall-clock fields of a pod DTO:
// status_legacy, exposure_state, liquidatable_at, overdue_debt and
// candidate_guard. It is called twice on the card path — once from
// newPodResponse with the pod's own balances and once after the handler has
// attached the SERVED bond_requirement (pod_health/pod_analytics), because
// pods.bond_requirement is structurally 0 and the guard must not report a
// member that is actually open.
func applyExposure(dto *PodResponse, now int64) {
	br := ""
	if dto.BondRequirement != nil {
		br = *dto.BondRequirement
	}
	amounts := calc.PodAmounts{
		Collateral:      dto.Collateral,
		Debt:            dto.Debt,
		Bond:            dto.Bond,
		BondRequirement: br,
		FixedLeg:        dto.FixedLeg,
		Surplus:         dto.Surplus,
		CollateralToken: dto.CollateralToken,
		DebtToken:       dto.DebtToken,
	}
	dto.StatusLegacy = true
	dto.ExposureState = string(calc.ExposureOf(dto.Debt, dto.Bond, dto.Surplus))
	dto.LiquidatableAt = dto.Maturity + int64(dto.OverduePeriod) + 1
	dto.OverdueDebt = calc.OverdueDebt(dto.Debt, dto.LiquidatableAt, now)
	dto.CandidateGuard = calc.GuardFlags(calc.CandidateGuard(amounts))
	dto.PendingWithdrawal = calc.PendingWithdrawal(amounts)
}

// newPodCard attaches the freshest health snapshot (nil → JSON null).
func newPodCard(p models.PodUpsert, h *models.PodHealth) PodCardResponse {
	card := PodCardResponse{PodResponse: newPodResponse(p)}
	if h != nil {
		health := newHealthResponse(*h)
		card.Health = &health
	}
	return card
}

// bondRequirementFrom picks the value served as bond_requirement: the last
// pod_health snapshot (chain truth from getPosition), else the replayed
// pod_analytics card, else nil — "no snapshot yet" is null, never 0.
func bondRequirementFrom(h *models.PodHealth, a *models.PodAnalytics) *string {
	if h != nil && h.BondRequirement != "" {
		v := h.BondRequirement
		return &v
	}
	if a != nil && a.BondRequirement != "" {
		v := a.BondRequirement
		return &v
	}
	return nil
}

// applyVenueState fills the venue/market block of a pod DTO. Every field stays
// nil when the snapshot or the market row is missing — the API never invents a
// zero for something that was not sampled.
func applyVenueState(dto *PodResponse, v *models.VenueStateLatest, m *models.MarketRegistry) {
	if v != nil {
		dto.VenueLltv = v.Lltv
		dto.VenueLltvSource = v.LltvSource
		dto.VenueHF = v.VenueHF
		dto.VenueLiquidationPrice = v.VenueLiquidationPrice
	}
	if m != nil {
		hash := m.DataHash
		dto.MarketID = &hash
		dto.MarketLltv = m.Lltv
		dto.MarketEnabled = m.Enabled
	}
}

// applyBondState fills bond_hf / bond_drawdown from the health snapshot — the
// two live in pod_health, not in the venue snapshot. Both stay nil when there
// is no snapshot at all.
func applyBondState(dto *PodResponse, h *models.PodHealth) {
	if h == nil {
		return
	}
	if h.BondHF != nil && !math.IsNaN(*h.BondHF) && !math.IsInf(*h.BondHF, 0) {
		v := strconv.FormatFloat(*h.BondHF, 'f', -1, 64)
		dto.BondHF = &v
	}
	dto.BondDrawdown = h.BondDrawdown
}

// newHealthResponse maps models.PodHealth onto HealthResponse: addresses are
// lowercased, snapshot_at becomes RFC3339, and a non-finite health factor
// (defensive: JSON cannot encode NaN/Inf) degrades to null like a nil one.
func newHealthResponse(h models.PodHealth) HealthResponse {
	var factor *float64
	if h.BondHealthFactor != nil &&
		!math.IsNaN(*h.BondHealthFactor) && !math.IsInf(*h.BondHealthFactor, 0) {
		factor = h.BondHealthFactor
	}
	reasons := h.CandidateReasons
	if reasons == nil {
		reasons = []string{}
	}
	return HealthResponse{
		Pod:         models.NormalizeAddress(h.Pod),
		BlockNumber: h.BlockNumber,
		SnapshotAt:  h.SnapshotAt.UTC().Format(time.RFC3339),

		Collateral:       h.Collateral,
		Debt:             h.Debt,
		Bond:             h.Bond,
		BondRequirement:  h.BondRequirement,
		FixedLeg:         h.FixedLeg,
		FloatingLeg:      h.FloatingLeg,
		Surplus:          h.Surplus,
		CollateralIndex:  h.CollateralIndex,
		DebtIndex:        h.DebtIndex,
		BondHealthFactor: factor,
		LiquidatableAt:   h.LiquidatableAt,
		VenueLiquidated:  h.VenueLiquidated,
		Candidate:        h.Candidate,
		CandidateReasons: reasons,
	}
}

// newEventResponse maps models.EventRow onto EventResponse: hashes become
// 0x-hex, the pod address is lowercased, nullable numerics pass through as
// string-or-null.
func newEventResponse(e models.EventRow) EventResponse {
	return EventResponse{
		BlockNumber: e.BlockNumber,
		LogIndex:    e.LogIndex,
		BlockHash:   hex0x(e.BlockHash),
		TxHash:      hex0x(e.TxHash),
		Emitter:     e.Emitter,
		Pod:         models.NormalizeAddress(e.Pod),
		Kind:        e.Kind,
		Timestamp:   e.Timestamp,

		Collateral:      e.Collateral,
		Debt:            e.Debt,
		Bond:            e.Bond,
		BondRequirement: e.BondRequirement,
		CollateralIndex: e.CollateralIndex,
		DebtIndex:       e.DebtIndex,
		FixedLeg:        e.FixedLeg,
		FloatingLeg:     e.FloatingLeg,
		Surplus:         e.Surplus,

		VenueID: e.VenueID,
		Data:    e.Data,
	}
}

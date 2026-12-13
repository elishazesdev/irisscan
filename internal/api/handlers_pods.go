package api

import (
	"net/http"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/venue"

	"github.com/gin-gonic/gin"
)

// PodsHandler serves the /v1/pods routes.
type PodsHandler struct {
	*deps
}

// HandlePods serves GET /v1/pods: a keyset-paginated page of pods ordered by
// (state_block DESC, pod DESC), optionally filtered by status.
// Query: status, limit (default 50, max 200), cursor.
func (h *PodsHandler) HandlePods(c *gin.Context) *ApiError {
	status, err := statusParam(c)
	if err != nil {
		return badRequest(err)
	}
	limit, err := limitParam(c, defaultListLimit, maxListLimit)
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

	items, hasMore, err := h.store.ListPods(c.Request.Context(), h.chainID, status, limit, hasCursor, afterBlock, afterPod)
	if err != nil {
		return toApiError(err)
	}
	ctx := c.Request.Context()
	pods := make([]string, 0, len(items))
	for _, p := range items {
		pods = append(pods, p.Pod)
	}
	// Two batched reads for the whole page: the last health snapshot (chain
	// truth for bond_requirement and bond_hf) and the venue snapshot
	// (venue_lltv / venue_hf). A failure degrades to null, never to a zero.
	healthByPod, herr := h.store.PodHealthByPods(ctx, h.chainID, pods)
	if herr != nil {
		healthByPod = nil
	}
	venueByPod, verr := h.store.VenueStateByPods(ctx, h.chainID, pods)
	if verr != nil {
		venueByPod = nil
	}

	dtos := make([]PodResponse, 0, len(items))
	for _, p := range items {
		dto := newPodResponse(p)
		if h, ok := healthByPod[models.NormalizeAddress(p.Pod)]; ok {
			hh := h
			dto.BondRequirement = bondRequirementFrom(&hh, nil)
			applyBondState(&dto, &hh)
		}
		// Recompute the guard against the SERVED bond_requirement now that it
		// is attached (pods.bond_requirement is structurally 0).
		applyExposure(&dto, time.Now().Unix())
		if v, ok := venueByPod[models.NormalizeAddress(p.Pod)]; ok {
			vv := v
			applyVenueState(&dto, &vv, nil)
		}
		dtos = append(dtos, dto)
	}
	next := ""
	if hasMore && len(items) > 0 {
		next = podCursor(items[len(items)-1])
	}
	writeJSON(c, http.StatusOK, newEnvelope(dtos, next))
	return nil
}

// HandlePod serves GET /v1/pods/:addr: the pod card — statics + dynamics +
// freshest health snapshot. 404 when the pod does not exist.
func (h *PodsHandler) HandlePod(c *gin.Context) *ApiError {
	addr, err := addrParam(c)
	if err != nil {
		return badRequest(err)
	}
	pod, health, err := h.store.GetPod(c.Request.Context(), h.chainID, addr)
	if err != nil {
		return toApiError(err)
	}
	if pod == nil {
		return notFound(msgPodNotFound)
	}
	ctx := c.Request.Context()
	card := newPodCard(*pod, health)

	// bond_requirement: last snapshot, never pods (T4). The analytics card is
	// the fallback when the health worker has not sampled this pod yet.
	analytics, aerr := h.store.PodAnalyticsByPods(ctx, h.chainID, []string{pod.Pod})
	if aerr != nil {
		analytics = nil
	}
	card.BondRequirement = bondRequirementFrom(health, analyticsPtr(analytics, pod.Pod))
	applyBondState(&card.PodResponse, health)
	// Same recompute as in the list: the guard reads the served
	// bond_requirement, not the structurally-zero pods column.
	applyExposure(&card.PodResponse, time.Now().Unix())

	// venue_lltv / venue_hf / market_*: the latest venue snapshot plus the
	// market row keyed by keccak256(position.data).
	venueByPod, verr := h.store.VenueStateByPods(ctx, h.chainID, []string{pod.Pod})
	if verr != nil {
		venueByPod = nil
	}
	var market *models.MarketRegistry
	if data := venue.DataBytes(pod.VenueData); data != nil || pod.VenueData != nil {
		if m, merr := h.store.MarketByHash(ctx, h.chainID, venue.DataHash(data)); merr == nil {
			market = m
		}
	}
	if v, ok := venueByPod[models.NormalizeAddress(pod.Pod)]; ok {
		vv := v
		applyVenueState(&card.PodResponse, &vv, market)
	} else {
		applyVenueState(&card.PodResponse, nil, market)
	}

	writeJSON(c, http.StatusOK, card)
	return nil
}

// analyticsPtr digs one pod out of the analytics map (nil when absent).
func analyticsPtr(m map[string]models.PodAnalytics, pod string) *models.PodAnalytics {
	if a, ok := m[models.NormalizeAddress(pod)]; ok {
		aa := a
		return &aa
	}
	return nil
}

// HandlePodHealth serves GET /v1/pods/:addr/health: ONLY the freshest health
// snapshot (reuses GetPod), wrapped as {"health": object|null}. 404 when the
// pod does not exist.
func (h *PodsHandler) HandlePodHealth(c *gin.Context) *ApiError {
	addr, err := addrParam(c)
	if err != nil {
		return badRequest(err)
	}
	pod, health, err := h.store.GetPod(c.Request.Context(), h.chainID, addr)
	if err != nil {
		return toApiError(err)
	}
	if pod == nil {
		return notFound(msgPodNotFound)
	}
	resp := PodHealthResponse{}
	if health != nil {
		hr := newHealthResponse(*health)
		resp.Health = &hr
	}
	writeJSON(c, http.StatusOK, resp)
	return nil
}

// HandlePodEvents serves GET /v1/pods/:addr/events: the pod's timeline in
// (block_number DESC, log_index DESC) order.
// Query: limit (default 50, max 200), cursor. An unknown pod has no events
// and gets an empty list (only the card and health routes 404).
func (h *PodsHandler) HandlePodEvents(c *gin.Context) *ApiError {
	addr, err := addrParam(c)
	if err != nil {
		return badRequest(err)
	}
	limit, err := limitParam(c, defaultListLimit, maxListLimit)
	if err != nil {
		return badRequest(err)
	}
	hasCursor := false
	var afterBlock int64
	var afterLogIndex int32
	if raw := c.Query("cursor"); raw != "" {
		afterBlock, afterLogIndex, err = decodeEventCursor(raw)
		if err != nil {
			return badRequest(err, msgInvalidCursor)
		}
		hasCursor = true
	}

	items, hasMore, err := h.store.ListPodEvents(c.Request.Context(), h.chainID, addr, limit, hasCursor, afterBlock, afterLogIndex)
	if err != nil {
		return toApiError(err)
	}
	dtos := make([]EventResponse, 0, len(items))
	for _, e := range items {
		dtos = append(dtos, newEventResponse(e))
	}
	next := ""
	if hasMore && len(items) > 0 {
		next = eventCursor(items[len(items)-1])
	}
	writeJSON(c, http.StatusOK, newEnvelope(dtos, next))
	return nil
}

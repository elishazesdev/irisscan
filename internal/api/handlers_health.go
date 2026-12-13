package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// HealthHandler serves the /v1/health and /v1/liquidations routes.
type HealthHandler struct {
	*deps
}

// HandleHealth serves GET /v1/health: the freshest snapshot per pod (the
// latestPodHealthSQL DISTINCT ON page), ordered by pod DESC.
// Query: candidate (bool, default false), limit (default 50, max 200),
// cursor.
func (h *HealthHandler) HandleHealth(c *gin.Context) *ApiError {
	candidate, err := boolParam(c, "candidate", false)
	if err != nil {
		return badRequest(err)
	}
	limit, err := limitParam(c, defaultListLimit, maxListLimit)
	if err != nil {
		return badRequest(err)
	}
	hasCursor := false
	var afterPod string
	if raw := c.Query("cursor"); raw != "" {
		afterPod, err = decodeHealthCursor(raw)
		if err != nil {
			return badRequest(err, msgInvalidCursor)
		}
		hasCursor = true
	}

	items, hasMore, err := h.store.LatestPodHealth(c.Request.Context(), h.chainID, candidate, limit, hasCursor, afterPod)
	if err != nil {
		return toApiError(err)
	}
	// The JSON body of /v1/* is a frozen byte-for-byte contract, so the
	// load-shedding counter (429 + 503, reqStats.rejected) rides in a
	// response header instead of a new field — health checks and monitoring
	// read it without any change to the body.
	c.Header(headerRejectedRequests, strconv.FormatInt(h.stats.rejected.Load(), 10))
	dtos := make([]HealthResponse, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, newHealthResponse(item))
	}
	next := ""
	if hasMore && len(items) > 0 {
		next = healthCursor(items[len(items)-1])
	}
	writeJSON(c, http.StatusOK, newEnvelope(dtos, next))
	return nil
}

// HandleHealthHistory serves GET /v1/health/:addr/history: a pod's
// snapshots newest-first within [from, to].
// Query: from, to (unix seconds, optional), limit (default 200, max 1000).
// There is no cursor parameter — windowing is via from/to — so next_cursor is
// always null; an unknown pod simply has no history (empty list).
func (h *HealthHandler) HandleHealthHistory(c *gin.Context) *ApiError {
	addr, err := addrParam(c)
	if err != nil {
		return badRequest(err)
	}
	from, err := int64Param(c, "from")
	if err != nil {
		return badRequest(err)
	}
	to, err := int64Param(c, "to")
	if err != nil {
		return badRequest(err)
	}
	limit, err := limitParam(c, defaultHistoryLimit, maxHistoryLimit)
	if err != nil {
		return badRequest(err)
	}

	items, err := h.store.PodHealthHistory(c.Request.Context(), h.chainID, addr, from, to, limit)
	if err != nil {
		return toApiError(err)
	}
	dtos := make([]HealthResponse, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, newHealthResponse(item))
	}
	writeJSON(c, http.StatusOK, newEnvelope(dtos, ""))
	return nil
}

// HandleLiquidations serves GET /v1/liquidations: a quick list of liquidation
// candidates — LatestPodHealth with candidateOnly=true.
// Query: limit (default 50, max 200), cursor (same pod keyset as /v1/health,
// so the envelope's next_cursor stays usable).
func (h *HealthHandler) HandleLiquidations(c *gin.Context) *ApiError {
	limit, err := limitParam(c, defaultListLimit, maxListLimit)
	if err != nil {
		return badRequest(err)
	}
	hasCursor := false
	var afterPod string
	if raw := c.Query("cursor"); raw != "" {
		afterPod, err = decodeHealthCursor(raw)
		if err != nil {
			return badRequest(err, msgInvalidCursor)
		}
		hasCursor = true
	}

	items, hasMore, err := h.store.LatestPodHealth(c.Request.Context(), h.chainID, true, limit, hasCursor, afterPod)
	if err != nil {
		return toApiError(err)
	}
	dtos := make([]HealthResponse, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, newHealthResponse(item))
	}
	next := ""
	if hasMore && len(items) > 0 {
		next = healthCursor(items[len(items)-1])
	}
	writeJSON(c, http.StatusOK, newEnvelope(dtos, next))
	return nil
}

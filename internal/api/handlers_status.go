package api

import (
	"net/http"
	"time"

	"github.com/elishazesdev/irisscan/internal/buildinfo"

	"github.com/gin-gonic/gin"
)

// StatusHandler serves GET /v1/status.
type StatusHandler struct {
	*deps
}

// HandleStatus serves GET /v1/status: ingestion freshness from
// models.StatusCounts (PostgreSQL only). CursorAgeSeconds is
// now - cursor_updated_at — seconds since the cursor last advanced, the real
// "is the index alive" signal. The API never queries RPC, so there is no
// chain-head lag to report (the old lag_blocks only measured log sparseness
// and produced misleading negatives).
func (h *StatusHandler) HandleStatus(c *gin.Context) *ApiError {
	counts, err := h.store.StatusCounts(c.Request.Context(), h.chainID)
	if err != nil {
		return toApiError(err)
	}
	cursorUpdatedAt := ""
	var cursorAge int64
	if !counts.CursorUpdatedAt.IsZero() {
		cursorUpdatedAt = counts.CursorUpdatedAt.UTC().Format(time.RFC3339)
		if age := int64(time.Since(counts.CursorUpdatedAt).Seconds()); age > 0 {
			cursorAge = age
		}
		// Clock skew (DB ahead of us) clamps to 0 — never report a negative age.
	}
	version, gitSHA, builtAt := buildinfo.Stamp()
	writeJSON(c, http.StatusOK, StatusResponse{
		Version:          version,
		GitSHA:           gitSHA,
		BuiltAt:          builtAt,
		CursorBlock:      counts.CursorBlock,
		CursorUpdatedAt:  cursorUpdatedAt,
		LastEventBlock:   counts.LastEventBlock,
		CursorAgeSeconds: cursorAge,
		Events:           counts.Events,
		Pods:             counts.Pods,
		ServerTime:       time.Now().Unix(),
		StartedAt:        h.startedAt.Unix(),
	})
	return nil
}

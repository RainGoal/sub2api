package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type timeoutAdmin interface {
	BaseAvailable(context.Context, int64) (int, error)
	Policy(context.Context, int64) (service.TimeoutPolicy, error)
	SavePolicy(context.Context, service.TimeoutPolicy, int64) (service.TimeoutPolicy, error)
	ProtectionEvents(context.Context, service.TimeoutFilter, string) ([]service.TimeoutProtectionEvent, int64, error)
	Cases(context.Context, service.TimeoutFilter) ([]service.TimeoutCase, int64, service.TimeoutStats, error)
	Case(context.Context, int64) (*service.TimeoutCase, error)
	Change(context.Context, int64, string, int64) error
}

type TimeoutIsolationHandler struct{ svc timeoutAdmin }

func NewTimeoutIsolationHandler(s *service.TimeoutService) *TimeoutIsolationHandler {
	return &TimeoutIsolationHandler{svc: s}
}

func timeoutID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		response.BadRequest(c, "Invalid timeout isolation ID")
		return 0, false
	}
	return id, true
}

func timeoutResult(c *gin.Context, result any, err error) {
	switch {
	case err == nil:
		response.Success(c, result)
	case errors.Is(err, service.ErrTimeoutInvalid):
		response.BadRequest(c, "Invalid timeout isolation settings or action")
	case errors.Is(err, service.ErrTimeoutNotFound):
		response.NotFound(c, "Group or timeout isolation record not found")
	case errors.Is(err, service.ErrTimeoutConflict):
		response.Error(c, http.StatusConflict, "Timeout isolation state changed. Refresh and try again.")
	default:
		response.ErrorFrom(c, err)
	}
}

func (h *TimeoutIsolationHandler) ReadPolicy(c *gin.Context) {
	id, ok := timeoutID(c)
	if !ok {
		return
	}
	p, err := h.svc.Policy(c.Request.Context(), id)
	if err != nil {
		timeoutResult(c, nil, err)
		return
	}
	result := struct {
		service.TimeoutPolicy
		BaseAvailable *int `json:"base_available"`
	}{TimeoutPolicy: p}
	if n, err := h.svc.BaseAvailable(c.Request.Context(), id); err == nil {
		result.BaseAvailable = &n
	} else if errors.Is(err, service.ErrTimeoutNotFound) {
		timeoutResult(c, nil, err)
		return
	}
	timeoutResult(c, result, nil)
}

func (h *TimeoutIsolationHandler) SavePolicy(c *gin.Context) {
	id, ok := timeoutID(c)
	if !ok {
		return
	}
	var input struct {
		service.TimeoutPolicy
		Minimum       json.RawMessage `json:"min_available"`
		ReplayMode    json.RawMessage `json:"large_request_replay_mode"`
		BaseAvailable *int            `json:"base_available"` // Read-only. Ignore on a full GET/PUT round trip.
	}
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.GroupID != id {
		response.BadRequest(c, "Invalid timeout isolation policy")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Missing admin identity")
		return
	}
	p := input.TimeoutPolicy
	if input.ReplayMode != nil && (json.Unmarshal(input.ReplayMode, &p.LargeRequestReplayMode) != nil || !p.ValidReplayMode()) {
		timeoutResult(c, nil, service.ErrTimeoutInvalid)
		return
	}
	if input.Minimum != nil && (string(input.Minimum) == "null" || json.Unmarshal(input.Minimum, &p.MinAvailable) != nil || p.MinAvailable < 0 || p.MinAvailable > 100000) {
		timeoutResult(c, nil, service.ErrTimeoutInvalid)
		return
	}
	if input.Minimum == nil || input.ReplayMode == nil {
		// Preserve settings omitted by older clients on a full PUT.
		// SavePolicy checks revision again inside its transaction.
		prev, err := h.svc.Policy(c.Request.Context(), id)
		if err != nil {
			timeoutResult(c, nil, err)
			return
		}
		if prev.Revision != p.Revision {
			timeoutResult(c, nil, service.ErrTimeoutConflict)
			return
		}
		if input.Minimum == nil {
			p.MinAvailable = prev.MinAvailable
		}
		if input.ReplayMode == nil {
			p.LargeRequestReplayMode = prev.LargeRequestReplayMode
		}
	}
	saved, err := h.svc.SavePolicy(c.Request.Context(), p, subject.UserID)
	timeoutResult(c, saved, err)
}

func timeoutFilters(c *gin.Context) (service.TimeoutFilter, bool) {
	page, size := response.ParsePagination(c)
	f := service.TimeoutFilter{Page: min(page, 1000000), PageSize: min(size, 100)}
	for key, dest := range map[string]*int64{"group_id": &f.GroupID, "account_id": &f.AccountID} {
		if v := c.Query(key); v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil || id < 1 {
				response.BadRequest(c, "Invalid isolation filter")
				return f, false
			}
			*dest = id
		}
	}
	return f, true
}

func (h *TimeoutIsolationHandler) ProtectionEvents(c *gin.Context) {
	f, ok := timeoutFilters(c)
	if !ok {
		return
	}
	reason := c.Query("reason")
	if reason != "" && reason != "min_available" && reason != "capacity_unknown" {
		response.BadRequest(c, "Invalid protection reason")
		return
	}
	items, total, err := h.svc.ProtectionEvents(c.Request.Context(), f, reason)
	timeoutResult(c, gin.H{"items": items, "total": total, "page": f.Page, "page_size": f.PageSize}, err)
}

func (h *TimeoutIsolationHandler) List(c *gin.Context) {
	f, ok := timeoutFilters(c)
	if !ok {
		return
	}
	f.Status = c.Query("status")
	switch f.Status {
	case "", "active", "paused", "manual", "released":
	default:
		response.BadRequest(c, "Invalid isolation status")
		return
	}
	rows, total, stats, err := h.svc.Cases(c.Request.Context(), f)
	timeoutResult(c, gin.H{"items": rows, "total": total, "stats": stats, "page": f.Page, "page_size": f.PageSize}, err)
}

func (h *TimeoutIsolationHandler) Detail(c *gin.Context) {
	id, ok := timeoutID(c)
	if !ok {
		return
	}
	record, err := h.svc.Case(c.Request.Context(), id)
	timeoutResult(c, record, err)
}

func (h *TimeoutIsolationHandler) Change(c *gin.Context) {
	id, ok := timeoutID(c)
	if !ok {
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Missing admin identity")
		return
	}
	err := h.svc.Change(c.Request.Context(), id, c.Param("action"), subject.UserID)
	timeoutResult(c, gin.H{"success": true}, err)
}

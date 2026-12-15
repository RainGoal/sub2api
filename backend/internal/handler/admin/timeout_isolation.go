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
	Policy(context.Context, int64) (service.TimeoutPolicy, error)
	SavePolicy(context.Context, service.TimeoutPolicy, int64) (service.TimeoutPolicy, error)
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
	timeoutResult(c, p, err)
}

func (h *TimeoutIsolationHandler) SavePolicy(c *gin.Context) {
	id, ok := timeoutID(c)
	if !ok {
		return
	}
	p := service.TimeoutPolicy{}
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.GroupID != id {
		response.BadRequest(c, "Invalid timeout isolation policy")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Missing admin identity")
		return
	}
	saved, err := h.svc.SavePolicy(c.Request.Context(), p, subject.UserID)
	timeoutResult(c, saved, err)
}

func (h *TimeoutIsolationHandler) List(c *gin.Context) {
	page, size := response.ParsePagination(c)
	f := service.TimeoutFilter{Status: c.Query("status"), Page: min(page, 1000000), PageSize: min(size, 100)}
	switch f.Status {
	case "", "active", "paused", "manual", "released":
	default:
		response.BadRequest(c, "Invalid isolation status")
		return
	}
	for key, dest := range map[string]*int64{"group_id": &f.GroupID, "account_id": &f.AccountID} {
		if v := c.Query(key); v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil || id < 1 {
				response.BadRequest(c, "Invalid isolation filter")
				return
			}
			*dest = id
		}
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

package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type IQPublicHandler struct {
	settings  func(context.Context) (service.IQTestSettings, error)
	available func(context.Context, int64) ([]service.Group, error)
	active    func(context.Context) ([]service.Group, error)
	results   func(context.Context, []service.Group, service.IQPublicFilter, string) ([]service.IQPublicSample, error)
}

func NewIQPublicHandler(tests *service.IQTestService, keys *service.APIKeyService, settings *service.SettingService, groups service.GroupRepository) *IQPublicHandler {
	return &IQPublicHandler{settings: settings.GetIQTestSettings, available: keys.GetAvailableGroups, active: groups.ListActive, results: tests.PublicIQResults}
}

// GET /api/v1/iq-tests/overview
func (h *IQPublicHandler) Overview(c *gin.Context) {
	h.read(c, service.IQPublicFilter{})
}

// GET /api/v1/iq-tests/groups/:id/history?model=...&prompt_id=...&limit=24
func (h *IQPublicHandler) History(c *gin.Context) {
	id, idErr := strconv.ParseInt(c.Param("id"), 10, 64)
	prompt, promptErr := strconv.ParseInt(c.Query("prompt_id"), 10, 64)
	model := strings.TrimSpace(c.Query("model"))
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "24"))
	if idErr != nil || promptErr != nil || id <= 0 || prompt <= 0 || len(model) == 0 || len(model) > 240 || err != nil || limit < 1 || limit > 24 {
		response.BadRequest(c, "Invalid monitoring history filter")
		return
	}
	h.read(c, service.IQPublicFilter{GroupID: id, PromptID: prompt, Model: model, Limit: limit})
}

// GET /api/v1/iq-tests/runs/:id
func (h *IQPublicHandler) Detail(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid monitoring result")
		return
	}
	h.read(c, service.IQPublicFilter{RunID: id})
}

func (h *IQPublicHandler) read(c *gin.Context, f service.IQPublicFilter) {
	c.Header("Cache-Control", "private, no-store")
	ctx := c.Request.Context()
	flags, err := h.settings(ctx)
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "Monitoring settings unavailable")
		return
	}
	if !flags.Enabled || !flags.PublicEnabled {
		response.NotFound(c, "Monitoring unavailable")
		return
	}
	subject, authed := middleware.GetAuthSubjectFromContext(c)
	var groups []service.Group
	if authed {
		groups, err = h.available(ctx, subject.UserID)
	} else {
		if flags.PublicRequireAuth {
			response.Unauthorized(c, "Authentication required")
			return
		}
		var candidates []service.Group
		candidates, err = h.active(ctx)
		for i := range candidates {
			g := &candidates[i]
			if g.IsActive() && !g.IsExclusive && g.SubscriptionType == service.SubscriptionTypeStandard {
				groups = append(groups, *g)
			}
		}
	}
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "Monitoring groups unavailable")
		return
	}
	items, err := h.results(ctx, groups, f, c.GetHeader("Accept-Language"))
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "Monitoring results unavailable")
		return
	}
	// Do not distinguish a private record from a missing one.
	if f.RunID != 0 {
		if len(items) != 1 {
			response.NotFound(c, "Monitoring result not found")
			return
		}
		response.Success(c, items[0])
		return
	}
	response.Success(c, items)
}

package admin

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// Diagnostics GET /api/v1/admin/channel-monitors/:id/diagnostics
func (h *ChannelMonitorHandler) Diagnostics(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, ok := ParseChannelMonitorID(c)
	if !ok {
		return
	}
	query, err := parseMonitorDiagnosticQuery(c, false)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	query.MonitorID = id
	out, err := h.monitorService.Diagnostics(c.Request.Context(), query)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

// UnstableAccounts GET /api/v1/admin/channel-monitors/unstable-accounts
func (h *ChannelMonitorHandler) UnstableAccounts(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	query, err := parseMonitorDiagnosticQuery(c, true)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	out, err := h.monitorService.UnstableAccounts(c.Request.Context(), query)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": out})
}

func parseMonitorDiagnosticQuery(c *gin.Context, global bool) (service.MonitorDiagnosticQuery, error) {
	now := time.Now().UTC()
	query := service.MonitorDiagnosticQuery{Until: now}
	window := c.DefaultQuery("window", "24h")
	var duration time.Duration
	switch window {
	case "1h":
		duration = time.Hour
	case "6h":
		duration = 6 * time.Hour
	case "24h":
		duration = 24 * time.Hour
	case "7d":
		if !global {
			duration = 7 * 24 * time.Hour
		}
	}
	if duration == 0 {
		return query, infraerrors.BadRequest("VALIDATION_ERROR", "invalid diagnostic window")
	}
	query.Since = now.Add(-duration)

	defaultLimit, maxLimit := 50, 200
	if global {
		defaultLimit, maxLimit = 20, 50
	}
	query.Limit = defaultLimit
	if raw := c.Query("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return query, infraerrors.BadRequest("VALIDATION_ERROR", "diagnostic limit must be a positive integer")
		}
		query.Limit = min(value, maxLimit)
	}
	if global {
		return query, nil
	}

	query.Status = c.DefaultQuery("status", "all")
	switch query.Status {
	case "all", "abnormal", service.MonitorStatusDegraded, service.MonitorStatusError:
	default:
		return query, infraerrors.BadRequest("VALIDATION_ERROR", "invalid diagnostic status")
	}
	query.Model = strings.TrimSpace(c.Query("model"))
	if utf8.RuneCountInString(query.Model) > 200 {
		return query, infraerrors.BadRequest("VALIDATION_ERROR", "diagnostic model exceeds 200 characters")
	}
	return query, nil
}

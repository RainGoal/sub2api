package admin

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GetDashboardGroupHealth returns additive SLA metrics and attribution for groups.
// GET /api/v1/admin/ops/dashboard/group-health
func (h *OpsHandler) GetDashboardGroupHealth(c *gin.Context) {
	if h.opsService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Ops service not available")
		return
	}
	if err := h.opsService.RequireMonitoringEnabled(c.Request.Context()); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	start, end, err := parseOpsTimeRange(c, "1h")
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	groupID, groupIDs, err := parseOpsGroupFilter(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	data, err := h.opsService.GetDashboardGroupHealth(c.Request.Context(), &service.OpsDashboardFilter{
		StartTime: start,
		EndTime:   end,
		Platform:  strings.TrimSpace(c.Query("platform")),
		QueryMode: parseOpsQueryMode(c),
		GroupID:   groupID,
		GroupIDs:  groupIDs,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

package routes

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func registerIQTestRoutes(router *gin.RouterGroup, h *admin.IQTestHandler) {
	if h == nil {
		return
	}
	iq := router.Group("/iq-tests", func(c *gin.Context) {
		if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Error(c, http.StatusForbidden, "IQ benchmark requires full admin access")
			c.Abort()
			return
		}
		c.Next()
	})
	iq.GET("/settings", h.GetSettings)
	iq.PUT("/settings", h.UpdateSettings)
	iq.GET("/prompts", h.ListPrompts)
	iq.POST("/prompts", h.CreatePrompt)
	iq.PUT("/prompts/:id", h.UpdatePrompt)
	iq.DELETE("/prompts/:id", h.DeletePrompt)
	iq.POST("/run/account", h.RunAccount)
	iq.POST("/run/group", h.RunGroup)
	iq.POST("/run/group-batch", h.RunGroupBatch)
	iq.GET("/batches/:batch_id", h.GetBatchRuns)
	iq.GET("/schedules", h.ListSchedules)
	iq.POST("/schedules", h.CreateSchedule)
	iq.PUT("/schedules/:id", h.UpdateSchedule)
	iq.DELETE("/schedules/:id", h.DeleteSchedule)
	iq.POST("/schedules/:id/run", h.RunScheduleNow)
	iq.GET("/overview", h.GetOverview)
	iq.GET("/quarantines", h.ListQuarantines)
	iq.PATCH("/quarantines/:id", h.ChangeQuarantine)
	iq.POST("/quarantines/:id/retest", h.RetestQuarantine)
	iq.POST("/quarantines/:id/resend", h.ResendNotification)
	iq.POST("/accounts/:id/override", h.OverrideAccount)
	iq.POST("/notifications/test", h.TestNotification)
	iq.GET("/runs", h.ListRuns)
	iq.GET("/runs/:id", h.GetRun)
	iq.POST("/runs/:id/rejudge", h.RejudgeRun)
	iq.PATCH("/runs/:id/review", h.ReviewRun)
	iq.DELETE("/runs/:id", h.DeleteRun)
}

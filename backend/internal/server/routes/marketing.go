package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func registerMarketingAdminRoutes(admin *gin.RouterGroup, h *handler.MarketingHandler) {
	if h == nil {
		return
	}
	m := admin.Group("/marketing", func(c *gin.Context) {
		if role, _ := middleware.GetUserRoleFromContext(c); role != service.RoleAdmin {
			middleware.AbortWithError(c, 403, "FORBIDDEN", "Administrator access required")
			return
		}
		c.Next()
	})
	m.GET("/campaigns", h.List)
	m.POST("/campaigns", h.Create)
	m.GET("/campaigns/:id", h.Get)
	m.PUT("/campaigns/:id", h.Update)
	m.POST("/campaigns/:id/status", h.Status)
	m.POST("/campaigns/:id/copy", h.Copy)
	m.GET("/campaigns/:id/stats", h.Stats)
	m.POST("/resolve-users", h.ResolveUsers)
	m.GET("/opt-outs", h.OptOuts)
	m.PUT("/opt-outs", h.SetOptOuts)
	m.POST("/simulate", h.Simulate)
	m.POST("/assets", h.Upload)
	m.GET("/assets/:id", h.AdminAsset)
}

func registerMarketingUserRoutes(authenticated *gin.RouterGroup, h *handler.MarketingHandler) {
	if h == nil {
		return
	}
	m := authenticated.Group("/marketing")
	m.POST("/resolve", h.Resolve)
	m.POST("/center", h.Center)
	m.POST("/claim", h.Claim)
	m.POST("/events", h.Record)
	m.GET("/assets/:id", h.UserAsset)
}

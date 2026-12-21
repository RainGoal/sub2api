package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func registerTimeoutIsolationRoutes(router *gin.RouterGroup, h *admin.TimeoutIsolationHandler) {
	if h == nil {
		return
	}
	g := router.Group("/timeout-isolation", func(c *gin.Context) {
		if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Forbidden(c, "Timeout isolation requires full admin access")
			c.Abort()
			return
		}
		c.Next()
	})
	g.GET("/groups/:id", h.ReadPolicy)
	g.PUT("/groups/:id", h.SavePolicy)
	g.GET("/protection-events", h.ProtectionEvents)
	g.GET("/cases", h.List)
	g.GET("/cases/:id", h.Detail)
	g.POST("/cases/:id/:action", h.Change)
}

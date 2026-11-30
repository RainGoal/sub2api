package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func registerClaudePoolUserRoutes(authenticated *gin.RouterGroup, h *handler.ClaudePoolHandler, limiter *middleware.PanelRateLimiter) {
	if h == nil {
		return
	}
	pool := authenticated.Group("/claude-pool")
	pool.Use(claudePoolNoStore)
	pool.GET("/pool", h.RequirePermission(domain.PermClaudePoolNodes), h.Pool)
	pool.POST("/requests/query", h.RequirePermission(domain.PermClaudePoolRequests), limiter.Heavy(), h.QueryRequests)
	pool.POST("/bans/query", h.RequirePermission(domain.PermClaudePoolBans), limiter.Heavy(), h.QueryBans)
}

func registerClaudePoolAdminRoutes(admin *gin.RouterGroup, h *handler.ClaudePoolHandler) {
	admin.GET("/permissions", func(c *gin.Context) {
		response.Success(c, domain.PermissionDefinitions())
	})
	if h == nil {
		return
	}
	pool := admin.Group("/claude-pool")
	pool.Use(claudePoolNoStore)
	pool.GET("/settings", h.GetSettings)
	pool.PUT("/settings", h.UpdateSettings)
	pool.POST("/check", h.Check)
}

func claudePoolNoStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Next()
}

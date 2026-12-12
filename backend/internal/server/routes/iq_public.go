package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func RegisterIQPublicRoutes(v1 *gin.RouterGroup, h *handler.Handlers, optionalJWT middleware.OptionalJWTAuthMiddleware, settings *service.SettingService, limiter *middleware.PanelRateLimiter) {
	if h.IQPublic == nil {
		return
	}
	iq := v1.Group("/iq-tests", limiter.PublicIP(), gin.HandlerFunc(optionalJWT), middleware.BackendModeUserGuard(settings))
	iq.GET("/overview", h.IQPublic.Overview)
	iq.GET("/groups/:id/history", h.IQPublic.History)
	iq.GET("/runs/:id", h.IQPublic.Detail)
}

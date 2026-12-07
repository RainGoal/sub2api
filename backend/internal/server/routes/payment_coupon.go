package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
)

func registerUserPaymentCouponRoutes(authenticated *gin.RouterGroup, h *handler.PaymentCouponHandler) {
	if h == nil {
		return
	}
	coupons := authenticated.Group("/payment/coupons")
	coupons.GET("/my", h.ListMyCoupons)
	coupons.GET("/unnotified", h.ListUnnotified)
	coupons.POST("/ack-notified", h.AckNotified)
}

func registerAdminPaymentCouponRoutes(adminGroup *gin.RouterGroup, h *admin.PaymentCouponHandler) {
	if h == nil {
		return
	}
	coupons := adminGroup.Group("/payment/coupons")
	coupons.GET("", h.ListTemplates)
	coupons.POST("", h.CreateTemplate)
	coupons.GET("/:id", h.GetTemplate)
	coupons.PUT("/:id", h.UpdateTemplate)
	coupons.DELETE("/:id", h.DeleteTemplate)
	coupons.POST("/:id/status", h.SetTemplateStatus)
	coupons.GET("/:id/issue/candidates", h.ListIssueCandidates)
	coupons.POST("/:id/issue/preview", h.PreviewIssue)
	coupons.POST("/:id/issue", h.Issue)
	coupons.GET("/:id/batches", h.ListBatches)
	coupons.POST("/batches/:batch_id/revoke", h.RevokeBatch)
	coupons.GET("/:id/grants", h.ListGrants)
	coupons.POST("/grants/:grant_id/revoke", h.RevokeGrant)
}

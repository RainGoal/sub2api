package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// These routes inherit user JWT, rate limiting, and the user audit middleware.
func registerUserInvoiceRoutes(authenticated *gin.RouterGroup, h *handler.PaymentInvoiceHandler) {
	if h == nil {
		return
	}
	invoices := authenticated.Group("/invoices")
	invoices.GET("/config", h.GetConfig)
	invoices.GET("/orders", h.ListOrders)
	invoices.GET("/titles", h.ListTitles)
	invoices.POST("/titles", h.CreateTitle)
	invoices.PUT("/titles/:id", h.UpdateTitle)
	invoices.DELETE("/titles/:id", h.DeleteTitle)

	applications := invoices.Group("/applications")
	applications.GET("", h.ListApplications)
	applications.POST("", h.SubmitApplication)
	applications.GET("/:id", h.GetApplication)
	applications.PUT("/:id", h.ReviseApplication)
	applications.POST("/:id/cancel", h.CancelApplication)
	applications.GET("/:id/download", h.Download)
}

// These routes inherit admin authentication, authorization, limits, and audit.
func registerAdminInvoiceRoutes(adminGroup *gin.RouterGroup, h *admin.PaymentInvoiceHandler, stepUpAuth middleware.StepUpAuthMiddleware) {
	if h == nil {
		return
	}
	invoices := adminGroup.Group("/invoices")
	invoices.GET("/config", h.GetConfig)
	invoices.PUT("/config", h.UpdateConfig)
	invoices.PUT("/config/storage", gin.HandlerFunc(stepUpAuth), h.UpdateStorageConfig)
	invoices.POST("/config/test-storage", gin.HandlerFunc(stepUpAuth), h.TestStorage)

	applications := invoices.Group("/applications")
	applications.GET("", h.ListApplications)
	applications.GET("/:id", h.GetApplication)
	applications.GET("/:id/download", h.Download)
	applications.POST("/:id/accept", h.AcceptApplication)
	applications.POST("/:id/request-revision", h.RequestRevision)
	applications.POST("/:id/issue", h.IssueApplication)
	applications.POST("/:id/file", h.UploadFile)
	applications.POST("/:id/cancel", h.CancelApplication)
	applications.POST("/:id/red-flush", h.RedFlushApplication)
}

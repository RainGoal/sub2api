package handler

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type invoiceDownloader interface {
	Download(context.Context, int64, int64) (service.InvoiceDownload, error)
}

type PaymentInvoiceHandler struct {
	invoices *service.PaymentInvoiceService
	config   *service.PaymentInvoiceConfigService
	storage  invoiceDownloader
}

func NewPaymentInvoiceHandler(invoices *service.PaymentInvoiceService, config *service.PaymentInvoiceConfigService, storage *service.PaymentInvoiceStorageService) *PaymentInvoiceHandler {
	return &PaymentInvoiceHandler{invoices: invoices, config: config, storage: storage}
}

func (h *PaymentInvoiceHandler) GetConfig(c *gin.Context) {
	if _, ok := invoiceUserID(c); !ok {
		return
	}
	response.Success(c, h.config.GetPublicConfig(c.Request.Context()))
}

func (h *PaymentInvoiceHandler) ListOrders(c *gin.Context) {
	userID, ok := invoiceUserID(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.invoices.ListOrders(c.Request.Context(), userID, service.InvoiceOrderFilter{
		InvoiceType: c.Query("invoice_type"), InvoiceStatus: c.Query("invoice_status"), OrderType: c.Query("order_type"),
	}, pagination.PaginationParams{Page: page, PageSize: pageSize})
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, pageSize)
}

func (h *PaymentInvoiceHandler) ListTitles(c *gin.Context) {
	userID, ok := invoiceUserID(c)
	if !ok {
		return
	}
	titles, err := h.invoices.ListTitles(c.Request.Context(), userID)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, titles)
}

func (h *PaymentInvoiceHandler) CreateTitle(c *gin.Context) {
	userID, ok := invoiceUserID(c)
	if !ok {
		return
	}
	var input service.InvoiceTitleInput
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "Invalid invoice title")
		return
	}
	title, err := h.invoices.CreateTitle(c.Request.Context(), userID, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Created(c, title)
}

func (h *PaymentInvoiceHandler) UpdateTitle(c *gin.Context) {
	userID, id, ok := invoiceUserResource(c)
	if !ok {
		return
	}
	var input service.InvoiceTitleInput
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "Invalid invoice title")
		return
	}
	title, err := h.invoices.UpdateTitle(c.Request.Context(), userID, id, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, title)
}

func (h *PaymentInvoiceHandler) DeleteTitle(c *gin.Context) {
	userID, id, ok := invoiceUserResource(c)
	if !ok {
		return
	}
	if response.ErrorFrom(c, h.invoices.DeleteTitle(c.Request.Context(), userID, id)) {
		return
	}
	response.Success(c, nil)
}

func (h *PaymentInvoiceHandler) ListApplications(c *gin.Context) {
	userID, ok := invoiceUserID(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.invoices.ListApplications(c.Request.Context(), userID, service.InvoiceApplicationFilter{
		Status: c.Query("status"), InvoiceType: c.Query("invoice_type"),
	}, pagination.PaginationParams{Page: page, PageSize: pageSize})
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, pageSize)
}

func (h *PaymentInvoiceHandler) GetApplication(c *gin.Context) {
	userID, id, ok := invoiceUserResource(c)
	if !ok {
		return
	}
	item, err := h.invoices.GetApplication(c.Request.Context(), userID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, item)
}

func (h *PaymentInvoiceHandler) SubmitApplication(c *gin.Context) {
	userID, ok := invoiceUserID(c)
	if !ok {
		return
	}
	var input service.InvoiceApplicationInput
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "Invalid invoice application")
		return
	}
	userEmail := c.GetString(middleware.ContextKeyAuthEmail)
	item, err := h.invoices.SubmitApplication(c.Request.Context(), userID, userEmail, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Created(c, item)
}

func (h *PaymentInvoiceHandler) ReviseApplication(c *gin.Context) {
	userID, id, ok := invoiceUserResource(c)
	if !ok {
		return
	}
	var input service.InvoiceApplicationInput
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "Invalid invoice application")
		return
	}
	item, err := h.invoices.ReviseApplication(c.Request.Context(), userID, id, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, item)
}

func (h *PaymentInvoiceHandler) CancelApplication(c *gin.Context) {
	userID, id, ok := invoiceUserResource(c)
	if !ok {
		return
	}
	item, err := h.invoices.CancelApplication(c.Request.Context(), userID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, item)
}

func (h *PaymentInvoiceHandler) Download(c *gin.Context) {
	userID, id, ok := invoiceUserResource(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	download, err := h.storage.Download(c.Request.Context(), userID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, download)
}

func invoiceUserID(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return 0, false
	}
	return subject.UserID, true
}

func invoiceUserResource(c *gin.Context) (userID, id int64, ok bool) {
	userID, ok = invoiceUserID(c)
	if !ok {
		return 0, 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid id")
		return 0, 0, false
	}
	return userID, id, true
}

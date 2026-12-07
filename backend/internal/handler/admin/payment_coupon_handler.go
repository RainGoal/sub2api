package admin

import (
	"errors"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

type PaymentCouponHandler struct {
	coupons *service.PaymentCouponService
}

func NewPaymentCouponHandler(coupons *service.PaymentCouponService) *PaymentCouponHandler {
	return &PaymentCouponHandler{coupons: coupons}
}

type adminCouponStats struct {
	IssuedCount             int64                   `json:"issued_count"`
	AvailableCount          int64                   `json:"available_count"`
	LockedCount             int64                   `json:"locked_count"`
	UsedCount               int64                   `json:"used_count"`
	RevokedCount            int64                   `json:"revoked_count"`
	TotalDiscountByCurrency service.CurrencyAmounts `json:"total_discount_by_currency"`
}

func couponStatsResponse(stats service.CouponStats) adminCouponStats {
	amounts := stats.TotalDiscountAmountByCurrency
	if amounts == nil {
		amounts = make(service.CurrencyAmounts)
	}
	return adminCouponStats{
		IssuedCount: stats.IssuedCount, AvailableCount: stats.AvailableCount, LockedCount: stats.LockedCount,
		UsedCount: stats.UsedCount, RevokedCount: stats.RevokedCount, TotalDiscountByCurrency: amounts,
	}
}

type couponTemplateResult struct {
	ID int64 `json:"id"`
	service.CouponTemplateInput
	adminCouponStats
	PlanNames               []string  `json:"plan_names"`
	CreatedBy               *int64    `json:"created_by"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
	HasOrderHistory         bool      `json:"has_order_history"`
	UnexpiredAvailableCount int64     `json:"unexpired_available_count"`
}

func couponTemplateResponse(t *service.CouponTemplate) couponTemplateResult {
	names := t.PlanNames
	if names == nil {
		names = []string{}
	}
	return couponTemplateResult{ID: t.ID, CouponTemplateInput: t.CouponTemplateInput, adminCouponStats: couponStatsResponse(t.Stats),
		PlanNames: names, CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		HasOrderHistory: t.Stats.HasOrderHistory, UnexpiredAvailableCount: t.Stats.UnexpiredAvailableCount}
}

func (h *PaymentCouponHandler) ListTemplates(c *gin.Context) {
	if _, ok := invoiceAdminID(c); !ok {
		return
	}
	page, size := couponPagination(c)
	templates, total, summary, err := h.coupons.ListTemplatesFiltered(c.Request.Context(), service.CouponTemplateFilter{
		Status: c.Query("status"), Scope: c.Query("scope"), Keyword: c.Query("keyword"),
	}, page, size)
	if response.ErrorFrom(c, err) {
		return
	}
	items := make([]couponTemplateResult, 0, len(templates))
	for i := range templates {
		items = append(items, couponTemplateResponse(&templates[i]))
	}
	response.Success(c, struct {
		response.PaginatedData
		Summary struct {
			adminCouponStats
			ActiveTemplateCount int64 `json:"active_template_count"`
		} `json:"summary"`
	}{
		PaginatedData: response.PaginatedData{Items: items, Total: total, Page: page, PageSize: size, Pages: max(1, int(math.Ceil(float64(total)/float64(size))))},
		Summary: struct {
			adminCouponStats
			ActiveTemplateCount int64 `json:"active_template_count"`
		}{couponStatsResponse(summary.CouponStats), summary.ActiveTemplateCount},
	})
}

func (h *PaymentCouponHandler) CreateTemplate(c *gin.Context) {
	adminID, ok := invoiceAdminID(c)
	if !ok {
		return
	}
	var input service.CouponTemplateInput
	if !bindCouponJSON(c, &input) {
		return
	}
	item, err := h.coupons.CreateTemplate(c.Request.Context(), adminID, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Created(c, couponTemplateResponse(item))
}

func (h *PaymentCouponHandler) GetTemplate(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	item, err := h.coupons.GetTemplate(c.Request.Context(), id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, couponTemplateResponse(item))
}

func (h *PaymentCouponHandler) UpdateTemplate(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	var input service.CouponTemplateInput
	if !bindCouponJSON(c, &input) {
		return
	}
	item, err := h.coupons.UpdateTemplate(c.Request.Context(), id, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, couponTemplateResponse(item))
}

func (h *PaymentCouponHandler) DeleteTemplate(c *gin.Context) {
	adminID, ok := invoiceAdminID(c)
	if !ok {
		return
	}
	id, ok := couponResourceID(c, "id")
	if !ok {
		return
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		response.BadRequest(c, "Invalid coupon deletion query")
		return
	}
	var input service.DeleteCouponTemplateInput
	if values, present := query["revoke_available"]; present {
		if len(values) != 1 || (values[0] != "true" && values[0] != "false") {
			response.BadRequest(c, "Invalid revoke_available")
			return
		}
		input.RevokeAvailable = values[0] == "true"
	}
	// A JSON value overrides the query default when both are provided.
	if err := c.ShouldBindJSON(&input); err != nil && !errors.Is(err, io.EOF) {
		response.BadRequest(c, "Invalid coupon request")
		return
	}
	result, err := h.coupons.DeleteTemplate(c.Request.Context(), id, adminID, input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *PaymentCouponHandler) SetTemplateStatus(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	var input struct {
		Status string `json:"status" binding:"required,oneof=active disabled"`
	}
	if !bindCouponJSON(c, &input) {
		return
	}
	item, err := h.coupons.SetTemplateStatus(c.Request.Context(), id, input.Status)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, couponTemplateResponse(item))
}

func (h *PaymentCouponHandler) ListIssueCandidates(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		response.BadRequest(c, "Invalid coupon candidate query")
		return
	}
	for _, name := range []string{"subscription_group_id", "has_recharged", "min_total_recharged", "min_balance", "registered_after", "registered_before", "active_within_days"} {
		if query.Has(name) && query.Get(name) == "" {
			response.BadRequest(c, "Invalid "+name)
			return
		}
	}
	if eligible := query.Get("eligible_only"); query.Has("eligible_only") && eligible != "true" && eligible != "false" {
		response.BadRequest(c, "Invalid eligible_only")
		return
	}
	filter := service.CouponIssueUserFilter{EligibleOnly: true}
	if err := binding.MapFormWithTag(&filter, query, "form"); err != nil {
		response.BadRequest(c, "Invalid coupon candidate filter")
		return
	}
	page, size := couponPagination(c)
	items, total, err := h.coupons.ListIssueCandidates(c.Request.Context(), id, filter, page, size)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, size)
}

func (h *PaymentCouponHandler) PreviewIssue(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	var input service.CouponIssueInput
	if !bindCouponJSON(c, &input) {
		return
	}
	result, err := h.coupons.PreviewIssueCoupons(c.Request.Context(), id, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *PaymentCouponHandler) Issue(c *gin.Context) {
	adminID, ok := invoiceAdminID(c)
	if !ok {
		return
	}
	id, ok := couponResourceID(c, "id")
	if !ok {
		return
	}
	var input service.CouponIssueInput
	if !bindCouponJSON(c, &input) {
		return
	}
	batch, result, err := h.coupons.IssueCoupons(c.Request.Context(), id, adminID, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, struct {
		service.CouponIssuePreview
		BatchID int64 `json:"batch_id"`
	}{result, batch.ID})
}

func (h *PaymentCouponHandler) ListBatches(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	page, size := couponPagination(c)
	items, total, err := h.coupons.ListIssueBatches(c.Request.Context(), id, page, size)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, size)
}

func (h *PaymentCouponHandler) RevokeBatch(c *gin.Context) {
	adminID, id, reason, ok := couponRevokeInput(c, "batch_id")
	if !ok {
		return
	}
	batch, err := h.coupons.RevokeIssueBatch(c.Request.Context(), id, adminID, reason)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, batch)
}

func (h *PaymentCouponHandler) ListGrants(c *gin.Context) {
	id, ok := couponAdminResource(c, "id")
	if !ok {
		return
	}
	userID, ok := couponQueryID(c, "user_id")
	if !ok {
		return
	}
	batchID, ok := couponQueryID(c, "batch_id")
	if !ok {
		return
	}
	page, size := couponPagination(c)
	grants, total, err := h.coupons.ListTemplateGrants(c.Request.Context(), id, service.CouponGrantFilter{
		Status: strings.TrimSpace(c.Query("status")), UserID: userID, BatchID: batchID,
		UserEmail: c.Query("user_email"), Keyword: c.Query("keyword"),
	}, page, size)
	if response.ErrorFrom(c, err) {
		return
	}
	type item struct {
		service.UserCoupon
		DiscountAmount float64 `json:"discount_amount"`
	}
	items := make([]item, 0, len(grants))
	for _, grant := range grants {
		items = append(items, item{grant, grant.UsedDiscountAmount})
	}
	response.Paginated(c, items, total, page, size)
}

func (h *PaymentCouponHandler) RevokeGrant(c *gin.Context) {
	adminID, id, reason, ok := couponRevokeInput(c, "grant_id")
	if !ok {
		return
	}
	if response.ErrorFrom(c, h.coupons.RevokeUserCoupon(c.Request.Context(), id, adminID, reason)) {
		return
	}
	response.Success(c, gin.H{"id": id, "status": service.CouponStatusRevoked})
}

func couponPagination(c *gin.Context) (int, int) {
	page, size := response.ParsePagination(c)
	return page, min(size, 100)
}

func bindCouponJSON(c *gin.Context, input any) bool {
	if err := c.ShouldBindJSON(input); err != nil {
		response.BadRequest(c, "Invalid coupon request")
		return false
	}
	return true
}

func couponAdminResource(c *gin.Context, param string) (int64, bool) {
	if _, ok := invoiceAdminID(c); !ok {
		return 0, false
	}
	return couponResourceID(c, param)
}

func couponResourceID(c *gin.Context, param string) (int64, bool) {
	id, ok := parseIDParam(c, param)
	if ok && id <= 0 {
		response.BadRequest(c, "Invalid "+param)
		return 0, false
	}
	return id, ok
}

func couponQueryID(c *gin.Context, param string) (int64, bool) {
	raw := c.Query(param)
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid "+param)
		return 0, false
	}
	return id, true
}

func couponRevokeInput(c *gin.Context, param string) (adminID, id int64, reason string, ok bool) {
	adminID, ok = invoiceAdminID(c)
	if !ok {
		return
	}
	id, ok = couponResourceID(c, param)
	if !ok {
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	ok = bindCouponJSON(c, &input)
	return adminID, id, input.Reason, ok
}

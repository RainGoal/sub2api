package handler

import (
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type PaymentCouponHandler struct {
	coupons *service.PaymentCouponService
}

func NewPaymentCouponHandler(coupons *service.PaymentCouponService) *PaymentCouponHandler {
	return &PaymentCouponHandler{coupons: coupons}
}

type userCouponResult struct {
	service.UserCheckoutCoupon
	Status             string     `json:"status"`
	NotifiedAt         *time.Time `json:"notified_at"`
	UsedOrderID        *int64     `json:"used_order_id,omitempty"`
	UsedOutTradeNo     string     `json:"used_out_trade_no,omitempty"`
	UsedCurrency       string     `json:"used_currency,omitempty"`
	UsedDiscountAmount float64    `json:"used_discount_amount"`
	UsedAt             *time.Time `json:"used_at,omitempty"`
}

func (h *PaymentCouponHandler) ListMyCoupons(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	pageSize = min(pageSize, 100)
	items, total, err := h.coupons.ListUserCoupons(c.Request.Context(), subject.UserID, strings.TrimSpace(c.Query("status")), page, pageSize)
	if response.ErrorFrom(c, err) {
		return
	}
	results := make([]userCouponResult, 0, len(items))
	for _, item := range items {
		results = append(results, userCouponResult{
			UserCheckoutCoupon: item.CheckoutCoupon(), Status: item.Status, NotifiedAt: item.NotifiedAt,
			UsedOrderID: item.UsedOrderID, UsedOutTradeNo: item.UsedOutTradeNo,
			UsedCurrency: item.UsedCurrency, UsedDiscountAmount: item.UsedDiscountAmount, UsedAt: item.UsedAt,
		})
	}
	response.Paginated(c, results, total, page, pageSize)
}

func (h *PaymentCouponHandler) ListUnnotified(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	items, err := h.coupons.ListUnnotifiedCoupons(c.Request.Context(), subject.UserID)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, checkoutCouponsForResponse(items))
}

func checkoutCouponsForResponse(items []service.UserCoupon) []service.UserCheckoutCoupon {
	results := make([]service.UserCheckoutCoupon, 0, len(items))
	for _, item := range items {
		results = append(results, item.CheckoutCoupon())
	}
	return results
}

func (h *PaymentCouponHandler) AckNotified(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var input struct {
		CouponIDs []int64 `json:"coupon_ids" binding:"required,min=1,max=100,dive,gt=0"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "coupon_ids must contain between 1 and 100 positive integers")
		return
	}
	count, err := h.coupons.AckNotifiedCouponsCount(c.Request.Context(), subject.UserID, input.CouponIDs)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"acknowledged": count})
}

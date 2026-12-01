package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type invoiceDownloadCapture struct {
	userID int64
	id     int64
	called bool
	err    error
}

func (s *invoiceDownloadCapture) Download(_ context.Context, userID, id int64) (service.InvoiceDownload, error) {
	s.userID, s.id, s.called = userID, id, true
	return service.InvoiceDownload{}, s.err
}

func TestInvoiceDownloadPassesAuthenticatedOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, role, id string
		wantStatus     int
		wantUserID     int64
	}{
		{"anonymous", "", "91", http.StatusUnauthorized, 0},
		{"invalid id", service.RoleUser, "0", http.StatusBadRequest, 0},
		{"owner", service.RoleUser, "91", http.StatusOK, 42},
		{"admin in user endpoint", service.RoleAdmin, "91", http.StatusOK, 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage := &invoiceDownloadCapture{}
			h := &PaymentInvoiceHandler{storage: storage}
			router := gin.New()
			router.GET("/applications/:id/download", func(c *gin.Context) {
				if tc.role != "" {
					c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
					c.Set(string(middleware.ContextKeyUserRole), tc.role)
				}
			}, h.Download)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/applications/"+tc.id+"/download?user_id=77", nil))
			require.Equal(t, tc.wantStatus, rec.Code)
			require.Equal(t, tc.wantStatus == http.StatusOK, storage.called)
			if storage.called {
				require.Equal(t, tc.wantUserID, storage.userID)
				require.Equal(t, int64(91), storage.id)
				require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			}
		})
	}
}

type invoiceConfigRepository struct {
	service.SettingRepository
}

func (invoiceConfigRepository) GetValue(context.Context, string) (string, error) {
	return `{"enabled":true,"normal_enabled":true,"normal_tax_tiers":[{"min_amount":10,"tax_rate_percent":6}],"max_orders_per_application":25,"notice_markdown":"Test notice","channel_instance_ids":["12"],"storage_source":"custom","access_key_id":"private-id","secret_access_key":"private-secret"}`, nil
}

func TestInvoicePublicConfigExposesOnlyUserSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &PaymentInvoiceHandler{config: service.NewPaymentInvoiceConfigService(invoiceConfigRepository{}, nil, nil)}
	router := gin.New()
	router.GET("/config", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
	}, h.GetConfig)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"enabled":true,"normal_enabled":true,"special_enabled":false,"max_orders_per_application":25,"notice_markdown":"Test notice"}}`, rec.Body.String())
}

func TestInvoiceDownloadPreservesExpiredError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storage := &invoiceDownloadCapture{
		err: infraerrors.New(http.StatusGone, "INVOICE_FILE_EXPIRED", "Invoice file expired"),
	}
	h := &PaymentInvoiceHandler{storage: storage}
	router := gin.New()
	router.GET("/applications/:id/download", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
	}, h.Download)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/applications/91/download", nil))
	require.Equal(t, http.StatusGone, rec.Code)
	require.Contains(t, rec.Body.String(), `"reason":"INVOICE_FILE_EXPIRED"`)
}

type invoiceSubmitRepository struct {
	service.PaymentInvoiceRepository
	orderIDs []int64
	app      service.InvoiceApplication
}

func (r *invoiceSubmitRepository) CreateApplication(_ context.Context, app *service.InvoiceApplication, orderIDs []int64) error {
	r.orderIDs = orderIDs
	r.app = *app
	app.ID = 91
	app.InvoiceType = service.InvoiceTypeNormal
	app.Status = service.InvoiceStatusPending
	app.OrderCount = len(orderIDs)
	return nil
}

func TestInvoiceSubmitBindsFlatTitleAndUsesJWTIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &invoiceSubmitRepository{}
	h := &PaymentInvoiceHandler{invoices: service.NewPaymentInvoiceService(repo, nil, nil)}
	router := gin.New()
	router.POST("/applications", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		c.Set(middleware.ContextKeyAuthEmail, "account@example.com")
	}, h.SubmitApplication)
	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"order_ids":[5,4],"title_type":"personal","title_name":" Example ","receiver_email":"invoices@example.com","user_id":77,"user_email":"override@example.com"}`)
	req := httptest.NewRequest(http.MethodPost, "/applications", body)
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, []int64{4, 5}, repo.orderIDs)
	require.Equal(t, int64(42), repo.app.UserID)
	require.Equal(t, "account@example.com", repo.app.UserEmail)
	require.Equal(t, "Example", repo.app.TitleName)
	require.Equal(t, "invoices@example.com", repo.app.ReceiverEmail)
	require.Contains(t, rec.Body.String(), `"order_count":2`)
	require.Contains(t, rec.Body.String(), `"status":"pending"`)
}

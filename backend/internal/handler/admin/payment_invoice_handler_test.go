package admin

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type invoiceStorageCapture struct {
	id             int64
	name           string
	content        string
	testCalled     bool
	testConfig     *service.PaymentInvoiceConfig
	downloadUserID int64
}

func (s *invoiceStorageCapture) Upload(_ context.Context, id int64, name string, source io.Reader) (service.InvoiceFile, error) {
	s.id, s.name = id, name
	content, err := io.ReadAll(source)
	s.content = string(content)
	return service.InvoiceFile{}, err
}

func (s *invoiceStorageCapture) TestStorage(_ context.Context, config *service.PaymentInvoiceConfig) error {
	s.testCalled, s.testConfig = true, config
	return nil
}

func (s *invoiceStorageCapture) Download(_ context.Context, userID, id int64) (service.InvoiceDownload, error) {
	s.downloadUserID, s.id = userID, id
	return service.InvoiceDownload{URL: "https://example.com/signed-invoice"}, nil
}

func TestInvoiceAdminDownloadUsesPrivilegedStorageLookup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storage := &invoiceStorageCapture{}
	h := &PaymentInvoiceHandler{storage: storage}
	router := gin.New()
	router.GET("/applications/:id/download", invoiceTestAdmin, h.Download)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/applications/5/download", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, int64(5), storage.id)
	require.Zero(t, storage.downloadUserID)
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.Contains(t, rec.Body.String(), "https://example.com/signed-invoice")
}

func TestInvoiceConfigWritesOnlyAcceptTheirOwnFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &PaymentInvoiceHandler{}
	router := gin.New()
	router.PUT("/config", invoiceTestAdmin, h.UpdateConfig)
	router.PUT("/config/storage", invoiceTestAdmin, h.UpdateStorageConfig)
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/config", `{"enabled":false,"storage_source":"custom"}`},
		{"/config", `{"file_retention_days":0}`},
		{"/config/storage", `{"storage_source":"custom","enabled":true}`},
		{"/config", `{} {}`},
		{"/config/storage", `null`},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, tc.path, strings.NewReader(tc.body))
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code, tc.body)
	}
}

func TestInvoiceUploadReadsSingleFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, field string
		extraPart   bool
		wantStatus  int
	}{
		{"single file", "file", false, http.StatusOK},
		{"wrong field", "invoice", false, http.StatusBadRequest},
		{"extra part", "file", true, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage := &invoiceStorageCapture{}
			h := &PaymentInvoiceHandler{storage: storage}
			router := gin.New()
			router.POST("/applications/:id/file", invoiceTestAdmin, h.UploadFile)
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			file, err := writer.CreateFormFile(tc.field, "invoice.pdf")
			require.NoError(t, err)
			_, err = io.WriteString(file, "%PDF- sample")
			require.NoError(t, err)
			if tc.extraPart {
				require.NoError(t, writer.WriteField("extra", "ignored"))
			}
			require.NoError(t, writer.Close())
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/applications/35/file", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			router.ServeHTTP(rec, req)
			require.Equal(t, tc.wantStatus, rec.Code, rec.Body.String())
			if tc.wantStatus == http.StatusOK {
				require.Equal(t, int64(35), storage.id)
				require.Equal(t, "invoice.pdf", storage.name)
				require.Equal(t, "%PDF- sample", storage.content)
			} else {
				require.Contains(t, rec.Body.String(), `"reason":"INVOICE_INVALID_FILE"`)
			}
		})
	}
}

func TestInvoiceStorageConnectionAcceptsSavedOrCandidateConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, body string
		wantStatus int
		candidate  bool
	}{
		{"saved", "", http.StatusOK, false},
		{"candidate", `{"storage_source":"custom","file_retention_days":0,"exclusive_channels":false}`, http.StatusOK, true},
		{"invalid candidate", "{", http.StatusBadRequest, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage := &invoiceStorageCapture{}
			h := &PaymentInvoiceHandler{storage: storage}
			router := gin.New()
			router.POST("/config/test-storage", invoiceTestAdmin, h.TestStorage)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/config/test-storage", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rec, req)
			require.Equal(t, tc.wantStatus, rec.Code, rec.Body.String())
			require.Equal(t, tc.wantStatus == http.StatusOK, storage.testCalled)
			if tc.candidate {
				require.NotNil(t, storage.testConfig)
				require.Equal(t, "custom", storage.testConfig.StorageSource)
				require.Zero(t, storage.testConfig.FileRetentionDays)
				require.False(t, storage.testConfig.ExclusiveChannels)
			} else {
				require.Nil(t, storage.testConfig)
			}
		})
	}
}

func invoiceTestAdmin(c *gin.Context) {
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 17})
	c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
}

type invoiceListRepository struct {
	service.PaymentInvoiceRepository
	userID     int64
	listFilter service.InvoiceApplicationFilter
	statFilter service.InvoiceApplicationFilter
	page       pagination.PaginationParams
}

func (r *invoiceListRepository) ListApplications(_ context.Context, userID int64, filter service.InvoiceApplicationFilter, page pagination.PaginationParams) ([]service.InvoiceApplication, int64, error) {
	r.userID, r.listFilter, r.page = userID, filter, page
	return []service.InvoiceApplication{{ID: 81, Status: service.InvoiceStatusIssued}}, 8, nil
}

func (r *invoiceListRepository) CountApplicationsByStatus(_ context.Context, filter service.InvoiceApplicationFilter) (map[string]int64, error) {
	r.statFilter = filter
	return map[string]int64{service.InvoiceStatusIssued: 8, service.InvoiceStatusPending: 2}, nil
}

func TestInvoiceAdminListPaginatesAndCountsAllMatchingStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &invoiceListRepository{}
	h := &PaymentInvoiceHandler{invoices: service.NewPaymentInvoiceService(repo, nil, nil)}
	router := gin.New()
	router.GET("/applications", invoiceTestAdmin, h.ListApplications)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/applications?page=2&page_size=5&status=issued&invoice_type=special&user_email=owner%40example.com&application_no=INV&title_keyword=Example", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Zero(t, repo.userID)
	require.Equal(t, pagination.PaginationParams{Page: 2, PageSize: 5}, repo.page)
	require.Equal(t, service.InvoiceApplicationFilter{
		Status: "issued", InvoiceType: "special", UserEmail: "owner@example.com", ApplicationNo: "INV", TitleName: "Example",
	}, repo.listFilter)
	facets := repo.listFilter
	facets.Status = ""
	require.Equal(t, facets, repo.statFilter)
	require.Contains(t, rec.Body.String(), `"items":[{"id":81,`)
	require.Contains(t, rec.Body.String(), `"total":8,"page":2,"page_size":5,"pages":2`)
	require.Contains(t, rec.Body.String(), `"status_counts":{"issued":8,"pending":2}`)
}

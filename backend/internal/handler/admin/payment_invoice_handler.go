package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type invoiceStorage interface {
	Upload(context.Context, int64, string, io.Reader) (service.InvoiceFile, error)
	Download(context.Context, int64, int64) (service.InvoiceDownload, error)
	TestStorage(context.Context, *service.PaymentInvoiceConfig) error
}

type PaymentInvoiceHandler struct {
	invoices *service.PaymentInvoiceService
	config   *service.PaymentInvoiceConfigService
	storage  invoiceStorage
}

func NewPaymentInvoiceHandler(invoices *service.PaymentInvoiceService, config *service.PaymentInvoiceConfigService, storage *service.PaymentInvoiceStorageService) *PaymentInvoiceHandler {
	return &PaymentInvoiceHandler{invoices: invoices, config: config, storage: storage}
}

func (h *PaymentInvoiceHandler) GetConfig(c *gin.Context) {
	if _, ok := invoiceAdminID(c); !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	config, err := h.config.GetAdminConfig(ctx)
	if response.ErrorFrom(c, err) {
		return
	}
	channels, err := h.config.ListEligibleChannels(ctx)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, struct {
		service.PaymentInvoiceConfig
		EligibleChannels []service.InvoiceEligibleChannel `json:"eligible_channels"`
	}{config, channels})
}

type invoiceBusinessConfigInput struct {
	Enabled                 bool                     `json:"enabled"`
	NormalEnabled           bool                     `json:"normal_enabled"`
	NormalTaxTiers          []service.InvoiceTaxTier `json:"normal_tax_tiers"`
	SpecialEnabled          bool                     `json:"special_enabled"`
	SpecialTaxTiers         []service.InvoiceTaxTier `json:"special_tax_tiers"`
	BonusKeepPercent        float64                  `json:"bonus_keep_percent"`
	ChannelInstanceIDs      []string                 `json:"channel_instance_ids"`
	ExclusiveChannels       bool                     `json:"exclusive_channels"`
	MaxOrdersPerApplication int                      `json:"max_orders_per_application"`
	NoticeMarkdown          string                   `json:"notice_markdown"`
}

func (h *PaymentInvoiceHandler) UpdateConfig(c *gin.Context) {
	if _, ok := invoiceAdminID(c); !ok {
		return
	}
	config := service.DefaultPaymentInvoiceConfig()
	input := &invoiceBusinessConfigInput{
		NormalTaxTiers: config.NormalTaxTiers, SpecialTaxTiers: config.SpecialTaxTiers,
		ChannelInstanceIDs: config.ChannelInstanceIDs, ExclusiveChannels: config.ExclusiveChannels,
		MaxOrdersPerApplication: config.MaxOrdersPerApplication,
	}
	if decodeInvoiceConfig(c, &input) != nil || input == nil {
		response.BadRequest(c, "Invalid invoice configuration")
		return
	}
	result, err := h.config.UpdateBusinessConfig(c.Request.Context(), service.PaymentInvoiceConfig{
		Enabled: input.Enabled, NormalEnabled: input.NormalEnabled, NormalTaxTiers: input.NormalTaxTiers,
		SpecialEnabled: input.SpecialEnabled, SpecialTaxTiers: input.SpecialTaxTiers,
		BonusKeepPercent: input.BonusKeepPercent, ChannelInstanceIDs: input.ChannelInstanceIDs,
		ExclusiveChannels: input.ExclusiveChannels, MaxOrdersPerApplication: input.MaxOrdersPerApplication,
		NoticeMarkdown: input.NoticeMarkdown,
	})
	if response.ErrorFrom(c, err) {
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, result)
}

type invoiceStorageConfigInput struct {
	StorageSource     string `json:"storage_source"`
	StorageBucket     string `json:"storage_bucket"`
	StoragePrefix     string `json:"storage_prefix"`
	StorageEndpoint   string `json:"storage_endpoint"`
	Region            string `json:"region"`
	AccessKeyID       string `json:"access_key_id"`
	SecretAccessKey   string `json:"secret_access_key"`
	ForcePathStyle    bool   `json:"force_path_style"`
	FileRetentionDays int    `json:"file_retention_days"`
}

func (h *PaymentInvoiceHandler) UpdateStorageConfig(c *gin.Context) {
	if _, ok := invoiceAdminID(c); !ok {
		return
	}
	defaults := service.DefaultPaymentInvoiceConfig()
	input := &invoiceStorageConfigInput{
		StorageSource: defaults.StorageSource, StoragePrefix: defaults.StoragePrefix,
		FileRetentionDays: defaults.FileRetentionDays,
	}
	if decodeInvoiceConfig(c, &input) != nil || input == nil {
		response.BadRequest(c, "Invalid invoice storage configuration")
		return
	}
	result, err := h.config.UpdateStorageConfig(c.Request.Context(), service.PaymentInvoiceConfig{
		StorageSource: input.StorageSource, StorageBucket: input.StorageBucket, StoragePrefix: input.StoragePrefix,
		StorageEndpoint: input.StorageEndpoint, Region: input.Region, AccessKeyID: input.AccessKeyID,
		SecretAccessKey: input.SecretAccessKey, ForcePathStyle: input.ForcePathStyle,
		FileRetentionDays: input.FileRetentionDays,
	})
	if response.ErrorFrom(c, err) {
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, result)
}

func decodeInvoiceConfig(c *gin.Context, input any) error {
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("expected a single JSON object")
	}
	return nil
}

func (h *PaymentInvoiceHandler) TestStorage(c *gin.Context) {
	if _, ok := invoiceAdminID(c); !ok {
		return
	}
	config := service.DefaultPaymentInvoiceConfig()
	candidate := &config
	if err := c.ShouldBindJSON(candidate); errors.Is(err, io.EOF) {
		candidate = nil
	} else if err != nil {
		response.BadRequest(c, "Invalid invoice storage configuration")
		return
	}
	if response.ErrorFrom(c, h.storage.TestStorage(c.Request.Context(), candidate)) {
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *PaymentInvoiceHandler) ListApplications(c *gin.Context) {
	if _, ok := invoiceAdminID(c); !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	page, pageSize := response.ParsePagination(c)
	filter := service.InvoiceApplicationFilter{
		Status: c.Query("status"), InvoiceType: c.Query("invoice_type"),
		UserEmail: c.Query("user_email"), ApplicationNo: c.Query("application_no"), TitleName: c.Query("title_keyword"),
	}
	ctx := c.Request.Context()
	items, total, err := h.invoices.ListApplications(ctx, 0, filter, pagination.PaginationParams{Page: page, PageSize: pageSize})
	if response.ErrorFrom(c, err) {
		return
	}
	filter.Status = ""
	counts, err := h.invoices.CountApplicationsByStatus(ctx, filter)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, struct {
		response.PaginatedData
		StatusCounts map[string]int64 `json:"status_counts"`
	}{
		PaginatedData: response.PaginatedData{
			Items: items, Total: total, Page: page, PageSize: pageSize,
			Pages: max(1, int(math.Ceil(float64(total)/float64(pageSize)))),
		},
		StatusCounts: counts,
	})
}

func (h *PaymentInvoiceHandler) GetApplication(c *gin.Context) {
	_, id, ok := invoiceAdminResource(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	item, err := h.invoices.GetApplication(c.Request.Context(), 0, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, item)
}

func (h *PaymentInvoiceHandler) Download(c *gin.Context) {
	_, id, ok := invoiceAdminResource(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	download, err := h.storage.Download(c.Request.Context(), 0, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, download)
}

func (h *PaymentInvoiceHandler) AcceptApplication(c *gin.Context) {
	adminID, id, ok := invoiceAdminResource(c)
	if !ok {
		return
	}
	item, err := h.invoices.AcceptApplication(c.Request.Context(), adminID, id)
	invoiceActionResponse(c, item, err)
}

func (h *PaymentInvoiceHandler) RequestRevision(c *gin.Context) {
	adminID, id, reason, ok := invoiceAdminReason(c, false)
	if !ok {
		return
	}
	item, err := h.invoices.RequestApplicationRevision(c.Request.Context(), adminID, id, reason)
	invoiceActionResponse(c, item, err)
}

func (h *PaymentInvoiceHandler) IssueApplication(c *gin.Context) {
	adminID, id, ok := invoiceAdminResource(c)
	if !ok {
		return
	}
	var input service.InvoiceIssueInput
	if err := c.ShouldBindJSON(&input); err != nil && !errors.Is(err, io.EOF) {
		response.BadRequest(c, "Invalid invoice issuance data")
		return
	}
	item, err := h.invoices.IssueApplication(c.Request.Context(), adminID, id, input)
	invoiceActionResponse(c, item, err)
}

func (h *PaymentInvoiceHandler) CancelApplication(c *gin.Context) {
	adminID, id, reason, ok := invoiceAdminReason(c, true)
	if !ok {
		return
	}
	item, err := h.invoices.AdminCancelApplication(c.Request.Context(), adminID, id, reason)
	invoiceActionResponse(c, item, err)
}

func (h *PaymentInvoiceHandler) RedFlushApplication(c *gin.Context) {
	adminID, id, reason, ok := invoiceAdminReason(c, false)
	if !ok {
		return
	}
	item, err := h.invoices.RedFlushApplication(c.Request.Context(), adminID, id, reason)
	invoiceActionResponse(c, item, err)
}

func (h *PaymentInvoiceHandler) UploadFile(c *gin.Context) {
	_, id, ok := invoiceAdminResource(c)
	if !ok {
		return
	}
	// The service enforces the 20 MiB file limit. Allow one extra MiB for multipart framing.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxInvoiceFileBytes+(1<<20))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		writeInvoiceUploadError(c, err)
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		writeInvoiceUploadError(c, err)
		return
	}
	source := &invoiceUploadReader{part: part, reader: reader}
	file, err := h.storage.Upload(c.Request.Context(), id, part.FileName(), source)
	if source.err != nil {
		writeInvoiceUploadError(c, source.err)
		return
	}
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, file)
}

var errInvalidInvoiceUpload = errors.New("send one file as multipart/form-data")

// At the end of the file, reject a second part before the storage service can
// finish the upload. MultipartReader does not create temporary files.
type invoiceUploadReader struct {
	part   *multipart.Part
	reader *multipart.Reader
	err    error
	done   bool
}

func (r *invoiceUploadReader) Read(buf []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	n, err := r.part.Read(buf)
	if err == io.EOF {
		r.done = true
		_, err = r.reader.NextPart()
		if err == nil {
			err = errInvalidInvoiceUpload
		}
	}
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

func writeInvoiceUploadError(c *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		response.ErrorWithDetails(c, http.StatusRequestEntityTooLarge, "The invoice file exceeds the upload size limit", "INVOICE_FILE_TOO_LARGE", nil)
		return
	}
	response.ErrorWithDetails(c, http.StatusBadRequest, "Send one file as multipart/form-data", "INVOICE_INVALID_FILE", nil)
}

func invoiceActionResponse(c *gin.Context, item *service.InvoiceApplication, err error) {
	if !response.ErrorFrom(c, err) {
		response.Success(c, item)
	}
}

func invoiceAdminReason(c *gin.Context, allowEmptyBody bool) (adminID, id int64, reason string, ok bool) {
	adminID, id, ok = invoiceAdminResource(c)
	if !ok {
		return 0, 0, "", false
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&input); err != nil && (!allowEmptyBody || !errors.Is(err, io.EOF)) {
		response.BadRequest(c, "Invalid invoice action reason")
		return 0, 0, "", false
	}
	return adminID, id, input.Reason, true
}

func invoiceAdminResource(c *gin.Context) (adminID, id int64, ok bool) {
	adminID, ok = invoiceAdminID(c)
	if !ok {
		return 0, 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid id")
		return 0, 0, false
	}
	return adminID, id, true
}

func invoiceAdminID(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return 0, false
	}
	if role, _ := middleware.GetUserRoleFromContext(c); role != service.RoleAdmin {
		response.Forbidden(c, "Administrator access required")
		return 0, false
	}
	return subject.UserID, true
}

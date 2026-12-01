package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	MaxInvoiceFileBytes = 20 * 1024 * 1024
	invoiceDownloadTTL  = 10 * time.Minute
)

type InvoiceFile struct {
	ObjectKey   string             `json:"-"`
	Storage     InvoiceFileStorage `json:"-"`
	Name        string             `json:"file_name,omitempty"`
	ContentType string             `json:"file_content_type,omitempty"`
	Size        int64              `json:"file_size,omitempty"`
	UploadedAt  time.Time          `json:"file_uploaded_at,omitzero"`
	ExpiresAt   *time.Time         `json:"file_expires_at,omitempty"`
}

// InvoiceFileStorage records the effective S3 location and signing settings.
// Credentials stay in their source settings and can be rotated independently.
type InvoiceFileStorage struct {
	Source         string
	Bucket         string
	Endpoint       string
	Region         string
	ForcePathStyle bool
}

type InvoiceDownload struct {
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type InvoiceObjectStore interface {
	Upload(ctx context.Context, key string, body io.Reader, size int64, contentType string) error
	PresignDownload(ctx context.Context, key, filename string, ttl time.Duration) (string, error)
	HeadBucket(ctx context.Context) error
}

type InvoiceObjectStoreFactory func(context.Context, *BackupS3Config) (InvoiceObjectStore, error)

type invoiceFileApplications interface {
	GetApplication(ctx context.Context, userID, id int64) (*InvoiceApplication, error)
	SaveApplicationFile(ctx context.Context, id int64, file InvoiceFile) error
}

type PaymentInvoiceStorageService struct {
	config       *PaymentInvoiceConfigService
	backup       *BackupService
	image        *ImageStorageSettingService
	applications invoiceFileApplications
	factory      InvoiceObjectStoreFactory
	now          func() time.Time
}

func NewPaymentInvoiceStorageService(config *PaymentInvoiceConfigService, backup *BackupService, image *ImageStorageSettingService, applications *PaymentInvoiceService, factory InvoiceObjectStoreFactory) *PaymentInvoiceStorageService {
	return &PaymentInvoiceStorageService{
		config: config, backup: backup, image: image, applications: applications, factory: factory, now: time.Now,
	}
}

func (s *PaymentInvoiceStorageService) TestStorage(ctx context.Context, candidate *PaymentInvoiceConfig) error {
	var cfg PaymentInvoiceConfig
	var err error
	if candidate == nil {
		cfg, err = s.config.GetConfig(ctx)
	} else {
		cfg, err = s.config.ResolveStorageConfig(ctx, *candidate)
	}
	if err != nil {
		return err
	}
	target, err := s.resolveStorage(ctx, cfg)
	if err != nil {
		return err
	}
	store, err := s.objectStore(ctx, target)
	if err != nil {
		return err
	}
	if err := store.HeadBucket(ctx); err != nil {
		return invoiceStorageFailure(ctx, "test connection", err)
	}
	return nil
}

func (s *PaymentInvoiceStorageService) Upload(ctx context.Context, id int64, name string, source io.Reader) (InvoiceFile, error) {
	app, err := s.applications.GetApplication(ctx, 0, id)
	if err != nil {
		return InvoiceFile{}, err
	}
	switch app.Status {
	case InvoiceStatusPending, InvoiceStatusProcessing, InvoiceStatusIssued:
	default:
		return InvoiceFile{}, infraerrors.Conflict("INVOICE_INVALID_STATUS", "invoice file cannot be uploaded in this status")
	}
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	data, extension, contentType, err := readInvoiceFile(name, source)
	if err != nil {
		return InvoiceFile{}, err
	}
	cfg, err := s.config.GetConfig(ctx)
	if err != nil {
		return InvoiceFile{}, err
	}
	target, err := s.resolveStorage(ctx, cfg)
	if err != nil {
		return InvoiceFile{}, err
	}
	store, err := s.objectStore(ctx, target)
	if err != nil {
		return InvoiceFile{}, err
	}
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return InvoiceFile{}, fmt.Errorf("generate invoice object key: %w", err)
	}
	key := path.Join(cfg.StoragePrefix, s.now().UTC().Format("2006/01"), app.ApplicationNo+"_"+hex.EncodeToString(random)+extension)
	if err := store.Upload(ctx, key, bytes.NewReader(data), int64(len(data)), contentType); err != nil {
		return InvoiceFile{}, invoiceStorageFailure(ctx, "upload", err)
	}
	now := s.now().UTC()
	file := InvoiceFile{
		ObjectKey: key, Name: name, ContentType: contentType, Size: int64(len(data)), UploadedAt: now,
		Storage: InvoiceFileStorage{
			Source: cfg.StorageSource, Bucket: target.Bucket, Endpoint: target.Endpoint,
			Region: target.Region, ForcePathStyle: target.ForcePathStyle,
		},
	}
	if cfg.FileRetentionDays > 0 {
		expiresAt := now.AddDate(0, 0, cfg.FileRetentionDays)
		file.ExpiresAt = &expiresAt
	}
	if err := s.applications.SaveApplicationFile(ctx, id, file); err != nil {
		return InvoiceFile{}, err
	}
	return file, nil
}

func (s *PaymentInvoiceStorageService) Download(ctx context.Context, userID, id int64) (InvoiceDownload, error) {
	app, err := s.applications.GetApplication(ctx, userID, id)
	if err != nil {
		return InvoiceDownload{}, err
	}
	switch app.Status {
	case InvoiceStatusIssued:
	case InvoiceStatusPending, InvoiceStatusProcessing, InvoiceStatusRevisionRequired:
		if userID != 0 {
			return InvoiceDownload{}, invoiceFileNotFound()
		}
	default:
		return InvoiceDownload{}, invoiceFileNotFound()
	}
	if app.ObjectKey == "" {
		if app.ExternalURL != "" {
			return InvoiceDownload{URL: app.ExternalURL}, nil
		}
		return InvoiceDownload{}, invoiceFileNotFound()
	}
	now := s.now().UTC()
	ttl := invoiceDownloadTTL
	if app.ExpiresAt != nil {
		remaining := app.ExpiresAt.Sub(now).Truncate(time.Second)
		if remaining <= 0 {
			if app.ExternalURL != "" {
				return InvoiceDownload{URL: app.ExternalURL}, nil
			}
			return InvoiceDownload{}, infraerrors.New(http.StatusGone, "INVOICE_FILE_EXPIRED", "invoice file has expired").
				WithMetadata(map[string]string{"file_expires_at": app.ExpiresAt.Format(time.RFC3339)})
		}
		ttl = min(ttl, remaining)
	}
	cfg, err := s.config.GetStorageConfigForSource(ctx, app.Storage.Source)
	if err != nil {
		return InvoiceDownload{}, err
	}
	target, err := s.resolveStorage(ctx, cfg)
	if err != nil {
		return InvoiceDownload{}, err
	}
	if app.Storage.Bucket != "" {
		target.Bucket = app.Storage.Bucket
		target.Endpoint = app.Storage.Endpoint
		target.Region = app.Storage.Region
		target.ForcePathStyle = app.Storage.ForcePathStyle
	}
	store, err := s.objectStore(ctx, target)
	if err != nil {
		return InvoiceDownload{}, err
	}
	filename := "invoice_" + app.ApplicationNo + path.Ext(app.ObjectKey)
	url, err := store.PresignDownload(ctx, app.ObjectKey, filename, ttl)
	if err != nil {
		return InvoiceDownload{}, invoiceStorageFailure(ctx, "sign download", err)
	}
	expires := now.Add(ttl)
	return InvoiceDownload{URL: url, ExpiresAt: &expires}, nil
}

func readInvoiceFile(name string, source io.Reader) ([]byte, string, string, error) {
	invalid := infraerrors.BadRequest("INVOICE_INVALID_FILE", "upload a valid PDF or OFD invoice")
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 255 {
		return nil, "", "", invalid
	}
	ext := strings.ToLower(path.Ext(name))
	if ext != ".pdf" && ext != ".ofd" {
		return nil, "", "", invalid
	}
	data, err := io.ReadAll(io.LimitReader(source, MaxInvoiceFileBytes+1))
	if err != nil {
		return nil, "", "", invalid
	}
	if len(data) > MaxInvoiceFileBytes {
		return nil, "", "", infraerrors.New(http.StatusRequestEntityTooLarge, "INVOICE_FILE_TOO_LARGE", "invoice file must be at most 20 MiB")
	}
	if ext == ".pdf" && bytes.HasPrefix(data, []byte("%PDF-")) {
		return data, ext, "application/pdf", nil
	}
	if ext == ".ofd" && bytes.HasPrefix(data, []byte{'P', 'K', 3, 4}) {
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err == nil {
			for _, file := range archive.File {
				if file.Name == "OFD.xml" && !file.FileInfo().IsDir() && file.UncompressedSize64 > 0 {
					return data, ext, "application/ofd", nil
				}
			}
		}
	}
	return nil, "", "", invalid
}

func invoiceFileNotFound() error {
	return infraerrors.NotFound("INVOICE_FILE_NOT_FOUND", "no invoice file is available")
}

func (s *PaymentInvoiceStorageService) resolveStorage(ctx context.Context, cfg PaymentInvoiceConfig) (*BackupS3Config, error) {
	var target *BackupS3Config
	switch cfg.StorageSource {
	case InvoiceStorageReuseBackupS3:
		backupCfg, err := s.backup.loadS3Config(ctx)
		if err != nil {
			return nil, invoiceStorageFailure(ctx, "load backup settings", err)
		}
		target = backupCfg
	case InvoiceStorageReuseImageS3:
		imageCfg, err := s.image.effectiveConfig(ctx)
		if err != nil {
			return nil, invoiceStorageFailure(ctx, "load image settings", err)
		}
		target = &BackupS3Config{
			Endpoint: imageCfg.Endpoint, Region: imageCfg.Region, Bucket: imageCfg.Bucket,
			AccessKeyID: imageCfg.AccessKeyID, SecretAccessKey: imageCfg.SecretAccessKey, ForcePathStyle: imageCfg.ForcePathStyle,
		}
	case InvoiceStorageCustom:
		target = &BackupS3Config{
			Endpoint: cfg.StorageEndpoint, Region: cfg.Region, Bucket: cfg.StorageBucket,
			AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey, ForcePathStyle: cfg.ForcePathStyle,
		}
	}
	if target == nil {
		return nil, infraerrors.BadRequest("INVOICE_STORAGE_UNAVAILABLE", "invoice object storage is not configured")
	}
	if cfg.StorageBucket != "" {
		target.Bucket = cfg.StorageBucket
	}
	return target, nil
}

func (s *PaymentInvoiceStorageService) objectStore(ctx context.Context, target *BackupS3Config) (InvoiceObjectStore, error) {
	if !target.IsConfigured() {
		return nil, infraerrors.BadRequest("INVOICE_STORAGE_UNAVAILABLE", "invoice object storage is not configured")
	}
	store, err := s.factory(ctx, target)
	if err != nil {
		return nil, invoiceStorageFailure(ctx, "create client", err)
	}
	return store, nil
}

func invoiceStorageFailure(ctx context.Context, operation string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	slog.WarnContext(ctx, "invoice object storage operation failed", "operation", operation, "error", err)
	return infraerrors.ServiceUnavailable("INVOICE_STORAGE_UNAVAILABLE", "invoice object storage is unavailable")
}

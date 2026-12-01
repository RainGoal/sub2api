//go:build unit

package service

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestReadInvoiceFileValidation(t *testing.T) {
	var ofd bytes.Buffer
	zipWriter := zip.NewWriter(&ofd)
	file, err := zipWriter.Create("OFD.xml")
	require.NoError(t, err)
	_, err = io.WriteString(file, `<ofd:OFD xmlns:ofd="http://www.ofdspec.org/2016"/>`)
	require.NoError(t, err)
	require.NoError(t, zipWriter.Close())

	tests := []struct {
		name, filename, contents, contentType, reason string
	}{
		{name: "pdf", filename: "Invoice.PDF", contents: "%PDF-1.7", contentType: "application/pdf"},
		{name: "ofd", filename: "Invoice.ofd", contents: ofd.String(), contentType: "application/ofd"},
		{name: "extension mismatch", filename: "Invoice.ofd", contents: "%PDF-1.7", reason: "INVOICE_INVALID_FILE"},
		{name: "non invoice zip", filename: "Invoice.ofd", contents: "PK\x03\x04", reason: "INVOICE_INVALID_FILE"},
		{name: "unknown extension", filename: "Invoice.txt", contents: "%PDF-1.7", reason: "INVOICE_INVALID_FILE"},
		{name: "oversize", filename: "Invoice.pdf", contents: "%PDF-" + strings.Repeat(" ", MaxInvoiceFileBytes), reason: "INVOICE_FILE_TOO_LARGE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, mime, err := readInvoiceFile(tt.filename, strings.NewReader(tt.contents))
			if tt.reason != "" {
				require.Equal(t, tt.reason, infraerrors.Reason(err))
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.contentType, mime)
		})
	}
}

func TestInvoiceStorageUploadAndDownload(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	apps := &invoiceFileApplicationStub{app: InvoiceApplication{
		ID: 1, UserID: 22, ApplicationNo: "INV20261201ABCD", Status: InvoiceStatusPending,
	}}
	settings := newStubSettingRepo()
	cfgService := NewPaymentInvoiceConfigService(settings, reversibleEncryptor{}, nil)
	cfg := DefaultPaymentInvoiceConfig()
	cfg.StorageSource = InvoiceStorageCustom
	cfg.StorageBucket, cfg.AccessKeyID, cfg.SecretAccessKey = "invoices", "access", "secret"
	cfg.StorageEndpoint, cfg.Region, cfg.ForcePathStyle = "https://old-storage.example.com", "auto", true
	cfg.FileRetentionDays = 1
	_, err := cfgService.UpdateStorageConfig(ctx, cfg)
	require.NoError(t, err)
	store := &invoiceObjectStoreStub{}
	var storageTarget BackupS3Config
	svc := &PaymentInvoiceStorageService{
		config: cfgService, applications: apps, now: func() time.Time { return now },
		factory: func(_ context.Context, cfg *BackupS3Config) (InvoiceObjectStore, error) {
			storageTarget = *cfg
			require.Equal(t, "access", cfg.AccessKeyID)
			require.Equal(t, "secret", cfg.SecretAccessKey)
			return store, nil
		},
	}
	require.NoError(t, svc.TestStorage(ctx, nil))
	require.True(t, store.headCalled)
	require.Equal(t, "invoices", storageTarget.Bucket)
	file, err := svc.Upload(ctx, 1, "original.pdf", strings.NewReader("%PDF-1.7"))
	require.NoError(t, err)
	require.Regexp(t, `^invoices/2026/12/INV20261201ABCD_[a-f0-9]{8}\.pdf$`, file.ObjectKey)
	require.Equal(t, file.ObjectKey, store.key)
	require.Equal(t, "application/pdf", store.contentType)
	require.Equal(t, "%PDF-1.7", store.body)
	require.Equal(t, int64(len(store.body)), file.Size)
	require.Equal(t, now.AddDate(0, 0, 1), *file.ExpiresAt)
	require.Equal(t, InvoiceFileStorage{
		Source: InvoiceStorageCustom, Bucket: "invoices",
		Endpoint: "https://old-storage.example.com", Region: "auto", ForcePathStyle: true,
	}, file.Storage)

	_, err = svc.Download(ctx, 22, 1)
	require.Equal(t, "INVOICE_FILE_NOT_FOUND", infraerrors.Reason(err))
	for _, status := range []string{InvoiceStatusPending, InvoiceStatusProcessing, InvoiceStatusRevisionRequired} {
		apps.app.Status = status
		download, err := svc.Download(ctx, 0, 1)
		require.NoError(t, err)
		require.Equal(t, "https://example.com/presigned", download.URL)
		_, err = svc.Download(ctx, 22, 1)
		require.Equal(t, "INVOICE_FILE_NOT_FOUND", infraerrors.Reason(err))
	}
	apps.app.Status = InvoiceStatusRedFlushed
	_, err = svc.Download(ctx, 0, 1)
	require.Equal(t, "INVOICE_FILE_NOT_FOUND", infraerrors.Reason(err))
	apps.app.Status = InvoiceStatusIssued
	_, err = svc.Download(ctx, 23, 1)
	require.Equal(t, "INVOICE_NOT_FOUND", infraerrors.Reason(err))
	download, err := svc.Download(ctx, 22, 1)
	require.NoError(t, err)
	require.Equal(t, "https://example.com/presigned", download.URL)
	require.Equal(t, now.Add(10*time.Minute), *download.ExpiresAt)
	require.Equal(t, "invoice_INV20261201ABCD.pdf", store.filename)
	require.Equal(t, 10*time.Minute, store.ttl)

	cfg.StorageBucket = "new-invoices"
	cfg.StorageEndpoint, cfg.Region, cfg.ForcePathStyle = "https://new-storage.example.com", "us-east-1", false
	_, err = cfgService.UpdateStorageConfig(ctx, cfg)
	require.NoError(t, err)
	cfg.StorageSource = InvoiceStorageReuseBackupS3
	_, err = cfgService.UpdateStorageConfig(ctx, cfg)
	require.NoError(t, err)
	_, err = svc.Download(ctx, 22, 1)
	require.NoError(t, err)
	require.Equal(t, "invoices", storageTarget.Bucket)
	require.Equal(t, "https://old-storage.example.com", storageTarget.Endpoint)
	require.Equal(t, "auto", storageTarget.Region)
	require.True(t, storageTarget.ForcePathStyle)

	now = file.ExpiresAt.Add(-4 * time.Minute)
	download, err = svc.Download(ctx, 0, 1)
	require.NoError(t, err)
	require.Equal(t, *file.ExpiresAt, *download.ExpiresAt)

	now = *file.ExpiresAt
	_, err = svc.Download(ctx, 22, 1)
	require.Equal(t, "INVOICE_FILE_EXPIRED", infraerrors.Reason(err))
	apps.app.ExternalURL = "https://example.com/invoice"
	download, err = svc.Download(ctx, 22, 1)
	require.NoError(t, err)
	require.Equal(t, apps.app.ExternalURL, download.URL)
	require.Nil(t, download.ExpiresAt)
	cfg.StorageSource = InvoiceStorageCustom
	_, err = cfgService.UpdateStorageConfig(ctx, cfg)
	require.NoError(t, err)
	replacement, err := svc.Upload(ctx, 1, "replacement.pdf", strings.NewReader("%PDF-2.0"))
	require.NoError(t, err)
	require.NotEqual(t, file.ObjectKey, replacement.ObjectKey)
	require.Equal(t, now.AddDate(0, 0, 1), *replacement.ExpiresAt)
	require.Equal(t, "new-invoices", replacement.Storage.Bucket)

	apps.app.InvoiceFile = InvoiceFile{}
	apps.app.ExternalURL = "https://example.com/invoice"
	download, err = svc.Download(ctx, 22, 1)
	require.NoError(t, err)
	require.Equal(t, apps.app.ExternalURL, download.URL)
	require.Nil(t, download.ExpiresAt)
}

func TestInvoiceStorageReusesExistingCredentials(t *testing.T) {
	ctx := context.Background()
	image, repo, _ := newImageStorageFixture(t, config.ImageStorageConfig{
		Bucket: "image", AccessKeyID: "image-access", SecretAccessKey: "image-secret",
	})
	seedBackupS3(t, repo, BackupS3Config{Bucket: "backup", AccessKeyID: "backup-access", SecretAccessKey: "backup-secret"})
	for _, tt := range []struct{ source, bucket, expectedBucket, expectedKey, expectedSecret string }{
		{InvoiceStorageReuseBackupS3, "", "backup", "backup-access", "backup-secret"},
		{InvoiceStorageReuseImageS3, "invoice-override", "invoice-override", "image-access", "image-secret"},
	} {
		t.Run(tt.source, func(t *testing.T) {
			svc := &PaymentInvoiceStorageService{
				backup: image.backup, image: image, config: NewPaymentInvoiceConfigService(repo, reversibleEncryptor{}, nil),
				factory: func(_ context.Context, cfg *BackupS3Config) (InvoiceObjectStore, error) {
					require.Equal(t, tt.expectedBucket, cfg.Bucket)
					require.Equal(t, tt.expectedKey, cfg.AccessKeyID)
					require.Equal(t, tt.expectedSecret, cfg.SecretAccessKey)
					return &invoiceObjectStoreStub{}, nil
				},
			}
			require.NoError(t, svc.TestStorage(ctx, &PaymentInvoiceConfig{StorageSource: tt.source, StorageBucket: tt.bucket}))
		})
	}
}

type invoiceFileApplicationStub struct{ app InvoiceApplication }

func (f *invoiceFileApplicationStub) GetApplication(_ context.Context, userID, id int64) (*InvoiceApplication, error) {
	if f.app.ID != id || (userID != 0 && f.app.UserID != userID) {
		return nil, infraerrors.NotFound("INVOICE_NOT_FOUND", "invoice application not found")
	}
	return &f.app, nil
}

func (f *invoiceFileApplicationStub) SaveApplicationFile(_ context.Context, _ int64, file InvoiceFile) error {
	f.app.InvoiceFile = file
	return nil
}

type invoiceObjectStoreStub struct {
	key, body, contentType, filename string
	ttl                              time.Duration
	headCalled                       bool
}

func (s *invoiceObjectStoreStub) Upload(_ context.Context, key string, body io.Reader, _ int64, contentType string) error {
	data, err := io.ReadAll(body)
	s.key, s.body, s.contentType = key, string(data), contentType
	return err
}

func (s *invoiceObjectStoreStub) PresignDownload(_ context.Context, _, filename string, ttl time.Duration) (string, error) {
	s.filename, s.ttl = filename, ttl
	return "https://example.com/presigned", nil
}

func (s *invoiceObjectStoreStub) HeadBucket(context.Context) error {
	s.headCalled = true
	return nil
}

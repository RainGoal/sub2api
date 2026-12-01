package repository

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestInvoiceS3StoreUploadAndPresign(t *testing.T) {
	const key = "invoices/2026/12/INV1234_abcdef12.pdf"
	const content = "%PDF-1.7"
	requests := make(chan *http.Request, 2)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != content {
				http.Error(w, "invalid content", http.StatusBadRequest)
				return
			}
		}
		requests <- r
		w.WriteHeader(http.StatusOK)
	}))
	defer endpoint.Close()

	ctx := context.Background()
	store, err := NewInvoiceObjectStoreFactory()(ctx, &service.BackupS3Config{
		Endpoint: endpoint.URL, Region: "auto", Bucket: "test-bucket",
		AccessKeyID: "test-ak", SecretAccessKey: "test-sk", ForcePathStyle: true,
	})
	require.NoError(t, err)
	require.NoError(t, store.HeadBucket(ctx))
	require.Equal(t, http.MethodHead, (<-requests).Method)
	require.NoError(t, store.Upload(ctx, key, strings.NewReader(content), int64(len(content)), "application/pdf"))
	upload := <-requests
	require.Equal(t, http.MethodPut, upload.Method)
	require.Equal(t, "/test-bucket/"+key, upload.URL.Path)
	require.Equal(t, "application/pdf", upload.Header.Get("Content-Type"))
	require.Equal(t, int64(len(content)), upload.ContentLength)

	signed, err := store.PresignDownload(ctx, key, "invoice_INV1234.pdf", 10*time.Minute)
	require.NoError(t, err)
	signedURL, err := url.Parse(signed)
	require.NoError(t, err)
	require.Equal(t, "/test-bucket/"+key, signedURL.Path)
	require.Equal(t, "600", signedURL.Query().Get("X-Amz-Expires"))
	require.NotEmpty(t, signedURL.Query().Get("X-Amz-Signature"))
	disposition, params, err := mime.ParseMediaType(signedURL.Query().Get("response-content-disposition"))
	require.NoError(t, err)
	require.Equal(t, "attachment", disposition)
	require.Equal(t, "invoice_INV1234.pdf", params["filename"])
}

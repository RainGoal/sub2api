package repository

import (
	"context"
	"io"
	"mime"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type invoiceS3Store struct {
	client *s3.Client
	bucket string
}

func NewInvoiceObjectStoreFactory() service.InvoiceObjectStoreFactory {
	return func(ctx context.Context, cfg *service.BackupS3Config) (service.InvoiceObjectStore, error) {
		client, err := newS3Client(ctx, s3ClientParams{
			Endpoint: cfg.Endpoint, Region: cfg.Region, AccessKeyID: cfg.AccessKeyID,
			SecretAccessKey: cfg.SecretAccessKey, ForcePathStyle: cfg.ForcePathStyle,
		})
		if err != nil {
			return nil, err
		}
		return &invoiceS3Store{client: client, bucket: cfg.Bucket}, nil
	}
}

func (s *invoiceS3Store) Upload(ctx context.Context, key string, body io.Reader, size int64, contentType string) error {
	finish := servertiming.ObserveDependency(ctx, "s3")
	defer finish()
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: body, ContentLength: &size, ContentType: &contentType,
	})
	return err
}

func (s *invoiceS3Store) PresignDownload(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	result, err := s3.NewPresignClient(s.client).PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket, Key: &key, ResponseContentDisposition: &disposition,
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return result.URL, nil
}

func (s *invoiceS3Store) HeadBucket(ctx context.Context) error {
	return (&S3BackupStore{client: s.client, bucket: s.bucket}).HeadBucket(ctx)
}

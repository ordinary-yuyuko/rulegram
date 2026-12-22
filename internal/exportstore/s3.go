package exportstore

import (
	"context"
	"fmt"
	"mime"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
)

const s3PartSize = 5 << 20

type s3Backend struct {
	bucket   string
	prefix   string
	client   *s3.Client
	uploader *transfermanager.Client
	presign  *s3.PresignClient
}

func newS3(b config.ExportBackend) *s3Backend {
	creds := credentials.NewStaticCredentialsProvider(b.AccessKeyID, b.SecretAccessKey, "")
	clientFor := func(endpoint string) *s3.Client {
		return s3.New(s3.Options{
			Region:       b.Region,
			BaseEndpoint: optionalString(endpoint),
			UsePathStyle: b.PathStyle,
			Credentials:  creds,
		})
	}
	client := clientFor(b.Endpoint)
	public := b.PublicEndpoint
	if public == "" {
		public = b.Endpoint
	}
	return &s3Backend{
		bucket: b.Bucket,
		prefix: b.Prefix,
		client: client,
		uploader: transfermanager.New(client, func(o *transfermanager.Options) {
			o.PartSizeBytes = s3PartSize
			o.MultipartUploadThreshold = s3PartSize
		}),
		presign: s3.NewPresignClient(clientFor(public)),
	}
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return aws.String(s)
}

func (s *s3Backend) Put(ctx context.Context, key string, f *os.File, size int64) error {
	if err := checkKey(key); err != nil {
		return err
	}
	_, err := s.uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(s.prefix + key),
		Body:          f,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String("application/zip"),
	})
	if err != nil {
		return fmt.Errorf("exportstore: s3 upload: %w", err)
	}
	return nil
}

func (s *s3Backend) Download(ctx context.Context, key string, o DownloadOptions) (Download, error) {
	if err := checkKey(key); err != nil {
		return Download{}, err
	}
	in := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.prefix + key),
	}
	if o.FileName != "" {
		in.ResponseContentDisposition = aws.String(mime.FormatMediaType("attachment", map[string]string{"filename": o.FileName}))
	}
	req, err := s.presign.PresignGetObject(ctx, in, s3.WithPresignExpires(o.TTL))
	if err != nil {
		return Download{}, fmt.Errorf("exportstore: s3 presign: %w", err)
	}
	return Download{URL: req.URL}, nil
}

func (s *s3Backend) Delete(ctx context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.prefix + key),
	})
	if err != nil {
		return fmt.Errorf("exportstore: s3 delete: %w", err)
	}
	return nil
}

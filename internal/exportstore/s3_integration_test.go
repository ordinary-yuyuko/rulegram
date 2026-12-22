//go:build integration

package exportstore_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
)

const (
	s3TestAccessKey = "rulegram"
	s3TestSecretKey = "rulegram-secret"
	s3TestRegion    = "us-east-1"
)

func s3Endpoint(t *testing.T) string {
	t.Helper()
	ep := os.Getenv("RULEGRAM_TEST_S3_ENDPOINT")
	if ep == "" {
		t.Fatal("RULEGRAM_TEST_S3_ENDPOINT is not set; run make s3")
	}
	return ep
}

func s3Bucket(t *testing.T, endpoint string) string {
	t.Helper()
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	bucket := "rulegram-test-" + hex.EncodeToString(buf)
	c := s3.New(s3.Options{
		Region:       s3TestRegion,
		BaseEndpoint: aws.String(endpoint),
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(s3TestAccessKey, s3TestSecretKey, ""),
	})
	if _, err := c.CreateBucket(context.Background(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}
	return bucket
}

func s3Backend(t *testing.T, endpoint, publicEndpoint, bucket string) exportstore.Backend {
	t.Helper()
	r, err := exportstore.Open(config.Exports{
		Backend: "s1",
		TempDir: t.TempDir(),
		Backends: map[string]config.ExportBackend{"s1": {
			Type:            "s3",
			Endpoint:        endpoint,
			PublicEndpoint:  publicEndpoint,
			Region:          s3TestRegion,
			Bucket:          bucket,
			Prefix:          "exports/",
			PathStyle:       true,
			AccessKeyID:     s3TestAccessKey,
			SecretAccessKey: s3TestSecretKey,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, ok := r.Get("s1")
	if !ok {
		t.Fatal("s1 missing")
	}
	return b
}

func fetch(t *testing.T, rawURL string, header http.Header) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestS3Backend(t *testing.T) {
	ep := s3Endpoint(t)
	b := s3Backend(t, ep, ep, s3Bucket(t, ep))
	RunBackendSuite(t, b, func(t *testing.T, key string) ([]byte, error) {
		d, err := b.Download(context.Background(), key, exportstore.DownloadOptions{FileName: "x.zip", TTL: time.Minute})
		if err != nil {
			return nil, err
		}
		if d.File != nil || d.URL == "" {
			t.Fatalf("download = %+v", d)
		}
		resp := fetch(t, d.URL, nil)
		if resp.StatusCode == http.StatusNotFound {
			return nil, exportstore.ErrNotFound
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("status %d", resp.StatusCode)
		}
		return io.ReadAll(resp.Body)
	})
}

func TestS3MultipartAndLinks(t *testing.T) {
	ep := s3Endpoint(t)
	u, err := url.Parse(ep)
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() != "127.0.0.1" {
		t.Fatalf("RULEGRAM_TEST_S3_ENDPOINT host = %q, want 127.0.0.1", u.Hostname())
	}
	public := "http://localhost:" + u.Port()
	bucket := s3Bucket(t, ep)
	b := s3Backend(t, ep, public, bucket)
	ctx := context.Background()

	data := make([]byte, 12<<20)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	if err := b.Put(ctx, testKey, tempFile(t, t.TempDir(), data), int64(len(data))); err != nil {
		t.Fatal(err)
	}

	c := s3.New(s3.Options{
		Region:       s3TestRegion,
		BaseEndpoint: aws.String(ep),
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(s3TestAccessKey, s3TestSecretKey, ""),
	})
	head, err := c.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String("exports/" + testKey)})
	if err != nil {
		t.Fatal(err)
	}
	if etag := strings.Trim(aws.ToString(head.ETag), `"`); !strings.HasSuffix(etag, "-3") {
		t.Errorf("etag = %q, want 3 parts", etag)
	}
	if ct := aws.ToString(head.ContentType); ct != "application/zip" {
		t.Errorf("content type = %q", ct)
	}

	d, err := b.Download(ctx, testKey, exportstore.DownloadOptions{FileName: "group-export.zip", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(d.URL)
	if err != nil {
		t.Fatal(err)
	}
	if link.Hostname() != "localhost" {
		t.Errorf("link host = %q, want localhost", link.Hostname())
	}
	resp := fetch(t, d.URL, http.Header{"Range": {"bytes=5242870-5242899"}})
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status = %d", resp.StatusCode)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data[5242870:5242900]) {
		t.Errorf("range bytes differ")
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "group-export.zip") {
		t.Errorf("content disposition = %q", cd)
	}

	short, err := b.Download(ctx, testKey, exportstore.DownloadOptions{FileName: "group-export.zip", TTL: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if resp := fetch(t, short.URL, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("expired link status = %d, want 403", resp.StatusCode)
	}

	if err := b.Delete(ctx, testKey); err != nil {
		t.Fatal(err)
	}
}

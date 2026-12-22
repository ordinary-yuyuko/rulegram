package exportstore_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
)

const testKey = "0123456789abcdef0123456789abcdef/1.zip"

func tempFile(t *testing.T, dir string, data []byte) *os.File {
	t.Helper()
	f, err := os.CreateTemp(dir, "rulegram-export-*.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(); os.Remove(f.Name()) })
	return f
}

func readBack(t *testing.T, b exportstore.Backend, key string) ([]byte, error) {
	t.Helper()
	d, err := b.Download(context.Background(), key, exportstore.DownloadOptions{FileName: "x.zip", TTL: time.Minute})
	if err != nil {
		return nil, err
	}
	if d.File != nil {
		defer d.File.Close()
		return io.ReadAll(d.File)
	}
	t.Fatalf("download without file: %+v", d)
	return nil, nil
}

func RunBackendSuite(t *testing.T, b exportstore.Backend, read func(t *testing.T, key string) ([]byte, error)) {
	ctx := context.Background()
	tmp := t.TempDir()

	first := bytes.Repeat([]byte("first"), 1000)
	if err := b.Put(ctx, testKey, tempFile(t, tmp, first), int64(len(first))); err != nil {
		t.Fatal(err)
	}
	got, err := read(t, testKey)
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("read back = %d bytes, %v", len(got), err)
	}

	second := []byte("second")
	if err := b.Put(ctx, testKey, tempFile(t, tmp, second), int64(len(second))); err != nil {
		t.Fatal(err)
	}
	if got, err := read(t, testKey); err != nil || !bytes.Equal(got, second) {
		t.Fatalf("overwrite = %q, %v", got, err)
	}

	if err := b.Delete(ctx, testKey); err != nil {
		t.Fatal(err)
	}
	if _, err := read(t, testKey); !errors.Is(err, exportstore.ErrNotFound) {
		t.Fatalf("after delete err = %v", err)
	}
	if err := b.Delete(ctx, testKey); err != nil {
		t.Fatalf("delete missing: %v", err)
	}

	for _, bad := range []string{
		"../0123456789abcdef0123456789abcd/1.zip",
		"0123456789abcdef0123456789abcdef/../1.zip",
		"0123456789ABCDEF0123456789ABCDEF/1.zip",
		"0123456789abcdef0123456789abcde/1.zip",
		"0123456789abcdef0123456789abcdef/0.zip",
		"0123456789abcdef0123456789abcdef/1.txt",
		"",
	} {
		if err := b.Put(ctx, bad, tempFile(t, tmp, first), int64(len(first))); err == nil {
			t.Errorf("Put(%q) accepted", bad)
		}
		if _, err := b.Download(ctx, bad, exportstore.DownloadOptions{TTL: time.Minute}); err == nil || errors.Is(err, exportstore.ErrNotFound) {
			t.Errorf("Download(%q) err = %v", bad, err)
		}
		if err := b.Delete(ctx, bad); err == nil {
			t.Errorf("Delete(%q) accepted", bad)
		}
	}
}

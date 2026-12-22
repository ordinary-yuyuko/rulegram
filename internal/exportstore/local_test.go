package exportstore_test

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
)

func localBackend(t *testing.T, dir string) exportstore.Backend {
	t.Helper()
	r, err := exportstore.Open(config.Exports{
		Backend:  "l1",
		TempDir:  t.TempDir(),
		Backends: map[string]config.ExportBackend{"l1": {Type: "local", Dir: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, ok := r.Get("l1")
	if !ok {
		t.Fatal("l1 missing")
	}
	return b
}

func TestLocalBackend(t *testing.T) {
	b := localBackend(t, t.TempDir())
	RunBackendSuite(t, b, func(t *testing.T, key string) ([]byte, error) { return readBack(t, b, key) })
}

func TestLocalCrossDevice(t *testing.T) {
	calls := 0
	exportstore.SetRename(t, func(oldpath, newpath string) error {
		calls++
		if calls == 1 {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
		}
		return os.Rename(oldpath, newpath)
	})
	dir := t.TempDir()
	b := localBackend(t, dir)
	data := []byte("cross device")
	if err := b.Put(context.Background(), testKey, tempFile(t, t.TempDir(), data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	got, err := readBack(t, b, testKey)
	if err != nil || string(got) != string(data) {
		t.Fatalf("got %q, %v", got, err)
	}
	if calls < 2 {
		t.Errorf("rename calls = %d", calls)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "0123456789abcdef0123456789abcdef"))
	if len(entries) != 1 || entries[0].Name() != "1.zip" {
		t.Errorf("target dir = %v", entries)
	}
}

func TestLocalPutLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	b := localBackend(t, dir)
	data := []byte("abc")
	if err := b.Put(context.Background(), testKey, tempFile(t, t.TempDir(), data), 3); err != nil {
		t.Fatal(err)
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 1 || filepath.Base(files[0]) != "1.zip" {
		t.Errorf("files = %v", files)
	}
}

func TestLocalDeleteRemovesEmptyParent(t *testing.T) {
	dir := t.TempDir()
	b := localBackend(t, dir)
	ctx := context.Background()
	k2 := "0123456789abcdef0123456789abcdef/2.zip"
	for _, k := range []string{testKey, k2} {
		if err := b.Put(ctx, k, tempFile(t, t.TempDir(), []byte("x")), 1); err != nil {
			t.Fatal(err)
		}
	}
	parent := filepath.Join(dir, "0123456789abcdef0123456789abcdef")
	if err := b.Delete(ctx, testKey); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(parent); err != nil {
		t.Fatalf("parent removed too early: %v", err)
	}
	if err := b.Delete(ctx, k2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Errorf("parent still there: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("root dir removed: %v", err)
	}
}

type fakeBackend struct{ exportstore.Backend }

func TestRegistry(t *testing.T) {
	r, err := exportstore.Open(config.Exports{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := r.Current(); ok {
		t.Error("empty registry has current")
	}
	if _, ok := r.Get("l1"); ok {
		t.Error("empty registry has l1")
	}

	dir := t.TempDir()
	r, err = exportstore.Open(config.Exports{
		Backend: "b",
		Backends: map[string]config.ExportBackend{
			"a": {Type: "local", Dir: filepath.Join(dir, "a")},
			"b": {Type: "local", Dir: filepath.Join(dir, "b")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	id, cur, ok := r.Current()
	bb, _ := r.Get("b")
	if !ok || id != "b" || cur != bb {
		t.Errorf("current = %q %v %v", id, cur, ok)
	}
	if _, ok := r.Get("a"); !ok {
		t.Error("a missing")
	}

	r, err = exportstore.Open(config.Exports{Backends: map[string]config.ExportBackend{"a": {Type: "local", Dir: dir}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := r.Current(); ok {
		t.Error("no backend selected but current ok")
	}

	r, err = exportstore.Open(config.Exports{Backends: map[string]config.ExportBackend{"s": {Type: "s3", Region: "us-east-1", Bucket: "b"}}})
	if err != nil {
		t.Fatalf("s3 rejected: %v", err)
	}
	if _, ok := r.Get("s"); !ok {
		t.Error("s missing")
	}

	f := fakeBackend{}
	r = exportstore.NewRegistry("f", map[string]exportstore.Backend{"f": f})
	if id, got, ok := r.Current(); !ok || id != "f" || got != f {
		t.Errorf("NewRegistry current = %q %v %v", id, got, ok)
	}
}

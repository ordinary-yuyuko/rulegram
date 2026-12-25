package exportpack

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTempFileNames(t *testing.T) {
	base := TempBase(12, 3)
	if base != "madoumaki-export-12-3" {
		t.Fatalf("base = %q", base)
	}
	for name, want := range map[string]bool{
		"madoumaki-export-12-3.zip":       true,
		"madoumaki-export-1-1.jsonl.tmp":  true,
		"madoumaki-export-12-3":           false,
		"madoumaki-export-x-3.zip":        false,
		"madoumaki-export-12.zip":         false,
		"other-madoumaki-export-1-1.zip":  false,
		"madoumaki-export-1-1.zip/nested": false,
		"notes.txt":                       false,
	} {
		if got := IsTempFile(name); got != want {
			t.Errorf("IsTempFile(%q) = %v", name, got)
		}
	}
}

func TestPackWriter(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	p, err := newPackWriter(dir, TempBase(1, 1), at)
	if err != nil {
		t.Fatal(err)
	}
	img := bytes.Repeat([]byte{1, 2, 3}, 1000)
	if err := p.writeImage("images/a.png", img); err != nil {
		t.Fatal(err)
	}
	var lines strings.Builder
	for i := range 500 {
		l := []byte(strings.Repeat("x", i%50) + "\n")
		lines.Write(l)
		if err := p.writeLine(l); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.flush(); err != nil {
		t.Fatal(err)
	}
	if p.Written() <= int64(len(img)) {
		t.Fatalf("Written = %d", p.Written())
	}
	path, err := p.finish([]byte(`{"m":1}`))
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || filepath.Join(dir, entries[0].Name()) != path {
		t.Fatalf("temp dir = %v", entries)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	want := []struct {
		name   string
		method uint16
		body   string
	}{{"images/a.png", zip.Store, string(img)}, {"records.jsonl", zip.Deflate, lines.String()}, {"manifest.json", zip.Deflate, `{"m":1}`}}
	if len(zr.File) != len(want) {
		t.Fatalf("%d entries", len(zr.File))
	}
	for i, w := range want {
		f := zr.File[i]
		if f.Name != w.name || f.Method != w.method || !f.Modified.Equal(at) {
			t.Errorf("entry %d: %s method %d modified %v", i, f.Name, f.Method, f.Modified)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || string(b) != w.body {
			t.Errorf("entry %s: body mismatch (%v)", w.name, err)
		}
	}
}

func TestPackWriterRemove(t *testing.T) {
	dir := t.TempDir()
	p, err := newPackWriter(dir, TempBase(2, 1), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_ = p.writeLine([]byte("x\n"))
	p.remove()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left %v", entries)
	}
}

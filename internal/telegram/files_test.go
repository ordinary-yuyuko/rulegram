package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/material"
)

const fileToken = "987654:secret-file-token"

type fileServer struct {
	getFile   func(w http.ResponseWriter)
	download  func(w http.ResponseWriter, r *http.Request)
	getFiles  atomic.Int32
	downloads atomic.Int32
	redirects atomic.Int32
}

func (fs *fileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/bot"+fileToken+"/getFile":
		fs.getFiles.Add(1)
		fs.getFile(w)
	case strings.HasPrefix(r.URL.Path, "/file/bot"+fileToken+"/"):
		fs.downloads.Add(1)
		fs.download(w, r)
	case r.URL.Path == "/elsewhere":
		fs.redirects.Add(1)
		_, _ = w.Write([]byte("elsewhere"))
	default:
		http.NotFound(w, r)
	}
}

func fileOK(path, unique string, size int64) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		res := map[string]any{"file_id": "f1", "file_unique_id": unique, "file_path": path}
		if size > 0 {
			res["file_size"] = size
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": res})
	}
}

func fileErr(code int, desc string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": code, "description": desc})
	}
}

func serveBytes(b []byte) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b) }
}

func runDownload(t *testing.T, fs *fileServer, f material.File, limit int64) ([]byte, FileStatus, error) {
	t.Helper()
	srv := httptest.NewServer(fs)
	t.Cleanup(srv.Close)
	c, err := New(fileToken, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.DownloadFile(context.Background(), f, limit)
}

func TestDownloadFile(t *testing.T) {
	data := []byte("0123456789")
	want := material.File{FileID: "f1", FileUniqueID: "u1"}
	cases := []struct {
		name          string
		file          material.File
		getFile       func(http.ResponseWriter)
		download      func(http.ResponseWriter, *http.Request)
		limit         int64
		status        FileStatus
		noGetFile     bool
		noDownload    bool
		checkRedirect bool
	}{
		{name: "ok", file: want, getFile: fileOK("photos/a.jpg", "u1", 10), limit: 10, status: FileOK},
		{name: "ok unknown size", file: want, getFile: fileOK("photos/a.jpg", "u1", 0), limit: 10, status: FileOK},
		{name: "snapshot too large", file: material.File{FileID: "f1", FileUniqueID: "u1", Bytes: 11}, getFile: fileOK("photos/a.jpg", "u1", 10), limit: 10, status: FileTooLarge, noGetFile: true, noDownload: true},
		{name: "getFile size too large", file: want, getFile: fileOK("photos/a.jpg", "u1", 11), limit: 10, status: FileTooLarge, noDownload: true},
		{name: "getFile file is too big", file: want, getFile: fileErr(400, "Bad Request: file is too big"), limit: 10, status: FileTooLarge, noDownload: true},
		{name: "actual too large", file: want, getFile: fileOK("photos/a.jpg", "u1", 5), limit: 9, status: FileTooLarge},
		{name: "unique id mismatch", file: want, getFile: fileOK("photos/a.jpg", "u2", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path dotdot", file: want, getFile: fileOK("photos/../a.jpg", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path absolute", file: want, getFile: fileOK("/var/lib/telegram-bot-api/"+fileToken+"/a.jpg", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path backslash", file: want, getFile: fileOK(`photos\a.jpg`, "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path question", file: want, getFile: fileOK("photos/a.jpg?x", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path hash", file: want, getFile: fileOK("photos/a.jpg#x", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path percent", file: want, getFile: fileOK("photos/%2e%2e/a.jpg", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path colon", file: want, getFile: fileOK("c:photos/a.jpg", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path nul", file: want, getFile: fileOK("photos/a\x00.jpg", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path newline", file: want, getFile: fileOK("photos/a\n.jpg", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "path empty", file: want, getFile: fileOK("", "u1", 10), limit: 10, status: FileFailed, noDownload: true},
		{name: "redirect", file: want, getFile: fileOK("photos/a.jpg", "u1", 10), download: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}, limit: 10, status: FileFailed, checkRedirect: true},
		{name: "download 500", file: want, getFile: fileOK("photos/a.jpg", "u1", 10), download: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}, limit: 10, status: FileFailed},
		{name: "getFile other 400", file: want, getFile: fileErr(400, "Bad Request: wrong file_id or the file is temporarily unavailable"), limit: 10, status: FileUnavailable, noDownload: true},
		{name: "getFile 500", file: want, getFile: fileErr(500, "Internal Server Error"), limit: 10, status: FileFailed, noDownload: true},
		{name: "getFile 429", file: want, getFile: fileErr(429, "Too Many Requests: retry after 1"), limit: 10, status: FileFailed, noDownload: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := &fileServer{getFile: tc.getFile, download: tc.download}
			if fs.download == nil {
				fs.download = serveBytes(data)
			}
			got, status, err := runDownload(t, fs, tc.file, tc.limit)
			if status != tc.status {
				t.Fatalf("status = %q, want %q (err %v)", status, tc.status, err)
			}
			if tc.status == FileOK {
				if err != nil || string(got) != string(data) {
					t.Fatalf("got %q, %v", got, err)
				}
			} else {
				if err == nil {
					t.Fatal("want an error")
				}
				if got != nil {
					t.Fatalf("bytes on failure: %q", got)
				}
				if strings.Contains(err.Error(), fileToken) || strings.Contains(err.Error(), "secret-file-token") {
					t.Fatalf("error leaks token: %v", err)
				}
			}
			if tc.noGetFile && fs.getFiles.Load() != 0 {
				t.Fatalf("getFile called %d times", fs.getFiles.Load())
			}
			if tc.noDownload && fs.downloads.Load() != 0 {
				t.Fatalf("download requested %d times", fs.downloads.Load())
			}
			if tc.checkRedirect && fs.redirects.Load() != 0 {
				t.Fatal("redirect followed")
			}
		})
	}
}

func TestDownloadFileNetworkErrorHidesToken(t *testing.T) {
	fs := &fileServer{getFile: fileOK("photos/a.jpg", "u1", 10), download: func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("no hijacker")
		}
		conn, _, _ := hj.Hijack()
		_ = conn.Close()
	}}
	_, status, err := runDownload(t, fs, material.File{FileID: "f1", FileUniqueID: "u1"}, 10)
	if status != FileFailed || err == nil {
		t.Fatalf("status %q err %v", status, err)
	}
	if strings.Contains(err.Error(), "secret-file-token") {
		t.Fatalf("error leaks token: %v", err)
	}
}

func TestDownloadFileCanceled(t *testing.T) {
	srv := httptest.NewServer(&fileServer{getFile: fileOK("photos/a.jpg", "u1", 10), download: serveBytes([]byte("x"))})
	t.Cleanup(srv.Close)
	c, err := New(fileToken, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, status, err := c.DownloadFile(ctx, material.File{FileID: "f1", FileUniqueID: "u1"}, 10)
	if status != FileFailed || err == nil || strings.Contains(err.Error(), "secret-file-token") {
		t.Fatalf("status %q err %v", status, err)
	}
}

func TestDownloadFileUnauthorized(t *testing.T) {
	for _, tc := range []struct {
		code int
		want int
	}{{http.StatusUnauthorized, 1}, {http.StatusBadRequest, 0}, {http.StatusInternalServerError, 0}} {
		fs := &fileServer{getFile: fileErr(tc.code, "x")}
		srv := httptest.NewServer(fs)
		t.Cleanup(srv.Close)
		c, err := New(fileToken, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		hits := 0
		c.OnUnauthorized(func() { hits++ })
		_, _, err = c.DownloadFile(context.Background(), material.File{FileID: "f1", FileUniqueID: "u1"}, 100)
		if err == nil || hits != tc.want {
			t.Errorf("getFile %d: err=%v hits=%d", tc.code, err, hits)
		}
		if strings.Contains(err.Error(), fileToken) {
			t.Errorf("getFile %d: error carries the token", tc.code)
		}
	}
}

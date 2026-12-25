package faketg

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/go-telegram/bot/models"
)

func getFile(t *testing.T, s *Server, fileID string) (int, apiResp, models.File) {
	t.Helper()
	code, r := call(t, s, "getFile", "file_id", fileID)
	var f models.File
	if r.OK {
		if err := json.Unmarshal(r.Result, &f); err != nil {
			t.Fatal(err)
		}
	}
	return code, r, f
}

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func fetch(t *testing.T, s *Server, path string) (int, []byte) {
	t.Helper()
	res, err := noRedirect().Get(s.URL() + "/file/bot" + Token + "/" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestFiles(t *testing.T) {
	s := New(t)
	s.AddFile("f1", "u1", []byte("hello"))

	code, _, f := getFile(t, s, "f1")
	if code != 200 || f.FileUniqueID != "u1" || f.FileSize != 5 || f.FilePath == "" {
		t.Fatalf("getFile = %d %+v", code, f)
	}
	if code, b := fetch(t, s, f.FilePath); code != 200 || string(b) != "hello" {
		t.Fatalf("download = %d %q", code, b)
	}
	if n := s.Downloads("f1"); n != 1 {
		t.Fatalf("Downloads = %d", n)
	}
	if code, _ := fetch(t, s, "nope/x"); code != 404 {
		t.Fatalf("unknown path = %d", code)
	}
	res, err := http.Get(s.URL() + "/file/botwrong/" + f.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d", res.StatusCode)
	}

	code, r, _ := getFile(t, s, "missing")
	if code != 400 || r.Description != "Bad Request: wrong file_id or the file is temporarily unavailable" {
		t.Fatalf("missing = %d %q", code, r.Description)
	}

	s.SetFileMode("f1", FileGone)
	if code, r, _ := getFile(t, s, "f1"); code != 400 || r.Description != "Bad Request: wrong file_id or the file is temporarily unavailable" {
		t.Fatalf("gone = %d %q", code, r.Description)
	}

	s.SetFileMode("f1", FileTooBig)
	if code, r, _ := getFile(t, s, "f1"); code != 400 || r.Description != "Bad Request: file is too big" {
		t.Fatalf("too big = %d %q", code, r.Description)
	}

	s.SetFileMode("f1", FileUnderstated)
	_, _, f = getFile(t, s, "f1")
	if f.FileSize >= 5 {
		t.Fatalf("understated size = %d", f.FileSize)
	}
	if code, b := fetch(t, s, f.FilePath); code != 200 || string(b) != "hello" {
		t.Fatalf("understated download = %d %q", code, b)
	}

	s.SetFileMode("f1", FileRedirect)
	_, _, f = getFile(t, s, "f1")
	if code, _ := fetch(t, s, f.FilePath); code != http.StatusFound {
		t.Fatalf("redirect = %d", code)
	}

	s.SetFileMode("f1", FileServerError)
	_, _, f = getFile(t, s, "f1")
	if code, _ := fetch(t, s, f.FilePath); code != 500 {
		t.Fatalf("500 = %d", code)
	}
	if n := s.Downloads("f1"); n != 4 {
		t.Fatalf("Downloads = %d, want 4", n)
	}
}

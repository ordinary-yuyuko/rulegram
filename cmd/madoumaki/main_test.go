package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	cases := []struct {
		url  string
		want int
	}{
		{srv.URL + "/healthz", 0},
		{srv.URL + "/down", 1},
		{"http://127.0.0.1:1/healthz", 1},
	}
	for _, c := range cases {
		if got := run([]string{"healthcheck", "--url", c.url}); got != c.want {
			t.Errorf("healthcheck %s = %d, want %d", c.url, got, c.want)
		}
	}
}

func TestSecretsCommandUsage(t *testing.T) {
	if !strings.Contains(usage, "  secrets reset  clear all stored LLM upstream keys and user bot tokens (when secrets.key is lost)\n") {
		t.Errorf("usage lacks secrets reset line:\n%s", usage)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w //nolint:reassign // capture CLI stderr output
	code := run([]string{"secrets", "rotate"})
	os.Stderr = old //nolint:reassign // restore captured stderr
	w.Close()
	out, _ := io.ReadAll(r)
	if code != 2 {
		t.Errorf("secrets rotate = %d, want 2", code)
	}
	if !strings.Contains(string(out), `unknown secrets command "rotate"`) || !strings.Contains(string(out), "madoumaki secrets reset") {
		t.Errorf("stderr = %q", out)
	}
}

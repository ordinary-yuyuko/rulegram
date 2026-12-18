package main

import (
	"net/http"
	"net/http/httptest"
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

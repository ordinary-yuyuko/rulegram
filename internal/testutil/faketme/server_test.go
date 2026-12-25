package faketme

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func get(t *testing.T, ctx context.Context, url string) (*http.Response, string, error) {
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body), nil
}

func TestServerPagesAndModes(t *testing.T) {
	s := New(t)
	s.SetPage("/alice", User)
	s.SetRedirect("/moved")
	s.SetNotHTML("/json")
	s.SetHuge("/huge")

	resp, body, err := get(t, context.Background(), s.URL+"/alice")
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(body, `class="tgme_page_title"`) || !strings.Contains(body, "Alice") {
		t.Fatalf("page: %v %v %q", resp, err, body)
	}
	resp, body, _ = get(t, context.Background(), s.URL+"/unknown")
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "tgme_page_title") {
		t.Fatalf("unknown path has a title: %q", body)
	}
	resp, _, _ = get(t, context.Background(), s.URL+"/moved")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("redirect status %d", resp.StatusCode)
	}
	resp, _, _ = get(t, context.Background(), s.URL+"/json")
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("not html: %q", resp.Header.Get("Content-Type"))
	}
	_, body, _ = get(t, context.Background(), s.URL+"/huge")
	if len(body) <= MaxBytes {
		t.Fatalf("huge body %d bytes", len(body))
	}
	if s.Requests("/alice") != 1 || s.Requests("/moved") != 1 || s.Requests("/redirected") != 0 || s.Requests("/never") != 0 {
		t.Fatal("request counts")
	}
}

func TestServerSlowWaitsForRelease(t *testing.T) {
	s := New(t)
	release := make(chan struct{})
	s.SetSlow("/slow", release)
	done := make(chan string)
	go func() {
		_, body, _ := get(t, context.Background(), s.URL+"/slow")
		done <- body
	}()
	close(release)
	if body := <-done; !strings.Contains(body, "tgme_page_title") {
		t.Fatalf("slow page: %q", body)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.SetSlow("/stuck", make(chan struct{}))
	errc := make(chan error)
	go func() {
		_, _, err := get(t, ctx, s.URL+"/stuck")
		errc <- err
	}()
	cancel()
	if err := <-errc; err == nil {
		t.Fatal("stuck page answered")
	}
}

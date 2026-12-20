package tmepage

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketme"
)

func newClient(s *faketme.Server, timeout time.Duration) *Client {
	return New(Options{BaseURL: s.URL, Timeout: timeout})
}

func TestFetchPages(t *testing.T) {
	s := faketme.New(t)
	s.SetPage("/alice_example", faketme.User)
	s.SetPage("/grouphelp_bot", faketme.Bot)
	s.SetPage("/durov", faketme.Channel)
	s.SetPage("/kirisametouhou", faketme.Group)
	s.SetPage("/+qSxg1c_Apeo1NGZl", faketme.Invite)
	c := newClient(s, 5*time.Second)
	for url, kind := range map[string]string{
		"https://t.me/alice_example":      "user",
		"https://t.me/grouphelp_bot":      "bot",
		"https://t.me/durov":              "channel",
		"https://t.me/kirisametouhou":     "group",
		"https://t.me/+qSxg1c_Apeo1NGZl": "group",
	} {
		page, st := c.Fetch(context.Background(), url)
		if st != StatusOK || page.Kind != kind || page.Title == "" {
			t.Errorf("%s: %s %+v", url, st, page)
		}
	}
	if h := s.Headers("/durov"); len(h) != 1 || h[0].Get("Accept-Language") != "en" {
		t.Fatalf("headers: %v", h)
	}
}

func TestFetchNotFound(t *testing.T) {
	s := faketme.New(t)
	page, st := newClient(s, 5*time.Second).Fetch(context.Background(), "https://t.me/nobody_here")
	if st != StatusNotFound || page != (Page{}) {
		t.Fatalf("%s %+v", st, page)
	}
}

func TestFetchFailures(t *testing.T) {
	s := faketme.New(t)
	s.SetRedirect("/moved")
	s.SetNotHTML("/json")
	s.SetHuge("/huge")
	s.SetSlow("/slow", make(chan struct{}))
	c := newClient(s, 50*time.Millisecond)
	for _, path := range []string{"/moved", "/json", "/huge", "/slow"} {
		if page, st := c.Fetch(context.Background(), "https://t.me"+path); st != StatusFailed || page != (Page{}) {
			t.Errorf("%s: %s %+v", path, st, page)
		}
	}
	if s.Requests("/redirected") != 0 {
		t.Fatal("redirect followed")
	}
}

func TestFetchRefusesOtherHosts(t *testing.T) {
	s := faketme.New(t)
	c := newClient(s, time.Second)
	for _, url := range []string{s.URL + "/alice", "https://example.com/alice", "https://t.me/c/123", "https://t.me/a/b"} {
		if _, st := c.Fetch(context.Background(), url); st != StatusFailed {
			t.Errorf("%s: %s", url, st)
		}
	}
	if s.Requests("/alice") != 0 || s.Requests("/c/123") != 0 {
		t.Fatal("fetched a refused url")
	}
}

func TestPageURL(t *testing.T) {
	for _, tc := range []struct {
		key, text, want string
		ok              bool
	}{
		{"username:somebot", "@SomeBot", "https://t.me/somebot", true},
		{"username:somebot", "https://telegram.me/SomeBot", "https://t.me/somebot", true},
		{"username:SomeBot", "@SomeBot", "https://t.me/somebot", true},
		{"invite:qSxg1c_Apeo1NGZl", "https://t.me/+qSxg1c_Apeo1NGZl", "https://t.me/+qSxg1c_Apeo1NGZl", true},
		{"invite:AbCd_ef", "https://telegram.me/joinchat/AbCd_ef", "https://t.me/joinchat/AbCd_ef", true},
		{"invite:ab/../x", "t.me/+ab/../x", "", false},
		{"invite:ab?c", "t.me/+ab?c", "", false},
		{"username:a/b", "@a", "", false},
		{"other:x", "x", "", false},
	} {
		got, ok := PageURL(tc.key, tc.text)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: %q %v", tc.key, got, ok)
		}
	}
}

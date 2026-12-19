package llmclient

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestClassifyStatus(t *testing.T) {
	cases := map[int]string{
		301: KindUpstreamError, 302: KindUpstreamError, 307: KindUpstreamError,
		400: KindBadRequest, 402: KindBadRequest, 404: KindBadRequest, 408: KindBadRequest, 413: KindBadRequest, 422: KindBadRequest,
		401: KindInvalidKey, 403: KindInvalidKey,
		429: KindRateLimited, 529: KindRateLimited,
		500: KindUpstreamError, 502: KindUpstreamError, 503: KindUpstreamError,
	}
	for status, want := range cases {
		got, ok := classifyStatus(status)
		if !ok || got != want {
			t.Errorf("classifyStatus(%d) = %q, %v; want %q", status, got, ok, want)
		}
	}
	for _, s := range []int{200, 204, 299} {
		if _, ok := classifyStatus(s); ok {
			t.Errorf("classifyStatus(%d) classified a 2xx", s)
		}
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want time.Duration
	}{
		{"3", 3 * time.Second},
		{" 3 ", 3 * time.Second},
		{"1.5", 1500 * time.Millisecond},
		{"Sat, 19 Dec 2026 12:00:10 GMT", 10 * time.Second},
		{"Saturday, 19-Dec-26 12:00:20 GMT", 20 * time.Second},
		{"-1", 0},
		{"abc", 0},
		{"NaN", 0},
		{"Inf", 0},
		{"", 0},
		{"Sat, 19 Dec 2026 11:00:00 GMT", 0},
		{"100000", 24 * time.Hour},
		{"Mon, 21 Dec 2026 12:00:00 GMT", 24 * time.Hour},
	}
	for _, c := range cases {
		if got := parseRetryAfter(c.in, now); got != c.want {
			t.Errorf("parseRetryAfter(%q) = %v; want %v", c.in, got, c.want)
		}
	}
}

func jsonEcho(key string, escapeHTML bool) string {
	if escapeHTML {
		b, _ := json.Marshal(map[string]string{"auth": "Bearer " + key})
		return string(b)
	}
	b, _ := encodeNoHTML(map[string]string{"auth": "Bearer " + key})
	return string(b)
}

func TestSnippetRedactsEscapedKey(t *testing.T) {
	key := `sk-a"b\c<d>e&f/g`
	bodies := []string{
		"raw " + key,
		jsonEcho(key, true),
		jsonEcho(key, false),
		strings.ReplaceAll(jsonEcho(key, false), "/", `\/`),
		strings.ReplaceAll(jsonEcho(key, true), "/", `\/`),
	}
	for _, body := range bodies {
		s := snippet([]byte(body), key)
		if !strings.Contains(s, redacted) {
			t.Errorf("snippet(%q) = %q; no redaction", body, s)
		}
		for _, part := range []string{"sk-a", "e&f", `e\u0026f`} {
			if strings.Contains(s, part) {
				t.Errorf("snippet(%q) = %q; leaks %q", body, s, part)
			}
		}
	}
}

func TestSnippetKeyAcrossCut(t *testing.T) {
	key := "sk-SECRETSECRETSECRET"
	body := strings.Repeat("x", 490) + key + strings.Repeat("y", 100)
	s := snippet([]byte(body), key)
	if strings.Contains(s, "sk-SEC") {
		t.Fatalf("snippet keeps key prefix: %q", s[480:])
	}
}

func TestSnippetUTF8AndLength(t *testing.T) {
	body := append([]byte("bad \xff\xfe bytes "), []byte(strings.Repeat("中", 300))...)
	s := snippet(body, "")
	if !utf8.ValidString(s) {
		t.Fatal("snippet is not valid UTF-8")
	}
	if len(s) > snippetMax {
		t.Fatalf("snippet length %d > %d", len(s), snippetMax)
	}
	if !strings.Contains(s, "\uFFFD") {
		t.Fatal("invalid bytes not replaced")
	}
}

func TestErrorOmitsSnippet(t *testing.T) {
	e := &Error{Kind: KindBadRequest, Status: 400, Reason: "x", Snippet: "SNIPPET-TEXT"}
	msg := e.Error()
	if strings.Contains(msg, "SNIPPET-TEXT") || !strings.Contains(msg, KindBadRequest) || !strings.Contains(msg, "400") {
		t.Fatalf("Error() = %q", msg)
	}
}

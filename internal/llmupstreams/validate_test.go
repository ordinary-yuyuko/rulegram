package llmupstreams

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	cases := []struct {
		in, want, code string
	}{
		{"  ok name  ", "ok name", ""},
		{"上游", "上游", ""},
		{strings.Repeat("名", 64), strings.Repeat("名", 64), ""},
		{"", "", CodeRequired},
		{"   ", "", CodeRequired},
		{strings.Repeat("a", 65), "", CodeTooLong},
		{"a\nb", "", CodeInvalidChars},
		{"a\x00b", "", CodeInvalidChars},
		{"a\x7fb", "", CodeInvalidChars},
	}
	for _, c := range cases {
		got, code := validName(c.in)
		if got != c.want || code != c.code {
			t.Errorf("validName(%q) = %q, %q; want %q, %q", c.in, got, code, c.want, c.code)
		}
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		in, want, code string
	}{
		{"https://API.Example.com/v1/", "https://api.example.com/v1", ""},
		{"http://a.com", "http://a.com", ""},
		{"https://a.com:8443/x//", "https://a.com:8443/x", ""},
		{"", "", CodeRequired},
		{"ftp://a.com", "", CodeInvalidURL},
		{"/v1", "", CodeInvalidURL},
		{"a.com/v1", "", CodeInvalidURL},
		{"https://", "", CodeInvalidURL},
		{"https://u:p@a.com", "", CodeInvalidURL},
		{"https://a.com/v1?x=1", "", CodeInvalidURL},
		{"https://a.com/v1?", "", CodeInvalidURL},
		{"https://a.com/v1#f", "", CodeInvalidURL},
		{"mailto:a@b.com", "", CodeInvalidURL},
		{"https://a.com/" + strings.Repeat("p", 512), "", CodeTooLong},
	}
	for _, c := range cases {
		got, code := normalizeBaseURL(c.in)
		if got != c.want || code != c.code {
			t.Errorf("normalizeBaseURL(%q) = %q, %q; want %q, %q", c.in, got, code, c.want, c.code)
		}
	}
}

func TestSameHost(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"https://a.com", "https://a.com:443/v1", true},
		{"http://a.com", "http://a.com:80/x", true},
		{"https://a.com", "http://a.com", false},
		{"https://a.com", "https://a.com:8443", false},
		{"https://a.com", "https://b.com", false},
		{"https://A.com/v1", "https://a.com/v2", true},
	}
	for _, c := range cases {
		if got := sameHost(c.a, c.b); got != c.want {
			t.Errorf("sameHost(%q, %q) = %v; want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestDisplayHost(t *testing.T) {
	cases := map[string]string{
		"https://api.example.com/v1":     "https://api.example.com",
		"https://api.example.com:443/v1": "https://api.example.com",
		"http://a.com:8080/x":            "http://a.com:8080",
		"http://a.com:80":                "http://a.com",
	}
	for in, want := range cases {
		if got := displayHost(in); got != want {
			t.Errorf("displayHost(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestValidKey(t *testing.T) {
	cases := []struct {
		in, want, code string
	}{
		{"  sk-abc123  ", "sk-abc123", ""},
		{"!~", "!~", ""},
		{strings.Repeat("k", 4096), strings.Repeat("k", 4096), ""},
		{"", "", CodeRequired},
		{"  \t ", "", CodeRequired},
		{strings.Repeat("k", 4097), "", CodeTooLong},
		{"sk-a\nb", "", CodeInvalidChars},
		{"sk-a\x00b", "", CodeInvalidChars},
		{"sk a", "", CodeInvalidChars},
		{"sk-密钥", "", CodeInvalidChars},
		{"sk-\x7f", "", CodeInvalidChars},
	}
	for _, c := range cases {
		got, code := validKey(c.in)
		if got != c.want || code != c.code {
			t.Errorf("validKey(%q) = %q, %q; want %q, %q", c.in, got, code, c.want, c.code)
		}
	}
}

func TestValidLimit(t *testing.T) {
	for n, want := range map[int]bool{0: false, 1: true, 10: true, 1000: true, 1001: false, -1: false} {
		if got := validLimit(n); got != want {
			t.Errorf("validLimit(%d) = %v; want %v", n, got, want)
		}
	}
}

func TestValidProtocol(t *testing.T) {
	for p, want := range map[string]bool{
		"jev": true, "openai-compatible": true, "anthropic-compatible": true,
		"": false, "openai": false, "JEV": false,
	} {
		if got := validProtocol(p); got != want {
			t.Errorf("validProtocol(%q) = %v; want %v", p, got, want)
		}
	}
}

func TestValidRetry(t *testing.T) {
	i64 := func(v int64) *int64 { return &v }
	in := func(v int) *int { return &v }
	for _, tc := range []struct {
		name string
		r    RetrySettings
		want []FieldError
	}{
		{"empty", RetrySettings{}, nil},
		{"lower bounds", RetrySettings{TimeoutMS: i64(1000), MaxRetries: in(0), RetryBackoffMS: i64(100)}, nil},
		{"upper bounds", RetrySettings{TimeoutMS: i64(120000), MaxRetries: in(5), RetryBackoffMS: i64(30000)}, nil},
		{"timeout low", RetrySettings{TimeoutMS: i64(999)}, []FieldError{{"retry.timeout_ms", CodeOutOfRange}}},
		{"timeout high", RetrySettings{TimeoutMS: i64(120001)}, []FieldError{{"retry.timeout_ms", CodeOutOfRange}}},
		{"retries low", RetrySettings{MaxRetries: in(-1)}, []FieldError{{"retry.max_retries", CodeOutOfRange}}},
		{"retries high", RetrySettings{MaxRetries: in(6)}, []FieldError{{"retry.max_retries", CodeOutOfRange}}},
		{"backoff low", RetrySettings{RetryBackoffMS: i64(99)}, []FieldError{{"retry.retry_backoff_ms", CodeOutOfRange}}},
		{"backoff high", RetrySettings{RetryBackoffMS: i64(30001)}, []FieldError{{"retry.retry_backoff_ms", CodeOutOfRange}}},
		{"all bad", RetrySettings{TimeoutMS: i64(0), MaxRetries: in(9), RetryBackoffMS: i64(0)}, []FieldError{
			{"retry.timeout_ms", CodeOutOfRange}, {"retry.max_retries", CodeOutOfRange}, {"retry.retry_backoff_ms", CodeOutOfRange}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := validRetry(tc.r)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("validRetry = %+v, want %+v", got, tc.want)
			}
		})
	}
}

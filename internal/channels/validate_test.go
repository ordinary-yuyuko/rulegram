package channels

import (
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	cases := []struct {
		in, want, code string
	}{
		{"  ok name  ", "ok name", ""},
		{"渠道", "渠道", ""},
		{strings.Repeat("名", 64), strings.Repeat("名", 64), ""},
		{"", "", codeRequired},
		{"   ", "", codeRequired},
		{strings.Repeat("a", 65), "", codeTooLong},
		{"a\nb", "", codeInvalidChars},
		{"a\x00b", "", codeInvalidChars},
		{"a\x7fb", "", codeInvalidChars},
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
		{"", "", codeRequired},
		{"ftp://a.com", "", codeInvalidURL},
		{"/v1", "", codeInvalidURL},
		{"a.com/v1", "", codeInvalidURL},
		{"https://", "", codeInvalidURL},
		{"https://u:p@a.com", "", codeInvalidURL},
		{"https://a.com/v1?x=1", "", codeInvalidURL},
		{"https://a.com/v1?", "", codeInvalidURL},
		{"https://a.com/v1#f", "", codeInvalidURL},
		{"mailto:a@b.com", "", codeInvalidURL},
		{"https://a.com/" + strings.Repeat("p", 512), "", codeTooLong},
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
		{"", "", codeRequired},
		{"  \t ", "", codeRequired},
		{strings.Repeat("k", 4097), "", codeTooLong},
		{"sk-a\nb", "", codeInvalidChars},
		{"sk-a\x00b", "", codeInvalidChars},
		{"sk a", "", codeInvalidChars},
		{"sk-密钥", "", codeInvalidChars},
		{"sk-\x7f", "", codeInvalidChars},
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

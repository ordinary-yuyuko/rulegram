package channels

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	codeRequired     = "required"
	codeTooLong      = "too_long"
	codeInvalidChars = "invalid_chars"
	codeInvalidURL   = "invalid_url"

	maxNameLen    = 64
	maxBaseURLLen = 512
	maxKeyLen     = 4096
	minLimit      = 1
	maxLimit      = 1000
)

func validName(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", codeRequired
	}
	if !utf8.ValidString(s) {
		return "", codeInvalidChars
	}
	if utf8.RuneCountInString(s) > maxNameLen {
		return "", codeTooLong
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", codeInvalidChars
		}
	}
	return s, ""
}

func normalizeBaseURL(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", codeRequired
	}
	if len(s) > maxBaseURLLen {
		return "", codeTooLong
	}
	u, err := url.Parse(s)
	if err != nil || !u.IsAbs() || u.Opaque != "" {
		return "", codeInvalidURL
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", codeInvalidURL
	}
	if u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return "", codeInvalidURL
	}
	u.Host = strings.ToLower(u.Host)
	out := strings.TrimRight(u.String(), "/")
	if len(out) > maxBaseURLLen {
		return "", codeTooLong
	}
	return out, ""
}

func hostTriple(raw string) (string, string, string, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		port = defaultPort(scheme)
	}
	return scheme, strings.ToLower(u.Hostname()), port, true
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

func sameHost(a, b string) bool {
	as, ah, ap, ok1 := hostTriple(a)
	bs, bh, bp, ok2 := hostTriple(b)
	return ok1 && ok2 && as == bs && ah == bh && ap == bp
}

func displayHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	out := scheme + "://" + strings.ToLower(u.Hostname())
	if p := u.Port(); p != "" && p != defaultPort(scheme) {
		out += ":" + p
	}
	return out
}

func validKey(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", codeRequired
	}
	if len(s) > maxKeyLen {
		return "", codeTooLong
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7E {
			return "", codeInvalidChars
		}
	}
	return s, ""
}

func validLimit(n int) bool {
	return n >= minLimit && n <= maxLimit
}

func validProtocol(p string) bool {
	switch p {
	case store.ProtocolJev, store.ProtocolOpenAI, store.ProtocolAnthropic:
		return true
	}
	return false
}

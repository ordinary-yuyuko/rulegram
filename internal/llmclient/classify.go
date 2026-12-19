package llmclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	KindInvalidKey     = "invalid_key"
	KindBadRequest     = "bad_request"
	KindRateLimited    = "rate_limited"
	KindUpstreamError  = "upstream_error"
	KindTimeoutNetwork = "timeout_network"
	KindUnparseable    = "unparseable"
)

const (
	ReasonTooLarge   = "too_large"
	ReasonNotJSON    = "not_json"
	ReasonWrongShape = "wrong_shape"
	ReasonTruncated  = "truncated"
	ReasonNoOutput   = "no_output"
	ReasonNoToolCall = "no_tool_call"
	ReasonBadAnswers = "bad_answers"
)

const (
	maxRetryAfter = 24 * time.Hour
	snippetMax    = 500
	redacted      = "[redacted]"
)

type Error struct {
	Kind       string
	Status     int
	RetryAfter time.Duration
	TimedOut   bool
	Reason     string
	Snippet    string
}

func (e *Error) Error() string {
	s := "upstream: " + e.Kind
	if e.Status != 0 {
		s += fmt.Sprintf(" (status %d)", e.Status)
	}
	if e.Reason != "" {
		s += ": " + e.Reason
	}
	return s
}

func classifyStatus(status int) (string, bool) {
	switch {
	case status >= 200 && status < 300:
		return "", false
	case status == 401 || status == 403:
		return KindInvalidKey, true
	case status == 429 || status == 529:
		return KindRateLimited, true
	case status >= 400 && status < 500:
		return KindBadRequest, true
	default:
		return KindUpstreamError, true
	}
}

var retrySeconds = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if retrySeconds.MatchString(v) {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0
		}
		if f >= maxRetryAfter.Seconds() {
			return maxRetryAfter
		}
		d = time.Duration(f * float64(time.Second))
	} else {
		t, err := http.ParseTime(v)
		if err != nil {
			return 0
		}
		d = t.Sub(now)
	}
	if d < 0 {
		return 0
	}
	if d > maxRetryAfter {
		return maxRetryAfter
	}
	return d
}

func keySpellings(key string) []string {
	out := []string{key}
	if b, err := json.Marshal(key); err == nil {
		out = append(out, string(b[1:len(b)-1]))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(key); err == nil {
		raw := strings.TrimSuffix(buf.String(), "\n")
		raw = raw[1 : len(raw)-1]
		out = append(out, raw, strings.ReplaceAll(raw, "/", `\/`))
		if b, err := json.Marshal(key); err == nil {
			out = append(out, strings.ReplaceAll(string(b[1:len(b)-1]), "/", `\/`))
		}
	}
	return out
}

// Redact the key from the whole body before truncating: truncating first can cut the key in half
// and leave its first part in the snippet (research R3 W10c).
func snippet(body []byte, key string) string {
	s := string(body)
	if key != "" {
		for _, k := range keySpellings(key) {
			if k != "" {
				s = strings.ReplaceAll(s, k, redacted)
			}
		}
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= snippetMax {
		return s
	}
	cut := snippetMax
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

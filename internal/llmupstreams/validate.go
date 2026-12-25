package llmupstreams

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	maxNameLen    = 64
	maxBaseURLLen = 512
	maxKeyLen     = 4096
	minLimit      = 1
	maxLimit      = 1000
)

func validName(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", CodeRequired
	}
	if !utf8.ValidString(s) {
		return "", CodeInvalidChars
	}
	if utf8.RuneCountInString(s) > maxNameLen {
		return "", CodeTooLong
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", CodeInvalidChars
		}
	}
	return s, ""
}

func normalizeBaseURL(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", CodeRequired
	}
	if len(s) > maxBaseURLLen {
		return "", CodeTooLong
	}
	u, err := url.Parse(s)
	if err != nil || !u.IsAbs() || u.Opaque != "" {
		return "", CodeInvalidURL
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", CodeInvalidURL
	}
	if u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return "", CodeInvalidURL
	}
	u.Host = strings.ToLower(u.Host)
	out := strings.TrimRight(u.String(), "/")
	if len(out) > maxBaseURLLen {
		return "", CodeTooLong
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
		return "", CodeRequired
	}
	if len(s) > maxKeyLen {
		return "", CodeTooLong
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7E {
			return "", CodeInvalidChars
		}
	}
	return s, ""
}

func validLimit(n int) bool {
	return n >= minLimit && n <= maxLimit
}

func validProtocol(p string) bool {
	switch p {
	case store.ProtocolJev, store.ProtocolOpenAI, store.ProtocolAnthropic, store.ProtocolOpenRouterLLM, store.ProtocolOpenRouterDecisions:
		return true
	}
	return false
}

const (
	minTimeoutMS      = 1000
	maxTimeoutMS      = 120000
	minMaxRetries     = 0
	maxMaxRetries     = 5
	minRetryBackoffMS = 100
	maxRetryBackoffMS = 30000
)

func validRetry(r RetrySettings) []FieldError {
	var fe []FieldError
	if v := r.TimeoutMS; v != nil && (*v < minTimeoutMS || *v > maxTimeoutMS) {
		fe = append(fe, FieldError{"retry.timeout_ms", CodeOutOfRange})
	}
	if v := r.MaxRetries; v != nil && (*v < minMaxRetries || *v > maxMaxRetries) {
		fe = append(fe, FieldError{"retry.max_retries", CodeOutOfRange})
	}
	if v := r.RetryBackoffMS; v != nil && (*v < minRetryBackoffMS || *v > maxRetryBackoffMS) {
		fe = append(fe, FieldError{"retry.retry_backoff_ms", CodeOutOfRange})
	}
	return fe
}

const (
	minMaxConcurrency = 1
	maxMaxConcurrency = 100
	minPerMinute      = 1
	maxPerMinute      = 6000
)

func validLimits(l LimitSettings) []FieldError {
	var fe []FieldError
	if v := l.MaxConcurrency; v != nil && (*v < minMaxConcurrency || *v > maxMaxConcurrency) {
		fe = append(fe, FieldError{"limits.max_concurrency", CodeOutOfRange})
	}
	if v := l.PerMinute; v != nil && (*v < minPerMinute || *v > maxPerMinute) {
		fe = append(fe, FieldError{"limits.per_minute", CodeOutOfRange})
	}
	return fe
}

func validQuotaUnit(u string) bool   { return u == QuotaUnitCalls || u == QuotaUnitTokens }
func validQuotaPeriod(p string) bool { return p == QuotaPeriodWeek || p == QuotaPeriodMonth }

func validDefaultQuota(q QuotaSettings) (QuotaSettings, []FieldError) {
	if q.Unit == nil {
		return QuotaSettings{}, nil
	}
	return validQuota(q, "quota.", 0)
}

// minTokens is the lowest limit a limited token kind may have: 0 is allowed for the default quota (every call is
// rejected) but not for a group exception, which says that with limit 0 instead.
func validQuota(q QuotaSettings, prefix string, minTokens int64) (QuotaSettings, []FieldError) {
	var fe []FieldError
	if q.Unit == nil {
		fe = append(fe, FieldError{prefix + "unit", CodeRequired})
	} else if !validQuotaUnit(*q.Unit) {
		fe = append(fe, FieldError{prefix + "unit", CodeNotSupported})
	}
	if q.Period == nil {
		fe = append(fe, FieldError{prefix + "period", CodeRequired})
	} else if !validQuotaPeriod(*q.Period) {
		fe = append(fe, FieldError{prefix + "period", CodeNotSupported})
	}
	if q.Unit != nil && *q.Unit == QuotaUnitTokens {
		q.Limit = nil
		all := true
		for _, f := range []struct {
			name string
			v    *int64
		}{{"input_tokens", q.InputTokens}, {"output_tokens", q.OutputTokens}, {"cache_tokens", q.CacheTokens}} {
			switch {
			case f.v == nil:
				fe = append(fe, FieldError{prefix + f.name, CodeRequired})
				all = false
			case *f.v == QuotaNoLimit:
			case *f.v < minTokens || *f.v > maxQuotaLimit:
				fe = append(fe, FieldError{prefix + f.name, CodeOutOfRange})
				all = false
			default:
				all = false
			}
		}
		if all {
			fe = append(fe, FieldError{strings.TrimSuffix(prefix, "."), CodeAllUnlimited})
		}
		return q, fe
	}
	q.InputTokens, q.OutputTokens, q.CacheTokens = nil, nil, nil
	if q.Limit == nil {
		fe = append(fe, FieldError{prefix + "limit", CodeRequired})
	} else if *q.Limit < 0 || *q.Limit > maxQuotaLimit {
		fe = append(fe, FieldError{prefix + "limit", CodeOutOfRange})
	}
	return q, fe
}

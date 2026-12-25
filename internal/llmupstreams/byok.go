package llmupstreams

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonCustomBaseURLDisabled = "custom_base_url_disabled"

	CodeCustomNotAllowed = "custom_not_allowed"

	maxProxyLen = 512
)

type byokState struct {
	custom bool
	proxy  *url.URL
}

type byokCache struct {
	mu  sync.Mutex
	val byokState
	at  time.Time
	ok  bool
}

func (c *byokCache) invalidate() {
	c.mu.Lock()
	c.ok = false
	c.mu.Unlock()
}

func parseProxy(s string) *url.URL {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil
	}
	return u
}

// Same TTL and same reason as the 程序身份 cache: a decision call must not add a query on SQLite's single
// connection. A read error turns custom base URLs off and keeps no proxy, so nothing goes out unintended.
func (s *Service) byok(ctx context.Context, log *slog.Logger) byokState {
	c := &s.byokCache
	c.mu.Lock()
	defer c.mu.Unlock()
	now := s.o.Clock()
	if c.ok && now.Sub(c.at) < identityTTL && !now.Before(c.at) {
		return c.val
	}
	b, err := store.GetGroupBYOK(ctx, s.o.DB)
	if err != nil {
		log.ErrorContext(ctx, "read group BYOK settings failed", "err", err)
		return byokState{}
	}
	c.val = byokState{custom: b.CustomBaseURL, proxy: parseProxy(b.Proxy)}
	c.at, c.ok = now, true
	return c.val
}

func validProxy(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	if len(s) > maxProxyLen {
		return "", CodeTooLong
	}
	u, err := url.Parse(s)
	if err != nil || !u.IsAbs() || u.Opaque != "" || !llmclient.ProxySchemeSupported(strings.ToLower(u.Scheme)) {
		return "", CodeInvalidURL
	}
	if u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return "", CodeInvalidURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = ""
	return u.String(), ""
}

// The API only ever hands out this form, so a value equal to it in an update means "keep the stored one".
func redactProxy(s string) string {
	u := parseProxy(s)
	if u == nil {
		return s
	}
	return u.Redacted()
}

func groupEndpoint(gc store.GroupLLMUpstream) (protocol, baseURL string) {
	if gc.Template != nil {
		return gc.Template.Protocol, gc.Template.BaseURL
	}
	if gc.Protocol != nil {
		protocol = *gc.Protocol
	}
	if gc.BaseURL != nil {
		baseURL = *gc.BaseURL
	}
	return protocol, baseURL
}

package llmupstreams

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	DefaultIdentityReferer = "https://github.com/madousho-ai/madoumaki"
	DefaultIdentityTitle   = "madoumaki"

	CodeInvalidTitle = "invalid_title"

	maxRefererLen = 256
	maxTitleLen   = 64
	identityTTL   = 30 * time.Second
)

type ProgramIdentity struct {
	Enabled bool
	Referer string
	Title   string
}

func DefaultProgramIdentity() ProgramIdentity {
	return ProgramIdentity{Enabled: true, Referer: DefaultIdentityReferer, Title: DefaultIdentityTitle}
}

type identityCache struct {
	mu  sync.Mutex
	val *llmclient.Identity
	at  time.Time
	ok  bool
}

func (c *identityCache) invalidate() {
	c.mu.Lock()
	c.ok = false
	c.mu.Unlock()
}

func validIdentity(p ProgramIdentity) (ProgramIdentity, []FieldError) {
	var errs []FieldError
	p.Referer = strings.TrimSpace(p.Referer)
	if p.Referer == "" {
		p.Referer = DefaultIdentityReferer
	} else if len(p.Referer) > maxRefererLen {
		errs = append(errs, FieldError{Field: "program_identity.referer", Code: CodeTooLong})
	} else if norm, code := normalizeBaseURL(p.Referer); code != "" {
		errs = append(errs, FieldError{Field: "program_identity.referer", Code: code})
	} else {
		p.Referer = norm
	}
	p.Title = strings.TrimSpace(p.Title)
	if p.Title == "" {
		p.Title = DefaultIdentityTitle
	} else if len(p.Title) > maxTitleLen {
		errs = append(errs, FieldError{Field: "program_identity.title", Code: CodeTooLong})
	} else {
		for i := 0; i < len(p.Title); i++ {
			if p.Title[i] < 0x20 || p.Title[i] > 0x7E {
				errs = append(errs, FieldError{Field: "program_identity.title", Code: CodeInvalidTitle})
				break
			}
		}
	}
	return p, errs
}

func getProgramIdentity(ctx context.Context, s *Service) (ProgramIdentity, *int64, *time.Time, error) {
	v, by, at, err := store.GetProgramIdentity(ctx, s.o.DB)
	if err != nil {
		return ProgramIdentity{}, nil, nil, err
	}
	if v == nil {
		return DefaultProgramIdentity(), nil, nil, nil
	}
	return ProgramIdentity{Enabled: v.Enabled, Referer: v.Referer, Title: v.Title}, by, at, nil
}

// The cache keeps a decision call from adding a query on the single SQLite connection. Only this process's
// SetSettings invalidates it, so other processes pick up a change within identityTTL.
func (s *Service) identity(ctx context.Context, log *slog.Logger) *llmclient.Identity {
	c := &s.idCache
	c.mu.Lock()
	defer c.mu.Unlock()
	now := s.o.Clock()
	if c.ok && now.Sub(c.at) < identityTTL && !now.Before(c.at) {
		return c.val
	}
	p, _, _, err := getProgramIdentity(ctx, s)
	if err != nil {
		log.ErrorContext(ctx, "read program identity failed, using defaults", "err", err)
		d := DefaultProgramIdentity()
		return &llmclient.Identity{Referer: d.Referer, Title: d.Title}
	}
	c.val = nil
	if p.Enabled {
		c.val = &llmclient.Identity{Referer: p.Referer, Title: p.Title}
	}
	c.at, c.ok = now, true
	return c.val
}

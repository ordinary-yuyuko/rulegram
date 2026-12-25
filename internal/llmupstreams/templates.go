package llmupstreams

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type TemplateInput struct {
	Name     string
	Protocol string
	BaseURL  string
}

type TemplateUpdate struct {
	Name    *string
	Enabled *bool
}

type Settings struct {
	GroupLLMUpstreamLimit int
	GroupCustomBaseURL    bool
	// Redacted: a password in the URL comes back as xxxxx.
	GroupProxy      string
	ProgramIdentity ProgramIdentity
	UpdatedBy       *int64
	UpdatedAt       *time.Time
}

type SettingsUpdate struct {
	GroupLLMUpstreamLimit *int
	GroupCustomBaseURL    *bool
	// "" clears the proxy; the redacted form GetSettings returned keeps the stored one.
	GroupProxy      *string
	ProgramIdentity *ProgramIdentity
}

func latest(by1 *int64, at1 *time.Time, by2 *int64, at2 *time.Time) (*int64, *time.Time) {
	if at2 != nil && (at1 == nil || at2.After(*at1)) {
		return by2, at2
	}
	return by1, at1
}

func tplNameTaken(err error) error {
	if errors.Is(err, store.ErrDuplicate) {
		return &OpError{Reason: ReasonNameTaken}
	}
	return err
}

func tplInvalid(fields ...FieldError) *OpError {
	return &OpError{Reason: ReasonInvalidInput, Fields: fields}
}

func (s *Service) ListTemplates(ctx context.Context) ([]store.TemplateRow, error) {
	return store.ListTemplates(ctx, s.o.DB)
}

func (s *Service) CreateTemplate(ctx context.Context, by int64, in TemplateInput) (*store.TemplateRow, error) {
	var fe []FieldError
	name, code := validName(in.Name)
	if code != "" {
		fe = append(fe, FieldError{Field: "name", Code: code})
	}
	if in.Protocol == "" {
		fe = append(fe, FieldError{Field: "protocol", Code: CodeRequired})
	} else if !validProtocol(in.Protocol) {
		fe = append(fe, FieldError{Field: "protocol", Code: CodeNotSupported})
	}
	baseURL, code := normalizeBaseURL(in.BaseURL)
	if code != "" {
		fe = append(fe, FieldError{Field: "base_url", Code: code})
	}
	if len(fe) > 0 {
		return nil, tplInvalid(fe...)
	}
	now := s.o.Clock()
	t := store.LLMUpstreamTemplate{
		Name: name, Protocol: in.Protocol, BaseURL: baseURL, Enabled: true,
		CreatedBy: by, UpdatedBy: by, CreatedAt: now, UpdatedAt: now,
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.CreateTemplate(ctx, tx, &t)
	})
	if err != nil {
		return nil, tplNameTaken(err)
	}
	return &store.TemplateRow{LLMUpstreamTemplate: t}, nil
}

func (s *Service) UpdateTemplate(ctx context.Context, by int64, id int64, in TemplateUpdate) (*store.TemplateRow, error) {
	var name string
	if in.Name != nil {
		n, code := validName(*in.Name)
		if code != "" {
			return nil, tplInvalid(FieldError{Field: "name", Code: code})
		}
		name = n
	}
	var row store.TemplateRow
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t, err := store.LockTemplate(ctx, tx, id)
		if err != nil {
			return err
		}
		fields := []string{"updated_by", "updated_at"}
		if in.Name != nil {
			t.Name = name
			fields = append(fields, "name")
		}
		if in.Enabled != nil {
			t.Enabled = *in.Enabled
			fields = append(fields, "enabled")
		}
		t.UpdatedBy = by
		t.UpdatedAt = s.o.Clock()
		if err := store.UpdateTemplate(ctx, tx, t, fields...); err != nil {
			return err
		}
		_, groups, err := store.CountGroupLLMUpstreamsOfTemplate(ctx, tx, id)
		if err != nil {
			return err
		}
		row = store.TemplateRow{LLMUpstreamTemplate: *t, GroupCount: groups}
		return nil
	})
	if err != nil {
		return nil, tplNameTaken(err)
	}
	return &row, nil
}

func (s *Service) DeleteTemplate(ctx context.Context, by int64, id int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the row and count ourselves: neither database's FK violation on delete is
		// translated by GORM, so ON DELETE RESTRICT is only a last line of defence (research R10).
		if _, err := store.LockTemplate(ctx, tx, id); err != nil {
			return err
		}
		_, groups, err := store.CountGroupLLMUpstreamsOfTemplate(ctx, tx, id)
		if err != nil {
			return err
		}
		if groups > 0 {
			return &OpError{Reason: ReasonTemplateInUse, Msg: fmt.Sprintf("template is used by group LLM upstreams in %d group(s)", groups)}
		}
		return store.DeleteTemplate(ctx, tx, id)
	})
}

func (s *Service) GetSettings(ctx context.Context) (Settings, error) {
	limit, by, at, err := store.GetGroupLLMUpstreamLimit(ctx, s.o.DB)
	if err != nil {
		return Settings{}, err
	}
	id, idBy, idAt, err := getProgramIdentity(ctx, s)
	if err != nil {
		return Settings{}, err
	}
	b, err := store.GetGroupBYOK(ctx, s.o.DB)
	if err != nil {
		return Settings{}, err
	}
	by, at = latest(by, at, idBy, idAt)
	by, at = latest(by, at, b.UpdatedBy, b.UpdatedAt)
	return Settings{
		GroupLLMUpstreamLimit: limit, GroupCustomBaseURL: b.CustomBaseURL, GroupProxy: redactProxy(b.Proxy),
		ProgramIdentity: id, UpdatedBy: by, UpdatedAt: at,
	}, nil
}

func (s *Service) SetSettings(ctx context.Context, by int64, u SettingsUpdate) (Settings, error) {
	var errs []FieldError
	if u.GroupLLMUpstreamLimit != nil && !validLimit(*u.GroupLLMUpstreamLimit) {
		errs = append(errs, FieldError{Field: "group_llm_upstream_limit", Code: CodeOutOfRange})
	}
	var proxy string
	if u.GroupProxy != nil {
		cur, err := store.GetGroupBYOK(ctx, s.o.DB)
		if err != nil {
			return Settings{}, err
		}
		if cur.Proxy != "" && strings.TrimSpace(*u.GroupProxy) == redactProxy(cur.Proxy) {
			u.GroupProxy = nil
		} else {
			var code string
			if proxy, code = validProxy(*u.GroupProxy); code != "" {
				errs = append(errs, FieldError{Field: "group_proxy", Code: code})
			}
		}
	}
	var id ProgramIdentity
	if u.ProgramIdentity != nil {
		var idErrs []FieldError
		id, idErrs = validIdentity(*u.ProgramIdentity)
		errs = append(errs, idErrs...)
	}
	if len(errs) > 0 {
		return Settings{}, tplInvalid(errs...)
	}
	now := s.o.Clock()
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if u.GroupLLMUpstreamLimit != nil {
			if err := store.SetGroupLLMUpstreamLimit(ctx, tx, *u.GroupLLMUpstreamLimit, by, now); err != nil {
				return err
			}
		}
		if u.GroupCustomBaseURL != nil {
			if err := store.SetGroupCustomBaseURL(ctx, tx, *u.GroupCustomBaseURL, by, now); err != nil {
				return err
			}
		}
		if u.GroupProxy != nil {
			if err := store.SetGroupProxy(ctx, tx, proxy, by, now); err != nil {
				return err
			}
		}
		if u.ProgramIdentity != nil {
			return store.SetProgramIdentity(ctx, tx, store.ProgramIdentity{Enabled: id.Enabled, Referer: id.Referer, Title: id.Title}, by, now)
		}
		return nil
	})
	if err != nil {
		return Settings{}, err
	}
	if u.ProgramIdentity != nil {
		s.idCache.invalidate()
	}
	if u.GroupCustomBaseURL != nil || u.GroupProxy != nil {
		s.byokCache.invalidate()
	}
	return s.GetSettings(ctx)
}

func (s *Service) Actors(ctx context.Context, ids ...int64) (func(int64) Actor, error) {
	return s.actors(ctx, ids...)
}

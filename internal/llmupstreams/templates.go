package llmupstreams

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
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
	UpdatedBy             *int64
	UpdatedAt             *time.Time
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
	return Settings{GroupLLMUpstreamLimit: limit, UpdatedBy: by, UpdatedAt: at}, nil
}

func (s *Service) SetSettings(ctx context.Context, by int64, limit int) (Settings, error) {
	if !validLimit(limit) {
		return Settings{}, tplInvalid(FieldError{Field: "group_llm_upstream_limit", Code: CodeOutOfRange})
	}
	now := s.o.Clock()
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.SetGroupLLMUpstreamLimit(ctx, tx, limit, by, now)
	})
	if err != nil {
		return Settings{}, err
	}
	return Settings{GroupLLMUpstreamLimit: limit, UpdatedBy: &by, UpdatedAt: &now}, nil
}

func (s *Service) Actors(ctx context.Context, ids ...int64) (func(int64) Actor, error) {
	return s.actors(ctx, ids...)
}

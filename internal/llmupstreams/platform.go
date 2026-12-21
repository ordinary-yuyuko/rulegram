package llmupstreams

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type Actor struct {
	TelegramID  int64
	DisplayName *string
}

type PresetView struct {
	ID          int64
	DisplayName string
	ModelID     string
	ExtraParams string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type LLMUpstreamView struct {
	ID          int64
	Name        string
	Protocol    string
	BaseURL     string
	Enabled     bool
	AllowImages bool
	HasKey      bool
	KeyLast4    *string
	PresetCount int64
	CreatedBy   Actor
	UpdatedBy   Actor
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Presets     []PresetView
	Retry       RetrySettings
	Limits      LimitSettings
	Quota       QuotaSettings
	Effective   Effective
	Warnings    []string
}

type CreateLLMUpstreamInput struct {
	Name        string
	Protocol    string
	BaseURL     string
	Key         *string
	AllowImages bool
	Retry       *RetrySettings
	Limits      *LimitSettings
	Quota       *QuotaSettings
}

type UpdateLLMUpstreamInput struct {
	Name            *string
	BaseURL         *string
	Enabled         *bool
	AllowImages     *bool
	Key             *string
	Retry           *RetrySettings
	Limits          *LimitSettings
	Quota           *QuotaSettings
	ConfirmClearKey bool
}

func (s *Service) actors(ctx context.Context, ids ...int64) (func(int64) Actor, error) {
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, ids)
	if err != nil {
		return nil, err
	}
	return func(id int64) Actor {
		a := Actor{TelegramID: id}
		if n, ok := names[id]; ok {
			a.DisplayName = &n
		}
		return a
	}, nil
}

func (s *Service) llmUpstreamView(c store.LLMUpstream, presetCount int64, actor func(int64) Actor) LLMUpstreamView {
	retry := platformRetry(c)
	eff, warn := s.retryView(retry)
	return LLMUpstreamView{
		ID:          c.ID,
		Name:        c.Name,
		Protocol:    c.Protocol,
		BaseURL:     c.BaseURL,
		Enabled:     c.Enabled,
		AllowImages: c.AllowImages,
		HasKey:      len(c.KeyCiphertext) > 0,
		KeyLast4:    c.KeyLast4,
		PresetCount: presetCount,
		CreatedBy:   actor(c.CreatedBy),
		UpdatedBy:   actor(c.UpdatedBy),
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   c.UpdatedAt,
		Retry:       retry,
		Limits:      platformLimits(c),
		Quota:       QuotaSettings{Unit: c.QuotaUnit, Period: c.QuotaPeriod, Limit: c.QuotaLimit, InputTokens: c.QuotaInputTokens, OutputTokens: c.QuotaOutputTokens, CacheTokens: c.QuotaCacheTokens},
		Effective:   eff,
		Warnings:    warn,
	}
}

func platformRetry(c store.LLMUpstream) RetrySettings {
	return RetrySettings{TimeoutMS: c.TimeoutMS, MaxRetries: c.MaxRetries, RetryBackoffMS: c.RetryBackoffMS}
}

func setPlatformRetry(c *store.LLMUpstream, r RetrySettings) []string {
	c.TimeoutMS, c.MaxRetries, c.RetryBackoffMS = r.TimeoutMS, r.MaxRetries, r.RetryBackoffMS
	return []string{"timeout_ms", "max_retries", "retry_backoff_ms"}
}

func platformLimits(c store.LLMUpstream) LimitSettings {
	return LimitSettings{MaxConcurrency: c.MaxConcurrency, PerMinute: c.PerMinute}
}

func setPlatformLimits(c *store.LLMUpstream, l LimitSettings) []string {
	c.MaxConcurrency, c.PerMinute = l.MaxConcurrency, l.PerMinute
	return []string{"max_concurrency", "per_minute"}
}

func setPlatformQuota(c *store.LLMUpstream, q QuotaSettings) []string {
	c.QuotaUnit, c.QuotaPeriod, c.QuotaLimit = q.Unit, q.Period, q.Limit
	c.QuotaInputTokens, c.QuotaOutputTokens, c.QuotaCacheTokens = q.InputTokens, q.OutputTokens, q.CacheTokens
	return []string{"quota_unit", "quota_period", "quota_limit", "quota_input_tokens", "quota_output_tokens", "quota_cache_tokens"}
}

func presetView(m store.LLMUpstreamPreset) PresetView {
	return PresetView{
		ID:          m.ID,
		DisplayName: m.DisplayName,
		ModelID:     m.ModelID,
		ExtraParams: m.ExtraParams,
		CreatedAt:   m.CreatedAt,
		UpdatedAt:   m.UpdatedAt,
	}
}

func (s *Service) ListLLMUpstreams(ctx context.Context) ([]LLMUpstreamView, error) {
	rows, err := store.ListLLMUpstreams(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.CreatedBy, r.UpdatedBy)
	}
	actor, err := s.actors(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]LLMUpstreamView, len(rows))
	for i, r := range rows {
		out[i] = s.llmUpstreamView(r.LLMUpstream, r.PresetCount, actor)
	}
	return out, nil
}

func (s *Service) GetLLMUpstream(ctx context.Context, id int64) (*LLMUpstreamView, error) {
	c, err := store.GetLLMUpstream(ctx, s.o.DB, id)
	if err != nil {
		return nil, err
	}
	models, err := store.ListLLMUpstreamPresets(ctx, s.o.DB, id)
	if err != nil {
		return nil, err
	}
	actor, err := s.actors(ctx, c.CreatedBy, c.UpdatedBy)
	if err != nil {
		return nil, err
	}
	v := s.llmUpstreamView(*c, int64(len(models)), actor)
	v.Presets = make([]PresetView, len(models))
	for i, m := range models {
		v.Presets[i] = presetView(m)
	}
	return &v, nil
}

func invalid(fields []FieldError) error {
	if len(fields) == 0 {
		return nil
	}
	return &OpError{Reason: ReasonInvalidInput, Fields: fields}
}

func nameTaken(err error) error {
	if errors.Is(err, store.ErrDuplicate) {
		return &OpError{Reason: ReasonNameTaken}
	}
	return err
}

func (s *Service) sealLLMUpstreamKey(c *store.LLMUpstream, key string) {
	c.KeyCiphertext = s.o.Key.Seal(secrets.LLMUpstreamOwner(c.ID), []byte(key))
	c.KeyLast4 = secrets.Last4(key)
}

func (s *Service) CreateLLMUpstream(ctx context.Context, by int64, in CreateLLMUpstreamInput) (*LLMUpstreamView, error) {
	var fields []FieldError
	name, code := validName(in.Name)
	if code != "" {
		fields = append(fields, FieldError{"name", code})
	}
	if in.Protocol == "" {
		fields = append(fields, FieldError{"protocol", CodeRequired})
	} else if !validProtocol(in.Protocol) {
		fields = append(fields, FieldError{"protocol", CodeNotSupported})
	}
	baseURL, code := normalizeBaseURL(in.BaseURL)
	if code != "" {
		fields = append(fields, FieldError{"base_url", code})
	}
	var key string
	if in.Key != nil {
		if key, code = validKey(*in.Key); code != "" {
			fields = append(fields, FieldError{"key", code})
		}
	}
	if in.Retry != nil {
		fields = append(fields, validRetry(*in.Retry)...)
	}
	if in.Limits != nil {
		fields = append(fields, validLimits(*in.Limits)...)
	}
	var quota QuotaSettings
	if in.Quota != nil {
		var fe []FieldError
		quota, fe = validDefaultQuota(*in.Quota)
		fields = append(fields, fe...)
	}
	if err := invalid(fields); err != nil {
		return nil, err
	}
	now := s.o.Clock()
	c := store.LLMUpstream{
		Name: name, Protocol: in.Protocol, BaseURL: baseURL, Enabled: true, AllowImages: in.AllowImages,
		CreatedBy: by, UpdatedBy: by, CreatedAt: now, UpdatedAt: now,
	}
	if in.Retry != nil {
		setPlatformRetry(&c, *in.Retry)
	}
	if in.Limits != nil {
		setPlatformLimits(&c, *in.Limits)
	}
	if in.Quota != nil {
		setPlatformQuota(&c, quota)
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.CreateLLMUpstream(ctx, tx, &c); err != nil {
			return nameTaken(err)
		}
		if in.Key == nil {
			return nil
		}
		s.sealLLMUpstreamKey(&c, key)
		return store.UpdateLLMUpstream(ctx, tx, &c, "key_ciphertext", "key_last4")
	})
	if err != nil {
		return nil, err
	}
	return s.GetLLMUpstream(ctx, c.ID)
}

func (s *Service) UpdateLLMUpstream(ctx context.Context, by, id int64, in UpdateLLMUpstreamInput) (*LLMUpstreamView, error) {
	var fields []FieldError
	var name, baseURL, key, code string
	if in.Name != nil {
		if name, code = validName(*in.Name); code != "" {
			fields = append(fields, FieldError{"name", code})
		}
	}
	if in.BaseURL != nil {
		if baseURL, code = normalizeBaseURL(*in.BaseURL); code != "" {
			fields = append(fields, FieldError{"base_url", code})
		}
	}
	if in.Key != nil {
		if key, code = validKey(*in.Key); code != "" {
			fields = append(fields, FieldError{"key", code})
		}
	}
	if in.Retry != nil {
		fields = append(fields, validRetry(*in.Retry)...)
	}
	if in.Limits != nil {
		fields = append(fields, validLimits(*in.Limits)...)
	}
	var quota QuotaSettings
	if in.Quota != nil {
		var fe []FieldError
		quota, fe = validDefaultQuota(*in.Quota)
		fields = append(fields, fe...)
	}
	if err := invalid(fields); err != nil {
		return nil, err
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		c, err := store.LockLLMUpstream(ctx, tx, id)
		if err != nil {
			return err
		}
		var cols []string
		if in.Name != nil {
			c.Name = name
			cols = append(cols, "name")
		}
		if in.BaseURL != nil {
			if len(c.KeyCiphertext) > 0 && !sameHost(c.BaseURL, baseURL) {
				if !in.ConfirmClearKey {
					return &OpError{Reason: ReasonKeyWillBeCleared, Msg: displayHost(c.BaseURL) + " -> " + displayHost(baseURL)}
				}
				c.KeyCiphertext = nil
				c.KeyLast4 = nil
				cols = append(cols, "key_ciphertext", "key_last4")
			}
			c.BaseURL = baseURL
			cols = append(cols, "base_url")
		}
		if in.Enabled != nil {
			c.Enabled = *in.Enabled
			cols = append(cols, "enabled")
		}
		if in.AllowImages != nil {
			c.AllowImages = *in.AllowImages
			cols = append(cols, "allow_images")
		}
		if in.Key != nil {
			s.sealLLMUpstreamKey(c, key)
			cols = append(cols, "key_ciphertext", "key_last4")
		}
		if in.Retry != nil {
			cols = append(cols, setPlatformRetry(c, *in.Retry)...)
		}
		if in.Limits != nil {
			cols = append(cols, setPlatformLimits(c, *in.Limits)...)
		}
		if in.Quota != nil {
			cols = append(cols, setPlatformQuota(c, quota)...)
		}
		if len(cols) == 0 {
			return nil
		}
		c.Rev++
		c.UpdatedBy = by
		c.UpdatedAt = s.o.Clock()
		cols = append(cols, "rev", "updated_by", "updated_at")
		return nameTaken(store.UpdateLLMUpstream(ctx, tx, c, cols...))
	})
	if err != nil {
		return nil, err
	}
	return s.GetLLMUpstream(ctx, id)
}

// Deliberately no in-use check against blueprint nodes: a node whose platform LLM upstream
// is gone fails at run time with llm_upstream_not_found.
func (s *Service) DeleteLLMUpstream(ctx context.Context, id int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.DeleteLLMUpstream(ctx, tx, id)
	})
}

func (s *Service) DeleteLLMUpstreamKey(ctx context.Context, by, id int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		c, err := store.LockLLMUpstream(ctx, tx, id)
		if err != nil {
			return err
		}
		c.KeyCiphertext = nil
		c.KeyLast4 = nil
		c.Rev++
		c.UpdatedBy = by
		c.UpdatedAt = s.o.Clock()
		return store.UpdateLLMUpstream(ctx, tx, c, "key_ciphertext", "key_last4", "rev", "updated_by", "updated_at")
	})
}

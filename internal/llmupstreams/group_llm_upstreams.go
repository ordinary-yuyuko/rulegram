package llmupstreams

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type CreateGroupLLMUpstreamInput struct {
	// 0 with Protocol and BaseURL set builds one without a template, when Root allows it.
	TemplateID  int64
	Protocol    string
	BaseURL     string
	Name        string
	Key         string
	AllowImages bool
	Retry       *RetrySettings
}

type UpdateGroupLLMUpstreamInput struct {
	Name        *string
	Key         *string
	BaseURL     *string
	AllowImages *bool
	Retry       *RetrySettings
}

type GroupPresetView struct {
	ID          int64
	DisplayName string
	ModelID     string
}

type GroupPlatformLLMUpstreamView struct {
	ID             int64
	Name           string
	Protocol       string
	AllowImages    bool
	Usable         bool
	UnusableReason *string
	Presets        []GroupPresetView
}

type GroupTemplateView struct {
	ID       int64
	Name     string
	Protocol string
	Host     string
}

type TemplateRef struct {
	ID   int64
	Name string
}

type GroupLLMUpstreamView struct {
	ID   int64
	Name string
	// nil for one the group built with its own base URL.
	Template *TemplateRef
	Protocol string
	Host     string
	// Only set when Template is nil: the group wrote this address itself.
	BaseURL        *string
	KeyLast4       *string
	AllowImages    bool
	Usable         bool
	UnusableReason *string
	CreatedBy      Actor
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Retry          RetrySettings
	Effective      Effective
	Warnings       []string
}

type GroupLLMUpstreamsView struct {
	PlatformLLMUpstreams  []GroupPlatformLLMUpstreamView
	Templates             []GroupTemplateView
	GroupLLMUpstreams     []GroupLLMUpstreamView
	GroupLLMUpstreamCount int
	GroupLLMUpstreamLimit int
	CustomBaseURL         bool
	Delegation            bool
}

func reasonPtr(r string) *string {
	if r == "" {
		return nil
	}
	return &r
}

func templateUnavailable() *OpError {
	return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "template_id", Code: CodeTemplateUnavailable}}}
}

func groupLLMUpstreamErr(err error) error {
	switch {
	case errors.Is(err, store.ErrDuplicate):
		return &OpError{Reason: ReasonNameTaken}
	case errors.Is(err, store.ErrForeignKey):
		return templateUnavailable()
	}
	return err
}

func (s *Service) groupLLMUpstreamView(ctx context.Context, gc store.GroupLLMUpstream) (GroupLLMUpstreamView, error) {
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, []int64{gc.CreatedBy})
	if err != nil {
		return GroupLLMUpstreamView{}, err
	}
	b, err := store.GetGroupBYOK(ctx, s.o.DB)
	if err != nil {
		return GroupLLMUpstreamView{}, err
	}
	return s.buildGroupLLMUpstreamView(gc, names, b.CustomBaseURL), nil
}

func (s *Service) buildGroupLLMUpstreamView(gc store.GroupLLMUpstream, names map[int64]string, customAllowed bool) GroupLLMUpstreamView {
	_, usable, reason := ResolveGroup(gc, gc.GroupID, customAllowed)
	retry := groupRetry(gc)
	eff, warn := s.retryView(retry)
	by := Actor{TelegramID: gc.CreatedBy}
	if n, ok := names[gc.CreatedBy]; ok {
		by.DisplayName = &n
	}
	protocol, baseURL := groupEndpoint(gc)
	v := GroupLLMUpstreamView{
		ID:             gc.ID,
		Name:           gc.Name,
		Protocol:       protocol,
		Host:           displayHost(baseURL),
		KeyLast4:       gc.KeyLast4,
		AllowImages:    gc.AllowImages,
		Usable:         usable,
		UnusableReason: reasonPtr(reason),
		CreatedBy:      by,
		CreatedAt:      gc.CreatedAt,
		UpdatedAt:      gc.UpdatedAt,
		Retry:          retry,
		Effective:      eff,
		Warnings:       warn,
	}
	if gc.Template != nil {
		v.Template = &TemplateRef{ID: gc.Template.ID, Name: gc.Template.Name}
	} else {
		v.BaseURL = &baseURL
	}
	return v
}

func groupRetry(gc store.GroupLLMUpstream) RetrySettings {
	return RetrySettings{TimeoutMS: gc.TimeoutMS, MaxRetries: gc.MaxRetries, RetryBackoffMS: gc.RetryBackoffMS}
}

func setGroupRetry(gc *store.GroupLLMUpstream, r RetrySettings) []string {
	gc.TimeoutMS, gc.MaxRetries, gc.RetryBackoffMS = r.TimeoutMS, r.MaxRetries, r.RetryBackoffMS
	return []string{"timeout_ms", "max_retries", "retry_backoff_ms"}
}

func (s *Service) CreateGroupLLMUpstream(ctx context.Context, by, groupID int64, in CreateGroupLLMUpstreamInput) (*GroupLLMUpstreamView, error) {
	var fe []FieldError
	name, code := validName(in.Name)
	if code != "" {
		fe = append(fe, FieldError{Field: "name", Code: code})
	}
	key, code := validKey(in.Key)
	if code != "" {
		fe = append(fe, FieldError{Field: "key", Code: code})
	}
	if in.Retry != nil {
		fe = append(fe, validRetry(*in.Retry)...)
	}
	custom := in.TemplateID == 0
	var baseURL string
	if custom {
		if in.Protocol == "" {
			fe = append(fe, FieldError{Field: "protocol", Code: CodeRequired})
		} else if !validProtocol(in.Protocol) {
			fe = append(fe, FieldError{Field: "protocol", Code: CodeNotSupported})
		}
		if baseURL, code = normalizeBaseURL(in.BaseURL); code != "" {
			fe = append(fe, FieldError{Field: "base_url", Code: code})
		}
	} else if in.Protocol != "" || in.BaseURL != "" {
		fe = append(fe, FieldError{Field: "base_url", Code: CodeNotSupported})
	}
	if len(fe) > 0 {
		return nil, &OpError{Reason: ReasonInvalidInput, Fields: fe}
	}
	var id int64
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the group row first: without it concurrent creates on PostgreSQL all see the
		// same count and overshoot the limit (research R15).
		g, err := store.LockGroupByID(ctx, tx, groupID)
		if err != nil {
			return err
		}
		now := s.o.Clock()
		gc := store.GroupLLMUpstream{
			GroupID: groupID, Name: name, AllowImages: in.AllowImages,
			CreatedBy: by, UpdatedBy: by, CreatedAt: now, UpdatedAt: now,
		}
		if custom {
			b, err := store.GetGroupBYOK(ctx, tx)
			if err != nil {
				return err
			}
			if !b.CustomBaseURL {
				return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "base_url", Code: CodeCustomNotAllowed}}}
			}
			gc.Protocol, gc.BaseURL = &in.Protocol, &baseURL
		} else {
			tpl, err := store.GetTemplate(ctx, tx, in.TemplateID)
			if errors.Is(err, store.ErrNotFound) || (err == nil && !tpl.Enabled) {
				return templateUnavailable()
			}
			if err != nil {
				return err
			}
			gc.TemplateID = &tpl.ID
		}
		limit, _, err := effectiveGroupLimit(ctx, tx, g)
		if err != nil {
			return err
		}
		n, err := store.CountGroupLLMUpstreams(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return &OpError{Reason: ReasonLimitReached, Msg: fmt.Sprintf("group LLM upstream limit is %d", limit)}
		}
		if in.Retry != nil {
			setGroupRetry(&gc, *in.Retry)
		}
		// Insert a placeholder first and seal afterwards: the ciphertext's owner contains the
		// row id, which only exists after the insert (research R2).
		if err := store.CreateGroupLLMUpstream(ctx, tx, &gc); err != nil {
			return err
		}
		ct := s.o.Key.Seal(secrets.GroupLLMUpstreamOwner(gc.ID), []byte(key))
		id = gc.ID
		return store.SetGroupLLMUpstreamKey(ctx, tx, gc.ID, ct, secrets.Last4(key))
	})
	if err != nil {
		return nil, groupLLMUpstreamErr(err)
	}
	return s.getGroupLLMUpstreamView(ctx, groupID, id)
}

func (s *Service) getGroupLLMUpstreamView(ctx context.Context, groupID, id int64) (*GroupLLMUpstreamView, error) {
	gc, err := store.GetGroupLLMUpstream(ctx, s.o.DB, groupID, id)
	if err != nil {
		return nil, err
	}
	v, err := s.groupLLMUpstreamView(ctx, *gc)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) UpdateGroupLLMUpstream(ctx context.Context, by, groupID, id int64, in UpdateGroupLLMUpstreamInput) (*GroupLLMUpstreamView, error) {
	var fe []FieldError
	var name, key string
	if in.Name != nil {
		var code string
		if name, code = validName(*in.Name); code != "" {
			fe = append(fe, FieldError{Field: "name", Code: code})
		}
	}
	if in.Key != nil {
		var code string
		if key, code = validKey(*in.Key); code != "" {
			fe = append(fe, FieldError{Field: "key", Code: code})
		}
	}
	if in.Retry != nil {
		fe = append(fe, validRetry(*in.Retry)...)
	}
	var baseURL string
	if in.BaseURL != nil {
		var code string
		if baseURL, code = normalizeBaseURL(*in.BaseURL); code != "" {
			fe = append(fe, FieldError{Field: "base_url", Code: code})
		}
	}
	if len(fe) > 0 {
		return nil, &OpError{Reason: ReasonInvalidInput, Fields: fe}
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gc, err := store.GetGroupLLMUpstream(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		fields := []string{"updated_by", "updated_at"}
		if in.BaseURL != nil {
			if gc.Template != nil {
				return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "base_url", Code: CodeNotSupported}}}
			}
			b, err := store.GetGroupBYOK(ctx, tx)
			if err != nil {
				return err
			}
			if !b.CustomBaseURL {
				return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "base_url", Code: CodeCustomNotAllowed}}}
			}
			gc.BaseURL = &baseURL
			fields = append(fields, "base_url")
		}
		if in.Name != nil {
			gc.Name = name
			fields = append(fields, "name")
		}
		if in.Key != nil {
			gc.KeyCiphertext = s.o.Key.Seal(secrets.GroupLLMUpstreamOwner(id), []byte(key))
			gc.KeyLast4 = secrets.Last4(key)
			fields = append(fields, "key_ciphertext", "key_last4")
		}
		if in.AllowImages != nil {
			gc.AllowImages = *in.AllowImages
			fields = append(fields, "allow_images")
		}
		if in.Retry != nil {
			fields = append(fields, setGroupRetry(gc, *in.Retry)...)
		}
		gc.UpdatedBy = by
		gc.UpdatedAt = s.o.Clock()
		return store.UpdateGroupLLMUpstream(ctx, tx, gc, fields...)
	})
	if err != nil {
		return nil, groupLLMUpstreamErr(err)
	}
	return s.getGroupLLMUpstreamView(ctx, groupID, id)
}

func (s *Service) DeleteGroupLLMUpstream(ctx context.Context, groupID, id int64) error {
	if _, err := store.GetGroupLLMUpstream(ctx, s.o.DB, groupID, id); err != nil {
		return err
	}
	refs, err := s.o.NodeUsage.GroupLLMUpstreamUsers(ctx, groupID, id)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return inUseError(refs)
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.DeleteGroupLLMUpstream(ctx, tx, groupID, id)
	})
}

func (s *Service) ListForGroup(ctx context.Context, groupID int64) (GroupLLMUpstreamsView, error) {
	var g store.Group
	if err := s.o.DB.WithContext(ctx).Take(&g, groupID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return GroupLLMUpstreamsView{}, store.ErrNotFound
		}
		return GroupLLMUpstreamsView{}, err
	}
	out := GroupLLMUpstreamsView{
		PlatformLLMUpstreams: []GroupPlatformLLMUpstreamView{},
		Templates:            []GroupTemplateView{},
		GroupLLMUpstreams:    []GroupLLMUpstreamView{},
		Delegation:           g.LLMUpstreamDelegation,
	}
	chans, err := store.ListLLMUpstreams(ctx, s.o.DB)
	if err != nil {
		return out, err
	}
	exs, err := store.ListGroupQuotasOfGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return out, err
	}
	exOf := make(map[int64]*store.LLMUpstreamGroupQuota, len(exs))
	for i := range exs {
		exOf[exs[i].LLMUpstreamID] = &exs[i]
	}
	for _, c := range chans {
		presets, err := store.ListLLMUpstreamPresets(ctx, s.o.DB, c.ID)
		if err != nil {
			return out, err
		}
		usable, reason := ResolvePlatform(c.LLMUpstream, len(presets), exOf[c.ID])
		v := GroupPlatformLLMUpstreamView{ID: c.ID, Name: c.Name, Protocol: c.Protocol, AllowImages: c.AllowImages, Usable: usable, UnusableReason: reasonPtr(reason), Presets: []GroupPresetView{}}
		for _, p := range presets {
			v.Presets = append(v.Presets, GroupPresetView{ID: p.ID, DisplayName: p.DisplayName, ModelID: p.ModelID})
		}
		out.PlatformLLMUpstreams = append(out.PlatformLLMUpstreams, v)
	}
	tpls, err := store.ListTemplates(ctx, s.o.DB)
	if err != nil {
		return out, err
	}
	for _, t := range tpls {
		if t.Enabled {
			out.Templates = append(out.Templates, GroupTemplateView{ID: t.ID, Name: t.Name, Protocol: t.Protocol, Host: displayHost(t.BaseURL)})
		}
	}
	gcs, err := store.ListGroupLLMUpstreams(ctx, s.o.DB, groupID)
	if err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(gcs))
	for _, gc := range gcs {
		ids = append(ids, gc.CreatedBy)
	}
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, ids)
	if err != nil {
		return out, err
	}
	b, err := store.GetGroupBYOK(ctx, s.o.DB)
	if err != nil {
		return out, err
	}
	out.CustomBaseURL = b.CustomBaseURL
	for _, gc := range gcs {
		out.GroupLLMUpstreams = append(out.GroupLLMUpstreams, s.buildGroupLLMUpstreamView(gc, names, b.CustomBaseURL))
	}
	out.GroupLLMUpstreamCount = len(gcs)
	if out.GroupLLMUpstreamLimit, _, err = effectiveGroupLimit(ctx, s.o.DB, &g); err != nil {
		return out, err
	}
	return out, nil
}

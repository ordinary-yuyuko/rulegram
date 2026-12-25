package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type LLMUpstreamPreset struct {
	ID          int64     `json:"id"`
	DisplayName string    `json:"display_name"`
	ModelID     string    `json:"model_id"`
	ExtraParams string    `json:"extra_params"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type PlatformLLMUpstream struct {
	ID          int64                `json:"id"`
	Name        string               `json:"name"`
	Protocol    string               `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	BaseURL     string               `json:"base_url"`
	Enabled     bool                 `json:"enabled"`
	AllowImages bool                 `json:"allow_images"`
	HasKey      bool                 `json:"has_key"`
	KeyLast4    *string              `json:"key_last4" nullable:"true"`
	PresetCount int64                `json:"preset_count"`
	CreatedBy   RootRef              `json:"created_by"`
	UpdatedBy   RootRef              `json:"updated_by"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
	Retry       LLMUpstreamRetry     `json:"retry"`
	Limits      LLMUpstreamLimits    `json:"limits"`
	Quota       LLMUpstreamQuota     `json:"quota" doc:"default quota per group; unit null = unlimited"`
	Effective   LLMUpstreamEffective `json:"effective"`
	Warnings    []string             `json:"warnings" nullable:"false" enum:"retries_exceed_task_timeout"`
}

type PlatformLLMUpstreamDetail struct {
	PlatformLLMUpstream

	Presets []LLMUpstreamPreset `json:"presets"`
}

type LLMUpstreamTemplate struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Protocol   string    `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	BaseURL    string    `json:"base_url"`
	Enabled    bool      `json:"enabled"`
	GroupCount int64     `json:"group_count"`
	CreatedBy  RootRef   `json:"created_by"`
	UpdatedBy  RootRef   `json:"updated_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type LLMUpstreamTestResult struct {
	Result            string   `json:"result" enum:"ok,no_model_list,reachable,cooldown,invalid_key,bad_request,rate_limited,upstream_error,timeout_network,unparseable"`
	DurationMs        *int64   `json:"duration_ms" nullable:"true"`
	UpstreamStatus    *int     `json:"upstream_status" nullable:"true"`
	Models            []string `json:"models"`
	TimedOut          bool     `json:"timed_out"`
	RetryAfterSeconds int      `json:"retry_after_seconds"`
	Detail            *string  `json:"detail" nullable:"true"`
}

type ProgramIdentityBody struct {
	Enabled        bool   `json:"enabled" doc:"Off: no User-Agent for any protocol and no OpenRouter identity headers"`
	Referer        string `json:"referer" doc:"Sent to OpenRouter as HTTP-Referer"`
	Title          string `json:"title" doc:"Sent to OpenRouter as X-OpenRouter-Title"`
	DefaultReferer string `json:"default_referer" readOnly:"true"`
	DefaultTitle   string `json:"default_title" readOnly:"true"`
}

type ProgramIdentityInput struct {
	Enabled bool   `json:"enabled"`
	Referer string `json:"referer,omitempty" doc:"Empty restores the default"`
	Title   string `json:"title,omitempty" doc:"Empty restores the default"`
}

type LLMUpstreamSettingsBody struct {
	GroupLLMUpstreamLimit int                 `json:"group_llm_upstream_limit"`
	GroupCustomBaseURL    bool                `json:"group_custom_base_url" doc:"Groups may create group LLM upstreams with their own protocol and base URL instead of a template"`
	GroupProxy            string              `json:"group_proxy" doc:"Proxy every group LLM upstream request goes through (http, https, socks5, socks5h); a password is shown as xxxxx; empty for none"`
	ProgramIdentity       ProgramIdentityBody `json:"program_identity"`
	UpdatedBy             *RootRef            `json:"updated_by" required:"false" doc:"null when never changed"`
	UpdatedAt             *time.Time          `json:"updated_at" nullable:"true"`
}

type LLMUpstreamPathInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
}

type PresetPathInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
	PresetID      int64 `path:"preset_id"`
}

type TemplatePathInput struct {
	TemplateID int64 `path:"template_id"`
}

type ListLLMUpstreamsOutput struct {
	Body struct {
		Items []PlatformLLMUpstream `json:"items"`
	}
}

type LLMUpstreamOutput struct {
	Body PlatformLLMUpstreamDetail
}

type CreateLLMUpstreamInput struct {
	Body struct {
		Name        string             `json:"name"`
		Protocol    string             `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
		BaseURL     string             `json:"base_url"`
		Key         *string            `json:"key,omitempty"`
		AllowImages bool               `json:"allow_images,omitempty"`
		Retry       *LLMUpstreamRetry  `json:"retry,omitempty"`
		Limits      *LLMUpstreamLimits `json:"limits,omitempty"`
		Quota       *LLMUpstreamQuota  `json:"quota,omitempty" doc:"default quota per group; unit null = unlimited, limit may be 0"`
	}
}

type UpdateLLMUpstreamInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
	Body          struct {
		Name            *string            `json:"name,omitempty"`
		BaseURL         *string            `json:"base_url,omitempty"`
		Enabled         *bool              `json:"enabled,omitempty"`
		AllowImages     *bool              `json:"allow_images,omitempty"`
		Key             *string            `json:"key,omitempty"`
		Retry           *LLMUpstreamRetry  `json:"retry,omitempty"`
		Limits          *LLMUpstreamLimits `json:"limits,omitempty"`
		Quota           *LLMUpstreamQuota  `json:"quota,omitempty" doc:"default quota per group; unit null = unlimited, limit may be 0; group exceptions are kept"`
		ConfirmClearKey *bool              `json:"confirm_clear_key,omitempty"`
	}
}

type PresetOutput struct {
	Body LLMUpstreamPreset
}

type CreatePresetInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
	Body          struct {
		DisplayName string  `json:"display_name"`
		ModelID     string  `json:"model_id"`
		ExtraParams *string `json:"extra_params,omitempty"`
	}
}

type UpdatePresetInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
	PresetID      int64 `path:"preset_id"`
	Body          struct {
		DisplayName *string `json:"display_name,omitempty"`
		ModelID     *string `json:"model_id,omitempty"`
		ExtraParams *string `json:"extra_params,omitempty"`
	}
}

type LLMUpstreamTestOutput struct {
	Body LLMUpstreamTestResult
}

type ListTemplatesOutput struct {
	Body struct {
		Items []LLMUpstreamTemplate `json:"items"`
	}
}

type TemplateOutput struct {
	Body LLMUpstreamTemplate
}

type CreateTemplateInput struct {
	Body struct {
		Name     string `json:"name"`
		Protocol string `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
		BaseURL  string `json:"base_url"`
	}
}

type UpdateTemplateInput struct {
	TemplateID int64 `path:"template_id"`
	Body       struct {
		Name    *string `json:"name,omitempty"`
		Enabled *bool   `json:"enabled,omitempty"`
	}
}

type LLMUpstreamSettingsOutput struct {
	Body LLMUpstreamSettingsBody
}

type SetLLMUpstreamSettingsInput struct {
	Body struct {
		GroupLLMUpstreamLimit *int                  `json:"group_llm_upstream_limit,omitempty"`
		GroupCustomBaseURL    *bool                 `json:"group_custom_base_url,omitempty"`
		GroupProxy            *string               `json:"group_proxy,omitempty" doc:"Empty string clears it; sending back the value with xxxxx keeps the stored password"`
		ProgramIdentity       *ProgramIdentityInput `json:"program_identity,omitempty"`
	}
}

func rootRef(a llmupstreams.Actor) RootRef {
	return RootRef{TelegramID: a.TelegramID, DisplayName: a.DisplayName}
}

func platformLLMUpstream(v llmupstreams.LLMUpstreamView) PlatformLLMUpstream {
	return PlatformLLMUpstream{
		ID: v.ID, Name: v.Name, Protocol: v.Protocol, BaseURL: v.BaseURL, Enabled: v.Enabled, AllowImages: v.AllowImages,
		HasKey: v.HasKey, KeyLast4: v.KeyLast4, PresetCount: v.PresetCount,
		CreatedBy: rootRef(v.CreatedBy), UpdatedBy: rootRef(v.UpdatedBy), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		Retry: retryOut(v.Retry), Limits: limitsOut(v.Limits), Quota: quotaOut(v.Quota), Effective: effectiveOut(v.Effective), Warnings: warningsOut(v.Warnings),
	}
}

func llmUpstreamDetail(v *llmupstreams.LLMUpstreamView) PlatformLLMUpstreamDetail {
	out := PlatformLLMUpstreamDetail{PlatformLLMUpstream: platformLLMUpstream(*v), Presets: make([]LLMUpstreamPreset, len(v.Presets))}
	for i, m := range v.Presets {
		out.Presets[i] = llmUpstreamPreset(m)
	}
	return out
}

func llmUpstreamPreset(m llmupstreams.PresetView) LLMUpstreamPreset {
	return LLMUpstreamPreset{ID: m.ID, DisplayName: m.DisplayName, ModelID: m.ModelID, ExtraParams: m.ExtraParams, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func llmUpstreamTestResult(r llmupstreams.TestResult) LLMUpstreamTestResult {
	models := r.Models
	if models == nil {
		models = []string{}
	}
	return LLMUpstreamTestResult{
		Result: r.Result, DurationMs: r.DurationMs, UpstreamStatus: r.UpstreamStatus, Models: models,
		TimedOut: r.TimedOut, RetryAfterSeconds: r.RetryAfterSeconds, Detail: r.Detail,
	}
}

func templateViews(ctx context.Context, svc *llmupstreams.Service, rows ...store.TemplateRow) ([]LLMUpstreamTemplate, error) {
	ids := make([]int64, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.CreatedBy, r.UpdatedBy)
	}
	actor, err := svc.Actors(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]LLMUpstreamTemplate, len(rows))
	for i, r := range rows {
		out[i] = LLMUpstreamTemplate{
			ID: r.ID, Name: r.Name, Protocol: r.Protocol, BaseURL: r.BaseURL, Enabled: r.Enabled, GroupCount: r.GroupCount,
			CreatedBy: rootRef(actor(r.CreatedBy)), UpdatedBy: rootRef(actor(r.UpdatedBy)), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
	}
	return out, nil
}

func templateOutput(ctx context.Context, svc *llmupstreams.Service, row *store.TemplateRow, err error) (*TemplateOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	views, err := templateViews(ctx, svc, *row)
	if err != nil {
		return nil, mapErr(err)
	}
	return &TemplateOutput{Body: views[0]}, nil
}

func settingsOutput(ctx context.Context, svc *llmupstreams.Service, s llmupstreams.Settings, err error) (*LLMUpstreamSettingsOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	id := s.ProgramIdentity
	out := &LLMUpstreamSettingsOutput{Body: LLMUpstreamSettingsBody{
		GroupLLMUpstreamLimit: s.GroupLLMUpstreamLimit,
		GroupCustomBaseURL:    s.GroupCustomBaseURL,
		GroupProxy:            s.GroupProxy,
		ProgramIdentity: ProgramIdentityBody{
			Enabled: id.Enabled, Referer: id.Referer, Title: id.Title,
			DefaultReferer: llmupstreams.DefaultIdentityReferer, DefaultTitle: llmupstreams.DefaultIdentityTitle,
		},
		UpdatedAt: s.UpdatedAt,
	}}
	if s.UpdatedBy != nil {
		actor, err := svc.Actors(ctx, *s.UpdatedBy)
		if err != nil {
			return nil, mapErr(err)
		}
		r := rootRef(actor(*s.UpdatedBy))
		out.Body.UpdatedBy = &r
	}
	return out, nil
}

func llmUpstreamOutput(v *llmupstreams.LLMUpstreamView, err error) (*LLMUpstreamOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &LLMUpstreamOutput{Body: llmUpstreamDetail(v)}, nil
}

func presetOutput(p *llmupstreams.PresetView, err error) (*PresetOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &PresetOutput{Body: llmUpstreamPreset(*p)}, nil
}

func testOutput(r llmupstreams.TestResult, err error) (*LLMUpstreamTestOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &LLMUpstreamTestOutput{Body: llmUpstreamTestResult(r)}, nil
}

func RegisterRootLLMUpstreams(api huma.API, svc *llmupstreams.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, status int) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs, DefaultStatus: status,
		}, authz.ActionInstanceLLMUpstreams)
	}
	root := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}

	huma.Register(api, op("listLLMUpstreams", http.MethodGet, "/api/root/llm-upstreams", "List platform LLM upstreams", 0),
		func(ctx context.Context, _ *struct{}) (*ListLLMUpstreamsOutput, error) {
			list, err := svc.ListLLMUpstreams(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListLLMUpstreamsOutput{}
			out.Body.Items = make([]PlatformLLMUpstream, len(list))
			for i, v := range list {
				out.Body.Items[i] = platformLLMUpstream(v)
			}
			return out, nil
		})

	huma.Register(api, op("createLLMUpstream", http.MethodPost, "/api/root/llm-upstreams", "Create a platform LLM upstream", http.StatusCreated),
		func(ctx context.Context, in *CreateLLMUpstreamInput) (*LLMUpstreamOutput, error) {
			return llmUpstreamOutput(svc.CreateLLMUpstream(ctx, root(ctx), llmupstreams.CreateLLMUpstreamInput{
				Name: in.Body.Name, Protocol: in.Body.Protocol, BaseURL: in.Body.BaseURL, Key: in.Body.Key, AllowImages: in.Body.AllowImages,
				Retry: retryIn(in.Body.Retry), Limits: limitsIn(in.Body.Limits), Quota: quotaIn(in.Body.Quota),
			}))
		})

	huma.Register(api, op("getLLMUpstream", http.MethodGet, "/api/root/llm-upstreams/{llm_upstream_id}", "Get a platform LLM upstream with its model presets", 0),
		func(ctx context.Context, in *LLMUpstreamPathInput) (*LLMUpstreamOutput, error) {
			return llmUpstreamOutput(svc.GetLLMUpstream(ctx, in.LLMUpstreamID))
		})

	huma.Register(api, op("updateLLMUpstream", http.MethodPatch, "/api/root/llm-upstreams/{llm_upstream_id}", "Update a platform LLM upstream", 0),
		func(ctx context.Context, in *UpdateLLMUpstreamInput) (*LLMUpstreamOutput, error) {
			return llmUpstreamOutput(svc.UpdateLLMUpstream(ctx, root(ctx), in.LLMUpstreamID, llmupstreams.UpdateLLMUpstreamInput{
				Name: in.Body.Name, BaseURL: in.Body.BaseURL, Enabled: in.Body.Enabled, AllowImages: in.Body.AllowImages, Key: in.Body.Key,
				Retry:           retryIn(in.Body.Retry),
				Limits:          limitsIn(in.Body.Limits),
				Quota:           quotaIn(in.Body.Quota),
				ConfirmClearKey: in.Body.ConfirmClearKey != nil && *in.Body.ConfirmClearKey,
			}))
		})

	huma.Register(api, op("deleteLLMUpstream", http.MethodDelete, "/api/root/llm-upstreams/{llm_upstream_id}", "Delete a platform LLM upstream with its key and model presets", http.StatusNoContent),
		func(ctx context.Context, in *LLMUpstreamPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteLLMUpstream(ctx, in.LLMUpstreamID))
		})

	huma.Register(api, op("deleteLLMUpstreamKey", http.MethodDelete, "/api/root/llm-upstreams/{llm_upstream_id}/key", "Delete a platform LLM upstream's key", http.StatusNoContent),
		func(ctx context.Context, in *LLMUpstreamPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteLLMUpstreamKey(ctx, root(ctx), in.LLMUpstreamID))
		})

	huma.Register(api, op("listLLMUpstreamGroupQuotas", http.MethodGet, "/api/root/llm-upstreams/{llm_upstream_id}/group-quotas", "List the per-group quota exceptions of a platform LLM upstream", 0),
		func(ctx context.Context, in *LLMUpstreamPathInput) (*ListGroupQuotasOutput, error) {
			list, err := svc.ListGroupQuotas(ctx, in.LLMUpstreamID)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListGroupQuotasOutput{}
			out.Body.Items = make([]LLMUpstreamGroupQuota, len(list))
			for i, v := range list {
				out.Body.Items[i] = groupQuotaOut(v)
			}
			return out, nil
		})

	huma.Register(api, op("listGroupLLMUpstreamQuotas", http.MethodGet, "/api/root/groups/{group_id}/llm-upstream-quotas", "List every platform LLM upstream with its default quota and this group's exception", 0),
		func(ctx context.Context, in *GroupGrantsPathInput) (*GroupLLMUpstreamQuotasOutput, error) {
			list, err := svc.GroupQuotasOfGroup(ctx, in.GroupID)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &GroupLLMUpstreamQuotasOutput{}
			out.Body.Items = make([]GroupLLMUpstreamQuota, len(list))
			for i, v := range list {
				out.Body.Items[i] = groupLLMUpstreamQuotaOut(v)
			}
			return out, nil
		})

	huma.Register(api, op("setLLMUpstreamGroupQuota", http.MethodPut, "/api/root/llm-upstreams/{llm_upstream_id}/group-quotas/{group_id}", "Set a group's quota exception, replacing the default quota", 0),
		func(ctx context.Context, in *SetGroupQuotaInput) (*GroupQuotaOutput, error) {
			v, err := svc.SetGroupQuota(ctx, root(ctx), in.LLMUpstreamID, in.GroupID, *quotaIn(&in.Body))
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupQuotaOutput{Body: groupQuotaOut(*v)}, nil
		})

	huma.Register(api, op("deleteLLMUpstreamGroupQuota", http.MethodDelete, "/api/root/llm-upstreams/{llm_upstream_id}/group-quotas/{group_id}", "Remove a group's quota exception", http.StatusNoContent),
		func(ctx context.Context, in *GroupQuotaPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteGroupQuota(ctx, in.LLMUpstreamID, in.GroupID))
		})

	huma.Register(api, op("createLLMUpstreamPreset", http.MethodPost, "/api/root/llm-upstreams/{llm_upstream_id}/presets", "Create a model preset", http.StatusCreated),
		func(ctx context.Context, in *CreatePresetInput) (*PresetOutput, error) {
			return presetOutput(svc.CreatePreset(ctx, root(ctx), in.LLMUpstreamID, llmupstreams.CreatePresetInput{
				DisplayName: in.Body.DisplayName, ModelID: in.Body.ModelID, ExtraParams: in.Body.ExtraParams,
			}))
		})

	huma.Register(api, op("updateLLMUpstreamPreset", http.MethodPatch, "/api/root/llm-upstreams/{llm_upstream_id}/presets/{preset_id}", "Update a model preset", 0),
		func(ctx context.Context, in *UpdatePresetInput) (*PresetOutput, error) {
			return presetOutput(svc.UpdatePreset(ctx, root(ctx), in.LLMUpstreamID, in.PresetID, llmupstreams.UpdatePresetInput{
				DisplayName: in.Body.DisplayName, ModelID: in.Body.ModelID, ExtraParams: in.Body.ExtraParams,
			}))
		})

	huma.Register(api, op("deleteLLMUpstreamPreset", http.MethodDelete, "/api/root/llm-upstreams/{llm_upstream_id}/presets/{preset_id}", "Delete a model preset", http.StatusNoContent),
		func(ctx context.Context, in *PresetPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeletePreset(ctx, root(ctx), in.LLMUpstreamID, in.PresetID))
		})

	huma.Register(api, op("testLLMUpstream", http.MethodPost, "/api/root/llm-upstreams/{llm_upstream_id}/test", "Test a platform LLM upstream's connection", 0),
		func(ctx context.Context, in *LLMUpstreamPathInput) (*LLMUpstreamTestOutput, error) {
			return testOutput(svc.TestLLMUpstream(ctx, in.LLMUpstreamID))
		})

	huma.Register(api, op("listLLMUpstreamTemplates", http.MethodGet, "/api/root/llm-upstream-templates", "List LLM upstream templates", 0),
		func(ctx context.Context, _ *struct{}) (*ListTemplatesOutput, error) {
			rows, err := svc.ListTemplates(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			views, err := templateViews(ctx, svc, rows...)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListTemplatesOutput{}
			out.Body.Items = views
			return out, nil
		})

	huma.Register(api, op("createLLMUpstreamTemplate", http.MethodPost, "/api/root/llm-upstream-templates", "Create a LLM upstream template", http.StatusCreated),
		func(ctx context.Context, in *CreateTemplateInput) (*TemplateOutput, error) {
			row, err := svc.CreateTemplate(ctx, root(ctx), llmupstreams.TemplateInput{Name: in.Body.Name, Protocol: in.Body.Protocol, BaseURL: in.Body.BaseURL})
			return templateOutput(ctx, svc, row, err)
		})

	huma.Register(api, op("updateLLMUpstreamTemplate", http.MethodPatch, "/api/root/llm-upstream-templates/{template_id}", "Update a LLM upstream template", 0),
		func(ctx context.Context, in *UpdateTemplateInput) (*TemplateOutput, error) {
			row, err := svc.UpdateTemplate(ctx, root(ctx), in.TemplateID, llmupstreams.TemplateUpdate{Name: in.Body.Name, Enabled: in.Body.Enabled})
			return templateOutput(ctx, svc, row, err)
		})

	huma.Register(api, op("deleteLLMUpstreamTemplate", http.MethodDelete, "/api/root/llm-upstream-templates/{template_id}", "Delete a LLM upstream template", http.StatusNoContent),
		func(ctx context.Context, in *TemplatePathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteTemplate(ctx, root(ctx), in.TemplateID))
		})

	huma.Register(api, op("testLLMUpstreamTemplate", http.MethodPost, "/api/root/llm-upstream-templates/{template_id}/test", "Test a LLM upstream template's address", 0),
		func(ctx context.Context, in *TemplatePathInput) (*LLMUpstreamTestOutput, error) {
			return testOutput(svc.TestTemplate(ctx, in.TemplateID))
		})

	huma.Register(api, op("getLLMUpstreamSettings", http.MethodGet, "/api/root/llm-upstream-settings", "Get LLM upstream settings", 0),
		func(ctx context.Context, _ *struct{}) (*LLMUpstreamSettingsOutput, error) {
			s, err := svc.GetSettings(ctx)
			return settingsOutput(ctx, svc, s, err)
		})

	huma.Register(api, op("setLLMUpstreamSettings", http.MethodPut, "/api/root/llm-upstream-settings", "Set LLM upstream settings", 0),
		func(ctx context.Context, in *SetLLMUpstreamSettingsInput) (*LLMUpstreamSettingsOutput, error) {
			u := llmupstreams.SettingsUpdate{GroupLLMUpstreamLimit: in.Body.GroupLLMUpstreamLimit, GroupCustomBaseURL: in.Body.GroupCustomBaseURL, GroupProxy: in.Body.GroupProxy}
			if p := in.Body.ProgramIdentity; p != nil {
				u.ProgramIdentity = &llmupstreams.ProgramIdentity{Enabled: p.Enabled, Referer: p.Referer, Title: p.Title}
			}
			s, err := svc.SetSettings(ctx, root(ctx), u)
			return settingsOutput(ctx, svc, s, err)
		})
}

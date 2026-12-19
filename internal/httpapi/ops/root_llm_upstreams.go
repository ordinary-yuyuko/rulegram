package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type ChannelPreset struct {
	ID          int64     `json:"id"`
	DisplayName string    `json:"display_name"`
	ModelID     string    `json:"model_id"`
	ExtraParams string    `json:"extra_params"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type PlatformChannel struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Protocol   string    `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
	BaseURL    string    `json:"base_url"`
	Enabled    bool      `json:"enabled"`
	HasKey     bool      `json:"has_key"`
	KeyLast4   *string   `json:"key_last4" nullable:"true"`
	ModelCount int64     `json:"model_count"`
	CreatedBy  RootRef   `json:"created_by"`
	UpdatedBy  RootRef   `json:"updated_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type PlatformChannelDetail struct {
	PlatformChannel
	Models []ChannelPreset `json:"models"`
}

type ChannelTemplate struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Protocol   string    `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
	BaseURL    string    `json:"base_url"`
	Enabled    bool      `json:"enabled"`
	GroupCount int64     `json:"group_count"`
	CreatedBy  RootRef   `json:"created_by"`
	UpdatedBy  RootRef   `json:"updated_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type ChannelTestResult struct {
	Result            string   `json:"result" enum:"ok,no_model_list,reachable,cooldown,invalid_key,bad_request,rate_limited,upstream_error,timeout_network,unparseable"`
	DurationMs        *int64   `json:"duration_ms" nullable:"true"`
	UpstreamStatus    *int     `json:"upstream_status" nullable:"true"`
	Models            []string `json:"models"`
	TimedOut          bool     `json:"timed_out"`
	RetryAfterSeconds int      `json:"retry_after_seconds"`
	Detail            *string  `json:"detail" nullable:"true"`
}

type ChannelSettingsBody struct {
	GroupChannelLimit int        `json:"group_channel_limit"`
	UpdatedBy         *RootRef   `json:"updated_by" required:"false" doc:"null when never changed"`
	UpdatedAt         *time.Time `json:"updated_at" nullable:"true"`
}

type ChannelPathInput struct {
	ChannelID int64 `path:"channel_id"`
}

type PresetPathInput struct {
	ChannelID int64 `path:"channel_id"`
	PresetID  int64 `path:"preset_id"`
}

type TemplatePathInput struct {
	TemplateID int64 `path:"template_id"`
}

type ListChannelsOutput struct {
	Body struct {
		Items []PlatformChannel `json:"items"`
	}
}

type ChannelOutput struct {
	Body PlatformChannelDetail
}

type CreateChannelInput struct {
	Body struct {
		Name     string  `json:"name"`
		Protocol string  `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
		BaseURL  string  `json:"base_url"`
		Key      *string `json:"key,omitempty"`
	}
}

type UpdateChannelInput struct {
	ChannelID int64 `path:"channel_id"`
	Body      struct {
		Name            *string `json:"name,omitempty"`
		BaseURL         *string `json:"base_url,omitempty"`
		Enabled         *bool   `json:"enabled,omitempty"`
		Key             *string `json:"key,omitempty"`
		ConfirmClearKey *bool   `json:"confirm_clear_key,omitempty"`
	}
}

type PresetOutput struct {
	Body ChannelPreset
}

type CreatePresetInput struct {
	ChannelID int64 `path:"channel_id"`
	Body      struct {
		DisplayName string  `json:"display_name"`
		ModelID     string  `json:"model_id"`
		ExtraParams *string `json:"extra_params,omitempty"`
	}
}

type UpdatePresetInput struct {
	ChannelID int64 `path:"channel_id"`
	PresetID  int64 `path:"preset_id"`
	Body      struct {
		DisplayName *string `json:"display_name,omitempty"`
		ModelID     *string `json:"model_id,omitempty"`
		ExtraParams *string `json:"extra_params,omitempty"`
	}
}

type ChannelTestOutput struct {
	Body ChannelTestResult
}

type ListTemplatesOutput struct {
	Body struct {
		Items []ChannelTemplate `json:"items"`
	}
}

type TemplateOutput struct {
	Body ChannelTemplate
}

type CreateTemplateInput struct {
	Body struct {
		Name     string `json:"name"`
		Protocol string `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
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

type ChannelSettingsOutput struct {
	Body ChannelSettingsBody
}

type SetChannelSettingsInput struct {
	Body struct {
		GroupChannelLimit int `json:"group_channel_limit"`
	}
}

func rootRef(a llmupstreams.Actor) RootRef {
	return RootRef{TelegramID: a.TelegramID, DisplayName: a.DisplayName}
}

func platformLLMUpstream(v llmupstreams.LLMUpstreamView) PlatformChannel {
	return PlatformChannel{
		ID: v.ID, Name: v.Name, Protocol: v.Protocol, BaseURL: v.BaseURL, Enabled: v.Enabled,
		HasKey: v.HasKey, KeyLast4: v.KeyLast4, ModelCount: v.ModelCount,
		CreatedBy: rootRef(v.CreatedBy), UpdatedBy: rootRef(v.UpdatedBy), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func llmUpstreamDetail(v *llmupstreams.LLMUpstreamView) PlatformChannelDetail {
	out := PlatformChannelDetail{PlatformChannel: platformLLMUpstream(*v), Models: make([]ChannelPreset, len(v.Models))}
	for i, m := range v.Models {
		out.Models[i] = llmUpstreamPreset(m)
	}
	return out
}

func llmUpstreamPreset(m llmupstreams.PresetView) ChannelPreset {
	return ChannelPreset{ID: m.ID, DisplayName: m.DisplayName, ModelID: m.ModelID, ExtraParams: m.ExtraParams, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func llmUpstreamTestResult(r llmupstreams.TestResult) ChannelTestResult {
	models := r.Models
	if models == nil {
		models = []string{}
	}
	return ChannelTestResult{
		Result: r.Result, DurationMs: r.DurationMs, UpstreamStatus: r.UpstreamStatus, Models: models,
		TimedOut: r.TimedOut, RetryAfterSeconds: r.RetryAfterSeconds, Detail: r.Detail,
	}
}

func templateViews(ctx context.Context, svc *llmupstreams.Service, rows ...store.TemplateRow) ([]ChannelTemplate, error) {
	ids := make([]int64, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.CreatedBy, r.UpdatedBy)
	}
	actor, err := svc.Actors(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelTemplate, len(rows))
	for i, r := range rows {
		out[i] = ChannelTemplate{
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

func settingsOutput(ctx context.Context, svc *llmupstreams.Service, s llmupstreams.Settings, err error) (*ChannelSettingsOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	out := &ChannelSettingsOutput{Body: ChannelSettingsBody{GroupChannelLimit: s.GroupLLMUpstreamLimit, UpdatedAt: s.UpdatedAt}}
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

func llmUpstreamOutput(v *llmupstreams.LLMUpstreamView, err error) (*ChannelOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &ChannelOutput{Body: llmUpstreamDetail(v)}, nil
}

func presetOutput(p *llmupstreams.PresetView, err error) (*PresetOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &PresetOutput{Body: llmUpstreamPreset(*p)}, nil
}

func testOutput(r llmupstreams.TestResult, err error) (*ChannelTestOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &ChannelTestOutput{Body: llmUpstreamTestResult(r)}, nil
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

	huma.Register(api, op("listChannels", http.MethodGet, "/api/root/channels", "List platform channels", 0),
		func(ctx context.Context, _ *struct{}) (*ListChannelsOutput, error) {
			list, err := svc.ListLLMUpstreams(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListChannelsOutput{}
			out.Body.Items = make([]PlatformChannel, len(list))
			for i, v := range list {
				out.Body.Items[i] = platformLLMUpstream(v)
			}
			return out, nil
		})

	huma.Register(api, op("createChannel", http.MethodPost, "/api/root/channels", "Create a platform channel", http.StatusCreated),
		func(ctx context.Context, in *CreateChannelInput) (*ChannelOutput, error) {
			return llmUpstreamOutput(svc.CreateLLMUpstream(ctx, root(ctx), llmupstreams.CreateLLMUpstreamInput{
				Name: in.Body.Name, Protocol: in.Body.Protocol, BaseURL: in.Body.BaseURL, Key: in.Body.Key,
			}))
		})

	huma.Register(api, op("getChannel", http.MethodGet, "/api/root/channels/{channel_id}", "Get a platform channel with its model presets", 0),
		func(ctx context.Context, in *ChannelPathInput) (*ChannelOutput, error) {
			return llmUpstreamOutput(svc.GetLLMUpstream(ctx, in.ChannelID))
		})

	huma.Register(api, op("updateChannel", http.MethodPatch, "/api/root/channels/{channel_id}", "Update a platform channel", 0),
		func(ctx context.Context, in *UpdateChannelInput) (*ChannelOutput, error) {
			return llmUpstreamOutput(svc.UpdateLLMUpstream(ctx, root(ctx), in.ChannelID, llmupstreams.UpdateLLMUpstreamInput{
				Name: in.Body.Name, BaseURL: in.Body.BaseURL, Enabled: in.Body.Enabled, Key: in.Body.Key,
				ConfirmClearKey: in.Body.ConfirmClearKey != nil && *in.Body.ConfirmClearKey,
			}))
		})

	huma.Register(api, op("deleteChannelKey", http.MethodDelete, "/api/root/channels/{channel_id}/key", "Delete a platform channel's key", http.StatusNoContent),
		func(ctx context.Context, in *ChannelPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteLLMUpstreamKey(ctx, root(ctx), in.ChannelID))
		})

	huma.Register(api, op("createChannelModel", http.MethodPost, "/api/root/channels/{channel_id}/models", "Create a model preset", http.StatusCreated),
		func(ctx context.Context, in *CreatePresetInput) (*PresetOutput, error) {
			return presetOutput(svc.CreatePreset(ctx, root(ctx), in.ChannelID, llmupstreams.CreatePresetInput{
				DisplayName: in.Body.DisplayName, ModelID: in.Body.ModelID, ExtraParams: in.Body.ExtraParams,
			}))
		})

	huma.Register(api, op("updateChannelModel", http.MethodPatch, "/api/root/channels/{channel_id}/models/{preset_id}", "Update a model preset", 0),
		func(ctx context.Context, in *UpdatePresetInput) (*PresetOutput, error) {
			return presetOutput(svc.UpdatePreset(ctx, root(ctx), in.ChannelID, in.PresetID, llmupstreams.UpdatePresetInput{
				DisplayName: in.Body.DisplayName, ModelID: in.Body.ModelID, ExtraParams: in.Body.ExtraParams,
			}))
		})

	huma.Register(api, op("deleteChannelModel", http.MethodDelete, "/api/root/channels/{channel_id}/models/{preset_id}", "Delete a model preset", http.StatusNoContent),
		func(ctx context.Context, in *PresetPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeletePreset(ctx, root(ctx), in.ChannelID, in.PresetID))
		})

	huma.Register(api, op("testChannel", http.MethodPost, "/api/root/channels/{channel_id}/test", "Test a platform channel's connection", 0),
		func(ctx context.Context, in *ChannelPathInput) (*ChannelTestOutput, error) {
			return testOutput(svc.TestLLMUpstream(ctx, in.ChannelID))
		})

	huma.Register(api, op("listChannelTemplates", http.MethodGet, "/api/root/channel-templates", "List channel templates", 0),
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

	huma.Register(api, op("createChannelTemplate", http.MethodPost, "/api/root/channel-templates", "Create a channel template", http.StatusCreated),
		func(ctx context.Context, in *CreateTemplateInput) (*TemplateOutput, error) {
			row, err := svc.CreateTemplate(ctx, root(ctx), llmupstreams.TemplateInput{Name: in.Body.Name, Protocol: in.Body.Protocol, BaseURL: in.Body.BaseURL})
			return templateOutput(ctx, svc, row, err)
		})

	huma.Register(api, op("updateChannelTemplate", http.MethodPatch, "/api/root/channel-templates/{template_id}", "Update a channel template", 0),
		func(ctx context.Context, in *UpdateTemplateInput) (*TemplateOutput, error) {
			row, err := svc.UpdateTemplate(ctx, root(ctx), in.TemplateID, llmupstreams.TemplateUpdate{Name: in.Body.Name, Enabled: in.Body.Enabled})
			return templateOutput(ctx, svc, row, err)
		})

	huma.Register(api, op("deleteChannelTemplate", http.MethodDelete, "/api/root/channel-templates/{template_id}", "Delete a channel template", http.StatusNoContent),
		func(ctx context.Context, in *TemplatePathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteTemplate(ctx, root(ctx), in.TemplateID))
		})

	huma.Register(api, op("testChannelTemplate", http.MethodPost, "/api/root/channel-templates/{template_id}/test", "Test a channel template's address", 0),
		func(ctx context.Context, in *TemplatePathInput) (*ChannelTestOutput, error) {
			return testOutput(svc.TestTemplate(ctx, in.TemplateID))
		})

	huma.Register(api, op("getChannelSettings", http.MethodGet, "/api/root/channel-settings", "Get the group channel limit", 0),
		func(ctx context.Context, _ *struct{}) (*ChannelSettingsOutput, error) {
			s, err := svc.GetSettings(ctx)
			return settingsOutput(ctx, svc, s, err)
		})

	huma.Register(api, op("setChannelSettings", http.MethodPut, "/api/root/channel-settings", "Set the group channel limit", 0),
		func(ctx context.Context, in *SetChannelSettingsInput) (*ChannelSettingsOutput, error) {
			s, err := svc.SetSettings(ctx, root(ctx), in.Body.GroupChannelLimit)
			return settingsOutput(ctx, svc, s, err)
		})
}

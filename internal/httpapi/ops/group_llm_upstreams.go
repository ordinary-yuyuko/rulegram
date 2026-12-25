package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
)

type GroupPreset struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
	ModelID     string `json:"model_id"`
}

type GroupPlatformLLMUpstream struct {
	ID             int64         `json:"id"`
	Name           string        `json:"name"`
	Protocol       string        `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	AllowImages    bool          `json:"allow_images"`
	Usable         bool          `json:"usable"`
	UnusableReason *string       `json:"unusable_reason" nullable:"true" doc:"llm_upstream_disabled, no_key, no_models or quota_zero; null when usable"`
	Presets        []GroupPreset `json:"presets"`
	Quota          *GroupQuota   `json:"quota" required:"false" doc:"This group's effective quota and its usage this period; null when unlimited or zero"`
}

type GroupQuotaMeter struct {
	Limit int64 `json:"limit" doc:"-1 = this kind is unlimited"`
	Used  int64 `json:"used"`
}

type GroupQuota struct {
	Unit            string           `json:"unit" enum:"calls,tokens"`
	Period          string           `json:"period" enum:"week,month"`
	Limit           *int64           `json:"limit" nullable:"true" doc:"Calls unit only"`
	Used            int64            `json:"used" doc:"Successful calls this period"`
	InputTokens     *GroupQuotaMeter `json:"input_tokens" required:"false" doc:"Tokens unit only; null for the calls unit"`
	OutputTokens    *GroupQuotaMeter `json:"output_tokens" required:"false" doc:"Tokens unit only; null for the calls unit"`
	CacheTokens     *GroupQuotaMeter `json:"cache_tokens" required:"false" doc:"Tokens unit only; null for the calls unit"`
	NoTokenRequests int64            `json:"no_token_requests" doc:"Successful requests this period that reported no token counts"`
	ResetAt         time.Time        `json:"reset_at"`
}

type GroupTemplate struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	Host     string `json:"host"`
}

type GroupTemplateRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type GroupLLMUpstream struct {
	ID             int64                `json:"id"`
	Name           string               `json:"name"`
	Template       *GroupTemplateRef    `json:"template" required:"false" doc:"null when the group wrote its own base URL"`
	Protocol       string               `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	Host           string               `json:"host"`
	BaseURL        *string              `json:"base_url,omitempty" required:"false" doc:"The group's own base URL; absent when it comes from a template, so template addresses never reach the group"`
	KeyLast4       *string              `json:"key_last4" nullable:"true"`
	AllowImages    bool                 `json:"allow_images"`
	Usable         bool                 `json:"usable"`
	UnusableReason *string              `json:"unusable_reason" nullable:"true" doc:"template_disabled or custom_base_url_disabled; null when usable"`
	CreatedBy      RootRef              `json:"created_by"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
	Retry          LLMUpstreamRetry     `json:"retry"`
	Effective      LLMUpstreamEffective `json:"effective"`
	Warnings       []string             `json:"warnings" nullable:"false" enum:"retries_exceed_task_timeout"`
}

type GroupLLMUpstreamsBody struct {
	PlatformLLMUpstreams  []GroupPlatformLLMUpstream `json:"platform_llm_upstreams"`
	Templates             []GroupTemplate            `json:"templates"`
	GroupLLMUpstreams     []GroupLLMUpstream         `json:"group_llm_upstreams"`
	GroupLLMUpstreamCount int                        `json:"group_llm_upstream_count"`
	GroupLLMUpstreamLimit int                        `json:"group_llm_upstream_limit"`
	CustomBaseURL         bool                       `json:"custom_base_url" doc:"Whether Root lets groups write their own base URL instead of picking a template"`
	Delegation            bool                       `json:"delegation"`
}

type GroupLLMUpstreamsOutput struct {
	Body GroupLLMUpstreamsBody
}

type GroupLLMUpstreamOutput struct {
	Body GroupLLMUpstream
}

type GroupLLMUpstreamPathInput struct {
	GroupID            int64 `path:"group_id"`
	GroupLLMUpstreamID int64 `path:"group_llm_upstream_id"`
}

type CreateGroupLLMUpstreamInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		TemplateID  int64             `json:"template_id,omitempty" doc:"Omit or 0 to use protocol and base_url instead"`
		Protocol    string            `json:"protocol,omitempty" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
		BaseURL     string            `json:"base_url,omitempty"`
		Name        string            `json:"name"`
		Key         string            `json:"key"`
		AllowImages bool              `json:"allow_images,omitempty"`
		Retry       *LLMUpstreamRetry `json:"retry,omitempty"`
	}
}

type UpdateGroupLLMUpstreamInput struct {
	GroupID            int64 `path:"group_id"`
	GroupLLMUpstreamID int64 `path:"group_llm_upstream_id"`
	Body               struct {
		Name        *string           `json:"name,omitempty"`
		Key         *string           `json:"key,omitempty"`
		BaseURL     *string           `json:"base_url,omitempty" doc:"Only for one without a template"`
		AllowImages *bool             `json:"allow_images,omitempty"`
		Retry       *LLMUpstreamRetry `json:"retry,omitempty"`
	}
}

type LLMUpstreamDelegationBody struct {
	Enabled bool `json:"enabled"`
}

type SetLLMUpstreamDelegationInput struct {
	GroupID int64 `path:"group_id"`
	Body    LLMUpstreamDelegationBody
}

type LLMUpstreamDelegationOutput struct {
	Body LLMUpstreamDelegationBody
}

func grantedGroupID(ctx context.Context, fallback int64) int64 {
	if g, ok := Granted(ctx); ok && g.Group != nil {
		return g.Group.ID
	}
	return fallback
}

func groupLLMUpstream(v llmupstreams.GroupLLMUpstreamView) GroupLLMUpstream {
	out := GroupLLMUpstream{
		ID: v.ID, Name: v.Name, BaseURL: v.BaseURL,
		Protocol: v.Protocol, Host: v.Host, KeyLast4: v.KeyLast4, AllowImages: v.AllowImages, Usable: v.Usable, UnusableReason: v.UnusableReason,
		CreatedBy: rootRef(v.CreatedBy), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		Retry: retryOut(v.Retry), Effective: effectiveOut(v.Effective), Warnings: warningsOut(v.Warnings),
	}
	if v.Template != nil {
		out.Template = &GroupTemplateRef{ID: v.Template.ID, Name: v.Template.Name}
	}
	return out
}

func groupLLMUpstreamsBody(v llmupstreams.GroupLLMUpstreamsView, quotas map[int64]llmupstreams.QuotaStatus) GroupLLMUpstreamsBody {
	b := GroupLLMUpstreamsBody{
		PlatformLLMUpstreams:  make([]GroupPlatformLLMUpstream, len(v.PlatformLLMUpstreams)),
		Templates:             make([]GroupTemplate, len(v.Templates)),
		GroupLLMUpstreams:     make([]GroupLLMUpstream, len(v.GroupLLMUpstreams)),
		GroupLLMUpstreamCount: v.GroupLLMUpstreamCount,
		GroupLLMUpstreamLimit: v.GroupLLMUpstreamLimit,
		CustomBaseURL:         v.CustomBaseURL,
		Delegation:            v.Delegation,
	}
	for i, c := range v.PlatformLLMUpstreams {
		models := make([]GroupPreset, len(c.Presets))
		for j, m := range c.Presets {
			models[j] = GroupPreset{ID: m.ID, DisplayName: m.DisplayName, ModelID: m.ModelID}
		}
		b.PlatformLLMUpstreams[i] = GroupPlatformLLMUpstream{ID: c.ID, Name: c.Name, Protocol: c.Protocol, AllowImages: c.AllowImages, Usable: c.Usable, UnusableReason: c.UnusableReason, Presets: models}
		if q, ok := quotas[c.ID]; ok {
			b.PlatformLLMUpstreams[i].Quota = groupQuotaStatus(q)
		}
	}
	for i, t := range v.Templates {
		b.Templates[i] = GroupTemplate{ID: t.ID, Name: t.Name, Protocol: t.Protocol, Host: t.Host}
	}
	for i, c := range v.GroupLLMUpstreams {
		b.GroupLLMUpstreams[i] = groupLLMUpstream(c)
	}
	return b
}

func groupLLMUpstreamOutput(v *llmupstreams.GroupLLMUpstreamView, err error) (*GroupLLMUpstreamOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &GroupLLMUpstreamOutput{Body: groupLLMUpstream(*v)}, nil
}

func RegisterGroupLLMUpstreams(api huma.API, svc *llmupstreams.Service, grp *groups.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, status int, action string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"groups"}, Errors: errs, DefaultStatus: status,
		}, action)
	}
	caller := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}

	huma.Register(api, op("listGroupLLMUpstreams", http.MethodGet, "/api/groups/{group_id}/llm-upstreams", "List the LLM upstreams a group can use", 0, authz.ActionGroupLLMUpstreamsView),
		func(ctx context.Context, in *GroupPathInput) (*GroupLLMUpstreamsOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			v, err := svc.ListForGroup(ctx, gid)
			if err != nil {
				return nil, mapErr(err)
			}
			qs, err := svc.QuotaStatus(ctx, gid)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupLLMUpstreamsOutput{Body: groupLLMUpstreamsBody(v, qs)}, nil
		})

	huma.Register(api, op("createGroupLLMUpstream", http.MethodPost, "/api/groups/{group_id}/llm-upstreams", "Create a group LLM upstream", http.StatusCreated, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *CreateGroupLLMUpstreamInput) (*GroupLLMUpstreamOutput, error) {
			return groupLLMUpstreamOutput(svc.CreateGroupLLMUpstream(ctx, caller(ctx), grantedGroupID(ctx, in.GroupID), llmupstreams.CreateGroupLLMUpstreamInput{
				TemplateID: in.Body.TemplateID, Protocol: in.Body.Protocol, BaseURL: in.Body.BaseURL,
				Name: in.Body.Name, Key: in.Body.Key, AllowImages: in.Body.AllowImages,
				Retry: retryIn(in.Body.Retry),
			}))
		})

	huma.Register(api, op("updateGroupLLMUpstream", http.MethodPatch, "/api/groups/{group_id}/llm-upstreams/{group_llm_upstream_id}", "Update a group LLM upstream", 0, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *UpdateGroupLLMUpstreamInput) (*GroupLLMUpstreamOutput, error) {
			return groupLLMUpstreamOutput(svc.UpdateGroupLLMUpstream(ctx, caller(ctx), grantedGroupID(ctx, in.GroupID), in.GroupLLMUpstreamID, llmupstreams.UpdateGroupLLMUpstreamInput{
				Name: in.Body.Name, Key: in.Body.Key, BaseURL: in.Body.BaseURL, AllowImages: in.Body.AllowImages,
				Retry: retryIn(in.Body.Retry),
			}))
		})

	huma.Register(api, op("deleteGroupLLMUpstream", http.MethodDelete, "/api/groups/{group_id}/llm-upstreams/{group_llm_upstream_id}", "Delete a group LLM upstream and its key", http.StatusNoContent, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *GroupLLMUpstreamPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteGroupLLMUpstream(ctx, grantedGroupID(ctx, in.GroupID), in.GroupLLMUpstreamID))
		})

	huma.Register(api, op("testGroupLLMUpstream", http.MethodPost, "/api/groups/{group_id}/llm-upstreams/{group_llm_upstream_id}/test", "Test a group LLM upstream's connection", 0, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *GroupLLMUpstreamPathInput) (*LLMUpstreamTestOutput, error) {
			return testOutput(svc.TestGroupLLMUpstream(ctx, grantedGroupID(ctx, in.GroupID), in.GroupLLMUpstreamID))
		})

	huma.Register(api, op("setLLMUpstreamDelegation", http.MethodPut, "/api/groups/{group_id}/llm-upstream-delegation", "Allow or disallow group admins to manage group LLM upstreams", 0, authz.ActionGroupLLMUpstreamsDelegate),
		func(ctx context.Context, in *SetLLMUpstreamDelegationInput) (*LLMUpstreamDelegationOutput, error) {
			if err := grp.SetLLMUpstreamDelegation(ctx, grantedGroupID(ctx, in.GroupID), in.Body.Enabled); err != nil {
				return nil, mapErr(err)
			}
			return &LLMUpstreamDelegationOutput{Body: LLMUpstreamDelegationBody{Enabled: in.Body.Enabled}}, nil
		})
}

func groupQuotaStatus(q llmupstreams.QuotaStatus) *GroupQuota {
	out := &GroupQuota{Unit: q.Unit, Period: q.Period, Used: q.Usage.Calls, NoTokenRequests: q.NoTokens, ResetAt: q.ResetAt}
	if q.Unit != llmupstreams.QuotaUnitTokens {
		l := q.Limit.Limit
		out.Limit = &l
		return out
	}
	out.InputTokens = &GroupQuotaMeter{q.Limit.InputTokens, q.Usage.InputTokens}
	out.OutputTokens = &GroupQuotaMeter{q.Limit.OutputTokens, q.Usage.OutputTokens}
	out.CacheTokens = &GroupQuotaMeter{q.Limit.CacheTokens, q.Usage.CacheTokens}
	return out
}

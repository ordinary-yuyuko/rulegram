package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

type GroupPreset struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
	ModelID     string `json:"model_id"`
}

type GroupPlatformChannel struct {
	ID             int64         `json:"id"`
	Name           string        `json:"name"`
	Protocol       string        `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
	Usable         bool          `json:"usable"`
	UnusableReason *string       `json:"unusable_reason" nullable:"true" doc:"channel_disabled, no_key or no_models; null when usable"`
	Models         []GroupPreset `json:"models"`
}

type GroupTemplate struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
	Host     string `json:"host"`
}

type GroupTemplateRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type GroupChannel struct {
	ID             int64            `json:"id"`
	Name           string           `json:"name"`
	Template       GroupTemplateRef `json:"template"`
	Protocol       string           `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible"`
	Host           string           `json:"host"`
	KeyLast4       *string          `json:"key_last4" nullable:"true"`
	Usable         bool             `json:"usable"`
	UnusableReason *string          `json:"unusable_reason" nullable:"true" doc:"template_disabled; null when usable"`
	CreatedBy      RootRef          `json:"created_by"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

type GroupChannelsBody struct {
	PlatformChannels  []GroupPlatformChannel `json:"platform_channels"`
	Templates         []GroupTemplate        `json:"templates"`
	GroupChannels     []GroupChannel         `json:"group_channels"`
	GroupChannelCount int                    `json:"group_channel_count"`
	GroupChannelLimit int                    `json:"group_channel_limit"`
	Delegation        bool                   `json:"delegation"`
}

type GroupChannelsOutput struct {
	Body GroupChannelsBody
}

type GroupChannelOutput struct {
	Body GroupChannel
}

type GroupChannelPathInput struct {
	GroupID        int64 `path:"group_id"`
	GroupChannelID int64 `path:"group_channel_id"`
}

type CreateGroupChannelInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		TemplateID int64  `json:"template_id"`
		Name       string `json:"name"`
		Key        string `json:"key"`
	}
}

type UpdateGroupChannelInput struct {
	GroupID        int64 `path:"group_id"`
	GroupChannelID int64 `path:"group_channel_id"`
	Body           struct {
		Name *string `json:"name,omitempty"`
		Key  *string `json:"key,omitempty"`
	}
}

type ChannelDelegationBody struct {
	Enabled bool `json:"enabled"`
}

type SetChannelDelegationInput struct {
	GroupID int64 `path:"group_id"`
	Body    ChannelDelegationBody
}

type ChannelDelegationOutput struct {
	Body ChannelDelegationBody
}

func grantedGroupID(ctx context.Context, fallback int64) int64 {
	if g, ok := Granted(ctx); ok && g.Group != nil {
		return g.Group.ID
	}
	return fallback
}

func groupLLMUpstream(v llmupstreams.GroupLLMUpstreamView) GroupChannel {
	return GroupChannel{
		ID: v.ID, Name: v.Name, Template: GroupTemplateRef{ID: v.Template.ID, Name: v.Template.Name},
		Protocol: v.Protocol, Host: v.Host, KeyLast4: v.KeyLast4, Usable: v.Usable, UnusableReason: v.UnusableReason,
		CreatedBy: rootRef(v.CreatedBy), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func groupLLMUpstreamsBody(v llmupstreams.GroupLLMUpstreamsView) GroupChannelsBody {
	b := GroupChannelsBody{
		PlatformChannels:  make([]GroupPlatformChannel, len(v.PlatformLLMUpstreams)),
		Templates:         make([]GroupTemplate, len(v.Templates)),
		GroupChannels:     make([]GroupChannel, len(v.GroupLLMUpstreams)),
		GroupChannelCount: v.GroupLLMUpstreamCount,
		GroupChannelLimit: v.GroupLLMUpstreamLimit,
		Delegation:        v.Delegation,
	}
	for i, c := range v.PlatformLLMUpstreams {
		models := make([]GroupPreset, len(c.Models))
		for j, m := range c.Models {
			models[j] = GroupPreset{ID: m.ID, DisplayName: m.DisplayName, ModelID: m.ModelID}
		}
		b.PlatformChannels[i] = GroupPlatformChannel{ID: c.ID, Name: c.Name, Protocol: c.Protocol, Usable: c.Usable, UnusableReason: c.UnusableReason, Models: models}
	}
	for i, t := range v.Templates {
		b.Templates[i] = GroupTemplate{ID: t.ID, Name: t.Name, Protocol: t.Protocol, Host: t.Host}
	}
	for i, c := range v.GroupLLMUpstreams {
		b.GroupChannels[i] = groupLLMUpstream(c)
	}
	return b
}

func groupLLMUpstreamOutput(v *llmupstreams.GroupLLMUpstreamView, err error) (*GroupChannelOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &GroupChannelOutput{Body: groupLLMUpstream(*v)}, nil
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

	huma.Register(api, op("listGroupChannels", http.MethodGet, "/api/groups/{group_id}/channels", "List the channels a group can use", 0, authz.ActionGroupLLMUpstreamsView),
		func(ctx context.Context, in *GroupPathInput) (*GroupChannelsOutput, error) {
			v, err := svc.ListForGroup(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupChannelsOutput{Body: groupLLMUpstreamsBody(v)}, nil
		})

	huma.Register(api, op("createGroupChannel", http.MethodPost, "/api/groups/{group_id}/channels", "Create a group channel", http.StatusCreated, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *CreateGroupChannelInput) (*GroupChannelOutput, error) {
			return groupLLMUpstreamOutput(svc.CreateGroupLLMUpstream(ctx, caller(ctx), grantedGroupID(ctx, in.GroupID), llmupstreams.CreateGroupLLMUpstreamInput{
				TemplateID: in.Body.TemplateID, Name: in.Body.Name, Key: in.Body.Key,
			}))
		})

	huma.Register(api, op("updateGroupChannel", http.MethodPatch, "/api/groups/{group_id}/channels/{group_channel_id}", "Update a group channel", 0, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *UpdateGroupChannelInput) (*GroupChannelOutput, error) {
			return groupLLMUpstreamOutput(svc.UpdateGroupLLMUpstream(ctx, caller(ctx), grantedGroupID(ctx, in.GroupID), in.GroupChannelID, llmupstreams.UpdateGroupLLMUpstreamInput{
				Name: in.Body.Name, Key: in.Body.Key,
			}))
		})

	huma.Register(api, op("deleteGroupChannel", http.MethodDelete, "/api/groups/{group_id}/channels/{group_channel_id}", "Delete a group channel and its key", http.StatusNoContent, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *GroupChannelPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteGroupLLMUpstream(ctx, grantedGroupID(ctx, in.GroupID), in.GroupChannelID))
		})

	huma.Register(api, op("testGroupChannel", http.MethodPost, "/api/groups/{group_id}/channels/{group_channel_id}/test", "Test a group channel's connection", 0, authz.ActionGroupLLMUpstreamsManage),
		func(ctx context.Context, in *GroupChannelPathInput) (*ChannelTestOutput, error) {
			return testOutput(svc.TestGroupLLMUpstream(ctx, grantedGroupID(ctx, in.GroupID), in.GroupChannelID))
		})

	huma.Register(api, op("setChannelDelegation", http.MethodPut, "/api/groups/{group_id}/channel-delegation", "Allow or disallow group admins to manage group channels", 0, authz.ActionGroupLLMUpstreamsDelegate),
		func(ctx context.Context, in *SetChannelDelegationInput) (*ChannelDelegationOutput, error) {
			if err := grp.SetLLMUpstreamDelegation(ctx, grantedGroupID(ctx, in.GroupID), in.Body.Enabled); err != nil {
				return nil, mapErr(err)
			}
			return &ChannelDelegationOutput{Body: ChannelDelegationBody{Enabled: in.Body.Enabled}}, nil
		})
}

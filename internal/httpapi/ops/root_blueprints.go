package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/groups"
)

type BotStatus struct {
	ID                      int64  `json:"-"`
	Username                string `json:"username"`
	CanReadAllGroupMessages bool   `json:"can_read_all_group_messages"`
}

type BlueprintSettings struct {
	GroupLimit      int `json:"group_limit" doc:"1 to 1000"`
	SendPerMinute   int `json:"send_per_minute" doc:"Messages a group's blueprints may send per minute, 1 to 20"`
	DryRunPerMinute int `json:"dry_run_per_minute" doc:"Dry runs a group may start per minute, 1 to 60"`
}

type AllBlueprintGCPreview struct {
	Groups   int `json:"groups"`
	Versions int `json:"versions"`
}

type GroupGCResult struct {
	GroupID int64   `json:"group_id"`
	Title   string  `json:"title"`
	Deleted int     `json:"deleted"`
	Error   *string `json:"error" nullable:"true" enum:"internal"`
}

type AllBlueprintGCRun struct {
	Results []GroupGCResult `json:"results"`
}

type GroupLimit struct {
	Count  int  `json:"count"`
	Limit  int  `json:"limit"`
	Custom bool `json:"custom"`
}

type GroupLimitsBody struct {
	Blueprints        GroupLimit `json:"blueprints"`
	GroupLLMUpstreams GroupLimit `json:"group_llm_upstreams"`
}

type SetBlueprintSettingsInput struct {
	Body BlueprintSettings
}

type SetGroupLimitsInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		BlueprintLimit   *int `json:"blueprint_limit" required:"true" nullable:"true" doc:"null falls back to the default"`
		LLMUpstreamLimit *int `json:"llm_upstream_limit" required:"true" nullable:"true" doc:"null falls back to the default"`
	}
}

type BotStatusOutput struct{ Body BotStatus }
type BlueprintSettingsOutput struct{ Body BlueprintSettings }
type AllBlueprintGCPreviewOutput struct{ Body AllBlueprintGCPreview }
type AllBlueprintGCRunOutput struct{ Body AllBlueprintGCRun }
type GroupLimitsOutput struct{ Body GroupLimitsBody }

func groupLimits(l blueprint.GroupLimits) GroupLimitsBody {
	return GroupLimitsBody{
		Blueprints:        GroupLimit{Count: l.Blueprints.Count, Limit: l.Blueprints.Limit, Custom: l.Blueprints.Custom},
		GroupLLMUpstreams: GroupLimit{Count: l.LLMUpstreams.Count, Limit: l.LLMUpstreams.Limit, Custom: l.LLMUpstreams.Custom},
	}
}

func RegisterRootBlueprints(api huma.API, bps *blueprint.Service, grp *groups.Service, bot BotStatus) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary, action string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs,
		}, action)
	}
	root := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}

	huma.Register(api, op("getBotStatus", http.MethodGet, "/api/root/bot-status", "The bot's getMe result at process start", authz.ActionInstanceGroups),
		func(ctx context.Context, _ *struct{}) (*BotStatusOutput, error) {
			return &BotStatusOutput{Body: bot}, nil
		})

	huma.Register(api, op("getBlueprintSettings", http.MethodGet, "/api/root/blueprint-settings", "Get the default per-group blueprint limit and the per-group send rate", authz.ActionInstanceBlueprints),
		func(ctx context.Context, _ *struct{}) (*BlueprintSettingsOutput, error) {
			n, err := bps.DefaultGroupLimit(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			spm, err := bps.SendPerMinute(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			dpm, err := bps.DryRunPerMinute(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintSettingsOutput{Body: BlueprintSettings{GroupLimit: n, SendPerMinute: spm, DryRunPerMinute: dpm}}, nil
		})

	huma.Register(api, op("setBlueprintSettings", http.MethodPut, "/api/root/blueprint-settings", "Set the default per-group blueprint limit and the per-group send rate", authz.ActionInstanceBlueprints),
		func(ctx context.Context, in *SetBlueprintSettingsInput) (*BlueprintSettingsOutput, error) {
			if err := bps.SetRootSettings(ctx, &in.Body.GroupLimit, &in.Body.SendPerMinute, &in.Body.DryRunPerMinute, root(ctx)); err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintSettingsOutput{Body: in.Body}, nil
		})

	huma.Register(api, op("previewAllBlueprintGC", http.MethodGet, "/api/root/blueprint-gc", "Count old blueprint versions that can be deleted in every group", authz.ActionInstanceBlueprints),
		func(ctx context.Context, _ *struct{}) (*AllBlueprintGCPreviewOutput, error) {
			g, v, err := bps.PreviewAllGC(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &AllBlueprintGCPreviewOutput{Body: AllBlueprintGCPreview{Groups: g, Versions: v}}, nil
		})

	huma.Register(api, op("runAllBlueprintGC", http.MethodPost, "/api/root/blueprint-gc", "Delete old blueprint versions in every group", authz.ActionInstanceBlueprints),
		func(ctx context.Context, _ *struct{}) (*AllBlueprintGCRunOutput, error) {
			rs, err := bps.RunAllGC(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &AllBlueprintGCRunOutput{Body: AllBlueprintGCRun{Results: make([]GroupGCResult, len(rs))}}
			for i, r := range rs {
				out.Body.Results[i] = GroupGCResult{GroupID: r.GroupID, Title: r.Title, Deleted: r.Deleted, Error: r.Error}
			}
			return out, nil
		})

	huma.Register(api, op("setGroupLimits", http.MethodPut, "/api/root/groups/{group_id}/limits", "Set or clear a group's own blueprint and group LLM upstream limits", authz.ActionInstanceBlueprints),
		func(ctx context.Context, in *SetGroupLimitsInput) (*GroupLimitsOutput, error) {
			if err := grp.SetLimits(ctx, in.GroupID, in.Body.BlueprintLimit, in.Body.LLMUpstreamLimit); err != nil {
				return nil, mapErr(err)
			}
			ls, err := bps.GroupLimitsFor(ctx, []int64{in.GroupID})
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupLimitsOutput{Body: groupLimits(ls[in.GroupID])}, nil
		})
}

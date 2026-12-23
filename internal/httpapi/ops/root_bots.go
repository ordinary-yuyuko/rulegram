package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/rulegram/internal/authz"
	"github.com/madousho-ai/rulegram/internal/userbots"
)

type InstanceBotGrantBody struct {
	Exception *bool `json:"exception" nullable:"true" doc:"null follows the access mode"`
	Default   bool  `json:"default" doc:"What the access mode allows: yes in allowlist mode, no in open mode"`
	Effective bool  `json:"effective"`
}

type InstanceBotGrantOutput struct{ Body InstanceBotGrantBody }

type SetInstanceBotGrantInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Exception *bool `json:"exception" required:"true" nullable:"true" doc:"null follows the access mode"`
	}
}

func RegisterRootBots(api huma.API, ubs *userbots.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs,
		}, authz.ActionInstanceBots)
	}
	get := func(ctx context.Context, groupID int64) (*InstanceBotGrantOutput, error) {
		g, err := ubs.InstanceGrant(ctx, groupID)
		if err != nil {
			return nil, mapErr(err)
		}
		return &InstanceBotGrantOutput{Body: InstanceBotGrantBody{Exception: g.Exception, Default: g.Default, Effective: g.Effective}}, nil
	}

	huma.Register(api, op("getInstanceBotGrant", http.MethodGet, "/api/root/groups/{group_id}/instance-bot-grant", "Get whether a group may use the instance bot"),
		func(ctx context.Context, in *GroupGrantsPathInput) (*InstanceBotGrantOutput, error) {
			return get(ctx, in.GroupID)
		})

	huma.Register(api, op("setInstanceBotGrant", http.MethodPut, "/api/root/groups/{group_id}/instance-bot-grant", "Set Root's exception for a group's use of the instance bot"),
		func(ctx context.Context, in *SetInstanceBotGrantInput) (*InstanceBotGrantOutput, error) {
			if err := ubs.SetInstanceGrant(ctx, in.GroupID, in.Body.Exception); err != nil {
				return nil, mapErr(err)
			}
			return get(ctx, in.GroupID)
		})
}

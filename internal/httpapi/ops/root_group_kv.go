package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
)

type GroupKVSettings struct {
	ItemLimit int `json:"item_limit" doc:"Default item limit per group, 1 to 10000000; -1 is unlimited"`
	Rate      int `json:"rate" doc:"Default KV commands per second per group, 1 to 1000; -1 is unlimited, together with burst"`
	Burst     int `json:"burst" doc:"Default burst per group, 1 to 10000; -1 is unlimited, together with rate"`
}

type GroupKVLimitsRequest struct {
	ItemLimit *int `json:"item_limit" required:"true" nullable:"true" doc:"null uses the instance default; -1 is unlimited"`
	Rate      *int `json:"rate" required:"true" nullable:"true" doc:"null uses the instance default, together with burst; -1 is unlimited"`
	Burst     *int `json:"burst" required:"true" nullable:"true" doc:"null uses the instance default, together with rate; -1 is unlimited"`
	Disabled  bool `json:"disabled"`
}

type GroupKVLimitValue struct {
	Value  int  `json:"value" doc:"-1 is unlimited"`
	Custom bool `json:"custom" doc:"Set for this group, not the instance default"`
}

type GroupKVLimits struct {
	ItemLimit GroupKVLimitValue `json:"item_limit"`
	Rate      GroupKVLimitValue `json:"rate"`
	Burst     GroupKVLimitValue `json:"burst"`
	Disabled  bool              `json:"disabled"`
	Used      int64             `json:"used" doc:"Items in use, not counting expired keys"`
}

type RootGroupKV struct {
	Used     int64 `json:"used" doc:"Items in use, not counting expired keys"`
	Limit    int   `json:"limit" doc:"-1 is unlimited"`
	Busy24h  int64 `json:"busy_24h" doc:"KV nodes failed because the group KV store was busy in the last 24 hours; 0 when unknown"`
	Disabled bool  `json:"disabled"`
}

type SetGroupKVSettingsInput struct {
	Body GroupKVSettings
}

type GroupKVLimitsInput struct {
	GroupID int64 `path:"group_id"`
}

type SetGroupKVLimitsInput struct {
	GroupID int64 `path:"group_id"`
	Body    GroupKVLimitsRequest
}

type GroupKVSettingsOutput struct{ Body GroupKVSettings }
type GroupKVLimitsOutput struct{ Body GroupKVLimits }

func RegisterRootGroupKV(api huma.API, svc *groupkv.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string) huma.Operation {
		return Action(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"root"}, Errors: errs},
			authz.ActionInstanceBlueprints)
	}
	settings := func(ctx context.Context) (*GroupKVSettingsOutput, error) {
		l, err := svc.Defaults(ctx)
		if err != nil {
			return nil, mapErr(err)
		}
		return &GroupKVSettingsOutput{Body: GroupKVSettings{ItemLimit: l.ItemLimit, Rate: l.Rate, Burst: l.Burst}}, nil
	}
	limits := func(ctx context.Context, gid int64) (*GroupKVLimitsOutput, error) {
		e, err := svc.Effective(ctx, gid)
		if err != nil {
			return nil, mapErr(err)
		}
		st, err := svc.Status(ctx, gid)
		if err != nil {
			return nil, mapErr(err)
		}
		return &GroupKVLimitsOutput{Body: GroupKVLimits{
			ItemLimit: GroupKVLimitValue{Value: e.ItemLimit, Custom: e.OwnItemLimit},
			Rate:      GroupKVLimitValue{Value: e.Rate, Custom: e.OwnRate},
			Burst:     GroupKVLimitValue{Value: e.Burst, Custom: e.OwnRate},
			Disabled:  e.Disabled, Used: st.Used,
		}}, nil
	}

	huma.Register(api, op("getGroupKVSettings", http.MethodGet, "/api/root/group-kv-settings", "Get the default group KV store limits"),
		func(ctx context.Context, _ *struct{}) (*GroupKVSettingsOutput, error) { return settings(ctx) })

	huma.Register(api, op("setGroupKVSettings", http.MethodPut, "/api/root/group-kv-settings", "Set the default group KV store limits"),
		func(ctx context.Context, in *SetGroupKVSettingsInput) (*GroupKVSettingsOutput, error) {
			c, _ := Caller(ctx)
			b := in.Body
			if err := svc.SetDefaults(ctx, groupkv.Limits{ItemLimit: b.ItemLimit, Rate: b.Rate, Burst: b.Burst}, c.TelegramID); err != nil {
				return nil, mapErr(err)
			}
			return settings(ctx)
		})

	huma.Register(api, op("getGroupKVLimits", http.MethodGet, "/api/root/groups/{group_id}/kv", "Get a group's KV store limits and switch"),
		func(ctx context.Context, in *GroupKVLimitsInput) (*GroupKVLimitsOutput, error) {
			return limits(ctx, in.GroupID)
		})

	huma.Register(api, op("setGroupKVLimits", http.MethodPut, "/api/root/groups/{group_id}/kv", "Set a group's KV store limits and switch"),
		func(ctx context.Context, in *SetGroupKVLimitsInput) (*GroupKVLimitsOutput, error) {
			b := in.Body
			if err := svc.SetGroup(ctx, in.GroupID, groupkv.GroupSettings{ItemLimit: b.ItemLimit, Rate: b.Rate, Burst: b.Burst, Disabled: b.Disabled}); err != nil {
				return nil, mapErr(err)
			}
			return limits(ctx, in.GroupID)
		})
}

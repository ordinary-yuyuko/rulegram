package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/retention"
)

type RetentionPair struct {
	Records *int `json:"records" required:"true" nullable:"true" doc:"null is unlimited"`
	Days    *int `json:"days" required:"true" nullable:"true" doc:"null is unlimited"`
}

type RetentionOwn struct {
	Records *int `json:"records" required:"true" nullable:"true" doc:"null is not set"`
	Days    *int `json:"days" required:"true" nullable:"true" doc:"null is not set"`
}

type RetentionCapped struct {
	Records bool `json:"records"`
	Days    bool `json:"days"`
}

type GroupRetention struct {
	Effective RetentionPair   `json:"effective" doc:"What the group's records are deleted by"`
	Cap       RetentionPair   `json:"cap" doc:"What Root allows this group"`
	CapCustom bool            `json:"cap_custom" doc:"The cap is Root's exception for this group, not the instance default"`
	Own       RetentionOwn    `json:"own" doc:"What the group owner set"`
	Capped    RetentionCapped `json:"capped" doc:"The owner's value is wider than the cap, so the cap applies"`
}

type RetentionSettings struct {
	Records   *int `json:"records" required:"true" nullable:"true" doc:"Default record count per group, 1 to 10000000; null is unlimited"`
	Days      *int `json:"days" required:"true" nullable:"true" doc:"Default days per group, 1 to 3650; null is unlimited"`
	UsageDays *int `json:"usage_days" required:"true" nullable:"true" doc:"Days usage records are kept, 35 to 3650; null is unlimited"`
}

type GroupRetentionInput struct {
	GroupID int64 `path:"group_id"`
}

type SetGroupRetentionInput struct {
	GroupID int64 `path:"group_id"`
	Body    RetentionOwn
}

type SetGroupRetentionCapInput struct {
	GroupID int64 `path:"group_id"`
	Body    RetentionPair
}

type SetRetentionSettingsInput struct {
	Body RetentionSettings
}

type GroupRetentionOutput struct{ Body GroupRetention }
type RetentionSettingsOutput struct{ Body RetentionSettings }

func fromLimit(n int) *int {
	if n == retention.Unlimited {
		return nil
	}
	return &n
}

func toLimit(p *int) int {
	if p == nil {
		return retention.Unlimited
	}
	if *p == retention.Unlimited {
		return 0
	}
	return *p
}

func retentionPair(l retention.Limits) RetentionPair {
	return RetentionPair{Records: fromLimit(l.Records), Days: fromLimit(l.Days)}
}

func groupRetention(e retention.Effective) GroupRetention {
	return GroupRetention{
		Effective: retentionPair(e.Limits), Cap: retentionPair(e.Cap), CapCustom: e.CapCustom,
		Own:    RetentionOwn{Records: e.Own.Records, Days: e.Own.Days},
		Capped: RetentionCapped{Records: e.Capped.Records, Days: e.Capped.Days},
	}
}

func RegisterRetention(api huma.API, svc *retention.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary, tag, action string) huma.Operation {
		return Action(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}, Errors: errs}, action)
	}
	read := func(ctx context.Context, gid int64) (*GroupRetentionOutput, error) {
		e, err := svc.Group(ctx, gid)
		if err != nil {
			return nil, mapErr(err)
		}
		return &GroupRetentionOutput{Body: groupRetention(e)}, nil
	}

	huma.Register(api, op("getGroupRetention", http.MethodGet, "/api/groups/{group_id}/retention", "Get how long a group's execution records and action logs are kept", "groups", authz.ActionGroupRecordsView),
		func(ctx context.Context, in *GroupRetentionInput) (*GroupRetentionOutput, error) {
			return read(ctx, grantedGroupID(ctx, in.GroupID))
		})

	huma.Register(api, op("setGroupRetention", http.MethodPut, "/api/groups/{group_id}/retention", "Set the group owner's own retention, no wider than the cap", "groups", authz.ActionGroupRetentionManage),
		func(ctx context.Context, in *SetGroupRetentionInput) (*GroupRetentionOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if err := svc.SetOwn(ctx, gid, retention.Own{Records: in.Body.Records, Days: in.Body.Days}); err != nil {
				return nil, mapErr(err)
			}
			return read(ctx, gid)
		})

	huma.Register(api, op("getRetentionSettings", http.MethodGet, "/api/root/retention-settings", "Get the default retention and how long usage records are kept", "root", authz.ActionInstanceBlueprints),
		func(ctx context.Context, _ *struct{}) (*RetentionSettingsOutput, error) {
			def, err := svc.Defaults(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			u, err := svc.UsageDays(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &RetentionSettingsOutput{Body: RetentionSettings{Records: fromLimit(def.Records), Days: fromLimit(def.Days), UsageDays: fromLimit(u)}}, nil
		})

	huma.Register(api, op("setRetentionSettings", http.MethodPut, "/api/root/retention-settings", "Set the default retention and how long usage records are kept", "root", authz.ActionInstanceBlueprints),
		func(ctx context.Context, in *SetRetentionSettingsInput) (*RetentionSettingsOutput, error) {
			c, _ := Caller(ctx)
			def := retention.Limits{Records: toLimit(in.Body.Records), Days: toLimit(in.Body.Days)}
			if err := svc.SetInstance(ctx, def, toLimit(in.Body.UsageDays), c.TelegramID); err != nil {
				return nil, mapErr(err)
			}
			return &RetentionSettingsOutput{Body: in.Body}, nil
		})

	huma.Register(api, op("setGroupRetentionCap", http.MethodPut, "/api/root/groups/{group_id}/retention-cap", "Set Root's retention exception for a group", "root", authz.ActionInstanceBlueprints),
		func(ctx context.Context, in *SetGroupRetentionCapInput) (*GroupRetentionOutput, error) {
			if err := svc.SetException(ctx, in.GroupID, retention.Limits{Records: toLimit(in.Body.Records), Days: toLimit(in.Body.Days)}); err != nil {
				return nil, mapErr(err)
			}
			return read(ctx, in.GroupID)
		})

	huma.Register(api, op("deleteGroupRetentionCap", http.MethodDelete, "/api/root/groups/{group_id}/retention-cap", "Remove Root's retention exception for a group", "root", authz.ActionInstanceBlueprints),
		func(ctx context.Context, in *GroupRetentionInput) (*GroupRetentionOutput, error) {
			if err := svc.ClearException(ctx, in.GroupID); err != nil {
				return nil, mapErr(err)
			}
			return read(ctx, in.GroupID)
		})
}

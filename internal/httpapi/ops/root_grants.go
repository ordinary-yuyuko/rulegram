package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/grants"
)

type GrantSet struct {
	References      bool `json:"references"`
	PublicPages     bool `json:"public_pages"`
	Images          bool `json:"images"`
	PersonalChannel bool `json:"personal_channel"`
	ImageStorage    bool `json:"image_storage"`
}

type GrantExceptions struct {
	References      *bool `json:"references" required:"true" nullable:"true" doc:"null falls back to the default"`
	PublicPages     *bool `json:"public_pages" required:"true" nullable:"true" doc:"null falls back to the default"`
	Images          *bool `json:"images" required:"true" nullable:"true" doc:"null falls back to the default"`
	PersonalChannel *bool `json:"personal_channel" required:"true" nullable:"true" doc:"null falls back to the default"`
	ImageStorage    *bool `json:"image_storage" required:"true" nullable:"true" doc:"null falls back to the default"`
}

type GroupGrants struct {
	Exceptions GrantExceptions `json:"exceptions"`
	Defaults   GrantSet        `json:"defaults"`
	Effective  GrantSet        `json:"effective"`
	Custom     bool            `json:"custom"`
}

type GrantSetOutput struct{ Body GrantSet }
type GroupGrantsOutput struct{ Body GroupGrants }

type SetGrantDefaultsInput struct {
	Body GrantSet
}

type GroupGrantsPathInput struct {
	GroupID int64 `path:"group_id"`
}

type SetGroupGrantsInput struct {
	GroupID int64 `path:"group_id"`
	Body    GrantExceptions
}

func grantSet(s grants.Set) GrantSet {
	return GrantSet{References: s.References, PublicPages: s.PublicPages, Images: s.Images, PersonalChannel: s.PersonalChannel, ImageStorage: s.ImageStorage}
}

func groupGrants(v grants.GroupView) GroupGrants {
	e := v.Exceptions
	return GroupGrants{
		Exceptions: GrantExceptions{References: e.References, PublicPages: e.PublicPages, Images: e.Images, PersonalChannel: e.PersonalChannel, ImageStorage: e.ImageStorage},
		Defaults:   grantSet(v.Defaults),
		Effective:  grantSet(v.Effective),
		Custom:     v.Custom,
	}
}

func RegisterRootGrants(api huma.API, svc *grants.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs,
		}, authz.ActionInstanceBlueprints)
	}
	root := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}

	huma.Register(api, op("getGrantDefaults", http.MethodGet, "/api/root/grants", "Get the default material enrichment and image storage grants"),
		func(ctx context.Context, _ *struct{}) (*GrantSetOutput, error) {
			s, err := svc.Defaults(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GrantSetOutput{Body: grantSet(s)}, nil
		})

	huma.Register(api, op("setGrantDefaults", http.MethodPut, "/api/root/grants", "Replace the default material enrichment and image storage grants"),
		func(ctx context.Context, in *SetGrantDefaultsInput) (*GrantSetOutput, error) {
			b := in.Body
			if err := svc.SetDefaults(ctx, grants.Set{References: b.References, PublicPages: b.PublicPages, Images: b.Images,
				PersonalChannel: b.PersonalChannel, ImageStorage: b.ImageStorage}, root(ctx)); err != nil {
				return nil, mapErr(err)
			}
			s, err := svc.Defaults(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GrantSetOutput{Body: grantSet(s)}, nil
		})

	huma.Register(api, op("getGroupGrants", http.MethodGet, "/api/root/groups/{group_id}/grants", "Get a group's grant exceptions, the defaults and the effective grants"),
		func(ctx context.Context, in *GroupGrantsPathInput) (*GroupGrantsOutput, error) {
			v, err := svc.Group(ctx, in.GroupID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupGrantsOutput{Body: groupGrants(v)}, nil
		})

	huma.Register(api, op("setGroupGrants", http.MethodPut, "/api/root/groups/{group_id}/grants", "Replace a group's grant exceptions"),
		func(ctx context.Context, in *SetGroupGrantsInput) (*GroupGrantsOutput, error) {
			b := in.Body
			if _, err := svc.SetGroup(ctx, in.GroupID, grants.Exceptions{References: b.References, PublicPages: b.PublicPages, Images: b.Images,
				PersonalChannel: b.PersonalChannel, ImageStorage: b.ImageStorage}); err != nil {
				return nil, mapErr(err)
			}
			v, err := svc.Group(ctx, in.GroupID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupGrantsOutput{Body: groupGrants(v)}, nil
		})
}

type LookupBudget struct {
	Lookups       int `json:"lookups" doc:"Real lookups allowed per task, 1-50"`
	WindowSeconds int `json:"window_seconds" doc:"Seconds from a task's first real lookup during which lookups are allowed, 1-60"`
}

type LookupBudgetOverride struct {
	Lookups       *int `json:"lookups" required:"true" nullable:"true" doc:"1-50; null falls back to the default"`
	WindowSeconds *int `json:"window_seconds" required:"true" nullable:"true" doc:"1-60; null falls back to the default"`
}

type GroupLookupBudget struct {
	Override  LookupBudgetOverride `json:"override"`
	Defaults  LookupBudget         `json:"defaults"`
	Effective LookupBudget         `json:"effective"`
	Custom    bool                 `json:"custom"`
}

type LookupBudgetOutput struct{ Body LookupBudget }
type GroupLookupBudgetOutput struct{ Body GroupLookupBudget }

type SetLookupBudgetDefaultsInput struct {
	Body LookupBudget
}

type SetGroupLookupBudgetInput struct {
	GroupID int64 `path:"group_id"`
	Body    LookupBudgetOverride
}

func lookupBudget(b grants.Budget) LookupBudget {
	return LookupBudget{Lookups: b.Lookups, WindowSeconds: b.Window}
}

func groupLookupBudget(v grants.GroupBudgetView) GroupLookupBudget {
	return GroupLookupBudget{
		Override:  LookupBudgetOverride{Lookups: v.Override.Lookups, WindowSeconds: v.Override.Window},
		Defaults:  lookupBudget(v.Defaults),
		Effective: lookupBudget(v.Effective),
		Custom:    v.Custom,
	}
}

func RegisterRootLookupBudget(api huma.API, svc *grants.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs,
		}, authz.ActionInstanceBlueprints)
	}

	huma.Register(api, op("getLookupBudgetDefaults", http.MethodGet, "/api/root/lookup-budget", "Get the default per-task lookup budget for material enrichment"),
		func(ctx context.Context, _ *struct{}) (*LookupBudgetOutput, error) {
			b, err := svc.BudgetDefaults(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &LookupBudgetOutput{Body: lookupBudget(b)}, nil
		})

	huma.Register(api, op("setLookupBudgetDefaults", http.MethodPut, "/api/root/lookup-budget", "Replace the default per-task lookup budget for material enrichment"),
		func(ctx context.Context, in *SetLookupBudgetDefaultsInput) (*LookupBudgetOutput, error) {
			c, _ := Caller(ctx)
			if err := svc.SetBudgetDefaults(ctx, grants.Budget{Lookups: in.Body.Lookups, Window: in.Body.WindowSeconds}, c.TelegramID); err != nil {
				return nil, mapErr(err)
			}
			b, err := svc.BudgetDefaults(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return &LookupBudgetOutput{Body: lookupBudget(b)}, nil
		})

	huma.Register(api, op("getGroupLookupBudget", http.MethodGet, "/api/root/groups/{group_id}/lookup-budget", "Get a group's lookup budget override, the default and the effective budget"),
		func(ctx context.Context, in *GroupGrantsPathInput) (*GroupLookupBudgetOutput, error) {
			v, err := svc.GroupBudget(ctx, in.GroupID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupLookupBudgetOutput{Body: groupLookupBudget(v)}, nil
		})

	huma.Register(api, op("setGroupLookupBudget", http.MethodPut, "/api/root/groups/{group_id}/lookup-budget", "Replace a group's lookup budget override"),
		func(ctx context.Context, in *SetGroupLookupBudgetInput) (*GroupLookupBudgetOutput, error) {
			if err := svc.SetGroupBudget(ctx, in.GroupID, grants.BudgetOverride{Lookups: in.Body.Lookups, Window: in.Body.WindowSeconds}); err != nil {
				return nil, mapErr(err)
			}
			v, err := svc.GroupBudget(ctx, in.GroupID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupLookupBudgetOutput{Body: groupLookupBudget(v)}, nil
		})
}

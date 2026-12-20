package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/grants"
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

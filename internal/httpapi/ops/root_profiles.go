package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/profiles"
)

type ProfileCacheKind struct {
	Kind           string `json:"kind" enum:"sender"`
	TTLSeconds     int    `json:"ttl_seconds"`
	DefaultSeconds int    `json:"default_seconds"`
	MaxSeconds     int    `json:"max_seconds"`
}

type ProfileCache struct {
	Kinds []ProfileCacheKind `json:"kinds"`
}

type ProfileCacheTTL struct {
	Kind       string `json:"kind"`
	TTLSeconds int    `json:"ttl_seconds"`
}

type SetProfileCacheInput struct {
	Body struct {
		Kinds []ProfileCacheTTL `json:"kinds"`
	}
}

type ClearProfileCacheInput struct {
	Body struct {
		Kind *string `json:"kind" required:"true" nullable:"true" doc:"null clears every kind"`
	}
}

type ProfileCacheOutput struct{ Body ProfileCache }

func RegisterRootProfiles(api huma.API, svc *profiles.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, status int) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs, DefaultStatus: status,
		}, authz.ActionInstanceProfiles)
	}
	root := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}
	const base = "/api/root/profile-cache"
	get := func(ctx context.Context) (*ProfileCacheOutput, error) {
		ks, err := svc.Kinds(ctx)
		if err != nil {
			return nil, mapErr(err)
		}
		out := &ProfileCacheOutput{Body: ProfileCache{Kinds: make([]ProfileCacheKind, len(ks))}}
		for i, k := range ks {
			out.Body.Kinds[i] = ProfileCacheKind{
				Kind: string(k.Kind), TTLSeconds: int(k.TTL / time.Second),
				DefaultSeconds: int(k.Default / time.Second), MaxSeconds: int(k.Max / time.Second),
			}
		}
		return out, nil
	}

	huma.Register(api, op("getProfileCache", http.MethodGet, base, "Get the profile cache time of each kind", 0),
		func(ctx context.Context, _ *struct{}) (*ProfileCacheOutput, error) {
			return get(ctx)
		})

	huma.Register(api, op("setProfileCache", http.MethodPut, base, "Set the profile cache time of the listed kinds", 0),
		func(ctx context.Context, in *SetProfileCacheInput) (*ProfileCacheOutput, error) {
			for _, k := range in.Body.Kinds {
				if err := svc.SetTTL(ctx, profiles.Kind(k.Kind), time.Duration(k.TTLSeconds)*time.Second, root(ctx)); err != nil {
					return nil, mapErr(err)
				}
			}
			return get(ctx)
		})

	huma.Register(api, op("clearProfileCache", http.MethodPost, base+"/clear", "Clear cached profiles of one kind, or of every kind", http.StatusNoContent),
		func(ctx context.Context, in *ClearProfileCacheInput) (*struct{}, error) {
			var kinds []profiles.Kind
			if in.Body.Kind != nil {
				kinds = append(kinds, profiles.Kind(*in.Body.Kind))
			}
			return nil, mapErr(svc.Clear(ctx, kinds...))
		})
}

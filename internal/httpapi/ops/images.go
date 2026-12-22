package ops

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/imagestore"
)

type GroupImageInput struct {
	GroupID int64  `path:"group_id"`
	Key     string `path:"key" pattern:"^[A-Za-z0-9_-]{1,70}$" doc:"Image key, as in the key field of an image entry"`
}

type GroupImageOutput struct {
	ContentType  string `header:"Content-Type"`
	NoSniff      string `header:"X-Content-Type-Options"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

const reasonImageNotFound = "image_not_found"

func RegisterImages(api huma.API, imgs *imagestore.Store) {
	huma.Register(api, Action(huma.Operation{
		OperationID: "getGroupImage", Method: http.MethodGet, Path: "/api/groups/{group_id}/images/{key}",
		Summary: "Get a stored image that one of the group's execution records or execution logs refers to",
		Tags:    []string{"records"},
		Errors:  []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "The PNG",
				Content:     map[string]*huma.MediaType{"image/png": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}},
			},
		},
	}, authz.ActionGroupRecordsView),
		func(ctx context.Context, in *GroupImageInput) (*GroupImageOutput, error) {
			b, err := imgs.Read(ctx, grantedGroupID(ctx, in.GroupID), in.Key)
			if errors.Is(err, imagestore.ErrNotFound) {
				return nil, huma.ErrorWithHeaders(huma.Error404NotFound("image not found"), http.Header{"X-Rulegram-Reason": {reasonImageNotFound}})
			}
			if err != nil {
				return nil, mapErr(err)
			}
			return &GroupImageOutput{ContentType: "image/png", NoSniff: "nosniff", CacheControl: "private, max-age=3600", Body: b}, nil
		})
}

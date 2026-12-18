package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/auth"
	"github.com/ordinary-yuyuko/rulegram/internal/httpapi/middleware"
)

type SessionItem struct {
	ID         string    `json:"id"`
	Browser    string    `json:"browser"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	Current    bool      `json:"current"`
}

type SessionsOutput struct {
	Body struct {
		Sessions []SessionItem `json:"sessions"`
	}
}

type DeleteSessionInput struct {
	ID string `path:"id"`
}

type DeleteSessionOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

func RegisterSessions(api huma.API, svc *auth.Service, secure bool) {
	huma.Register(api, huma.Operation{
		OperationID: "listSessions",
		Method:      http.MethodGet,
		Path:        "/api/sessions",
		Summary:     "List the current user's sessions",
		Tags:        []string{"sessions"},
		Security:    secured,
		Errors:      []int{http.StatusUnauthorized, http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*SessionsOutput, error) {
		list, err := svc.ListMySessions(ctx)
		if err != nil {
			return nil, mapErr(err)
		}
		out := &SessionsOutput{}
		out.Body.Sessions = make([]SessionItem, 0, len(list))
		for _, s := range list {
			out.Body.Sessions = append(out.Body.Sessions, SessionItem(s))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "deleteSession",
		Method:        http.MethodDelete,
		Path:          "/api/sessions/{id}",
		Summary:       "Revoke one of the current user's sessions",
		Tags:          []string{"sessions"},
		Security:      secured,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *DeleteSessionInput) (*DeleteSessionOutput, error) {
		wasCurrent, err := svc.RevokeMySession(ctx, in.ID)
		if err != nil {
			return nil, mapErr(err)
		}
		out := &DeleteSessionOutput{}
		if wasCurrent {
			out.SetCookie = []http.Cookie{middleware.ClearSessionCookie(secure)}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "deleteAllSessions",
		Method:        http.MethodDelete,
		Path:          "/api/sessions",
		Summary:       "Revoke all of the current user's sessions",
		Tags:          []string{"sessions"},
		Security:      secured,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*DeleteSessionOutput, error) {
		if err := svc.RevokeAllMySessions(ctx); err != nil {
			return nil, mapErr(err)
		}
		return &DeleteSessionOutput{SetCookie: []http.Cookie{middleware.ClearSessionCookie(secure)}}, nil
	})
}

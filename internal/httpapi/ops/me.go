package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/httpapi/middleware"
)

type MeBody struct {
	TelegramID  int64   `json:"telegram_id"`
	Username    *string `json:"username,omitempty" required:"false"`
	DisplayName string  `json:"display_name"`
	IsRoot      bool    `json:"is_root"`
	Scope       string  `json:"scope" enum:"full,bots"`
}

type MeOutput struct {
	Body MeBody
}

type LogoutOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

func RegisterMe(api huma.API, svc *auth.Service, secure bool) {
	huma.Register(api, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/api/me",
		Summary:     "Get the current user",
		Tags:        []string{"me"},
		Security:    secured,
		Errors:      []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		cur, ok := auth.CurrentFrom(ctx)
		if !ok {
			return nil, mapErr(auth.ErrUnauthenticated)
		}
		u := cur.User
		return &MeOutput{Body: MeBody{
			TelegramID:  u.TelegramID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			IsRoot:      svc.IsRoot(u.TelegramID),
			Scope:       Scope(ctx),
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/api/auth/logout",
		Summary:       "Log out the current session",
		Tags:          []string{"auth"},
		Security:      secured,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		if err := svc.Logout(ctx); err != nil {
			return nil, mapErr(err)
		}
		return &LogoutOutput{SetCookie: []http.Cookie{middleware.ClearSessionCookie(secure)}}, nil
	})
}

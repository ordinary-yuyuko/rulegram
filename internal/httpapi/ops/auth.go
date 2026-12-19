package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/auth"
	"github.com/ordinary-yuyuko/rulegram/internal/clientinfo"
	"github.com/ordinary-yuyuko/rulegram/internal/httpapi/middleware"
)

type LoginCookieInput struct {
	Login string `cookie:"rg_login"`
}

type LoginRequestBody struct {
	DeepLink  string    `json:"deep_link"`
	Digits    int       `json:"digits"`
	ExpiresAt time.Time `json:"expires_at"`
}

type CreateLoginRequestOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
	Body      LoginRequestBody
}

type PollBody struct {
	Status string `json:"status" enum:"pending,confirmed,cancelled,expired,not_eligible"`
}

type PollOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
	Body      PollBody
}

func RegisterAuth(api huma.API, svc *auth.Service, secure bool) {
	huma.Register(api, huma.Operation{
		OperationID:   "createLoginRequest",
		Method:        http.MethodPost,
		Path:          "/api/auth/login-requests",
		Summary:       "Create a login request",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusTooManyRequests, http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *LoginCookieInput) (*CreateLoginRequestOutput, error) {
		info, _ := clientinfo.FromContext(ctx)
		view, cookie, err := svc.CreateLoginRequest(ctx, info, in.Login)
		if err != nil {
			return nil, mapErr(err)
		}
		return &CreateLoginRequestOutput{
			SetCookie: []http.Cookie{middleware.LoginCookie(cookie, secure)},
			Body:      LoginRequestBody{DeepLink: view.DeepLink, Digits: view.Digits, ExpiresAt: view.ExpiresAt.UTC()},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "pollLoginRequest",
		Method:      http.MethodPost,
		Path:        "/api/auth/login-requests/current/poll",
		Summary:     "Poll the current login request",
		Tags:        []string{"auth"},
		Errors:      []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *LoginCookieInput) (*PollOutput, error) {
		status, token, err := svc.Poll(ctx, in.Login)
		if err != nil {
			return nil, mapErr(err)
		}
		out := &PollOutput{Body: PollBody{Status: status}}
		if status == auth.StatusConfirmed {
			out.SetCookie = []http.Cookie{middleware.SessionCookie(token, secure), middleware.ClearLoginCookie(secure)}
		}
		return out, nil
	})
}

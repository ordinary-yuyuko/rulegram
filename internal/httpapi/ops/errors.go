package ops

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/access"
	"github.com/ordinary-yuyuko/rulegram/internal/auth"
	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/profiles"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const CookieAuth = "cookieAuth"

var secured = []map[string][]string{{CookieAuth: {}}}

func mapErr(err error) error {
	var rl *auth.ErrRateLimited
	var se huma.StatusError
	var oe *llmupstreams.OpError
	var be *blueprint.OpError
	var pe *profiles.InvalidInputError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se):
		return err
	case errors.As(err, &rl):
		secs := max(1, int(math.Ceil(rl.RetryAfter.Seconds())))
		return huma.ErrorWithHeaders(
			huma.NewError(http.StatusTooManyRequests, "too many login requests"),
			http.Header{"Retry-After": {strconv.Itoa(secs)}},
		)
	case errors.Is(err, auth.ErrUnauthenticated):
		return huma.Error401Unauthorized("login required")
	case errors.Is(err, auth.ErrNotFound), errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, store.ErrDuplicate):
		return huma.Error409Conflict("already exists")
	case errors.Is(err, access.ErrConflict):
		return huma.Error409Conflict("conflict")
	case errors.Is(err, access.ErrInvalid):
		return huma.Error400BadRequest("invalid request")
	case errors.As(err, &oe):
		return opErr(oe)
	case errors.As(err, &be):
		return blueprintOpErr(be)
	case errors.Is(err, groups.ErrInvalidLimit):
		return invalidInput("body", "out_of_range")
	case errors.Is(err, groups.ErrUnknownServiceKind):
		return invalidInput("body.delete_service_messages", "unknown_value")
	case errors.As(err, &pe):
		return invalidInput("body.kinds", pe.Code)
	default:
		// 业务层只会把 Valkey 或数据库故障往上抛，契约统一按 503 处理。
		return huma.Error503ServiceUnavailable("service unavailable")
	}
}

func opErr(e *llmupstreams.OpError) error {
	status := http.StatusConflict
	if e.Reason == llmupstreams.ReasonInvalidInput {
		status = http.StatusUnprocessableEntity
	}
	details := make([]error, 0, len(e.Fields))
	for _, f := range e.Fields {
		loc := "body." + f.Field
		if e.Reason == llmupstreams.ReasonInUse {
			loc = f.Field
		}
		details = append(details, &huma.ErrorDetail{Location: loc, Message: f.Code})
	}
	return huma.ErrorWithHeaders(
		huma.NewError(status, e.Msg, details...),
		http.Header{"X-Rulegram-Reason": {e.Reason}},
	)
}

func blueprintOpErr(e *blueprint.OpError) error {
	status := http.StatusConflict
	if e.Reason == blueprint.ReasonInvalidInput || e.Reason == blueprint.ReasonGraphInvalid {
		status = http.StatusUnprocessableEntity
	}
	details := make([]error, 0, len(e.Fields))
	ds := make([]*huma.ErrorDetail, 0, len(e.Fields))
	for _, f := range e.Fields {
		loc := f.Field
		if e.Reason == blueprint.ReasonInvalidInput {
			loc = "body." + f.Field
		}
		d := &huma.ErrorDetail{Location: loc, Message: f.Code}
		details, ds = append(details, d), append(ds, d)
	}
	se := huma.NewError(status, e.Msg, details...)
	for i, f := range e.Fields {
		if f.From != nil || f.To != nil || f.Param != "" || f.Detail != "" {
			ds[i].Value = problemValue{From: f.From, To: f.To, Param: f.Param, Detail: f.Detail}
		}
	}
	return huma.ErrorWithHeaders(se, http.Header{"X-Rulegram-Reason": {e.Reason}})
}

type problemValue struct {
	From   *int   `json:"from,omitempty"`
	To     *int   `json:"to,omitempty"`
	Param  string `json:"param,omitempty"`
	Detail string `json:"detail,omitempty"`
}

func invalidInput(loc, code string) error {
	return huma.ErrorWithHeaders(
		huma.NewError(http.StatusUnprocessableEntity, "invalid input", &huma.ErrorDetail{Location: loc, Message: code}),
		http.Header{"X-Rulegram-Reason": {"invalid_input"}},
	)
}

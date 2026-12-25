package ops

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/access"
	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/dryrun"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

const CookieAuth = "cookieAuth"

var secured = []map[string][]string{{CookieAuth: {}}}

func mapErr(err error) error {
	var rl *auth.RateLimitedError
	var se huma.StatusError
	var oe *llmupstreams.OpError
	var be *blueprint.OpError
	var pe *profiles.InvalidInputError
	var de *dryrun.Error
	var fe *dryrun.FormError
	var re *retention.OpError
	var rce *records.OpError
	var gke *groupkv.Error
	var gki *groupkv.InputError
	var gkr *groupkv.RateLimitedError
	var gks *groupkv.SettingsError
	var ubc *userbots.ConflictError
	var ubi *userbots.InputError
	var ubr *userbots.RateLimitError
	var ubu *userbots.UnavailableError
	var gie *grants.InputError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se):
		return err
	case errors.As(err, &rl):
		return tooMany("too many login requests", rl.RetryAfter, nil)
	case errors.As(err, &de):
		return dryRunErr(de)
	case errors.As(err, &fe):
		details := make([]error, 0, len(fe.Fields))
		for _, f := range fe.Fields {
			loc := "body.sample.form." + f.Field
			if f.Field == "images" || strings.HasPrefix(f.Field, "images[") || f.Field == "sample" {
				loc = "body." + f.Field
			}
			details = append(details, &huma.ErrorDetail{Location: loc, Message: f.Code})
		}
		return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "invalid sample", details...),
			http.Header{"X-Madoumaki-Reason": {dryrun.ReasonSampleInvalid}})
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
	case errors.As(err, &re):
		fields := make([]blueprint.FieldError, len(re.Fields))
		for i, f := range re.Fields {
			fields[i] = blueprint.FieldError{Field: f.Field, Code: f.Code}
		}
		return blueprintOpErr(&blueprint.OpError{Reason: re.Reason, Fields: fields})
	case errors.As(err, &rce):
		fields := make([]blueprint.FieldError, len(rce.Fields))
		for i, f := range rce.Fields {
			fields[i] = blueprint.FieldError{Field: f.Field, Code: f.Code}
		}
		return blueprintOpErr(&blueprint.OpError{Reason: rce.Reason, Fields: fields})
	case errors.Is(err, groups.ErrInvalidLimit):
		return invalidInput("body", "out_of_range")
	case errors.Is(err, groups.ErrUnknownServiceKind):
		return invalidInput("body.delete_service_messages", "unknown_value")
	case errors.As(err, &pe):
		return invalidInput("body.kinds", pe.Code)
	case errors.As(err, &gie):
		details := make([]error, len(gie.Fields))
		for i, f := range gie.Fields {
			details[i] = &huma.ErrorDetail{Location: "body." + f.Field, Message: f.Code}
		}
		return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "invalid input", details...),
			http.Header{"X-Madoumaki-Reason": {"invalid_input"}})
	case errors.As(err, &gkr):
		return tooMany("too many group KV requests", gkr.RetryAfter, http.Header{"X-Madoumaki-Reason": {groupkv.ReasonRateLimited}})
	case errors.As(err, &gki):
		return groupKVInvalid("body", gki.Fields)
	case errors.As(err, &gks):
		return groupKVInvalid("body", gks.Fields)
	case errors.As(err, &gke):
		return groupKVReason(gke.Reason)
	case errors.As(err, &ubc):
		return huma.ErrorWithHeaders(huma.Error409Conflict("service bot not selectable"), http.Header{"X-Madoumaki-Reason": {ubc.Reason}})
	case errors.As(err, &ubu):
		return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable("service bot check failed"), http.Header{"X-Madoumaki-Reason": {ubu.Reason}})
	case errors.As(err, &ubr):
		return tooMany("too many requests", ubr.RetryAfter, http.Header{"X-Madoumaki-Reason": {ubr.Reason}})
	case errors.As(err, &ubi):
		return invalidInput("body."+ubi.Field, ubi.Code)
	default:
		// 业务层只会把 Valkey 或数据库故障往上抛，契约统一按 503 处理。
		return huma.Error503ServiceUnavailable("service unavailable")
	}
}

func tooMany(msg string, retry time.Duration, h http.Header) error {
	if h == nil {
		h = http.Header{}
	}
	h.Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retry.Seconds())))))
	return huma.ErrorWithHeaders(huma.NewError(http.StatusTooManyRequests, msg), h)
}

func dryRunErr(e *dryrun.Error) error {
	h := http.Header{"X-Madoumaki-Reason": {e.Reason}}
	switch e.Reason {
	case dryrun.ReasonRateLimited:
		return tooMany("too many dry runs", e.RetryAfter, h)
	case dryrun.ReasonUnavailable:
		return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable("dry run unavailable"), h)
	case dryrun.ReasonSampleNotFound:
		return huma.ErrorWithHeaders(huma.Error404NotFound("sample not found"), h)
	case dryrun.ReasonBlueprintNotFound:
		return huma.ErrorWithHeaders(huma.Error404NotFound("blueprint not found"), h)
	case dryrun.ReasonSampleEventMismatch:
		return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "sample event does not match the graph"), h)
	}
	return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, e.Reason), h)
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
		} else if f.Field == "" {
			loc = "body"
		}
		details = append(details, &huma.ErrorDetail{Location: loc, Message: f.Code})
	}
	return huma.ErrorWithHeaders(
		huma.NewError(status, e.Msg, details...),
		http.Header{"X-Madoumaki-Reason": {e.Reason}},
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
	return huma.ErrorWithHeaders(se, http.Header{"X-Madoumaki-Reason": {e.Reason}})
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
		http.Header{"X-Madoumaki-Reason": {"invalid_input"}},
	)
}

func groupKVErr(err error, in string) error {
	if gki, ok := errors.AsType[*groupkv.InputError](err); ok {
		return groupKVInvalid(in, gki.Fields)
	}
	return mapErr(err)
}

func groupKVInvalid(in string, fields []groupkv.FieldError) error {
	details := make([]error, len(fields))
	for i, f := range fields {
		details[i] = &huma.ErrorDetail{Location: in + "." + f.Field, Message: f.Code}
	}
	return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "invalid input", details...),
		http.Header{"X-Madoumaki-Reason": {"invalid_input"}})
}

func groupKVReason(reason string) error {
	h := http.Header{"X-Madoumaki-Reason": {reason}}
	switch reason {
	case groupkv.ReasonFull:
		return huma.ErrorWithHeaders(huma.Error409Conflict("group KV store is full"), h)
	case groupkv.ReasonExists:
		return huma.ErrorWithHeaders(huma.Error409Conflict("key already exists"), h)
	case groupkv.ReasonWrongType:
		return huma.ErrorWithHeaders(huma.Error409Conflict("wrong type"), h)
	case groupkv.ReasonUnavailable:
		return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable("group KV store unavailable"), h)
	}
	return huma.Error503ServiceUnavailable("service unavailable")
}

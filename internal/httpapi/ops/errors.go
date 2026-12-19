package ops

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/access"
	"github.com/ordinary-yuyuko/rulegram/internal/auth"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const CookieAuth = "cookieAuth"

var secured = []map[string][]string{{CookieAuth: {}}}

func mapErr(err error) error {
	var rl *auth.ErrRateLimited
	var se huma.StatusError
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
	default:
		// 业务层只会把 Valkey 或数据库故障往上抛，契约统一按 503 处理。
		return huma.Error503ServiceUnavailable("service unavailable")
	}
}

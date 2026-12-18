package ops

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/auth"
)

const CookieAuth = "cookieAuth"

var secured = []map[string][]string{{CookieAuth: {}}}

func mapErr(err error) error {
	var rl *auth.ErrRateLimited
	switch {
	case err == nil:
		return nil
	case errors.As(err, &rl):
		secs := max(1, int(math.Ceil(rl.RetryAfter.Seconds())))
		return huma.ErrorWithHeaders(
			huma.NewError(http.StatusTooManyRequests, "too many login requests"),
			http.Header{"Retry-After": {strconv.Itoa(secs)}},
		)
	case errors.Is(err, auth.ErrUnauthenticated):
		return huma.Error401Unauthorized("login required")
	case errors.Is(err, auth.ErrNotFound):
		return huma.Error404NotFound("not found")
	default:
		// 业务层只会把 Valkey 或数据库故障往上抛，契约统一按 503 处理。
		return huma.Error503ServiceUnavailable("service unavailable")
	}
}

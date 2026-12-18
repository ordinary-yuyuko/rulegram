package middleware

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/ordinary-yuyuko/rulegram/internal/clientinfo"
)

func ClientInfo(resolver *clientinfo.Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ua := r.UserAgent()
			info := clientinfo.Info{
				IP:        resolver.ClientIP(r),
				UserAgent: clientinfo.TruncateUserAgent(ua),
				Browser:   clientinfo.Summarize(ua),
			}
			next.ServeHTTP(w, r.WithContext(clientinfo.WithInfo(r.Context(), info)))
		})
	}
}

func OriginCheck(publicURL string) func(http.Handler) http.Handler {
	want := ""
	if u, err := url.Parse(publicURL); err == nil {
		want = strings.ToLower(u.Scheme + "://" + u.Host)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			// A missing Origin is allowed: non-browser clients never send it, while modern browsers always send it on cross-site requests.
			origin := r.Header.Get("Origin")
			if origin != "" && strings.ToLower(origin) != want {
				WriteProblem(w, http.StatusForbidden, "origin not allowed")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

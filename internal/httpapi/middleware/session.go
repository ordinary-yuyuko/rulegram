package middleware

import (
	"net/http"

	"github.com/madousho-ai/madoumaki/internal/auth"
)

const (
	SessionCookieName = "mdm_session"
	LoginCookieName   = "mdm_login"
	sessionMaxAge     = 2592000
	loginMaxAge       = 300
)

func LoadSession(svc *auth.Service, secure bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(SessionCookieName)
			if err != nil || c.Value == "" || svc == nil {
				next.ServeHTTP(w, r)
				return
			}
			cur, refresh, err := svc.Authenticate(r.Context(), c.Value)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			if refresh {
				sc := SessionCookie(c.Value, secure)
				http.SetCookie(w, &sc)
			}
			next.ServeHTTP(w, r.WithContext(auth.WithCurrent(r.Context(), cur)))
		})
	}
}

func SessionCookie(token string, secure bool) http.Cookie {
	return http.Cookie{Name: SessionCookieName, Value: token, Path: "/", MaxAge: sessionMaxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode} //nolint:gosec // G124: HttpOnly and SameSite are set; Secure follows the configured scheme
}

func ClearSessionCookie(secure bool) http.Cookie {
	return http.Cookie{Name: SessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode} //nolint:gosec // G124: HttpOnly and SameSite are set; Secure follows the configured scheme
}

func LoginCookie(value string, secure bool) http.Cookie {
	return http.Cookie{Name: LoginCookieName, Value: value, Path: "/api/auth", MaxAge: loginMaxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode} //nolint:gosec // G124: HttpOnly and SameSite are set; Secure follows the configured scheme
}

func ClearLoginCookie(secure bool) http.Cookie {
	return http.Cookie{Name: LoginCookieName, Value: "", Path: "/api/auth", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode} //nolint:gosec // G124: HttpOnly and SameSite are set; Secure follows the configured scheme
}

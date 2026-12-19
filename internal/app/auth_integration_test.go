//go:build integration

package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func getMe(t *testing.T, env *testutil.AppEnv, c *http.Client, session string) (*http.Response, []byte) {
	t.Helper()
	var hdr map[string]string
	if session != "" {
		hdr = map[string]string{"Cookie": "rg_session=" + session}
	}
	return do(t, c, http.MethodGet, env.BaseURL+"/api/me", hdr)
}

func assertUnauthorized(t *testing.T, resp *http.Response, body []byte) {
	t.Helper()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, body %s, want 401", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("Content-Type = %q, want application/problem+json", ct)
	}
	var p struct {
		Status int    `json:"status"`
		Title  string `json:"title"`
	}
	mustJSON(t, body, &p)
	if p.Status != http.StatusUnauthorized || p.Title == "" {
		t.Fatalf("problem = %+v", p)
	}
}

func bare() *http.Client { return &http.Client{Timeout: 30 * time.Second} }

func TestAuthGuard(t *testing.T) {
	t.Run("no cookie", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		resp, body := getMe(t, env, bare(), "")
		assertUnauthorized(t, resp, body)
	})

	t.Run("logout invalidates the cookie", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		session := login(t, env, env.Client, rootID)
		if resp, body := getMe(t, env, bare(), session); resp.StatusCode != http.StatusOK {
			t.Fatalf("before logout: %d %s", resp.StatusCode, body)
		}
		resp, body := do(t, env.Client, http.MethodPost, env.BaseURL+"/api/auth/logout", nil)
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("logout: %d %s", resp.StatusCode, body)
		}
		if ck := responseCookie(resp, "rg_session"); ck == nil || ck.MaxAge >= 0 {
			t.Fatalf("logout did not clear rg_session: %v", resp.Header.Values("Set-Cookie"))
		}
		resp, body = getMe(t, env, bare(), session)
		assertUnauthorized(t, resp, body)
	})

	t.Run("expired session", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		session := login(t, env, env.Client, rootID)
		res := env.DB.Model(&store.Session{}).Where("1 = 1").Update("expires_at", time.Now().Add(-time.Minute))
		if res.Error != nil || res.RowsAffected != 1 {
			t.Fatalf("expire session: %v, rows %d", res.Error, res.RowsAffected)
		}
		resp, body := getMe(t, env, bare(), session)
		assertUnauthorized(t, resp, body)
	})

	t.Run("public routes without session", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		if resp, body := do(t, bare(), http.MethodGet, env.BaseURL+"/healthz", nil); resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /healthz: %d %s", resp.StatusCode, body)
		}
		// go test 不先构建前端，web/dist 里只有 .gitkeep 时 / 会是 404；这里只验证它不被登录拦截。
		if resp, body := do(t, bare(), http.MethodGet, env.BaseURL+"/", nil); resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			t.Fatalf("GET /: %d %s", resp.StatusCode, body)
		}
		createLogin(t, env, bare(), nil)
	})

	t.Run("valkey down", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{UseMiniredis: true})
		session := login(t, env, env.Client, rootID)
		env.Miniredis.Close()
		resp, body := do(t, bare(), http.MethodPost, env.BaseURL+"/api/auth/login-requests", nil)
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("createLoginRequest with valkey down: %d %s", resp.StatusCode, body)
		}
		if resp, body := getMe(t, env, bare(), session); resp.StatusCode != http.StatusOK {
			t.Fatalf("getMe with valkey down: %d %s", resp.StatusCode, body)
		}
	})
}

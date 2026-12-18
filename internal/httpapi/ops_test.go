package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/auth"
	"github.com/ordinary-yuyuko/rulegram/internal/clientinfo"
	"github.com/ordinary-yuyuko/rulegram/internal/httpapi"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type opsEnv struct {
	srv *httptest.Server
	mr  *miniredis.Miniredis
	db  *gorm.DB
	svc *auth.Service
}

func newOpsEnv(t *testing.T) *opsEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	mr := miniredis.RunT(t)
	rdb, err := kv.New("redis://" + mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	svc := auth.NewService(auth.Options{DB: db, Redis: rdb, BotUsername: "rulegram_bot", RootIDs: []int64{42}})
	h := httpapi.NewRouter(httpapi.Deps{DB: db, Redis: rdb, Auth: svc, PublicURL: testPublicURL, Secure: true, Static: fstest.MapFS{}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &opsEnv{srv: srv, mr: mr, db: db, svc: svc}
}

func (e *opsEnv) do(t *testing.T, method, path, cookie string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestCreateLoginRequest(t *testing.T) {
	e := newOpsEnv(t)
	resp := e.do(t, http.MethodPost, "/api/auth/login-requests", "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var body struct {
		DeepLink  string `json:"deep_link"`
		Digits    int    `json:"digits"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(body.DeepLink, "https://t.me/rulegram_bot?start=") || body.Digits < 10 || body.Digits > 99 || !strings.HasSuffix(body.ExpiresAt, "Z") {
		t.Fatalf("body %+v", body)
	}
	c := findCookie(resp, "rg_login")
	if c == nil || c.Value == "" || c.Path != "/api/auth" || c.MaxAge != 300 || !c.HttpOnly || !c.Secure {
		t.Fatalf("rg_login %+v", c)
	}

	poll := e.do(t, http.MethodPost, "/api/auth/login-requests/current/poll", "rg_login="+c.Value)
	var pb struct{ Status string }
	_ = json.NewDecoder(poll.Body).Decode(&pb)
	if poll.StatusCode != 200 || pb.Status != "pending" {
		t.Fatalf("poll %d %+v", poll.StatusCode, pb)
	}
	poll = e.do(t, http.MethodPost, "/api/auth/login-requests/current/poll", "")
	_ = json.NewDecoder(poll.Body).Decode(&pb)
	if poll.StatusCode != 200 || pb.Status != "expired" {
		t.Fatalf("poll without cookie %d %+v", poll.StatusCode, pb)
	}
}

func TestCreateLoginRequestRateLimited(t *testing.T) {
	e := newOpsEnv(t)
	for i := range auth.LoginRateLimit {
		if resp := e.do(t, http.MethodPost, "/api/auth/login-requests", ""); resp.StatusCode != http.StatusCreated {
			t.Fatalf("request %d: %d", i, resp.StatusCode)
		}
	}
	resp := e.do(t, http.MethodPost, "/api/auth/login-requests", "")
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(resp.Header.Get("Content-Type"), "problem+json") {
		t.Fatalf("status %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err != nil || n < 1 {
		t.Fatalf("Retry-After %q", resp.Header.Get("Retry-After"))
	}
}

func TestLoginOpsUnavailable(t *testing.T) {
	e := newOpsEnv(t)
	e.mr.Close()
	for _, p := range []string{"/api/auth/login-requests", "/api/auth/login-requests/current/poll"} {
		resp := e.do(t, http.MethodPost, p, "rg_login=abc.def")
		if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(resp.Header.Get("Content-Type"), "problem+json") {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
}

func TestGetMeRequiresSession(t *testing.T) {
	e := newOpsEnv(t)
	if resp := e.do(t, http.MethodGet, "/api/me", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestGetMeAndLogout(t *testing.T) {
	e := newOpsEnv(t)
	ctx := context.Background()
	name := "alice"
	u, err := store.UpsertUserByTelegramID(ctx, e.db, store.Profile{TelegramID: 42, Username: &name, DisplayName: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := e.svc.IssueSession(ctx, e.db, u.ID, clientinfo.Info{})
	if err != nil {
		t.Fatal(err)
	}
	cookie := "rg_session=" + token

	resp := e.do(t, http.MethodGet, "/api/me", cookie)
	var me struct {
		TelegramID  int64  `json:"telegram_id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		IsRoot      bool   `json:"is_root"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&me)
	if resp.StatusCode != 200 || me.TelegramID != 42 || me.Username != "alice" || me.DisplayName != "Alice" || !me.IsRoot {
		t.Fatalf("me %d %+v", resp.StatusCode, me)
	}

	resp = e.do(t, http.MethodPost, "/api/auth/logout", cookie)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout %d", resp.StatusCode)
	}
	c := findCookie(resp, "rg_session")
	if c == nil || c.Value != "" || c.MaxAge >= 0 || c.Path != "/" {
		t.Fatalf("rg_session not cleared: %+v", c)
	}
	if resp := e.do(t, http.MethodGet, "/api/me", cookie); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("after logout %d", resp.StatusCode)
	}
}

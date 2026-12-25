package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/access"
	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/httpapi"
	"github.com/madousho-ai/madoumaki/internal/httpapi/middleware"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

const testPublicURL = "https://madoumaki.example.com"

var publicOps = []string{"createLoginRequest", "pollLoginRequest"}

type testEnv struct {
	srv *httptest.Server
	mr  *miniredis.Miniredis
	api huma.API
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	mr := miniredis.RunT(t)
	rdb, err := kv.New("redis://" + mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	deps := httpapi.Deps{
		Version:   "test",
		DB:        db,
		Redis:     rdb,
		Auth:      auth.NewService(auth.Options{DB: db, Redis: rdb}),
		PublicURL: testPublicURL,
		Secure:    true,
		Static: fstest.MapFS{
			"index.html":    {Data: []byte("<!doctype html><title>madoumaki</title>")},
			"assets/app.js": {Data: []byte("console.log(1)")},
		},
	}
	h, api := httpapi.Build(deps)
	huma.Register(api, huma.Operation{
		OperationID: "testSecured",
		Method:      http.MethodPost,
		Path:        "/api/test/secured",
		Security:    []map[string][]string{{httpapi.CookieAuth: {}}},
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
	})
	huma.Register(api, huma.Operation{
		OperationID: "testOpen",
		Method:      http.MethodPost,
		Path:        "/api/test/open",
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &testEnv{srv: srv, mr: mr, api: api}
}

func (e *testEnv) do(t *testing.T, method, path string, header map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestHealthz(t *testing.T) {
	e := newTestEnv(t)
	resp, body := e.do(t, http.MethodGet, "/healthz", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("healthy: %d %s", resp.StatusCode, body)
	}
	e.mr.Close()
	resp, body = e.do(t, http.MethodGet, "/healthz", nil)
	var got struct {
		Status string   `json:"status"`
		Failed []string `json:"failed"`
	}
	_ = json.Unmarshal([]byte(body), &got)
	if resp.StatusCode != http.StatusServiceUnavailable || got.Status != "unavailable" || !slices.Equal(got.Failed, []string{"valkey"}) {
		t.Fatalf("valkey down: %d %s", resp.StatusCode, body)
	}
}

func TestUnknownAPIReturnsJSON404(t *testing.T) {
	e := newTestEnv(t)
	resp, body := e.do(t, http.MethodGet, "/api/x", nil)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(resp.Header.Get("Content-Type"), "json") || strings.Contains(body, "<!doctype") {
		t.Fatalf("got %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
}

func TestSPAFallback(t *testing.T) {
	e := newTestEnv(t)
	for _, p := range []string{"/", "/devices", "/login?next=/devices"} {
		resp, body := e.do(t, http.MethodGet, p, nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "<title>madoumaki</title>") {
			t.Errorf("%s: %d %s", p, resp.StatusCode, body)
		}
	}
	resp, body := e.do(t, http.MethodGet, "/assets/app.js", nil)
	if resp.StatusCode != http.StatusOK || body != "console.log(1)" {
		t.Errorf("asset: %d %s", resp.StatusCode, body)
	}
}

func TestDocsRoutesDisabled(t *testing.T) {
	e := newTestEnv(t)
	for _, p := range []string{"/docs", "/openapi.json", "/openapi.yaml", "/schemas/x"} {
		resp, body := e.do(t, http.MethodGet, p, nil)
		if strings.Contains(body, "openapi") || strings.Contains(body, "stoplight") || strings.Contains(resp.Header.Get("Content-Type"), "json") {
			t.Errorf("%s served huma docs: %d %s", p, resp.StatusCode, body)
		}
	}
}

func TestOriginCheck(t *testing.T) {
	e := newTestEnv(t)
	resp, _ := e.do(t, http.MethodPost, "/api/test/open", map[string]string{"Origin": "https://evil.example"})
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(resp.Header.Get("Content-Type"), "problem+json") {
		t.Fatalf("mismatched origin: %d", resp.StatusCode)
	}
	resp, _ = e.do(t, http.MethodPost, "/api/test/open", map[string]string{"Origin": testPublicURL})
	if resp.StatusCode >= 300 {
		t.Fatalf("matching origin: %d", resp.StatusCode)
	}
	resp, _ = e.do(t, http.MethodPost, "/api/test/open", nil)
	if resp.StatusCode >= 300 {
		t.Fatalf("missing origin: %d", resp.StatusCode)
	}
}

func TestSecuredOperationRequiresSession(t *testing.T) {
	e := newTestEnv(t)
	resp, _ := e.do(t, http.MethodPost, "/api/test/secured", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got %d", resp.StatusCode)
	}
	resp, _ = e.do(t, http.MethodPost, "/api/test/secured", map[string]string{"Cookie": "mdm_session=bogus"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bogus cookie: %d", resp.StatusCode)
	}
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func TestAllOperationsDeclareCookieAuth(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h, api := httpapi.Build(httpapi.Deps{DB: db, Auth: auth.NewService(auth.Options{DB: db}), PublicURL: testPublicURL, Static: fstest.MapFS{}})
	srv := httptest.NewServer(h)
	defer srv.Close()

	for p, item := range api.OpenAPI().Paths {
		ops := map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put,
			http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		}
		for method, op := range ops {
			if op == nil || slices.Contains(publicOps, op.OperationID) {
				continue
			}
			declared := slices.ContainsFunc(op.Security, func(req map[string][]string) bool {
				_, ok := req[httpapi.CookieAuth]
				return ok
			})
			if !declared {
				t.Errorf("%s %s (%s) does not declare %s", method, p, op.OperationID, httpapi.CookieAuth)
			}
			req, _ := http.NewRequest(method, srv.URL+pathParam.ReplaceAllString(p, "x"), nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s %s without session: %d, want 401", method, p, resp.StatusCode)
			}
		}
	}
}

func TestCookieConstructors(t *testing.T) {
	type want struct {
		name, path string
		maxAge     int
	}
	cases := []struct {
		build func(bool) http.Cookie
		want  want
	}{
		{func(s bool) http.Cookie { return middleware.SessionCookie("tok", s) }, want{"mdm_session", "/", 2592000}},
		{middleware.ClearSessionCookie, want{"mdm_session", "/", -1}},
		{func(s bool) http.Cookie { return middleware.LoginCookie("id.bs", s) }, want{"mdm_login", "/api/auth", 300}},
		{middleware.ClearLoginCookie, want{"mdm_login", "/api/auth", -1}},
	}
	for _, c := range cases {
		for _, secure := range []bool{true, false} {
			ck := c.build(secure)
			if ck.Name != c.want.name || ck.Path != c.want.path || ck.MaxAge != c.want.maxAge ||
				!ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Secure != secure {
				t.Errorf("secure=%v: %+v", secure, ck)
			}
			if c.want.maxAge < 0 && !strings.Contains(ck.String(), "Max-Age=0") {
				t.Errorf("clear cookie must send Max-Age=0: %s", ck.String())
			}
		}
	}
}

func TestNewErrorDropsValues(t *testing.T) {
	httpapi.NewAPIConfig("test")
	err := huma.NewError(http.StatusUnprocessableEntity, "validation failed",
		&huma.ErrorDetail{Location: "body.key", Message: "too long", Value: "sk-NEVER-ECHO"},
		&huma.ErrorDetail{Location: "body", Message: "unexpected property", Value: map[string]any{"key": "sk-NEVER-ECHO"}},
	)
	m, ok := err.(*huma.ErrorModel)
	if !ok {
		t.Fatalf("NewError returned %T", err)
	}
	if len(m.Errors) != 2 {
		t.Fatalf("errors = %+v", m.Errors)
	}
	for _, d := range m.Errors {
		if d.Value != nil {
			t.Fatalf("value kept: %+v", d)
		}
	}
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "sk-NEVER-ECHO") || strings.Contains(string(b), `"value"`) {
		t.Fatalf("body = %s", b)
	}
}

func TestValidationNeverEchoesKey(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	authSvc := auth.NewService(auth.Options{DB: db, RootIDs: []int64{42}})
	key, err := secrets.ParseKey(base64.StdEncoding.EncodeToString(make([]byte, secrets.KeySize)))
	if err != nil {
		t.Fatal(err)
	}
	h, _ := httpapi.Build(httpapi.Deps{
		DB: db, Auth: authSvc, PublicURL: testPublicURL, Static: fstest.MapFS{},
		Access:       access.New(access.Options{DB: db}),
		LLMUpstreams: llmupstreams.New(llmupstreams.Options{DB: db, Key: key}),
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 42, DisplayName: "Root"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := authSvc.IssueSession(ctx, db, u.ID, clientinfo.Info{})
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Cookie", "mdm_session="+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	const secret = "sk-NEVER-ECHO-xxxx"
	cases := []struct {
		name, body string
		status     int
		message    string
	}{
		{"missing name", `{"protocol":"jev","base_url":"https://a.com","key":"` + secret + `"}`, 422, ""},
		{"extra field", `{"name":"a","protocol":"jev","base_url":"https://a.com","key":"` + secret + `","x":"` + secret + `"}`, 422, ""},
		{"key is a number", `{"name":"a","protocol":"jev","base_url":"https://a.com","key":12345678901234,"note":"` + secret + `"}`, 422, ""},
		{"key too long", `{"name":"a","protocol":"jev","base_url":"https://a.com","key":"` + secret + strings.Repeat("x", 5000) + `"}`, 422, "too_long"},
		{"truncated json", `{"name":"a","protocol":"jev","base_url":"https://a.com","key":"` + secret, 400, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := send(http.MethodPost, "/api/root/llm-upstreams", c.body)
			if status != c.status && (c.status != 400 || status != 422) {
				t.Fatalf("status %d, body %s", status, body)
			}
			if strings.Contains(body, "NEVER-ECHO") {
				t.Fatalf("body echoes key: %s", body)
			}
			if c.message != "" && !strings.Contains(body, `"message":"`+c.message+`"`) {
				t.Fatalf("body %s lacks %s", body, c.message)
			}
		})
	}
	status, body := send(http.MethodPost, "/api/root/llm-upstreams", `{"name":"a","protocol":"jev","base_url":"https://a.com","key":"`+secret+`"}`)
	if status != 201 || strings.Contains(body, "NEVER-ECHO") || !strings.Contains(body, `"key_last4":"xxxx"`) || !strings.Contains(body, `"presets":[]`) {
		t.Fatalf("create: %d %s", status, body)
	}
	status, body = send(http.MethodPut, "/api/root/access-mode", `{"mode":"`+secret+`"}`)
	if status != 422 || strings.Contains(body, "NEVER-ECHO") || strings.Contains(body, `"value"`) {
		t.Fatalf("access mode: %d %s", status, body)
	}
}

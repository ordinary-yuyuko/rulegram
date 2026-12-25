package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/httpapi"
	"github.com/madousho-ai/madoumaki/internal/httpapi/ops"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type fixedEligibility struct{ el authz.Eligibility }

func (f fixedEligibility) Eligible(context.Context, int64, bool) (authz.Eligibility, error) {
	return f.el, nil
}

func TestBotsOnlyScope(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name  string
		el    authz.Eligibility
		tgID  int64
		scope string
	}{
		{"bots only", authz.BotsOnly, 2, "bots"},
		{"full", authz.Yes, 2, "full"},
		{"root", authz.BotsOnly, 1, "full"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			svc := auth.NewService(auth.Options{DB: db, RootIDs: []int64{1}})
			var called []string
			h, api := httpapi.Build(httpapi.Deps{DB: db, Auth: svc, PublicURL: testPublicURL, Static: fstest.MapFS{},
				Eligibility: fixedEligibility{tt.el}, Authz: fakeAuthz{called: &called}})
			huma.Register(api, ops.BotsScope(huma.Operation{OperationID: "testMine", Method: http.MethodGet, Path: "/api/my/test"}),
				func(context.Context, *struct{}) (*struct{}, error) {
					return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
				})
			huma.Register(api, ops.Action(huma.Operation{OperationID: "testGroupOp", Method: http.MethodGet, Path: "/api/groups/{group_id}/test"}, "group.view"),
				func(context.Context, *struct {
					GroupID int64 `path:"group_id"`
				}) (*struct{}, error) {
					return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
				})
			srv := httptest.NewServer(h)
			defer srv.Close()

			u, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: tt.tgID, DisplayName: "U"}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			token, _, err := svc.IssueSession(ctx, db, u.ID, clientinfo.Info{})
			if err != nil {
				t.Fatal(err)
			}
			get := func(method, path string) *http.Response {
				t.Helper()
				req, _ := http.NewRequest(method, srv.URL+path, nil)
				req.Header.Set("Cookie", "mdm_session="+token)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { resp.Body.Close() })
				return resp
			}

			resp := get(http.MethodGet, "/api/me")
			var me struct {
				Scope string `json:"scope"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&me)
			if resp.StatusCode != http.StatusOK || me.Scope != tt.scope {
				t.Fatalf("getMe %d scope %q, want %q", resp.StatusCode, me.Scope, tt.scope)
			}
			for _, p := range []string{"/api/my/test", "/api/sessions"} {
				if resp := get(http.MethodGet, p); resp.StatusCode/100 != 2 {
					t.Errorf("%s: %d", p, resp.StatusCode)
				}
			}
			for _, p := range []string{"/api/groups", "/api/groups/12/test"} {
				resp := get(http.MethodGet, p)
				reason := resp.Header.Get("X-Madoumaki-Reason")
				if tt.scope == "bots" {
					if resp.StatusCode != http.StatusForbidden || reason != "bots_only" {
						t.Errorf("%s: %d %q", p, resp.StatusCode, reason)
					}
				} else if resp.StatusCode == http.StatusForbidden || reason != "" {
					t.Errorf("%s: %d %q", p, resp.StatusCode, reason)
				}
			}
			if tt.scope == "bots" && len(called) != 0 {
				t.Errorf("group op authorized for a bots-only caller: %v", called)
			}
			if resp := get(http.MethodPost, "/api/auth/logout"); resp.StatusCode != http.StatusNoContent {
				t.Errorf("logout: %d", resp.StatusCode)
			}
		})
	}
}

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestGroupAndRootOperationsDeclareAction(t *testing.T) {
	db := testutil.OpenTestDB(t)
	_, api := httpapi.Build(httpapi.Deps{DB: db, Auth: auth.NewService(auth.Options{DB: db}), PublicURL: testPublicURL, Static: fstest.MapFS{}})
	for p, item := range api.OpenAPI().Paths {
		if !strings.HasPrefix(p, "/api/groups/{group_id}") && !strings.HasPrefix(p, "/api/root/") {
			continue
		}
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			if a, _ := op.Metadata[ops.MetaAction].(string); a == "" {
				t.Errorf("%s (%s) does not declare %s", p, op.OperationID, ops.MetaAction)
			}
		}
	}
}

func TestMyBotOperationsCarryBotsScope(t *testing.T) {
	db := testutil.OpenTestDB(t)
	_, api := httpapi.Build(httpapi.Deps{DB: db, Auth: auth.NewService(auth.Options{DB: db}), PublicURL: testPublicURL, Static: fstest.MapFS{}})
	unmarked := map[string]bool{}
	mine := map[string]bool{}
	for p, item := range api.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil || len(op.Security) == 0 {
				continue
			}
			action, _ := op.Metadata[ops.MetaAction].(string)
			scope, _ := op.Metadata[ops.MetaScope].(string)
			if strings.HasPrefix(p, "/api/my/") {
				mine[op.OperationID] = true
				if scope != ops.ScopeBots || action != "" {
					t.Errorf("%s (%s): scope %q action %q", p, op.OperationID, scope, action)
				}
			}
			if action == "" && scope == "" {
				unmarked[op.OperationID] = true
			}
		}
	}
	for _, id := range []string{"listMyBots", "getMyBot", "getMyBotImpact", "deleteMyBot", "setMyBotGrant", "unbindMyBot", "retryMyBot"} {
		if !mine[id] {
			t.Errorf("%s not under /api/my/", id)
		}
	}
	want := []string{"getMe", "logout", "listSessions", "deleteSession", "deleteAllSessions", "listMyGroups"}
	for _, id := range want {
		if !unmarked[id] {
			t.Errorf("%s missing from the unmarked operations", id)
		}
		delete(unmarked, id)
	}
	for id := range unmarked {
		t.Errorf("%s has neither a 群操作 nor a scope", id)
	}
	if ops.MetaScope != "mdm.scope" || ops.ScopeBots != "bots" {
		t.Fatal("scope names changed")
	}
}

func TestRecordExportOperationsDeclareAction(t *testing.T) {
	db := testutil.OpenTestDB(t)
	_, api := httpapi.Build(httpapi.Deps{DB: db, Auth: auth.NewService(auth.Options{DB: db}), PublicURL: testPublicURL, Static: fstest.MapFS{}})
	want := map[string]string{
		"previewRecordExport":       authz.ActionGroupRecordsExport,
		"createRecordExport":        authz.ActionGroupRecordsExport,
		"listRecordExports":         authz.ActionGroupRecordsExport,
		"cancelRecordExport":        authz.ActionGroupRecordsExport,
		"deleteRecordExport":        authz.ActionGroupRecordsExport,
		"downloadRecordExport":      authz.ActionGroupRecordsExport,
		"setRecordExportDelegation": authz.ActionGroupRecordsExportDelegate,
		"getRecordExportSettings":   authz.ActionInstanceRecordExports,
		"setRecordExportSettings":   authz.ActionInstanceRecordExports,
	}
	got := map[string]string{}
	for _, item := range api.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			if _, ok := want[op.OperationID]; ok {
				got[op.OperationID], _ = op.Metadata[ops.MetaAction].(string)
			}
		}
	}
	for id, a := range want {
		if g, ok := got[id]; !ok || g != a {
			t.Errorf("%s declares %q, want %q", id, g, a)
		}
	}
	if authz.ActionGroupRecordsExport != "group.records.export" || authz.ActionGroupRecordsExportDelegate != "group.records.export.delegate" ||
		authz.ActionInstanceRecordExports != "instance.record_exports.manage" {
		t.Fatal("record export action names changed")
	}
}

func TestGroupKVOperationsDeclareAction(t *testing.T) {
	db := testutil.OpenTestDB(t)
	_, api := httpapi.Build(httpapi.Deps{DB: db, Auth: auth.NewService(auth.Options{DB: db}), PublicURL: testPublicURL, Static: fstest.MapFS{}})
	want := map[string]string{
		"getGroupKV":              authz.ActionGroupKVView,
		"listGroupKVEntries":      authz.ActionGroupKVView,
		"getGroupKVEntry":         authz.ActionGroupKVView,
		"listGroupKVMembers":      authz.ActionGroupKVView,
		"editGroupKV":             authz.ActionGroupKVManage,
		"clearGroupKV":            authz.ActionGroupKVManage,
		"listGroupKVBusyFailures": authz.ActionGroupBlueprintsView,
		"getGroupKVSettings":      authz.ActionInstanceBlueprints,
		"setGroupKVSettings":      authz.ActionInstanceBlueprints,
		"getGroupKVLimits":        authz.ActionInstanceBlueprints,
		"setGroupKVLimits":        authz.ActionInstanceBlueprints,
	}
	got := map[string]string{}
	for _, item := range api.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			if _, ok := want[op.OperationID]; ok {
				got[op.OperationID], _ = op.Metadata[ops.MetaAction].(string)
			}
		}
	}
	for id, a := range want {
		if g, ok := got[id]; !ok || g != a {
			t.Errorf("%s declares %q, want %q", id, g, a)
		}
	}
	if authz.ActionGroupKVView != "group.kv.view" || authz.ActionGroupKVManage != "group.kv.manage" ||
		authz.ActionGroupBlueprintsView != "group.blueprints.view" || authz.ActionInstanceBlueprints != "instance.blueprints.manage" {
		t.Fatal("group KV action names changed")
	}
}

type fakeAuthz struct {
	err    error
	called *[]string
}

func (f fakeAuthz) Authorize(_ context.Context, c authz.Caller, action, groupID string) (authz.Grant, error) {
	*f.called = append(*f.called, action+" "+groupID)
	if f.err != nil {
		return authz.Grant{}, f.err
	}
	return authz.Grant{AdminType: store.AdminTypeOwner}, nil
}

func TestActionHook(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{"allowed", nil, 200},
		{"not found", authz.ErrNotFound, 404},
		{"forbidden", authz.ErrForbidden, 403},
		{"unknown", authz.ErrUnknown, 503},
		{"other", errors.New("db down"), 503},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			svc := auth.NewService(auth.Options{DB: db, RootIDs: []int64{1}})
			var called []string
			h, api := httpapi.Build(httpapi.Deps{DB: db, Auth: svc, PublicURL: testPublicURL, Static: fstest.MapFS{}, Authz: fakeAuthz{err: tt.err, called: &called}})
			var gotGrant authz.Grant
			var gotCaller authz.Caller
			huma.Register(api, ops.Action(huma.Operation{
				OperationID: "testGroupOp", Method: http.MethodGet, Path: "/api/groups/{group_id}/test",
			}, "group.view"), func(ctx context.Context, in *struct {
				GroupID int64 `path:"group_id"`
			}) (*struct{}, error) {
				gotGrant, _ = ops.Granted(ctx)
				gotCaller, _ = ops.Caller(ctx)
				return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
			})
			srv := httptest.NewServer(h)
			defer srv.Close()

			resp, _ := http.Get(srv.URL + "/api/groups/12/test")
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized || len(called) != 0 {
				t.Fatalf("anonymous: %d, authorize calls %v", resp.StatusCode, called)
			}

			u, _ := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 2, DisplayName: "U"}, time.Now())
			token, _, err := svc.IssueSession(ctx, db, u.ID, clientinfo.Info{})
			if err != nil {
				t.Fatal(err)
			}
			req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/groups/12/test", nil)
			req.Header.Set("Cookie", "mdm_session="+token)
			resp, err = http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tt.status && (tt.status != 200 || resp.StatusCode != http.StatusNoContent) {
				t.Fatalf("status %d, want %d", resp.StatusCode, tt.status)
			}
			if len(called) != 1 || called[0] != "group.view 12" {
				t.Fatalf("authorize calls %v", called)
			}
			if tt.err == nil && (gotGrant.AdminType != store.AdminTypeOwner || gotCaller.TelegramID != 2 || gotCaller.IsRoot) {
				t.Fatalf("grant %+v caller %+v", gotGrant, gotCaller)
			}
		})
	}
}

func TestRootOnlyDefault(t *testing.T) {
	ctx := context.Background()
	if _, err := (authz.RootOnly{}).Authorize(ctx, authz.Caller{IsRoot: true}, "instance.groups.list", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := (authz.RootOnly{}).Authorize(ctx, authz.Caller{}, "instance.groups.list", ""); !errors.Is(err, authz.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestResponseSchemasExposeNoSecrets(t *testing.T) {
	db := testutil.OpenTestDB(t)
	_, api := httpapi.Build(httpapi.Deps{DB: db, Auth: auth.NewService(auth.Options{DB: db}), PublicURL: testPublicURL, Static: fstest.MapFS{}})
	doc := api.OpenAPI()
	allowed := map[string]bool{"has_key": true, "key_last4": true, "key_type": true}
	banned := map[string]bool{"token": true, "bot_token": true}
	imageEntry := doc.Components.Schemas.SchemaFromRef("#/components/schemas/ImageEntry")
	if imageEntry == nil {
		t.Fatal("ImageEntry schema not found")
	}
	kvConfigs := map[*huma.Schema]bool{}
	for _, name := range []string{"KvReadNode", "KvWriteNode"} {
		node := doc.Components.Schemas.SchemaFromRef("#/components/schemas/" + name)
		if node == nil || node.Properties["config"] == nil {
			t.Fatalf("%s config schema not found", name)
		}
		kvConfigs[node.Properties["config"]] = true
	}
	seen := map[*huma.Schema]bool{}
	var walk func(where string, s *huma.Schema)
	walk = func(where string, s *huma.Schema) {
		if s == nil || seen[s] {
			return
		}
		seen[s] = true
		if s.Ref != "" {
			walk(where, doc.Components.Schemas.SchemaFromRef(s.Ref))
			return
		}
		walk(where, s.Items)
		for _, sub := range append(append(append([]*huma.Schema{}, s.OneOf...), s.AnyOf...), s.AllOf...) {
			walk(where, sub)
		}
		for name, p := range s.Properties {
			l := strings.ToLower(name)
			if (s == imageEntry || kvConfigs[s]) && name == "key" {
				continue
			}
			if (strings.Contains(l, "key") || strings.Contains(l, "secret") || strings.Contains(l, "cipher") || banned[l]) && !allowed[name] {
				t.Errorf("%s: response field %q", where, name)
			}
			walk(where, p)
		}
	}
	n := 0
	for p, item := range doc.Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			for code, r := range op.Responses {
				for _, mt := range r.Content {
					n++
					walk(p+" "+op.OperationID+" "+code, mt.Schema)
				}
			}
		}
	}
	if n == 0 || !seen[doc.Components.Schemas.SchemaFromRef("#/components/schemas/PlatformLLMUpstreamDetail")] {
		t.Fatalf("walked %d responses, PlatformLLMUpstreamDetail not reached", n)
	}
	for _, name := range []string{"GroupKVEntry", "GroupKVMember", "GroupKVEditResponse", "GroupKVLimits", "MyBotsBody", "MyBotDetail", "RootUserBotItem"} {
		if s := doc.Components.Schemas.SchemaFromRef("#/components/schemas/" + name); s == nil || !seen[s] {
			t.Errorf("%s not reached", name)
		}
	}
}

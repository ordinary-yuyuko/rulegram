//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type lookupBudgetJSON struct {
	Lookups       int `json:"lookups"`
	WindowSeconds int `json:"window_seconds"`
}

type groupLookupBudgetJSON struct {
	Override struct {
		Lookups       *int `json:"lookups"`
		WindowSeconds *int `json:"window_seconds"`
	} `json:"override"`
	Defaults  lookupBudgetJSON `json:"defaults"`
	Effective lookupBudgetJSON `json:"effective"`
	Custom    bool             `json:"custom"`
}

func TestRootLookupBudget(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	root := browserFor(t, env.AppEnv, rootID)
	g := store.Group{ChatID: -1003100000001, Title: "Budget group", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := env.DB.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	defURL := env.BaseURL + "/api/root/lookup-budget"
	groupURL := env.BaseURL + "/api/root/groups/" + strconv.FormatInt(g.ID, 10) + "/lookup-budget"

	t.Run("默认值未设置时为 12 次 / 10 秒，可改", func(t *testing.T) {
		code, body := callJSON(t, root, http.MethodGet, defURL, nil)
		wantStatus(t, "getLookupBudgetDefaults", code, body, http.StatusOK)
		var d lookupBudgetJSON
		if err := json.Unmarshal(body, &d); err != nil || d != (lookupBudgetJSON{12, 10}) {
			t.Fatalf("defaults = %s", body)
		}
		code, body = callJSON(t, root, http.MethodPut, defURL, lookupBudgetJSON{20, 30})
		wantStatus(t, "setLookupBudgetDefaults", code, body, http.StatusOK)
		if err := json.Unmarshal(body, &d); err != nil || d != (lookupBudgetJSON{20, 30}) {
			t.Fatalf("set defaults = %s", body)
		}
	})

	t.Run("越界返回 422 invalid_input", func(t *testing.T) {
		code, body := callJSON(t, root, http.MethodPut, defURL, lookupBudgetJSON{51, 0})
		wantStatus(t, "out of range defaults", code, body, http.StatusUnprocessableEntity)
		s := string(body)
		if !strings.Contains(s, "body.lookups") || !strings.Contains(s, "body.window_seconds") || !strings.Contains(s, "out_of_range") {
			t.Fatalf("body = %s", s)
		}
		code, body = callJSON(t, root, http.MethodPut, groupURL, map[string]any{"lookups": 0, "window_seconds": nil})
		wantStatus(t, "out of range override", code, body, http.StatusUnprocessableEntity)
		if !strings.Contains(string(body), "body.lookups") {
			t.Fatalf("body = %s", body)
		}
	})

	t.Run("每群覆盖，null 跟随默认", func(t *testing.T) {
		code, body := callJSON(t, root, http.MethodGet, groupURL, nil)
		wantStatus(t, "getGroupLookupBudget", code, body, http.StatusOK)
		var v groupLookupBudgetJSON
		if err := json.Unmarshal(body, &v); err != nil || v.Custom || v.Effective != (lookupBudgetJSON{20, 30}) {
			t.Fatalf("view = %s", body)
		}
		code, body = callJSON(t, root, http.MethodPut, groupURL, map[string]any{"lookups": 3, "window_seconds": nil})
		wantStatus(t, "setGroupLookupBudget", code, body, http.StatusOK)
		if err := json.Unmarshal(body, &v); err != nil || !v.Custom || v.Override.Lookups == nil || *v.Override.Lookups != 3 ||
			v.Override.WindowSeconds != nil || v.Effective != (lookupBudgetJSON{3, 30}) || v.Defaults != (lookupBudgetJSON{20, 30}) {
			t.Fatalf("view = %s", body)
		}
		code, body = callJSON(t, root, http.MethodPut, env.BaseURL+"/api/root/groups/999999/lookup-budget", map[string]any{"lookups": nil, "window_seconds": nil})
		wantStatus(t, "missing group", code, body, http.StatusNotFound)
	})

	t.Run("非 Root 不能读写", func(t *testing.T) {
		other := browserFor(t, env.AppEnv, otherID)
		for _, c := range []struct{ method, u string }{{http.MethodGet, defURL}, {http.MethodPut, defURL}, {http.MethodGet, groupURL}, {http.MethodPut, groupURL}} {
			code, body := callJSON(t, other, c.method, c.u, lookupBudgetJSON{5, 5})
			if code == http.StatusOK {
				t.Fatalf("%s %s by non-root = %d %s", c.method, c.u, code, body)
			}
		}
	})
}

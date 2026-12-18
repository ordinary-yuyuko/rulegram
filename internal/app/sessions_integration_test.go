//go:build integration

package app_test

import (
	"net/http"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type sessionList struct {
	Sessions []struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	} `json:"sessions"`
}

func listSessions(t *testing.T, env *testutil.AppEnv, c *http.Client) sessionList {
	t.Helper()
	resp, body := do(t, c, http.MethodGet, env.BaseURL+"/api/sessions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("listSessions: %d %s", resp.StatusCode, body)
	}
	var l sessionList
	mustJSON(t, body, &l)
	return l
}

func TestSessions(t *testing.T) {
	env := testutil.StartApp(t, testutil.AppOptions{})
	a := env.Client
	b := env.NewBrowser()
	login(t, env, a, rootID)
	login(t, env, b, rootID)

	l := listSessions(t, env, a)
	if len(l.Sessions) != 2 {
		t.Fatalf("sessions = %+v", l)
	}
	var currentID, otherDevice string
	for _, s := range l.Sessions {
		if s.Current {
			if currentID != "" {
				t.Fatalf("two current sessions: %+v", l)
			}
			currentID = s.ID
		} else {
			otherDevice = s.ID
		}
	}
	if currentID == "" || otherDevice == "" {
		t.Fatalf("sessions = %+v", l)
	}

	resp, body := do(t, a, http.MethodDelete, env.BaseURL+"/api/sessions/"+otherDevice, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete B: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, b, http.MethodGet, env.BaseURL+"/api/me", nil)
	assertUnauthorized(t, resp, body)
	if resp, body := do(t, a, http.MethodGet, env.BaseURL+"/api/me", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("A after deleting B: %d %s", resp.StatusCode, body)
	}

	o := env.NewBrowser()
	login(t, env, o, otherID)
	var foreign store.Session
	if err := env.DB.Joins("JOIN users ON users.id = sessions.user_id").Where("users.telegram_id = ?", otherID).Take(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"doesnotexist0000000000", foreign.ID, otherDevice} {
		if resp, body := do(t, a, http.MethodDelete, env.BaseURL+"/api/sessions/"+id, nil); resp.StatusCode != http.StatusNotFound {
			t.Fatalf("delete %s: %d %s", id, resp.StatusCode, body)
		}
	}

	login(t, env, b, rootID)
	resp, body = do(t, a, http.MethodDelete, env.BaseURL+"/api/sessions", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("deleteAllSessions: %d %s", resp.StatusCode, body)
	}
	if ck := responseCookie(resp, "rg_session"); ck == nil || ck.MaxAge >= 0 {
		t.Fatalf("deleteAllSessions did not clear rg_session: %v", resp.Header.Values("Set-Cookie"))
	}
	for _, c := range []*http.Client{a, b} {
		resp, body := do(t, c, http.MethodGet, env.BaseURL+"/api/me", nil)
		assertUnauthorized(t, resp, body)
	}
	if resp, body := do(t, o, http.MethodGet, env.BaseURL+"/api/me", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("other user after deleteAll: %d %s", resp.StatusCode, body)
	}
}

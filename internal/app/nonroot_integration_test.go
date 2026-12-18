//go:build integration

package app_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func TestNonRootLogin(t *testing.T) {
	env := testutil.StartApp(t, testutil.AppOptions{})
	login(t, env, env.Client, otherID)

	resp, body := do(t, env.Client, http.MethodGet, env.BaseURL+"/api/me", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("getMe: status %d, body %s", resp.StatusCode, body)
	}
	var me struct {
		TelegramID int64 `json:"telegram_id"`
		IsRoot     bool  `json:"is_root"`
	}
	mustJSON(t, body, &me)
	if me.TelegramID != otherID || me.IsRoot {
		t.Fatalf("getMe = %+v, want telegram_id=%d is_root=false", me, otherID)
	}

	var u store.User
	if err := env.DB.WithContext(context.Background()).Where("telegram_id = ?", otherID).First(&u).Error; err != nil {
		t.Fatalf("users row for %d: %v", otherID, err)
	}
}

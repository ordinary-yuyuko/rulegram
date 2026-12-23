//go:build integration

package app_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil"
)

func gsbStart(t *testing.T, opts testutil.AppOptions) *testutil.AppEnv {
	t.Helper()
	return testutil.StartApp(t, opts)
}

func gsbJoin(t *testing.T, env *testutil.AppEnv, chatID, owner int64, admins ...int64) *store.Group {
	t.Helper()
	env.TG.NewGroup(chatID, "gsb"+strconv.FormatInt(-chatID, 10), models.ChatTypeSupergroup)
	env.TG.AddMemberSilently(chatID, owner, models.ChatMemberTypeOwner)
	for _, a := range admins {
		env.TG.AddMemberSilently(chatID, a, models.ChatMemberTypeAdministrator)
	}
	env.TG.AddBot(chatID, owner)
	env.TG.SetBotAdmin(chatID, true)
	want := append([]int64{owner}, admins...)
	var g *store.Group
	eventually(t, fmt.Sprintf("group %d joined with admins %v", chatID, want), func() bool {
		g = dbGroup(t, env, chatID)
		if g == nil || g.BotStatus != store.BotStatusPresent || g.AdminsSyncedAt == nil {
			return false
		}
		got, err := store.ListGroupAdmins(context.Background(), env.DB, g.ID)
		if err != nil {
			t.Fatal(err)
		}
		have := map[int64]bool{}
		for _, a := range got {
			have[a.TelegramID] = true
		}
		for _, id := range want {
			if !have[id] {
				return false
			}
		}
		return true
	})
	if err := env.DB.Table("groups").Where("id = ? AND service_bot_kind = ?", g.ID, "").
		UpdateColumns(map[string]any{"service_bot_kind": "instance", "instance_bot_grant": true}).Error; err != nil {
		t.Fatal(err)
	}
	return dbGroup(t, env, chatID)
}

func gsbSay(env *testutil.AppEnv, chatID, from int64, text string) {
	env.TG.PushGroupText(chatID, from, text)
}

func gsbSettle(t *testing.T, env *testutil.AppEnv) {
	t.Helper()
	env.WaitIdle(t)
}

func gsbRecords(t *testing.T, env *testutil.AppEnv, chatID int64) []store.ExecutionRecord {
	t.Helper()
	var rs []store.ExecutionRecord
	if err := env.DB.Where("group_id = ?", gsbGroupID(t, env, chatID)).Order("id").Find(&rs).Error; err != nil {
		t.Fatal(err)
	}
	return rs
}

func gsbActionLogs(t *testing.T, env *testutil.AppEnv, chatID int64) []store.ActionLog {
	t.Helper()
	var ls []store.ActionLog
	if err := env.DB.Where("group_id = ?", gsbGroupID(t, env, chatID)).Order("id").Find(&ls).Error; err != nil {
		t.Fatal(err)
	}
	return ls
}

func gsbGroupID(t *testing.T, env *testutil.AppEnv, chatID int64) int64 {
	t.Helper()
	g := dbGroup(t, env, chatID)
	if g == nil {
		t.Fatalf("group %d not registered", chatID)
	}
	return g.ID
}

//go:build integration

package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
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

func gsbPipeline(t *testing.T, chat int64, tune func(*testutil.AppOptions)) (*plEnv, *ubE2E) {
	t.Helper()
	e := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		s := userbots.DefaultSettings()
		s.RegisterPerMinute, s.PerUserLimit = 60, 10
		o.UserBotSettings = &s
		if tune != nil {
			tune(o)
		}
	})
	e.TG.SetBotAdminSilently(chat, true)
	e.TG.WaitFor("getUpdates", 1, waitTimeout)
	return e, &ubE2E{gcEnv: e.gcEnv, logs: e.log}
}

func gsbSelectUser(t *testing.T, e *plEnv, c *http.Client, gid, botID int64) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPut, "/api/groups/"+gcIDs(gid)+"/service-bot", map[string]any{"kind": "user", "bot_id": botID})
}

func gsbJoinBot(t *testing.T, e *plEnv, ub *ubE2E, tok string, botID, chat, gid, by int64) {
	t.Helper()
	ub.join(tok, chat, by)
	eventually(t, fmt.Sprintf("bot %d seen in chat %d", botID, chat), func() bool {
		c, err := store.GetUserBotChat(context.Background(), e.DB, botID, chat)
		if err != nil || c.Status != store.BotStatusPresent {
			return false
		}
		_, err = store.GetUserBotGrant(context.Background(), e.DB, botID, gid)
		return err == nil
	})
}

func gsbServe(t *testing.T, e *plEnv, ub *ubE2E, reg, botID int64) string {
	t.Helper()
	tok := ub.register(t, reg, botID)
	gsbJoinBot(t, e, ub, tok, botID, e.chat, e.gid, groupOwnerID)
	gsbSelectUser(t, e, e.owner, e.gid, botID).want(t, "setGroupServiceBot", http.StatusOK)
	ub.waitServing(t, e.owner, e.gid, true, "")
	return tok
}

func gsbCalls(e *plEnv, tok, method string, chat int64) int {
	return len(e.TG.CallsFor(tok, method, chat))
}

func gsbMainCalls(e *plEnv, method string, chat int64) int {
	return gsbCalls(e, faketg.Token, method, chat)
}

func gsbEpoch(t *testing.T, e *plEnv, gid int64) int64 {
	t.Helper()
	var g store.Group
	if err := e.DB.Take(&g, gid).Error; err != nil {
		t.Fatal(err)
	}
	return g.ServiceBotEpoch
}

type gsbBotJSON struct {
	ID         int64   `json:"id"`
	Username   *string `json:"username"`
	IsInstance bool    `json:"is_instance"`
	Owner      *struct {
		TelegramID  int64   `json:"telegram_id"`
		DisplayName *string `json:"display_name"`
	} `json:"owner"`
}

type gsbBotItemsJSON struct {
	Items []struct {
		ID  int64       `json:"id"`
		Bot *gsbBotJSON `json:"bot"`
	} `json:"items"`
}

func gsbListBots(t *testing.T, e *plEnv, path string) gsbBotItemsJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+path, nil)
	r.want(t, "GET "+path, http.StatusOK)
	var out gsbBotItemsJSON
	mustJSON(t, r.body, &out)
	return out
}

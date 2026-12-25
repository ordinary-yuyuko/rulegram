//go:build integration

package app_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestGroupRegistry(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	root := browserFor(t, env.AppEnv, rootID)

	const chat = int64(-1001001)
	const owner, other = int64(11), int64(12)
	var groupID int64

	t.Run("拉进群不设群管理员：登记、服务中、拉入者，不发提示", func(t *testing.T) {
		newGroupWithAdmins(env.AppEnv, chat, "G1", models.ChatTypeSupergroup, owner)
		env.TG.AddBot(chat, owner)
		groupID = waitRegistered(t, env.AppEnv, chat).ID
		it := findRootGroup(listAllGroups(t, env.AppEnv, root, nil), chat)
		if it == nil {
			t.Fatal("group missing from listAllGroups")
		}
		if !it.Serving || it.BotStatus != store.BotStatusPresent || it.Title != "G1" || it.Type != "supergroup" {
			t.Fatalf("item = %+v", *it)
		}
		if it.AddedBy == nil || it.AddedBy.TelegramID != owner || it.AddedBy.DisplayName != "u11" {
			t.Fatalf("拉入者 = %+v", it.AddedBy)
		}
		stayQuiet(t, env.AppEnv, "sendMessage", chat, 0)
	})

	t.Run("设为群管理员再取消不改变登记；群改名后显示新名字", func(t *testing.T) {
		before := findRootGroup(listAllGroups(t, env.AppEnv, root, nil), chat)
		env.TG.SetBotAdmin(chat, true)
		env.TG.SetBotAdmin(chat, false)
		// The rename comes after both admin changes in the same group's queue, so once it lands they were handled.
		env.TG.Rename(chat, "G1 renamed")
		eventually(t, "new title", func() bool { return dbGroup(t, env.AppEnv, chat).Title == "G1 renamed" })
		after := findRootGroup(listAllGroups(t, env.AppEnv, root, nil), chat)
		if after.Title != "G1 renamed" {
			t.Fatalf("title = %q", after.Title)
		}
		after.Title = before.Title
		if after.ID != before.ID || after.Serving != before.Serving || after.BotStatus != before.BotStatus ||
			!after.JoinedAt.Equal(before.JoinedAt) || *after.AddedBy != *before.AddedBy || after.LeftAt != nil {
			t.Fatalf("registration changed: before %+v, after %+v", *before, *after)
		}
		stayQuiet(t, env.AppEnv, "sendMessage", chat, 0)
	})

	t.Run("踢出后 bot 不在群内、未服务；另一个人重新拉进沿用原登记", func(t *testing.T) {
		env.TG.KickBot(chat, owner)
		waitBotStatus(t, env.AppEnv, chat, store.BotStatusLeft)
		it := findRootGroup(listAllGroups(t, env.AppEnv, root, nil), chat)
		if it.BotStatus != store.BotStatusLeft || it.Serving || it.LeftAt == nil {
			t.Fatalf("after kick = %+v", *it)
		}
		env.TG.AddBot(chat, other)
		eventually(t, "re-added by other", func() bool {
			g := dbGroup(t, env.AppEnv, chat)
			return g.BotStatus == store.BotStatusPresent && g.AddedByID != nil && *g.AddedByID == other
		})
		list := listAllGroups(t, env.AppEnv, root, nil)
		n := 0
		for _, g := range list {
			if g.ChatID == chat {
				n++
			}
		}
		it = findRootGroup(list, chat)
		if n != 1 || it.ID != groupID || !it.Serving || it.AddedBy.TelegramID != other || it.LeftAt != nil {
			t.Fatalf("%d items for chat; item = %+v, want id %d", n, *it, groupID)
		}
	})

	t.Run("拉进频道立即退出且不登记", func(t *testing.T) {
		const ch = int64(-1009009)
		env.TG.NewGroup(ch, "channel", models.ChatTypeChannel)
		env.TG.AddBot(ch, owner)
		waitChatCalls(t, env.AppEnv, "leaveChat", ch, 1)
		if findRootGroup(listAllGroups(t, env.AppEnv, root, nil), ch) != nil || dbGroup(t, env.AppEnv, ch) != nil {
			t.Fatal("channel was registered")
		}
	})

	t.Run("群迁移：两条迁移消息任意顺序、重复，只剩新群 ID 的一条", func(t *testing.T) {
		cases := []struct {
			name      string
			old, next int64
			push      func(old, next int64)
		}{
			{"旧先新后", -2001, -1002002001, func(o, n int64) { env.TG.Migrate(o, n, false) }},
			{"新先旧后", -2002, -1002002002, func(o, n int64) { env.TG.Migrate(o, n, true) }},
			{"重复两遍", -2003, -1002002003, func(o, n int64) { env.TG.Migrate(o, n, false); env.TG.Migrate(o, n, true) }},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				newGroupWithAdmins(env.AppEnv, c.old, "basic "+c.name, models.ChatTypeGroup, owner)
				env.TG.AddBot(c.old, owner)
				id := waitRegistered(t, env.AppEnv, c.old).ID
				c.push(c.old, c.next)
				eventually(t, "migrated", func() bool {
					g := dbGroup(t, env.AppEnv, c.next)
					return g != nil && dbGroup(t, env.AppEnv, c.old) == nil
				})
				// Let a duplicate or late migration message land before checking that nothing was split.
				stayQuiet(t, env.AppEnv, "leaveChat", c.next, 0)
				list := listAllGroups(t, env.AppEnv, root, nil)
				if findRootGroup(list, c.old) != nil {
					t.Fatal("old chat ID still listed")
				}
				n := 0
				for _, g := range list {
					if g.ID == id {
						n++
					}
				}
				it := findRootGroup(list, c.next)
				if n != 1 || it == nil || it.ID != id || it.Type != "supergroup" || !it.Serving || it.AddedBy == nil || it.AddedBy.TelegramID != owner {
					t.Fatalf("%d items with id %d; new item %+v", n, id, it)
				}
				if countRows(t, env.AppEnv, &store.GroupAdmin{}, "group_id = ?", id) == 0 {
					t.Fatal("群管理名单 lost in migration")
				}
			})
		}
	})

	t.Run("未登记的群发来更新：查询后补登记，拉入者未知，冷却内不再查询", func(t *testing.T) {
		const g = int64(-1007001)
		newGroupWithAdmins(env.AppEnv, g, "unregistered", models.ChatTypeSupergroup, owner)
		env.TG.AddBotSilently(g, owner)
		env.TG.PushGroupText(g, owner, "hello")
		reg := waitRegistered(t, env.AppEnv, g)
		if reg.AddedByID != nil {
			t.Fatalf("拉入者 = %v, want unknown", *reg.AddedByID)
		}
		n := len(chatCalls(env.AppEnv, "getChatAdministrators", g))
		env.TG.PushGroupText(g, owner, "again")
		stayQuiet(t, env.AppEnv, "getChatAdministrators", g, n)
		if it := findRootGroup(listAllGroups(t, env.AppEnv, root, nil), g); it == nil || it.AddedBy != nil || !it.Serving {
			t.Fatalf("item = %+v", it)
		}
	})

	t.Run("未登记的群查到 bot 不在：不登记、不退群，60 秒内只查一次", func(t *testing.T) {
		const g = int64(-1007002)
		newGroupWithAdmins(env.AppEnv, g, "not in", models.ChatTypeSupergroup, owner)
		env.TG.PushGroupText(g, owner, "hello")
		waitChatCalls(t, env.AppEnv, "getChatAdministrators", g, 1)
		env.TG.PushGroupText(g, owner, "again")
		stayQuiet(t, env.AppEnv, "getChatAdministrators", g, 1)
		if dbGroup(t, env.AppEnv, g) != nil {
			t.Fatal("group registered although the bot is not in it")
		}
		if len(chatCalls(env.AppEnv, "leaveChat", g)) != 0 {
			t.Fatal("leaveChat sent")
		}
	})

	t.Run("未登记的群查询遇到临时故障：不登记", func(t *testing.T) {
		const g = int64(-1007003)
		newGroupWithAdmins(env.AppEnv, g, "flaky", models.ChatTypeSupergroup, owner)
		env.TG.AddBotSilently(g, owner)
		env.TG.FailNext("getChatAdministrators", g, 1, http.StatusInternalServerError, 0)
		env.TG.PushGroupText(g, owner, "hello")
		waitChatCalls(t, env.AppEnv, "getChatAdministrators", g, 1)
		stayQuiet(t, env.AppEnv, "getChatMember", g, 0)
		if dbGroup(t, env.AppEnv, g) != nil {
			t.Fatal("group registered after a temporary failure")
		}
	})

	t.Run("非 Root 访问全部群得到 404；订阅了新的更新类型后登录照常可用", func(t *testing.T) {
		for _, u := range []string{"my_chat_member", "chat_member", "message", "callback_query"} {
			if !slices.Contains(env.TG.AllowedUpdates(), u) {
				t.Fatalf("allowed_updates %v lacks %s", env.TG.AllowedUpdates(), u)
			}
		}
		c := browserFor(t, env.AppEnv, otherID)
		code, body := callJSON(t, c, http.MethodGet, env.BaseURL+"/api/root/groups", nil)
		wantStatus(t, "listAllGroups as non-Root", code, body, http.StatusNotFound)
	})
}

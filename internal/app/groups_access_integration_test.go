//go:build integration

package app_test

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

const (
	groupOwnerID = int64(11)
	groupAdminID = int64(12)
	plainUserID  = int64(13)
	otherBotID   = int64(77)
	// adminRefresh is the default 群管理名单刷新间隔.
	adminRefresh = 5 * time.Minute
)

type adminFixture struct {
	env                       *groupsEnv
	chat, id                  int64
	owner, admin, plain, root *http.Client
}

// newAdminFixture logs in 群主, 群管理员, a plain user and Root, then has the owner pull the bot into
// a group that also has another bot as 群管理员. The bot itself is made 群管理员 when botAdmin is set.
func newAdminFixture(t *testing.T, chat int64, typ models.ChatType, botAdmin bool, tune func(*groups.Options)) *adminFixture {
	t.Helper()
	env := startGroupsApp(t, groupsAppOpts{Tune: tune})
	f := &adminFixture{env: env, chat: chat}
	f.owner = browserFor(t, env.AppEnv, groupOwnerID)
	f.admin = browserFor(t, env.AppEnv, groupAdminID)
	f.plain = browserFor(t, env.AppEnv, plainUserID)
	f.root = browserFor(t, env.AppEnv, rootID)
	newGroupWithAdmins(env.AppEnv, chat, "Admins "+strconv.FormatInt(-chat, 10), typ, groupOwnerID, groupAdminID)
	env.Wrap.AddExtraAdmin(chat, telegram.ChatMember{UserID: otherBotID, IsBot: true, Status: "administrator", FirstName: "OtherBot"})
	env.TG.AddBot(chat, groupOwnerID)
	f.id = waitRegistered(t, env.AppEnv, chat).ID
	if botAdmin {
		env.TG.SetBotAdmin(chat, true)
		eventually(t, "bot admin seen", func() bool {
			g, _ := env.TG.Group(chat)
			return g.Bot.Status == models.ChatMemberTypeAdministrator
		})
	}
	return f
}

func (f *adminFixture) adminCalls() int {
	return len(chatCalls(f.env.AppEnv, "getChatAdministrators", f.chat))
}

func (f *adminFixture) get(t *testing.T, c *http.Client) (int, groupJSON, []byte) {
	t.Helper()
	return getGroup(t, f.env.AppEnv, c, f.id)
}

func (f *adminFixture) wantGet(t *testing.T, who string, c *http.Client, want int) groupJSON {
	t.Helper()
	code, g, body := f.get(t, c)
	wantStatus(t, "getGroup as "+who, code, body, want)
	return g
}

func TestGroupAccess(t *testing.T) {
	const chat = int64(-1004001)

	t.Run("我的群和群首页：群管理类型、群管理名单不含其他 bot 和本 bot", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		for _, c := range []struct {
			who  string
			cl   *http.Client
			want string
		}{{"群主", f.owner, store.AdminTypeOwner}, {"群管理员", f.admin, store.AdminTypeAdmin}} {
			mg := findMyGroup(myGroups(t, f.env.AppEnv, c.cl), f.id)
			if mg == nil || mg.AdminType != c.want || !mg.Serving || mg.ChatID != chat {
				t.Fatalf("%s 我的群 item = %+v", c.who, mg)
			}
		}
		g := f.wantGet(t, "群主", f.owner, http.StatusOK)
		want := []groupAdminJSON{{groupOwnerID, "u11", store.AdminTypeOwner}, {groupAdminID, "u12", store.AdminTypeAdmin}}
		got := slices.Clone(g.Admins)
		slices.SortFunc(got, func(a, b groupAdminJSON) int { return int(a.TelegramID - b.TelegramID) })
		if !slices.Equal(got, want) {
			t.Fatalf("群管理名单 = %+v, want %+v", g.Admins, want)
		}
		if g.AdminType == nil || *g.AdminType != store.AdminTypeOwner || g.AdminsStale || g.AdminsSyncedAt == nil ||
			!slices.Equal(g.AllowedActions, []string{"group.view", "group.info.refresh", "group.llm_upstreams.view", "group.llm_upstreams.manage", "group.llm_upstreams.delegate", "group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.retention.manage", "group.blueprints.gc", "group.actions.view", "group.settings.manage", "group.records.export", "group.records.export.delegate", "group.kv.view", "group.kv.manage", "group.service_bot.manage", "group.service_bot.delegate", "group.send_nodes.manage", "group.send_nodes.enable"}) ||
			g.AddedBy == nil || g.AddedBy.TelegramID != groupOwnerID || g.BotStatus != store.BotStatusPresent || !g.Serving {
			t.Fatalf("群主's group = %+v", g)
		}
		ga := f.wantGet(t, "群管理员", f.admin, http.StatusOK)
		if ga.AdminType == nil || *ga.AdminType != store.AdminTypeAdmin || !slices.Equal(ga.AllowedActions, []string{"group.view", "group.llm_upstreams.view", "group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.actions.view", "group.settings.manage", "group.kv.view", "group.kv.manage"}) {
			t.Fatalf("群管理员's group = %+v", ga)
		}
		if mine := myGroups(t, f.env.AppEnv, f.plain); len(mine) != 0 {
			t.Fatalf("plain user's 我的群 = %+v", mine)
		}
	})

	t.Run("bot 是群管理员时撤销群管理员：下一次请求就 404，我的群里没有", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		before := dbGroup(t, f.env.AppEnv, chat).AdminsSyncedAt
		f.env.TG.SetMemberStatus(chat, groupAdminID, models.ChatMemberTypeMember)
		eventually(t, "admin removed from 群管理名单", func() bool {
			return countRows(t, f.env.AppEnv, &store.GroupAdmin{}, "group_id = ? AND telegram_id = ?", f.id, groupAdminID) == 0
		})
		if after := dbGroup(t, f.env.AppEnv, chat).AdminsSyncedAt; !after.Equal(*before) {
			t.Fatalf("one person's change moved admins_synced_at from %v to %v", before, after)
		}
		f.wantGet(t, "撤销后的群管理员", f.admin, http.StatusNotFound)
		if findMyGroup(myGroups(t, f.env.AppEnv, f.admin), f.id) != nil {
			t.Fatal("group still in 我的群")
		}
		f.wantGet(t, "群主", f.owner, http.StatusOK)
	})

	t.Run("撤销通知丢失：超过刷新间隔后先刷新名单再 404", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		f.env.TG.SetMemberStatusSilently(chat, groupAdminID, models.ChatMemberTypeMember)
		f.wantGet(t, "群管理员 before refresh is due", f.admin, http.StatusOK)
		f.env.Clock.Advance(adminRefresh + time.Second)
		n := f.adminCalls()
		f.wantGet(t, "撤销后的群管理员", f.admin, http.StatusNotFound)
		if got := f.adminCalls(); got != n+1 {
			t.Fatalf("getChatAdministrators calls %d → %d, want one", n, got)
		}
	})

	t.Run("后台巡检更新名单：新上任的群管理员在我的群里看到这个群", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, false, nil)
		const newAdmin = int64(14)
		c := browserFor(t, f.env.AppEnv, newAdmin)
		f.env.TG.AddMemberSilently(chat, newAdmin, models.ChatMemberTypeAdministrator)
		if findMyGroup(myGroups(t, f.env.AppEnv, c), f.id) != nil {
			t.Fatal("new admin sees the group before any sync")
		}
		f.env.Clock.Advance(adminRefresh + time.Second)
		if err := f.env.Groups.SweepOnce(context.Background(), 2); err != nil {
			t.Fatal(err)
		}
		if mg := findMyGroup(myGroups(t, f.env.AppEnv, c), f.id); mg == nil || mg.AdminType != store.AdminTypeAdmin {
			t.Fatalf("new admin's 我的群 item = %+v", mg)
		}
	})

	t.Run("bot 不是群管理员的群照常可见可进", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, false, nil)
		if findMyGroup(myGroups(t, f.env.AppEnv, f.owner), f.id) == nil {
			t.Fatal("group missing from 群主's 我的群")
		}
		f.wantGet(t, "群主", f.owner, http.StatusOK)
	})

	t.Run("名单过期时并发请求只拉一次名单，发起者中途断开不影响其他人", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		f.env.Clock.Advance(adminRefresh + time.Second)
		n := f.adminCalls()
		release := f.env.Wrap.Hold(chat)
		defer release()

		ctxA, cancelA := context.WithCancel(context.Background())
		aDone := make(chan error, 1)
		go func() {
			_, _, err := tryJSON(ctxA, f.owner, http.MethodGet, f.env.BaseURL+"/api/groups/"+strconv.FormatInt(f.id, 10), nil)
			aDone <- err
		}()
		select {
		case <-f.env.Wrap.entered:
		case <-time.After(waitTimeout):
			t.Fatal("the first request never started a sync")
		}

		var wg sync.WaitGroup
		codes := make([]int, 9)
		errs := make([]error, 9)
		for i := range 9 {
			c := f.owner
			if i%2 == 1 {
				c = f.admin
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i], _, errs[i] = tryJSON(context.Background(), c, http.MethodGet, f.env.BaseURL+"/api/groups/"+strconv.FormatInt(f.id, 10), nil)
			}()
		}
		cancelA()
		if err := <-aDone; err == nil {
			t.Log("the first request finished before it was cancelled")
		}
		release()
		wg.Wait()
		for i := range 9 {
			if errs[i] != nil || codes[i] != http.StatusOK {
				t.Fatalf("request %d: status %d, err %v", i, codes[i], errs[i])
			}
		}
		if got := f.adminCalls(); got != n+1 {
			t.Fatalf("getChatAdministrators calls %d → %d, want exactly one", n, got)
		}
	})

	t.Run("刷新失败：3 倍刷新间隔内用旧名单，超过返回 503 且会话保留", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, func(o *groups.Options) { o.Backoff = 10 * time.Millisecond })
		f.env.TG.FailNext("getChatAdministrators", chat, 100, http.StatusInternalServerError, 0)
		f.env.Clock.Advance(adminRefresh + time.Minute)
		g := f.wantGet(t, "群主 with an old list", f.owner, http.StatusOK)
		if !g.AdminsStale || g.AdminsSyncedAt == nil {
			t.Fatalf("admins_stale = %v, admins_synced_at = %v", g.AdminsStale, g.AdminsSyncedAt)
		}
		f.env.Clock.Advance(2*adminRefresh + time.Minute)
		eventually(t, "backoff to pass", func() bool {
			n, _ := f.env.Valkey.Exists(context.Background(), kv.GroupBackoffKey(chat)).Result()
			return n == 0
		})
		f.wantGet(t, "群主 with a list older than 3 intervals", f.owner, http.StatusServiceUnavailable)
		resp, body := getMe(t, f.env.AppEnv, f.owner, "")
		wantStatus(t, "getMe after 503", resp.StatusCode, body, http.StatusOK)
	})

	t.Run("停机超过刷新间隔后第一次访问先同步，没超过不同步", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		n := f.adminCalls()
		f.env.Clock.Advance(adminRefresh - time.Minute)
		f.wantGet(t, "群主", f.owner, http.StatusOK)
		if got := f.adminCalls(); got != n {
			t.Fatalf("synced although the list was fresh: %d → %d", n, got)
		}
		f.env.Clock.Advance(2 * time.Minute)
		f.wantGet(t, "群主", f.owner, http.StatusOK)
		f.wantGet(t, "群主", f.owner, http.StatusOK)
		if got := f.adminCalls(); got != n+1 {
			t.Fatalf("getChatAdministrators calls %d → %d, want one", n, got)
		}
	})

	t.Run("刷新群信息：第二次冷却，Telegram 只收到一次；群管理员调用 403", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		code, r, body := refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo", code, body, http.StatusOK)
		if r.Result != groups.RefreshDone || r.RetryAfterSeconds != 60 || r.Group.ID != f.id {
			t.Fatalf("first refresh = %+v", r)
		}
		code, r, body = refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo again", code, body, http.StatusOK)
		if r.Result != groups.RefreshCooldown || r.RetryAfterSeconds < 1 || r.RetryAfterSeconds > 60 || r.Group.ID != f.id {
			t.Fatalf("second refresh = %+v", r)
		}
		if got := len(chatCalls(f.env.AppEnv, "getChat", chat)); got != 1 {
			t.Fatalf("getChat calls = %d, want 1", got)
		}
		code, _, body = refreshGroup(t, f.env.AppEnv, f.admin, f.id)
		wantStatus(t, "refreshGroupInfo as 群管理员", code, body, http.StatusForbidden)
	})

	t.Run("刷新群信息冷却期内：名单超过 3 倍刷新间隔也不调 Telegram、不返回 503", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		code, r, body := refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo", code, body, http.StatusOK)
		if r.Result != groups.RefreshDone {
			t.Fatalf("first refresh = %+v", r)
		}
		f.env.Clock.Advance(3*adminRefresh + time.Minute)
		admins, chats := f.adminCalls(), len(chatCalls(f.env.AppEnv, "getChat", chat))
		code, r, body = refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo in cooldown", code, body, http.StatusOK)
		if r.Result != groups.RefreshCooldown || r.RetryAfterSeconds < 1 || r.RetryAfterSeconds > 60 {
			t.Fatalf("refresh in cooldown = %+v", r)
		}
		code, _, body = refreshGroup(t, f.env.AppEnv, f.admin, f.id)
		wantStatus(t, "refreshGroupInfo as 群管理员 in cooldown", code, body, http.StatusForbidden)
		code, _, body = refreshGroup(t, f.env.AppEnv, f.plain, f.id)
		wantStatus(t, "refreshGroupInfo as outsider in cooldown", code, body, http.StatusNotFound)
		if a, c := f.adminCalls(), len(chatCalls(f.env.AppEnv, "getChat", chat)); a != admins || c != chats {
			t.Fatalf("Telegram called during cooldown: getChatAdministrators %d → %d, getChat %d → %d", admins, a, chats, c)
		}
	})

	t.Run("改名通知丢失：群主刷新群信息后显示新名字", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		f.env.TG.RenameSilently(chat, "Renamed quietly")
		code, r, body := refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo", code, body, http.StatusOK)
		if r.Result != groups.RefreshDone || r.Group.Title != "Renamed quietly" {
			t.Fatalf("refresh = %+v", r)
		}
		if g := f.wantGet(t, "群主", f.owner, http.StatusOK); g.Title != "Renamed quietly" {
			t.Fatalf("群首页 title = %q", g.Title)
		}
		if it := findRootGroup(listAllGroups(t, f.env.AppEnv, f.root, nil), chat); it == nil || it.Title != "Renamed quietly" {
			t.Fatalf("全部群 item = %+v", it)
		}
	})

	t.Run("群迁移消息丢失：群主刷新群信息后群 ID 变新，内部 ID 不变", func(t *testing.T) {
		const old, newID = int64(-4002), int64(-1004002)
		f := newAdminFixture(t, old, models.ChatTypeGroup, false, nil)
		f.env.TG.MigrateSilently(old, newID)
		code, r, body := refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo", code, body, http.StatusOK)
		if r.Result != groups.RefreshDone || r.Group.ID != f.id || r.Group.ChatID != newID || r.Group.Type != "supergroup" || r.Group.BotStatus != store.BotStatusPresent {
			t.Fatalf("refresh = %+v", r)
		}
		if g := f.wantGet(t, "群主", f.owner, http.StatusOK); g.ChatID != newID {
			t.Fatalf("群首页 chat_id = %d", g.ChatID)
		}
		if dbGroup(t, f.env.AppEnv, old) != nil {
			t.Fatal("old chat ID still registered")
		}
	})

	t.Run("群迁移消息丢失：后台巡检也能发现", func(t *testing.T) {
		const old, newID = int64(-4003), int64(-1004003)
		f := newAdminFixture(t, old, models.ChatTypeGroup, false, nil)
		f.env.TG.MigrateSilently(old, newID)
		f.env.Clock.Advance(adminRefresh + time.Second)
		if err := f.env.Groups.SweepOnce(context.Background(), 2); err != nil {
			t.Fatal(err)
		}
		g := dbGroup(t, f.env.AppEnv, newID)
		if g == nil || g.ID != f.id || g.BotStatus != store.BotStatusPresent || dbGroup(t, f.env.AppEnv, old) != nil {
			t.Fatalf("after sweep: new %+v", g)
		}
	})

	t.Run("Root 不在名单里也能进群首页和刷新群信息；普通用户 404", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		g := f.wantGet(t, "Root", f.root, http.StatusOK)
		if g.AdminType != nil || !slices.Equal(g.AllowedActions, []string{"group.view", "group.info.refresh", "group.llm_upstreams.view", "group.llm_upstreams.manage", "group.llm_upstreams.delegate", "group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.retention.manage", "group.blueprints.gc", "group.actions.view", "group.settings.manage", "group.records.export", "group.records.export.delegate", "group.kv.view", "group.kv.manage", "group.service_bot.manage", "group.service_bot.delegate", "group.send_nodes.manage", "group.send_nodes.enable"}) {
			t.Fatalf("Root's group = %+v", g)
		}
		code, r, body := refreshGroup(t, f.env.AppEnv, f.root, f.id)
		wantStatus(t, "refreshGroupInfo as Root", code, body, http.StatusOK)
		if r.Result != groups.RefreshDone {
			t.Fatalf("Root refresh = %+v", r)
		}
		f.wantGet(t, "普通用户", f.plain, http.StatusNotFound)
		code, _, body = refreshGroup(t, f.env.AppEnv, f.plain, f.id)
		wantStatus(t, "refreshGroupInfo as 普通用户", code, body, http.StatusNotFound)
	})

	t.Run("bot 被踢出后原群主 404、我的群里置灰；Root 仍能进", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		f.env.TG.KickBot(chat, groupOwnerID)
		waitBotStatus(t, f.env.AppEnv, chat, store.BotStatusLeft)
		f.wantGet(t, "原群主", f.owner, http.StatusNotFound)
		if mg := findMyGroup(myGroups(t, f.env.AppEnv, f.owner), f.id); mg == nil || mg.BotStatus != store.BotStatusLeft || mg.Serving {
			t.Fatalf("left group in 我的群 = %+v", mg)
		}
		if g := f.wantGet(t, "Root", f.root, http.StatusOK); g.BotStatus != store.BotStatusLeft || g.Serving {
			t.Fatalf("Root's group = %+v", g)
		}
	})

	t.Run("限流 retry_after=30：退避期内不再对这个群发请求", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		f.env.TG.FailNext("getChatAdministrators", chat, 1, http.StatusTooManyRequests, 30)
		f.env.Clock.Advance(adminRefresh + time.Second)
		if g := f.wantGet(t, "群主 while rate limited", f.owner, http.StatusOK); !g.AdminsStale {
			t.Fatal("admins_stale = false after a rate-limited refresh")
		}
		ttl, err := f.env.Valkey.PTTL(context.Background(), kv.GroupBackoffKey(chat)).Result()
		if err != nil || ttl < 25*time.Second || ttl > 30*time.Second {
			t.Fatalf("backoff ttl = %v (err %v), want about 30s", ttl, err)
		}
		n := f.adminCalls()
		f.env.Clock.Advance(adminRefresh)
		f.wantGet(t, "群主 during backoff", f.owner, http.StatusOK)
		if err := f.env.Groups.SweepOnce(context.Background(), 2); err != nil {
			t.Fatal(err)
		}
		if got := f.adminCalls(); got != n {
			t.Fatalf("getChatAdministrators sent during backoff: %d → %d", n, got)
		}
	})

	t.Run("公开超级群里 bot 被移出且通知丢失：同步再问一次 bot 自己，发现不在", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, false, nil)
		f.env.TG.SetPublic(chat, true)
		f.env.TG.SetMemberStatusSilently(chat, faketg.BotID, models.ChatMemberTypeLeft)
		f.env.Clock.Advance(adminRefresh + time.Second)
		n := len(chatCalls(f.env.AppEnv, "getChatMember", chat))
		f.wantGet(t, "群主", f.owner, http.StatusNotFound)
		if got := len(chatCalls(f.env.AppEnv, "getChatMember", chat)); got != n+1 {
			t.Fatalf("getChatMember calls %d → %d, want one more", n, got)
		}
		if g := dbGroup(t, f.env.AppEnv, chat); g.BotStatus != store.BotStatusLeft {
			t.Fatalf("bot_status = %s", g.BotStatus)
		}
	})

	t.Run("群设置：getGroup 带 settings 和群管理员的 username；群管理员和 Root 能改，别人被拒绝", func(t *testing.T) {
		f := newAdminFixture(t, chat, models.ChatTypeSupergroup, true, nil)
		const helperID = int64(14)
		f.env.Wrap.AddExtraAdmin(chat, telegram.ChatMember{UserID: helperID, Status: "administrator", FirstName: "Helper", Username: "helper14"})
		code, _, body := refreshGroup(t, f.env.AppEnv, f.owner, f.id)
		wantStatus(t, "refreshGroupInfo", code, body, http.StatusOK)

		type settingsJSON struct {
			DeleteServiceMessages []string `json:"delete_service_messages"`
			MuteChannelAsBan      bool     `json:"mute_channel_as_ban"`
		}
		type detailJSON struct {
			Admins []struct {
				TelegramID int64   `json:"telegram_id"`
				Username   *string `json:"username"`
			} `json:"admins"`
			Settings *settingsJSON `json:"settings"`
		}
		read := func(who string, c *http.Client) detailJSON {
			t.Helper()
			_, _, body := f.get(t, c)
			var d detailJSON
			mustJSON(t, body, &d)
			if d.Settings == nil || d.Settings.DeleteServiceMessages == nil {
				t.Fatalf("%s: getGroup settings missing: %s", who, body)
			}
			return d
		}
		d := read("群主", f.owner)
		if len(d.Settings.DeleteServiceMessages) != 0 || d.Settings.MuteChannelAsBan {
			t.Fatalf("default settings = %+v", d.Settings)
		}
		seen := false
		for _, a := range d.Admins {
			switch a.TelegramID {
			case helperID:
				seen = a.Username != nil && *a.Username == "helper14"
			case groupOwnerID, groupAdminID:
				if a.Username != nil {
					t.Fatalf("admin %d username = %q, want null", a.TelegramID, *a.Username)
				}
			}
		}
		if !seen {
			t.Fatalf("helper admin username missing: %+v", d.Admins)
		}

		u := f.env.BaseURL + "/api/groups/" + strconv.FormatInt(f.id, 10) + "/settings"
		code, body = callJSON(t, f.admin, http.MethodPut, u, map[string]any{"delete_service_messages": []string{"join", "leave", "join"}, "mute_channel_as_ban": true})
		wantStatus(t, "setGroupSettings as 群管理员", code, body, http.StatusOK)
		var got settingsJSON
		mustJSON(t, body, &got)
		if !slices.Equal(got.DeleteServiceMessages, []string{"join", "leave"}) || !got.MuteChannelAsBan {
			t.Fatalf("setGroupSettings = %+v", got)
		}
		if d := read("群管理员", f.admin); !slices.Equal(d.Settings.DeleteServiceMessages, []string{"join", "leave"}) || !d.Settings.MuteChannelAsBan {
			t.Fatalf("settings after PUT = %+v", d.Settings)
		}

		code, body = callJSON(t, f.root, http.MethodPut, u, map[string]any{"delete_service_messages": []string{"pin"}, "mute_channel_as_ban": false})
		wantStatus(t, "setGroupSettings as Root", code, body, http.StatusOK)
		if d := read("Root", f.root); !slices.Equal(d.Settings.DeleteServiceMessages, []string{"pin"}) || d.Settings.MuteChannelAsBan {
			t.Fatalf("settings after Root PUT = %+v", d.Settings)
		}

		code, body = callJSON(t, f.plain, http.MethodPut, u, map[string]any{"delete_service_messages": []string{}, "mute_channel_as_ban": false})
		wantStatus(t, "setGroupSettings as 普通用户", code, body, http.StatusNotFound)

		code, body = callJSON(t, f.owner, http.MethodPut, u, map[string]any{"delete_service_messages": []string{"join", "sticker"}, "mute_channel_as_ban": false})
		wantStatus(t, "setGroupSettings unknown kind", code, body, http.StatusUnprocessableEntity)
		var pe gcErrJSON
		mustJSON(t, body, &pe)
		if len(pe.Errors) != 1 || pe.Errors[0].Location != "body.delete_service_messages" || pe.Errors[0].Message != "unknown_value" {
			t.Fatalf("unknown kind errors = %s", body)
		}
		if d := read("群主", f.owner); !slices.Equal(d.Settings.DeleteServiceMessages, []string{"pin"}) {
			t.Fatalf("rejected PUT changed settings: %+v", d.Settings)
		}
	})
}

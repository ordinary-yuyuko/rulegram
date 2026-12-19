//go:build integration

package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

// Each test stays within the per-IP login limit (5 per minute); Valkey is flushed per app.

// loginRefused runs the login flow for someone without 登录权限 and checks no session is issued.
func loginRefused(t *testing.T, env *groupsEnv, tgID int64) {
	t.Helper()
	c := env.NewBrowser()
	lr := createLogin(t, env.AppEnv, c, nil)
	msg := openLink(t, env.AppEnv, tgID, lr.token(t))
	n := len(env.TG.Calls("editMessageText"))
	press(t, env.AppEnv, tgID, msg.MessageID, buttonData(t, msg, lr.Digits))
	edit := nextCall(t, env.TG, "editMessageText", n)
	if want := botmsg.Text(lang, botmsg.KindNotEligible, nil); edit.Params["text"] != want {
		t.Fatalf("bot reply = %q, want %q", edit.Params["text"], want)
	}
	status, resp := poll(t, env.AppEnv, c)
	if status != "not_eligible" || responseCookie(resp, "rg_session") != nil {
		t.Fatalf("poll: status %q, Set-Cookie %v", status, resp.Header.Values("Set-Cookie"))
	}
}

func TestMS2OpenModeAddBotThenLogInSeesGroup(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	const chat = int64(-1008001)
	newGroupWithAdmins(env.AppEnv, chat, "Open group", models.ChatTypeSupergroup, groupOwnerID)
	env.TG.AddBot(chat, groupOwnerID)
	id := waitRegistered(t, env.AppEnv, chat).ID

	c := browserFor(t, env.AppEnv, groupOwnerID)
	mg := findMyGroup(myGroups(t, env.AppEnv, c), id)
	if mg == nil || mg.AdminType != store.AdminTypeOwner || !mg.Serving {
		t.Fatalf("我的群 item = %+v", mg)
	}
	code, g, body := getGroup(t, env.AppEnv, c, id)
	wantStatus(t, "getGroup", code, body, http.StatusOK)
	if g.ChatID != chat || g.Title != "Open group" {
		t.Fatalf("群首页 = %+v", g)
	}
}

func TestMS2BotAdminDoesNotMatter(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	root := browserFor(t, env.AppEnv, rootID)
	const chat = int64(-1008002)
	newGroupWithAdmins(env.AppEnv, chat, "T0", models.ChatTypeSupergroup, groupOwnerID)
	env.TG.AddBot(chat, groupOwnerID)
	waitRegistered(t, env.AppEnv, chat)

	for i, admin := range []bool{true, false} {
		env.TG.SetBotAdmin(chat, admin)
		title := "T" + string(rune('1'+i))
		env.TG.Rename(chat, title)
		eventually(t, "group message handled with bot admin="+title, func() bool { return dbGroup(t, env.AppEnv, chat).Title == title })
		it := findRootGroup(listAllGroups(t, env.AppEnv, root, nil), chat)
		if it == nil || !it.Serving || it.BotStatus != store.BotStatusPresent {
			t.Fatalf("bot admin=%v: item %+v", admin, it)
		}
	}
	stayQuiet(t, env.AppEnv, "sendMessage", chat, 0)
}

func TestMS2AllowlistBlockedGroupApprovedThenRejoins(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	r := rootAPI{env: env.AppEnv, c: browserFor(t, env.AppEnv, rootID)}
	r.setMode(t, store.AccessModeAllowlist)
	const chat = int64(-1008003)
	newGroupWithAdmins(env.AppEnv, chat, "Wants in", models.ChatTypeSupergroup, groupOwnerID)

	env.TG.AddBot(chat, groupOwnerID)
	waitLeave(t, env.AppEnv, chat, 1)
	waitRequest(t, r, store.AdmissionPending, chat, func(a admissionJSON) bool { return a.Count == 1 })
	if dbGroup(t, env.AppEnv, chat) != nil {
		t.Fatal("blocked group registered")
	}

	code, body := r.decide(t, chat, "approve")
	wantStatus(t, "approveAdmissionRequest", code, body, http.StatusOK)
	env.TG.AddBot(chat, groupOwnerID)
	id := waitRegistered(t, env.AppEnv, chat).ID
	stayQuiet(t, env.AppEnv, "leaveChat", chat, 1)

	c := browserFor(t, env.AppEnv, groupOwnerID)
	if mg := findMyGroup(myGroups(t, env.AppEnv, c), id); mg == nil || !mg.Serving {
		t.Fatalf("我的群 item = %+v", mg)
	}
}

func TestMS2AllowlistOnlyAllowlistedAdminsLogIn(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	r := rootAPI{env: env.AppEnv, c: browserFor(t, env.AppEnv, rootID)}
	const listed, blocked = int64(-1008004), int64(-1008005)
	const blockedOwner = int64(21)
	newGroupWithAdmins(env.AppEnv, listed, "Listed", models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
	env.TG.AddBot(listed, groupOwnerID)
	waitRegistered(t, env.AppEnv, listed)
	r.setMode(t, store.AccessModeAllowlist)

	newGroupWithAdmins(env.AppEnv, blocked, "Blocked", models.ChatTypeSupergroup, blockedOwner)
	env.TG.AddBot(blocked, blockedOwner)
	waitLeave(t, env.AppEnv, blocked, 1)

	loginRefused(t, env, blockedOwner)
	for _, id := range []int64{groupOwnerID, groupAdminID} {
		c := browserFor(t, env.AppEnv, id)
		resp, body := getMe(t, env.AppEnv, c, "")
		wantStatus(t, "getMe", resp.StatusCode, body, http.StatusOK)
	}
}

func TestMS2RevokedAdminLosesAccess(t *testing.T) {
	const chat = int64(-1008006)
	setup := func(t *testing.T, botAdmin bool) (*groupsEnv, int64, *http.Client) {
		env := startGroupsApp(t, groupsAppOpts{})
		newGroupWithAdmins(env.AppEnv, chat, "Revoke", models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
		env.TG.AddBot(chat, groupOwnerID)
		id := waitRegistered(t, env.AppEnv, chat).ID
		if botAdmin {
			env.TG.SetBotAdmin(chat, true)
		}
		c := browserFor(t, env.AppEnv, groupAdminID)
		code, _, body := getGroup(t, env.AppEnv, c, id)
		wantStatus(t, "getGroup before revoke", code, body, http.StatusOK)
		return env, id, c
	}

	t.Run("通常立即生效", func(t *testing.T) {
		env, id, c := setup(t, true)
		env.TG.SetMemberStatus(chat, groupAdminID, models.ChatMemberTypeMember)
		eventually(t, "access lost", func() bool {
			code, _, _ := getGroup(t, env.AppEnv, c, id)
			return code == http.StatusNotFound
		})
		if findMyGroup(myGroups(t, env.AppEnv, c), id) != nil {
			t.Fatal("group still in 我的群")
		}
	})

	t.Run("通知丢失时最晚一个群管理名单刷新间隔", func(t *testing.T) {
		env, id, c := setup(t, false)
		env.TG.SetMemberStatusSilently(chat, groupAdminID, models.ChatMemberTypeMember)
		env.Clock.Advance(adminRefresh + time.Second)
		code, _, body := getGroup(t, env.AppEnv, c, id)
		wantStatus(t, "getGroup after refresh interval", code, body, http.StatusNotFound)
	})
}

// Regression: a probe skipped during backoff must not use up the 60s probe cooldown, or the leave
// retry would wait a minute instead of happening on the next message after the backoff.
func TestMS2LeaveRetryAfterBackoffWithDefaultProbeCooldown(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{Tune: func(o *groups.Options) { o.Backoff = time.Second }})
	r := rootAPI{env: env.AppEnv, c: browserFor(t, env.AppEnv, rootID)}
	r.setMode(t, store.AccessModeAllowlist)
	const chat = int64(-1008007)
	backedOff := func() bool {
		n, err := env.Valkey.Exists(context.Background(), kv.GroupBackoffKey(chat)).Result()
		return err == nil && n == 1
	}
	newGroupWithAdmins(env.AppEnv, chat, "Sticky", models.ChatTypeSupergroup, groupOwnerID)
	env.TG.FailNext("leaveChat", chat, 1, http.StatusInternalServerError, 0)
	env.TG.AddBot(chat, groupOwnerID)
	waitChatCalls(t, env.AppEnv, "leaveChat", chat, 1)
	eventually(t, "backoff after failed leave", backedOff)

	env.TG.PushGroupText(chat, groupOwnerID, "during backoff")
	stayQuiet(t, env.AppEnv, "leaveChat", chat, 1)
	eventually(t, "backoff to expire", func() bool { return !backedOff() })

	env.TG.PushGroupText(chat, groupOwnerID, "after backoff")
	waitChatCalls(t, env.AppEnv, "leaveChat", chat, 2)
	if n := len(chatCalls(env.AppEnv, "sendMessage", chat)); n != 1 {
		t.Fatalf("退群提示 sent %d times, want once", n)
	}
}

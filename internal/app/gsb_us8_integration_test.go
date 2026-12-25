//go:build integration

package app_test

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

const gsbDay = 24 * time.Hour

type gsbUS8Env struct {
	*ubE2E

	offset atomic.Int64
}

func gsbUS8Start(t *testing.T, tune func(*testutil.AppOptions)) *gsbUS8Env {
	t.Helper()
	e := &gsbUS8Env{}
	opts := testutil.AppOptions{
		TuneUserBots: func(o *userbots.Options) {
			o.Clock = func() time.Time { return time.Now().Add(time.Duration(e.offset.Load())) }
		},
	}
	if tune != nil {
		tune(&opts)
	}
	e.ubE2E = ubStart(t, opts)
	return e
}

func (e *gsbUS8Env) advance(d time.Duration) { e.offset.Add(int64(d)) }

func (e *gsbUS8Env) account(t *testing.T, tgID int64) {
	t.Helper()
	if _, err := store.UpsertUserByTelegramID(context.Background(), e.DB, store.Profile{TelegramID: tgID, DisplayName: "u"}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func (e *gsbUS8Env) allowlistMode(t *testing.T) {
	t.Helper()
	if r := e.call(t, e.root, http.MethodPut, "/api/root/access-mode", map[string]any{"mode": "allowlist"}); r.code/100 != 2 {
		t.Fatalf("setAccessMode: %d %s", r.code, r.body)
	}
}

func (e *gsbUS8Env) scope(t *testing.T, c *http.Client) string {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/me", nil)
	r.want(t, "getMe", http.StatusOK)
	var me struct {
		Scope string `json:"scope"`
	}
	mustJSON(t, r.body, &me)
	return me.Scope
}

func (e *gsbUS8Env) recycle(t *testing.T) {
	t.Helper()
	if err := e.UserBots.Recycle(context.Background()); err != nil {
		t.Fatalf("recycle: %v", err)
	}
}

func (e *gsbUS8Env) hasUser(t *testing.T, tgID int64) bool {
	t.Helper()
	var n int64
	if err := e.DB.Model(&store.User{}).Where("telegram_id = ?", tgID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func (e *gsbUS8Env) hasBot(t *testing.T, id int64) bool {
	t.Helper()
	_, err := store.GetUserBot(context.Background(), e.DB, id)
	return err == nil
}

func (e *gsbUS8Env) setTokenState(t *testing.T, id int64, state string) {
	t.Helper()
	if err := e.DB.Model(&store.UserBot{}).Where("bot_id = ?", id).UpdateColumn("token_state", state).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *gsbUS8Env) sentText(id int64, want string) bool {
	return slices.ContainsFunc(e.TG.Sent(id), func(m faketg.SentMessage) bool { return m.Text == want })
}

func TestGSBUS8LoginTiers(t *testing.T) {
	e := gsbUS8Start(t, nil)
	const (
		chat     = int64(-1008101)
		owner    = int64(8101)
		botOwner = int64(8102)
		nobody   = int64(8103)
	)
	gsbJoin(t, e.AppEnv, chat, owner)
	e.account(t, botOwner)
	e.register(t, botOwner, 8111)
	e.allowlistMode(t)

	full := browserFor(t, e.AppEnv, owner)
	if s := e.scope(t, full); s != "full" {
		t.Fatalf("group owner scope %q", s)
	}
	e.call(t, full, http.MethodGet, "/api/groups", nil).want(t, "listMyGroups", http.StatusOK)
	if s := e.scope(t, e.root); s != "full" {
		t.Fatalf("root scope %q", s)
	}

	bots := browserFor(t, e.AppEnv, botOwner)
	if s := e.scope(t, bots); s != "bots" {
		t.Fatalf("bot owner scope %q", s)
	}
	mine := e.call(t, bots, http.MethodGet, "/api/my/bots", nil)
	mine.want(t, "listMyBots", http.StatusOK)
	var list struct {
		CanRegister    bool    `json:"can_register"`
		CannotRegister *string `json:"cannot_register"`
	}
	mustJSON(t, mine.body, &list)
	if list.CanRegister || list.CannotRegister == nil || *list.CannotRegister != "bots_only" {
		t.Fatalf("bots only listMyBots: %s", mine.body)
	}
	e.call(t, bots, http.MethodGet, "/api/sessions", nil).want(t, "listSessions", http.StatusOK)
	e.call(t, bots, http.MethodGet, "/api/groups", nil).wantReason(t, "listMyGroups", http.StatusForbidden, "bots_only")

	newTok := e.newBot(8112, "")
	if r := e.forward(t, botOwner, newTok); r != ubText(botmsg.KindRegNotEligible, nil) {
		t.Fatalf("bots only registers a new bot: %q", r)
	}
	e.noBot(t, 8112)
	fresh := e.newBot(8111, "n")
	if r := e.forward(t, botOwner, fresh); r != ubText(botmsg.KindRegTokenReplaced, map[string]string{"username": ubName(8111)}) {
		t.Fatalf("bots only replaces its own token: %q", r)
	}

	(&elEnv{AppEnv: e.AppEnv}).loginNotEligible(t, e.NewBrowser(), nobody)

	e.call(t, bots, http.MethodDelete, "/api/my/bots/8111", nil).want(t, "deleteMyBot", http.StatusNoContent)
	r := e.call(t, bots, http.MethodGet, "/api/me", nil)
	r.wantReason(t, "getMe after the last bot", http.StatusUnauthorized, "not_eligible")
}

func TestGSBUS8LoginUnknownWithBot(t *testing.T) {
	var gclock atomic.Int64
	e := gsbUS8Start(t, func(o *testutil.AppOptions) {
		o.TuneGroups = func(g *groups.Options) {
			g.AdminRefresh = elRefresh
			g.Clock = func() time.Time { return time.Now().Add(time.Duration(gclock.Load())) }
		}
	})
	const chat, owner, botOwner = int64(-1008201), int64(8201), int64(8202)
	gsbJoin(t, e.AppEnv, chat, owner)
	e.account(t, botOwner)
	e.register(t, botOwner, 8211)
	e.allowlistMode(t)
	e.TG.FailNext("getChatAdministrators", chat, 1000, http.StatusInternalServerError, 0)
	gclock.Add(int64(3*elRefresh + time.Second))

	c := e.NewBrowser()
	lr := createLogin(t, e.AppEnv, c, nil)
	msg := openLink(t, e.AppEnv, botOwner, lr.token(t))
	sends := len(e.TG.Calls("sendMessage"))
	press(t, e.AppEnv, botOwner, msg.MessageID, buttonData(t, msg, lr.Digits))
	retry := nextCall(t, e.TG, "sendMessage", sends)
	if want := botmsg.Text(lang, botmsg.KindEligibilityUnknown, nil); retry.Params["text"] != want {
		t.Fatalf("text = %q, want %q", retry.Params["text"], want)
	}
	if status, _ := poll(t, e.AppEnv, c); status != "pending" {
		t.Fatalf("poll: %q", status)
	}
}

func TestGSBUS8Recycle(t *testing.T) {
	e := gsbUS8Start(t, nil)
	ctx := context.Background()
	const (
		deadChat  = int64(-1008301)
		usedChat  = int64(-1008302)
		leftChat  = int64(-1008303)
		owner     = int64(8301)
		deadReg   = int64(8302)
		idleReg   = int64(8303)
		usedReg   = int64(8304)
		gone      = int64(8305)
		deadBot   = int64(8311)
		idleBot   = int64(8312)
		usedBot   = int64(8313)
		rootBot   = int64(8314)
		goneBot   = int64(8315)
		recycleIn = 30 * gsbDay
	)
	dead := gsbJoin(t, e.AppEnv, deadChat, owner)
	used := gsbJoin(t, e.AppEnv, usedChat, owner)
	left := gsbJoin(t, e.AppEnv, leftChat, owner, gone)
	for _, id := range []int64{deadReg, idleReg, usedReg, gone} {
		e.account(t, id)
	}
	e.register(t, deadReg, deadBot)
	e.register(t, idleReg, idleBot)
	usedTok := e.register(t, usedReg, usedBot)
	e.register(t, rootID, rootBot)
	e.register(t, gone, goneBot)
	e.bind(t, dead.ID, deadBot)
	e.bind(t, used.ID, usedBot)
	e.setTokenState(t, deadBot, store.UserBotTokenInvalid)
	e.join(usedTok, usedChat, owner)
	eventually(t, "used bot seen in its group", func() bool {
		c, err := store.GetUserBotChat(ctx, e.DB, usedBot, usedChat)
		return err == nil && c.Status == store.BotStatusPresent
	})
	e.TG.KickBot(leftChat, owner)
	eventually(t, "main bot left", func() bool { return dbGroup(t, e.AppEnv, leftChat).BotStatus == store.BotStatusLeft })
	goneClient := e.NewBrowser()
	login(t, e.AppEnv, goneClient, gone)

	e.recycle(t)
	if g := e.group(t, dead.ID); g.ServiceBotKind != store.ServiceBotKindUser || g.ServiceBotDownSince == nil {
		t.Fatalf("dead binding start not recorded: %+v", g)
	}
	if g := e.group(t, used.ID); g.ServiceBotDownSince != nil {
		t.Fatalf("healthy binding marked down: %+v", g)
	}

	e.advance(recycleIn + time.Hour)
	e.setTokenState(t, usedBot, store.UserBotTokenInvalid)
	future := time.Now().Add(recycleIn)
	for _, id := range []int64{idleReg, deadReg} {
		if err := e.DB.Model(&store.User{}).Where("telegram_id = ?", id).UpdateColumn("last_used_at", future).Error; err != nil {
			t.Fatal(err)
		}
	}
	e.recycle(t)

	g := e.group(t, dead.ID)
	if g.ServiceBotKind != store.ServiceBotKindNone || g.UnboundReason == nil || *g.UnboundReason != userbots.ReasonDeadBinding {
		t.Fatalf("dead binding kept: %+v", g)
	}
	args := map[string]string{"username": ubName(deadBot), "group": dead.Title, "reason": ubText(botmsg.KindUnboundDeadBinding, nil)}
	eventually(t, "dead binding notices", func() bool {
		return e.sentText(deadReg, ubText(botmsg.KindUserBotUnboundRegistrant, args)) && e.sentText(owner, ubText(botmsg.KindUserBotUnboundOwner, args))
	})
	if !e.hasBot(t, deadBot) {
		t.Fatal("dead binding's bot deleted the same day it was unbound")
	}

	if e.hasBot(t, idleBot) {
		t.Fatal("idle bot kept")
	}
	if !e.hasUser(t, idleReg) {
		t.Fatal("idle bot took its registrant's account")
	}
	eventually(t, "recycled notice", func() bool {
		return e.sentText(idleReg, ubText(botmsg.KindUserBotRecycled, map[string]string{"username": ubName(idleBot)}))
	})

	if !e.hasBot(t, usedBot) || !e.hasUser(t, usedReg) {
		t.Fatal("bot in use, or its registrant, recycled")
	}
	if g := e.group(t, used.ID); g.ServiceBotKind != store.ServiceBotKindUser || g.ServiceBotDownSince == nil {
		t.Fatalf("paused binding: %+v", g)
	}
	if !e.hasBot(t, rootBot) || !e.hasUser(t, rootID) {
		t.Fatal("root's bot or account recycled")
	}

	if e.hasUser(t, gone) || e.hasBot(t, goneBot) {
		t.Fatal("unused account kept")
	}
	if r := e.call(t, goneClient, http.MethodGet, "/api/me", nil); r.code != http.StatusUnauthorized {
		t.Fatalf("recycled account's session: %d", r.code)
	}

	e.TG.AddBot(leftChat, owner)
	eventually(t, "main bot back", func() bool {
		g := dbGroup(t, e.AppEnv, leftChat)
		if g.BotStatus != store.BotStatusPresent {
			return false
		}
		_, err := store.GetGroupAdmin(ctx, e.DB, g.ID, gone)
		return err == nil
	})
	again := browserFor(t, e.AppEnv, gone)
	if !e.hasUser(t, gone) {
		t.Fatal("no new account after logging in again")
	}
	e.call(t, again, http.MethodGet, "/api/groups/"+gcIDs(left.ID), nil).want(t, "getGroup", http.StatusOK)
}

func TestGSBUS8RecycleOff(t *testing.T) {
	e := gsbUS8Start(t, nil)
	const reg, id = int64(8401), int64(8411)
	e.account(t, reg)
	e.register(t, reg, id)
	s := userbots.DefaultSettings()
	s.RegisterPerMinute, s.RecycleDays = 60, 0
	e.setSettings(t, s).want(t, "setBotSettings", http.StatusOK)
	e.advance(400 * gsbDay)
	e.recycle(t)
	if !e.hasBot(t, id) || !e.hasUser(t, reg) {
		t.Fatal("recycle off deleted something")
	}
}

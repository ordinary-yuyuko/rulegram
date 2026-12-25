package userbots_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

const day = 24 * time.Hour

func (e *env) recycle(t *testing.T) {
	t.Helper()
	if err := e.svc.Recycle(context.Background()); err != nil {
		t.Fatalf("recycle: %v", err)
	}
}

func (e *env) setRecycleDays(t *testing.T, n int) {
	t.Helper()
	s := userbots.DefaultSettings()
	s.RecycleDays = n
	if err := e.svc.SetSettings(context.Background(), rootID, s); err != nil {
		t.Fatal(err)
	}
}

func (e *env) hasBot(t *testing.T, id int64) bool {
	t.Helper()
	_, err := store.GetUserBot(context.Background(), e.db, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

func (e *env) hasUser(t *testing.T, tgID int64) bool {
	t.Helper()
	var n int64
	if err := e.db.Model(&store.User{}).Where("telegram_id = ?", tgID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func (e *env) setLastUsed(t *testing.T, tgID int64, at time.Time) {
	t.Helper()
	if err := e.db.Model(&store.User{}).Where("telegram_id = ?", tgID).UpdateColumn("last_used_at", at).Error; err != nil {
		t.Fatal(err)
	}
}

func TestRecycleDeadBinding(t *testing.T) {
	e := newEnv(t)
	dead := e.userBotGroup(t, -200)
	e.bind(t, dead.ID, ubBot)
	if err := e.db.Model(&store.UserBot{}).Where("bot_id = ?", ubBot).UpdateColumn("token_state", store.UserBotTokenInvalid).Error; err != nil {
		t.Fatal(err)
	}

	e.recycle(t)
	g := e.row(t, dead.ID)
	if g.ServiceBotKind != store.ServiceBotKindUser || g.ServiceBotDownSince == nil || !g.ServiceBotDownSince.Equal(tNow) {
		t.Fatalf("first check: %+v", g)
	}
	e.now = tNow.Add(10 * day)
	e.recycle(t)
	if g := e.row(t, dead.ID); g.ServiceBotDownSince == nil || !g.ServiceBotDownSince.Equal(tNow) || g.ServiceBotKind != store.ServiceBotKindUser {
		t.Fatalf("later check moved the start: %+v", g)
	}

	e.now = tNow.Add(30*day + time.Minute)
	told := len(e.main.sentTo(ubOwner))
	e.recycle(t)
	g = e.row(t, dead.ID)
	if g.ServiceBotKind != store.ServiceBotKindNone || g.UnboundReason == nil || *g.UnboundReason != userbots.ReasonDeadBinding || g.ServiceBotDownSince != nil {
		t.Fatalf("not unbound: %+v", g)
	}
	if b := e.bot(t, ubBot); b.IdleSince == nil || !b.IdleSince.Equal(e.now) {
		t.Fatalf("idle_since after unbind: %+v", b.IdleSince)
	}
	if len(e.main.sentTo(ubOwner)) == told {
		t.Fatal("registrant not told")
	}
	if !e.hasBot(t, ubBot) {
		t.Fatal("dead binding removal deleted the bot")
	}
}

func TestRecycleDownSinceCleared(t *testing.T) {
	e := newEnv(t)
	g := e.userBotGroup(t, -200)
	e.bind(t, g.ID, ubBot)
	if err := e.db.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumn("service_bot_down_since", tNow.Add(-40*day)).Error; err != nil {
		t.Fatal(err)
	}
	e.recycle(t)
	if r := e.row(t, g.ID); r.ServiceBotKind != store.ServiceBotKindUser || r.ServiceBotDownSince != nil {
		t.Fatalf("serving group: %+v", r)
	}
}

func TestRecycleIdleBots(t *testing.T) {
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, rootID)
	e.registerBot(t, 42, 7001)
	e.registerBot(t, 42, 7002)
	e.registerBot(t, rootID, 7003)
	g := e.seedAdmins(t, -300, owner(42))
	e.bind(t, g.ID, 7002)
	if err := e.db.Model(&store.UserBot{}).Where("bot_id = ?", 7002).UpdateColumn("token_state", store.UserBotTokenInvalid).Error; err != nil {
		t.Fatal(err)
	}

	e.now = tNow.Add(29 * day)
	e.recycle(t)
	if !e.hasBot(t, 7001) {
		t.Fatal("deleted before N days")
	}

	e.now = tNow.Add(30*day + time.Minute)
	e.setLastUsed(t, 42, e.now)
	e.recycle(t)
	if e.hasBot(t, 7001) {
		t.Fatal("idle bot kept")
	}
	if !e.hasBot(t, 7002) || !e.hasBot(t, 7003) {
		t.Fatal("bot in use or root's bot deleted")
	}
	if !e.hasUser(t, 42) {
		t.Fatal("idle bot took the account with it")
	}
	want := botmsg.Text("en", botmsg.KindUserBotRecycled, map[string]string{"username": "b7001_bot"})
	found := false
	for _, m := range e.main.sentTo(42) {
		found = found || m == want
	}
	if !found {
		t.Fatalf("registrant not told: %q", e.main.sentTo(42))
	}
}

func TestRecycleAccounts(t *testing.T) {
	e := newEnv(t)
	for _, id := range []int64{rootID, 41, 42, 43, 44, 45} {
		e.user(t, id)
	}
	e.registerBot(t, 41, 7001)
	e.registerBot(t, 44, 7004)
	gone := e.seedAdmins(t, -400, owner(45))
	if err := e.db.Model(gone).UpdateColumn("bot_status", store.BotStatusLeft).Error; err != nil {
		t.Fatal(err)
	}
	e.seedAdmins(t, -401, admin(43))
	used := e.seedAdmins(t, -402, owner(46))
	e.bind(t, used.ID, 7004)

	var u41 store.User
	if err := e.db.Where("telegram_id = ?", 41).Take(&u41).Error; err != nil {
		t.Fatal(err)
	}
	auth := e.issueSession(t, u41.ID)

	old := tNow.Add(-31 * day)
	for _, id := range []int64{rootID, 41, 42, 43, 44, 45} {
		e.setLastUsed(t, id, old)
	}
	e.setLastUsed(t, 42, tNow.Add(-29*day))
	e.recycle(t)

	for id, want := range map[int64]bool{rootID: true, 41: false, 42: true, 43: true, 44: true, 45: false} {
		if got := e.hasUser(t, id); got != want {
			t.Errorf("user %d kept=%v, want %v", id, got, want)
		}
	}
	if e.hasBot(t, 7001) {
		t.Error("recycled account's bot kept")
	}
	if !e.hasBot(t, 7004) {
		t.Error("bot in use deleted")
	}
	var n int64
	if err := e.db.Model(&store.Session{}).Where("id = ?", auth).Count(&n).Error; err != nil || n != 0 {
		t.Errorf("session left: %d %v", n, err)
	}
}

func (e *env) issueSession(t *testing.T, userID int64) string {
	t.Helper()
	s := store.Session{ID: "s" + itoa(userID), TokenHash: []byte(fmt.Sprintf("%032d", userID)), UserID: userID,
		CreatedAt: tNow, LastUsedAt: tNow, ExpiresAt: tNow.Add(day)}
	if err := store.CreateSession(context.Background(), e.db, &s); err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func TestRecycleLeftChats(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, rootID)
	e.registerBot(t, 42, 7001)
	e.registerBot(t, rootID, 7003)
	left := tNow.Add(-31 * day)
	recent := tNow.Add(-29 * day)
	for _, c := range []store.UserBotChat{
		{BotID: 7001, ChatID: -1, Status: store.BotStatusLeft, Title: "a", Type: "supergroup", SeenAt: left, LeftAt: &left},
		{BotID: 7001, ChatID: -2, Status: store.BotStatusLeft, Title: "b", Type: "supergroup", SeenAt: recent, LeftAt: &recent},
		{BotID: 7001, ChatID: -3, Status: store.BotStatusPresent, Title: "c", Type: "supergroup", SeenAt: left},
		{BotID: 7003, ChatID: -1, Status: store.BotStatusLeft, Title: "a", Type: "supergroup", SeenAt: left, LeftAt: &left},
	} {
		if err := store.UpsertUserBotChat(ctx, e.db, c); err != nil {
			t.Fatal(err)
		}
	}
	e.recycle(t)
	for k, want := range map[[2]int64]bool{{7001, -1}: false, {7001, -2}: true, {7001, -3}: true, {7003, -1}: true} {
		_, err := store.GetUserBotChat(ctx, e.db, k[0], k[1])
		if (err == nil) != want {
			t.Errorf("chat %v kept=%v, want %v", k, err == nil, want)
		}
	}
}

func TestRecycleOff(t *testing.T) {
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, 43)
	e.registerBot(t, 42, 7001)
	e.setRecycleDays(t, 0)
	e.setLastUsed(t, 43, tNow.Add(-400*day))
	e.now = tNow.Add(400 * day)
	e.recycle(t)
	if !e.hasBot(t, 7001) || !e.hasUser(t, 43) {
		t.Fatal("recycle days 0 deleted something")
	}
}

func TestRecycleJobOncePerDay(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	job := e.svc.Job()
	if job.Every != time.Hour {
		t.Fatalf("every %v", job.Every)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !e.mr.Exists("mdm:bots:recycle:2026-12-23") {
		t.Fatalf("no day marker: %v", e.mr.Keys())
	}
	if ttl := e.mr.TTL("mdm:bots:recycle:2026-12-23"); ttl != 48*time.Hour {
		t.Fatalf("marker ttl %v", ttl)
	}

	e.now = tNow.Add(30*day + time.Minute)
	if _, err := e.kv.SetNX(ctx, "mdm:bots:recycle:"+e.now.Format("2006-01-02"), 48*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !e.hasBot(t, 7001) {
		t.Fatal("ran although another process took today")
	}
	e.now = e.now.Add(day)
	if err := job.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if e.hasBot(t, 7001) {
		t.Fatal("next day did not run")
	}
}

//go:build integration

package app_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

func (e *ubE2E) setSettings(t *testing.T, s userbots.Settings) gcResp {
	t.Helper()
	return e.call(t, e.root, http.MethodPut, "/api/root/bot-settings", map[string]any{
		"register_per_minute": s.RegisterPerMinute, "register_per_day": s.RegisterPerDay, "total_limit": s.TotalLimit,
		"per_user_limit": s.PerUserLimit, "recycle_days": s.RecycleDays,
	})
}

func (e *ubE2E) setRegistrant(t *testing.T, tgID int64, banned bool, limit *int) gcResp {
	t.Helper()
	return e.call(t, e.root, http.MethodPut, "/api/root/bot-registrants/"+strconv.FormatInt(tgID, 10), map[string]any{"banned": banned, "bot_limit": limit})
}

func TestGSBUS7RateLimit(t *testing.T) {
	def := userbots.DefaultSettings()
	e := ubStart(t, testutil.AppOptions{UserBotSettings: &def})
	const user = int64(3201)
	browserFor(t, e.AppEnv, user)
	tok := e.newBot(8201, "")
	notFather := models.MessageOrigin{Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{
		Type: models.MessageOriginTypeUser, SenderUser: models.User{ID: 555, FirstName: "M", Username: "mallory"}}}
	for i := range 2 {
		n := len(e.TG.Sent(user))
		e.TG.PushForward(user, notFather, faketg.BotFatherTokenText(tok))
		if r := e.replyAfter(t, user, n); r != ubText(botmsg.KindRegNotBotFather, nil) {
			t.Fatalf("attempt %d: %q", i+1, r)
		}
	}
	if r := e.forward(t, user, tok); r != ubText(botmsg.KindRegRateLimited, nil) {
		t.Fatalf("third attempt: %q", r)
	}
	if c := e.TG.CallsFor(tok, "getMe"); len(c) != 0 {
		t.Fatalf("rate limited attempt called getMe %d times", len(c))
	}
	e.noBot(t, 8201)

	s := def
	s.RegisterPerMinute = 0
	e.setSettings(t, s).wantField(t, "setBotSettings out of range", "body.register_per_minute", "out_of_range")
	s.RegisterPerMinute, s.RecycleDays = 60, 0
	e.setSettings(t, s).want(t, "setBotSettings", http.StatusOK)
	if r := e.forward(t, user, tok); r != ubText(botmsg.KindRegRegistered, map[string]string{"username": ubName(8201)}) {
		t.Fatalf("after raising the rate: %q", r)
	}
}

func TestGSBUS7Limits(t *testing.T) {
	s := userbots.DefaultSettings()
	s.RegisterPerMinute, s.RegisterPerDay, s.PerUserLimit, s.TotalLimit = 60, 3, 2, 4
	e := ubStart(t, testutil.AppOptions{UserBotSettings: &s})
	const a, b = int64(3301), int64(3302)
	browserFor(t, e.AppEnv, a)
	browserFor(t, e.AppEnv, b)

	e.register(t, a, 8301)
	e.register(t, a, 8302)
	third := e.newBot(8303, "")
	if r := e.forward(t, a, third); r != ubText(botmsg.KindRegPerUserLimit, map[string]string{"limit": "2"}) {
		t.Fatalf("per-user limit: %q", r)
	}
	e.noBot(t, 8303)
	limit := 5
	e.setRegistrant(t, a, false, &limit).want(t, "raise limit", http.StatusOK)
	e.register(t, a, 8303)
	fourth := e.newBot(8304, "")
	if r := e.forward(t, a, fourth); r != ubText(botmsg.KindRegDailyLimit, map[string]string{"limit": "3"}) {
		t.Fatalf("daily limit not applied: %q", r)
	}
	e.noBot(t, 8304)

	e.register(t, b, 8311)
	other := e.newBot(8312, "")
	if r := e.forward(t, b, other); r != ubText(botmsg.KindRegTotalLimit, map[string]string{"limit": "4"}) {
		t.Fatalf("total limit not applied: %q", r)
	}
	e.noBot(t, 8312)
	if c := e.TG.CallsFor(other, "getUpdates"); len(c) != 0 || len(e.TG.CallsFor(fourth, "getUpdates")) != 0 {
		t.Fatal("a rejected bot polled")
	}

	browserFor(t, e.AppEnv, rootID)
	for _, id := range []int64{8321, 8322, 8323, 8324} {
		e.register(t, rootID, id)
	}
}

func TestGSBUS7Transfer(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const a, b, chat = int64(3401), int64(3402), int64(-1003401)
	_, g, old := e.servedBy(t, a, chat, 8401)
	browserFor(t, e.AppEnv, b)

	tok := e.newBot(8401, "b")
	if r := e.forward(t, b, tok); r != ubText(botmsg.KindRegOwnedByOther, nil) {
		t.Fatalf("old token valid: %q", r)
	}
	e.TG.FailToken(old, "getMe", 1, http.StatusInternalServerError)
	if r := e.forward(t, b, tok); r != ubText(botmsg.KindRegTryLater, nil) {
		t.Fatalf("old token unverifiable: %q", r)
	}
	if e.bot(t, 8401).OwnerTgID != a {
		t.Fatal("transferred too early")
	}
	e.TG.RevokeBot(old)
	if r := e.forward(t, b, tok); r != ubText(botmsg.KindRegTransferred, map[string]string{"username": ubName(8401)}) {
		t.Fatalf("old token revoked: %q", r)
	}
	if e.bot(t, 8401).OwnerTgID != b {
		t.Fatal("not transferred")
	}
	if row := e.group(t, g.ID); row.ServiceBotKind == store.ServiceBotKindUser {
		t.Fatalf("binding kept across transfer: %+v", row)
	}
	if gs, _ := store.ListUserBotGrantsByBot(context.Background(), e.DB, 8401); len(gs) != 0 {
		t.Fatalf("grants kept across transfer: %+v", gs)
	}
}

func TestGSBUS7DisableAndBan(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const a, chat = int64(3501), int64(-1003501)
	regc, g, tok := e.servedBy(t, a, chat, 8501)
	dms := len(e.TG.Sent(a))

	e.call(t, e.root, http.MethodPut, "/api/root/bots/8501/disabled", map[string]any{"disabled": true}).want(t, "disable", http.StatusOK)
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindNone || gsbStr(row.UnboundReason) != "disabled" {
		t.Fatalf("disable kept the binding: %+v", row)
	}
	eventually(t, "polling stopped", func() bool { return e.TG.ActivePolls(tok) == 0 })
	e.replyAfter(t, a, dms)
	e.call(t, regc, http.MethodDelete, "/api/my/bots/8501", nil).want(t, "deleteMyBot", http.StatusNoContent)
	again := e.newBot(8501, "again")
	e.forward(t, a, again)
	gsbSettle(t, e.AppEnv)
	if c := e.TG.CallsFor(again, "getUpdates"); len(c) != 0 {
		t.Fatal("disabled bot polls after re-registering")
	}
	if st := e.myBot(t, regc, 8501).State; st != "disabled" {
		t.Fatalf("state %q", st)
	}
	e.call(t, e.root, http.MethodPut, "/api/root/bots/8501/disabled", map[string]any{"disabled": false}).want(t, "undisable", http.StatusOK)
	e.TG.WaitForToken(again, "getUpdates", 1, waitTimeout)
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindNone {
		t.Fatal("undisable restored the binding")
	}

	e.bind(t, g.ID, 8501)
	e.setRegistrant(t, a, true, nil).want(t, "ban", http.StatusOK)
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindNone || gsbStr(row.UnboundReason) != "registrant_banned" {
		t.Fatalf("ban kept the binding: %+v", row)
	}
	eventually(t, "banned bot stopped", func() bool { return e.TG.ActivePolls(again) == 0 })
	if r := e.forward(t, a, e.newBot(8502, "")); r != ubText(botmsg.KindRegBanned, nil) {
		t.Fatalf("banned forward: %q", r)
	}
	if err := e.DB.Where("telegram_id = ?", a).Delete(&store.User{}).Error; err != nil {
		t.Fatal(err)
	}
	browserFor(t, e.AppEnv, a)
	if r := e.forward(t, a, e.newBot(8503, "")); r != ubText(botmsg.KindRegBanned, nil) {
		t.Fatalf("banned after the account came back: %q", r)
	}
}

//go:build integration

package app_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func TestGSBUS2ChatWithoutMainBot(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const owner, chat = int64(2401), int64(-1002401)
	owc := browserFor(t, e.AppEnv, owner)
	tok := e.register(t, owner, 7401)

	e.TG.NewGroup(chat, "no main bot", models.ChatTypeSupergroup)
	e.TG.AddMemberSilently(chat, owner, models.ChatMemberTypeOwner)
	e.join(tok, chat, owner)
	eventually(t, "user_bot_chats row", func() bool {
		c, err := store.GetUserBotChat(context.Background(), e.DB, 7401, chat)
		return err == nil && c.Status == store.BotStatusPresent
	})
	e.TG.PushGroupText(chat, owner, "hello")
	gsbSettle(t, e.AppEnv)

	if dbGroup(t, e.AppEnv, chat) != nil {
		t.Fatal("group registered without the main bot")
	}
	var n int64
	if err := e.DB.Model(&store.AdmissionRequest{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("admission requests %d %v", n, err)
	}
	if c := e.TG.CallsFor(tok, "leaveChat"); len(c) != 0 {
		t.Fatalf("user bot left: %+v", c)
	}
	var found bool
	for _, c := range e.myBot(t, owc, 7401).Chats {
		if c.ChatID == chat {
			found = true
			if c.GroupID != nil || gsbStr(c.Unavailable) != "main_bot_absent" {
				t.Fatalf("chat item %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("chat missing from the detail page")
	}
	if r := e.setGrant(t, owc, 7401, 999999, true); r.code != 404 && r.code != 409 {
		t.Fatalf("grant for an unregistered group: %d", r.code)
	}
}

func TestGSBUS2ChannelIgnored(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const owner, ch = int64(2501), int64(-1002501)
	browserFor(t, e.AppEnv, owner)
	tok := e.register(t, owner, 7501)

	e.TG.NewGroup(ch, "a channel", models.ChatTypeChannel)
	e.TG.AddMemberSilently(ch, owner, models.ChatMemberTypeOwner)
	e.join(tok, ch, owner)
	e.TG.WaitForToken(tok, "getUpdates", len(e.TG.CallsFor(tok, "getUpdates"))+1, waitTimeout)
	gsbSettle(t, e.AppEnv)

	if c := e.TG.CallsFor(tok, "leaveChat"); len(c) != 0 {
		t.Fatalf("user bot left the channel: %+v", c)
	}
	if _, err := store.GetUserBotChat(context.Background(), e.DB, 7501, ch); err == nil {
		t.Fatal("channel recorded as a chat")
	}
	if dbGroup(t, e.AppEnv, ch) != nil {
		t.Fatal("channel registered as a group")
	}
}

func gsbCandidate(v gsbServiceBotJSON, botID int64) (selectable bool, why string, found bool) {
	for _, c := range v.Candidates {
		if c.BotID != nil && *c.BotID == botID {
			return c.Selectable, gsbStr(c.Why), true
		}
	}
	return false, "", false
}

func TestGSBUS2BorrowOnlyWithGrant(t *testing.T) {
	const chat, reg, x = int64(-1003701), int64(3701), int64(7701)
	e, ub := gsbPipeline(t, chat, nil)
	regc := browserFor(t, e.AppEnv, reg)
	tok := ub.register(t, reg, x)
	gsbJoinBot(t, e, ub, tok, x, chat, e.gid, groupOwnerID)
	if gr := ub.grant(t, x, e.gid); gr.Allowed {
		t.Fatal("grant on for a group the registrant does not manage")
	}

	v := gsbServiceBot(t, e, e.owner, e.gid)
	if sel, why, ok := gsbCandidate(v, x); !ok || sel || why != "not_allowed" {
		t.Fatalf("candidate %v %q %v in %+v", sel, why, ok, v.Candidates)
	}
	gsbSelectUser(t, e, e.owner, e.gid, x).wantReason(t, "select a bot not lent", http.StatusConflict, "not_allowed")
	if row := ub.group(t, e.gid); row.ServiceBotKind == store.ServiceBotKindUser {
		t.Fatalf("refused select bound the bot: %+v", row)
	}

	e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	gsbClear(t, e, e.owner, e.gid).want(t, "clearGroupServiceBot", http.StatusOK)
	e.push(models.Message{ID: 37001, Text: "hello"})
	e.TG.WaitForToken(tok, "getUpdates", len(e.TG.CallsFor(tok, "getUpdates"))+1, waitTimeout)
	e.WaitIdle(t)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 0 {
		t.Fatalf("records %d in a group X may not serve", len(rs))
	}
	if g := gsbGroup(t, e, e.owner, e.gid); g.Serving {
		t.Fatal("group serving without a service bot")
	}

	ub.setGrant(t, regc, x, e.gid, true).want(t, "setMyBotGrant", http.StatusNoContent)
	v = gsbServiceBot(t, e, e.owner, e.gid)
	if sel, why, _ := gsbCandidate(v, x); !sel || why != "" {
		t.Fatalf("after lending: %v %q", sel, why)
	}
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "select a lent bot", http.StatusOK)
	ub.waitServing(t, e.owner, e.gid, true, "")
	e.push(models.Message{ID: 37002, Text: "served"})
	rs := e.WaitRecords(t, e.gid, 1, plWait)
	if rs[0].BotID == nil || *rs[0].BotID != x {
		t.Fatalf("record bot %v", rs[0].BotID)
	}
}

func TestGSBUS2LiveCheckOnSelect(t *testing.T) {
	const chat, x = int64(-1003702), int64(7711)
	e, ub := gsbPipeline(t, chat, nil)
	tok := ub.register(t, groupOwnerID, x)
	gsbJoinBot(t, e, ub, tok, x, chat, e.gid, groupOwnerID)

	e.TG.SetBotStatusFor(tok, chat, groupOwnerID, models.ChatMemberTypeLeft, false)
	gsbSelectUser(t, e, e.owner, e.gid, x).wantReason(t, "select a bot that left", http.StatusConflict, "bot_absent")
	if c, err := store.GetUserBotChat(context.Background(), e.DB, x, chat); err != nil || c.Status != store.BotStatusLeft {
		t.Fatalf("chat row after the live check %+v %v", c, err)
	}

	e.TG.SetBotStatusFor(tok, chat, groupOwnerID, models.ChatMemberTypeAdministrator, false)
	e.TG.FailNext("getChatMember", chat, 1, http.StatusBadGateway, 0)
	gsbSelectUser(t, e, e.owner, e.gid, x).wantReason(t, "select while Telegram fails", http.StatusServiceUnavailable, "bot_check_failed")
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "select after it came back", http.StatusOK)
	if c, err := store.GetUserBotChat(context.Background(), e.DB, x, chat); err != nil || c.Status != store.BotStatusPresent || !c.IsAdmin {
		t.Fatalf("chat row after select %+v %v", c, err)
	}
}

func TestGSBUS2CandidatesMatchJudgement(t *testing.T) {
	const chat, x, y, reg = int64(-1003703), int64(7721), int64(7722), int64(3703)
	e, ub := gsbPipeline(t, chat, nil)
	browserFor(t, e.AppEnv, reg)
	xTok := ub.register(t, groupOwnerID, x)
	yTok := ub.register(t, reg, y)
	gsbJoinBot(t, e, ub, xTok, x, chat, e.gid, groupOwnerID)
	gsbJoinBot(t, e, ub, yTok, y, chat, e.gid, groupOwnerID)
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "select X", http.StatusOK)

	check := func(what string, wantX string) {
		t.Helper()
		v := gsbServiceBot(t, e, e.owner, e.gid)
		if sel, why, ok := gsbCandidate(v, x); !ok || sel != (wantX == "") || why != wantX {
			t.Fatalf("%s: X candidate %v %q %v", what, sel, why, ok)
		}
		if sel, why, ok := gsbCandidate(v, y); !ok || sel || why != "not_allowed" {
			t.Fatalf("%s: Y candidate %v %q %v", what, sel, why, ok)
		}
		if gsbStr(v.NotServingReason) != wantX || v.Serving != (wantX == "") {
			t.Fatalf("%s: serving %v %q", what, v.Serving, gsbStr(v.NotServingReason))
		}
	}
	check("served by X", "")
	e.call(t, e.root, http.MethodPut, "/api/root/bots/"+strconv.FormatInt(y, 10)+"/disabled", map[string]any{"disabled": true}).want(t, "disable Y", http.StatusOK)
	if sel, why, _ := gsbCandidate(gsbServiceBot(t, e, e.owner, e.gid), y); sel || why != "bot_disabled" {
		t.Fatalf("disabled Y %v %q", sel, why)
	}
	e.call(t, e.root, http.MethodPut, "/api/root/bots/"+strconv.FormatInt(y, 10)+"/disabled", map[string]any{"disabled": false}).want(t, "enable Y", http.StatusOK)
	e.TG.FailToken(xTok, "getUpdates", 1, http.StatusUnauthorized)
	e.TG.PushPrivateTo(xTok, 3999, "", "wake")
	eventually(t, "X token invalid", func() bool { return ub.bot(t, x).TokenState == store.UserBotTokenInvalid })
	check("X token invalid", "token_invalid")
}

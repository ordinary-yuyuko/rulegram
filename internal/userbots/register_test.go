package userbots_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/authz"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/faketg"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
	"github.com/madousho-ai/rulegram/internal/userbots"
)

func TestFindToken(t *testing.T) {
	tok := "7001:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw"
	revoked := "Your token was replaced with a new one. You can use this token to access HTTP API:\n" + tok +
		"\n\nFor a description of the Bot API, see this page: https://core.telegram.org/bots/api"
	for name, text := range map[string]string{"new bot": newBotText(tok), "new token": revoked} {
		got, ok := userbots.FindToken(text)
		if !ok || got != tok {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
	for name, text := range map[string]string{
		"none":       "Use this token to access the HTTP API: (none)",
		"short":      "7001:abc",
		"two":        newBotText(tok) + "\n" + "7002:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw",
		"same twice": tok + " " + tok,
	} {
		if got, ok := userbots.FindToken(text); ok {
			t.Errorf("%s accepted: %q", name, got)
		}
	}
}

func TestRegisterFlow(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	tok := botToken(7001)
	e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: 7001, Username: "guard_bot", FirstName: "Guard"})

	r := e.svc.Register(ctx, e.fatherForward(42, newBotText(tok)))
	if r.Code != userbots.ReplyRegistered || r.Args["username"] != "guard_bot" {
		t.Fatalf("register: %+v", r)
	}
	b := e.bot(t, 7001)
	if b.OwnerTgID != 42 || b.Username != "guard_bot" || b.Name != "Guard" || b.TokenState != store.UserBotTokenOK ||
		b.TokenRev != 1 || b.IdleSince == nil || !b.RegisteredAt.Equal(tNow) || !b.ReadsAllMessages {
		t.Fatalf("row: %+v", b)
	}
	if string(b.TokenCiphertext) == tok || len(b.TokenCiphertext) == 0 {
		t.Fatal("token stored in clear")
	}
	reg, err := store.GetBotRegistrant(ctx, e.db, 42)
	if err != nil || reg.RegCount != 1 || reg.RegDay != "2026-12-23" {
		t.Fatalf("registrant: %+v %v", reg, err)
	}

	e.mr.FastForward(61e9)
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(tok))); r.Code != userbots.ReplyAlreadyRegistered {
		t.Fatalf("same token: %+v", r)
	}
	if b := e.bot(t, 7001); b.TokenRev != 1 {
		t.Fatalf("same token moved rev to %d", b.TokenRev)
	}
	if reg, _ := store.GetBotRegistrant(ctx, e.db, 42); reg.RegCount != 1 {
		t.Fatalf("same token counted: %d", reg.RegCount)
	}
}

func TestRegisterRejections(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, 43)
	tok := botToken(7001)
	e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: 7001, Username: "guard_bot", FirstName: "Guard"})
	revoked := botToken(7002)
	e.tg.RegisterBot(faketg.BotSpec{Token: revoked, ID: 7002, Username: "gone_bot", FirstName: "Gone"})
	e.tg.RevokeBot(revoked)
	if _, err := store.SetRegistrantBanned(ctx, e.db, 43, true, rootID, tNow); err != nil {
		t.Fatal(err)
	}

	hidden := userbots.Forward{FromID: 42, OriginKind: userbots.OriginHidden, Text: newBotText(tok)}
	notFather := e.fatherForward(42, newBotText(tok))
	notFather.OriginID = 5
	typed := userbots.Forward{FromID: 42, Text: newBotText(tok)}
	cases := []struct {
		name string
		f    userbots.Forward
		want string
	}{
		{"no account", e.fatherForward(44, newBotText(tok)), userbots.ReplyNoAccount},
		{"banned", e.fatherForward(43, newBotText(tok)), userbots.ReplyBanned},
		{"hidden", hidden, userbots.ReplyHiddenOrigin},
		{"not botfather", notFather, userbots.ReplyNotBotFather},
		{"typed", typed, userbots.ReplyNotBotFather},
		{"no token", e.fatherForward(42, "hello"), userbots.ReplyNoToken},
		{"main bot", e.fatherForward(42, newBotText(faketg.Token+"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx")), userbots.ReplyMainBot},
		{"invalid", e.fatherForward(42, newBotText(revoked)), userbots.ReplyTokenInvalid},
	}
	for _, c := range cases {
		e.mr.FlushAll()
		if r := e.svc.Register(ctx, c.f); r.Code != c.want {
			t.Errorf("%s: %+v, want %s", c.name, r, c.want)
		}
	}
	if n, _ := store.CountUserBots(ctx, e.db); n != 0 {
		t.Fatalf("rejections stored %d bots", n)
	}

	e.mr.FlushAll()
	getMe := len(e.tg.Calls("getMe"))
	for i := 0; i < 2; i++ {
		_ = e.svc.Register(ctx, e.fatherForward(42, "hello"))
	}
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(tok))); r.Code != userbots.ReplyRateLimited {
		t.Fatalf("third attempt: %+v", r)
	}
	if n := len(e.tg.Calls("getMe")); n != getMe {
		t.Fatalf("rate-limited attempt called getMe")
	}
	for i := 0; i < 3; i++ {
		if r := e.svc.Register(ctx, e.fatherForward(rootID, "hello")); r.Code == userbots.ReplyRateLimited {
			t.Fatalf("root rate-limited")
		}
	}
}

func TestRegisterLimits(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, rootID)
	s := userbots.DefaultSettings()
	s.PerUserLimit, s.RegisterPerDay, s.TotalLimit = 1, 2, 3
	if err := e.svc.SetSettings(ctx, rootID, s); err != nil {
		t.Fatal(err)
	}
	reg := func(owner, id int64) userbots.Reply {
		tok := botToken(id)
		e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: id, Username: "b" + strconv.FormatInt(id, 10), FirstName: "B"})
		e.mr.FlushAll()
		return e.svc.Register(ctx, e.fatherForward(owner, newBotText(tok)))
	}
	if r := reg(42, 7001); r.Code != userbots.ReplyRegistered {
		t.Fatal(r)
	}
	if r := reg(42, 7002); r.Code != userbots.ReplyPerUserLimit || r.Args["limit"] != "1" {
		t.Fatalf("per user: %+v", r)
	}
	if err := e.db.Model(&store.User{}).Where("telegram_id = ?", 42).UpdateColumn("bot_limit", 5).Error; err != nil {
		t.Fatal(err)
	}
	if r := reg(42, 7002); r.Code != userbots.ReplyRegistered {
		t.Fatalf("raised limit: %+v", r)
	}
	if r := reg(42, 7003); r.Code != userbots.ReplyDailyLimit {
		t.Fatalf("daily: %+v", r)
	}
	for _, id := range []int64{7004, 7005} {
		if r := reg(rootID, id); r.Code != userbots.ReplyRegistered {
			t.Fatalf("root %d: %+v", id, r)
		}
	}
	e.now = tNow.Add(24 * 60 * 60 * 1e9)
	if r := reg(42, 7006); r.Code != userbots.ReplyTotalLimit {
		t.Fatalf("total: %+v", r)
	}
}

func TestRegisterRaceTotalLimit(t *testing.T) {
	ctx := context.Background()
	db1, db2 := testdb.OpenPair(t)
	e1 := newEnvDB(t, db1, nil)
	e2 := newEnvDB(t, db2, e1)
	s := userbots.DefaultSettings()
	s.TotalLimit = 1
	if err := e1.svc.SetSettings(ctx, rootID, s); err != nil {
		t.Fatal(err)
	}
	e1.user(t, 42)
	e1.user(t, 43)
	t1, t2 := botToken(7001), botToken(7002)
	e1.tg.RegisterBot(faketg.BotSpec{Token: t1, ID: 7001, Username: "a_bot", FirstName: "A"})
	e1.tg.RegisterBot(faketg.BotSpec{Token: t2, ID: 7002, Username: "b_bot", FirstName: "B"})

	var wg sync.WaitGroup
	replies := make([]userbots.Reply, 2)
	for i, c := range []struct {
		e    *env
		from int64
		tok  string
	}{{e1, 42, t1}, {e2, 43, t2}} {
		wg.Add(1)
		go func(i int, e *env, from int64, tok string) {
			defer wg.Done()
			replies[i] = e.svc.Register(ctx, e.fatherForward(from, newBotText(tok)))
		}(i, c.e, c.from, c.tok)
	}
	wg.Wait()
	if n, _ := store.CountUserBots(ctx, db1); n != 1 {
		t.Fatalf("bots = %d, replies %+v", n, replies)
	}
	codes := map[string]int{}
	for _, r := range replies {
		codes[r.Code]++
	}
	if codes[userbots.ReplyRegistered] != 1 || codes[userbots.ReplyTotalLimit] != 1 {
		t.Fatalf("replies %+v", replies)
	}
}

type tierEligibility struct{ el authz.Eligibility }

func (f *tierEligibility) Eligible(context.Context, int64, bool) (authz.Eligibility, error) {
	return f.el, nil
}

func TestRegisterLoginTier(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, rootID)
	tier := &tierEligibility{el: authz.Yes}
	e.opts.Eligibility = tier
	e.svc = userbots.New(e.opts)
	e.registerBot(t, 42, 7001)

	tier.el = authz.BotsOnly
	tok := botToken(7002)
	e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: 7002, Username: "b7002_bot"})
	e.mr.FastForward(61e9)
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(tok))); r.Code != userbots.ReplyNotEligible {
		t.Fatalf("bots only, new bot: %+v", r)
	}
	if _, err := store.GetUserBot(ctx, e.db, 7002); err == nil {
		t.Fatal("bots only registered a new bot")
	}
	fresh := itoa(7001) + ":AA" + strings.Repeat("y", 31)
	e.tg.RegisterBot(faketg.BotSpec{Token: fresh, ID: 7001, Username: "b7001_bot"})
	e.mr.FastForward(61e9)
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(fresh))); r.Code != userbots.ReplyTokenReplaced {
		t.Fatalf("bots only, own bot new token: %+v", r)
	}

	tier.el = authz.No
	again := itoa(7001) + ":AA" + strings.Repeat("z", 31)
	e.tg.RegisterBot(faketg.BotSpec{Token: again, ID: 7001, Username: "b7001_bot"})
	e.mr.FastForward(61e9)
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(again))); r.Code != userbots.ReplyNotEligible {
		t.Fatalf("not eligible: %+v", r)
	}

	tier.el = authz.BotsOnly
	e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: 7002, Username: "b7002_bot"})
	e.mr.FastForward(61e9)
	if r := e.svc.Register(ctx, e.fatherForward(rootID, newBotText(tok))); r.Code != userbots.ReplyRegistered {
		t.Fatalf("root is not judged: %+v", r)
	}
}

func TestMyBotsLoginTier(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.user(t, rootID)
	tier := &tierEligibility{el: authz.Yes}
	e.opts.Eligibility = tier
	e.svc = userbots.New(e.opts)
	e.registerBot(t, 42, 7001)
	e.registerBot(t, 42, 7002)

	check := func(what string, tg int64, can bool, why string) {
		t.Helper()
		l, err := e.svc.MyBots(ctx, tg)
		if err != nil || l.CanRegister != can || l.CannotRegister != why {
			t.Fatalf("%s: can %v why %q err %v", what, l.CanRegister, l.CannotRegister, err)
		}
	}
	check("full tier at the limit", 42, false, userbots.CannotRegisterAtLimit)
	tier.el = authz.BotsOnly
	check("bots only at the limit", 42, false, userbots.CannotRegisterBotsOnly)
	check("root is not judged", rootID, true, "")
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		_, err := store.SetRegistrantBanned(ctx, tx, 42, true, rootID, tNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check("banned wins", 42, false, userbots.CannotRegisterBanned)
}

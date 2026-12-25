package userbots_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

const (
	ubOwner = int64(42)
	ubBot   = int64(7001)
)

func why(err error) string {
	if nc, ok := errors.AsType[*userbots.NotCurrentError](err); ok {
		return nc.Why
	}
	return ""
}

func (e *env) present(chatID, botID int64, admin bool) {
	e.main.mu.Lock()
	defer e.main.mu.Unlock()
	e.main.members[[2]int64{chatID, botID}] = telegram.MemberState{Present: true, IsAdmin: admin}
}

func (e *env) absent(chatID, botID int64) {
	e.main.mu.Lock()
	defer e.main.mu.Unlock()
	delete(e.main.members, [2]int64{chatID, botID})
}

func (e *env) userBotGroup(t *testing.T, chatID int64) *store.Group {
	t.Helper()
	ctx := context.Background()
	e.user(t, ubOwner)
	g := e.seedAdmins(t, chatID, owner(ubOwner))
	if _, err := store.GetUserBot(ctx, e.db, ubBot); errors.Is(err, store.ErrNotFound) {
		e.registerBot(t, ubOwner, ubBot)
	}
	if err := e.svc.ObserveSelf(ctx, ubBot, userbots.Chat{ID: chatID, Title: "G", Type: "supergroup"}, store.BotStatusPresent, true); err != nil {
		t.Fatal(err)
	}
	e.present(chatID, ubBot, true)
	return g
}

func (e *env) selectUser(ctx context.Context, gid, botID int64) error {
	return e.svc.Select(ctx, gid, userbots.Actor{TelegramID: ubOwner}, userbots.Choice{Kind: store.ServiceBotKindUser, BotID: &botID})
}

func TestResolve(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.userBotGroup(t, -200)

	if _, err := e.svc.Resolve(ctx, g.ID, userbots.Ref{BotID: ubBot}); why(err) != userbots.WhyNotServing {
		t.Fatalf("never chosen: %v", err)
	}
	if err := e.selectUser(ctx, g.ID, ubBot); err != nil {
		t.Fatal(err)
	}
	epoch := e.row(t, g.ID).ServiceBotEpoch

	r, err := e.svc.Resolve(ctx, g.ID, userbots.Ref{BotID: ubBot, Epoch: epoch})
	if err != nil || r.Client == nil || r.OwnerTgID != ubOwner {
		t.Fatalf("serving: %+v %v", r, err)
	}
	for name, c := range map[string]struct {
		ref  userbots.Ref
		want string
	}{
		"no source":     {userbots.Ref{Epoch: epoch}, userbots.WhyNoSource},
		"other bot":     {userbots.Ref{BotID: ubBot + 1, Epoch: epoch}, userbots.WhyBotChanged},
		"main bot":      {userbots.Ref{BotID: mainBot, Epoch: epoch}, userbots.WhyBotChanged},
		"other epoch":   {userbots.Ref{BotID: ubBot, Epoch: epoch - 1}, userbots.WhyEpochChanged},
		"missing group": {userbots.Ref{BotID: ubBot, Epoch: epoch}, userbots.WhyNotServing},
	} {
		gid := g.ID
		if name == "missing group" {
			gid += 1000
		}
		if _, err := e.svc.Resolve(ctx, gid, c.ref); why(err) != c.want {
			t.Fatalf("%s: %v, want %s", name, err, c.want)
		}
	}

	if err := e.db.Transaction(func(tx *gorm.DB) error {
		if err := store.SetServiceBot(ctx, tx, g.ID, store.ServiceBotKindUser, ubBot, tNow); err != nil {
			return err
		}
		return store.SetServiceBot(ctx, tx, g.ID, store.ServiceBotKindUser, ubBot, tNow)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Resolve(ctx, g.ID, userbots.Ref{BotID: ubBot, Epoch: epoch}); why(err) != userbots.WhyEpochChanged {
		t.Fatalf("X→X again keeps the old epoch valid: %v", err)
	}
	epoch = e.row(t, g.ID).ServiceBotEpoch

	e.svc.MarkTokenInvalid(ctx, ubBot, e.bot(t, ubBot).TokenRev)
	if _, err := e.svc.Resolve(ctx, g.ID, userbots.Ref{BotID: ubBot, Epoch: epoch}); why(err) != userbots.WhyNotServing {
		t.Fatalf("token invalid: %v", err)
	}
	if _, err := e.svc.ForBot(ctx, ubBot); why(err) != userbots.WhyClientUnavailable {
		t.Fatalf("ForBot with an invalid token: %v", err)
	}
}

func TestResolveMainBot(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	main, err := telegram.New(faketg.Token, e.tg.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	e.opts.Main = main
	e.svc = userbots.New(e.opts)
	g := e.seed(t, -201)
	yes := true
	if err := store.SetInstanceBotGrant(ctx, e.db, g.ID, &yes); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, userbots.Choice{Kind: store.ServiceBotKindInstance}); err != nil {
		t.Fatal(err)
	}
	r, err := e.svc.Resolve(ctx, g.ID, userbots.Ref{BotID: mainBot, Epoch: e.row(t, g.ID).ServiceBotEpoch})
	if err != nil || r.Client != main || r.OwnerTgID != 0 {
		t.Fatalf("main bot: %+v %v", r, err)
	}
	if c, err := e.svc.ForBot(ctx, mainBot); err != nil || c != main {
		t.Fatalf("ForBot(main) = %p %v", c, err)
	}
}

func TestForBot(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, ubOwner)
	e.registerBot(t, ubOwner, ubBot)

	a, err := e.svc.ForBot(ctx, ubBot)
	if err != nil || a == nil {
		t.Fatalf("first: %v", err)
	}
	if b, err := e.svc.ForBot(ctx, ubBot); err != nil || b != a {
		t.Fatalf("second ForBot built another client: %p %p %v", a, b, err)
	}

	e.now = e.now.Add(9 * time.Minute)
	if b, _ := e.svc.ForBot(ctx, ubBot); b != a {
		t.Fatal("evicted before 10 idle minutes")
	}
	e.now = e.now.Add(10 * time.Minute)
	b, err := e.svc.ForBot(ctx, ubBot)
	if err != nil || b == a {
		t.Fatalf("not evicted after 10 idle minutes: %v", err)
	}
	a = b

	oldTok := botToken(ubBot)
	newTok := itoa(ubBot) + ":BB" + "yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy"
	e.tg.RegisterBot(faketg.BotSpec{Token: newTok, ID: ubBot, Username: "b7001_bot"})
	if r := e.svc.Register(ctx, e.fatherForward(ubOwner, newBotText(newTok))); r.Code != userbots.ReplyTokenReplaced {
		t.Fatalf("replace token: %+v", r)
	}
	fresh, err := e.svc.ForBot(ctx, ubBot)
	if err != nil || fresh == a {
		t.Fatalf("token change kept the old client: %v", err)
	}

	e.tg.RevokeBot(oldTok)
	if _, err := a.GetMeWithRetry(ctx); err == nil {
		t.Fatal("revoked token answered getMe")
	}
	if st := e.bot(t, ubBot).TokenState; st != store.UserBotTokenOK {
		t.Fatalf("a late 401 on the old token marked the new one %s", st)
	}
	e.tg.RevokeBot(newTok)
	if _, err := fresh.GetMeWithRetry(ctx); err == nil {
		t.Fatal("revoked token answered getMe")
	}
	if st := e.bot(t, ubBot).TokenState; st != store.UserBotTokenInvalid {
		t.Fatalf("401 on the current client left the token %s", st)
	}
	if _, err := e.svc.ForBot(ctx, ubBot); why(err) != userbots.WhyClientUnavailable {
		t.Fatalf("after 401: %v", err)
	}

	if err := e.db.Transaction(func(tx *gorm.DB) error { return store.DeleteUserBot(ctx, tx, ubBot) }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ForBot(ctx, ubBot); why(err) != userbots.WhyClientUnavailable {
		t.Fatalf("deleted bot: %v", err)
	}
	if _, err := e.svc.ForBot(ctx, 9999); why(err) != userbots.WhyClientUnavailable {
		t.Fatalf("unknown bot: %v", err)
	}
}

func TestSelectUserBot(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.userBotGroup(t, -210)

	e.main.errs[[2]int64{g.ChatID, ubBot}] = errors.New("telegram down")
	var ue *userbots.UnavailableError
	if err := e.selectUser(ctx, g.ID, ubBot); !errors.As(err, &ue) || ue.Reason != userbots.ReasonBotCheckFailed {
		t.Fatalf("Telegram unreachable: %v", err)
	}
	delete(e.main.errs, [2]int64{g.ChatID, ubBot})

	e.absent(g.ChatID, ubBot)
	if err := e.selectUser(ctx, g.ID, ubBot); reason(err) != "bot_absent" {
		t.Fatalf("gone from the group: %v", err)
	}
	if c, err := store.GetUserBotChat(ctx, e.db, ubBot, g.ChatID); err != nil || c.Status != store.BotStatusLeft {
		t.Fatalf("live check not written back: %+v %v", c, err)
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != "" || r.ServiceBotEpoch != 0 {
		t.Fatalf("refused select changed the group: %+v", r)
	}

	e.present(g.ChatID, ubBot, false)
	if err := e.selectUser(ctx, g.ID, ubBot); err != nil {
		t.Fatal(err)
	}
	r := e.row(t, g.ID)
	if r.ServiceBotKind != store.ServiceBotKindUser || r.ServiceBotID == nil || *r.ServiceBotID != ubBot || r.ServiceBotEpoch != 1 {
		t.Fatalf("after select: %+v", r)
	}
	if c, _ := store.GetUserBotChat(ctx, e.db, ubBot, g.ChatID); c == nil || c.Status != store.BotStatusPresent || c.IsAdmin {
		t.Fatalf("chat row after select: %+v", c)
	}
	st, err := e.opts.Groups.ServiceState(ctx, &r)
	if err != nil || !st.Serving || st.BotID != ubBot {
		t.Fatalf("service state %+v %v", st, err)
	}
}

func TestSelectUserBotRefusals(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		prep func(t *testing.T, e *env, g *store.Group)
		want string
	}{
		"not allowed": {func(t *testing.T, e *env, g *store.Group) {
			if err := e.svc.SetGrant(ctx, ubBot, g.ID, ubOwner, false); err != nil {
				t.Fatal(err)
			}
		}, "not_allowed"},
		"disabled": {func(t *testing.T, e *env, g *store.Group) {
			if err := e.db.Transaction(func(tx *gorm.DB) error {
				_, err := store.BlockUserBot(ctx, tx, ubBot, rootID, tNow)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}, "bot_disabled"},
		"banned": {func(t *testing.T, e *env, g *store.Group) {
			if err := e.db.Transaction(func(tx *gorm.DB) error {
				_, err := store.SetRegistrantBanned(ctx, tx, ubOwner, true, rootID, tNow)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}, "registrant_banned"},
		"token invalid": {func(t *testing.T, e *env, g *store.Group) {
			e.svc.MarkTokenInvalid(ctx, ubBot, e.bot(t, ubBot).TokenRev)
		}, "token_invalid"},
		"occupied": {func(t *testing.T, e *env, g *store.Group) {
			e.svc.MarkOccupied(ctx, ubBot, tNow)
		}, "occupied"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			g := e.userBotGroup(t, -220)
			c.prep(t, e, g)
			if err := e.selectUser(ctx, g.ID, ubBot); reason(err) != c.want {
				t.Fatalf("got %v, want %s", err, c.want)
			}
			if r := e.row(t, g.ID); r.ServiceBotKind != "" || r.ServiceBotEpoch != 0 {
				t.Fatalf("refused select changed the group: %+v", r)
			}
		})
	}
}

func TestViewUserBots(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.userBotGroup(t, -230)
	const other, otherOwner = int64(7002), int64(43)
	e.user(t, otherOwner)
	e.registerBot(t, otherOwner, other)
	if err := e.svc.ObserveSelf(ctx, other, userbots.Chat{ID: g.ChatID, Title: "G", Type: "supergroup"}, store.BotStatusPresent, false); err != nil {
		t.Fatal(err)
	}
	const gone = int64(7003)
	e.registerBot(t, ubOwner, gone)
	if err := e.svc.ObserveSelf(ctx, gone, userbots.Chat{ID: g.ChatID, Title: "G", Type: "supergroup"}, store.BotStatusLeft, false); err != nil {
		t.Fatal(err)
	}

	v, err := e.svc.View(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Candidates) != 3 || v.Candidates[0].Kind != store.ServiceBotKindInstance {
		t.Fatalf("candidates %+v", v.Candidates)
	}
	mine, theirs := v.Candidates[1], v.Candidates[2]
	if mine.Kind != store.ServiceBotKindUser || mine.BotID == nil || *mine.BotID != ubBot || !mine.Selectable || mine.Why != "" ||
		mine.Username != "b7001_bot" || mine.Name != "B7001" {
		t.Fatalf("own bot candidate %+v", mine)
	}
	if theirs.BotID == nil || *theirs.BotID != other || theirs.Selectable || theirs.Why != "not_allowed" {
		t.Fatalf("someone else's bot %+v", theirs)
	}

	e.svc.MarkOccupied(ctx, other, tNow)
	if v, _ = e.svc.View(ctx, g.ID); v.Candidates[2].Why != "occupied" {
		t.Fatalf("occupied bot %+v", v.Candidates[2])
	}

	if err := e.selectUser(ctx, g.ID, ubBot); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Model(&store.UserBot{}).Where("bot_id = ?", ubBot).Update("reads_all_messages", false).Error; err != nil {
		t.Fatal(err)
	}
	v, err = e.svc.View(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := v.Current
	if c == nil || c.Kind != store.ServiceBotKindUser || c.BotID == nil || *c.BotID != ubBot || c.Username != "b7001_bot" || c.Name != "B7001" ||
		c.Owner == nil || c.Owner.TelegramID != ubOwner || c.Owner.DisplayName == nil || *c.Owner.DisplayName != "u" ||
		c.Status != store.BotStatusPresent || c.IsAdmin == nil || !*c.IsAdmin || c.ReadsAllMessages == nil || *c.ReadsAllMessages ||
		c.DMLink != "https://t.me/b7001_bot" || !v.Serving {
		t.Fatalf("current %+v owner %+v", c, c.Owner)
	}

	e.absent(g.ChatID, ubBot)
	if err := e.svc.ObserveSelf(ctx, ubBot, userbots.Chat{ID: g.ChatID, Title: "G", Type: "supergroup"}, store.BotStatusLeft, false); err != nil {
		t.Fatal(err)
	}
	if v, _ = e.svc.View(ctx, g.ID); v.Current.Status != store.BotStatusLeft || v.Current.IsAdmin == nil || *v.Current.IsAdmin || v.Serving ||
		v.NotServingReason != "bot_absent" || len(v.Candidates) != 2 {
		t.Fatalf("after the bot left: %+v %+v", v.Current, v)
	}
}

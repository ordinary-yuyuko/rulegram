package userbots_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

func TestDisableAndBan(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	e.registerBot(t, 42, 7002)
	g1 := e.seedAdmins(t, -100, owner(60))
	g2 := e.seedAdmins(t, -101, owner(61))
	e.bind(t, g1.ID, 7001)
	e.bind(t, g2.ID, 7002)

	sub, err := e.kv.Subscribe(ctx, kv.BotsChangedChannel)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	if err := e.svc.SetDisabled(ctx, 7001, rootID, true); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g1.ID); r.ServiceBotKind != store.ServiceBotKindNone || *r.UnboundReason != "disabled" {
		t.Fatalf("disable: %+v", r)
	}
	if len(e.main.sentTo(42)) != 1 || len(e.main.sentTo(60)) != 1 {
		t.Fatalf("disable notices: %+v", e.main.sent)
	}
	select {
	case <-sub.C:
	case <-time.After(5 * time.Second):
		t.Fatal("no change published")
	}
	if err := e.svc.SetDisabled(ctx, 9999, rootID, true); err != nil {
		t.Fatalf("disable an unregistered bot: %v", err)
	}
	if blocked, _ := store.IsUserBotBlocked(ctx, e.db, 9999); !blocked {
		t.Fatal("unregistered bot not blocked")
	}
	if err := e.svc.SetDisabled(ctx, 7001, rootID, false); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g1.ID); r.ServiceBotKind != store.ServiceBotKindNone {
		t.Fatal("undisable restored the binding")
	}

	e.main.sent = nil
	if err := e.svc.SetBanned(ctx, 42, rootID, true); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g2.ID); r.ServiceBotKind != store.ServiceBotKindNone || *r.UnboundReason != "registrant_banned" {
		t.Fatalf("ban: %+v", r)
	}
	if len(e.main.sentTo(42)) != 1 || len(e.main.sentTo(61)) != 1 {
		t.Fatalf("ban notices: %+v", e.main.sent)
	}
	e.mr.FlushAll()
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(botToken(7001)))); r.Code != userbots.ReplyBanned {
		t.Fatalf("banned registers: %+v", r)
	}
	if err := e.svc.SetBanned(ctx, 42, rootID, false); err != nil {
		t.Fatal(err)
	}

	limit := 7
	if err := e.svc.SetBotLimit(ctx, 42, &limit); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetBotLimit(ctx, 77, &limit); reason(err) != "no_account" {
		t.Fatalf("no account: %v", err)
	}
	v, err := e.svc.Registrant(ctx, 42)
	if err != nil || !v.HasAccount || v.Banned || v.BotLimit == nil || *v.BotLimit != 7 || len(v.Bots) != 2 || v.RegisteredToday != 2 {
		t.Fatalf("registrant: %+v %v", v, err)
	}
}

func TestDeleteUnbindRetry(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	g := e.seedAdmins(t, -100, owner(60))
	other := e.seedAdmins(t, -101, owner(61))
	e.bind(t, g.ID, 7001)

	if err := e.svc.UnbindMine(ctx, 7001, other.ID, 42); reason(err) != "not_bound" {
		t.Fatalf("unbind a group it does not serve: %v", err)
	}
	if err := e.svc.UnbindMine(ctx, 7001, g.ID, 60); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unbind by someone else: %v", err)
	}
	if err := e.svc.UnbindMine(ctx, 7001, g.ID, 42); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g.ID); *r.UnboundReason != userbots.ReasonRegistrant || len(e.main.sent) != 0 {
		t.Fatalf("registrant unbind: %+v %+v", r, e.main.sent)
	}

	if err := e.svc.Retry(ctx, 7001, 42); reason(err) != "not_occupied" {
		t.Fatalf("retry not occupied: %v", err)
	}
	e.svc.MarkOccupied(ctx, 7001, tNow)
	if err := e.svc.Retry(ctx, 7001, 42); err != nil {
		t.Fatal(err)
	}
	var rl *userbots.RateLimitError
	if err := e.svc.Retry(ctx, 7001, 42); !errors.As(err, &rl) || rl.Reason != "bot_retry_rate_limited" {
		t.Fatalf("second retry: %v", err)
	}

	e.bind(t, g.ID, 7001)
	impact, err := e.svc.Impact(ctx, 42, 7001)
	if err != nil || len(impact) != 1 || impact[0].ID != g.ID {
		t.Fatalf("impact: %+v %v", impact, err)
	}
	if err := e.svc.DeleteBot(ctx, 7001, rootID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("root deletes another's bot: %v", err)
	}
	if err := e.svc.DeleteBot(ctx, 7001, 42); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetUserBot(ctx, e.db, 7001); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("bot row left")
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != store.ServiceBotKindNone || *r.UnboundReason != "deleted" {
		t.Fatalf("delete: %+v", r)
	}
	if len(e.main.sentTo(60)) != 1 || len(e.main.sentTo(42)) != 0 {
		t.Fatalf("delete notices: %+v", e.main.sent)
	}
}

func TestMyBotsAndRootView(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	e.registerBot(t, 42, 7002)
	mine := e.seedAdmins(t, -100, owner(42))
	unsynced := e.seed(t, -101)
	for _, g := range []*store.Group{mine, unsynced} {
		if err := e.svc.ObserveSelf(ctx, 7001, chatOf(g), store.BotStatusPresent, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.ObserveSelf(ctx, 7001, userbots.Chat{ID: -300, Title: "elsewhere", Type: "supergroup"}, store.BotStatusPresent, false); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ObserveSelf(ctx, 7001, userbots.Chat{ID: -301, Title: "gone", Type: "supergroup"}, store.BotStatusLeft, false); err != nil {
		t.Fatal(err)
	}
	e.bind(t, mine.ID, 7001)
	e.svc.MarkTokenInvalid(ctx, 7002, e.bot(t, 7002).TokenRev)

	list, err := e.svc.MyBots(ctx, 42)
	if err != nil || list.Used != 2 || list.Limit != 2 || list.CanRegister || list.CannotRegister != userbots.CannotRegisterAtLimit {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list.Items[0].State != userbots.StateOK || list.Items[0].GroupsInUse != 1 || list.Items[1].State != userbots.StateTokenInvalid {
		t.Fatalf("items: %+v", list.Items)
	}
	if root, _ := e.svc.MyBots(ctx, rootID); root.Limit != -1 || !root.CanRegister {
		t.Fatalf("root list: %+v", root)
	}

	d, err := e.svc.MyBot(ctx, 42, 7001)
	if err != nil || len(d.Chats) != 3 {
		t.Fatalf("detail: %+v %v", d, err)
	}
	byChat := map[int64]userbots.ChatItem{}
	for _, c := range d.Chats {
		byChat[c.ChatID] = c
	}
	if c := byChat[mine.ChatID]; c.GroupID == nil || !c.InUse || !c.Allowed || c.MyAdminType == nil || *c.MyAdminType != "owner" || c.Unavailable != "" {
		t.Fatalf("mine: %+v", c)
	}
	if c := byChat[unsynced.ChatID]; c.Unavailable != userbots.UnavailableAdminsUnknown || c.Allowed {
		t.Fatalf("unsynced: %+v", c)
	}
	if c := byChat[-300]; c.GroupID != nil || c.Unavailable != userbots.UnavailableMainBotAbsent {
		t.Fatalf("unregistered: %+v", c)
	}
	if _, err := e.svc.MyBot(ctx, rootID, 7001); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("root reads another's bot: %v", err)
	}

	if err := e.kv.SetBotLast(ctx, 7001, tNow); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetDisabled(ctx, 7002, rootID, true); err != nil {
		t.Fatal(err)
	}
	items, total, err := e.svc.RootBots(ctx, userbots.RootBotFilter{}, 1, 50)
	if err != nil || total != 2 {
		t.Fatalf("root bots: %d %v", total, err)
	}
	for _, it := range items {
		switch it.BotID {
		case 7001:
			if it.LastUpdateAt == nil || !it.LastUpdateAt.Equal(tNow) || len(it.Groups) != 1 || it.Owner.DisplayName == nil || it.Disabled {
				t.Fatalf("7001: %+v", it)
			}
		case 7002:
			if !it.Disabled || it.State != userbots.StateDisabled || it.LastUpdateAt != nil {
				t.Fatalf("7002: %+v", it)
			}
		}
	}
	if items, total, _ := e.svc.RootBots(ctx, userbots.RootBotFilter{State: userbots.StateDisabled}, 1, 50); total != 1 || items[0].BotID != 7002 {
		t.Fatalf("filter by state: %+v", items)
	}
	if items, total, _ := e.svc.RootBots(ctx, userbots.RootBotFilter{Q: "@b7001"}, 1, 50); total != 1 || items[0].BotID != 7001 {
		t.Fatalf("filter by name: %+v", items)
	}
	if _, total, _ := e.svc.RootBots(ctx, userbots.RootBotFilter{}, 2, 1); total != 2 {
		t.Fatal("paging total")
	}

	if l, err := e.svc.Leader(ctx); err != nil || l.Held {
		t.Fatalf("no leader: %+v %v", l, err)
	}
	_ = e.mr.Set(kv.BotLeaderKey, `{"id":"abc","host":"h1","since":"2026-12-23T12:00:00Z"}`)
	if l, err := e.svc.Leader(ctx); err != nil || !l.Held || l.ID != "abc" || l.Host != "h1" || !l.Since.Equal(tNow) {
		t.Fatalf("leader: %+v %v", l, err)
	}
}

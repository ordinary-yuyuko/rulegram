package userbots_test

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

func chatOf(g *store.Group) userbots.Chat {
	return userbots.Chat{ID: g.ChatID, Title: g.Title, Type: g.Type}
}

func (e *env) grant(t *testing.T, botID, groupID int64) *store.UserBotGrant {
	t.Helper()
	gr, err := store.GetUserBotGrant(context.Background(), e.db, botID, groupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return gr
}

func (e *env) bind(t *testing.T, groupID, botID int64) {
	t.Helper()
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		return store.SetServiceBot(context.Background(), tx, groupID, store.ServiceBotKindUser, botID, e.now)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGrantDefaults(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	mine := e.seedAdmins(t, -100, owner(42))
	theirs := e.seedAdmins(t, -101, owner(43), admin(44))
	unsynced := e.seed(t, -102)

	for _, g := range []*store.Group{mine, theirs, unsynced} {
		if err := e.svc.ObserveSelf(ctx, 7001, chatOf(g), store.BotStatusPresent, false); err != nil {
			t.Fatal(err)
		}
	}
	if gr := e.grant(t, 7001, mine.ID); gr == nil || !gr.Allowed || !gr.OwnerWasAdmin || gr.ChangedBy != nil {
		t.Fatalf("registrant is owner: %+v", gr)
	}
	if gr := e.grant(t, 7001, theirs.ID); gr == nil || gr.Allowed || gr.OwnerWasAdmin {
		t.Fatalf("registrant not an admin: %+v", gr)
	}
	if gr := e.grant(t, 7001, unsynced.ID); gr != nil {
		t.Fatalf("admins never synced: %+v", gr)
	}
	c, err := store.GetUserBotChat(ctx, e.db, 7001, mine.ChatID)
	if err != nil || c.Status != store.BotStatusPresent {
		t.Fatalf("chat row: %+v %v", c, err)
	}

	if err := e.svc.SetGrant(ctx, 7001, mine.ID, 42, false); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ObserveSelf(ctx, 7001, chatOf(mine), store.BotStatusLeft, false); err != nil {
		t.Fatal(err)
	}
	if c, _ := store.GetUserBotChat(ctx, e.db, 7001, mine.ChatID); c.Status != store.BotStatusLeft || c.LeftAt == nil {
		t.Fatalf("left: %+v", c)
	}
	if err := e.svc.ObserveSelf(ctx, 7001, chatOf(mine), store.BotStatusPresent, true); err != nil {
		t.Fatal(err)
	}
	if gr := e.grant(t, 7001, mine.ID); gr == nil || gr.Allowed {
		t.Fatalf("rejoin redecided the default: %+v", gr)
	}

	if err := e.svc.Seen(ctx, 7001, userbots.Chat{ID: -200, Title: "unregistered", Type: "supergroup"}); err != nil {
		t.Fatal(err)
	}
	if c, err := store.GetUserBotChat(ctx, e.db, 7001, -200); err != nil || c.Status != store.BotStatusPresent {
		t.Fatalf("seen in a group the main bot is not in: %+v %v", c, err)
	}
	if err := e.svc.Seen(ctx, 9999, userbots.Chat{ID: -200, Title: "x", Type: "group"}); err != nil {
		t.Fatalf("seen by an unknown bot: %v", err)
	}
}

func TestAdminsReplaced(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	owners := map[int64]int64{7001: 51, 7002: 52, 7003: 53, 7004: 54}
	for bot, o := range owners {
		e.user(t, o)
		e.registerBot(t, o, bot)
	}
	g := e.seedAdmins(t, -100, owner(60), admin(51), admin(52))
	for bot, was := range map[int64]bool{7001: true, 7002: true, 7003: false, 7004: false} {
		if err := store.SaveUserBotGrant(ctx, e.db, store.UserBotGrant{BotID: bot, GroupID: g.ID, Allowed: was, OwnerWasAdmin: was, ChangedAt: tNow}); err != nil {
			t.Fatal(err)
		}
	}
	e.bind(t, g.ID, 7002)

	admins := []store.GroupAdmin{owner(60), admin(51), admin(53)}
	var notices []groups.Notice
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		if err := store.ReplaceGroupAdmins(ctx, tx, g.ID, admins); err != nil {
			return err
		}
		var err error
		notices, err = e.svc.AdminsReplaced(ctx, tx, g, admins)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if gr := e.grant(t, 7001, g.ID); !gr.Allowed || !gr.OwnerWasAdmin || gr.AutoOffReason != nil {
		t.Fatalf("still admin: %+v", gr)
	}
	if gr := e.grant(t, 7002, g.ID); gr.Allowed || gr.OwnerWasAdmin || gr.AutoOffReason == nil || *gr.AutoOffReason != "lost_admin" || gr.AutoOffAt == nil {
		t.Fatalf("lost admin: %+v", gr)
	}
	if gr := e.grant(t, 7003, g.ID); gr.Allowed || !gr.OwnerWasAdmin {
		t.Fatalf("became admin: %+v", gr)
	}
	if gr := e.grant(t, 7004, g.ID); gr.Allowed || gr.OwnerWasAdmin {
		t.Fatalf("never admin: %+v", gr)
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != store.ServiceBotKindNone || r.UnboundReason == nil || *r.UnboundReason != "lost_admin" {
		t.Fatalf("binding: %+v", r)
	}
	if len(e.main.sent) != 0 {
		t.Fatal("notices sent inside the transaction")
	}
	for _, n := range notices {
		n.Send(ctx)
	}
	if len(e.main.sentTo(52)) != 1 || len(e.main.sentTo(60)) != 1 || len(e.main.sent) != 2 {
		t.Fatalf("notices: %+v", e.main.sent)
	}

	if err := e.svc.SetGrant(ctx, 7002, g.ID, 52, true); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		_, err := e.svc.AdminsReplaced(ctx, tx, g, admins)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if gr := e.grant(t, 7002, g.ID); !gr.Allowed || gr.AutoOffReason != nil {
		t.Fatalf("manual re-enable closed again: %+v", gr)
	}
}

func TestSetGrant(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	g := e.seedAdmins(t, -100, owner(60))
	if err := e.svc.ObserveSelf(ctx, 7001, chatOf(g), store.BotStatusPresent, true); err != nil {
		t.Fatal(err)
	}

	for _, by := range []int64{rootID, 60} {
		if err := e.svc.SetGrant(ctx, 7001, g.ID, by, true); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("SetGrant by %d: %v", by, err)
		}
	}
	if gr := e.grant(t, 7001, g.ID); gr.Allowed {
		t.Fatal("non-registrant opened the grant")
	}
	if err := e.svc.SetGrant(ctx, 7001, g.ID+1000, 42, true); reason(err) != groups.WhyMainBotAbsent {
		t.Fatalf("unregistered group: %v", err)
	}
	if err := e.svc.SetGrant(ctx, 9999, g.ID, 42, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown bot: %v", err)
	}

	if err := e.svc.SetGrant(ctx, 7001, g.ID, 42, true); err != nil {
		t.Fatal(err)
	}
	gr := e.grant(t, 7001, g.ID)
	if !gr.Allowed || gr.ChangedBy == nil || *gr.ChangedBy != 42 {
		t.Fatalf("opened: %+v", gr)
	}
	e.bind(t, g.ID, 7001)
	if err := e.svc.SetGrant(ctx, 7001, g.ID, 42, false); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != store.ServiceBotKindNone || *r.UnboundReason != "grant_off" {
		t.Fatalf("binding after grant off: %+v", r)
	}
	if len(e.main.sentTo(60)) != 1 || len(e.main.sentTo(42)) != 0 {
		t.Fatalf("notices: %+v", e.main.sent)
	}

	other := e.seedAdmins(t, -101, owner(61))
	if err := e.svc.SetGrant(ctx, 7001, other.ID, 42, true); err != nil {
		t.Fatalf("lend to a group without a row: %v", err)
	}
	if gr := e.grant(t, 7001, other.ID); gr == nil || !gr.Allowed || gr.OwnerWasAdmin {
		t.Fatalf("lent: %+v", gr)
	}
}

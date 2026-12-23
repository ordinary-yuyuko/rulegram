package userbots_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/groups"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
	"github.com/madousho-ai/rulegram/internal/userbots"
)

const mainBot = 999

var tNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

type env struct {
	svc *userbots.Service
	db  *gorm.DB
}

func newEnv(t *testing.T) *env {
	t.Helper()
	db := testdb.Open(t)
	g := groups.New(groups.Options{DB: db, BotID: mainBot, Clock: func() time.Time { return tNow }})
	return &env{svc: userbots.New(userbots.Options{DB: db, Groups: g, Clock: func() time.Time { return tNow }}), db: db}
}

func (e *env) seed(t *testing.T, chatID int64) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: tNow}
	if err := e.db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *env) row(t *testing.T, id int64) store.Group {
	t.Helper()
	var g store.Group
	if err := e.db.Take(&g, id).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *env) setMode(t *testing.T, mode string) {
	t.Helper()
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		return store.SetAccessMode(context.Background(), tx, mode, 1, tNow)
	}); err != nil {
		t.Fatal(err)
	}
}

func reason(err error) string {
	var ce *userbots.ConflictError
	if errors.As(err, &ce) {
		return ce.Reason
	}
	return ""
}

func TestSelectInstanceNeedsGrant(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.seed(t, -100)
	instance := userbots.Choice{Kind: store.ServiceBotKindInstance}

	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, instance); reason(err) != groups.WhyInstanceNotGranted {
		t.Fatalf("open mode without grant: %v", err)
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != "" || r.ServiceBotEpoch != 0 {
		t.Fatalf("refused select changed the group: %+v", r)
	}

	yes, no := true, false
	if err := store.SetInstanceBotGrant(ctx, e.db, g.ID, &yes); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, instance); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != store.ServiceBotKindInstance || r.ServiceBotEpoch != 1 {
		t.Fatalf("after select: %+v", r)
	}

	if err := store.SetInstanceBotGrant(ctx, e.db, g.ID, nil); err != nil {
		t.Fatal(err)
	}
	e.setMode(t, store.AccessModeAllowlist)
	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, instance); err != nil {
		t.Fatalf("allowlist mode default: %v", err)
	}
	if err := store.SetInstanceBotGrant(ctx, e.db, g.ID, &no); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, instance); reason(err) != groups.WhyInstanceNotGranted {
		t.Fatalf("allowlist mode, denied: %v", err)
	}
	if r := e.row(t, g.ID); r.ServiceBotEpoch != 2 {
		t.Fatalf("epoch = %d, want 2", r.ServiceBotEpoch)
	}
}

func TestSelectRejectsBadChoices(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.seed(t, -101)
	id := int64(7001)
	var ie *userbots.InputError
	for _, c := range []userbots.Choice{{Kind: "nope"}, {Kind: store.ServiceBotKindNone}, {Kind: store.ServiceBotKindInstance, BotID: &id}, {Kind: store.ServiceBotKindUser}} {
		if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, c); !errors.As(err, &ie) {
			t.Fatalf("Select(%+v) = %v, want an input error", c, err)
		}
	}
	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, userbots.Choice{Kind: store.ServiceBotKindUser, BotID: &id}); reason(err) != groups.WhyBotMissing {
		t.Fatalf("user bot: %v", err)
	}
	if err := e.svc.Select(ctx, g.ID+1000, userbots.Actor{}, userbots.Choice{Kind: store.ServiceBotKindInstance}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
	if r := e.row(t, g.ID); r.ServiceBotEpoch != 0 {
		t.Fatalf("epoch = %d", r.ServiceBotEpoch)
	}
}

func TestUnbindAndView(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.seed(t, -102)

	v, err := e.svc.View(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Current != nil || v.Implicit || v.Serving || v.NotServingReason != groups.WhyNoneSelected || v.MainBotStatus != store.BotStatusPresent ||
		len(v.Candidates) != 1 || v.Candidates[0].Kind != store.ServiceBotKindInstance || v.Candidates[0].Selectable || v.Candidates[0].Why != groups.WhyInstanceNotGranted {
		t.Fatalf("never chosen, open mode: %+v", v)
	}

	if err := e.svc.Unbind(ctx, g.ID, userbots.ReasonManual, 1); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, g.ID); r.ServiceBotKind != "" || r.ServiceBotEpoch != 0 {
		t.Fatalf("unbinding a never-chosen group changed it: %+v", r)
	}

	if err := e.db.Create(&store.GroupAllowlistEntry{ChatID: g.ChatID, Source: store.AllowlistSourceManual, CreatedBy: 1, CreatedAt: tNow}).Error; err != nil {
		t.Fatal(err)
	}
	e.setMode(t, store.AccessModeAllowlist)
	v, err = e.svc.View(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Current == nil || v.Current.Kind != store.ServiceBotKindInstance || !v.Implicit || !v.Serving || v.NotServingReason != "" ||
		!v.Candidates[0].Selectable || v.Candidates[0].Why != "" {
		t.Fatalf("allowlisted, never chosen: %+v", v)
	}

	if err := e.svc.Select(ctx, g.ID, userbots.Actor{}, userbots.Choice{Kind: store.ServiceBotKindInstance}); err != nil {
		t.Fatal(err)
	}
	v, err = e.svc.View(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Current == nil || v.Implicit || !v.Serving {
		t.Fatalf("chosen: %+v", v)
	}

	if err := e.svc.Unbind(ctx, g.ID, userbots.ReasonManual, 1); err != nil {
		t.Fatal(err)
	}
	v, err = e.svc.View(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Current != nil || v.Implicit || v.Serving || v.NotServingReason != groups.WhyUnbound ||
		v.UnboundReason == nil || *v.UnboundReason != userbots.ReasonManual || v.UnboundAt == nil || !v.UnboundAt.Equal(tNow) {
		t.Fatalf("after unbind: %+v", v)
	}
	if _, err := e.svc.View(ctx, g.ID+1000); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
}

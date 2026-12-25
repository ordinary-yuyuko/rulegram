package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func seedServiceBotGroup(t *testing.T, db *gorm.DB, chatID int64, status string) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "G", Type: "supergroup", BotStatus: status, JoinedAt: time.Now().UTC()}
	if err := db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func reloadGroup(t *testing.T, db *gorm.DB, id int64) store.Group {
	t.Helper()
	var g store.Group
	if err := db.Take(&g, id).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func TestServiceBotEpochAdvances(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := seedServiceBotGroup(t, db, -7100, store.BotStatusPresent)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	set := func(kind string, botID int64) store.Group {
		t.Helper()
		if err := db.Transaction(func(tx *gorm.DB) error {
			return store.SetServiceBot(ctx, tx, g.ID, kind, botID, at)
		}); err != nil {
			t.Fatal(err)
		}
		return reloadGroup(t, db, g.ID)
	}
	clearBot := func(reason string) (store.ServiceBotRef, bool, store.Group) {
		t.Helper()
		var was store.ServiceBotRef
		var changed bool
		if err := db.Transaction(func(tx *gorm.DB) error {
			var err error
			was, changed, err = store.ClearServiceBot(ctx, tx, g.ID, reason, at)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return was, changed, reloadGroup(t, db, g.ID)
	}

	if _, changed, row := clearBot("manual"); changed || row.ServiceBotEpoch != 0 || row.ServiceBotKind != "" {
		t.Fatalf("clear of a never-bound group: changed=%v %+v", changed, row)
	}

	x := set(store.ServiceBotKindUser, 7001)
	if x.ServiceBotKind != store.ServiceBotKindUser || x.ServiceBotID == nil || *x.ServiceBotID != 7001 || x.ServiceBotEpoch != 1 {
		t.Fatalf("first set: %+v", x)
	}
	y := set(store.ServiceBotKindUser, 7002)
	if y.ServiceBotEpoch != 2 || *y.ServiceBotID != 7002 {
		t.Fatalf("second set: %+v", y)
	}
	x2 := set(store.ServiceBotKindUser, 7001)
	if x2.ServiceBotEpoch == x.ServiceBotEpoch || x2.ServiceBotEpoch != 3 {
		t.Fatalf("X→Y→X epoch %d, first %d", x2.ServiceBotEpoch, x.ServiceBotEpoch)
	}

	was, changed, row := clearBot("manual")
	if !changed || was != (store.ServiceBotRef{Kind: store.ServiceBotKindUser, BotID: 7001}) {
		t.Fatalf("clear: changed=%v was=%+v", changed, was)
	}
	if row.ServiceBotKind != store.ServiceBotKindNone || row.ServiceBotID != nil || row.ServiceBotEpoch != 4 ||
		row.UnboundReason == nil || *row.UnboundReason != "manual" || row.UnboundAt == nil || !row.UnboundAt.Equal(at) {
		t.Fatalf("after clear: %+v", row)
	}

	if _, changed, row := clearBot("manual"); changed || row.ServiceBotEpoch != 4 {
		t.Fatalf("clear of an unbound group: changed=%v epoch=%d", changed, row.ServiceBotEpoch)
	}

	down := at.Add(-time.Hour)
	if err := db.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumn("service_bot_down_since", down).Error; err != nil {
		t.Fatal(err)
	}
	inst := set(store.ServiceBotKindInstance, 0)
	if inst.ServiceBotKind != store.ServiceBotKindInstance || inst.ServiceBotID != nil || inst.ServiceBotEpoch != 5 ||
		inst.UnboundReason != nil || inst.UnboundAt != nil || inst.ServiceBotDownSince != nil {
		t.Fatalf("set instance: %+v", inst)
	}
	if err := db.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumn("service_bot_down_since", down).Error; err != nil {
		t.Fatal(err)
	}
	was, changed, row = clearBot("group_purged")
	if !changed || was != (store.ServiceBotRef{Kind: store.ServiceBotKindInstance}) || row.ServiceBotDownSince != nil || row.ServiceBotEpoch != 6 {
		t.Fatalf("clear instance: changed=%v was=%+v row=%+v", changed, was, row)
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		return store.SetServiceBot(ctx, tx, g.ID+1000, store.ServiceBotKindInstance, 0, at)
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
	for _, bad := range []struct {
		kind string
		id   int64
	}{{store.ServiceBotKindNone, 0}, {"", 0}, {store.ServiceBotKindUser, 0}} {
		if err := db.Transaction(func(tx *gorm.DB) error {
			return store.SetServiceBot(ctx, tx, g.ID, bad.kind, bad.id, at)
		}); err == nil {
			t.Fatalf("SetServiceBot(%q, %d) accepted", bad.kind, bad.id)
		}
	}
	if row := reloadGroup(t, db, g.ID); row.ServiceBotEpoch != 6 {
		t.Fatalf("rejected sets moved epoch to %d", row.ServiceBotEpoch)
	}
}

func TestSetInstanceBotGrant(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := seedServiceBotGroup(t, db, -7200, store.BotStatusPresent)
	before := reloadGroup(t, db, g.ID)

	yes, no := true, false
	for _, v := range []*bool{&yes, &no, nil} {
		if err := store.SetInstanceBotGrant(ctx, db, g.ID, v); err != nil {
			t.Fatal(err)
		}
		after := reloadGroup(t, db, g.ID)
		if (v == nil) != (after.InstanceBotGrant == nil) || (v != nil && *v != *after.InstanceBotGrant) {
			t.Fatalf("grant %v: got %v", v, after.InstanceBotGrant)
		}
		after.InstanceBotGrant = before.InstanceBotGrant
		if after != before {
			t.Fatalf("other columns changed: before %+v after %+v", before, after)
		}
	}
	if err := store.SetInstanceBotGrant(ctx, db, g.ID+1000, &yes); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
}

func TestCountImplicitInstanceBotGroups(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	at := time.Now().UTC()
	yes, no := true, false

	seedServiceBotGroup(t, db, -7301, store.BotStatusPresent)
	granted := seedServiceBotGroup(t, db, -7302, store.BotStatusPresent)
	denied := seedServiceBotGroup(t, db, -7303, store.BotStatusPresent)
	seedServiceBotGroup(t, db, -7304, store.BotStatusLeft)
	chosen := seedServiceBotGroup(t, db, -7305, store.BotStatusPresent)
	unbound := seedServiceBotGroup(t, db, -7306, store.BotStatusPresent)
	for id, v := range map[int64]*bool{granted.ID: &yes, denied.ID: &no} {
		if err := store.SetInstanceBotGrant(ctx, db, id, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := store.SetServiceBot(ctx, tx, chosen.ID, store.ServiceBotKindInstance, 0, at); err != nil {
			return err
		}
		if err := store.SetServiceBot(ctx, tx, unbound.ID, store.ServiceBotKindInstance, 0, at); err != nil {
			return err
		}
		_, _, err := store.ClearServiceBot(ctx, tx, unbound.ID, "manual", at)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n, err := store.CountImplicitInstanceBotGroups(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("count = %d, want 2", n)
	}
}

func TestPendingSendNodesDefault(t *testing.T) {
	db := testutil.OpenTestDB(t)
	g := seedServiceBotGroup(t, db, -7400, store.BotStatusPresent)
	ctx := context.Background()
	now := time.Now().UTC()
	var v store.BlueprintVersion
	if err := db.Transaction(func(tx *gorm.DB) error {
		f := store.BlueprintFolder{GroupID: g.ID, Name: "f", CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
		if err := store.InsertFolder(ctx, tx, &f); err != nil {
			return err
		}
		b := store.Blueprint{GroupID: g.ID, FolderID: f.ID, Name: "b", Event: store.EventMessage, CurrentVersion: 1, SourceConfig: "{}"}
		if err := store.InsertBlueprint(ctx, tx, &b); err != nil {
			return err
		}
		v = store.BlueprintVersion{BlueprintID: b.ID, GroupID: g.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: now}
		return store.InsertVersion(ctx, tx, &v)
	}); err != nil {
		t.Fatal(err)
	}
	var got store.BlueprintVersion
	if err := db.Take(&got, v.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.PendingSendNodes != "[]" {
		t.Fatalf("pending_send_nodes = %q", got.PendingSendNodes)
	}
}

func TestServiceBotIdleSince(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g1 := seedServiceBotGroup(t, db, -7300, store.BotStatusPresent)
	g2 := seedServiceBotGroup(t, db, -7301, store.BotStatusPresent)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	old := at.Add(-48 * time.Hour)
	for _, id := range []int64{7001, 7002} {
		b := store.UserBot{BotID: id, OwnerTgID: 42, Username: "b", Name: "B", TokenRev: id, TokenState: store.UserBotTokenOK, RegisteredAt: old, IdleSince: &old}
		if err := store.CreateUserBot(ctx, db, &b); err != nil {
			t.Fatal(err)
		}
	}
	idle := func(id int64) *time.Time {
		t.Helper()
		b, err := store.GetUserBot(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		return b.IdleSince
	}
	set := func(g *store.Group, kind string, botID int64, when time.Time) {
		t.Helper()
		if err := db.Transaction(func(tx *gorm.DB) error {
			return store.SetServiceBot(ctx, tx, g.ID, kind, botID, when)
		}); err != nil {
			t.Fatal(err)
		}
	}
	clearBot := func(g *store.Group, when time.Time) {
		t.Helper()
		if err := db.Transaction(func(tx *gorm.DB) error {
			_, _, err := store.ClearServiceBot(ctx, tx, g.ID, "manual", when)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	set(g1, store.ServiceBotKindUser, 7001, at)
	if idle(7001) != nil {
		t.Fatal("selecting the bot left idle_since set")
	}
	set(g2, store.ServiceBotKindUser, 7001, at)

	t1 := at.Add(time.Hour)
	clearBot(g1, t1)
	if idle(7001) != nil {
		t.Fatal("idle_since written while another group still uses the bot")
	}
	t2 := at.Add(2 * time.Hour)
	clearBot(g2, t2)
	if got := idle(7001); got == nil || !got.Equal(t2) {
		t.Fatalf("last unbind idle_since = %v, want %v", got, t2)
	}

	set(g1, store.ServiceBotKindUser, 7001, at)
	t3 := at.Add(3 * time.Hour)
	set(g1, store.ServiceBotKindUser, 7002, t3)
	if got := idle(7001); got == nil || !got.Equal(t3) {
		t.Fatalf("replaced by another user bot: idle_since = %v, want %v", got, t3)
	}
	if idle(7002) != nil {
		t.Fatal("new user bot still idle")
	}

	t4 := at.Add(4 * time.Hour)
	set(g1, store.ServiceBotKindInstance, 0, t4)
	if got := idle(7002); got == nil || !got.Equal(t4) {
		t.Fatalf("replaced by the instance bot: idle_since = %v, want %v", got, t4)
	}

	set(g1, store.ServiceBotKindUser, 7001, at)
	set(g2, store.ServiceBotKindUser, 7001, at)
	set(g1, store.ServiceBotKindUser, 7001, t4)
	if idle(7001) != nil {
		t.Fatal("reselecting the same bot set idle_since")
	}
	set(g1, store.ServiceBotKindInstance, 0, t4)
	if idle(7001) != nil {
		t.Fatal("idle_since written while another group still uses the bot after a swap")
	}
}

func TestUnbindUserBotEverywhere(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	b := store.UserBot{BotID: 7001, OwnerTgID: 42, Username: "b", Name: "B", TokenRev: 1, TokenState: store.UserBotTokenOK, RegisteredAt: at}
	if err := store.CreateUserBot(ctx, db, &b); err != nil {
		t.Fatal(err)
	}
	g1 := seedServiceBotGroup(t, db, -7400, store.BotStatusPresent)
	g2 := seedServiceBotGroup(t, db, -7401, store.BotStatusPresent)
	g3 := seedServiceBotGroup(t, db, -7402, store.BotStatusPresent)
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, g := range []*store.Group{g1, g2} {
			if err := store.SetServiceBot(ctx, tx, g.ID, store.ServiceBotKindUser, 7001, at); err != nil {
				return err
			}
		}
		return store.SetServiceBot(ctx, tx, g3.ID, store.ServiceBotKindUser, 7002, at)
	}); err != nil {
		t.Fatal(err)
	}

	var got []store.Group
	later := at.Add(time.Hour)
	if err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		got, err = store.UnbindUserBotEverywhere(ctx, tx, 7001, "deleted", later)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title == "" {
		t.Fatalf("returned %+v", got)
	}
	for _, g := range []*store.Group{g1, g2} {
		r := reloadGroup(t, db, g.ID)
		if r.ServiceBotKind != store.ServiceBotKindNone || r.ServiceBotEpoch != 2 || *r.UnboundReason != "deleted" {
			t.Fatalf("group %d: %+v", g.ID, r)
		}
	}
	if r := reloadGroup(t, db, g3.ID); r.ServiceBotKind != store.ServiceBotKindUser {
		t.Fatalf("other bot's group touched: %+v", r)
	}
	if bb, _ := store.GetUserBot(ctx, db, 7001); bb.IdleSince == nil || !bb.IdleSince.Equal(later) {
		t.Fatalf("idle_since = %v", bb.IdleSince)
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		changed, err := store.ClearUserServiceBot(ctx, tx, g3.ID, 7001, "grant_off", later)
		if err != nil || changed {
			t.Errorf("clear for another bot: %v %v", changed, err)
		}
		changed, err = store.ClearUserServiceBot(ctx, tx, g3.ID, 7002, "grant_off", later)
		if err != nil || !changed {
			t.Errorf("clear own: %v %v", changed, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

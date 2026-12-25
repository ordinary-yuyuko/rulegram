package store_test

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func TestInsertActionLog(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	g := store.Group{ChatID: -100, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	bpID, ver, msg, tg := int64(7), 3, int64(55), int64(201)
	want := store.ActionLog{
		CreatedAt: now, GroupID: g.ID, Source: store.ActionSourceBlueprint,
		BlueprintID: &bpID, BlueprintName: new("bp"), Version: &ver, NodeID: new("n1"), NodeName: new("mute"),
		TaskID: new("task-1"), Action: "mute", TargetTgID: &tg, TargetName: new("张三"), TgMessageID: &msg,
		Result: store.ActionResultFailed, Reason: new("no_right"), Permission: true, Detail: `{"seconds":60}`,
	}
	in := want
	if err := store.InsertActionLog(ctx, db, &in); err != nil {
		t.Fatal(err)
	}
	var got store.ActionLog
	if err := db.First(&got, in.ID).Error; err != nil {
		t.Fatal(err)
	}
	want.ID = in.ID
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("created_at %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	got.CreatedAt, want.CreatedAt = now, now
	if *got.BlueprintID != *want.BlueprintID || *got.BlueprintName != *want.BlueprintName || *got.Version != *want.Version ||
		*got.NodeID != *want.NodeID || *got.NodeName != *want.NodeName || *got.TaskID != *want.TaskID ||
		got.Action != want.Action || *got.TargetTgID != *want.TargetTgID || *got.TargetName != *want.TargetName ||
		*got.TgMessageID != *want.TgMessageID || got.Result != want.Result || *got.Reason != *want.Reason ||
		got.Permission != want.Permission || got.Detail != want.Detail || got.Source != want.Source || got.GroupID != want.GroupID {
		t.Fatalf("got %+v", got)
	}

	minimal := store.ActionLog{GroupID: g.ID, Source: store.ActionSourceGroupSetting, Action: "delete_service_message", Result: store.ActionResultOK}
	if err := store.InsertActionLog(ctx, db, &minimal); err != nil {
		t.Fatal(err)
	}
	var got2 store.ActionLog
	if err := db.First(&got2, minimal.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got2.Detail != "{}" || got2.BlueprintID != nil || got2.Reason != nil || got2.CreatedAt.IsZero() {
		t.Fatalf("got %+v", got2)
	}

	if err := db.Delete(&g).Error; err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&store.ActionLog{}).Count(&n)
	if n != 0 {
		t.Fatalf("action_logs after group delete = %d", n)
	}
}

func TestListActionLogsAndPermissionFailures(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	g := store.Group{ChatID: -100, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	other := store.Group{ChatID: -200, Title: "o", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	bp := func(id int64, name string) (*int64, *string) { return &id, &name }
	ins := func(gid int64, at time.Time, src string, bpID *int64, bpName *string, action, result, reason string, perm bool) store.ActionLog {
		t.Helper()
		l := store.ActionLog{CreatedAt: at, GroupID: gid, Source: src, BlueprintID: bpID, BlueprintName: bpName,
			Action: action, Result: result, Permission: perm}
		if reason != "" {
			l.Reason = new(reason)
		}
		if err := store.InsertActionLog(ctx, db, &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	b3, oldName := bp(3, "旧名")
	_, newName := bp(3, "广告")
	ins(g.ID, now.Add(-25*time.Hour), store.ActionSourceBlueprint, b3, oldName, "delete_message", "failed", "no_delete_right", true)
	ins(g.ID, now.Add(-3*time.Hour), store.ActionSourceBlueprint, b3, oldName, "delete_message", "failed", "no_delete_right", true)
	ins(g.ID, now.Add(-2*time.Hour), store.ActionSourceBlueprint, b3, oldName, "kick", "ok", "", false)
	last := ins(g.ID, now.Add(-time.Hour), store.ActionSourceBlueprint, b3, newName, "delete_message", "failed", "no_delete_right", true)
	ins(g.ID, now.Add(-time.Hour), store.ActionSourceBlueprint, b3, newName, "kick", "failed", "no_ban_right", true)
	gs := ins(g.ID, now.Add(-30*time.Minute), store.ActionSourceGroupSetting, nil, nil, "delete_service_message", "failed", "no_delete_right", true)
	ins(g.ID, now.Add(-20*time.Minute), store.ActionSourceBlueprint, b3, newName, "kick", "failed", "target_is_admin", false)
	ins(other.ID, now.Add(-time.Hour), store.ActionSourceBlueprint, b3, newName, "delete_message", "failed", "no_delete_right", true)

	rows, total, err := store.ListActionLogs(ctx, db, g.ID, store.ActionLogFilter{}, 0, 100)
	if err != nil || total != 7 || len(rows) != 7 {
		t.Fatalf("all: %d %d %v", total, len(rows), err)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].ID >= rows[i-1].ID {
			t.Fatalf("not id desc: %d then %d", rows[i-1].ID, rows[i].ID)
		}
	}
	rows, total, err = store.ListActionLogs(ctx, db, g.ID, store.ActionLogFilter{Action: "delete_message", Result: "failed"}, 1, 1)
	if err != nil || total != 3 || len(rows) != 1 || rows[0].Action != "delete_message" {
		t.Fatalf("filtered: %d %+v %v", total, rows, err)
	}
	_, total, _ = store.ListActionLogs(ctx, db, g.ID, store.ActionLogFilter{Action: "kick"}, 0, 10)
	if total != 3 {
		t.Fatalf("kick total %d", total)
	}
	_, total, _ = store.ListActionLogs(ctx, db, g.ID, store.ActionLogFilter{Result: "ok"}, 0, 10)
	if total != 1 {
		t.Fatalf("ok total %d", total)
	}

	fs, err := store.PermissionFailures(ctx, db, g.ID, now.Add(-24*time.Hour))
	if err != nil || len(fs) != 3 {
		t.Fatalf("failures: %+v %v", fs, err)
	}
	if f := fs[0]; f.Source != store.ActionSourceGroupSetting || f.BlueprintID != nil || f.Count != 1 || !f.LastAt.Equal(gs.CreatedAt) {
		t.Fatalf("first: %+v", f)
	}
	var del *store.PermissionFailure
	for i := range fs {
		if fs[i].Reason == "no_delete_right" && fs[i].BlueprintID != nil {
			del = &fs[i]
		}
	}
	if del == nil || del.Count != 2 || *del.BlueprintID != 3 || *del.BlueprintName != "广告" || !del.LastAt.Equal(last.CreatedAt) {
		t.Fatalf("delete group: %+v", del)
	}
	fs, err = store.PermissionFailures(ctx, db, g.ID, now.Add(time.Hour))
	if err != nil || len(fs) != 0 {
		t.Fatalf("empty: %+v %v", fs, err)
	}
}

func m8bAddLogs(t *testing.T, db *gorm.DB, gid int64, n int, at func(i int) time.Time) []int64 {
	t.Helper()
	ids := make([]int64, n)
	for i := range n {
		l := store.ActionLog{CreatedAt: at(i), GroupID: gid, Source: store.ActionSourceGroupSetting, Action: "delete_service_message", Result: store.ActionResultOK}
		if err := store.InsertActionLog(context.Background(), db, &l); err != nil {
			t.Fatal(err)
		}
		ids[i] = l.ID
	}
	return ids
}

func m8bLogCount(t *testing.T, db *gorm.DB, gid int64) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&store.ActionLog{}).Where("group_id = ?", gid).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTrimActionLogs(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	same := func(int) time.Time { return base }
	t.Run("#11 NthNewestID", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a, b := newBlueprintGroup(t, db, -100), newBlueprintGroup(t, db, -200)
		ids := m8bAddLogs(t, db, a.ID, 150, same)
		m8bAddLogs(t, db, b.ID, 50, same)
		id, ok, err := store.NthNewestID(ctx, db, store.TrimActionLogs, a.ID, 100)
		if err != nil || !ok || id != ids[50] {
			t.Fatalf("nth = %d %v %v", id, ok, err)
		}
		if _, ok, err := store.NthNewestID(ctx, db, store.TrimActionLogs, b.ID, 100); err != nil || ok {
			t.Fatalf("short ok=%v err=%v", ok, err)
		}
	})
	t.Run("#12 belowID", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a, b := newBlueprintGroup(t, db, -100), newBlueprintGroup(t, db, -200)
		ids := m8bAddLogs(t, db, a.ID, 10, same)
		m8bAddLogs(t, db, b.ID, 10, same)
		n, more := m8bDeleteOldest(t, db, store.TrimActionLogs, a.ID, ids[4], time.Time{}, 500)
		if n != 4 || more || m8bLogCount(t, db, a.ID) != 6 || m8bLogCount(t, db, b.ID) != 10 {
			t.Fatalf("deleted %d more %v", n, more)
		}
	})
	t.Run("#13 before", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := newBlueprintGroup(t, db, -100)
		m8bAddLogs(t, db, a.ID, 8, func(i int) time.Time { return base.Add(time.Duration(i) * time.Hour) })
		n, more := m8bDeleteOldest(t, db, store.TrimActionLogs, a.ID, 0, base.Add(150*time.Minute), 500)
		if n != 3 || more || m8bLogCount(t, db, a.ID) != 5 {
			t.Fatalf("deleted %d more %v", n, more)
		}
	})
	t.Run("#14 limit", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := newBlueprintGroup(t, db, -100)
		ids := m8bAddLogs(t, db, a.ID, 10, same)
		n, more := m8bDeleteOldest(t, db, store.TrimActionLogs, a.ID, ids[8], time.Time{}, 5)
		if n != 5 || !more || m8bLogCount(t, db, a.ID) != 5 {
			t.Fatalf("deleted %d more %v", n, more)
		}
	})
}

func TestActionLogBotColumns(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := store.Group{ChatID: -101, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	bot, owner := int64(7001), int64(42)
	user := store.ActionLog{GroupID: g.ID, Source: store.ActionSourceBlueprint, Action: "ban", Result: store.ActionResultOK, BotID: &bot, BotOwnerTgID: &owner}
	old := store.ActionLog{GroupID: g.ID, Source: store.ActionSourceBlueprint, Action: "ban", Result: store.ActionResultOK}
	for _, l := range []*store.ActionLog{&user, &old} {
		if err := store.InsertActionLog(ctx, db, l); err != nil {
			t.Fatal(err)
		}
	}
	var got store.ActionLog
	if err := db.First(&got, user.ID).Error; err != nil || got.BotID == nil || *got.BotID != bot || got.BotOwnerTgID == nil || *got.BotOwnerTgID != owner {
		t.Fatalf("user bot row %+v %v", got, err)
	}
	got = store.ActionLog{}
	if err := db.First(&got, old.ID).Error; err != nil || got.BotID != nil || got.BotOwnerTgID != nil {
		t.Fatalf("row without bot %+v %v", got, err)
	}
}

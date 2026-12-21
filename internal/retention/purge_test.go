package retention

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

var pNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func tp(t time.Time) *time.Time { return &t }

func TestPurgeDue(t *testing.T) {
	h := time.Hour
	cases := []struct {
		name  string
		g     GroupState
		after time.Duration
		want  bool
	}{
		{"present with old left_at", GroupState{store.BotStatusPresent, tp(pNow.Add(-100 * h)), nil}, h, false},
		{"left, not due", GroupState{store.BotStatusLeft, tp(pNow.Add(-30 * time.Minute)), nil}, h, false},
		{"due", GroupState{store.BotStatusLeft, tp(pNow.Add(-2 * h)), nil}, h, true},
		{"due, purged after leaving", GroupState{store.BotStatusLeft, tp(pNow.Add(-2 * h)), tp(pNow.Add(-h))}, h, false},
		{"due, purged before leaving", GroupState{store.BotStatusLeft, tp(pNow.Add(-2 * h)), tp(pNow.Add(-3 * h))}, h, true},
		{"after_left 0", GroupState{store.BotStatusLeft, tp(pNow.Add(-1000 * h)), nil}, 0, false},
		{"left without left_at", GroupState{store.BotStatusLeft, nil, nil}, h, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := purgeDue(c.g, c.after, pNow); got != c.want {
				t.Fatalf("purgeDue = %v", got)
			}
		})
	}
}

func TestPurgeAt(t *testing.T) {
	left := pNow.Add(-2 * time.Hour)
	on := New(Options{AfterLeft: time.Hour})
	off := New(Options{})
	if got := on.PurgeAt(store.BotStatusLeft, &left, nil); got == nil || !got.Equal(left.Add(time.Hour)) {
		t.Fatalf("due: %v", got)
	}
	if got := on.PurgeAt(store.BotStatusLeft, &left, tp(left.Add(-time.Hour))); got == nil {
		t.Fatal("purged before leaving: nil")
	}
	for name, got := range map[string]*time.Time{
		"off":     off.PurgeAt(store.BotStatusLeft, &left, nil),
		"present": on.PurgeAt(store.BotStatusPresent, &left, nil),
		"no left": on.PurgeAt(store.BotStatusLeft, nil, nil),
		"purged":  on.PurgeAt(store.BotStatusLeft, &left, tp(left.Add(time.Minute))),
	} {
		if got != nil {
			t.Errorf("%s: %v", name, got)
		}
	}
}

type pEnv struct {
	db  *gorm.DB
	mr  *miniredis.Miniredis
	kv  *kv.Store
	log *bytes.Buffer
	s   *Service
	now time.Time
}

func pSetup(t *testing.T, afterLeft time.Duration) *pEnv {
	t.Helper()
	e := &pEnv{db: testdb.Open(t), mr: miniredis.RunT(t), log: &bytes.Buffer{}, now: pNow}
	rc := redis.NewClient(&redis.Options{Addr: e.mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	e.kv = kv.NewStore(rc)
	e.s = New(Options{DB: e.db, KV: e.kv, Log: slog.New(slog.NewTextHandler(e.log, nil)), AfterLeft: afterLeft,
		Clock: func() time.Time { return e.now }, DayBefore: func(now time.Time, days int) time.Time { return now.AddDate(0, 0, -days) }})
	if err := e.s.SetInstance(context.Background(), Limits{Unlimited, Unlimited}, Unlimited, 1); err != nil {
		t.Fatal(err)
	}
	return e
}

type pGroup struct {
	id, chat, bp, folder, vid int64
}

func (e *pEnv) group(t *testing.T, chat int64, leftAgo time.Duration, records int) pGroup {
	t.Helper()
	ctx := context.Background()
	g := &store.Group{ChatID: chat, Title: "g", Type: "supergroup", BotStatus: store.BotStatusLeft, JoinedAt: pNow.Add(-1000 * time.Hour), LeftAt: tp(e.now.Add(-leftAgo))}
	if err := store.CreateGroup(ctx, e.db, g); err != nil {
		t.Fatal(err)
	}
	pg := pGroup{id: g.ID, chat: chat}
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		f := &store.BlueprintFolder{GroupID: g.ID, Name: "f", CreatedBy: 1, CreatedAt: pNow, UpdatedAt: pNow}
		if err := store.InsertFolder(ctx, tx, f); err != nil {
			return err
		}
		b := &store.Blueprint{GroupID: g.ID, FolderID: f.ID, Name: "bp", Event: store.EventMessage, CurrentVersion: 1, SourceConfig: "{}"}
		if err := store.InsertBlueprint(ctx, tx, b); err != nil {
			return err
		}
		v := &store.BlueprintVersion{BlueprintID: b.ID, GroupID: g.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: pNow}
		if err := store.InsertVersion(ctx, tx, v); err != nil {
			return err
		}
		pg.bp, pg.folder, pg.vid = b.ID, f.ID, v.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.records(t, pg, pg.id, records)
	logs := []store.ActionLog{{CreatedAt: pNow, GroupID: g.ID, Source: store.ActionSourceGroupSetting, Action: "delete_service_message", Result: store.ActionResultOK, Detail: "{}"}}
	if err := e.db.Omit(clause.Associations).Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	return pg
}

func (e *pEnv) records(t *testing.T, g pGroup, gid int64, n int) {
	t.Helper()
	if n == 0 {
		return
	}
	rows := make([]store.ExecutionRecord, n)
	for i := range rows {
		rows[i] = store.ExecutionRecord{CreatedAt: pNow, GroupID: gid, BlueprintID: g.bp, BlueprintName: "bp", VersionID: g.vid,
			Event: store.EventMessage, Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	}
	if err := e.db.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *pEnv) n(t *testing.T, model any, gid int64) int64 {
	t.Helper()
	var n int64
	if err := e.db.Model(model).Where("group_id = ?", gid).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *pEnv) purged(t *testing.T, gid int64) *time.Time {
	t.Helper()
	g, err := store.GetGroup(context.Background(), e.db, gid)
	if err != nil {
		t.Fatal(err)
	}
	return g.PurgedAt
}

func (e *pEnv) wantPurged(t *testing.T, g pGroup) {
	t.Helper()
	if e.n(t, &store.Blueprint{}, g.id) != 0 || e.n(t, &store.ExecutionRecord{}, g.id) != 0 || e.n(t, &store.BlueprintFolder{}, g.id) != 0 || e.purged(t, g.id) == nil {
		t.Fatalf("group %d not purged", g.id)
	}
}

func (e *pEnv) wantIntact(t *testing.T, g pGroup) {
	t.Helper()
	if e.n(t, &store.Blueprint{}, g.id) != 1 || e.n(t, &store.BlueprintFolder{}, g.id) != 1 || e.purged(t, g.id) != nil {
		t.Fatalf("group %d touched", g.id)
	}
}

func TestSweepPurge(t *testing.T) {
	ctx := context.Background()
	t.Run("#9 after_left 0", func(t *testing.T) {
		e := pSetup(t, 0)
		g := e.group(t, -1, 365*24*time.Hour, 3)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantIntact(t, g)
		if e.n(t, &store.ExecutionRecord{}, g.id) != 3 {
			t.Fatal("records deleted")
		}
	})
	t.Run("#10 due", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 2*time.Hour, 3)
		if _, err := e.kv.SetNX(ctx, kv.QuotaFailKey(g.bp), time.Hour); err != nil {
			t.Fatal(err)
		}
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantPurged(t, g)
		if e.mr.Exists(kv.QuotaFailKey(g.bp)) {
			t.Fatal("valkey keys left")
		}
		if !strings.Contains(e.log.String(), "group data purged") {
			t.Fatalf("log = %s", e.log)
		}
	})
	t.Run("#11 not due", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 30*time.Minute, 3)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantIntact(t, g)
	})
	t.Run("#12 more than one round", func(t *testing.T) {
		old := purgeMaxBatches
		purgeMaxBatches = 2
		t.Cleanup(func() { purgeMaxBatches = old })
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 2*time.Hour, 1200)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if n := e.n(t, &store.ExecutionRecord{}, g.id); n != 200 {
			t.Fatalf("records after first round %d", n)
		}
		e.wantIntact(t, g)
		for range 3 {
			if err := e.s.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
		}
		e.wantPurged(t, g)
	})
	t.Run("#13 bot returns before the last transaction", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 2*time.Hour, 3)
		beforePurgeFinal = func(gid int64) {
			e.db.Model(&store.Group{}).Where("id = ?", gid).Updates(map[string]any{"bot_status": store.BotStatusPresent, "left_at": nil})
		}
		t.Cleanup(func() { beforePurgeFinal = nil })
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantIntact(t, g)
	})
	t.Run("#14 #15 purged, back, left again", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 2*time.Hour, 3)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		first := e.purged(t, g.id)
		e.log.Reset()
		e.now = e.now.Add(time.Minute)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(e.log.String(), "group data purged") || !e.purged(t, g.id).Equal(*first) {
			t.Fatal("#14 purged twice")
		}
		e.now = e.now.Add(3 * time.Hour)
		e.db.Model(&store.Group{}).Where("id = ?", g.id).Updates(map[string]any{"bot_status": store.BotStatusLeft, "left_at": e.now.Add(-2 * time.Hour)})
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if p := e.purged(t, g.id); p == nil || !p.After(*first) {
			t.Fatalf("#15 purged_at %v, first %v", p, first)
		}
	})
	t.Run("#16 valkey down", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 2*time.Hour, 3)
		e.mr.Close()
		_ = e.s.Sweep(ctx)
		e.wantPurged(t, g)
	})
	t.Run("#17 first group fails", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		bad := e.group(t, -1, 2*time.Hour, 0)
		good := e.group(t, -2, 2*time.Hour, 3)
		pinned := e.group(t, -3, 0, 0)
		e.db.Model(&store.Group{}).Where("id = ?", pinned.id).Updates(map[string]any{"bot_status": store.BotStatusPresent, "left_at": nil})
		e.records(t, bad, pinned.id, 1)
		if err := e.s.Sweep(ctx); err == nil {
			t.Fatal("want error")
		}
		e.wantPurged(t, good)
		if e.purged(t, bad.id) != nil {
			t.Fatal("bad group marked purged")
		}
	})
	t.Run("#18 returned before this milestone", func(t *testing.T) {
		e := pSetup(t, time.Hour)
		g := e.group(t, -1, 1000*time.Hour, 3)
		e.db.Model(&store.Group{}).Where("id = ?", g.id).Update("bot_status", store.BotStatusPresent)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantIntact(t, g)
	})
}

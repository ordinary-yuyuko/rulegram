package retention

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/rulegram/internal/groupkv"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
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

type pKV struct {
	*pEnv
	db2 *gorm.DB
	gkv *groupkv.Service
}

func pKVSetup(t *testing.T) *pKV {
	t.Helper()
	db, db2 := testdb.OpenPair(t)
	if db.Dialector.Name() == "sqlite" {
		db2 = db
	}
	e := &pEnv{db: db, mr: miniredis.RunT(t), log: &bytes.Buffer{}, now: pNow}
	rc := redis.NewClient(&redis.Options{Addr: e.mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	e.kv = kv.NewStore(rc)
	clock := func() time.Time { return e.now }
	e.s = New(Options{DB: db, KV: e.kv, Log: slog.New(slog.NewTextHandler(e.log, nil)), AfterLeft: time.Hour, Clock: clock,
		GroupKV:   groupkv.New(groupkv.Options{DB: db, Clock: clock}),
		DayBefore: func(now time.Time, days int) time.Time { return now.AddDate(0, 0, -days) }})
	if err := e.s.SetInstance(context.Background(), Limits{Unlimited, Unlimited}, Unlimited, 1); err != nil {
		t.Fatal(err)
	}
	return &pKV{pEnv: e, db2: db2, gkv: groupkv.New(groupkv.Options{DB: db2, Clock: clock})}
}

func (e *pKV) fill(t *testing.T, gid int64) {
	t.Helper()
	keys := make([]store.GroupKVKey, 0, 1750)
	var members []store.GroupKVItem
	for i := range 1000 {
		keys = append(keys, store.GroupKVKey{GroupID: gid, Name: fmt.Appendf(nil, "s%04d", i), Type: "string", Value: []byte("v"), Items: 1})
	}
	for i := range 750 {
		name := fmt.Appendf(nil, "t%04d", i)
		keys = append(keys, store.GroupKVKey{GroupID: gid, Name: name, Type: "set", Items: 4})
		for j := range 4 {
			f := fmt.Appendf(nil, "m%d", j)
			members = append(members, store.GroupKVItem{GroupID: gid, Name: name, Field: f, FieldHash: store.GroupKVFieldHash(f)})
		}
	}
	if err := e.db.Create(&store.GroupKVStats{GroupID: gid, Items: 4000, Rev: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Omit(clause.Associations).CreateInBatches(keys, 500).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Omit(clause.Associations).CreateInBatches(members, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *pKV) kvRows(t *testing.T, gid int64) (keys, members, stats, items int64) {
	t.Helper()
	keys, members, stats = e.n(t, &store.GroupKVKey{}, gid), e.n(t, &store.GroupKVItem{}, gid), e.n(t, &store.GroupKVStats{}, gid)
	if err := e.db.Model(&store.GroupKVStats{}).Select("COALESCE(SUM(items), 0)").Where("group_id = ?", gid).Scan(&items).Error; err != nil {
		t.Fatal(err)
	}
	return
}

func (e *pKV) exec(ctx context.Context, gid int64, line string, write bool) error {
	cmd, issues := groupkv.Parse(line, write)
	if len(issues) != 0 {
		return fmt.Errorf("%q: %+v", line, issues)
	}
	args := make([][]byte, len(cmd.Args))
	for i, a := range cmd.Args {
		args[i] = []byte(a.Text)
	}
	_, err := e.gkv.Exec(ctx, groupkv.Request{GroupID: gid, Cmd: cmd, Args: args})
	return err
}

func pIntp(v int) *int { return &v }

func TestPurgeGroupKV(t *testing.T) {
	ctx := context.Background()
	t.Run("#45 4000 items", func(t *testing.T) {
		e := pKVSetup(t)
		g := e.group(t, -1, 2*time.Hour, 3)
		if err := store.SetGroupKVSettings(ctx, e.db, g.id, pIntp(5000), pIntp(7), pIntp(9), false); err != nil {
			t.Fatal(err)
		}
		e.fill(t, g.id)
		other := e.group(t, -2, 0, 0)
		e.db.Model(&store.Group{}).Where("id = ?", other.id).Updates(map[string]any{"bot_status": store.BotStatusPresent, "left_at": nil})

		tctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		stop := make(chan struct{})
		otherDone := make(chan error, 1)
		go func() {
			for {
				select {
				case <-stop:
					otherDone <- nil
					return
				default:
				}
				if err := e.exec(tctx, other.id, "INCR n", true); err != nil {
					otherDone <- err
					return
				}
				if err := e.exec(tctx, other.id, "GET n", false); err != nil {
					otherDone <- err
					return
				}
			}
		}()
		writeDone := make(chan error, 1)
		go func() { writeDone <- e.exec(tctx, g.id, "SET late 1", true) }()
		sweepErr := e.s.Sweep(tctx)
		close(stop)
		if err := <-writeDone; err != nil {
			t.Fatalf("write on purged group: %v", err)
		}
		if err := <-otherDone; err != nil {
			t.Fatalf("other group: %v", err)
		}
		if sweepErr != nil {
			t.Fatal(sweepErr, e.log.String())
		}
		e.wantPurged(t, g)
		keys, members, stats, items := e.kvRows(t, g.id)
		if members != 0 || !(keys == 0 && stats == 0 || keys == 1 && stats == 1 && items == 1) {
			t.Fatalf("left keys %d members %d stats %d items %d", keys, members, stats, items)
		}
		got, err := store.GetGroup(ctx, e.db, g.id)
		if err != nil {
			t.Fatal(err)
		}
		if got.KVItemLimit == nil || *got.KVItemLimit != 5000 || got.KVRate == nil || *got.KVRate != 7 || got.KVBurst == nil || *got.KVBurst != 9 || got.KVDisabled {
			t.Fatalf("group kv settings changed: %+v", got)
		}
		if k, _, _, _ := e.kvRows(t, other.id); k != 1 {
			t.Fatalf("other group keys %d", k)
		}
	})
	t.Run("#45 rows gone", func(t *testing.T) {
		e := pKVSetup(t)
		g := e.group(t, -1, 2*time.Hour, 3)
		e.fill(t, g.id)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantPurged(t, g)
		if k, m, s, _ := e.kvRows(t, g.id); k != 0 || m != 0 || s != 0 {
			t.Fatalf("keys %d members %d stats %d", k, m, s)
		}
	})
	t.Run("shares the batch cap", func(t *testing.T) {
		old := purgeMaxBatches
		purgeMaxBatches = 4
		t.Cleanup(func() { purgeMaxBatches = old })
		e := pKVSetup(t)
		g := e.group(t, -1, 2*time.Hour, 0)
		e.fill(t, g.id)
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if k, m, s, items := e.kvRows(t, g.id); k != 750 || m != 3000 || s != 1 || items != 3000 {
			t.Fatalf("after first round keys %d members %d stats %d items %d", k, m, s, items)
		}
		e.wantIntact(t, g)
		for range 2 {
			if err := e.s.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
		}
		e.wantPurged(t, g)
		if k, m, s, _ := e.kvRows(t, g.id); k != 0 || m != 0 || s != 0 {
			t.Fatalf("keys %d members %d stats %d", k, m, s)
		}
	})
	t.Run("bot returns between batches", func(t *testing.T) {
		e := pKVSetup(t)
		g := e.group(t, -1, 2*time.Hour, 0)
		e.fill(t, g.id)
		flipped := false
		if err := e.db.Callback().Delete().After("gorm:delete").Register("test:return", func(d *gorm.DB) {
			if flipped || d.Error != nil || d.Statement.Table != "group_kv_keys" {
				return
			}
			flipped = true
			d.Session(&gorm.Session{NewDB: true}).Exec("UPDATE groups SET bot_status = ?, left_at = NULL WHERE id = ?", store.BotStatusPresent, g.id)
		}); err != nil {
			t.Fatal(err)
		}
		if err := e.s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if k, _, s, items := e.kvRows(t, g.id); k != 1250 || s != 1 || items != 4000-500 {
			t.Fatalf("keys %d stats %d items %d", k, s, items)
		}
		e.wantIntact(t, g)
	})
}

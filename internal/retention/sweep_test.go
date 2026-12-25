package retention_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

var m8bNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

type m8bSweep struct {
	db    *gorm.DB
	mr    *miniredis.Miniredis
	mu    sync.Mutex
	gcs   []int64
	gcErr func(int64) error
	o     retention.Options
}

func m8bNewSweep(t *testing.T) *m8bSweep {
	t.Helper()
	e := &m8bSweep{db: testdb.Open(t), mr: miniredis.RunT(t)}
	rc := redis.NewClient(&redis.Options{Addr: e.mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	e.o = retention.Options{DB: e.db, KV: kv.NewStore(rc), Clock: func() time.Time { return m8bNow },
		GC: func(_ context.Context, gid int64) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.gcs = append(e.gcs, gid)
			if e.gcErr != nil {
				return e.gcErr(gid)
			}
			return nil
		},
		DayBefore: func(now time.Time, days int) time.Time {
			y, m, d := now.UTC().Date()
			return time.Date(y, m, d-days, 0, 0, 0, 0, time.UTC)
		}}
	return e
}

func (e *m8bSweep) svc() *retention.Service { return retention.New(e.o) }

type m8bG struct {
	id, vid int64
}

func (e *m8bSweep) group(t *testing.T, chatID int64) m8bG {
	t.Helper()
	ctx := context.Background()
	g := &store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: m8bNow}
	if err := store.CreateGroup(ctx, e.db, g); err != nil {
		t.Fatal(err)
	}
	var vid int64
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		f := &store.BlueprintFolder{GroupID: g.ID, Name: "f", CreatedBy: 1, CreatedAt: m8bNow, UpdatedAt: m8bNow}
		if err := store.InsertFolder(ctx, tx, f); err != nil {
			return err
		}
		b := &store.Blueprint{GroupID: g.ID, FolderID: f.ID, Name: "bp", Event: store.EventMessage, CurrentVersion: 1, SourceConfig: "{}"}
		if err := store.InsertBlueprint(ctx, tx, b); err != nil {
			return err
		}
		v := &store.BlueprintVersion{BlueprintID: b.ID, GroupID: g.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: m8bNow}
		if err := store.InsertVersion(ctx, tx, v); err != nil {
			return err
		}
		vid = v.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return m8bG{g.ID, vid}
}

func (e *m8bSweep) records(t *testing.T, g m8bG, n int, at func(i int) time.Time) {
	t.Helper()
	rows := make([]store.ExecutionRecord, n)
	for i := range rows {
		rows[i] = store.ExecutionRecord{CreatedAt: at(i), GroupID: g.id, BlueprintID: 1, BlueprintName: "bp", VersionID: g.vid,
			Event: store.EventMessage, Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	}
	if err := e.db.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *m8bSweep) logs(t *testing.T, g m8bG, n int, at func(i int) time.Time) {
	t.Helper()
	rows := make([]store.ActionLog, n)
	for i := range rows {
		rows[i] = store.ActionLog{CreatedAt: at(i), GroupID: g.id, Source: store.ActionSourceGroupSetting, Action: "delete_service_message",
			Result: store.ActionResultOK, Detail: "{}"}
	}
	if err := e.db.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *m8bSweep) count(t *testing.T, model any, gid int64) int64 {
	t.Helper()
	var n int64
	if err := e.db.Model(model).Where("group_id = ?", gid).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func recent(int) time.Time { return m8bNow.Add(-time.Minute) }

func TestSweepRecords(t *testing.T) {
	ctx := context.Background()
	t.Run("#19 count cap", func(t *testing.T) {
		e := m8bNewSweep(t)
		g := e.group(t, -100)
		e.records(t, g, 150, recent)
		e.logs(t, g, 120, recent)
		var maxRec int64
		e.db.Model(&store.ExecutionRecord{}).Select("MAX(id)").Scan(&maxRec)
		s := e.svc()
		if err := s.SetException(ctx, g.id, retention.Limits{100, unl}); err != nil {
			t.Fatal(err)
		}
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.ExecutionRecord{}, g.id); n != 100 {
			t.Fatalf("records %d", n)
		}
		var minRec int64
		e.db.Model(&store.ExecutionRecord{}).Select("MIN(id)").Scan(&minRec)
		if minRec != maxRec-99 {
			t.Fatalf("oldest kept %d, newest %d", minRec, maxRec)
		}
		if n := e.count(t, &store.ActionLog{}, g.id); n != 100 {
			t.Fatalf("logs %d", n)
		}
	})
	t.Run("#20 days", func(t *testing.T) {
		e := m8bNewSweep(t)
		g := e.group(t, -100)
		old := func(int) time.Time { return m8bNow.Add(-48 * time.Hour) }
		e.records(t, g, 10, old)
		e.records(t, g, 10, recent)
		e.logs(t, g, 10, old)
		e.logs(t, g, 10, recent)
		s := e.svc()
		if err := s.SetException(ctx, g.id, retention.Limits{unl, 1}); err != nil {
			t.Fatal(err)
		}
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if e.count(t, &store.ExecutionRecord{}, g.id) != 10 || e.count(t, &store.ActionLog{}, g.id) != 10 {
			t.Fatal("old half not deleted")
		}
	})
	t.Run("#21 #23 unlimited and GC", func(t *testing.T) {
		e := m8bNewSweep(t)
		free := e.group(t, -100)
		capped := e.group(t, -200)
		idle := e.group(t, -300)
		for _, g := range []m8bG{free, capped, idle} {
			e.records(t, g, 20, recent)
		}
		s := e.svc()
		_ = s.SetException(ctx, free.id, retention.Limits{unl, unl})
		_ = s.SetException(ctx, capped.id, retention.Limits{5, unl})
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if e.count(t, &store.ExecutionRecord{}, free.id) != 20 || e.count(t, &store.ExecutionRecord{}, idle.id) != 20 {
			t.Fatal("unexpected delete")
		}
		if e.count(t, &store.ExecutionRecord{}, capped.id) != 5 {
			t.Fatal("capped not trimmed")
		}
		if len(e.gcs) != 1 || e.gcs[0] != capped.id {
			t.Fatalf("gc calls %v", e.gcs)
		}
	})
	t.Run("#22 batch cap", func(t *testing.T) {
		e := m8bNewSweep(t)
		big := e.group(t, -100)
		small := e.group(t, -200)
		e.records(t, big, 10_100, recent)
		e.records(t, small, 20, recent)
		s := e.svc()
		_ = s.SetException(ctx, big.id, retention.Limits{50, unl})
		_ = s.SetException(ctx, small.id, retention.Limits{10, unl})
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.ExecutionRecord{}, big.id); n != 100 {
			t.Fatalf("big left %d, want 100", n)
		}
		if n := e.count(t, &store.ExecutionRecord{}, small.id); n != 10 {
			t.Fatalf("small left %d", n)
		}
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.ExecutionRecord{}, big.id); n != 50 {
			t.Fatalf("big after second round %d", n)
		}
	})
	t.Run("#24 group error", func(t *testing.T) {
		e := m8bNewSweep(t)
		a := e.group(t, -100)
		b := e.group(t, -200)
		e.records(t, a, 20, recent)
		e.records(t, b, 20, recent)
		e.gcErr = func(gid int64) error {
			if gid == a.id {
				return errors.New("boom")
			}
			return nil
		}
		s := e.svc()
		_ = s.SetException(ctx, a.id, retention.Limits{5, unl})
		_ = s.SetException(ctx, b.id, retention.Limits{5, unl})
		if err := s.Sweep(ctx); err == nil {
			t.Fatal("want error")
		}
		if e.count(t, &store.ExecutionRecord{}, b.id) != 5 || len(e.gcs) != 2 {
			t.Fatalf("b not handled, gcs %v", e.gcs)
		}
	})
}

func TestJob(t *testing.T) {
	ctx := context.Background()
	e := m8bNewSweep(t)
	g := e.group(t, -100)
	e.records(t, g, 20, recent)
	s := e.svc()
	_ = s.SetException(ctx, g.id, retention.Limits{5, unl})
	j := s.Job()
	if j.Name != "retention-sweep" || j.Every != 10*time.Minute {
		t.Fatalf("job %s %v", j.Name, j.Every)
	}
	t.Run("#27 taken", func(t *testing.T) {
		if err := e.mr.Set(kv.RetentionSweepKey(), ""); err != nil {
			t.Fatal(err)
		}
		if err := j.Run(ctx); err != nil {
			t.Fatal(err)
		}
		if e.count(t, &store.ExecutionRecord{}, g.id) != 20 {
			t.Fatal("swept while taken")
		}
		e.mr.Del(kv.RetentionSweepKey())
	})
	t.Run("#28 acquired", func(t *testing.T) {
		if err := j.Run(ctx); err != nil {
			t.Fatal(err)
		}
		if e.count(t, &store.ExecutionRecord{}, g.id) != 5 {
			t.Fatal("not swept")
		}
		if !e.mr.Exists(kv.RetentionSweepKey()) {
			t.Fatal("key released")
		}
		if ttl := e.mr.TTL(kv.RetentionSweepKey()); ttl <= 0 || ttl > 9*time.Minute {
			t.Fatalf("ttl %v", ttl)
		}
	})
}

func (e *m8bSweep) usage(t *testing.T, at time.Time, n int) {
	t.Helper()
	rows := make([]store.UsageRecord, n)
	for i := range rows {
		rows[i] = store.UsageRecord{At: at, GroupID: 1, LLMUpstreamKind: store.LLMUpstreamKindPlatform, LLMUpstreamID: 1,
			RequestedModel: "m", KeyType: "platform", Outcome: store.OutcomeOK, Source: "blueprint"}
	}
	if err := e.db.CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *m8bSweep) usageCount(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := e.db.Model(&store.UsageRecord{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSweepUsage(t *testing.T) {
	ctx := context.Background()
	day := func(n int) time.Time { return m8bNow.AddDate(0, 0, -n) }
	t.Run("#25 keep 40 days", func(t *testing.T) {
		e := m8bNewSweep(t)
		s := e.svc()
		if err := s.SetInstance(ctx, retention.Limits{10000, 90}, 40, 1); err != nil {
			t.Fatal(err)
		}
		e.usage(t, day(39), 1)
		e.usage(t, day(41), 1)
		e.usage(t, day(43), 1)
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		var ats []time.Time
		e.db.Model(&store.UsageRecord{}).Order("at").Pluck("at", &ats)
		if len(ats) != 2 || !ats[0].Equal(day(41)) {
			t.Fatalf("left %v", ats)
		}
	})
	t.Run("#26 unlimited", func(t *testing.T) {
		e := m8bNewSweep(t)
		s := e.svc()
		if err := s.SetInstance(ctx, retention.Limits{10000, 90}, unl, 1); err != nil {
			t.Fatal(err)
		}
		e.usage(t, day(4000), 3)
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if e.usageCount(t) != 3 {
			t.Fatal("deleted under unlimited")
		}
	})
	t.Run("batches", func(t *testing.T) {
		e := m8bNewSweep(t)
		var maxBatch int
		e.db.Callback().Delete().After("gorm:delete").Register("m8b:count", func(d *gorm.DB) {
			if d.Statement.Table == "usage_records" && int(d.RowsAffected) > maxBatch {
				maxBatch = int(d.RowsAffected)
			}
		})
		s := e.svc()
		e.usage(t, day(200), 1001)
		e.usage(t, day(1), 1)
		if err := s.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if e.usageCount(t) != 1 || maxBatch != 1000 {
			t.Fatalf("left %d, biggest batch %d", e.usageCount(t), maxBatch)
		}
	})
	t.Run("#29 usage fails, records still swept", func(t *testing.T) {
		e := m8bNewSweep(t)
		g := e.group(t, -100)
		e.records(t, g, 20, recent)
		s := e.svc()
		_ = s.SetException(ctx, g.id, retention.Limits{5, unl})
		if err := e.db.Migrator().DropTable(&store.UsageRecord{}); err != nil {
			t.Fatal(err)
		}
		if err := s.Sweep(ctx); err == nil {
			t.Fatal("want error")
		}
		if e.count(t, &store.ExecutionRecord{}, g.id) != 5 {
			t.Fatal("records not swept")
		}
	})
}

func TestSweepPurgeRunsWhenUsageFails(t *testing.T) {
	ctx := context.Background()
	e := m8bNewSweep(t)
	e.o.AfterLeft = time.Hour
	g := e.group(t, -100)
	e.db.Model(&store.Group{}).Where("id = ?", g.id).Updates(map[string]any{"bot_status": store.BotStatusLeft, "left_at": m8bNow.Add(-2 * time.Hour)})
	if err := e.db.Migrator().DropTable(&store.UsageRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc().Sweep(ctx); err == nil {
		t.Fatal("want error")
	}
	var bps int64
	e.db.Model(&store.Blueprint{}).Where("group_id = ?", g.id).Count(&bps)
	if bps != 0 {
		t.Fatal("③ did not run")
	}
}

func (e *m8bSweep) kvKeys(t *testing.T, g m8bG, expires ...*time.Time) {
	t.Helper()
	if err := e.db.Create(&store.GroupKVStats{GroupID: g.id, Items: int64(len(expires)), Rev: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for i, at := range expires {
		k := store.GroupKVKey{GroupID: g.id, Name: []byte{'k', byte('a' + i)}, Type: "string", Value: []byte("v"), Items: 1, ExpiresAt: at}
		if err := e.db.Omit(clause.Associations).Create(&k).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestSweepGroupKV(t *testing.T) {
	ctx := context.Background()
	past, future := m8bNow.Add(-time.Second), m8bNow.Add(time.Hour)
	t.Run("fourth pass", func(t *testing.T) {
		e := m8bNewSweep(t)
		g := e.group(t, -100)
		e.kvKeys(t, g, &past, &future, nil)
		e.o.GroupKV = groupkv.New(groupkv.Options{DB: e.db, Clock: func() time.Time { return m8bNow }})
		if err := e.svc().Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.GroupKVKey{}, g.id); n != 2 {
			t.Fatalf("keys %d", n)
		}
	})
	t.Run("failure only logged", func(t *testing.T) {
		e := m8bNewSweep(t)
		g := e.group(t, -100)
		e.records(t, g, 20, recent)
		e.kvKeys(t, g, &past)
		broken := testdb.Open(t)
		if sqlDB, err := broken.DB(); err == nil {
			_ = sqlDB.Close()
		}
		var buf bytes.Buffer
		e.o.Log = slog.New(slog.NewTextHandler(&buf, nil))
		e.o.GroupKV = groupkv.New(groupkv.Options{DB: broken, Clock: func() time.Time { return m8bNow }})
		s := e.svc()
		if err := s.SetException(ctx, g.id, retention.Limits{5, unl}); err != nil {
			t.Fatal(err)
		}
		if err := s.Sweep(ctx); err == nil {
			t.Fatal("want error")
		}
		if n := e.count(t, &store.ExecutionRecord{}, g.id); n != 5 {
			t.Fatalf("records %d", n)
		}
		if !strings.Contains(buf.String(), "retention sweep failed") || !strings.Contains(buf.String(), "group kv") {
			t.Fatalf("log = %s", buf.String())
		}
	})
	t.Run("nil service skipped", func(t *testing.T) {
		e := m8bNewSweep(t)
		g := e.group(t, -100)
		e.kvKeys(t, g, &past)
		if err := e.svc().Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.GroupKVKey{}, g.id); n != 1 {
			t.Fatalf("keys %d", n)
		}
	})
}

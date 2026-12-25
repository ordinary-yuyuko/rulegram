package retention_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

func m8bSetup(t *testing.T) (*gorm.DB, *retention.Service, int64) {
	t.Helper()
	db := testdb.Open(t)
	now := time.Now().UTC()
	g := &store.Group{ChatID: -100, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	if err := store.CreateGroup(context.Background(), db, g); err != nil {
		t.Fatal(err)
	}
	return db, retention.New(retention.Options{DB: db}), g.ID
}

func m8bGroup(t *testing.T, db *gorm.DB, id int64) *store.Group {
	t.Helper()
	g, err := store.GetGroup(context.Background(), db, id)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func m8bWantField(t *testing.T, err error, field string) {
	t.Helper()
	var oe *retention.OpError
	if !errors.As(err, &oe) || oe.Reason != "invalid_input" {
		t.Fatalf("err = %v, want invalid_input", err)
	}
	for _, f := range oe.Fields {
		if f.Field == field && f.Code == "out_of_range" {
			return
		}
	}
	t.Fatalf("fields = %+v, want %s out_of_range", oe.Fields, field)
}

func TestSetOwn(t *testing.T) {
	ctx := context.Background()
	t.Run("#3 cap 500", func(t *testing.T) {
		db, s, gid := m8bSetup(t)
		if err := s.SetException(ctx, gid, retention.Limits{500, unl}); err != nil {
			t.Fatal(err)
		}
		m8bWantField(t, s.SetOwn(ctx, gid, retention.Own{Records: new(1000)}), "records")
		if err := s.SetOwn(ctx, gid, retention.Own{Records: new(200)}); err != nil {
			t.Fatal(err)
		}
		e, err := s.Group(ctx, gid)
		if err != nil || e.Records != 200 {
			t.Fatalf("effective %+v %v", e, err)
		}
		if err := s.SetOwn(ctx, gid, retention.Own{}); err != nil {
			t.Fatal(err)
		}
		if g := m8bGroup(t, db, gid); g.RetentionRecords != nil || g.RetentionDays != nil {
			t.Fatalf("not cleared: %v %v", g.RetentionRecords, g.RetentionDays)
		}
	})
	t.Run("#4 cap unlimited", func(t *testing.T) {
		_, s, gid := m8bSetup(t)
		if err := s.SetException(ctx, gid, retention.Limits{unl, unl}); err != nil {
			t.Fatal(err)
		}
		if err := s.SetOwn(ctx, gid, retention.Own{Records: new(5000)}); err != nil {
			t.Fatal(err)
		}
		if e, _ := s.Group(ctx, gid); e.Records != 5000 {
			t.Fatalf("effective %+v", e)
		}
	})
	t.Run("#5 zero and -1", func(t *testing.T) {
		_, s, gid := m8bSetup(t)
		m8bWantField(t, s.SetOwn(ctx, gid, retention.Own{Records: new(0)}), "records")
		m8bWantField(t, s.SetOwn(ctx, gid, retention.Own{Days: new(-1)}), "days")
		m8bWantField(t, s.SetOwn(ctx, gid, retention.Own{Days: new(3651)}), "days")
	})
	t.Run("#6 records only", func(t *testing.T) {
		db, s, gid := m8bSetup(t)
		if err := s.SetOwn(ctx, gid, retention.Own{Records: new(300)}); err != nil {
			t.Fatal(err)
		}
		if g := m8bGroup(t, db, gid); g.RetentionDays != nil || g.RetentionRecords == nil || *g.RetentionRecords != 300 {
			t.Fatalf("columns %v %v", g.RetentionRecords, g.RetentionDays)
		}
		if e, _ := s.Group(ctx, gid); e.Records != 300 || e.Days != 90 {
			t.Fatalf("effective %+v", e)
		}
	})
	t.Run("missing group", func(t *testing.T) {
		_, s, _ := m8bSetup(t)
		if err := s.SetOwn(ctx, 9999, retention.Own{Records: new(1)}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("SetOwn err %v", err)
		}
		if _, err := s.Group(ctx, 9999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("Group err %v", err)
		}
		if err := s.SetException(ctx, 9999, retention.Limits{1, 1}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("SetException err %v", err)
		}
		if err := s.ClearException(ctx, 9999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("ClearException err %v", err)
		}
	})
}

func TestException(t *testing.T) {
	ctx := context.Background()
	db, s, gid := m8bSetup(t)
	if err := s.SetOwn(ctx, gid, retention.Own{Records: new(200)}); err != nil {
		t.Fatal(err)
	}
	t.Run("#7 stricter exception", func(t *testing.T) {
		if err := s.SetException(ctx, gid, retention.Limits{100, unl}); err != nil {
			t.Fatal(err)
		}
		g := m8bGroup(t, db, gid)
		if g.RetentionRecords == nil || *g.RetentionRecords != 200 {
			t.Fatalf("own changed %v", g.RetentionRecords)
		}
		e, err := s.Group(ctx, gid)
		if err != nil || e.Records != 100 || !e.Capped.Records || !e.CapCustom {
			t.Fatalf("effective %+v %v", e, err)
		}
	})
	t.Run("#8 clear", func(t *testing.T) {
		if err := s.ClearException(ctx, gid); err != nil {
			t.Fatal(err)
		}
		g := m8bGroup(t, db, gid)
		if g.RetentionCapRecords != nil || g.RetentionCapDays != nil || g.RetentionRecords == nil || *g.RetentionRecords != 200 {
			t.Fatalf("columns %+v", g)
		}
	})
	t.Run("ranges", func(t *testing.T) {
		m8bWantField(t, s.SetException(ctx, gid, retention.Limits{0, 1}), "records")
		m8bWantField(t, s.SetException(ctx, gid, retention.Limits{10_000_001, 1}), "records")
		m8bWantField(t, s.SetException(ctx, gid, retention.Limits{1, 3651}), "days")
		if err := s.SetException(ctx, gid, retention.Limits{10_000_000, 3650}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInstance(t *testing.T) {
	ctx := context.Background()
	db, s, _ := m8bSetup(t)
	t.Run("#10 defaults", func(t *testing.T) {
		d, err := s.Defaults(ctx)
		if err != nil || d != (retention.Limits{10000, 90}) {
			t.Fatalf("Defaults %+v %v", d, err)
		}
		u, err := s.UsageDays(ctx)
		if err != nil || u != 92 {
			t.Fatalf("UsageDays %d %v", u, err)
		}
	})
	t.Run("#9 usage days", func(t *testing.T) {
		m8bWantField(t, s.SetInstance(ctx, retention.Limits{10000, 90}, 34, 1), "usage_days")
		m8bWantField(t, s.SetInstance(ctx, retention.Limits{0, 90}, 35, 1), "records")
		m8bWantField(t, s.SetInstance(ctx, retention.Limits{10, 3651}, 35, 1), "days")
		if err := s.SetInstance(ctx, retention.Limits{500, unl}, 35, 7); err != nil {
			t.Fatal(err)
		}
		if u, _ := s.UsageDays(ctx); u != 35 {
			t.Fatalf("usage %d", u)
		}
		if d, _ := s.Defaults(ctx); d != (retention.Limits{500, unl}) {
			t.Fatalf("defaults %+v", d)
		}
		if err := s.SetInstance(ctx, retention.Limits{unl, 30}, unl, 7); err != nil {
			t.Fatal(err)
		}
		if u, _ := s.UsageDays(ctx); u != unl {
			t.Fatalf("usage %d", u)
		}
		m, err := store.GetSettings(ctx, db, "retention.records", "retention.days", "retention.usage_days")
		if err != nil || m["retention.records"] != "-1" || m["retention.days"] != "30" || m["retention.usage_days"] != "-1" {
			t.Fatalf("settings %v %v", m, err)
		}
	})
	t.Run("one transaction", func(t *testing.T) {
		if err := db.Exec("CREATE TRIGGER m8b_fail BEFORE UPDATE ON instance_settings WHEN NEW.key = 'retention.usage_days' BEGIN SELECT RAISE(ABORT, 'm8b'); END").Error; err != nil {
			t.Skipf("trigger not supported here: %v", err)
		}
		if err := s.SetInstance(ctx, retention.Limits{42, 42}, 40, 7); err == nil {
			t.Fatal("expected failure")
		}
		if d, _ := s.Defaults(ctx); d != (retention.Limits{unl, 30}) {
			t.Fatalf("partial write: %+v", d)
		}
	})
}

func TestUsageRetention(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 15, 20, 0, 0, 0, time.UTC)
	s := retention.New(retention.Options{DB: db, Clock: func() time.Time { return now },
		DayBefore: func(n time.Time, days int) time.Time {
			y, m, d := n.In(loc).Date()
			return time.Date(y, m, d-days, 0, 0, 0, 0, loc)
		}})
	days, from, err := s.UsageRetention(ctx)
	if err != nil || days != 92 || from != "2026-03-16" {
		t.Fatalf("default: %d %q %v", days, from, err)
	}
	if err := s.SetInstance(ctx, retention.Limits{10000, 90}, unl, 1); err != nil {
		t.Fatal(err)
	}
	days, from, err = s.UsageRetention(ctx)
	if err != nil || days != unl || from != "" {
		t.Fatalf("unlimited: %d %q %v", days, from, err)
	}
}

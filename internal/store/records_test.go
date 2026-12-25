package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func newRecordVersion(t *testing.T, db *gorm.DB, groupID, blueprintID int64, version int) store.BlueprintVersion {
	t.Helper()
	v := store.BlueprintVersion{BlueprintID: blueprintID, GroupID: groupID, Version: version, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	return v
}

func TestExecutionRecords(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	v := newRecordVersion(t, db, g.ID, 5, 3)
	ov := newRecordVersion(t, db, other.ID, 6, 1)

	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mk := func(gid, vid, bid int64, event string, at time.Time) store.ExecutionRecord {
		return store.ExecutionRecord{CreatedAt: at, GroupID: gid, BlueprintID: bid, BlueprintName: "bp", VersionID: vid,
			Event: event, Trigger: "auto", TaskID: "task", Summary: `{"excerpt":"x"}`, Trace: `{"v":1,"secret":"TRACE"}`}
	}
	rs := []store.ExecutionRecord{
		mk(g.ID, v.ID, 5, "message", base),
		mk(g.ID, v.ID, 5, "member_join", base.Add(time.Minute)),
		mk(g.ID, v.ID, 5, "message", base.Add(2*time.Minute)),
		mk(other.ID, ov.ID, 6, "message", base),
	}
	labels := [][]string{{"link", "ad"}, {"x"}, nil, {"ad"}}
	for i := range rs {
		if err := tx(t, db, func(tx *gorm.DB) error {
			if err := store.InsertRecord(ctx, tx, &rs[i]); err != nil {
				return err
			}
			return store.InsertRecordLabels(ctx, tx, rs[i].ID, rs[i].GroupID, labels[i])
		}); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var sqls []string
	capture := func(d *gorm.DB) {
		mu.Lock()
		sqls = append(sqls, d.Statement.SQL.String())
		mu.Unlock()
	}
	if err := db.Callback().Row().After("gorm:row").Register("test:capture_row", capture); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().After("gorm:query").Register("test:capture_query", capture); err != nil {
		t.Fatal(err)
	}

	items, err := store.ListRecords(ctx, db, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 3 || items[0].ID != rs[2].ID || items[2].ID != rs[0].ID {
		t.Fatalf("list: %+v %v", items, err)
	}
	if items[0].Version != 3 || items[0].Summary != `{"excerpt":"x"}` || items[0].Trigger != "auto" {
		t.Fatalf("item: %+v", items[0])
	}
	mu.Lock()
	for _, q := range sqls {
		if strings.Contains(q, "trace") {
			t.Fatalf("list reads trace: %s", q)
		}
	}
	if len(sqls) == 0 {
		t.Fatal("no SQL captured")
	}
	mu.Unlock()

	page, err := store.ListRecords(ctx, db, g.ID, store.RecordFilter{}, 1, 1)
	if err != nil || len(page) != 1 || page[0].ID != rs[1].ID {
		t.Fatalf("offset: %+v %v", page, err)
	}
	if got, err := store.ListRecords(ctx, db, g.ID, store.RecordFilter{}, 3, 10); err != nil || len(got) != 0 {
		t.Fatalf("past the end: %+v %v", got, err)
	}
	if n, err := store.CountRecords(ctx, db, g.ID, store.RecordFilter{}); err != nil || n != 3 {
		t.Fatalf("count: %d %v", n, err)
	}
	if n, _ := store.CountRecords(ctx, db, g.ID, store.RecordFilter{Event: "message"}); n != 2 {
		t.Fatalf("count event: %d", n)
	}
	if n, _ := store.CountRecords(ctx, db, g.ID, store.RecordFilter{Labels: []string{"ad", "other"}}); n != 1 {
		t.Fatalf("count label: %d", n)
	}
	if got, _ := store.ListRecords(ctx, db, g.ID, store.RecordFilter{Labels: []string{"ad", "other"}}, 0, 10); len(got) != 1 || got[0].ID != rs[0].ID {
		t.Fatalf("label: %+v", got)
	}
	if got, _ := store.ListRecords(ctx, db, g.ID, store.RecordFilter{Labels: []string{"x", "link"}}, 0, 10); len(got) != 2 || got[0].ID != rs[1].ID || got[1].ID != rs[0].ID {
		t.Fatalf("labels any: %+v", got)
	}
	if n, _ := store.CountRecords(ctx, db, g.ID, store.RecordFilter{Labels: []string{"AD"}}); n != 0 {
		t.Fatalf("label case: %d", n)
	}
	byID, err := store.RecordLabels(ctx, db, []int64{rs[0].ID, rs[1].ID, rs[2].ID})
	if err != nil || !reflect.DeepEqual(byID[rs[0].ID], []string{"link", "ad"}) || !reflect.DeepEqual(byID[rs[1].ID], []string{"x"}) || len(byID[rs[2].ID]) != 0 {
		t.Fatalf("record labels: %+v %v", byID, err)
	}
	if byID, err := store.RecordLabels(ctx, db, nil); err != nil || len(byID) != 0 {
		t.Fatalf("no ids: %+v %v", byID, err)
	}
	if got, _ := store.ListRecords(ctx, db, g.ID, store.RecordFilter{Event: "member_join"}, 0, 10); len(got) != 1 || got[0].ID != rs[1].ID {
		t.Fatalf("event: %+v", got)
	}
	since, until := base.Add(30*time.Second), base.Add(90*time.Second)
	if got, _ := store.ListRecords(ctx, db, g.ID, store.RecordFilter{Since: &since, Until: &until}, 0, 10); len(got) != 1 || got[0].ID != rs[1].ID {
		t.Fatalf("time: %+v", got)
	}
	bid := int64(6)
	if got, _ := store.ListRecords(ctx, db, g.ID, store.RecordFilter{BlueprintID: &bid}, 0, 10); len(got) != 0 {
		t.Fatalf("blueprint: %+v", got)
	}

	r, err := store.GetRecord(ctx, db, g.ID, rs[0].ID)
	if err != nil || r.Trace != rs[0].Trace {
		t.Fatalf("get: %+v %v", r, err)
	}
	if _, err := store.GetRecord(ctx, db, g.ID, rs[3].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get other group: %v", err)
	}
}

func TestRecordsByTasks(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	v := newRecordVersion(t, db, g.ID, 5, 1)
	ov := newRecordVersion(t, db, other.ID, 6, 1)
	mk := func(gid, vid, bid int64, task string) int64 {
		r := store.ExecutionRecord{CreatedAt: time.Now().UTC(), GroupID: gid, BlueprintID: bid, BlueprintName: "bp", VersionID: vid,
			Event: "message", Trigger: "auto", TaskID: task, Summary: "{}", Trace: "{}"}
		if err := store.InsertRecord(ctx, db, &r); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	a := mk(g.ID, v.ID, 5, "t1")
	mk(g.ID, v.ID, 5, "t3")
	mk(other.ID, ov.ID, 6, "t1")
	refs, err := store.RecordsByTasks(ctx, db, g.ID, []string{"t1", "t2"})
	if err != nil || len(refs) != 1 || refs[0].ID != a || refs[0].TaskID != "t1" || refs[0].BlueprintID != 5 {
		t.Fatalf("%+v %v", refs, err)
	}
	if refs, err := store.RecordsByTasks(ctx, db, g.ID, nil); err != nil || len(refs) != 0 {
		t.Fatalf("%+v %v", refs, err)
	}
}

type m8bRecs struct {
	db  *gorm.DB
	gid int64
	vid int64
}

func m8bRecordGroup(t *testing.T, db *gorm.DB, chatID int64) m8bRecs {
	t.Helper()
	g := newBlueprintGroup(t, db, chatID)
	v := newRecordVersion(t, db, g.ID, chatID*-1, 1)
	return m8bRecs{db: db, gid: g.ID, vid: v.ID}
}

func (r m8bRecs) add(t *testing.T, bid int64, event string, at time.Time, labels ...string) int64 {
	t.Helper()
	rec := store.ExecutionRecord{CreatedAt: at, GroupID: r.gid, BlueprintID: bid, BlueprintName: "bp", VersionID: r.vid,
		Event: event, Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := store.InsertRecord(context.Background(), tx, &rec); err != nil {
			return err
		}
		return store.InsertRecordLabels(context.Background(), tx, rec.ID, r.gid, labels)
	}); err != nil {
		t.Fatal(err)
	}
	return rec.ID
}

func (r m8bRecs) ids(t *testing.T) []int64 {
	t.Helper()
	var ids []int64
	if err := r.db.Model(&store.ExecutionRecord{}).Where("group_id = ?", r.gid).Order("id").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	return ids
}

func m8bDeleteOldest(t *testing.T, db *gorm.DB, tr store.Trimmable, gid, below int64, before time.Time, limit int) (int, bool) {
	t.Helper()
	var n int
	var more bool
	if err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		n, more, err = store.DeleteOldest(context.Background(), tx, tr, gid, below, before, limit)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n, more
}

func TestTrimRecords(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t.Run("#11 NthNewestID", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := m8bRecordGroup(t, db, -100)
		b := m8bRecordGroup(t, db, -200)
		for i := 0; i < 150; i++ {
			a.add(t, 1, "message", base.Add(time.Duration(i)*time.Minute))
		}
		for i := 0; i < 50; i++ {
			b.add(t, 1, "message", base)
		}
		ids := a.ids(t)
		id, ok, err := store.NthNewestID(ctx, db, store.TrimRecords, a.gid, 100)
		if err != nil || !ok || id != ids[50] {
			t.Fatalf("nth = %d %v %v, want %d", id, ok, err, ids[50])
		}
		if _, ok, err := store.NthNewestID(ctx, db, store.TrimRecords, b.gid, 100); err != nil || ok {
			t.Fatalf("short group ok=%v err=%v", ok, err)
		}
	})
	t.Run("#12 belowID", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := m8bRecordGroup(t, db, -100)
		b := m8bRecordGroup(t, db, -200)
		for i := 0; i < 10; i++ {
			a.add(t, 1, "message", base)
			b.add(t, 1, "message", base)
		}
		ids := a.ids(t)
		n, more := m8bDeleteOldest(t, db, store.TrimRecords, a.gid, ids[4], time.Time{}, 500)
		if n != 4 || more {
			t.Fatalf("deleted %d more %v", n, more)
		}
		if left := a.ids(t); !reflect.DeepEqual(left, ids[4:]) {
			t.Fatalf("left %v", left)
		}
		if len(b.ids(t)) != 10 {
			t.Fatal("other group touched")
		}
	})
	t.Run("#13 before", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := m8bRecordGroup(t, db, -100)
		for i := 0; i < 8; i++ {
			a.add(t, 1, "message", base.Add(time.Duration(i)*time.Hour))
		}
		n, more := m8bDeleteOldest(t, db, store.TrimRecords, a.gid, 0, base.Add(150*time.Minute), 500)
		if n != 3 || more || len(a.ids(t)) != 5 {
			t.Fatalf("deleted %d more %v", n, more)
		}
	})
	t.Run("#14 limit", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := m8bRecordGroup(t, db, -100)
		for i := 0; i < 10; i++ {
			a.add(t, 1, "message", base)
		}
		ids := a.ids(t)
		n, more := m8bDeleteOldest(t, db, store.TrimRecords, a.gid, ids[8], time.Time{}, 5)
		if n != 5 || !more || len(a.ids(t)) != 5 {
			t.Fatalf("deleted %d more %v", n, more)
		}
	})
	t.Run("#15 cascade", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		a := m8bRecordGroup(t, db, -100)
		gone := a.add(t, 1, "message", base, "x", "y")
		kept := a.add(t, 1, "message", base, "z")
		if err := store.PutPoolImage(ctx, db, store.PoolImage{Key: strings.Repeat("a", 64), Bytes: 1, Width: 1, Height: 1}, base); err != nil {
			t.Fatal(err)
		}
		h := strings.Repeat("a", 64)
		if err := store.InsertImageRefs(ctx, db, []store.ImageRef{{GroupID: a.gid, Key: h, Strong: true, RecordID: &gone}, {GroupID: a.gid, Key: h, Strong: true, RecordID: &kept}}); err != nil {
			t.Fatal(err)
		}
		if n, _ := m8bDeleteOldest(t, db, store.TrimRecords, a.gid, kept, time.Time{}, 500); n != 1 {
			t.Fatalf("deleted %d", n)
		}
		var labels, refs int64
		db.Model(&store.ExecutionRecordLabel{}).Where("record_id = ?", gone).Count(&labels)
		db.Model(&store.ImageRef{}).Where("record_id = ?", gone).Count(&refs)
		if labels != 0 || refs != 0 {
			t.Fatalf("leftover labels %d refs %d", labels, refs)
		}
		db.Model(&store.ExecutionRecordLabel{}).Where("record_id = ?", kept).Count(&labels)
		db.Model(&store.ImageRef{}).Where("record_id = ?", kept).Count(&refs)
		if labels != 1 || refs != 1 {
			t.Fatalf("kept labels %d refs %d", labels, refs)
		}
	})
}

func TestDeleteRecordsByFilterAndIDs(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	db := testutil.OpenTestDB(t)
	a := m8bRecordGroup(t, db, -100)
	b := m8bRecordGroup(t, db, -200)
	bid := int64(7)
	since := base.Add(time.Hour)
	cases := []struct {
		name string
		f    store.RecordFilter
		hit  func(bp int64, ev string, at time.Time, label string) bool
	}{
		{"blueprint", store.RecordFilter{BlueprintID: &bid}, func(bp int64, _ string, _ time.Time, _ string) bool { return bp == 7 }},
		{"event", store.RecordFilter{Event: "member_join"}, func(_ int64, ev string, _ time.Time, _ string) bool { return ev == "member_join" }},
		{"label", store.RecordFilter{Labels: []string{"ad"}}, func(_ int64, _ string, _ time.Time, l string) bool { return l == "ad" }},
		{"time", store.RecordFilter{Since: &since}, func(_ int64, _ string, at time.Time, _ string) bool { return !at.Before(since) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := db.Where("1 = 1").Delete(&store.ExecutionRecord{}).Error; err != nil {
				t.Fatal(err)
			}
			type row struct {
				id  int64
				hit bool
			}
			var rows []row
			for i := 0; i < 16; i++ {
				bp := int64(7 + i%2)
				ev := []string{"message", "member_join"}[i/2%2]
				label := []string{"ad", "x"}[i/4%2]
				at := base.Add(time.Duration(i/8) * 2 * time.Hour)
				rows = append(rows, row{a.add(t, bp, ev, at, label), c.hit(bp, ev, at, label)})
				b.add(t, bp, ev, at, label)
			}
			maxID := rows[11].id
			var n int
			if err := db.Transaction(func(tx *gorm.DB) error {
				var err error
				n, err = store.DeleteRecordsByFilter(ctx, tx, a.gid, c.f, maxID, 500)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			want := map[int64]bool{}
			wantDel, wantLeft := 0, int64(0)
			for _, r := range rows {
				gone := r.hit && r.id <= maxID
				if gone {
					wantDel++
				} else {
					want[r.id] = true
				}
			}
			if n != wantDel {
				t.Fatalf("deleted %d, want %d", n, wantDel)
			}
			left := a.ids(t)
			if len(left) != len(want) {
				t.Fatalf("left %v", left)
			}
			for _, id := range left {
				if !want[id] {
					t.Fatalf("id %d should be gone", id)
				}
			}
			if len(b.ids(t)) != 16 {
				t.Fatal("other group touched")
			}
			cnt, err := store.CountRecordsUpTo(ctx, db, a.gid, c.f, maxID)
			if err != nil || cnt != wantLeft {
				t.Fatalf("count up to = %d %v, want %d", cnt, err, wantLeft)
			}
			all, err := store.CountRecordsUpTo(ctx, db, a.gid, store.RecordFilter{}, rows[15].id)
			if err != nil || all != int64(len(left)) {
				t.Fatalf("count all = %d %v", all, err)
			}
		})
	}
	t.Run("limit", func(t *testing.T) {
		if err := db.Where("1 = 1").Delete(&store.ExecutionRecord{}).Error; err != nil {
			t.Fatal(err)
		}
		var last int64
		for i := 0; i < 5; i++ {
			last = a.add(t, 7, "message", base)
		}
		var n int
		_ = db.Transaction(func(tx *gorm.DB) error {
			var err error
			n, err = store.DeleteRecordsByFilter(ctx, tx, a.gid, store.RecordFilter{}, last, 3)
			return err
		})
		if n != 3 || len(a.ids(t)) != 2 {
			t.Fatalf("deleted %d", n)
		}
	})
	t.Run("#17 by ids", func(t *testing.T) {
		mine := a.add(t, 7, "message", base)
		theirs := b.add(t, 7, "message", base)
		var n int
		if err := db.Transaction(func(tx *gorm.DB) error {
			var err error
			n, err = store.DeleteRecordsByIDs(ctx, tx, a.gid, []int64{mine, theirs, 999999})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var cnt int64
		db.Model(&store.ExecutionRecord{}).Where("id = ?", theirs).Count(&cnt)
		if n != 1 || cnt != 1 {
			t.Fatalf("deleted %d, theirs left %d", n, cnt)
		}
	})
}

func TestExecutionRecordBotColumns(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -300)
	v := newRecordVersion(t, db, g.ID, 5, 1)
	bot, owner := int64(7001), int64(42)
	rs := []store.ExecutionRecord{
		{CreatedAt: time.Now().UTC(), GroupID: g.ID, BlueprintID: 5, BlueprintName: "bp", VersionID: v.ID, Event: "message", Trigger: "auto", TaskID: "t1",
			Summary: "{}", Trace: "{}", BotID: &bot, BotOwnerTgID: &owner},
		{CreatedAt: time.Now().UTC(), GroupID: g.ID, BlueprintID: 5, BlueprintName: "bp", VersionID: v.ID, Event: "message", Trigger: "auto", TaskID: "t2",
			Summary: "{}", Trace: "{}"},
	}
	for i := range rs {
		if err := tx(t, db, func(tx *gorm.DB) error { return store.InsertRecord(ctx, tx, &rs[i]) }); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.GetRecord(ctx, db, g.ID, rs[0].ID)
	if err != nil || got.BotID == nil || *got.BotID != bot || got.BotOwnerTgID == nil || *got.BotOwnerTgID != owner {
		t.Fatalf("user bot record %+v %v", got, err)
	}
	if got, err = store.GetRecord(ctx, db, g.ID, rs[1].ID); err != nil || got.BotID != nil || got.BotOwnerTgID != nil {
		t.Fatalf("record without bot %+v %v", got, err)
	}
}

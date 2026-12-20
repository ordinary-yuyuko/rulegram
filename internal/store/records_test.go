package store_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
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
	label := "ad"
	mk := func(gid, vid, bid int64, event string, l *string, at time.Time) store.ExecutionRecord {
		return store.ExecutionRecord{CreatedAt: at, GroupID: gid, BlueprintID: bid, BlueprintName: "bp", VersionID: vid,
			Event: event, Trigger: "auto", Label: l, TaskID: "task", Summary: `{"excerpt":"x"}`, Trace: `{"v":1,"secret":"TRACE"}`}
	}
	rs := []store.ExecutionRecord{
		mk(g.ID, v.ID, 5, "message", &label, base),
		mk(g.ID, v.ID, 5, "member_join", nil, base.Add(time.Minute)),
		mk(g.ID, v.ID, 5, "message", nil, base.Add(2*time.Minute)),
		mk(other.ID, ov.ID, 6, "message", &label, base),
	}
	for i := range rs {
		if err := tx(t, db, func(tx *gorm.DB) error { return store.InsertRecord(ctx, tx, &rs[i]) }); err != nil {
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
	if n, _ := store.CountRecords(ctx, db, g.ID, store.RecordFilter{Label: &label}); n != 1 {
		t.Fatalf("count label: %d", n)
	}
	if got, _ := store.ListRecords(ctx, db, g.ID, store.RecordFilter{Label: &label}, 0, 10); len(got) != 1 || got[0].ID != rs[0].ID {
		t.Fatalf("label: %+v", got)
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
	if err != nil || r.Trace != rs[0].Trace || r.Label == nil || *r.Label != "ad" {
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

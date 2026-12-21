package records_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type m8us6Env struct {
	db       *gorm.DB
	svc      *records.Service
	gid, vid int64
	other    int64
	otherVID int64
}

func m8us6Setup(t *testing.T) *m8us6Env {
	t.Helper()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC()
	e := &m8us6Env{db: db, svc: records.New(records.Options{DB: db})}
	for i, chat := range []int64{-100, -200} {
		g := store.Group{ChatID: chat, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
		if err := db.Create(&g).Error; err != nil {
			t.Fatal(err)
		}
		old := now.Add(-time.Hour)
		v1 := store.BlueprintVersion{BlueprintID: int64(10 + i), GroupID: g.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: old, ReplacedAt: &now}
		v2 := store.BlueprintVersion{BlueprintID: int64(10 + i), GroupID: g.ID, Version: 2, Graph: "{}", SavedBy: 1, SavedAt: now}
		if err := db.Omit("Group").Create(&v1).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Omit("Group").Create(&v2).Error; err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			e.gid, e.vid = g.ID, v2.ID
		} else {
			e.other, e.otherVID = g.ID, v2.ID
		}
	}
	return e
}

func (e *m8us6Env) add(t *testing.T, gid, vid int64, event string, n int) []int64 {
	t.Helper()
	rows := make([]store.ExecutionRecord, n)
	for i := range rows {
		rows[i] = store.ExecutionRecord{CreatedAt: time.Now().UTC(), GroupID: gid, BlueprintID: 10, BlueprintName: "bp", VersionID: vid,
			Event: event, Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	}
	if err := e.db.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, n)
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func (e *m8us6Env) count(t *testing.T, gid int64) int64 {
	t.Helper()
	var n int64
	e.db.Model(&store.ExecutionRecord{}).Where("group_id = ?", gid).Count(&n)
	return n
}

func m8us6Field(t *testing.T, err error, field, code string) {
	t.Helper()
	var oe *records.OpError
	if !errors.As(err, &oe) || oe.Reason != records.ReasonInvalidInput {
		t.Fatalf("err = %v, want invalid_input", err)
	}
	for _, f := range oe.Fields {
		if f.Field == field && f.Code == code {
			return
		}
	}
	t.Fatalf("fields %+v, want %s %s", oe.Fields, field, code)
}

func TestDeleteByIDs(t *testing.T) {
	ctx := context.Background()
	e := m8us6Setup(t)
	ids := e.add(t, e.gid, e.vid, "message", 5)
	theirs := e.add(t, e.other, e.otherVID, "message", 1)
	n, rem, err := e.svc.Delete(ctx, e.gid, records.DeleteQuery{IDs: []int64{ids[0], ids[1], ids[2], theirs[0], 999999}})
	if err != nil || n != 3 || rem != 0 {
		t.Fatalf("delete %d %d %v", n, rem, err)
	}
	if e.count(t, e.gid) != 2 || e.count(t, e.other) != 1 {
		t.Fatal("wrong rows deleted")
	}
	var versions int64
	e.db.Model(&store.BlueprintVersion{}).Where("group_id = ?", e.gid).Count(&versions)
	if versions != 2 {
		t.Fatalf("#34 versions %d, GC ran", versions)
	}
}

func TestDeleteByFilter(t *testing.T) {
	ctx := context.Background()
	e := m8us6Setup(t)
	ids := e.add(t, e.gid, e.vid, "message", 1200)
	e.add(t, e.gid, e.vid, "member_join", 30)
	e.add(t, e.other, e.otherVID, "message", 10)
	q := records.DeleteQuery{Filter: &store.RecordFilter{Event: "message"}, MaxID: ids[len(ids)-1]}
	want := [][2]int64{{500, 700}, {500, 200}, {200, 0}}
	total := 0
	var late []int64
	for i, w := range want {
		n, rem, err := e.svc.Delete(ctx, e.gid, q)
		if err != nil || int64(n) != w[0] || rem != w[1] {
			t.Fatalf("call %d: %d / %d %v, want %v", i+1, n, rem, err, w)
		}
		total += n
		if i == 0 {
			late = e.add(t, e.gid, e.vid, "message", 3)
		}
	}
	if total != 1200 {
		t.Fatalf("total %d", total)
	}
	var left int64
	e.db.Model(&store.ExecutionRecord{}).Where("id IN ?", late).Count(&left)
	if left != 3 {
		t.Fatalf("#32 late records left %d", left)
	}
	if e.count(t, e.gid) != 33 || e.count(t, e.other) != 10 {
		t.Fatal("wrong rows deleted")
	}
}

func TestDeleteValidation(t *testing.T) {
	ctx := context.Background()
	e := m8us6Setup(t)
	f := &store.RecordFilter{}
	many := make([]int64, 101)
	for i := range many {
		many[i] = int64(i + 1)
	}
	cases := []struct {
		name        string
		q           records.DeleteQuery
		field, code string
	}{
		{"both", records.DeleteQuery{IDs: []int64{1}, Filter: f, MaxID: 1}, "filter", "not_applicable"},
		{"neither", records.DeleteQuery{}, "ids", "required"},
		{"101 ids", records.DeleteQuery{IDs: many}, "ids", "too_many"},
		{"filter without max_id", records.DeleteQuery{Filter: f}, "max_id", "required"},
		{"negative max_id", records.DeleteQuery{Filter: f, MaxID: -1}, "max_id", "out_of_range"},
		{"ids with max_id", records.DeleteQuery{IDs: []int64{1}, MaxID: 5}, "max_id", "not_applicable"},
		{"non-positive id", records.DeleteQuery{IDs: []int64{1, 0}}, "ids", "out_of_range"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := e.svc.Delete(ctx, e.gid, c.q)
			m8us6Field(t, err, c.field, c.code)
		})
	}
}

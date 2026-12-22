package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type exportFixture struct {
	db     *gorm.DB
	group  int64
	other  int64
	bpA    int64
	bpB    int64
	ids    []int64
	base   time.Time
	labels map[int64][]string
}

func newExportFixture(t *testing.T) exportFixture {
	t.Helper()
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	va := newRecordVersion(t, db, g.ID, 5, 1)
	vb := newRecordVersion(t, db, g.ID, 6, 1)
	ov := newRecordVersion(t, db, other.ID, 7, 1)
	fx := exportFixture{db: db, group: g.ID, other: other.ID, bpA: 5, bpB: 6, base: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), labels: map[int64][]string{}}
	insert := func(gid int64, v store.BlueprintVersion, event string, at time.Time, labels []string) int64 {
		r := store.ExecutionRecord{CreatedAt: at, GroupID: gid, BlueprintID: v.BlueprintID, BlueprintName: "bp", VersionID: v.ID,
			Event: event, Trigger: "auto", TaskID: "task", Summary: "{}", Trace: `{"v":3,"n":"` + at.Format(time.RFC3339) + `"}`}
		if err := store.InsertRecord(ctx, db, &r); err != nil {
			t.Fatal(err)
		}
		if err := store.InsertRecordLabels(ctx, db, r.ID, gid, labels); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	events := []string{"message", "member_join", "message", "join_request", "message", "message", "member_join", "message"}
	labelSets := [][]string{{"ad"}, nil, {"ad", "spam"}, {"spam"}, nil, {"ok"}, {"ad"}, {"spam", "ok"}}
	for i, ev := range events {
		v := va
		if i%3 == 1 {
			v = vb
		}
		id := insert(g.ID, v, ev, fx.base.Add(time.Duration(i)*time.Hour), labelSets[i])
		fx.ids = append(fx.ids, id)
		fx.labels[id] = labelSets[i]
		if i == 3 {
			insert(other.ID, ov, "message", fx.base, []string{"ad"})
		}
	}
	return fx
}

func listIDs(t *testing.T, fx exportFixture, f store.RecordFilter) []int64 {
	t.Helper()
	items, err := store.ListRecords(context.Background(), fx.db, fx.group, f, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	return ids
}

func exportIDs(t *testing.T, fx exportFixture, f store.RecordFilter, afterID, maxID int64, limit int) []store.ExportRecord {
	t.Helper()
	rs, err := store.RecordExportPage(context.Background(), fx.db, fx.group, f, afterID, maxID, limit)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func idsOf(rs []store.ExportRecord) []int64 {
	var out []int64
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

func TestRecordExportPageMatchesList(t *testing.T) {
	fx := newExportFixture(t)
	since, until := fx.base.Add(2*time.Hour), fx.base.Add(6*time.Hour)
	bp := fx.bpA
	filters := map[string]store.RecordFilter{
		"empty":      {},
		"blueprint":  {BlueprintID: &bp},
		"event":      {Event: "message"},
		"one label":  {Labels: []string{"ad"}},
		"labels":     {Labels: []string{"ad", "ok"}},
		"since":      {Since: &since},
		"until":      {Until: &until},
		"range":      {Since: &since, Until: &until},
		"everything": {BlueprintID: &bp, Event: "message", Labels: []string{"spam", "ok"}, Since: &since, Until: &until},
	}
	maxID := fx.ids[len(fx.ids)-1]
	for name, f := range filters {
		want := listIDs(t, fx, f)
		rs := exportIDs(t, fx, f, 0, maxID, 1000)
		if got := idsOf(rs); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
		for _, r := range rs {
			if !slices.Equal(r.Labels, fx.labels[r.ID]) && !(len(r.Labels) == 0 && len(fx.labels[r.ID]) == 0) {
				t.Errorf("%s: record %d labels %v, want %v", name, r.ID, r.Labels, fx.labels[r.ID])
			}
			if r.Trace == "" || r.GroupID != fx.group {
				t.Errorf("%s: record %d missing trace or wrong group", name, r.ID)
			}
		}
	}
}

func TestRecordExportPageBounds(t *testing.T) {
	fx := newExportFixture(t)
	ids := fx.ids
	if got := idsOf(exportIDs(t, fx, store.RecordFilter{}, ids[1], ids[5], 1000)); !slices.Equal(got, ids[2:6]) {
		t.Errorf("after/max: %v, want %v", got, ids[2:6])
	}
	if got := idsOf(exportIDs(t, fx, store.RecordFilter{}, ids[1], ids[6], 2)); !slices.Equal(got, ids[2:4]) {
		t.Errorf("limit: %v", got)
	}
	var pages []int64
	for after := int64(0); ; {
		rs := exportIDs(t, fx, store.RecordFilter{}, after, ids[len(ids)-1], 3)
		if len(rs) == 0 {
			break
		}
		pages = append(pages, idsOf(rs)...)
		after = rs[len(rs)-1].ID
	}
	if !slices.Equal(pages, ids) {
		t.Errorf("paging: %v, want %v", pages, ids)
	}
	if got := exportIDs(t, fx, store.RecordFilter{}, ids[3], ids[3], 10); len(got) != 0 {
		t.Errorf("empty window: %v", idsOf(got))
	}
}

func TestNthNewestMatching(t *testing.T) {
	fx := newExportFixture(t)
	ctx := context.Background()
	ids := fx.ids
	maxID := ids[len(ids)-1]
	msg := store.RecordFilter{Event: "message"}
	var msgIDs []int64
	for i, ev := range []string{"message", "member_join", "message", "join_request", "message", "message", "member_join", "message"} {
		if ev == "message" {
			msgIDs = append(msgIDs, ids[i])
		}
	}
	cases := []struct {
		n      int
		f      store.RecordFilter
		maxID  int64
		want   int64
		wantOK bool
	}{
		{n: 1, maxID: maxID, want: maxID, wantOK: true},
		{n: 3, f: msg, maxID: maxID, want: msgIDs[len(msgIDs)-3], wantOK: true},
		{n: len(msgIDs), f: msg, maxID: maxID, want: msgIDs[0], wantOK: true},
		{n: len(msgIDs) + 4, f: msg, maxID: maxID, want: msgIDs[0], wantOK: true},
		{n: 2, f: msg, maxID: ids[4], want: msgIDs[1], wantOK: true},
		{n: 2, f: store.RecordFilter{Event: "nothing"}, maxID: maxID},
		{n: 2, maxID: 0},
	}
	for i, c := range cases {
		got, ok, err := store.NthNewestMatching(ctx, fx.db, fx.group, c.f, c.maxID, c.n)
		if err != nil {
			t.Fatal(err)
		}
		if ok != c.wantOK || got != c.want {
			t.Errorf("case %d: got %d %v, want %d %v", i, got, ok, c.want, c.wantOK)
		}
	}
}

func TestMaxRecordID(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	empty := newBlueprintGroup(t, db, -300)
	if id, err := store.MaxRecordID(ctx, db, empty.ID); err != nil || id != 0 {
		t.Fatalf("empty group: %d %v", id, err)
	}
	fx := newExportFixture(t)
	if id, err := store.MaxRecordID(ctx, fx.db, fx.group); err != nil || id != fx.ids[len(fx.ids)-1] {
		t.Fatalf("group: %d %v, want %d", id, err, fx.ids[len(fx.ids)-1])
	}
	other, err := store.MaxRecordID(ctx, fx.db, fx.other)
	if err != nil || other == 0 || other == fx.ids[len(fx.ids)-1] {
		t.Fatalf("other group: %d %v", other, err)
	}
}

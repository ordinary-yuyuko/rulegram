package store_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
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
			if !slices.Equal(r.Labels, fx.labels[r.ID]) && (len(r.Labels) != 0 || len(fx.labels[r.ID]) != 0) {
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

func newRecordExport(t *testing.T, db *gorm.DB, groupID int64, status string, at time.Time) store.RecordExport {
	t.Helper()
	e := store.RecordExport{GroupID: groupID, SubmittedAt: at, Filter: "{}", LimitMode: "all", Status: status, CountsTowardLimit: true, MatchedCount: 3}
	if err := store.InsertRecordExport(context.Background(), db, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRecordExportRows(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	base := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

	q1 := newRecordExport(t, db, g.ID, store.RecordExportQueued, base)
	o1 := newRecordExport(t, db, other.ID, store.RecordExportQueued, base.Add(time.Minute))
	r1 := newRecordExport(t, db, g.ID, store.RecordExportReady, base.Add(2*time.Minute))
	q2 := newRecordExport(t, db, g.ID, store.RecordExportQueued, base.Add(3*time.Minute))
	p := newRecordExport(t, db, g.ID, store.RecordExportQueued, base.Add(4*time.Minute))
	if err := db.Model(&store.RecordExport{}).Where("id = ?", p.ID).Update("purge", true).Error; err != nil {
		t.Fatal(err)
	}
	nc := newRecordExport(t, db, g.ID, store.RecordExportCanceled, base.Add(5*time.Minute))
	if err := db.Model(&store.RecordExport{}).Where("id = ?", nc.ID).Update("counts_toward_limit", false).Error; err != nil {
		t.Fatal(err)
	}

	got, err := store.GetRecordExport(ctx, db, g.ID, r1.ID)
	if err != nil || got.ID != r1.ID || got.Status != store.RecordExportReady || got.MatchedCount != 3 {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := store.GetRecordExport(ctx, db, g.ID, o1.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group's export: %v", err)
	}
	if _, err := store.GetRecordExport(ctx, db, g.ID, 9999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing export: %v", err)
	}

	items, total, err := store.ListRecordExports(ctx, db, g.ID, 0, 2)
	if err != nil || total != 4 || len(items) != 2 || items[0].ID != nc.ID || items[1].ID != q2.ID {
		t.Fatalf("list page 1 = %+v, %d, %v", items, total, err)
	}
	items, _, err = store.ListRecordExports(ctx, db, g.ID, 2, 2)
	if err != nil || len(items) != 2 || items[0].ID != r1.ID || items[1].ID != q1.ID {
		t.Fatalf("list page 2 = %+v, %v", items, err)
	}

	for _, c := range []struct {
		id   int64
		want int64
	}{{q1.ID, 0}, {o1.ID, 1}, {q2.ID, 2}, {p.ID, 3}} {
		if n, err := store.CountRecordExportsAhead(ctx, db, c.id); err != nil || n != c.want {
			t.Errorf("ahead of %d = %d, %v; want %d", c.id, n, err, c.want)
		}
	}

	for _, c := range []struct {
		since time.Time
		want  int64
	}{{base, 3}, {base.Add(time.Minute), 2}, {base.Add(3 * time.Minute), 1}, {base.Add(time.Hour), 0}} {
		if n, err := store.CountRecordExportsSince(ctx, db, g.ID, c.since); err != nil || n != c.want {
			t.Errorf("counted since %v = %d, %v; want %d", c.since, n, err, c.want)
		}
	}

	at := base.Add(time.Hour)
	if n, err := store.CancelRecordExport(ctx, db, other.ID, q1.ID, at); err != nil || n != 0 {
		t.Fatalf("cancel through other group = %d, %v", n, err)
	}
	if n, err := store.CancelRecordExport(ctx, db, g.ID, r1.ID, at); err != nil || n != 0 {
		t.Fatalf("cancel ready = %d, %v", n, err)
	}
	if n, err := store.CancelRecordExport(ctx, db, g.ID, q1.ID, at); err != nil || n != 1 {
		t.Fatalf("cancel = %d, %v", n, err)
	}
	got, _ = store.GetRecordExport(ctx, db, g.ID, q1.ID)
	if got.Status != store.RecordExportCanceled || got.CountsTowardLimit || got.ClosedAt == nil || !got.ClosedAt.Equal(at) || got.CleanupDueAt != nil {
		t.Fatalf("canceled row = %+v", got)
	}

	if n, err := store.DeleteRecordExport(ctx, db, other.ID, r1.ID, at); err != nil || n != 0 {
		t.Fatalf("delete through other group = %d, %v", n, err)
	}
	if n, err := store.DeleteRecordExport(ctx, db, g.ID, q2.ID, at); err != nil || n != 0 {
		t.Fatalf("delete queued = %d, %v", n, err)
	}
	if n, err := store.DeleteRecordExport(ctx, db, g.ID, r1.ID, at); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	got, _ = store.GetRecordExport(ctx, db, g.ID, r1.ID)
	if got.Status != store.RecordExportDeleted || !got.CountsTowardLimit || got.ClosedAt == nil || !got.ClosedAt.Equal(at) ||
		got.CleanupDueAt == nil || !got.CleanupDueAt.Equal(at) {
		t.Fatalf("deleted row = %+v", got)
	}
	if n, err := store.CountRecordExportsSince(ctx, db, g.ID, base); err != nil || n != 2 {
		t.Fatalf("counted after cancel and delete = %d, %v", n, err)
	}
}

func acquire(t *testing.T, db *gorm.DB, owner string, now time.Time) (store.ExportLease, bool) {
	t.Helper()
	var l store.ExportLease
	var ok bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		l, ok, err = store.AcquireExportLease(context.Background(), tx, owner, now, now.Add(90*time.Second))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return l, ok
}

func TestExportLease(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)

	a, ok := acquire(t, db, "a", now)
	if !ok || a.Generation != 1 || a.TookOver || a.LastBatchEndedAt != nil {
		t.Fatalf("first acquire = %+v, %v", a, ok)
	}
	if _, ok := acquire(t, db, "b", now.Add(89*time.Second)); ok {
		t.Fatal("acquired a held lease")
	}
	if n, err := store.RenewExportLease(ctx, db, "b", a.Generation, now.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("renew by another owner = %d, %v", n, err)
	}
	if n, err := store.RenewExportLease(ctx, db, "a", a.Generation, now.Add(200*time.Second)); err != nil || n != 1 {
		t.Fatalf("renew = %d, %v", n, err)
	}
	if _, ok := acquire(t, db, "b", now.Add(100*time.Second)); ok {
		t.Fatal("acquired a renewed lease")
	}
	ended := now.Add(150 * time.Second)
	if n, err := store.ReleaseExportLease(ctx, db, "a", a.Generation, &ended); err != nil || n != 1 {
		t.Fatalf("release = %d, %v", n, err)
	}
	row, err := store.GetExportScheduler(ctx, db)
	if err != nil || row.Owner != "" || row.LeaseUntil != nil || row.LastBatchEndedAt == nil || !row.LastBatchEndedAt.Equal(ended) {
		t.Fatalf("released row = %+v, %v", row, err)
	}

	b, ok := acquire(t, db, "b", now.Add(160*time.Second))
	if !ok || b.Generation != 2 || b.TookOver || b.LastBatchEndedAt == nil || !b.LastBatchEndedAt.Equal(ended) {
		t.Fatalf("acquire after release = %+v, %v", b, ok)
	}
	c, ok := acquire(t, db, "c", now.Add(160*time.Second+90*time.Second))
	if !ok || c.Generation != 3 || !c.TookOver {
		t.Fatalf("takeover = %+v, %v", c, ok)
	}
	if n, err := store.ReleaseExportLease(ctx, db, "b", b.Generation, nil); err != nil || n != 0 {
		t.Fatalf("old owner released = %d, %v", n, err)
	}
	if n, err := store.ReleaseExportLease(ctx, db, "c", c.Generation, nil); err != nil || n != 1 {
		t.Fatalf("release without batch end = %d, %v", n, err)
	}
	if row, _ := store.GetExportScheduler(ctx, db); !row.LastBatchEndedAt.Equal(ended) {
		t.Fatalf("release without batch end changed it: %+v", row)
	}
}

func TestExportTransitions(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	if ok, err := store.HasExportWork(ctx, db); err != nil || ok {
		t.Fatalf("work on empty table = %v, %v", ok, err)
	}
	var ids []int64
	for range 4 {
		ids = append(ids, newRecordExport(t, db, g.ID, store.RecordExportQueued, now).ID)
	}
	if ok, err := store.HasExportWork(ctx, db); err != nil || !ok {
		t.Fatalf("work = %v, %v", ok, err)
	}
	q, err := store.ListQueuedExports(ctx, db, 3)
	if err != nil || len(q) != 3 || q[0].ID != ids[0] || q[2].ID != ids[2] {
		t.Fatalf("queued = %+v, %v", q, err)
	}
	const tok = "0123456789abcdef0123456789abcdef"
	for _, id := range ids[:3] {
		if n, err := store.StartRecordExport(ctx, db, id, 5, now, "main", tok); err != nil || n != 1 {
			t.Fatalf("start = %d, %v", n, err)
		}
	}
	if n, err := store.StartRecordExport(ctx, db, ids[0], 5, now, "main", tok); err != nil || n != 0 {
		t.Fatalf("start running = %d, %v", n, err)
	}
	r, _ := store.GetRecordExport(ctx, db, g.ID, ids[0])
	if r.Status != store.RecordExportRunning || r.Generation != 5 || r.AttemptNo != 1 || r.BackendID != "main" || r.ObjectToken != tok || !r.StartedAt.Equal(now) {
		t.Fatalf("started = %+v", r)
	}

	if n, err := store.SetExportProgress(ctx, db, ids[0], 4, 10); err != nil || n != 0 {
		t.Fatalf("progress with old generation = %d, %v", n, err)
	}
	if n, err := store.SetExportProgress(ctx, db, ids[0], 5, 10); err != nil || n != 1 {
		t.Fatalf("progress = %d, %v", n, err)
	}
	later := now.Add(time.Hour)
	res := store.ExportResult{Attempt: 1, Records: 12, SkippedRecords: 1, Images: 3, SkippedImages: 2, SizeBytes: 999, ExpiresAt: later.Add(7 * 24 * time.Hour)}
	if n, err := store.MarkExportReady(ctx, db, ids[0], 4, res, later); err != nil || n != 0 {
		t.Fatalf("ready with old generation = %d, %v", n, err)
	}
	if n, err := store.MarkExportReady(ctx, db, ids[0], 5, res, later); err != nil || n != 1 {
		t.Fatalf("ready = %d, %v", n, err)
	}
	r, _ = store.GetRecordExport(ctx, db, g.ID, ids[0])
	if r.Status != store.RecordExportReady || r.PublishedAttempt != 1 || r.RecordCount != 12 || r.SkippedRecords != 1 || r.ImageCount != 3 ||
		r.SkippedImages != 2 || r.SizeBytes != 999 || !r.ExpiresAt.Equal(res.ExpiresAt) || !r.AttemptEndedAt.Equal(later) || !r.CleanupDueAt.Equal(later) || r.ClosedAt != nil {
		t.Fatalf("ready row = %+v", r)
	}

	if n, err := store.MarkExportFailed(ctx, db, ids[1], 5, store.RecordExportEmpty, later); err != nil || n != 1 {
		t.Fatalf("failed = %d, %v", n, err)
	}
	r, _ = store.GetRecordExport(ctx, db, g.ID, ids[1])
	if r.Status != store.RecordExportFailed || r.FailReason != store.RecordExportEmpty || r.CountsTowardLimit || !r.ClosedAt.Equal(later) || !r.CleanupDueAt.Equal(later) {
		t.Fatalf("failed row = %+v", r)
	}

	if n, err := store.RequeueExport(ctx, db, ids[2], 5, later, false); err != nil || n != 1 {
		t.Fatalf("requeue = %d, %v", n, err)
	}
	r, _ = store.GetRecordExport(ctx, db, g.ID, ids[2])
	if r.Status != store.RecordExportQueued || r.FailureCount != 0 || !r.AttemptEndedAt.Equal(later) || !r.CleanupDueAt.Equal(later) || r.BackendID != "main" {
		t.Fatalf("requeued row = %+v", r)
	}
	for i, want := range []string{store.RecordExportQueued, store.RecordExportQueued, store.RecordExportFailed} {
		if n, err := store.StartRecordExport(ctx, db, ids[2], int64(6+i), later, "other", "ffffffffffffffffffffffffffffffff"); err != nil || n != 1 {
			t.Fatalf("restart = %d, %v", n, err)
		}
		if n, err := store.RequeueExport(ctx, db, ids[2], int64(6+i), later, true); err != nil || n != 1 {
			t.Fatalf("requeue with failure = %d, %v", n, err)
		}
		r, _ = store.GetRecordExport(ctx, db, g.ID, ids[2])
		if r.Status != want || r.FailureCount != i+1 || r.AttemptNo != i+2 || r.BackendID != "main" || r.ObjectToken != tok {
			t.Fatalf("after failure %d: %+v", i+1, r)
		}
	}
	if r.FailReason != store.RecordExportSystem || r.CountsTowardLimit || r.ClosedAt == nil {
		t.Fatalf("third failure = %+v", r)
	}

	tl := newRecordExport(t, db, g.ID, store.RecordExportQueued, now)
	store.StartRecordExport(ctx, db, tl.ID, 9, now, "main", tok)
	store.MarkExportFailed(ctx, db, tl.ID, 9, store.RecordExportTooLarge, later)
	if r, _ := store.GetRecordExport(ctx, db, g.ID, tl.ID); !r.CountsTowardLimit {
		t.Fatalf("too_large stopped counting: %+v", r)
	}
}

func TestRequeueAbandonedExports(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	fresh := newRecordExport(t, db, g.ID, store.RecordExportRunning, now)
	last := newRecordExport(t, db, g.ID, store.RecordExportRunning, now)
	db.Model(&store.RecordExport{}).Where("id = ?", last.ID).Update("failure_count", 2)
	queued := newRecordExport(t, db, g.ID, store.RecordExportQueued, now)
	if err := store.RequeueAbandonedExports(ctx, db, now); err != nil {
		t.Fatal(err)
	}
	r, _ := store.GetRecordExport(ctx, db, g.ID, fresh.ID)
	if r.Status != store.RecordExportQueued || r.FailureCount != 1 || !r.CleanupDueAt.Equal(now) {
		t.Fatalf("fresh = %+v", r)
	}
	r, _ = store.GetRecordExport(ctx, db, g.ID, last.ID)
	if r.Status != store.RecordExportFailed || r.FailReason != store.RecordExportSystem || r.CountsTowardLimit || r.FailureCount != 3 {
		t.Fatalf("third time = %+v", r)
	}
	r, _ = store.GetRecordExport(ctx, db, g.ID, queued.ID)
	if r.FailureCount != 0 || r.AttemptEndedAt != nil {
		t.Fatalf("queued row touched: %+v", r)
	}
}

func TestRevokeGroupExports(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	closed := now.Add(-time.Hour)
	ended := now.Add(-2 * time.Hour)
	by := int64(7)
	mk := func(gid int64, status string, cols map[string]any) int64 {
		e := newRecordExport(t, db, gid, status, now.Add(-time.Hour))
		cols["filter"], cols["submitted_by"], cols["submitted_by_name"] = `{"event":"message"}`, by, "Alice"
		cols["backend_id"], cols["object_token"], cols["attempt_no"] = "main", "0123456789abcdef0123456789abcdef", 2
		if err := db.Model(&store.RecordExport{}).Where("id = ?", e.ID).Updates(cols).Error; err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	ids := map[string]int64{
		store.RecordExportQueued:   mk(g.ID, store.RecordExportQueued, map[string]any{}),
		store.RecordExportRunning:  mk(g.ID, store.RecordExportRunning, map[string]any{"attempt_ended_at": ended}),
		store.RecordExportReady:    mk(g.ID, store.RecordExportReady, map[string]any{"published_attempt": 2, "expires_at": now.Add(time.Hour)}),
		store.RecordExportExpired:  mk(g.ID, store.RecordExportExpired, map[string]any{"closed_at": closed}),
		store.RecordExportDeleted:  mk(g.ID, store.RecordExportDeleted, map[string]any{"closed_at": closed}),
		store.RecordExportFailed:   mk(g.ID, store.RecordExportFailed, map[string]any{"closed_at": closed, "fail_reason": store.RecordExportTooLarge}),
		store.RecordExportCanceled: mk(g.ID, store.RecordExportCanceled, map[string]any{"closed_at": closed, "counts_toward_limit": false}),
	}
	keep := mk(other.ID, store.RecordExportReady, map[string]any{"expires_at": now.Add(time.Hour)})
	before := row(t, db, keep)

	if err := db.Transaction(func(tx *gorm.DB) error { return store.RevokeGroupExports(ctx, tx, g.ID, now) }); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		store.RecordExportQueued: store.RecordExportCanceled, store.RecordExportRunning: store.RecordExportCanceled,
		store.RecordExportReady: store.RecordExportDeleted, store.RecordExportExpired: store.RecordExportExpired,
		store.RecordExportDeleted: store.RecordExportDeleted, store.RecordExportFailed: store.RecordExportFailed,
		store.RecordExportCanceled: store.RecordExportCanceled,
	}
	for from, id := range ids {
		r := row(t, db, id)
		if r.Status != want[from] || r.CountsTowardLimit || !r.Purge || r.Filter != "{}" || r.SubmittedBy != nil || r.SubmittedByName != "" ||
			r.CleanupDueAt == nil || !r.CleanupDueAt.Equal(now) || r.ClosedAt == nil {
			t.Errorf("%s → %+v", from, r)
			continue
		}
		if r.BackendID != "main" || r.ObjectToken == "" || r.AttemptNo != 2 || r.GroupID != g.ID {
			t.Errorf("%s lost what cleanup needs: %+v", from, r)
		}
		switch from {
		case store.RecordExportQueued, store.RecordExportRunning, store.RecordExportReady:
			if !r.ClosedAt.Equal(now) {
				t.Errorf("%s closed_at = %v", from, r.ClosedAt)
			}
		default:
			if !r.ClosedAt.Equal(closed) {
				t.Errorf("%s closed_at moved to %v", from, r.ClosedAt)
			}
		}
	}
	if r := row(t, db, ids[store.RecordExportRunning]); r.AttemptEndedAt == nil || !r.AttemptEndedAt.Equal(now) {
		t.Errorf("running attempt_ended_at = %v", r.AttemptEndedAt)
	}
	if r := row(t, db, ids[store.RecordExportReady]); r.PublishedAttempt != 2 {
		t.Errorf("ready lost published_attempt: %+v", r)
	}
	if after := row(t, db, keep); !reflect.DeepEqual(after, before) {
		t.Errorf("other group's export changed:\n%+v\n%+v", before, after)
	}
}

func row(t *testing.T, db *gorm.DB, id int64) store.RecordExport {
	t.Helper()
	var r store.RecordExport
	if err := db.Take(&r, id).Error; err != nil {
		t.Fatal(err)
	}
	return r
}

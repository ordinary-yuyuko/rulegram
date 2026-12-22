package recordexports_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/exportpack"
	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

var tokenSeq atomic.Int64

func cleanRow(t *testing.T, db *gorm.DB, gid int64, cols map[string]any) store.RecordExport {
	t.Helper()
	e := store.RecordExport{GroupID: gid, SubmittedAt: t0, Filter: "{}", LimitMode: "all", Status: store.RecordExportQueued,
		CountsTowardLimit: true, MatchedCount: 1, BackendID: "main", ObjectToken: fmt.Sprintf("%032x", tokenSeq.Add(1))}
	if err := store.InsertRecordExport(context.Background(), db, &e); err != nil {
		t.Fatal(err)
	}
	if len(cols) > 0 {
		setRow(t, db, e.ID, cols)
	}
	return row(t, db, e.ID)
}

func key(r store.RecordExport, attempt int) string {
	return fmt.Sprintf("%s/%d.zip", r.ObjectToken, attempt)
}

func clean(t *testing.T, svc *recordexports.Service) {
	t.Helper()
	if err := svc.Clean(context.Background()); err != nil {
		t.Fatal(err)
	}
}

var long = t0.Add(-48 * time.Hour)

func TestCleanExpires(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	r := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportReady, "attempt_no": 1, "published_attempt": 1,
		"expires_at": t0, "attempt_ended_at": long})
	fresh := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportReady, "attempt_no": 1, "published_attempt": 1,
		"expires_at": t0.Add(time.Second), "attempt_ended_at": long})
	s.b.put(key(r, 1))
	s.b.put(key(fresh, 1))
	s.b.failDelete[key(r, 1)] = true

	clean(t, s.svc)
	got := row(t, s.db, r.ID)
	if got.Status != store.RecordExportExpired || !got.ClosedAt.Equal(t0) || got.CleanupDueAt == nil || !got.CleanupDueAt.Equal(t0) {
		t.Fatalf("expired with failing delete = %+v", got)
	}
	if _, ok := s.b.object(key(r, 1)); !ok {
		t.Fatal("object gone although delete failed")
	}
	if f := row(t, s.db, fresh.ID); f.Status != store.RecordExportReady || f.CleanupDueAt != nil {
		t.Fatalf("not yet expired = %+v", f)
	}
	if _, ok := s.b.object(key(fresh, 1)); !ok {
		t.Fatal("published object of a ready export deleted")
	}

	delete(s.b.failDelete, key(r, 1))
	s.clk.Set(t0.Add(10 * time.Minute))
	clean(t, s.svc)
	if got := row(t, s.db, r.ID); got.CleanupDueAt != nil {
		t.Fatalf("after second round = %+v", got)
	}
	if _, ok := s.b.object(key(r, 1)); ok {
		t.Fatal("expired object still there")
	}
}

func TestCleanLateUpload(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	ended := t0.Add(-time.Hour)
	r := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportFailed, "fail_reason": store.RecordExportSystem, "attempt_no": 1,
		"attempt_ended_at": ended, "closed_at": ended, "cleanup_due_at": ended})
	s.b.put(key(r, 1))
	clean(t, s.svc)
	got := row(t, s.db, r.ID)
	if got.CleanupDueAt == nil || !got.CleanupDueAt.Equal(ended.Add(24*time.Hour)) {
		t.Fatalf("cleanup_due_at = %v, want ended + 24h", got.CleanupDueAt)
	}
	if _, ok := s.b.object(key(r, 1)); ok {
		t.Fatal("object not deleted")
	}
	s.b.put(key(r, 1))
	s.clk.Set(ended.Add(24*time.Hour - time.Second))
	clean(t, s.svc)
	if _, ok := s.b.object(key(r, 1)); !ok {
		t.Fatal("deleted before cleanup_due_at")
	}
	s.clk.Set(ended.Add(24 * time.Hour))
	clean(t, s.svc)
	if got := row(t, s.db, r.ID); got.CleanupDueAt != nil {
		t.Fatalf("cleanup_due_at = %v, want nil", got.CleanupDueAt)
	}
	if _, ok := s.b.object(key(r, 1)); ok {
		t.Fatal("late upload not deleted")
	}
}

func TestCleanKeepsPublished(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	r := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportReady, "attempt_no": 2, "published_attempt": 2,
		"expires_at": t0.Add(time.Hour), "attempt_ended_at": long, "cleanup_due_at": t0})
	s.b.put(key(r, 1))
	s.b.put(key(r, 2))
	clean(t, s.svc)
	if _, ok := s.b.object(key(r, 1)); ok {
		t.Fatal("unpublished attempt left")
	}
	if _, ok := s.b.object(key(r, 2)); !ok {
		t.Fatal("published attempt deleted")
	}
	if got := row(t, s.db, r.ID); got.Status != store.RecordExportReady || got.CleanupDueAt != nil {
		t.Fatalf("row = %+v", got)
	}
}

func TestCleanAfterRepack(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	var died atomic.Bool
	recordexports.SetAfterPut(t, func(*recordexports.Service, int64) bool { return !died.Swap(true) })
	runBatch(t, s.svc)
	s.clk.Set(t0.Add(91 * time.Second))
	runBatch(t, s.svc)
	s.clk.Set(t0.Add(91*time.Second + 5*time.Minute))
	runBatch(t, s.svc)
	r := row(t, s.db, ex.ID)
	if r.Status != store.RecordExportReady || r.PublishedAttempt != 2 {
		t.Fatalf("not repacked: %+v", r)
	}
	s.clk.Set(t0.Add(48 * time.Hour))
	clean(t, s.svc)
	if _, ok := s.b.object(key(r, 1)); ok {
		t.Fatal("old attempt's object still there")
	}
	if _, ok := s.b.object(key(r, 2)); !ok {
		t.Fatal("new attempt's object deleted")
	}
}

func TestCleanHistory(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	old := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportCanceled, "closed_at": t0.Add(-90 * 24 * time.Hour)})
	young := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportExpired, "closed_at": t0.Add(-89 * 24 * time.Hour)})
	purged := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportDeleted, "closed_at": t0, "purge": true,
		"attempt_no": 1, "attempt_ended_at": long, "cleanup_due_at": t0})
	pending := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportDeleted, "closed_at": t0, "purge": true,
		"attempt_no": 1, "attempt_ended_at": t0.Add(-time.Hour), "cleanup_due_at": t0})
	ready := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportReady, "closed_at": t0.Add(-100 * 24 * time.Hour),
		"expires_at": t0.Add(time.Hour), "purge": true})
	s.b.put(key(purged, 1))
	clean(t, s.svc)
	exists := func(id int64) bool {
		var n int64
		s.db.Model(&store.RecordExport{}).Where("id = ?", id).Count(&n)
		return n == 1
	}
	if exists(old.ID) || exists(purged.ID) {
		t.Fatal("rows due for deletion are still there")
	}
	if !exists(young.ID) || !exists(pending.ID) || !exists(ready.ID) {
		t.Fatal("rows deleted too early")
	}
	if _, ok := s.b.object(key(purged, 1)); ok {
		t.Fatal("object of the purged row left")
	}
}

func TestCleanMissingBackend(t *testing.T) {
	s := newSched(t)
	var logs bytes.Buffer
	var mu sync.Mutex
	svc := recordexports.New(recordexports.Options{
		DB: s.db, Backends: exportstore.NewRegistry("main", map[string]exportstore.Backend{"main": s.b}), Location: shanghai,
		TempDir: s.tmp, Clock: s.clk.Now, Log: slog.New(slog.NewTextHandler(&lockedWriter{w: &logs, mu: &mu}, nil)),
	})
	g := newGroup(t, s.db, -100, "g")
	r := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportFailed, "closed_at": long, "attempt_no": 1, "attempt_ended_at": long,
		"cleanup_due_at": t0.Add(-time.Minute), "backend_id": "gone"})
	clean(t, svc)
	got := row(t, s.db, r.ID)
	if got.CleanupDueAt == nil || !got.CleanupDueAt.Equal(t0.Add(-time.Minute)) || got.Status != store.RecordExportFailed {
		t.Fatalf("row = %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "gone") {
		t.Fatalf("no warning: %s", logs.String())
	}
}

type lockedWriter struct {
	w  *bytes.Buffer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func TestCleanOrphanGroup(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	r := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportReady, "attempt_no": 1, "published_attempt": 1,
		"expires_at": t0.Add(time.Hour), "attempt_ended_at": long})
	s.b.put(key(r, 1))
	if err := s.db.Delete(&store.Group{}, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	clean(t, s.svc)
	var n int64
	s.db.Model(&store.RecordExport{}).Where("id = ?", r.ID).Count(&n)
	if n != 0 {
		t.Fatalf("orphan row = %+v", row(t, s.db, r.ID))
	}
	if _, ok := s.b.object(key(r, 1)); ok {
		t.Fatal("orphan's object left")
	}
}

func TestCleanSkipsRunningAndIsolatesFailures(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	running := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportRunning, "attempt_no": 2, "attempt_ended_at": long, "cleanup_due_at": t0})
	bad := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportCanceled, "closed_at": t0, "attempt_no": 1, "attempt_ended_at": long, "cleanup_due_at": t0})
	good := cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportCanceled, "closed_at": t0, "attempt_no": 1, "attempt_ended_at": long, "cleanup_due_at": t0})
	for _, k := range []string{key(running, 1), key(running, 2), key(bad, 1), key(good, 1)} {
		s.b.put(k)
	}
	s.b.failDelete[key(bad, 1)] = true
	clean(t, s.svc)
	if r := row(t, s.db, running.ID); r.CleanupDueAt == nil || !r.CleanupDueAt.Equal(t0) {
		t.Fatalf("running row touched: %+v", r)
	}
	for _, k := range []string{key(running, 1), key(running, 2), key(bad, 1)} {
		if _, ok := s.b.object(k); !ok {
			t.Fatalf("%s deleted", k)
		}
	}
	if r := row(t, s.db, bad.ID); r.CleanupDueAt == nil {
		t.Fatalf("failing row cleared: %+v", r)
	}
	if r := row(t, s.db, good.ID); r.CleanupDueAt != nil {
		t.Fatalf("good row not cleared: %+v", r)
	}
	if _, ok := s.b.object(key(good, 1)); ok {
		t.Fatal("good row's object left")
	}
}

func TestCleanAtMost200Rows(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	for range 201 {
		cleanRow(t, s.db, g.ID, map[string]any{"status": store.RecordExportExpired, "closed_at": t0, "attempt_no": 1, "attempt_ended_at": long, "cleanup_due_at": t0})
	}
	pending := func() int64 {
		var n int64
		s.db.Model(&store.RecordExport{}).Where("cleanup_due_at IS NOT NULL").Count(&n)
		return n
	}
	clean(t, s.svc)
	if n := pending(); n != 1 {
		t.Fatalf("pending after one round = %d, want 1", n)
	}
	clean(t, s.svc)
	if n := pending(); n != 0 {
		t.Fatalf("pending after two rounds = %d", n)
	}
}

func TestRevokeDuringPacking(t *testing.T) {
	recordexports.SetTiming(t, 10*time.Millisecond, time.Hour, time.Hour)
	s := newSched(t)
	a := newGroup(t, s.db, -100, "a")
	b := newGroup(t, s.db, -200, "b")
	addRecords(t, s.db, a.ID, 1, "message")
	addRecords(t, s.db, b.ID, 1, "message")
	ea := mustSubmit(t, s.svc, a.ID)
	eb := mustSubmit(t, s.svc, b.ID)
	started := make(chan struct{})
	recordexports.SetBuild(t, func(ctx context.Context, d exportpack.Deps, in exportpack.Input, p func(exportpack.Progress)) (*exportpack.Artifact, error) {
		if in.Group.ID != a.ID {
			return exportpack.Build(ctx, d, in, p)
		}
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	done := goRunBatch(s.svc)
	<-started
	if err := s.db.Transaction(func(tx *gorm.DB) error { return store.RevokeGroupExports(context.Background(), tx, a.ID, s.clk.Now()) }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("revoked export did not stop")
	}
	if r := row(t, s.db, ea.ID); r.Status != store.RecordExportCanceled || !r.Purge {
		t.Fatalf("revoked = %+v", r)
	}
	if r := row(t, s.db, eb.ID); r.Status != store.RecordExportReady {
		t.Fatalf("other group = %+v", r)
	}
}

package recordexports_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/exportpack"
	"github.com/madousho-ai/madoumaki/internal/exportstore"
	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type schedBackend struct {
	mu         sync.Mutex
	objects    map[string][]byte
	puts       []string
	deletes    []string
	fail       error
	failDelete map[string]bool
	gate       chan struct{}
	delay      time.Duration
}

func newSchedBackend() *schedBackend {
	return &schedBackend{objects: map[string][]byte{}, failDelete: map[string]bool{}}
}

func (b *schedBackend) Put(ctx context.Context, key string, f *os.File, _ int64) error {
	b.mu.Lock()
	b.puts = append(b.puts, key)
	gate, delay, fail := b.gate, b.delay, b.fail
	b.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if delay > 0 {
		<-time.After(delay)
	}
	if fail != nil {
		return fail
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.objects[key] = data
	b.mu.Unlock()
	return nil
}

func (b *schedBackend) Download(context.Context, string, exportstore.DownloadOptions) (exportstore.Download, error) {
	return exportstore.Download{}, errors.New("not used")
}

func (b *schedBackend) Delete(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deletes = append(b.deletes, key)
	if b.failDelete[key] {
		return errors.New("delete failed")
	}
	delete(b.objects, key)
	return nil
}

func (b *schedBackend) put(key string) {
	b.mu.Lock()
	b.objects[key] = []byte("x")
	b.mu.Unlock()
}

func (b *schedBackend) object(key string) ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.objects[key]
	return d, ok
}

func (b *schedBackend) putCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.puts)
}

type sched struct {
	db  *gorm.DB
	svc *recordexports.Service
	clk *clock
	b   *schedBackend
	tmp string
}

func newSchedService(t *testing.T, db *gorm.DB, clk *clock, b *schedBackend, tmp string) *recordexports.Service {
	t.Helper()
	return recordexports.New(recordexports.Options{
		DB:       db,
		Backends: exportstore.NewRegistry("main", map[string]exportstore.Backend{"main": b}),
		Location: shanghai,
		TempDir:  tmp,
		Clock:    clk.Now,
	})
}

func configure(t *testing.T, svc *recordexports.Service, f func(*recordexports.Settings)) {
	t.Helper()
	s := recordexports.Settings{WindowStart: "00:00", WindowEnd: "00:00", Concurrency: 4, BatchGapMinutes: 5,
		LimitCount: -1, LimitPeriod: "day", TTLDays: 7, MaxBytes: 2147483648}
	if f != nil {
		f(&s)
	}
	if err := svc.SetSettings(context.Background(), s, 1); err != nil {
		t.Fatal(err)
	}
}

func newSched(t *testing.T) sched {
	t.Helper()
	db := testutil.OpenTestDB(t)
	clk := &clock{t: t0}
	b := newSchedBackend()
	tmp := t.TempDir()
	s := sched{db: db, svc: newSchedService(t, db, clk, b, tmp), clk: clk, b: b, tmp: tmp}
	configure(t, s.svc, nil)
	return s
}

func row(t *testing.T, db *gorm.DB, id int64) store.RecordExport {
	t.Helper()
	var r store.RecordExport
	if err := db.Take(&r, id).Error; err != nil {
		t.Fatal(err)
	}
	return r
}

func statuses(t *testing.T, db *gorm.DB) map[string]int {
	t.Helper()
	var rows []store.RecordExport
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, r := range rows {
		out[r.Status]++
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		<-tick.C
	}
}

func runBatch(t *testing.T, svc *recordexports.Service) {
	t.Helper()
	if err := svc.RunBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func goRunBatch(svc *recordexports.Service) <-chan error {
	done := make(chan error, 1)
	go func() { done <- svc.RunBatch(context.Background()) }()
	return done
}

func scheduler(t *testing.T, db *gorm.DB) store.RecordExportScheduler {
	t.Helper()
	s, err := store.GetExportScheduler(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return *s
}

func tempFiles(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func TestRunBatchPacks(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 3, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	runBatch(t, s.svc)

	r := row(t, s.db, ex.ID)
	if r.Status != store.RecordExportReady || r.AttemptNo != 1 || r.PublishedAttempt != 1 || r.RecordCount != 3 || r.ProgressRecords != 3 ||
		r.BackendID != "main" || len(r.ObjectToken) != 32 || r.SizeBytes == 0 || !r.ExpiresAt.Equal(t0.Add(7*24*time.Hour)) || r.Generation != 1 {
		t.Fatalf("row = %+v", r)
	}
	data, ok := s.b.object(r.ObjectToken + "/1.zip")
	if !ok || int64(len(data)) != r.SizeBytes {
		t.Fatalf("object missing or wrong size: %v %d", ok, len(data))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) == 0 {
		t.Fatalf("zip = %v", err)
	}
	if names := tempFiles(t, s.tmp); len(names) != 0 {
		t.Fatalf("temp files left: %v", names)
	}
	sc := scheduler(t, s.db)
	if sc.Owner != "" || sc.LeaseUntil != nil || sc.LastBatchEndedAt == nil || !sc.LastBatchEndedAt.Equal(t0) || sc.Generation != 1 {
		t.Fatalf("scheduler = %+v", sc)
	}

	runBatch(t, s.svc)
	if sc := scheduler(t, s.db); sc.Generation != 1 {
		t.Fatalf("nothing queued, but the lease was taken: %+v", sc)
	}
}

func TestRunBatchConcurrencyAndGap(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	var ids []int64
	for range 6 {
		ids = append(ids, mustSubmit(t, s.svc, g.ID).ID)
	}
	s.b.gate = make(chan struct{})
	done := goRunBatch(s.svc)
	waitFor(t, "four running", func() bool { return statuses(t, s.db)[store.RecordExportRunning] == 4 })
	runBatch(t, s.svc)
	if st := statuses(t, s.db); st[store.RecordExportRunning] != 4 || st[store.RecordExportQueued] != 2 {
		t.Fatalf("second batch while the first runs: %v", st)
	}
	for _, id := range ids[:4] {
		if row(t, s.db, id).Status != store.RecordExportRunning {
			t.Fatalf("export %d is not among the first four", id)
		}
	}
	close(s.b.gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := statuses(t, s.db); st[store.RecordExportReady] != 4 || st[store.RecordExportQueued] != 2 {
		t.Fatalf("after the first batch: %v", st)
	}
	s.clk.Set(t0.Add(5*time.Minute - time.Second))
	runBatch(t, s.svc)
	if st := statuses(t, s.db); st[store.RecordExportQueued] != 2 {
		t.Fatalf("batch opened before the gap: %v", st)
	}
	s.clk.Set(t0.Add(5 * time.Minute))
	runBatch(t, s.svc)
	if st := statuses(t, s.db); st[store.RecordExportReady] != 6 {
		t.Fatalf("after the gap: %v", st)
	}
}

func TestRunBatchFinishesPastWindowEnd(t *testing.T) {
	s := newSched(t)
	configure(t, s.svc, func(c *recordexports.Settings) { c.WindowStart, c.WindowEnd, c.BatchGapMinutes = "03:00", "06:00", 0 })
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	start := time.Date(2026, 12, 23, 5, 59, 0, 0, shanghai)
	s.clk.Set(start.Add(-3 * time.Hour))
	ex := mustSubmit(t, s.svc, g.ID)
	runBatch(t, s.svc)
	if r := row(t, s.db, ex.ID); r.Status != store.RecordExportQueued {
		t.Fatalf("opened outside the window: %+v", r)
	}
	s.clk.Set(start)
	s.b.gate = make(chan struct{})
	done := goRunBatch(s.svc)
	waitFor(t, "running", func() bool { return row(t, s.db, ex.ID).Status == store.RecordExportRunning })
	s.clk.Set(start.Add(2 * time.Minute))
	close(s.b.gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r := row(t, s.db, ex.ID); r.Status != store.RecordExportReady {
		t.Fatalf("batch did not finish: %+v", r)
	}
	next := mustSubmit(t, s.svc, g.ID)
	runBatch(t, s.svc)
	if r := row(t, s.db, next.ID); r.Status != store.RecordExportQueued {
		t.Fatalf("opened after the window ended: %+v", r)
	}
}

func expireLease(t *testing.T, db *gorm.DB, at time.Time) {
	t.Helper()
	if err := db.Model(&store.RecordExportScheduler{}).Where("id = 1").
		Updates(map[string]any{"owner": "dead", "lease_until": at.Add(-time.Second), "generation": gorm.Expr("generation + 1")}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestRunBatchThirdTakeoverFails(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	waiting := mustSubmit(t, s.svc, g.ID)
	setRow(t, s.db, ex.ID, map[string]any{"status": store.RecordExportRunning, "failure_count": 2, "attempt_no": 3})
	expireLease(t, s.db, t0)
	runBatch(t, s.svc)
	r := row(t, s.db, ex.ID)
	if r.Status != store.RecordExportFailed || r.FailReason != store.RecordExportSystem || r.CountsTowardLimit || r.FailureCount != 3 {
		t.Fatalf("row = %+v", r)
	}
	if w := row(t, s.db, waiting.ID); w.Status != store.RecordExportQueued {
		t.Fatalf("batch opened in the takeover round: %+v", w)
	}
	if sc := scheduler(t, s.db); sc.Owner != "" || sc.LeaseUntil != nil || !sc.LastBatchEndedAt.Equal(t0) {
		t.Fatalf("scheduler = %+v", sc)
	}
}

func TestRunBatchShutdown(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 2, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	s.b.gate = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.svc.RunBatch(ctx) }()
	waitFor(t, "put", func() bool { return s.b.putCount() == 1 })
	cancel()
	<-done
	r := row(t, s.db, ex.ID)
	if r.Status != store.RecordExportQueued || r.FailureCount != 0 || r.AttemptEndedAt == nil {
		t.Fatalf("row = %+v", r)
	}
	if sc := scheduler(t, s.db); sc.Owner != "" || sc.LeaseUntil != nil || sc.LastBatchEndedAt == nil {
		t.Fatalf("scheduler = %+v", sc)
	}
	if names := tempFiles(t, s.tmp); len(names) != 0 {
		t.Fatalf("temp files left: %v", names)
	}
}

func TestRunBatchPutFails(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	s.b.fail = errors.New("disk full")
	runBatch(t, s.svc)
	r := row(t, s.db, ex.ID)
	if r.Status != store.RecordExportQueued || r.FailureCount != 1 || s.b.putCount() != 3 {
		t.Fatalf("row = %+v, puts = %d", r, s.b.putCount())
	}
	if len(s.b.objects) != 0 {
		t.Fatalf("objects = %v", s.b.objects)
	}
	if names := tempFiles(t, s.tmp); len(names) != 0 {
		t.Fatalf("temp files left: %v", names)
	}
}

func TestRunBatchDiesAfterPut(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 2, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	var died atomic.Bool
	recordexports.SetAfterPut(t, func(*recordexports.Service, int64) bool { return !died.Swap(true) })
	runBatch(t, s.svc)
	r := row(t, s.db, ex.ID)
	if r.Status != store.RecordExportRunning {
		t.Fatalf("row after the process died = %+v", r)
	}
	if _, ok := s.b.object(r.ObjectToken + "/1.zip"); !ok {
		t.Fatal("first attempt was not uploaded")
	}
	s.clk.Set(t0.Add(91 * time.Second))
	runBatch(t, s.svc)
	if r := row(t, s.db, ex.ID); r.Status != store.RecordExportQueued || r.FailureCount != 1 {
		t.Fatalf("after takeover = %+v", r)
	}
	s.clk.Set(t0.Add(91*time.Second + 5*time.Minute))
	runBatch(t, s.svc)
	r2 := row(t, s.db, ex.ID)
	if r2.Status != store.RecordExportReady || r2.PublishedAttempt != 2 || r2.ObjectToken != r.ObjectToken || r2.RecordCount != 2 {
		t.Fatalf("after repacking = %+v", r2)
	}
	if _, ok := s.b.object(r.ObjectToken + "/2.zip"); !ok {
		t.Fatal("second attempt was not uploaded")
	}
}

func TestRunBatchBuildFailures(t *testing.T) {
	for _, c := range []struct {
		err    error
		reason string
		counts bool
	}{
		{exportpack.ErrTooLarge, store.RecordExportTooLarge, true},
		{exportpack.ErrEmpty, store.RecordExportEmpty, false},
		{exportpack.ErrUnreadable, store.RecordExportUnreadable, false},
	} {
		t.Run(c.reason, func(t *testing.T) {
			s := newSched(t)
			g := newGroup(t, s.db, -100, "g")
			addRecords(t, s.db, g.ID, 1, "message")
			ex := mustSubmit(t, s.svc, g.ID)
			recordexports.SetBuild(t, func(context.Context, exportpack.Deps, exportpack.Input, func(exportpack.Progress)) (*exportpack.Artifact, error) {
				return nil, c.err
			})
			runBatch(t, s.svc)
			r := row(t, s.db, ex.ID)
			if r.Status != store.RecordExportFailed || r.FailReason != c.reason || r.CountsTowardLimit != c.counts || r.ClosedAt == nil || s.b.putCount() != 0 {
				t.Fatalf("row = %+v", r)
			}
		})
	}
}

func TestRunBatchIDTableTooLarge(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	recordexports.SetBuild(t, func(context.Context, exportpack.Deps, exportpack.Input, func(exportpack.Progress)) (*exportpack.Artifact, error) {
		return nil, errors.Join(errors.New("id table"), exportpack.ErrTooLarge)
	})
	runBatch(t, s.svc)
	if r := row(t, s.db, ex.ID); r.Status != store.RecordExportFailed || r.FailReason != store.RecordExportTooLarge || !r.CountsTowardLimit {
		t.Fatalf("row = %+v", r)
	}
}

func TestRunBatchBotLeft(t *testing.T) {
	s := newSched(t)
	gone := newGroup(t, s.db, -100, "gone")
	stay := newGroup(t, s.db, -200, "stay")
	addRecords(t, s.db, gone.ID, 1, "message")
	addRecords(t, s.db, stay.ID, 1, "message")
	a := mustSubmit(t, s.svc, gone.ID)
	b := mustSubmit(t, s.svc, stay.ID)
	if err := s.db.Model(&store.Group{}).Where("id = ?", gone.ID).Update("bot_status", store.BotStatusLeft).Error; err != nil {
		t.Fatal(err)
	}
	runBatch(t, s.svc)
	if r := row(t, s.db, a.ID); r.Status != store.RecordExportCanceled || r.CountsTowardLimit || r.ClosedAt == nil || r.AttemptNo != 0 {
		t.Fatalf("bot left = %+v", r)
	}
	if r := row(t, s.db, b.ID); r.Status != store.RecordExportReady {
		t.Fatalf("other = %+v", r)
	}
}

func TestRunBatchCleansTempDir(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	mustSubmit(t, s.svc, g.ID)
	for _, n := range []string{"madoumaki-export-99-1.jsonl", "madoumaki-export-98-2.zip", "other.txt", "madoumaki-export-x.zip"} {
		if err := os.WriteFile(filepath.Join(s.tmp, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runBatch(t, s.svc)
	names := tempFiles(t, s.tmp)
	if len(names) != 2 || names[0] != "madoumaki-export-x.zip" || names[1] != "other.txt" {
		t.Fatalf("temp dir = %v", names)
	}
}

func TestRunBatchAttemptTimeout(t *testing.T) {
	recordexports.SetTiming(t, 20*time.Second, 60*time.Second, 100*time.Millisecond)
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	s.b.gate = make(chan struct{})
	runBatch(t, s.svc)
	if r := row(t, s.db, ex.ID); r.Status != store.RecordExportQueued || r.FailureCount != 1 {
		t.Fatalf("row = %+v", r)
	}
	if names := tempFiles(t, s.tmp); len(names) != 0 {
		t.Fatalf("temp files left: %v", names)
	}
}

func failReadyUpdate(t *testing.T, db *gorm.DB, before bool) {
	t.Helper()
	f := func(d *gorm.DB) {
		if m, ok := d.Statement.Dest.(map[string]any); ok && d.Statement.Table == "record_exports" && m["status"] == store.RecordExportReady {
			_ = d.AddError(errors.New("connection reset"))
		}
	}
	var err error
	if before {
		err = db.Callback().Update().Before("gorm:update").Register("fail_ready", f)
	} else {
		err = db.Callback().Update().After("gorm:update").Register("fail_ready", f)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunBatchReadyUpdateErrorRereads(t *testing.T) {
	t.Run("applied", func(t *testing.T) {
		s := newSched(t)
		g := newGroup(t, s.db, -100, "g")
		addRecords(t, s.db, g.ID, 1, "message")
		ex := mustSubmit(t, s.svc, g.ID)
		failReadyUpdate(t, s.db, false)
		runBatch(t, s.svc)
		if r := row(t, s.db, ex.ID); r.Status != store.RecordExportReady || r.FailureCount != 0 || r.PublishedAttempt != 1 {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("not applied", func(t *testing.T) {
		s := newSched(t)
		g := newGroup(t, s.db, -100, "g")
		addRecords(t, s.db, g.ID, 1, "message")
		ex := mustSubmit(t, s.svc, g.ID)
		failReadyUpdate(t, s.db, true)
		runBatch(t, s.svc)
		if r := row(t, s.db, ex.ID); r.Status != store.RecordExportQueued || r.FailureCount != 1 || r.PublishedAttempt != 0 {
			t.Fatalf("row = %+v", r)
		}
	})
}

func TestRunBatchSettingsTiming(t *testing.T) {
	s := newSched(t)
	g := newGroup(t, s.db, -100, "g")
	addRecords(t, s.db, g.ID, 1, "message")
	ex := mustSubmit(t, s.svc, g.ID)
	var gotMax int64
	recordexports.SetBuild(t, func(ctx context.Context, d exportpack.Deps, in exportpack.Input, p func(exportpack.Progress)) (*exportpack.Artifact, error) {
		gotMax = in.MaxBytes
		configure(t, s.svc, func(c *recordexports.Settings) { c.MaxBytes, c.TTLDays = 104857600, 1 })
		return exportpack.Build(ctx, d, in, p)
	})
	finished := t0.Add(time.Minute)
	recordexports.SetAfterPut(t, func(*recordexports.Service, int64) bool { s.clk.Set(finished); return false })
	runBatch(t, s.svc)
	if gotMax != 2147483648 {
		t.Fatalf("max bytes = %d, want the value at batch start", gotMax)
	}
	if r := row(t, s.db, ex.ID); r.Status != store.RecordExportReady || !r.ExpiresAt.Equal(finished.Add(24*time.Hour)) {
		t.Fatalf("row = %+v, want ttl read when done", r)
	}
}

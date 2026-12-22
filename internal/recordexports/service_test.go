package recordexports_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

var shanghai = mustLoc("Asia/Shanghai")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

type fakeBackend struct {
	mu   sync.Mutex
	keys []string
	opts []exportstore.DownloadOptions
	err  error
}

func (b *fakeBackend) Put(context.Context, string, *os.File, int64) error { return nil }
func (b *fakeBackend) Delete(context.Context, string) error               { return nil }

func (b *fakeBackend) Download(_ context.Context, key string, o exportstore.DownloadOptions) (exportstore.Download, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.keys = append(b.keys, key)
	b.opts = append(b.opts, o)
	if b.err != nil {
		return exportstore.Download{}, b.err
	}
	return exportstore.Download{URL: "https://s3.test/" + key, Size: 42}, nil
}

type env struct {
	db      *gorm.DB
	svc     *recordexports.Service
	clk     *clock
	backend *fakeBackend
}

var t0 = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func newService(db *gorm.DB, clk *clock, b *fakeBackend, current string) *recordexports.Service {
	backends := map[string]exportstore.Backend{}
	if b != nil {
		backends["main"] = b
	}
	return recordexports.New(recordexports.Options{
		DB:       db,
		Backends: exportstore.NewRegistry(current, backends),
		Location: shanghai,
		TempDir:  os.TempDir(),
		Clock:    clk.Now,
	})
}

func newEnv(t *testing.T) env {
	t.Helper()
	db := testutil.OpenTestDB(t)
	clk := &clock{t: t0}
	b := &fakeBackend{}
	return env{db: db, svc: newService(db, clk, b, "main"), clk: clk, backend: b}
}

func newGroup(t *testing.T, db *gorm.DB, chatID int64, title string) store.Group {
	t.Helper()
	g := store.Group{ChatID: chatID, Title: title, Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: t0}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func addRecords(t *testing.T, db *gorm.DB, groupID int64, n int, event string, labels ...string) []int64 {
	t.Helper()
	ctx := context.Background()
	var v store.BlueprintVersion
	err := db.Where("group_id = ?", groupID).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		v = store.BlueprintVersion{BlueprintID: 1000 + groupID, GroupID: groupID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: t0}
		err = db.Omit("Group").Create(&v).Error
	}
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for range n {
		r := store.ExecutionRecord{CreatedAt: t0, GroupID: groupID, BlueprintID: v.BlueprintID, BlueprintName: "bp", VersionID: v.ID,
			Event: event, Trigger: "auto", TaskID: "task", Summary: "{}", Trace: `{"v":3}`}
		if err := store.InsertRecord(ctx, db, &r); err != nil {
			t.Fatal(err)
		}
		if err := store.InsertRecordLabels(ctx, db, r.ID, groupID, labels); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	return ids
}

func all() recordexports.SubmitInput {
	return recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "all"}}}
}

func submit(t *testing.T, svc *recordexports.Service, groupID int64) (recordexports.Export, error) {
	t.Helper()
	return svc.Submit(context.Background(), groupID, recordexports.Submitter{ID: 7, Name: "Alice"}, all(), nil)
}

func mustSubmit(t *testing.T, svc *recordexports.Service, groupID int64) recordexports.Export {
	t.Helper()
	e, err := submit(t, svc, groupID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func reason(err error) string {
	var oe *recordexports.OpError
	if errors.As(err, &oe) {
		return oe.Reason
	}
	return ""
}

func setRow(t *testing.T, db *gorm.DB, id int64, cols map[string]any) {
	t.Helper()
	if err := db.Model(&store.RecordExport{}).Where("id = ?", id).Updates(cols).Error; err != nil {
		t.Fatal(err)
	}
}

func setLimit(t *testing.T, svc *recordexports.Service, count int, period string) {
	t.Helper()
	ctx := context.Background()
	s, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.LimitCount, s.LimitPeriod = count, period
	if err := svc.SetSettings(ctx, s, 1); err != nil {
		t.Fatal(err)
	}
}

func TestEnabled(t *testing.T) {
	db := testutil.OpenTestDB(t)
	clk := &clock{t: t0}
	if !newService(db, clk, &fakeBackend{}, "main").Enabled() {
		t.Error("configured backend not enabled")
	}
	if newService(db, clk, &fakeBackend{}, "").Enabled() {
		t.Error("empty backend enabled")
	}
	if newService(db, clk, nil, "main").Enabled() {
		t.Error("missing backend enabled")
	}
}

func TestPreview(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	g := newGroup(t, e.db, -100, "g")
	other := newGroup(t, e.db, -200, "o")
	addRecords(t, e.db, g.ID, 3, "message", "ad")
	addRecords(t, e.db, g.ID, 2, "member_join")
	addRecords(t, e.db, other.ID, 4, "message", "ad")

	for _, c := range []struct {
		q             recordexports.Query
		matched, will int64
	}{
		{recordexports.Query{Limit: recordexports.Limit{Mode: "all"}}, 5, 5},
		{recordexports.Query{Limit: recordexports.Limit{Mode: "newest", N: 2}}, 5, 2},
		{recordexports.Query{Limit: recordexports.Limit{Mode: "oldest", N: 9}}, 5, 5},
		{recordexports.Query{Filter: recordexports.Filter{Labels: []string{"ad"}}, Limit: recordexports.Limit{Mode: "all"}}, 3, 3},
		{recordexports.Query{Filter: recordexports.Filter{Event: "member_join"}, Limit: recordexports.Limit{Mode: "oldest", N: 1}}, 2, 1},
	} {
		p, err := e.svc.Preview(ctx, g.ID, c.q)
		if err != nil || p.Matched != c.matched || p.WillExport != c.will {
			t.Errorf("preview %+v = %+v, %v", c.q, p, err)
		}
	}
	if _, err := e.svc.Preview(ctx, g.ID, recordexports.Query{Limit: recordexports.Limit{Mode: "newest"}}); reason(err) != recordexports.ReasonInvalidInput {
		t.Errorf("preview with n = 0: %v", err)
	}
}

func TestList(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	g := newGroup(t, e.db, -100, "g")
	other := newGroup(t, e.db, -200, "o")
	addRecords(t, e.db, g.ID, 2, "message")
	addRecords(t, e.db, other.ID, 2, "message")
	setLimit(t, e.svc, -1, "day")

	a := mustSubmit(t, e.svc, g.ID)
	o := mustSubmit(t, e.svc, other.ID)
	b := mustSubmit(t, e.svc, g.ID)
	r := mustSubmit(t, e.svc, g.ID)
	exp := t0.Add(48 * time.Hour)
	setRow(t, e.db, r.ID, map[string]any{"status": store.RecordExportReady, "record_count": 2, "skipped_records": 1, "image_count": 3,
		"skipped_images": 4, "size_bytes": 99, "expires_at": exp})
	p := mustSubmit(t, e.svc, g.ID)
	setRow(t, e.db, p.ID, map[string]any{"purge": true})
	if a.Ahead == nil || *a.Ahead != 0 {
		t.Errorf("first submit ahead = %v", a.Ahead)
	}
	_ = o

	l, err := e.svc.List(ctx, g.ID, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if l.Total != 3 || l.Page != 1 || l.Limit != 2 || len(l.Items) != 2 || l.Items[0].ID != r.ID || l.Items[1].ID != b.ID {
		t.Fatalf("list page 1 = %+v", l)
	}
	if it := l.Items[1]; it.Ahead == nil || *it.Ahead != 2 || it.Status != store.RecordExportQueued || it.Records != nil || it.SizeBytes != nil || it.ExpiresAt != nil {
		t.Errorf("queued item = %+v", it)
	}
	if it := l.Items[0]; it.Ahead != nil || it.Records == nil || *it.Records != 2 || *it.SkippedRecords != 1 || *it.Images != 3 || *it.SkippedImages != 4 ||
		*it.SizeBytes != 99 || it.ExpiresAt == nil || !it.ExpiresAt.Equal(exp) {
		t.Errorf("ready item = %+v", it)
	}
	if it := l.Items[0]; it.SubmittedBy == nil || it.SubmittedBy.ID != 7 || it.SubmittedBy.Name != "Alice" || it.Limit.Mode != "all" || it.Matched != 2 || !it.CountsTowardLimit {
		t.Errorf("item fields = %+v", it)
	}
	l2, err := e.svc.List(ctx, g.ID, 2, 2)
	if err != nil || len(l2.Items) != 1 || l2.Items[0].ID != a.ID || *l2.Items[0].Ahead != 0 {
		t.Fatalf("list page 2 = %+v, %v", l2, err)
	}

	if l.Quota.Limit != -1 || l.Quota.Period != "day" || l.Quota.Used != 3 {
		t.Errorf("quota = %+v", l.Quota)
	}
	wantReset := time.Date(2026, 12, 23, 0, 0, 0, 0, shanghai)
	if !l.Quota.ResetsAt.Equal(wantReset) {
		t.Errorf("resets_at = %v, want %v", l.Quota.ResetsAt, wantReset)
	}
	if l.Window.Start != "03:00" || l.Window.End != "06:00" || l.Window.Timezone != "Asia/Shanghai" {
		t.Errorf("window = %+v", l.Window)
	}
	if l.Window.Open || l.Window.NextOpenAt == nil || !l.Window.NextOpenAt.Equal(time.Date(2026, 12, 23, 3, 0, 0, 0, shanghai)) {
		t.Errorf("closed window = %+v", l.Window)
	}
	e.clk.Set(time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC))
	if lo, err := e.svc.List(ctx, g.ID, 1, 2); err != nil || !lo.Window.Open || lo.Window.NextOpenAt == nil ||
		!lo.Window.NextOpenAt.Equal(time.Date(2026, 12, 24, 3, 0, 0, 0, shanghai)) {
		t.Errorf("open window = %+v, %v", lo.Window, err)
	}
	e.clk.Set(t0)
	if l.MaxBytes != 2147483648 {
		t.Errorf("max_bytes = %d", l.MaxBytes)
	}

	setLimit(t, e.svc, 2, "week")
	l, err = e.svc.List(ctx, g.ID, 1, 20)
	if err != nil || l.Quota.Limit != 2 || l.Quota.Period != "week" || !l.Quota.ResetsAt.Equal(time.Date(2026, 12, 28, 0, 0, 0, 0, shanghai)) {
		t.Errorf("weekly quota = %+v, %v", l.Quota, err)
	}
}

func TestCancel(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	g := newGroup(t, e.db, -100, "g")
	other := newGroup(t, e.db, -200, "o")
	addRecords(t, e.db, g.ID, 1, "message")
	setLimit(t, e.svc, -1, "day")
	q := mustSubmit(t, e.svc, g.ID)
	r := mustSubmit(t, e.svc, g.ID)
	setRow(t, e.db, r.ID, map[string]any{"status": store.RecordExportRunning})
	p := mustSubmit(t, e.svc, g.ID)
	setRow(t, e.db, p.ID, map[string]any{"purge": true})

	if err := e.svc.Cancel(ctx, other.ID, q.ID); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("other group: %v", err)
	}
	if err := e.svc.Cancel(ctx, g.ID, 9999); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if err := e.svc.Cancel(ctx, g.ID, r.ID); !errors.Is(err, recordexports.ErrNotQueued) {
		t.Errorf("running: %v", err)
	}
	if err := e.svc.Cancel(ctx, g.ID, q.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Cancel(ctx, g.ID, q.ID); !errors.Is(err, recordexports.ErrNotQueued) {
		t.Errorf("twice: %v", err)
	}
	row, _ := store.GetRecordExport(ctx, e.db, g.ID, q.ID)
	if row.Status != store.RecordExportCanceled || row.CountsTowardLimit || row.ClosedAt == nil || !row.ClosedAt.Equal(t0) {
		t.Errorf("canceled row = %+v", row)
	}
	if err := e.svc.Cancel(ctx, g.ID, p.ID); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("purged: %v", err)
	}
}

func TestDelete(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	g := newGroup(t, e.db, -100, "g")
	other := newGroup(t, e.db, -200, "o")
	addRecords(t, e.db, g.ID, 1, "message")
	setLimit(t, e.svc, -1, "day")
	q := mustSubmit(t, e.svc, g.ID)
	r := mustSubmit(t, e.svc, g.ID)
	setRow(t, e.db, r.ID, map[string]any{"status": store.RecordExportReady, "expires_at": t0.Add(time.Hour)})

	if err := e.svc.Delete(ctx, other.ID, r.ID); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("other group: %v", err)
	}
	if err := e.svc.Delete(ctx, g.ID, q.ID); !errors.Is(err, recordexports.ErrNotReady) {
		t.Errorf("queued: %v", err)
	}
	if err := e.svc.Delete(ctx, g.ID, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx, g.ID, r.ID); !errors.Is(err, recordexports.ErrNotReady) {
		t.Errorf("twice: %v", err)
	}
	row, _ := store.GetRecordExport(ctx, e.db, g.ID, r.ID)
	if row.Status != store.RecordExportDeleted || !row.CountsTowardLimit || row.CleanupDueAt == nil || !row.CleanupDueAt.Equal(t0) {
		t.Errorf("deleted row = %+v", row)
	}
}

func TestDownload(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	g := newGroup(t, e.db, -100, `a/b:"c"`)
	other := newGroup(t, e.db, -200, "o")
	addRecords(t, e.db, g.ID, 1, "message")
	setLimit(t, e.svc, -1, "day")
	const token = "0123456789abcdef0123456789abcdef"
	ready := func(redaction *[]string, expires time.Time) recordexports.Export {
		in := all()
		in.Redaction = redaction
		ex, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7, Name: "A"}, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		setRow(t, e.db, ex.ID, map[string]any{"status": store.RecordExportReady, "expires_at": expires, "backend_id": "main",
			"object_token": token, "published_attempt": 2, "attempt_no": 3})
		return ex
	}
	e.clk.Set(time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC))
	plain := ready(nil, t0.Add(24*time.Hour))
	grp := ready(&[]string{"group"}, t0.Add(8*time.Hour+time.Minute))
	names := ready(&[]string{"names"}, t0.Add(24*time.Hour))

	d, err := e.svc.Download(ctx, g.ID, plain.ID)
	if err != nil || d.URL != "https://s3.test/"+token+"/2.zip" {
		t.Fatalf("download = %+v, %v", d, err)
	}
	if o := e.backend.opts[0]; o.FileName != "a_b__c_-执行记录-2026-12-23.zip" || o.TTL != 5*time.Minute {
		t.Errorf("plain options = %+v", o)
	}
	if _, err := e.svc.Download(ctx, g.ID, grp.ID); err != nil {
		t.Fatal(err)
	}
	if o := e.backend.opts[1]; o.FileName != "执行记录-2026-12-23.zip" || o.TTL != time.Minute {
		t.Errorf("redacted group options = %+v", o)
	}
	if _, err := e.svc.Download(ctx, g.ID, names.ID); err != nil {
		t.Fatal(err)
	}
	if o := e.backend.opts[2]; !strings.HasPrefix(o.FileName, "a_b__c_-") {
		t.Errorf("names-only redaction dropped the title: %+v", o)
	}

	e.clk.Set(t0.Add(8*time.Hour + time.Minute))
	if _, err := e.svc.Download(ctx, g.ID, grp.ID); !errors.Is(err, recordexports.ErrNotReady) {
		t.Errorf("at expires_at: %v", err)
	}
	if _, err := e.svc.Download(ctx, other.ID, plain.ID); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("other group: %v", err)
	}
	if _, err := e.svc.Download(ctx, g.ID, 9999); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	q := mustSubmit(t, e.svc, g.ID)
	if _, err := e.svc.Download(ctx, g.ID, q.ID); !errors.Is(err, recordexports.ErrNotReady) {
		t.Errorf("queued: %v", err)
	}
	setRow(t, e.db, names.ID, map[string]any{"purge": true})
	if _, err := e.svc.Download(ctx, g.ID, names.ID); !errors.Is(err, recordexports.ErrNotFound) {
		t.Errorf("purged: %v", err)
	}
	setRow(t, e.db, plain.ID, map[string]any{"backend_id": "gone"})
	if _, err := e.svc.Download(ctx, g.ID, plain.ID); !errors.Is(err, recordexports.ErrUnavailable) {
		t.Errorf("backend not configured: %v", err)
	}
	setRow(t, e.db, plain.ID, map[string]any{"backend_id": "main"})
	e.backend.err = errors.New("connection refused")
	if _, err := e.svc.Download(ctx, g.ID, plain.ID); !errors.Is(err, recordexports.ErrUnavailable) {
		t.Errorf("backend failing: %v", err)
	}
}

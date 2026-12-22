//go:build integration

package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

const rxSignature = "rxSigQ7mZ4kP"

type rxSigned struct {
	exportstore.Backend
	mu     sync.Mutex
	signed bool
}

func (b *rxSigned) Download(ctx context.Context, key string, o exportstore.DownloadOptions) (exportstore.Download, error) {
	b.mu.Lock()
	signed := b.signed
	b.mu.Unlock()
	if signed {
		return exportstore.Download{URL: "https://s3.example.test/" + key + "?X-Amz-Signature=" + rxSignature}, nil
	}
	return b.Backend.Download(ctx, key, o)
}

type rxSettingsJSON struct {
	WindowStart     string `json:"window_start"`
	WindowEnd       string `json:"window_end"`
	Concurrency     int    `json:"concurrency"`
	BatchGapMinutes int    `json:"batch_gap_minutes"`
	LimitCount      int    `json:"limit_count"`
	LimitPeriod     string `json:"limit_period"`
	TTLDays         int    `json:"ttl_days"`
	MaxBytes        int64  `json:"max_bytes"`
	Timezone        string `json:"timezone"`
	Backend         *struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"backend"`
}

const rxSettingsPath = "/api/root/record-export-settings"

func rxSettingsBody(s rxSettingsJSON) map[string]any {
	return map[string]any{"window_start": s.WindowStart, "window_end": s.WindowEnd, "concurrency": s.Concurrency,
		"batch_gap_minutes": s.BatchGapMinutes, "limit_count": s.LimitCount, "limit_period": s.LimitPeriod,
		"ttl_days": s.TTLDays, "max_bytes": s.MaxBytes}
}

func (e *rxEnv) rxGetSettings(t *testing.T) rxSettingsJSON {
	t.Helper()
	r := e.call(t, e.root, http.MethodGet, rxSettingsPath, nil)
	r.want(t, "getRecordExportSettings", http.StatusOK)
	var s rxSettingsJSON
	mustJSON(t, r.body, &s)
	return s
}

func (e *rxEnv) rxPutSettings(t *testing.T, s rxSettingsJSON) gcResp {
	t.Helper()
	return e.call(t, e.root, http.MethodPut, rxSettingsPath, rxSettingsBody(s))
}

func (e *rxEnv) rxStatuses(t *testing.T, ids ...int64) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, id := range ids {
		out[e.rxExport(t, id).Status]++
	}
	return out
}

func TestRecordExportUS7(t *testing.T) {
	signed := &rxSigned{}
	e := rxStart(t, -1009700, func(o *testutil.AppOptions) {
		o.TuneRecordExports = func(r *recordexports.Options) {
			id, cur, ok := r.Backends.Current()
			if !ok {
				t.Fatal("no current backend")
			}
			signed.Backend = cur
			r.Backends = exportstore.NewRegistry(id, map[string]exportstore.Backend{id: signed})
		}
	})
	gid := e.gid
	bp, vid := e.blueprintIn(t, gid, "rx-us7")
	e.rxRecordWith(t, rxRec{gid: gid, bp: bp, vid: vid})
	ctx := context.Background()

	t.Run("http-ui#14 US7-1 默认值、时区和后端只读；不是 Root 被拒", func(t *testing.T) {
		if err := e.DB.Where("key LIKE ?", "record_exports.%").Delete(&store.InstanceSetting{}).Error; err != nil {
			t.Fatal(err)
		}
		s := e.rxGetSettings(t)
		if s.WindowStart != "03:00" || s.WindowEnd != "06:00" || s.Concurrency != 1 || s.BatchGapMinutes != 5 || s.LimitCount != 1 ||
			s.LimitPeriod != "day" || s.TTLDays != 7 || s.MaxBytes != 2147483648 || s.Timezone != "UTC" ||
			s.Backend == nil || s.Backend.ID != "local" || s.Backend.Type != "local" {
			t.Fatalf("defaults = %+v %+v", s, s.Backend)
		}
		for name, c := range map[string]*http.Client{"owner": e.owner, "admin": e.admin, "plain": e.plain} {
			e.call(t, c, http.MethodGet, rxSettingsPath, nil).want(t, name+" get", http.StatusNotFound)
			e.call(t, c, http.MethodPut, rxSettingsPath, rxSettingsBody(s)).want(t, name+" put", http.StatusNotFound)
		}
	})

	t.Run("http-ui#14 US7-3 每一项的范围边界，错的指出字段；PUT 后读到新值", func(t *testing.T) {
		base := rxSettingsJSON{WindowStart: "00:00", WindowEnd: "00:00", Concurrency: 4, BatchGapMinutes: 0, LimitCount: -1,
			LimitPeriod: "day", TTLDays: 7, MaxBytes: 104857600}
		type edge struct {
			field string
			set   func(*rxSettingsJSON)
		}
		ok := []edge{
			{"concurrency", func(s *rxSettingsJSON) { s.Concurrency = 1 }}, {"concurrency", func(s *rxSettingsJSON) { s.Concurrency = 8 }},
			{"batch_gap_minutes", func(s *rxSettingsJSON) { s.BatchGapMinutes = 120 }},
			{"limit_count", func(s *rxSettingsJSON) { s.LimitCount = 0 }}, {"limit_count", func(s *rxSettingsJSON) { s.LimitCount = 100 }},
			{"limit_period", func(s *rxSettingsJSON) { s.LimitPeriod = "week" }},
			{"ttl_days", func(s *rxSettingsJSON) { s.TTLDays = 1 }}, {"ttl_days", func(s *rxSettingsJSON) { s.TTLDays = 30 }},
			{"max_bytes", func(s *rxSettingsJSON) { s.MaxBytes = 10737418240 }},
			{"window_end", func(s *rxSettingsJSON) { s.WindowEnd = "23:59" }},
		}
		bad := []edge{
			{"concurrency", func(s *rxSettingsJSON) { s.Concurrency = 0 }}, {"concurrency", func(s *rxSettingsJSON) { s.Concurrency = 9 }},
			{"batch_gap_minutes", func(s *rxSettingsJSON) { s.BatchGapMinutes = -1 }}, {"batch_gap_minutes", func(s *rxSettingsJSON) { s.BatchGapMinutes = 121 }},
			{"limit_count", func(s *rxSettingsJSON) { s.LimitCount = -2 }}, {"limit_count", func(s *rxSettingsJSON) { s.LimitCount = 101 }},
			{"limit_period", func(s *rxSettingsJSON) { s.LimitPeriod = "month" }},
			{"ttl_days", func(s *rxSettingsJSON) { s.TTLDays = 0 }}, {"ttl_days", func(s *rxSettingsJSON) { s.TTLDays = 31 }},
			{"max_bytes", func(s *rxSettingsJSON) { s.MaxBytes = 104857599 }}, {"max_bytes", func(s *rxSettingsJSON) { s.MaxBytes = 10737418241 }},
			{"window_start", func(s *rxSettingsJSON) { s.WindowStart = "24:00" }}, {"window_end", func(s *rxSettingsJSON) { s.WindowEnd = "3:00" }},
		}
		for _, c := range ok {
			s := base
			c.set(&s)
			e.rxPutSettings(t, s).want(t, "put "+c.field, http.StatusOK)
			got := e.rxGetSettings(t)
			got.Timezone, got.Backend = "", nil
			if got != s {
				t.Errorf("%s: read %+v, want %+v", c.field, got, s)
			}
		}
		e.rxPutSettings(t, base).want(t, "reset", http.StatusOK)
		for _, c := range bad {
			s := base
			c.set(&s)
			r := e.rxPutSettings(t, s)
			if r.code != http.StatusUnprocessableEntity {
				t.Errorf("%s: %d %s", c.field, r.code, r.body)
				continue
			}
			var ej gcErrJSON
			mustJSON(t, r.body, &ej)
			found := false
			for _, x := range ej.Errors {
				found = found || x.Location == "body."+c.field
			}
			if !found {
				t.Errorf("%s: errors %+v", c.field, ej.Errors)
			}
		}
		got := e.rxGetSettings(t)
		got.Timezone, got.Backend = "", nil
		if got != base {
			t.Fatalf("rejected PUT changed settings: %+v", got)
		}
	})

	hhmm := func(d time.Duration) string { return e.clk.Now().UTC().Add(d).Format("15:04") }
	all := rxSettingsJSON{WindowStart: "00:00", WindowEnd: "00:00", Concurrency: 4, BatchGapMinutes: 0, LimitCount: -1,
		LimitPeriod: "day", TTLDays: 7, MaxBytes: 104857600}

	t.Run("US7-2 时间段和间隔马上生效，并发数从下一批起生效", func(t *testing.T) {
		s := all
		s.WindowStart, s.WindowEnd = hhmm(time.Hour), hhmm(2*time.Hour)
		e.rxPutSettings(t, s).want(t, "window", http.StatusOK)
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		if st := e.rxExport(t, it.ID).Status; st != store.RecordExportQueued {
			t.Fatalf("outside window: %s", st)
		}
		s = all
		s.BatchGapMinutes = 30
		e.rxPutSettings(t, s).want(t, "window all day", http.StatusOK)
		e.rxRunBatch(t)
		if st := e.rxExport(t, it.ID).Status; st != store.RecordExportReady {
			t.Fatalf("inside window: %s", st)
		}
		next := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		if st := e.rxExport(t, next.ID).Status; st != store.RecordExportQueued {
			t.Fatalf("within gap: %s", st)
		}
		e.rxPutSettings(t, all).want(t, "gap 0", http.StatusOK)
		e.rxRunBatch(t)
		if st := e.rxExport(t, next.ID).Status; st != store.RecordExportReady {
			t.Fatalf("gap cleared: %s", st)
		}
		s = all
		s.Concurrency = 2
		e.rxPutSettings(t, s).want(t, "concurrency 2", http.StatusOK)
		ids := []int64{}
		for range 3 {
			ids = append(ids, e.rxMustCreate(t, e.owner, gid, map[string]any{}).ID)
		}
		e.rxRunBatch(t)
		if got := e.rxStatuses(t, ids...); got[store.RecordExportReady] != 2 || got[store.RecordExportQueued] != 1 {
			t.Fatalf("concurrency 2: %v", got)
		}
		e.rxRunBatch(t)
		if got := e.rxStatuses(t, ids...); got[store.RecordExportReady] != 3 {
			t.Fatalf("second batch: %v", got)
		}
	})

	t.Run("US7-4 频率 0 谁提交都 409 exports_disabled；-1 不限", func(t *testing.T) {
		s := all
		s.LimitCount = 0
		e.rxPutSettings(t, s).want(t, "limit 0", http.StatusOK)
		for name, c := range map[string]*http.Client{"owner": e.owner, "root": e.root} {
			e.rxCreate(t, c, gid, map[string]any{}).wantReason(t, name+" limit 0", http.StatusConflict, "exports_disabled")
		}
		e.rxPutSettings(t, all).want(t, "limit -1", http.StatusOK)
		for range 3 {
			e.rxMustCreate(t, e.owner, gid, map[string]any{})
		}
		e.rxRunBatch(t)
	})

	t.Run("US7-5 超过文件大小上限：失败 too_large", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		if err := store.PutSetting(ctx, e.DB, "record_exports.max_bytes", "100", 1, e.clk.Now()); err != nil {
			t.Fatal(err)
		}
		e.rxRunBatch(t)
		r := e.rxExport(t, it.ID)
		if r.Status != store.RecordExportFailed || r.FailReason != "too_large" {
			t.Fatalf("row = %+v", r)
		}
		for _, x := range e.rxList(t, e.owner, gid).Items {
			if x.ID == it.ID && (x.Status != "failed" || x.FailReason == nil || *x.FailReason != "too_large") {
				t.Fatalf("listed = %+v", x)
			}
		}
		e.rxPutSettings(t, all).want(t, "reset", http.StatusOK)
	})

	t.Run("http-ui#15 S3 下载 302 到限时链接，日志里没有签名", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		signed.mu.Lock()
		signed.signed = true
		signed.mu.Unlock()
		defer func() {
			signed.mu.Lock()
			signed.signed = false
			signed.mu.Unlock()
		}()
		d := e.rxDownload(t, e.owner, gid, it.ID)
		if d.code != http.StatusFound || !strings.Contains(d.header.Get("Location"), rxSignature) || d.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("download = %d %v", d.code, d.header)
		}
		if strings.Contains(e.log.String(), rxSignature) {
			t.Fatal("signed link in the log")
		}
	})

	t.Run("http-ui#16 接口定义里有这九个操作，都要登录", func(t *testing.T) {
		b, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		doc := string(b)
		for _, c := range []struct{ path, method, id string }{
			{"/api/groups/{group_id}/record-exports/preview", "post", "previewRecordExport"},
			{"/api/groups/{group_id}/record-exports", "post", "createRecordExport"},
			{"/api/groups/{group_id}/record-exports", "get", "listRecordExports"},
			{"/api/groups/{group_id}/record-exports/{export_id}/cancel", "post", "cancelRecordExport"},
			{"/api/groups/{group_id}/record-exports/{export_id}", "delete", "deleteRecordExport"},
			{"/api/groups/{group_id}/record-exports/{export_id}/download", "get", "downloadRecordExport"},
			{"/api/groups/{group_id}/record-export-delegation", "put", "setRecordExportDelegation"},
			{"/api/root/record-export-settings", "get", "getRecordExportSettings"},
			{"/api/root/record-export-settings", "put", "setRecordExportSettings"},
		} {
			i := strings.Index(doc, "\n  "+c.path+":\n")
			if i < 0 {
				t.Errorf("%s missing", c.path)
				continue
			}
			rest := doc[i+1:]
			if j := regexp.MustCompile(`\n  /`).FindStringIndex(rest[1:]); j != nil {
				rest = rest[:j[0]+1]
			}
			k := strings.Index(rest, "\n    "+c.method+":\n")
			if k < 0 {
				t.Errorf("%s %s missing", c.method, c.path)
				continue
			}
			op := rest[k+1:]
			if j := regexp.MustCompile(`\n    [a-z]+:\n`).FindStringIndex(op[1:]); j != nil {
				op = op[:j[0]+1]
			}
			if !strings.Contains(op, "operationId: "+c.id+"\n") || !strings.Contains(op, "cookieAuth") {
				t.Errorf("%s %s: wrong id or no cookieAuth", c.method, c.path)
			}
		}
	})
}

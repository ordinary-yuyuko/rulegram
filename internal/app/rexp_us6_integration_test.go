//go:build integration

package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/exportstore"
	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type rxFlaky struct {
	exportstore.Backend
	mu   sync.Mutex
	fail string
}

func (f *rxFlaky) Delete(ctx context.Context, key string) error {
	f.mu.Lock()
	if f.fail != "" && f.fail == key {
		f.fail = ""
		f.mu.Unlock()
		return errors.New("rx: delete failed")
	}
	f.mu.Unlock()
	return f.Backend.Delete(ctx, key)
}

func TestRecordExportUS6(t *testing.T) {
	flaky := &rxFlaky{}
	oldDir := t.TempDir()
	s3b := rxS3Backend(t)
	var reg *exportstore.Registry
	e := rxStart(t, -1009300, func(o *testutil.AppOptions) {
		m8bAfterLeft(time.Hour)(o)
		o.TuneRecordExports = func(r *recordexports.Options) {
			oldReg, err := exportstore.Open(config.Exports{Backend: "old", Backends: map[string]config.ExportBackend{
				"old": {Type: "local", Dir: oldDir}}})
			if err != nil {
				t.Fatal(err)
			}
			_, cur, ok := r.Backends.Current()
			if !ok {
				t.Fatal("no current backend")
			}
			old, _ := oldReg.Get("old")
			flaky.Backend = cur
			reg = exportstore.NewRegistry("local", map[string]exportstore.Backend{"local": flaky, "old": old, "s3": s3b})
			r.Backends = reg
		}
	})

	useCurrent := func(t *testing.T, id string) {
		t.Helper()
		old, _ := reg.Get("old")
		*reg = *exportstore.NewRegistry(id, map[string]exportstore.Backend{"local": flaky, "old": old, "s3": s3b})
	}

	t.Run("pipeline#32 离群清数据后导出都标了群已清，清理后对象没了", func(t *testing.T) {
		const chat = int64(-1009301)
		gid := e.newGroup(t, chat)
		bp, vid := e.blueprintIn(t, gid, "rx32")
		e.rxRecord(t, gid, bp, vid, false)
		ready := e.rxSubmit(t, gid, recordexports.SubmitInput{})
		e.rxRunBatch(t)
		queued := e.rxSubmit(t, gid, recordexports.SubmitInput{})
		r := e.rxExport(t, ready.ID)
		if r.Status != store.RecordExportReady || !slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("not packed: %+v, files %v", r, e.rxFiles(t))
		}
		if err := e.DB.Model(&store.Group{}).Where("id = ?", gid).Update("record_export_delegation", true).Error; err != nil {
			t.Fatal(err)
		}

		e.kick(t, chat, gid, 2*time.Hour)
		e.sweep(t)
		for _, id := range []int64{ready.ID, queued.ID} {
			if r := e.rxExport(t, id); !r.Purge || r.CountsTowardLimit || r.Filter != "{}" || r.SubmittedBy != nil {
				t.Fatalf("export %d not revoked: %+v", id, r)
			}
		}
		if r := e.rxExport(t, ready.ID); r.Status != store.RecordExportDeleted {
			t.Fatalf("ready export = %s", r.Status)
		}
		if r := e.rxExport(t, queued.ID); r.Status != store.RecordExportCanceled {
			t.Fatalf("queued export = %s", r.Status)
		}
		if g := dbGroup(t, e.AppEnv, chat); g == nil || g.RecordExportDelegation {
			t.Fatalf("group row = %+v", g)
		}
		if l, err := e.RecordExports.List(context.Background(), gid, 1, 20); err != nil || l.Total != 0 {
			t.Fatalf("list after purge = %+v, %v", l, err)
		}
		e.rxClean(t)
		if slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("object left after clean: %v", e.rxFiles(t))
		}
	})

	t.Run("pipeline#33 群迁移合并删掉的那行群名下可下载的导出，合并后行还在，清理后对象没了", func(t *testing.T) {
		const oldChat, newChat = int64(-1009310), int64(-1009311)
		e.newGroup(t, oldChat)
		gid := e.newGroup(t, newChat)
		bp, vid := e.blueprintIn(t, gid, "rx33")
		e.rxRecord(t, gid, bp, vid, false)
		ex := e.rxSubmit(t, gid, recordexports.SubmitInput{})
		e.rxRunBatch(t)
		r := e.rxExport(t, ex.ID)
		if r.Status != store.RecordExportReady || !slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("not packed: %+v", r)
		}

		if err := e.Groups.ObserveMigration(context.Background(), oldChat, newChat); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.Group{}, "id = ?", gid); n != 0 {
			t.Fatalf("merged group row still there")
		}
		r = e.rxExport(t, ex.ID)
		if r.Status != store.RecordExportDeleted || !r.Purge || r.GroupID != gid {
			t.Fatalf("export after migration = %+v", r)
		}
		e.clk.Advance(time.Minute)
		e.rxClean(t)
		if slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("object left after clean: %v", e.rxFiles(t))
		}
	})

	gid := e.newGroup(t, -1009320)
	bp, vid := e.blueprintIn(t, gid, "rx-us6")
	rec := e.rxRecordWith(t, rxRec{gid: gid, bp: bp, vid: vid})
	e.rxSetTitle(t, gid, `rx/群"名`)
	if err := e.RecordExports.SetSettings(context.Background(), recordexports.Settings{WindowStart: "00:00", WindowEnd: "00:00",
		Concurrency: 4, BatchGapMinutes: 0, LimitCount: -1, LimitPeriod: "day", TTLDays: 7, MaxBytes: 104857600}, 1); err != nil {
		t.Fatal(err)
	}

	t.Run("http-ui#10 本地目录下载的响应头：Range 206、no-store、nosniff、文件名", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{"redaction": nil})
		grp := e.rxMustCreate(t, e.owner, gid, map[string]any{"redaction": []string{"group"}})
		e.rxRunBatch(t)
		d := e.rxDownload(t, e.owner, gid, it.ID)
		if d.code != http.StatusOK || d.header.Get("Content-Type") != "application/zip" || d.header.Get("Cache-Control") != "no-store" ||
			d.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("download = %d %v", d.code, d.header)
		}
		date := e.rxExport(t, it.ID).SubmittedAt.In(time.UTC).Format(time.DateOnly)
		if name := rxFileName(t, d.header); name != "rx_群_名-执行记录-"+date+".zip" {
			t.Fatalf("file name %q", name)
		}
		r := e.rxDo(t, e.owner, http.MethodGet, rxPath(gid, "/"+gcIDs(it.ID)+"/download"), http.Header{"Range": {"bytes=0-9"}})
		if r.code != http.StatusPartialContent || !bytes.Equal(r.body, d.body[:10]) {
			t.Fatalf("range = %d, %d bytes", r.code, len(r.body))
		}
		gd := e.rxDownload(t, e.owner, gid, grp.ID)
		if name := rxFileName(t, gd.header); name != "执行记录-"+date+".zip" {
			t.Fatalf("redacted file name %q", name)
		}
	})

	t.Run("http-ui#12 US6-10 到期后下载 409 not_ready，清理还没跑也一样；改有效期不动已做完的", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		before := e.rxExport(t, it.ID).ExpiresAt
		s, _ := e.RecordExports.Settings(context.Background())
		s.TTLDays = 1
		if err := e.RecordExports.SetSettings(context.Background(), s, 1); err != nil {
			t.Fatal(err)
		}
		if after := e.rxExport(t, it.ID).ExpiresAt; !after.Equal(*before) {
			t.Fatalf("expires_at moved %v -> %v", before, after)
		}
		e.clk.Advance(before.Sub(e.clk.Now()))
		d := e.rxDownload(t, e.owner, gid, it.ID)
		if d.code != http.StatusConflict || d.header.Get("X-Rulegram-Reason") != "not_ready" {
			t.Fatalf("download at expiry = %d %s", d.code, d.body)
		}
		s.TTLDays = 7
		if err := e.RecordExports.SetSettings(context.Background(), s, 1); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("http-ui#13 US6-5 删除 204，之后下载 409，删失败下一轮再试，清理后对象没了，次数不还", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		r := e.rxExport(t, it.ID)
		e.call(t, e.owner, http.MethodDelete, rxPath(gid, "/"+gcIDs(it.ID)), nil).want(t, "delete", http.StatusNoContent)
		if d := e.rxDownload(t, e.owner, gid, it.ID); d.code != http.StatusConflict || d.header.Get("X-Rulegram-Reason") != "not_ready" {
			t.Fatalf("download after delete = %d", d.code)
		}
		flaky.mu.Lock()
		flaky.fail = e.rxObject(r, 1)
		flaky.mu.Unlock()
		e.rxClean(t)
		if !slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatal("object gone although delete failed")
		}
		e.clk.Advance(time.Minute)
		e.rxClean(t)
		if slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatal("object left after the retry")
		}
		if got := e.rxExport(t, it.ID); !got.CountsTowardLimit || got.Status != store.RecordExportDeleted {
			t.Fatalf("row = %+v", got)
		}
	})

	t.Run("US6-6 换了存储后端，旧的导出仍走原来的后端", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		r := e.rxExport(t, it.ID)
		obj := e.rxObject(r, 1)
		if err := os.MkdirAll(filepath.Join(oldDir, r.ObjectToken), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(e.dir, obj), filepath.Join(oldDir, obj)); err != nil {
			t.Fatal(err)
		}
		if err := e.DB.Model(&store.RecordExport{}).Where("id = ?", it.ID).Update("backend_id", "old").Error; err != nil {
			t.Fatal(err)
		}
		if d := e.rxDownload(t, e.owner, gid, it.ID); d.code != http.StatusOK {
			t.Fatalf("download from old backend = %d", d.code)
		}
		e.call(t, e.owner, http.MethodDelete, rxPath(gid, "/"+gcIDs(it.ID)), nil).want(t, "delete", http.StatusNoContent)
		e.clk.Advance(time.Minute)
		e.rxClean(t)
		if _, err := os.Stat(filepath.Join(oldDir, obj)); !os.IsNotExist(err) {
			t.Fatalf("old backend object left: %v", err)
		}
	})

	t.Run("US6-9 做完以后删掉其中的执行记录，包不受影响", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{"redaction": nil})
		e.rxRunBatch(t)
		before := e.rxDownload(t, e.owner, gid, it.ID)
		if err := e.DB.Delete(&store.ExecutionRecord{}, rec).Error; err != nil {
			t.Fatal(err)
		}
		after := e.rxDownload(t, e.owner, gid, it.ID)
		if after.code != http.StatusOK || !bytes.Equal(before.body, after.body) || !slices.Contains(rxUnzipBytes(t, after.body).ids(), rec) {
			t.Fatal("pack changed after deleting its records")
		}
	})

	t.Run("US6-2 US6-6 换了当前后端：旧导出仍从本地目录下载、删除，新导出进 S3", func(t *testing.T) {
		e.rxRecordWith(t, rxRec{gid: gid, bp: bp, vid: vid})
		before := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		old := e.rxExport(t, before.ID)
		useCurrent(t, "s3")
		defer useCurrent(t, "local")
		if d := e.rxDownload(t, e.owner, gid, before.ID); d.code != http.StatusOK || len(rxUnzipBytes(t, d.body).lines) == 0 {
			t.Fatalf("old export download = %d", d.code)
		}
		after := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		if r := e.rxExport(t, after.ID); r.Status != store.RecordExportReady || r.BackendID != "s3" {
			t.Fatalf("new export = %+v", r)
		}
		if d := e.rxDownload(t, e.owner, gid, after.ID); d.code != http.StatusFound {
			t.Fatalf("new export download = %d", d.code)
		}
		e.call(t, e.owner, http.MethodDelete, rxPath(gid, "/"+gcIDs(before.ID)), nil).want(t, "delete old", http.StatusNoContent)
		e.clk.Advance(time.Minute)
		e.rxClean(t)
		if slices.Contains(e.rxFiles(t), e.rxObject(old, 1)) {
			t.Fatal("old export object left in the local backend")
		}
	})

	t.Run("http-ui#11 #15 S3 下载：302，跟过去的 zip 能解开，链接最多 5 分钟且不晚于到期；日志里没有签名", func(t *testing.T) {
		useCurrent(t, "s3")
		defer useCurrent(t, "local")
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{"redaction": nil})
		e.rxRunBatch(t)
		d := e.rxDownload(t, e.owner, gid, it.ID)
		if d.code != http.StatusFound || d.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("download = %d %v", d.code, d.header)
		}
		loc, err := url.Parse(d.header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		sig := loc.Query().Get("X-Amz-Signature")
		if sig == "" {
			t.Fatalf("no signature in %s", loc)
		}
		if got := rxExpires(t, loc); got <= 0 || got > 300 {
			t.Fatalf("X-Amz-Expires = %d", got)
		}
		resp, err := http.Get(loc.String())
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("follow = %d %v", resp.StatusCode, err)
		}
		if p := rxUnzipBytes(t, body); len(p.lines) == 0 || p.manifest["format"] != "rulegram.record-export" {
			t.Fatalf("zip from S3: %v", p.manifest)
		}
		if err := e.DB.Model(&store.RecordExport{}).Where("id = ?", it.ID).Update("expires_at", e.clk.Now().Add(2*time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
		near := e.rxDownload(t, e.owner, gid, it.ID)
		nloc, err := url.Parse(near.header.Get("Location"))
		if err != nil || near.code != http.StatusFound {
			t.Fatalf("near expiry = %d %v", near.code, err)
		}
		if got := rxExpires(t, nloc); got <= 0 || got > 120 {
			t.Fatalf("near expiry X-Amz-Expires = %d", got)
		}
		for _, s := range []string{sig, nloc.Query().Get("X-Amz-Signature")} {
			if strings.Contains(e.log.String(), s) {
				t.Fatal("signed link in the log")
			}
		}
	})

	t.Run("US6-11 结束状态满 90 天，清理后从导出列表里没了", func(t *testing.T) {
		ids := []int64{}
		for _, it := range e.rxList(t, e.owner, gid).Items {
			ids = append(ids, it.ID)
		}
		if len(ids) == 0 {
			t.Fatal("nothing listed")
		}
		if err := e.DB.Model(&store.RecordExport{}).Where("id IN ?", ids).Updates(map[string]any{"status": store.RecordExportCanceled,
			"closed_at": e.clk.Now().Add(-90 * 24 * time.Hour), "cleanup_due_at": nil}).Error; err != nil {
			t.Fatal(err)
		}
		e.rxClean(t)
		if l := e.rxList(t, e.owner, gid); l.Total != 0 {
			t.Fatalf("still listed: %+v", l.Items)
		}
	})
}

func rxFileName(t *testing.T, h http.Header) string {
	t.Helper()
	_, params, err := mime.ParseMediaType(h.Get("Content-Disposition"))
	if err != nil {
		t.Fatalf("Content-Disposition %q: %v", h.Get("Content-Disposition"), err)
	}
	return params["filename"]
}

func rxExpires(t *testing.T, u *url.URL) int {
	t.Helper()
	n, err := strconv.Atoi(u.Query().Get("X-Amz-Expires"))
	if err != nil {
		t.Fatalf("X-Amz-Expires in %s: %v", u, err)
	}
	return n
}

func rxS3Backend(t *testing.T) exportstore.Backend {
	t.Helper()
	ep := os.Getenv("RULEGRAM_TEST_S3_ENDPOINT")
	if ep == "" {
		t.Fatal("RULEGRAM_TEST_S3_ENDPOINT is not set; run make s3")
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	bucket := "rulegram-rx-" + hex.EncodeToString(buf)
	c := s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(ep), UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider("rulegram", "rulegram-secret", "")})
	if _, err := c.CreateBucket(context.Background(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}
	r, err := exportstore.Open(config.Exports{Backend: "s3", Backends: map[string]config.ExportBackend{"s3": {
		Type: "s3", Endpoint: ep, Region: "us-east-1", Bucket: bucket, Prefix: "exports/", PathStyle: true,
		AccessKeyID: "rulegram", SecretAccessKey: "rulegram-secret"}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := r.Get("s3")
	return b
}

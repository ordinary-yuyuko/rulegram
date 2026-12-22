//go:build integration

package app_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/exportpack"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func (e *rxEnv) rxPacked(t *testing.T, c *http.Client, gid, id int64) rxPack {
	t.Helper()
	e.rxRunBatch(t)
	d := e.rxDownload(t, c, gid, id)
	if d.code != http.StatusOK {
		t.Fatalf("download: %d %s", d.code, d.body)
	}
	return rxUnzipBytes(t, d.body)
}

func (e *rxEnv) rxListIDs(t *testing.T, gid int64, q url.Values) []int64 {
	t.Helper()
	q.Set("limit", "100")
	ids := []int64{}
	for _, it := range e.listPage(t, e.owner, gid, q).Items {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestRecordExportUS1(t *testing.T) {
	e := rxStart(t, -1009400, nil)
	gid := e.gid
	bp, vid := e.blueprintIn(t, gid, "rx-us1")
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	t.Run("AS1 SC-001 包里恰好是执行记录页同样条件筛出来的，按 ID 从小到大", func(t *testing.T) {
		for i := range 12 {
			ev := store.EventMessage
			if i%4 == 3 {
				ev = store.EventMemberJoin
			}
			labels := []string{"ok"}
			if i%2 == 0 {
				labels = []string{"广告", "ok"}
			}
			e.rxRecordWith(t, rxRec{gid: gid, bp: bp, vid: vid, at: base.Add(time.Duration(i) * 36 * time.Hour), event: ev, labels: labels})
		}
		since, until := base.Add(24*time.Hour), time.Date(2026, 12, 15, 23, 59, 0, 0, time.UTC)
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{"filter": map[string]any{"labels": []string{"广告"}, "event": "message",
			"since": since, "until": until}, "redaction": nil})
		p := e.rxPacked(t, e.owner, gid, it.ID)
		want := e.rxListIDs(t, gid, url.Values{"label": {"广告"}, "event": {"message"}, "since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}})
		if len(want) == 0 || !slices.Equal(p.ids(), want) {
			t.Fatalf("pack ids %v, want %v", p.ids(), want)
		}
	})

	g2 := e.newGroup(t, -1009401)
	bp2, vid2 := e.blueprintIn(t, g2, "rx-us1-b")
	var g2IDs []int64
	for range 6 {
		g2IDs = append(g2IDs, e.rxRecordWith(t, rxRec{gid: g2, bp: bp2, vid: vid2}))
	}

	t.Run("AS2 AS3 最新、最老的 N 条，不够 N 条时全导", func(t *testing.T) {
		for _, c := range []struct {
			mode string
			n    int
			want []int64
		}{
			{"newest", 2, g2IDs[4:]},
			{"oldest", 2, g2IDs[:2]},
			{"newest", 100, g2IDs},
			{"oldest", 100, g2IDs},
		} {
			it := e.rxMustCreate(t, e.owner, g2, map[string]any{"limit": map[string]any{"mode": c.mode, "n": c.n}, "redaction": nil})
			if got := e.rxPacked(t, e.owner, g2, it.ID).ids(); !slices.Equal(got, c.want) {
				t.Errorf("%s %d: %v, want %v", c.mode, c.n, got, c.want)
			}
		}
	})

	t.Run("AS4 不填条件导出提交那一刻已有的全部", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, g2, map[string]any{"redaction": nil})
		late := e.rxRecordWith(t, rxRec{gid: g2, bp: bp2, vid: vid2})
		got := e.rxPacked(t, e.owner, g2, it.ID).ids()
		if !slices.Equal(got, g2IDs) || slices.Contains(got, late) {
			t.Fatalf("ids %v, want %v", got, g2IDs)
		}
		g2IDs = append(g2IDs, late)
	})

	t.Run("AS5 打包前被删的不在包里；限制条数时由后面的补上；列表同时有符合的和实际的条数", func(t *testing.T) {
		all := e.rxMustCreate(t, e.owner, g2, map[string]any{"redaction": nil})
		oldest := e.rxMustCreate(t, e.owner, g2, map[string]any{"limit": map[string]any{"mode": "oldest", "n": 3}, "redaction": nil})
		if err := e.DB.Delete(&store.ExecutionRecord{}, g2IDs[0]).Error; err != nil {
			t.Fatal(err)
		}
		e.rxRunBatch(t)
		for _, c := range []struct {
			id   int64
			want []int64
		}{{all.ID, g2IDs[1:]}, {oldest.ID, g2IDs[1:4]}} {
			d := e.rxDownload(t, e.owner, g2, c.id)
			if got := rxUnzipBytes(t, d.body).ids(); !slices.Equal(got, c.want) {
				t.Errorf("export %d: %v, want %v", c.id, got, c.want)
			}
		}
		for _, it := range e.rxList(t, e.owner, g2).Items {
			if it.ID == all.ID && (it.Matched != int64(len(g2IDs)) || it.Records == nil || *it.Records != int64(len(g2IDs)-1)) {
				t.Errorf("all: matched %d records %v", it.Matched, it.Records)
			}
		}
	})

	g3 := e.newGroup(t, -1009402)
	bp3, vid3 := e.blueprintIn(t, g3, "rx-us1-c")
	const keep, gone = "rxKeepImage_1", "rxGoneImage_2"

	t.Run("AS6 AS7 带图片：同一张只放一份，各行列出路径；失效的跳过并计数；不带时只有文字", func(t *testing.T) {
		a := e.rxRecordWith(t, rxRec{gid: g3, bp: bp3, vid: vid3, images: []string{keep, gone}})
		b := e.rxRecordWith(t, rxRec{gid: g3, bp: bp3, vid: vid3, images: []string{keep}})
		if err := e.DB.Model(&store.ImageRef{}).Where("image_key = ?", gone).Update("expires_at", e.clk.Now().Add(-time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		it := e.rxMustCreate(t, e.owner, g3, map[string]any{"with_images": true, "redaction": nil})
		p := e.rxPacked(t, e.owner, g3, it.ID)
		var imgs []string
		for name := range p.files {
			if strings.HasPrefix(name, "images/") {
				imgs = append(imgs, name)
			}
		}
		if !slices.Equal(imgs, []string{"images/" + keep + ".png"}) || string(p.files[imgs[0]]) != string(rxPNG) {
			t.Fatalf("images in pack: %v", imgs)
		}
		if p.manifest["images"] != float64(1) || p.manifest["skipped_images"] != float64(1) {
			t.Fatalf("manifest = %v", p.manifest)
		}
		for i, l := range p.lines {
			got, _ := l["images"].([]any)
			if len(got) != 1 || got[0] != "images/"+keep+".png" {
				t.Errorf("line %d (%v of %d,%d) images = %v", i, l["id"], a, b, l["images"])
			}
		}
		plain := e.rxMustCreate(t, e.owner, g3, map[string]any{"redaction": nil})
		p = e.rxPacked(t, e.owner, g3, plain.ID)
		for name := range p.files {
			if strings.HasPrefix(name, "images/") {
				t.Fatalf("image without with_images: %s", name)
			}
		}
		if !strings.Contains(string(p.files["records.jsonl"]), keep) {
			t.Fatal("image metadata missing without with_images")
		}
	})

	t.Run("AS9 做完后列表里是可下载、条数、大小、到期时间", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, g3, map[string]any{"redaction": nil})
		e.rxRunBatch(t)
		for _, x := range e.rxList(t, e.owner, g3).Items {
			if x.ID == it.ID {
				if x.Status != "ready" || x.Records == nil || *x.Records != 2 || x.SizeBytes == nil || *x.SizeBytes == 0 || x.ExpiresAt == nil {
					t.Fatalf("item = %+v", x)
				}
				return
			}
		}
		t.Fatal("not listed")
	})

	t.Run("AS10 打包中途进程没了：接手、重新打包，能下载，临时目录和后端都不留半个文件", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, g3, map[string]any{"redaction": nil})
		const token = "abcdefabcdefabcdefabcdefabcdef01"
		sched, err := store.GetExportScheduler(context.Background(), e.DB)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.DB.Model(&store.RecordExport{}).Where("id = ?", it.ID).Updates(map[string]any{"status": store.RecordExportRunning,
			"attempt_no": 1, "backend_id": "local", "object_token": token, "generation": sched.Generation + 1, "started_at": e.clk.Now()}).Error; err != nil {
			t.Fatal(err)
		}
		if err := e.DB.Model(&store.RecordExportScheduler{}).Where("id = 1").Updates(map[string]any{"owner": "dead", "generation": sched.Generation + 1,
			"lease_until": e.clk.Now().Add(-time.Second)}).Error; err != nil {
			t.Fatal(err)
		}
		half := exportpack.TempBase(it.ID, 1) + ".jsonl"
		if err := os.WriteFile(e.tmp+"/"+half, []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(e.dir+"/"+token, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(e.dir+"/"+token+"/1.zip", []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
		e.rxRunBatch(t)
		if r := e.rxExport(t, it.ID); r.Status != store.RecordExportQueued || r.FailureCount != 1 {
			t.Fatalf("after takeover = %+v", r)
		}
		e.rxRunBatch(t)
		e.rxClean(t)
		r := e.rxExport(t, it.ID)
		if r.Status != store.RecordExportReady || r.PublishedAttempt != 2 {
			t.Fatalf("after repack = %+v", r)
		}
		if d := e.rxDownload(t, e.owner, g3, it.ID); d.code != http.StatusOK || len(rxUnzipBytes(t, d.body).lines) != 2 {
			t.Fatalf("download = %d", d.code)
		}
		if names, _ := os.ReadDir(e.tmp); len(names) != 0 {
			t.Fatalf("temp dir: %v", names)
		}
		for _, f := range e.rxFiles(t) {
			if strings.HasPrefix(f, token+"/") && f != token+"/2.zip" {
				t.Fatalf("backend files: %v", e.rxFiles(t))
			}
		}
	})

	g4 := e.newGroup(t, -1009403)
	bp4, vid4 := e.blueprintIn(t, g4, "rx-us1-d")
	e.rxSetTitle(t, g4, "rx群名Leak7")
	e.rxRecordWith(t, rxRec{gid: g4, bp: bp4, vid: vid4})

	t.Run("US2 AS1-4 不脱敏的包里没有LLM上游、模型、收件人和不是 event 的 @，每个决策步骤有 questions", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, g4, map[string]any{"redaction": nil})
		p := e.rxPacked(t, e.owner, g4, it.ID)
		all := p.all()
		for _, s := range []string{rxUpstreamName, rxModel, rxRecipient, rxAdminMention, rxFixedMention, "rxfixeduser"} {
			if strings.Contains(all, s) {
				t.Errorf("pack contains %q", s)
			}
		}
		if !strings.Contains(all, rxEventMention) {
			t.Error("event @ dropped")
		}
		for _, l := range p.lines {
			steps, _ := l["trace"].(map[string]any)["steps"].([]any)
			n := 0
			for _, st := range steps {
				m := st.(map[string]any)
				if m["kind"] != "decision" {
					continue
				}
				n++
				d, _ := m["decision"].(map[string]any)
				if _, ok := d["questions"]; !ok {
					t.Errorf("decision step without questions: %v", m)
				}
			}
			if n == 0 {
				t.Error("no decision step in the line")
			}
		}
	})

	t.Run("US3 AS1 什么都不改直接提交：包里和下载的文件名里没有群名和群 ID", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, g4, map[string]any{"redaction": []string{"group"}})
		e.rxRunBatch(t)
		d := e.rxDownload(t, e.owner, g4, it.ID)
		if d.code != http.StatusOK {
			t.Fatalf("download %d", d.code)
		}
		all := rxUnzipBytes(t, d.body).all() + d.header.Get("Content-Disposition")
		for _, s := range []string{"rx群名Leak7", url.PathEscape("rx群名Leak7"), "1009403"} {
			if strings.Contains(all, s) {
				t.Errorf("pack or file name contains %q", s)
			}
		}
	})
}

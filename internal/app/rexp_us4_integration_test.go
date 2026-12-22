//go:build integration

package app_test

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func (e *rxEnv) rxSetLimit(t *testing.T, n int) {
	t.Helper()
	ctx := context.Background()
	s, err := e.RecordExports.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.LimitCount = n
	if err := e.RecordExports.SetSettings(ctx, s, 1); err != nil {
		t.Fatal(err)
	}
}

func (e *rxEnv) rxDelegate(t *testing.T, c *http.Client, gid int64, on bool) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPut, "/api/groups/"+gcIDs(gid)+"/record-export-delegation", map[string]any{"enabled": on})
}

func (e *rxEnv) rxOps(t *testing.T, c *http.Client, gid, id int64) map[string]int {
	t.Helper()
	return map[string]int{
		"preview":  e.call(t, c, http.MethodPost, rxPath(gid, "/preview"), map[string]any{"limit": map[string]any{"mode": "all"}}).code,
		"create":   e.rxCreate(t, c, gid, map[string]any{}).code,
		"list":     e.call(t, c, http.MethodGet, rxPath(gid, ""), nil).code,
		"cancel":   e.call(t, c, http.MethodPost, rxPath(gid, "/"+gcIDs(id)+"/cancel"), nil).code,
		"delete":   e.call(t, c, http.MethodDelete, rxPath(gid, "/"+gcIDs(id)), nil).code,
		"download": e.rxDownload(t, c, gid, id).code,
	}
}

func TestRecordExportUS4(t *testing.T) {
	e := rxStart(t, -1009500, nil)
	gid := e.gid
	bp, vid := e.blueprintIn(t, gid, "rx-us4")
	e.rxRecordWith(t, rxRec{gid: gid, bp: bp, vid: vid})
	e.rxSetLimit(t, -1)

	t.Run("#1 开关关着：群管理员六个接口都被拒，群主都可以", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		for op, code := range e.rxOps(t, e.admin, gid, it.ID) {
			if code != http.StatusForbidden {
				t.Errorf("admin %s = %d", op, code)
			}
		}
		ready := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		e.rxRunBatch(t)
		queued2 := e.rxMustCreate(t, e.owner, gid, map[string]any{})
		for op, code := range map[string]int{
			"preview":  e.call(t, e.owner, http.MethodPost, rxPath(gid, "/preview"), map[string]any{"limit": map[string]any{"mode": "all"}}).code,
			"list":     e.call(t, e.owner, http.MethodGet, rxPath(gid, ""), nil).code,
			"download": e.rxDownload(t, e.owner, gid, ready.ID).code,
			"cancel":   e.call(t, e.owner, http.MethodPost, rxPath(gid, "/"+gcIDs(queued2.ID)+"/cancel"), nil).code,
			"delete":   e.call(t, e.owner, http.MethodDelete, rxPath(gid, "/"+gcIDs(ready.ID)), nil).code,
		} {
			want := map[string]int{"preview": 200, "list": 200, "download": 200, "cancel": 204, "delete": 204}[op]
			if code != want {
				t.Errorf("owner %s = %d, want %d", op, code, want)
			}
		}
		e.rxDelegate(t, e.admin, gid, true).want(t, "admin sets delegation", http.StatusForbidden)
	})

	var adminExport rxItemJSON
	t.Run("#2 群主打开开关后群管理员可以；群管理员改开关被拒", func(t *testing.T) {
		r := e.rxDelegate(t, e.owner, gid, true)
		r.want(t, "owner sets delegation", http.StatusOK)
		if string(bytes.TrimSpace(r.body)) == "" || !bytes.Contains(r.body, []byte(`"enabled":true`)) {
			t.Fatalf("body %s", r.body)
		}
		ready := e.rxMustCreate(t, e.admin, gid, map[string]any{})
		e.rxRunBatch(t)
		d := e.rxDownload(t, e.admin, gid, ready.ID)
		if d.code != http.StatusOK || len(rxUnzipBytes(t, d.body).lines) == 0 {
			t.Fatalf("admin download = %d", d.code)
		}
		e.call(t, e.admin, http.MethodDelete, rxPath(gid, "/"+gcIDs(ready.ID)), nil).want(t, "admin delete", http.StatusNoContent)
		if r := e.rxExport(t, ready.ID); r.Status != store.RecordExportDeleted {
			t.Fatalf("after admin delete = %+v", r)
		}
		queued := e.rxMustCreate(t, e.admin, gid, map[string]any{})
		e.call(t, e.admin, http.MethodPost, rxPath(gid, "/"+gcIDs(queued.ID)+"/cancel"), nil).want(t, "admin cancel", http.StatusNoContent)
		if r := e.rxExport(t, queued.ID); r.Status != store.RecordExportCanceled {
			t.Fatalf("after admin cancel = %+v", r)
		}
		adminExport = e.rxMustCreate(t, e.admin, gid, map[string]any{})
		e.rxList(t, e.admin, gid)
		e.call(t, e.admin, http.MethodPost, rxPath(gid, "/preview"), map[string]any{"limit": map[string]any{"mode": "all"}}).want(t, "admin preview", http.StatusOK)
		e.rxDelegate(t, e.admin, gid, false).want(t, "admin sets delegation", http.StatusForbidden)
		g := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(gid), nil)
		if !bytes.Contains(g.body, []byte(`"record_exports":{"available":true,"delegation":true}`)) {
			t.Fatalf("group body %s", g.body)
		}
	})

	t.Run("#3 US4-4 群主关掉开关：群管理员马上被拒，他提交的照常做完，群主能下载", func(t *testing.T) {
		e.rxDelegate(t, e.owner, gid, false).want(t, "owner clears delegation", http.StatusOK)
		e.call(t, e.admin, http.MethodGet, rxPath(gid, ""), nil).want(t, "admin list", http.StatusForbidden)
		if d := e.rxDownload(t, e.admin, gid, adminExport.ID); d.code != http.StatusForbidden {
			t.Fatalf("admin download = %d", d.code)
		}
		e.rxRunBatch(t)
		found := false
		for _, it := range e.rxList(t, e.owner, gid).Items {
			found = found || (it.ID == adminExport.ID && it.SubmittedBy != nil && it.SubmittedBy.ID == groupAdminID && it.Status == "ready")
		}
		if !found {
			t.Fatal("admin's export missing for owner")
		}
		if d := e.rxDownload(t, e.owner, gid, adminExport.ID); d.code != http.StatusOK {
			t.Fatalf("owner download = %d", d.code)
		}
	})

	other := e.newGroup(t, -1009501)
	obp, ovid := e.blueprintIn(t, other, "rx-us4-b")
	e.rxRecordWith(t, rxRec{gid: other, bp: obp, vid: ovid})

	t.Run("#4 US4-11 用甲群的地址加乙群导出的编号：和不存在逐字节相同", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, other, map[string]any{})
		e.rxRunBatch(t)
		for _, c := range []struct{ method, suffix string }{
			{http.MethodPost, "/cancel"}, {http.MethodDelete, ""}, {http.MethodGet, "/download"},
		} {
			got := e.rxDo(t, e.owner, c.method, rxPath(gid, "/"+gcIDs(it.ID)+c.suffix), nil)
			none := e.rxDo(t, e.owner, c.method, rxPath(gid, "/99999999"+c.suffix), nil)
			if got.code != http.StatusNotFound || got.code != none.code || got.header.Get("X-Rulegram-Reason") != none.header.Get("X-Rulegram-Reason") ||
				!bytes.Equal(got.body, none.body) {
				t.Errorf("%s %s: %d %q vs %d %q", c.method, c.suffix, got.code, got.body, none.code, none.body)
			}
		}
		if r := e.rxExport(t, it.ID); r.Status != store.RecordExportReady {
			t.Fatalf("other group's export changed: %+v", r)
		}
	})

	g := e.newGroup(t, -1009502)
	gbp, gvid := e.blueprintIn(t, g, "rx-us4-c")
	e.rxRecordWith(t, rxRec{gid: g, bp: gbp, vid: gvid, event: store.EventMessage})

	t.Run("#5 #6 #7 US4-9 提交、429、换人也 429、Root 也占次数、0 条不占", func(t *testing.T) {
		e.rxSetLimit(t, 1)
		e.rxDelegate(t, e.owner, g, true).want(t, "delegate", http.StatusOK)
		before := e.rxList(t, e.owner, g)
		r := e.call(t, e.owner, http.MethodPost, rxPath(g, ""), map[string]any{"filter": map[string]any{"event": "join_request"}, "limit": map[string]any{"mode": "all"}})
		r.wantReason(t, "nothing to export", http.StatusUnprocessableEntity, "nothing_to_export")
		it := e.rxMustCreate(t, e.root, g, map[string]any{})
		if it.Status != "queued" {
			t.Fatalf("created = %+v", it)
		}
		after := e.rxList(t, e.owner, g)
		if after.Quota.Used != before.Quota.Used+1 || after.Items[0].ID != it.ID {
			t.Fatalf("quota %d -> %d, items %+v", before.Quota.Used, after.Quota.Used, after.Items)
		}
		loc, err := time.LoadLocation(after.Window.Timezone)
		if err != nil {
			t.Fatal(err)
		}
		now := e.clk.Now().In(loc)
		next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
		wantRetry := strconv.Itoa(int(math.Ceil(next.Sub(e.clk.Now()).Seconds())))
		for name, c := range map[string]*http.Client{"owner": e.owner, "admin": e.admin, "root": e.root} {
			r := e.rxCreate(t, c, g, map[string]any{})
			r.wantReason(t, name+" second submit", http.StatusTooManyRequests, "rate_limited")
		}
		h := e.rxCreateRaw(t, e.owner, g)
		if h.header.Get("Retry-After") != wantRetry {
			t.Fatalf("Retry-After = %q, want %s", h.header.Get("Retry-After"), wantRetry)
		}
		e.rxSetLimit(t, -1)
	})

	t.Run("#9 取消排队中的 204，再取消 409 not_queued，打包中的 409", func(t *testing.T) {
		it := e.rxMustCreate(t, e.owner, g, map[string]any{})
		e.call(t, e.owner, http.MethodPost, rxPath(g, "/"+gcIDs(it.ID)+"/cancel"), nil).want(t, "cancel", http.StatusNoContent)
		e.call(t, e.owner, http.MethodPost, rxPath(g, "/"+gcIDs(it.ID)+"/cancel"), nil).wantReason(t, "cancel again", http.StatusConflict, "not_queued")
		run := e.rxMustCreate(t, e.owner, g, map[string]any{})
		if err := e.DB.Model(&store.RecordExport{}).Where("id = ?", run.ID).Update("status", store.RecordExportRunning).Error; err != nil {
			t.Fatal(err)
		}
		e.call(t, e.owner, http.MethodPost, rxPath(g, "/"+gcIDs(run.ID)+"/cancel"), nil).wantReason(t, "cancel running", http.StatusConflict, "not_queued")
		if err := e.DB.Model(&store.RecordExport{}).Where("id = ?", run.ID).Update("status", store.RecordExportCanceled).Error; err != nil {
			t.Fatal(err)
		}
	})

	t.Run("US4-10 提交的人不再是群管理员：群主还看得到，他自己下不了", func(t *testing.T) {
		it := e.rxMustCreate(t, e.admin, g, map[string]any{})
		e.rxRunBatch(t)
		if err := store.DeleteGroupAdmin(context.Background(), e.DB, g, groupAdminID); err != nil {
			t.Fatal(err)
		}
		listed := false
		for _, x := range e.rxList(t, e.owner, g).Items {
			listed = listed || x.ID == it.ID
		}
		if !listed {
			t.Fatal("export gone for owner")
		}
		if d := e.rxDownload(t, e.admin, g, it.ID); d.code == http.StatusOK {
			t.Fatal("former admin downloaded")
		}
	})
}

func (e *rxEnv) rxCreateRaw(t *testing.T, c *http.Client, gid int64) rxRaw {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.BaseURL+rxPath(gid, ""), bytes.NewReader([]byte(`{"limit":{"mode":"all"}}`)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return rxRaw{code: resp.StatusCode, header: resp.Header}
}

func TestRecordExportUS4NoBackend(t *testing.T) {
	e := rxStart(t, -1009510, func(o *testutil.AppOptions) { o.NoRecordExports = true })
	bp, vid := e.blueprintIn(t, e.gid, "rx-us4-nb")
	e.rxRecordWith(t, rxRec{gid: e.gid, bp: bp, vid: vid})
	g := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid), nil)
	if !bytes.Contains(g.body, []byte(`"record_exports":{"available":false,"delegation":false}`)) {
		t.Fatalf("#8 group body %s", g.body)
	}
	e.rxCreate(t, e.owner, e.gid, map[string]any{}).wantReason(t, "#8 submit", http.StatusConflict, "exports_disabled")
}

//go:build integration

package app_test

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type fdFolderJSON struct {
	ID         int64        `json:"id"`
	Name       string       `json:"name"`
	Enabled    bool         `json:"enabled"`
	IsDefault  bool         `json:"is_default"`
	Blueprints []bpItemJSON `json:"blueprints"`
}

type fdLayoutJSON struct {
	Folders     []fdFolderJSON `json:"folders"`
	FolderCount int            `json:"folder_count"`
	FolderLimit int            `json:"folder_limit"`
}

func fdPath(gid int64, rest ...string) string {
	p := "/api/groups/" + strconv.FormatInt(gid, 10) + "/blueprint-folders"
	var pSb33 strings.Builder
	for _, r := range rest {
		pSb33.WriteString("/" + r)
	}
	p += pSb33.String()
	return p
}

func fdStop(id string, x int) map[string]any {
	return map[string]any{"id": id, "kind": "stop", "ref": id, "name": "终结" + id, "position": map[string]any{"x": x, "y": 100}, "config": map[string]any{}}
}

func (e *plEnv) layout(t *testing.T) fdLayoutJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid), nil)
	r.want(t, "listBlueprints", http.StatusOK)
	var l fdLayoutJSON
	mustJSON(t, r.body, &l)
	return l
}

func layoutBody(l fdLayoutJSON) map[string]any {
	fs := []any{}
	for _, f := range l.Folders {
		ids := []int64{}
		for _, b := range f.Blueprints {
			ids = append(ids, b.ID)
		}
		fs = append(fs, map[string]any{"id": f.ID, "blueprint_ids": ids})
	}
	return map[string]any{"folders": fs}
}

func (e *plEnv) folder(t *testing.T, name string) int64 {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPost, fdPath(e.gid), map[string]any{"name": name})
	r.want(t, "createBlueprintFolder "+name, http.StatusCreated)
	var f fdFolderJSON
	mustJSON(t, r.body, &f)
	if len(f.Blueprints) != 0 || !f.Enabled {
		t.Fatalf("new folder: %+v", f)
	}
	return f.ID
}

func (e *plEnv) setFolder(t *testing.T, id int64, body map[string]any) gcResp {
	t.Helper()
	return e.call(t, e.owner, http.MethodPatch, fdPath(e.gid, gcIDs(id)), body)
}

func (e *plEnv) place(t *testing.T, fid int64, ids ...int64) {
	t.Helper()
	l := e.layout(t)
	fs := []any{}
	for _, f := range l.Folders {
		keep := []int64{}
		if f.ID == fid {
			keep = append(keep, ids...)
		}
		for _, b := range f.Blueprints {
			if !slices.Contains(ids, b.ID) {
				keep = append(keep, b.ID)
			}
		}
		fs = append(fs, map[string]any{"id": f.ID, "blueprint_ids": keep})
	}
	e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/blueprint-layout", map[string]any{"folders": fs}).want(t, "setBlueprintLayout", http.StatusOK)
}

func (e *plEnv) bp(t *testing.T, event string, g map[string]any) int64 {
	t.Helper()
	e.seq++
	r := e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "fd" + strconv.Itoa(e.seq), "event": event})
	r.want(t, "createBlueprint", http.StatusCreated)
	id := gcID(t, r.body)
	if g != nil {
		e.save(t, id, 1, g)
	}
	return id
}

func (e *plEnv) byBlueprint(t *testing.T, id int64) int {
	t.Helper()
	return int(countRows(t, e.AppEnv, &store.ExecutionRecord{}, "blueprint_id = ?", id))
}

func (e *plEnv) traceCount(t *testing.T, id int64) int {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(id), "traces"), nil)
	r.want(t, "listBlueprintTraces", http.StatusOK)
	var out struct {
		Items []records.TraceSummary `json:"items"`
	}
	mustJSON(t, r.body, &out)
	return len(out.Items)
}

func (e *plEnv) burst(t *testing.T, n, want int) {
	t.Helper()
	for i := range n {
		e.push(models.Message{Text: "burst " + strconv.Itoa(i)})
	}
	e.WaitRecords(t, e.gid, want, plWait)
	e.WaitIdle(t)
	if got := e.recordCount(t); got != want {
		t.Fatalf("%d records, want %d", got, want)
	}
}

func srcRecord(label string) map[string]any {
	return plGraph(plSource(false, true, false), plRecord(label))
}

func srcStopRecord(label string) map[string]any {
	return plGraph(plSource(false, true, false), fdStop("s1", 240), plRecord(label))
}

func TestBlueprintFolders(t *testing.T) {
	const chat = int64(-1005501)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	def := e.layout(t).Folders[0]
	if !def.IsDefault {
		t.Fatalf("first folder is not the default: %+v", def)
	}
	e.setFolder(t, def.ID, map[string]any{"enabled": false}).want(t, "disable default folder", http.StatusOK)

	f1 := e.folder(t, "一")
	f2 := e.folder(t, "二")
	a := e.bp(t, "member_join", nil)
	b := e.bp(t, "message", srcStopRecord("B"))
	c := e.bp(t, "message", srcRecord("C"))
	d := e.bp(t, "message", srcRecord("D"))
	e.place(t, f1, a, b, c)
	e.place(t, f2, d)

	t.Run("AS1 AS3 AS4 SC-005 终结节点挡住本蓝图组后面的蓝图", func(t *testing.T) {
		e.burst(t, 10, 20)
		if e.byBlueprint(t, a) != 0 || e.byBlueprint(t, b) != 10 || e.byBlueprint(t, c) != 0 || e.byBlueprint(t, d) != 10 {
			t.Fatalf("A %d B %d C %d D %d", e.byBlueprint(t, a), e.byBlueprint(t, b), e.byBlueprint(t, c), e.byBlueprint(t, d))
		}
		rs := e.WaitRecords(t, e.gid, 20, plWait)
		for _, r := range rs {
			if r.BlueprintID != b {
				continue
			}
			dt := e.detail(t, e.owner, r.ID)
			if !dt.Trace.StoppedFolder || !slices.Equal(stepKinds(dt.Trace), []string{"event_source", "stop", "add_labels", "record_sink"}) || dt.Trace.Outcome != records.OutcomeEnded || dt.Trace.Recorded == nil {
				t.Fatalf("AS4 AS5 B trace: stopped %v steps %v outcome %s", dt.Trace.StoppedFolder, stepKinds(dt.Trace), dt.Trace.Outcome)
			}
			break
		}
		if e.traceCount(t, c) != 0 {
			t.Fatal("skipped C left a temporary trace")
		}
	})

	t.Run("AS2 SC-005 停用 B 后 C 照常执行", func(t *testing.T) {
		e.setEnabled(t, b, false)
		e.burst(t, 10, 40)
		if e.byBlueprint(t, b) != 10 || e.byBlueprint(t, c) != 10 || e.byBlueprint(t, d) != 20 {
			t.Fatalf("B %d C %d D %d", e.byBlueprint(t, b), e.byBlueprint(t, c), e.byBlueprint(t, d))
		}
		e.setEnabled(t, b, true)
	})

	t.Run("AS8 停用蓝图组后里面都不执行，启用后各自恢复", func(t *testing.T) {
		e.setEnabled(t, c, false)
		e.setFolder(t, f1, map[string]any{"enabled": false}).want(t, "disable folder", http.StatusOK)
		n := e.recordCount(t)
		e.burst(t, 1, n+1)
		if e.byBlueprint(t, b) != 10 || e.byBlueprint(t, d) != 21 {
			t.Fatalf("disabled folder ran: B %d D %d", e.byBlueprint(t, b), e.byBlueprint(t, d))
		}
		e.setFolder(t, f1, map[string]any{"enabled": true}).want(t, "enable folder", http.StatusOK)
		for _, f := range e.layout(t).Folders {
			if f.ID != f1 {
				continue
			}
			got := map[int64]bool{}
			for _, x := range f.Blueprints {
				got[x.ID] = x.Enabled
			}
			if !got[a] || !got[b] || got[c] {
				t.Fatalf("states after re-enable: %v", got)
			}
		}
		e.burst(t, 1, n+3)
		if e.byBlueprint(t, b) != 11 || e.byBlueprint(t, c) != 10 {
			t.Fatalf("after re-enable: B %d C %d", e.byBlueprint(t, b), e.byBlueprint(t, c))
		}
		e.setEnabled(t, c, true)
	})

	e.setFolder(t, f1, map[string]any{"enabled": false}).want(t, "park f1", http.StatusOK)
	e.setFolder(t, f2, map[string]any{"enabled": false}).want(t, "park f2", http.StatusOK)

	t.Run("AS6 AS7 终结之后失败、执行失败时", func(t *testing.T) {
		f := e.folder(t, "失败")
		dec := plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容")
		dec["position"] = map[string]any{"x": 480, "y": 0}
		stopThenFail := plGraph(plSource(false, true, false), fdStop("s1", 240), dec)
		failing := plGraph(plSource(false, true, false), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容"))
		x := e.bp(t, "message", failing)
		y := e.bp(t, "message", srcRecord("Y"))
		e.place(t, f, x, y)
		e.up.SetKeys("sk-nobody")
		defer e.up.SetKeys(gcKey1, gcKey2)

		n := e.recordCount(t)
		e.burst(t, 1, n+1)
		if e.byBlueprint(t, y) != 1 {
			t.Fatal("AS7 continue: Y did not run")
		}
		e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(x)), map[string]any{"on_failure": "stop"}).want(t, "on_failure stop", http.StatusOK)
		e.push(models.Message{Text: "stop on failure"})
		eventually(t, "x failed twice", func() bool { return e.traceCount(t, x) == 2 })
		e.WaitIdle(t)
		if e.byBlueprint(t, y) != 1 {
			t.Fatal("AS7 stop: Y ran after X failed")
		}

		e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(x)), map[string]any{"on_failure": "continue"}).want(t, "on_failure continue", http.StatusOK)
		e.save(t, x, 2, stopThenFail)
		e.push(models.Message{Text: "stop then fail"})
		eventually(t, "x failed after stop", func() bool { return e.traceCount(t, x) == 3 })
		e.WaitIdle(t)
		if e.byBlueprint(t, y) != 1 {
			t.Fatal("AS6: Y ran after X stopped and then failed")
		}
		e.setFolder(t, f, map[string]any{"enabled": false}).want(t, "park", http.StatusOK)
	})

	t.Run("AS9 新建的蓝图组排在最后，调整顺序立刻生效", func(t *testing.T) {
		f := e.folder(t, "顺序")
		l := e.layout(t)
		if l.Folders[len(l.Folders)-1].ID != f {
			t.Fatal("new folder is not last")
		}
		p := e.bp(t, "message", srcRecord("P"))
		q := e.bp(t, "message", srcRecord("Q"))
		e.place(t, f, p, q)
		order := func() []int64 {
			n := e.recordCount(t)
			e.burst(t, 1, n+2)
			rs := e.WaitRecords(t, e.gid, n+2, plWait)
			return []int64{rs[n].BlueprintID, rs[n+1].BlueprintID}
		}
		if got := order(); !slices.Equal(got, []int64{p, q}) {
			t.Fatalf("order %v, want P Q", got)
		}
		e.place(t, f, q, p)
		if got := order(); !slices.Equal(got, []int64{q, p}) {
			t.Fatalf("order %v, want Q P", got)
		}
		g := e.folder(t, "顺序二")
		e.place(t, g, q)
		e.setFolder(t, f, map[string]any{"enabled": false}).want(t, "disable", http.StatusOK)
		n := e.recordCount(t)
		e.burst(t, 1, n+1)
		if rs := e.WaitRecords(t, e.gid, n+1, plWait); rs[n].BlueprintID != q {
			t.Fatalf("moved blueprint did not run in its new folder: %d", rs[n].BlueprintID)
		}
	})
}

func TestBlueprintFolderRules(t *testing.T) {
	const chat = int64(-1005502)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	def := e.layout(t).Folders[0]

	t.Run("AS10 布局过时被拒绝", func(t *testing.T) {
		old := e.layout(t)
		e.bp(t, "message", nil)
		r := e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/blueprint-layout", layoutBody(old))
		r.wantReason(t, "stale layout after create", http.StatusConflict, "layout_changed")

		gone := e.bp(t, "message", nil)
		old = e.layout(t)
		e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(gone)), nil).want(t, "deleteBlueprint", http.StatusNoContent)
		r = e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/blueprint-layout", layoutBody(old))
		r.wantReason(t, "stale layout after delete", http.StatusConflict, "layout_changed")
		e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/blueprint-layout", layoutBody(e.layout(t))).want(t, "fresh layout", http.StatusOK)
	})

	t.Run("AS11 删除蓝图组", func(t *testing.T) {
		e.call(t, e.owner, http.MethodDelete, fdPath(e.gid, gcIDs(def.ID)), nil).wantReason(t, "delete default", http.StatusConflict, "folder_is_default")
		f := e.folder(t, "有东西")
		id := e.bp(t, "message", nil)
		e.place(t, f, id)
		e.call(t, e.owner, http.MethodDelete, fdPath(e.gid, gcIDs(f)), nil).want(t, "delete non-empty", http.StatusNoContent)
		for _, x := range e.layout(t).Folders {
			if x.ID == f {
				t.Fatal("deleted non-empty folder still listed")
			}
			for _, b := range x.Blueprints {
				if b.ID == id {
					t.Fatal("blueprint of deleted folder still listed")
				}
			}
		}
		empty := e.folder(t, "空")
		e.call(t, e.owner, http.MethodDelete, fdPath(e.gid, gcIDs(empty)), nil).want(t, "delete empty", http.StatusNoContent)
		for _, x := range e.layout(t).Folders {
			if x.ID == empty {
				t.Fatal("deleted folder still listed")
			}
		}
	})

	t.Run("AS13 蓝图组重名", func(t *testing.T) {
		e.folder(t, "广告")
		e.call(t, e.owner, http.MethodPost, fdPath(e.gid), map[string]any{"name": "广告"}).wantReason(t, "duplicate create", http.StatusConflict, "name_taken")
		other := e.folder(t, "其他")
		e.setFolder(t, other, map[string]any{"name": "广告"}).wantReason(t, "duplicate rename", http.StatusConflict, "name_taken")
		e.setFolder(t, def.ID, map[string]any{"name": "默认改名"}).want(t, "rename default", http.StatusOK)
	})

	t.Run("AS12 蓝图组数量上限", func(t *testing.T) {
		l := e.layout(t)
		if l.FolderLimit != 20 {
			t.Fatalf("folder limit %d", l.FolderLimit)
		}
		for i := l.FolderCount; i < l.FolderLimit; i++ {
			e.folder(t, "满"+strconv.Itoa(i))
		}
		r := e.call(t, e.owner, http.MethodPost, fdPath(e.gid), map[string]any{"name": "多一个"})
		r.wantReason(t, "21st folder", http.StatusConflict, "limit_reached")
		if n := countRows(t, e.AppEnv, &store.BlueprintFolder{}, "group_id = ?", e.gid); n != 20 {
			t.Fatalf("%d folders", n)
		}
	})
}

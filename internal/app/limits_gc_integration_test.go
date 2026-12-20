//go:build integration

package app_test

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type lgLimitJSON struct {
	Count  int  `json:"count"`
	Limit  int  `json:"limit"`
	Custom bool `json:"custom"`
}

type lgLimitsJSON struct {
	Blueprints        lgLimitJSON `json:"blueprints"`
	GroupLLMUpstreams lgLimitJSON `json:"group_llm_upstreams"`
}

type lgLayoutJSON struct {
	BlueprintCount       int  `json:"blueprint_count"`
	BlueprintLimit       int  `json:"blueprint_limit"`
	BlueprintLimitCustom bool `json:"blueprint_limit_custom"`
}

func lgRecordOnly(label string) map[string]any {
	return plGraph(plSource(false, false, false), plRecord(label))
}

func (e *plEnv) setLimits(t *testing.T, bp, llm *int) lgLimitsJSON {
	t.Helper()
	r := e.call(t, e.root, http.MethodPut, "/api/root/groups/"+gcIDs(e.gid)+"/limits", map[string]any{"blueprint_limit": bp, "llm_upstream_limit": llm})
	r.want(t, "setGroupLimits", http.StatusOK)
	var out lgLimitsJSON
	mustJSON(t, r.body, &out)
	return out
}

func (e *plEnv) lgLayout(t *testing.T) lgLayoutJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid), nil)
	r.want(t, "listBlueprints", http.StatusOK)
	var l lgLayoutJSON
	mustJSON(t, r.body, &l)
	return l
}

func (e *plEnv) tryCreate(t *testing.T, c *http.Client) gcResp {
	t.Helper()
	e.seq++
	return e.call(t, c, http.MethodPost, bpPath(e.gid), map[string]any{"name": "lg" + strconv.Itoa(e.seq), "event": "message"})
}

func (e *plEnv) liveBlueprints(t *testing.T) []store.Blueprint {
	t.Helper()
	var bs []store.Blueprint
	if err := e.DB.Where("group_id = ?", e.gid).Order("id").Find(&bs).Error; err != nil {
		t.Fatal(err)
	}
	return bs
}

func TestBlueprintLimits(t *testing.T) {
	e := plStart(t, -1007501, models.ChatTypeSupergroup, nil)

	t.Run("AS1 默认上限 10，第 11 张被拒绝", func(t *testing.T) {
		r := e.call(t, e.root, http.MethodGet, "/api/root/blueprint-settings", nil)
		r.want(t, "getBlueprintSettings", http.StatusOK)
		var s struct {
			GroupLimit      int `json:"group_limit"`
			SendPerMinute   int `json:"send_per_minute"`
			DryRunPerMinute int `json:"dry_run_per_minute"`
		}
		mustJSON(t, r.body, &s)
		if s.GroupLimit != 10 || s.SendPerMinute != 5 || s.DryRunPerMinute != 10 {
			t.Fatalf("default settings %+v", s)
		}
		for range 10 {
			e.tryCreate(t, e.owner).want(t, "create within limit", http.StatusCreated)
		}
		e.tryCreate(t, e.owner).wantReason(t, "11th", http.StatusConflict, "limit_reached")
		if l := e.lgLayout(t); l.BlueprintCount != 10 || l.BlueprintLimit != 10 || l.BlueprintLimitCustom {
			t.Fatalf("layout %+v", l)
		}
	})

	t.Run("AS2 SC-007 调到 30 再调到 10，已有的照常可用", func(t *testing.T) {
		got := e.setLimits(t, ptr(30), nil)
		if got.Blueprints != (lgLimitJSON{Count: 10, Limit: 30, Custom: true}) {
			t.Fatalf("limits %+v", got)
		}
		for range 20 {
			e.tryCreate(t, e.owner).want(t, "create to 30", http.StatusCreated)
		}
		e.tryCreate(t, e.owner).wantReason(t, "31st", http.StatusConflict, "limit_reached")
		got = e.setLimits(t, ptr(10), nil)
		if got.Blueprints != (lgLimitJSON{Count: 30, Limit: 10, Custom: true}) {
			t.Fatalf("lowered limits %+v", got)
		}
		bs := e.liveBlueprints(t)
		if len(bs) != 30 {
			t.Fatalf("%d blueprints after lowering", len(bs))
		}
		for _, b := range bs {
			e.save(t, b.ID, 1, lgRecordOnly("over"))
		}
		first := bs[0].ID
		vr := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(first), "versions", "1"), nil)
		vr.want(t, "getBlueprintVersion", http.StatusOK)
		var v1 bpVersionJSON
		mustJSON(t, vr.body, &v1)
		e.bpSave(t, e.owner, first, 2, v1.Graph).want(t, "restore v1", http.StatusCreated)
		e.save(t, first, 3, lgRecordOnly("over"))
		e.setEnabled(t, first, false)
		e.setEnabled(t, first, true)
		e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(first)), map[string]any{"name": "renamed-over"}).want(t, "rename over limit", http.StatusOK)
		e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(bs[29].ID)), nil).want(t, "delete over limit", http.StatusNoContent)
		e.tryCreate(t, e.owner).wantReason(t, "create over limit", http.StatusConflict, "limit_reached")

		e.push(models.Message{Text: "everyone runs"})
		e.WaitRecords(t, e.gid, 29, plWait)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != 29 {
			t.Fatalf("%d records from 29 blueprints over the limit", n)
		}

		for _, b := range bs[9:29] {
			e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(b.ID)), nil).want(t, "delete down", http.StatusNoContent)
		}
		if l := e.lgLayout(t); l.BlueprintCount != 9 || l.BlueprintLimit != 10 || !l.BlueprintLimitCustom {
			t.Fatalf("layout at 9: %+v", l)
		}
		e.tryCreate(t, e.owner).want(t, "10th after deleting", http.StatusCreated)
		e.tryCreate(t, e.owner).wantReason(t, "11th after deleting", http.StatusConflict, "limit_reached")
	})

	t.Run("AS3 撤掉单独设置回到默认", func(t *testing.T) {
		e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 12, "send_per_minute": 5, "dry_run_per_minute": 10}).want(t, "setBlueprintSettings", http.StatusOK)
		if got := e.setLimits(t, nil, nil); got.Blueprints != (lgLimitJSON{Count: 10, Limit: 12, Custom: false}) {
			t.Fatalf("cleared limits %+v", got)
		}
		e.tryCreate(t, e.owner).want(t, "11th under default 12", http.StatusCreated)
		e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 10, "send_per_minute": 5, "dry_run_per_minute": 10}).want(t, "setBlueprintSettings back", http.StatusOK)
		if l := e.lgLayout(t); l.BlueprintCount != 11 || l.BlueprintLimit != 10 || l.BlueprintLimitCustom {
			t.Fatalf("layout follows default: %+v", l)
		}
		e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 0, "send_per_minute": 5, "dry_run_per_minute": 10}).wantField(t, "limit 0", "body.group_limit", "out_of_range")
		for _, n := range []int{0, 21} {
			e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 10, "send_per_minute": n, "dry_run_per_minute": 10}).wantField(t, "send_per_minute out of range", "body.send_per_minute", "out_of_range")
		}
		e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 10, "dry_run_per_minute": 10}).want(t, "send_per_minute is required", http.StatusUnprocessableEntity)
		for _, n := range []int{0, 61} {
			e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 10, "send_per_minute": 5, "dry_run_per_minute": n}).wantField(t, "dry_run_per_minute out of range", "body.dry_run_per_minute", "out_of_range")
		}
		e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 10, "send_per_minute": 5}).want(t, "dry_run_per_minute is required", http.StatusUnprocessableEntity)
	})

	t.Run("AS4 SC-007 并发新建卡在上限最多一个成功", func(t *testing.T) {
		e.setLimits(t, ptr(13), nil)
		e.tryCreate(t, e.owner).want(t, "12th", http.StatusCreated)
		for round := range 5 {
			if n := len(e.liveBlueprints(t)); n != 12 {
				t.Fatalf("round %d starts with %d blueprints", round, n)
			}
			var wg sync.WaitGroup
			codes := make([]int, 2)
			for i, c := range []*http.Client{e.owner, e.admin} {
				name := fmt.Sprintf("race%d-%d", round, i)
				wg.Add(1)
				go func() {
					defer wg.Done()
					code, _, err := tryJSON(t.Context(), c, http.MethodPost, e.BaseURL+bpPath(e.gid), map[string]any{"name": name, "event": "message"})
					if err != nil {
						t.Error(err)
					}
					codes[i] = code
				}()
			}
			wg.Wait()
			ok := 0
			for _, c := range codes {
				switch c {
				case http.StatusCreated:
					ok++
				case http.StatusConflict:
				default:
					t.Fatalf("round %d: status %v", round, codes)
				}
			}
			bs := e.liveBlueprints(t)
			if ok != 1 || len(bs) != 13 {
				t.Fatalf("round %d: %d succeeded, %d blueprints", round, ok, len(bs))
			}
			e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(bs[len(bs)-1].ID)), nil).want(t, "reset race", http.StatusNoContent)
		}
	})

	t.Run("AS5 Root 群列表的两个上限", func(t *testing.T) {
		e.setLimit(t, 5)
		e.mustCreate(t, e.owner, e.gid, "own-1", gcKey1)
		e.setLimits(t, nil, ptr(3))
		var page struct {
			Items []struct {
				ID int64 `json:"id"`
				lgLimitsJSON
			} `json:"items"`
		}
		r := e.call(t, e.root, http.MethodGet, "/api/root/groups", nil)
		r.want(t, "listAllGroups", http.StatusOK)
		mustJSON(t, r.body, &page)
		found := false
		for _, it := range page.Items {
			if it.ID == e.gid {
				found = true
				if it.Blueprints != (lgLimitJSON{Count: 12, Limit: 10, Custom: false}) || it.GroupLLMUpstreams != (lgLimitJSON{Count: 1, Limit: 3, Custom: true}) {
					t.Fatalf("root group row %+v", it.lgLimitsJSON)
				}
			}
		}
		if !found {
			t.Fatalf("group missing: %s", r.body)
		}
		e.call(t, e.root, http.MethodPut, "/api/root/groups/999999/limits", map[string]any{"blueprint_limit": nil, "llm_upstream_limit": nil}).want(t, "missing group", http.StatusNotFound)
		e.call(t, e.root, http.MethodPut, "/api/root/groups/"+gcIDs(e.gid)+"/limits", map[string]any{"blueprint_limit": 1001, "llm_upstream_limit": nil}).wantReason(t, "1001", http.StatusUnprocessableEntity, "invalid_input")
	})

	t.Run("AS6 群自带LLM上游上限调低后已有的照常可用", func(t *testing.T) {
		a := e.mustCreate(t, e.owner, e.gid, "own-2", gcKey1)
		b := e.mustCreate(t, e.owner, e.gid, "own-3", gcKey1)
		e.setLimits(t, nil, ptr(1))
		e.gcEnv.create(t, e.owner, e.gid, "own-4", gcKey1).wantReason(t, "over group llm limit", http.StatusConflict, "limit_reached")
		if l, _ := e.gcEnv.list(t, e.owner, e.gid); l.GroupLLMUpstreamCount != 3 || l.GroupLLMUpstreamLimit != 1 {
			t.Fatalf("group llm page count %d limit %d", l.GroupLLMUpstreamCount, l.GroupLLMUpstreamLimit)
		}
		e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(a)), map[string]any{"name": "own-2b"}).want(t, "rename", http.StatusOK)
		e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(a)), map[string]any{"key": gcKey2}).want(t, "overwrite key", http.StatusOK)
		e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(a), "test"), nil).want(t, "test", http.StatusOK)
		e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(b)), nil).want(t, "delete", http.StatusNoContent)
		if got := e.setLimits(t, nil, nil); got.GroupLLMUpstreams != (lgLimitJSON{Count: 2, Limit: 5, Custom: false}) {
			t.Fatalf("cleared llm limit %+v", got)
		}
	})

	t.Run("AS11 非 Root 调实例接口 404", func(t *testing.T) {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPut, "/api/root/groups/" + gcIDs(e.gid) + "/limits", map[string]any{"blueprint_limit": 100, "llm_upstream_limit": nil}},
			{http.MethodGet, "/api/root/blueprint-settings", nil},
			{http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 100, "send_per_minute": 5, "dry_run_per_minute": 10}},
			{http.MethodGet, "/api/root/blueprint-gc", nil},
			{http.MethodPost, "/api/root/blueprint-gc", nil},
		} {
			for _, who := range []*http.Client{e.owner, e.plain} {
				e.call(t, who, c.method, c.path, c.body).want(t, "non-root "+c.method+" "+c.path, http.StatusNotFound)
			}
		}
	})
}

func (e *plEnv) gcPreview(t *testing.T, c *http.Client, gid int64) int {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(gid)+"/blueprint-gc", nil)
	r.want(t, "previewBlueprintGC", http.StatusOK)
	var v struct {
		Versions int `json:"versions"`
	}
	mustJSON(t, r.body, &v)
	return v.Versions
}

func (e *plEnv) gcRun(t *testing.T, c *http.Client, gid int64) int {
	t.Helper()
	r := e.call(t, c, http.MethodPost, "/api/groups/"+gcIDs(gid)+"/blueprint-gc", nil)
	r.want(t, "runBlueprintGC", http.StatusOK)
	var v struct {
		Deleted int `json:"deleted"`
	}
	mustJSON(t, r.body, &v)
	return v.Deleted
}

func (e *plEnv) versionsOf(t *testing.T, bp int64) []int {
	t.Helper()
	var vs []store.BlueprintVersion
	if err := e.DB.Where("blueprint_id = ?", bp).Order("version").Find(&vs).Error; err != nil {
		t.Fatal(err)
	}
	out := make([]int, len(vs))
	for i, v := range vs {
		out[i] = v.Version
	}
	return out
}

func (e *plEnv) createIn(t *testing.T, gid int64, name string) int64 {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPost, bpPath(gid), map[string]any{"name": name, "event": "message"})
	r.want(t, "createBlueprint "+name, http.StatusCreated)
	return gcID(t, r.body)
}

func (e *plEnv) failDeletes(t *testing.T, gid int64) (undo func()) {
	t.Helper()
	var stmts, drop []string
	if e.DB.Dialector.Name() == "postgres" {
		stmts = []string{
			fmt.Sprintf(`CREATE FUNCTION rg_test_gc_fail() RETURNS trigger AS $$ BEGIN IF OLD.group_id = %d THEN RAISE EXCEPTION 'test gc failure'; END IF; RETURN OLD; END $$ LANGUAGE plpgsql`, gid),
			`CREATE TRIGGER rg_test_gc_fail BEFORE DELETE ON blueprint_versions FOR EACH ROW EXECUTE FUNCTION rg_test_gc_fail()`,
		}
		drop = []string{`DROP TRIGGER rg_test_gc_fail ON blueprint_versions`, `DROP FUNCTION rg_test_gc_fail()`}
	} else {
		stmts = []string{fmt.Sprintf(`CREATE TRIGGER rg_test_gc_fail BEFORE DELETE ON blueprint_versions WHEN OLD.group_id = %d BEGIN SELECT RAISE(ABORT, 'test gc failure'); END`, gid)}
		drop = []string{`DROP TRIGGER rg_test_gc_fail`}
	}
	for _, s := range stmts {
		if err := e.DB.Exec(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		for _, s := range drop {
			if err := e.DB.Exec(s).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestBlueprintGC(t *testing.T) {
	clk := newTestClock()
	e := plStart(t, -1007502, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneBlueprint = func(b *blueprint.Options) { b.Clock = clk.Now }
	})
	bGid := e.addGroup(t, -1007503, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
	cGid := e.addGroup(t, -1007504, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)

	bp := e.createIn(t, e.gid, "gc-main")
	e.save(t, bp, 1, e.jevChain("v2", plSource(false, false, true)))
	e.push(models.Message{Text: "on v2"})
	e.WaitRecords(t, e.gid, 1, plWait)
	e.save(t, bp, 2, lgRecordOnly("v3"))
	e.setEnabled(t, bp, false)
	e.save(t, bp, 3, lgRecordOnly("v4"))
	gone := e.createIn(t, bGid, "gc-gone")
	e.call(t, e.owner, http.MethodDelete, bpPath(bGid, gcIDs(gone)), nil).want(t, "delete gc-gone", http.StatusNoContent)
	clk.Advance(2 * time.Hour)
	e.save(t, bp, 4, lgRecordOnly("v5"))
	clk.Advance(10 * time.Minute)

	t.Run("AS9 群管理员调清理旧版本 403", func(t *testing.T) {
		e.call(t, e.admin, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprint-gc", nil).want(t, "admin preview", http.StatusForbidden)
		e.call(t, e.admin, http.MethodPost, "/api/groups/"+gcIDs(e.gid)+"/blueprint-gc", nil).want(t, "admin run", http.StatusForbidden)
		e.call(t, e.plain, http.MethodPost, "/api/groups/"+gcIDs(e.gid)+"/blueprint-gc", nil).want(t, "plain run", http.StatusNotFound)
		var g groupJSON
		mustJSON(t, e.call(t, e.admin, http.MethodGet, "/api/groups/"+gcIDs(e.gid), nil).body, &g)
		for _, a := range g.AllowedActions {
			if a == "group.blueprints.gc" {
				t.Fatal("admin allowed to gc")
			}
		}
	})

	t.Run("AS7 只删第 1、3 版", func(t *testing.T) {
		if n := e.gcPreview(t, e.owner, e.gid); n != 2 {
			t.Fatalf("preview %d, want 2", n)
		}
		if n := e.gcRun(t, e.owner, e.gid); n != 2 {
			t.Fatalf("deleted %d, want 2", n)
		}
		if vs := e.versionsOf(t, bp); fmt.Sprint(vs) != "[2 4 5]" {
			t.Fatalf("versions left %v", vs)
		}
		e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(bp), "versions", "1"), nil).want(t, "deleted version", http.StatusNotFound)
		if n := e.recordCount(t); n != 1 {
			t.Fatalf("%d records after gc", n)
		}
	})

	t.Run("AS8 已删除蓝图的版本超过 1 小时后被删", func(t *testing.T) {
		if n := e.gcPreview(t, e.owner, bGid); n != 1 {
			t.Fatalf("preview %d, want 1", n)
		}
		if n := e.gcRun(t, e.root, bGid); n != 1 {
			t.Fatalf("deleted %d, want 1", n)
		}
		if vs := e.versionsOf(t, gone); len(vs) != 0 {
			t.Fatalf("deleted blueprint keeps %v", vs)
		}
	})

	t.Run("AS10 总 GC 某个群出错不影响其他群", func(t *testing.T) {
		e.save(t, bp, 5, lgRecordOnly("v6"))
		cbp := e.createIn(t, cGid, "gc-c")
		e.call(t, e.owner, http.MethodDelete, bpPath(cGid, gcIDs(cbp)), nil).want(t, "delete gc-c", http.StatusNoContent)
		clk.Advance(2 * time.Hour)

		r := e.call(t, e.root, http.MethodGet, "/api/root/blueprint-gc", nil)
		r.want(t, "previewAllBlueprintGC", http.StatusOK)
		var pv struct {
			Groups   int `json:"groups"`
			Versions int `json:"versions"`
		}
		mustJSON(t, r.body, &pv)
		if pv.Groups != 2 || pv.Versions != 3 {
			t.Fatalf("preview all %s", r.body)
		}

		undo := e.failDeletes(t, cGid)
		r = e.call(t, e.root, http.MethodPost, "/api/root/blueprint-gc", nil)
		undo()
		r.want(t, "runAllBlueprintGC", http.StatusOK)
		var res struct {
			Results []struct {
				GroupID int64   `json:"group_id"`
				Title   string  `json:"title"`
				Deleted int     `json:"deleted"`
				Error   *string `json:"error"`
			} `json:"results"`
		}
		mustJSON(t, r.body, &res)
		if len(res.Results) != 2 {
			t.Fatalf("results %s", r.body)
		}
		for _, it := range res.Results {
			switch it.GroupID {
			case e.gid:
				if it.Deleted != 2 || it.Error != nil || it.Title == "" {
					t.Fatalf("main group result %s", r.body)
				}
			case cGid:
				if it.Error == nil || *it.Error != "internal" || it.Deleted != 0 {
					t.Fatalf("failing group result %s", r.body)
				}
			default:
				t.Fatalf("unexpected group %s", r.body)
			}
		}
		if vs := e.versionsOf(t, bp); fmt.Sprint(vs) != "[2 6]" {
			t.Fatalf("versions left %v", vs)
		}
		if vs := e.versionsOf(t, cbp); len(vs) != 1 {
			t.Fatalf("failing group's versions %v", vs)
		}
	})

	t.Run("SC-008 清理之后每条执行记录都还能打开并带当时的图", func(t *testing.T) {
		var rs []store.ExecutionRecord
		if err := e.DB.Find(&rs).Error; err != nil || len(rs) == 0 {
			t.Fatalf("records %d %v", len(rs), err)
		}
		for _, r := range rs {
			d := e.detail(t, e.owner, r.ID)
			if d.Version != 2 || len(d.Graph.Nodes) != 3 {
				t.Fatalf("record %d after gc: v%d graph %+v", r.ID, d.Version, d.Graph)
			}
		}
	})
}

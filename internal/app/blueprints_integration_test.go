//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type bpItemJSON struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Event          string  `json:"event"`
	Enabled        bool    `json:"enabled"`
	DebugUntil     *string `json:"debug_until"`
	OnFailure      string  `json:"on_failure"`
	CurrentVersion int     `json:"current_version"`
}

type bpLayoutJSON struct {
	Folders []struct {
		ID         int64        `json:"id"`
		Name       string       `json:"name"`
		IsDefault  bool         `json:"is_default"`
		Blueprints []bpItemJSON `json:"blueprints"`
	} `json:"folders"`
	BlueprintCount int `json:"blueprint_count"`
	BlueprintLimit int `json:"blueprint_limit"`
	FolderLimit    int `json:"folder_limit"`
}

type bpWarningJSON struct {
	Location string `json:"location"`
	Code     string `json:"code"`
}

type bpVersionJSON struct {
	Version int `json:"version"`
	SavedBy struct {
		TelegramID int64 `json:"telegram_id"`
	} `json:"saved_by"`
	SavedAt string          `json:"saved_at"`
	Graph   json.RawMessage `json:"graph"`
}

type bpDetailJSON struct {
	bpItemJSON
	FolderID int64         `json:"folder_id"`
	Version  bpVersionJSON `json:"version"`
	Graph    struct {
		Schema int `json:"schema"`
		Nodes  []struct {
			ID     string          `json:"id"`
			Kind   string          `json:"kind"`
			Name   string          `json:"name"`
			Config json.RawMessage `json:"config"`
		} `json:"nodes"`
		Edges []json.RawMessage `json:"edges"`
	} `json:"graph"`
	Warnings []bpWarningJSON `json:"warnings"`
}

type bpSavedJSON struct {
	Version  bpVersionJSON   `json:"version"`
	Warnings []bpWarningJSON `json:"warnings"`
}

func bpPath(gid int64, rest ...string) string {
	p := "/api/groups/" + strconv.FormatInt(gid, 10) + "/blueprints"
	for _, r := range rest {
		p += "/" + r
	}
	return p
}

func sourceNode(id string) map[string]any {
	return map[string]any{"id": id, "kind": "event_source", "name": "消息源", "position": map[string]any{"x": 0, "y": 0},
		"config": map[string]any{"event": "message", "edits": false,
			"exclude":        map[string]any{"admins": true, "bots": true, "channel_forwards": true},
			"sender_profile": true}}
}

func decisionNode(id, name string, glID int64) map[string]any {
	return map[string]any{"id": id, "kind": "decision", "name": name, "position": map[string]any{"x": 240, "y": 0},
		"config": map[string]any{
			"llm_upstream": map[string]any{"kind": "group", "id": glID},
			"model":        map[string]any{"model_id": "m-a", "extra_params": ""},
			"blocks":       []string{"message", "sender"},
			"questions":    []any{map[string]any{"name": "money", "type": "yes_no", "instructions": "是否包含金钱相关内容", "options": []any{}}},
		}}
}

func recordNode(id string) map[string]any {
	return map[string]any{"id": id, "kind": "record_sink", "name": "记录", "position": map[string]any{"x": 480, "y": 0},
		"config": map[string]any{"label": "疑似广告"}}
}

func edge(id, from, to string) map[string]any {
	return map[string]any{"id": id, "from": map[string]any{"node": from, "port": "out"}, "to": map[string]any{"node": to, "port": "in"}}
}

func chainGraph(glID int64) map[string]any {
	return map[string]any{"schema": 1,
		"nodes": []any{sourceNode("src"), decisionNode("d1", "金钱", glID), recordNode("r1")},
		"edges": []any{edge("e1", "src", "d1"), edge("e2", "d1", "r1")}}
}

func (e *gcEnv) bpCreate(t *testing.T, c *http.Client, name string) bpDetailJSON {
	t.Helper()
	r := e.call(t, c, http.MethodPost, bpPath(e.gid), map[string]any{"name": name, "event": "message"})
	r.want(t, "createBlueprint "+name, http.StatusCreated)
	var d bpDetailJSON
	mustJSON(t, r.body, &d)
	return d
}

func (e *gcEnv) bpSave(t *testing.T, c *http.Client, id int64, base int, g any) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPost, bpPath(e.gid, gcIDs(id), "versions"), map[string]any{"base_version": base, "graph": g})
}

func (e *gcEnv) bpGet(t *testing.T, c *http.Client, id int64) bpDetailJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, bpPath(e.gid, gcIDs(id)), nil)
	r.want(t, "getBlueprint", http.StatusOK)
	var d bpDetailJSON
	mustJSON(t, r.body, &d)
	return d
}

func (e *gcEnv) bpLayout(t *testing.T, c *http.Client) bpLayoutJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, bpPath(e.gid), nil)
	r.want(t, "listBlueprints", http.StatusOK)
	var l bpLayoutJSON
	mustJSON(t, r.body, &l)
	return l
}

func (r gcResp) wantGraphError(t *testing.T, what, location, code string) {
	t.Helper()
	r.wantReason(t, what, http.StatusUnprocessableEntity, "graph_invalid")
	var e gcErrJSON
	mustJSON(t, r.body, &e)
	for _, d := range e.Errors {
		if d.Location == location && d.Message == code {
			return
		}
	}
	t.Fatalf("%s: errors %+v lack %s %s", what, e.Errors, location, code)
}

func TestBlueprintsCRUD(t *testing.T) {
	e := gcStart(t, -100401)
	gl := e.mustCreate(t, e.owner, e.gid, "我的", gcKey1)

	// 场景 1：新建后在默认蓝图组的最后，第 1 版只有消息源。
	first := e.bpCreate(t, e.owner, "first")
	d := e.bpCreate(t, e.owner, "ad-check")
	if !d.Enabled || d.CurrentVersion != 1 || d.OnFailure != "continue" || d.Event != "message" ||
		len(d.Graph.Nodes) != 1 || d.Graph.Nodes[0].Kind != "event_source" || d.Graph.Nodes[0].Name != "消息源" || len(d.Graph.Edges) != 0 {
		t.Fatalf("new blueprint: %+v", d)
	}
	l := e.bpLayout(t, e.owner)
	if len(l.Folders) != 1 || !l.Folders[0].IsDefault || l.Folders[0].ID != d.FolderID || l.BlueprintCount != 2 || l.FolderLimit != 20 {
		t.Fatalf("layout: %+v", l)
	}
	if bs := l.Folders[0].Blueprints; len(bs) != 2 || bs[0].ID != first.ID || bs[1].ID != d.ID {
		t.Fatalf("order: %+v", bs)
	}
	en := e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "en", "event": "member_join", "source_name": "Event source"})
	en.want(t, "createBlueprint en", http.StatusCreated)
	var ed bpDetailJSON
	mustJSON(t, en.body, &ed)
	if ed.Graph.Nodes[0].Name != "Event source" || !strings.Contains(string(ed.Graph.Nodes[0].Config), `"added_by_admins":true`) {
		t.Fatalf("member_join source: %+v", ed.Graph.Nodes[0])
	}

	// 场景 2：画「消息源 → 决策节点 → 记录节点」保存成第 2 版，版本历史有保存的人和时间。
	r := e.bpSave(t, e.owner, d.ID, 1, chainGraph(gl))
	r.want(t, "save v2", http.StatusCreated)
	var sv bpSavedJSON
	mustJSON(t, r.body, &sv)
	if sv.Version.Version != 2 || sv.Version.SavedBy.TelegramID != groupOwnerID || sv.Version.SavedAt == "" || len(sv.Warnings) != 0 {
		t.Fatalf("saved: %s", r.body)
	}
	hr := e.call(t, e.admin, http.MethodGet, bpPath(e.gid, gcIDs(d.ID), "versions"), nil)
	hr.want(t, "listBlueprintVersions", http.StatusOK)
	var hist struct {
		Items      []bpVersionJSON `json:"items"`
		NextCursor *string         `json:"next_cursor"`
	}
	mustJSON(t, hr.body, &hist)
	if len(hist.Items) != 2 || hist.Items[0].Version != 2 || hist.Items[0].SavedBy.TelegramID != groupOwnerID || hist.Items[1].Version != 1 || hist.NextCursor != nil {
		t.Fatalf("history: %s", hr.body)
	}
	hr = e.call(t, e.admin, http.MethodGet, bpPath(e.gid, gcIDs(d.ID), "versions")+"?limit=1", nil)
	mustJSON(t, hr.body, &hist)
	if len(hist.Items) != 1 || hist.NextCursor == nil {
		t.Fatalf("history page 1: %s", hr.body)
	}
	hr = e.call(t, e.admin, http.MethodGet, bpPath(e.gid, gcIDs(d.ID), "versions")+"?limit=1&cursor="+*hist.NextCursor, nil)
	mustJSON(t, hr.body, &hist)
	if len(hist.Items) != 1 || hist.Items[0].Version != 1 || hist.NextCursor != nil {
		t.Fatalf("history page 2: %s", hr.body)
	}

	// 场景 3：结构错误被拒绝，errors 定位到节点或连线。
	bad := []struct {
		name, loc, code string
		g               map[string]any
	}{
		{"no source", "graph", "source_missing", map[string]any{"schema": 1, "nodes": []any{recordNode("r1")}, "edges": []any{}}},
		{"unconnected", "nodes/r1", "input_unconnected", map[string]any{"schema": 1, "nodes": []any{sourceNode("src"), recordNode("r1")}, "edges": []any{}}},
		{"bad edge", "edges/e1", "edge_endpoint_invalid", map[string]any{"schema": 1, "nodes": []any{sourceNode("src"), recordNode("r1")}, "edges": []any{edge("e1", "r1", "src")}}},
		{"bad name", "nodes/d1/name", "name_invalid", map[string]any{"schema": 1,
			"nodes": []any{sourceNode("src"), decisionNode("d1", " x", gl), recordNode("r1")},
			"edges": []any{edge("e1", "src", "d1"), edge("e2", "d1", "r1")}}},
		{"unknown upstream", "nodes/d1/config/llm_upstream", "llm_upstream_not_found", chainGraph(gl + 1000)},
	}
	for _, b := range bad {
		e.bpSave(t, e.owner, d.ID, 2, b.g).wantGraphError(t, b.name, b.loc, b.code)
	}

	// 场景 4：可用性问题保存成功并带 warnings。
	e.setTemplateEnabled(t, false)
	r = e.bpSave(t, e.owner, d.ID, 2, chainGraph(gl))
	r.want(t, "save with warning", http.StatusCreated)
	mustJSON(t, r.body, &sv)
	if sv.Version.Version != 3 || len(sv.Warnings) != 1 || sv.Warnings[0].Location != "nodes/d1" || sv.Warnings[0].Code != "template_disabled" {
		t.Fatalf("warnings: %s", r.body)
	}
	if got := e.bpGet(t, e.owner, d.ID); len(got.Warnings) != 1 || got.Warnings[0].Code != "template_disabled" {
		t.Fatalf("get warnings: %+v", got.Warnings)
	}
	e.setTemplateEnabled(t, true)
	if got := e.bpGet(t, e.owner, d.ID); len(got.Warnings) != 0 {
		t.Fatalf("warnings recomputed on read: %+v", got.Warnings)
	}

	// 场景 5：两个保存基于同一版，后者 409 version_conflict。
	e.bpSave(t, e.owner, d.ID, 3, chainGraph(gl)).want(t, "save v4", http.StatusCreated)
	e.bpSave(t, e.admin, d.ID, 3, chainGraph(gl)).wantReason(t, "stale save", http.StatusConflict, "version_conflict")

	// 场景 6：恢复第 2 版产生新版本。
	vr := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(d.ID), "versions", "2"), nil)
	vr.want(t, "getBlueprintVersion", http.StatusOK)
	var v2 bpVersionJSON
	mustJSON(t, vr.body, &v2)
	r = e.bpSave(t, e.owner, d.ID, 4, v2.Graph)
	r.want(t, "restore v2", http.StatusCreated)
	mustJSON(t, r.body, &sv)
	if sv.Version.Version != 5 {
		t.Fatalf("restore: %s", r.body)
	}
	e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(d.ID), "versions", "99"), nil).want(t, "missing version", http.StatusNotFound)

	// 场景 7：PATCH 不产生新版本。
	for _, p := range []map[string]any{{"enabled": false}, {"enabled": true}, {"name": "ad-check-2"}, {"debug": true}, {"on_failure": "stop"}} {
		pr := e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(d.ID)), p)
		pr.want(t, "updateBlueprint", http.StatusOK)
		var pd bpDetailJSON
		mustJSON(t, pr.body, &pd)
		if pd.CurrentVersion != 5 {
			t.Fatalf("patch %v made a version: %s", p, pr.body)
		}
	}
	got := e.bpGet(t, e.owner, d.ID)
	if got.Name != "ad-check-2" || !got.Enabled || got.DebugUntil == nil || got.OnFailure != "stop" {
		t.Fatalf("patched: %+v", got)
	}
	e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(d.ID)), map[string]any{"debug": false}).want(t, "debug off", http.StatusOK)
	if got := e.bpGet(t, e.owner, d.ID); got.DebugUntil != nil {
		t.Fatalf("debug off: %+v", got)
	}
	e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(d.ID)), map[string]any{"on_failure": "x"}).wantField(t, "bad on_failure", "body.on_failure", "unknown_value")

	// 场景 8：重名、含空白、超过 32 个字符被拒绝。
	e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "first", "event": "message"}).wantReason(t, "dup", http.StatusConflict, "name_taken")
	e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(d.ID)), map[string]any{"name": "first"}).wantReason(t, "dup rename", http.StatusConflict, "name_taken")
	e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "a b", "event": "message"}).wantField(t, "space", "body.name", "invalid_chars")
	e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": strings.Repeat("名", 33), "event": "message"}).wantField(t, "long", "body.name", "too_long")
	e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": strings.Repeat("名", 32), "event": "message"}).want(t, "32 chars", http.StatusCreated)

	// 场景 9：删除后名字可再用，版本保留。
	e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(first.ID)), nil).want(t, "deleteBlueprint", http.StatusNoContent)
	e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(first.ID)), nil).want(t, "deleted", http.StatusNotFound)
	if n := countRows(t, e.AppEnv, &store.BlueprintVersion{}, "blueprint_id = ? AND replaced_at IS NOT NULL", first.ID); n != 1 {
		t.Fatalf("deleted blueprint's versions: %d", n)
	}
	e.bpCreate(t, e.owner, "first")

	// 场景 11–12：群管理员和群主一样；无关用户 404；不在名单里的 Root 可以操作。
	ad := e.bpCreate(t, e.admin, "by-admin")
	e.call(t, e.admin, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprint-options", nil).want(t, "options admin", http.StatusOK)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, bpPath(e.gid), nil},
		{http.MethodGet, bpPath(e.gid, gcIDs(ad.ID)), nil},
		{http.MethodPost, bpPath(e.gid), map[string]any{"name": "plain", "event": "message"}},
		{http.MethodGet, "/api/groups/" + gcIDs(e.gid) + "/blueprint-options", nil},
	} {
		e.call(t, e.plain, c.method, c.path, c.body).want(t, "plain "+c.path, http.StatusNotFound)
	}
	rb := e.bpCreate(t, e.root, "by-root")
	e.bpSave(t, e.root, rb.ID, 1, chainGraph(gl)).want(t, "root save", http.StatusCreated)
	e.call(t, e.root, http.MethodDelete, bpPath(e.gid, gcIDs(rb.ID)), nil).want(t, "root delete", http.StatusNoContent)

	// 别的群的蓝图 ID 查不到。
	other := e.addGroup(t, -100402, models.ChatTypeSupergroup, groupOwnerID)
	e.call(t, e.owner, http.MethodGet, bpPath(other, gcIDs(d.ID)), nil).want(t, "cross group", http.StatusNotFound)
	otherGL := e.mustCreate(t, e.owner, other, "别群的", gcKey1)
	e.bpSave(t, e.owner, d.ID, 5, chainGraph(otherGL)).wantGraphError(t, "other group's llm upstream", "nodes/d1/config/llm_upstream", "llm_upstream_not_found")

	// blueprint-options。
	or := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprint-options", nil)
	or.want(t, "getBlueprintOptions", http.StatusOK)
	var opts struct {
		NodeKinds []struct {
			Kind    string   `json:"kind"`
			Inputs  []string `json:"inputs"`
			Outputs []string `json:"outputs"`
		} `json:"node_kinds"`
		Events []struct {
			Event string `json:"event"`
		} `json:"events"`
		LLMUpstreams struct {
			Group []struct {
				ID     int64 `json:"id"`
				Usable bool  `json:"usable"`
			} `json:"group"`
		} `json:"llm_upstreams"`
		Limits map[string]int `json:"limits"`
	}
	mustJSON(t, or.body, &opts)
	if len(opts.NodeKinds) != 4 || len(opts.Events) != 2 || len(opts.LLMUpstreams.Group) != 1 || opts.LLMUpstreams.Group[0].ID != gl ||
		opts.Limits["nodes"] != 50 || opts.Limits["options"] != 255 || strings.Contains(string(or.body), "host") {
		t.Fatalf("options: %s", or.body)
	}

	// 场景 13：删除被当前版本使用的群自带LLM上游返回 409 in_use；只在旧版本里用过的不算。
	dr := e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(gl)), nil)
	dr.wantReason(t, "in use", http.StatusConflict, "in_use")
	var de gcErrJSON
	mustJSON(t, dr.body, &de)
	wantLoc := "blueprints/" + gcIDs(d.ID) + "/nodes/d1"
	if len(de.Errors) != 1 || de.Errors[0].Location != wantLoc || de.Errors[0].Message != "ad-check-2 / 金钱" {
		t.Fatalf("in_use errors: %s", dr.body)
	}
	plain := map[string]any{"schema": 1, "nodes": []any{sourceNode("src"), recordNode("r1")}, "edges": []any{edge("e1", "src", "r1")}}
	e.bpSave(t, e.owner, d.ID, 5, plain).want(t, "drop decision", http.StatusCreated)
	e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(gl)), nil).want(t, "delete unused", http.StatusNoContent)
}

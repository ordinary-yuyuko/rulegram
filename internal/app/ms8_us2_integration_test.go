//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func m8us2Raw(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func m8us2Fill(g map[string]any, up map[string]any, model map[string]any, admin int64) {
	for _, n := range g["nodes"].([]any) {
		m := n.(map[string]any)
		cfg := m["config"].(map[string]any)
		switch m["kind"] {
		case "decision":
			cfg["llm_upstream"], cfg["model"] = up, model
		case "dm_admins":
			cfg["selected"] = []int64{admin}
		}
	}
}

func m8us2Problems(p m8aProblems) []string {
	var out []string
	for _, e := range p.Errors {
		out = append(out, e.Location+"/"+e.Code)
	}
	sort.Strings(out)
	return out
}

func m8us2Shape(g map[string]any) (nodes []string, edges []string) {
	for _, n := range g["nodes"].([]any) {
		m := n.(map[string]any)
		nodes = append(nodes, m["id"].(string)+":"+m["kind"].(string)+":"+m["ref"].(string)+":"+m["name"].(string))
	}
	for _, e := range g["edges"].([]any) {
		b, _ := json.Marshal(e)
		edges = append(edges, string(b))
	}
	sort.Strings(edges)
	return nodes, edges
}

func m8us2Graph(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var d struct {
		Graph map[string]any `json:"graph"`
	}
	mustJSON(t, body, &d)
	return d.Graph
}

func m8us2V1() map[string]any {
	src := plSource(false, true, false)
	delete(src, "ref")
	rec := plRecord("")
	delete(rec, "ref")
	delete(rec, labelsKey)
	return map[string]any{"schema": 1, "nodes": []any{src, rec}, "edges": []any{edge("e1", "src", "r1")}}
}

func m8us2WithProtocol(g map[string]any, p any) map[string]any {
	for _, n := range g["nodes"].([]any) {
		m := n.(map[string]any)
		if m["kind"] == "decision" {
			m["config"].(map[string]any)["protocol"] = p
		}
	}
	return g
}

func TestMS8US2(t *testing.T) {
	e := m8aStart(t)
	srcFolder := e.folderAt(t, e.gid, "源组")
	origs := []map[string]any{
		m8aFullGraph(m8aGroupUp(e.glA), m8aGroupModel()),
		srcRecord(""),
		m8aFullGraph(m8aGroupUp(e.glA), m8aGroupModel()),
	}
	for i, g := range origs {
		e.mustCreateAt(t, e.gid, map[string]any{"name": []string{"一", "二", "三"}[i], "description": "d", "on_failure": "stop", "graph": g, "folder_id": srcFolder})
	}
	f := m8aDecode(t, e.exportFolder(e.owner, t, e.gid, srcFolder))
	var raw struct {
		Blueprints []map[string]any `json:"blueprints"`
	}
	mustJSON(t, e.exportFolder(e.owner, t, e.gid, srcFolder).body, &raw)
	if len(f.Blueprints) != 3 || len(raw.Blueprints) != 3 {
		t.Fatalf("file %+v", f)
	}

	dst := e.folderAt(t, e.gidB, f.Folder.Name)
	var created []int64
	for i, it := range raw.Blueprints {
		g := it["graph"].(map[string]any)
		p, _ := m8aCheckResult(t, e.checkAt(t, e.gidB, g))
		want := []string(nil)
		if i != 1 {
			want = []string{"nodes/d1/config/llm_upstream/required", "nodes/d1/config/model/required", "nodes/dm/config/selected/required"}
		}
		if got := m8us2Problems(p); !reflect.DeepEqual(got, want) {
			t.Fatalf("check %d: %v", i, got)
		}
		m8us2Fill(g, m8aGroupUp(e.glB), m8aGroupModel(), groupAdminID)
		d := e.mustCreateAt(t, e.gidB, map[string]any{"name": it["name"], "description": it["description"], "on_failure": it["on_failure"], "graph": g, "folder_id": dst})
		created = append(created, d.ID)
	}

	t.Run("SC003 主流程", func(t *testing.T) {
		var folder *fdFolderJSON
		r := e.call(t, e.owner, http.MethodGet, bpPath(e.gidB), nil)
		var l fdLayoutJSON
		mustJSON(t, r.body, &l)
		for i := range l.Folders {
			if l.Folders[i].ID == dst {
				folder = &l.Folders[i]
			}
		}
		if folder == nil || len(folder.Blueprints) != 3 {
			t.Fatalf("folder %+v", folder)
		}
		for i, b := range folder.Blueprints {
			if b.ID != created[i] || b.Enabled || b.Name != f.Blueprints[i].Name || b.OnFailure != "stop" {
				t.Errorf("item %d %+v", i, b)
			}
			_, body := e.getAt(t, e.gidB, b.ID)
			if strings.Contains(string(body), `"protocol"`) {
				t.Errorf("protocol stored: %s", body)
			}
			gn, ge := m8us2Shape(m8us2Graph(t, body))
			on, oe := m8us2Shape(m8us2Raw(t, origs[i]))
			if !reflect.DeepEqual(gn, on) || !reflect.DeepEqual(ge, oe) {
				t.Errorf("graph %d: nodes %v vs %v; edges %v vs %v", i, gn, on, ge, oe)
			}
		}
	})

	t.Run("上限", func(t *testing.T) {
		n := countRows(t, e.AppEnv, &store.Blueprint{}, "group_id = ?", e.gidB)
		e.setBlueprintLimit(t, e.gidB, int(n))
		e.createAt(t, e.owner, e.gidB, map[string]any{"name": "over", "graph": srcRecord(""), "folder_id": dst}).wantReason(t, "limit", http.StatusConflict, "limit_reached")
		if m := countRows(t, e.AppEnv, &store.Blueprint{}, "group_id = ?", e.gidB); m != n {
			t.Fatalf("count %d, want %d", m, n)
		}
		e.setBlueprintLimit(t, e.gidB, 50)
	})

	t.Run("结构版本", func(t *testing.T) {
		v3 := srcRecord("")
		v3["schema"] = 3
		p, _ := m8aCheckResult(t, e.checkAt(t, e.gidB, v3))
		if got := m8us2Problems(p); !reflect.DeepEqual(got, []string{"graph/schema_unsupported"}) {
			t.Errorf("check v3 %v", got)
		}
		e.saveAt(t, e.gidB, created[1], 1, v3).wantGraphError(t, "save v3", "graph", "schema_unsupported")
		p, keys := m8aCheckResult(t, e.checkAt(t, e.gidB, m8us2V1()))
		if p.Graph == nil || p.Graph.Schema != 2 || keys["graph"] == nil {
			t.Errorf("check v1 %+v", p)
		}
		_, keys = m8aCheckResult(t, e.checkAt(t, e.gidB, srcRecord("")))
		if _, ok := keys["graph"]; ok {
			t.Errorf("check v2 has graph key")
		}
		d := e.mustCreateAt(t, e.gidB, map[string]any{"name": "v1", "graph": m8us2V1()})
		if got, _ := e.getAt(t, e.gidB, d.ID); got.Graph.Schema != 2 {
			t.Errorf("stored schema %d", got.Graph.Schema)
		}
	})

	t.Run("导入以后换协议", func(t *testing.T) {
		_, body := e.getAt(t, e.gidB, created[0])
		g := m8us2Graph(t, body)
		m8us2Fill(g, map[string]any{"kind": "platform", "id": e.jev}, map[string]any{"preset_id": e.jevPreset}, groupAdminID)
		e.saveAt(t, e.gidB, created[0], 1, g).want(t, "save with jev", http.StatusCreated)
	})

	t.Run("导入以后是普通蓝图", func(t *testing.T) {
		d, body := e.getAt(t, e.gidB, created[2])
		if strings.Contains(string(body), `"protocol"`) || d.Enabled || d.CurrentVersion != 1 {
			t.Fatalf("detail %s", body)
		}
	})

	t.Run("中途删了蓝图组", func(t *testing.T) {
		mid := e.folderAt(t, e.gidB, "中途")
		before := countRows(t, e.AppEnv, &store.Blueprint{}, "group_id = ?", e.gidB)
		e.call(t, e.owner, http.MethodDelete, fdPath(e.gidB, gcIDs(mid)), nil).want(t, "deleteBlueprintFolder", http.StatusNoContent)
		e.createAt(t, e.owner, e.gidB, map[string]any{"name": "late", "graph": srcRecord(""), "folder_id": mid}).wantReason(t, "gone folder", http.StatusConflict, "folder_not_found")
		if n := countRows(t, e.AppEnv, &store.Blueprint{}, "group_id = ?", e.gidB); n != before {
			t.Fatalf("count %d, want %d", n, before)
		}
	})

	t.Run("不带图新建", func(t *testing.T) {
		d := e.mustCreateAt(t, e.gidB, map[string]any{"name": "plain", "event": "message"})
		if !d.Enabled || len(d.Graph.Nodes) != 1 || d.Graph.Nodes[0].Kind != "event_source" {
			t.Fatalf("detail %+v", d)
		}
	})

	t.Run("权限", func(t *testing.T) {
		if r := e.createAt(t, e.plain, e.gidB, map[string]any{"name": "x", "graph": srcRecord("")}); r.code < 400 || r.code == http.StatusUnprocessableEntity {
			t.Fatalf("plain create %d", r.code)
		}
		if r := e.call(t, e.plain, http.MethodPost, fdPath(e.gidB), map[string]any{"name": "x"}); r.code < 400 || r.code == http.StatusUnprocessableEntity {
			t.Fatalf("plain folder %d", r.code)
		}
	})

	t.Run("a-http 6 带图建在蓝图组最后", func(t *testing.T) {
		d := e.mustCreateAt(t, e.gidB, map[string]any{"name": "last", "graph": srcRecord(""), "folder_id": dst, "on_failure": "stop"})
		if d.Enabled || d.OnFailure != "stop" || d.FolderID != dst {
			t.Fatalf("detail %+v", d)
		}
		var l fdLayoutJSON
		mustJSON(t, e.call(t, e.owner, http.MethodGet, bpPath(e.gidB), nil).body, &l)
		for _, fo := range l.Folders {
			if fo.ID == dst && fo.Blueprints[len(fo.Blueprints)-1].ID != d.ID {
				t.Fatalf("not last: %+v", fo)
			}
		}
	})

	t.Run("a-http 7 结构错误", func(t *testing.T) {
		g := srcRecord("")
		g["edges"] = []any{}
		r := e.createAt(t, e.owner, e.gidB, map[string]any{"name": "broken", "graph": g})
		r.wantReason(t, "broken", http.StatusUnprocessableEntity, "graph_invalid")
		var er gcErrJSON
		mustJSON(t, r.body, &er)
		for _, d := range er.Errors {
			if !strings.HasPrefix(d.Location, "nodes/") && !strings.HasPrefix(d.Location, "edges/") && d.Location != "graph" {
				t.Errorf("location %q", d.Location)
			}
		}
		if len(er.Errors) == 0 {
			t.Fatal("no errors")
		}
	})

	t.Run("a-http 8 别的群的蓝图组", func(t *testing.T) {
		e.createAt(t, e.owner, e.gidB, map[string]any{"name": "x8", "graph": srcRecord(""), "folder_id": srcFolder}).wantReason(t, "foreign folder", http.StatusConflict, "folder_not_found")
	})

	t.Run("a-http 9 不带图也不带 event", func(t *testing.T) {
		e.createAt(t, e.owner, e.gidB, map[string]any{"name": "x9"}).wantField(t, "no event", "body.event", "required")
	})

	t.Run("a-http 12 13 14 protocol", func(t *testing.T) {
		g := m8us2WithProtocol(m8aFullGraph(m8aGroupUp(e.glB), m8aGroupModel()), "whatever")
		m8us2Fill(g, m8aGroupUp(e.glB), m8aGroupModel(), groupAdminID)
		p, _ := m8aCheckResult(t, e.checkAt(t, e.gidB, g))
		if len(p.Errors) != 0 {
			t.Errorf("check %v", m8us2Problems(p))
		}
		d := e.mustCreateAt(t, e.gidB, map[string]any{"name": "proto", "graph": g})
		e.saveAt(t, e.gidB, d.ID, 1, g).want(t, "save whatever", http.StatusCreated)
		if _, body := e.getAt(t, e.gidB, d.ID); strings.Contains(string(body), `"protocol"`) {
			t.Errorf("protocol kept: %s", body)
		}
		bad := m8us2WithProtocol(m8aFullGraph(m8aGroupUp(e.glB), m8aGroupModel()), 5)
		e.checkAt(t, e.gidB, bad).want(t, "check protocol 5", http.StatusUnprocessableEntity)
		e.saveAt(t, e.gidB, d.ID, 2, bad).want(t, "save protocol 5", http.StatusUnprocessableEntity)
		e.createAt(t, e.owner, e.gidB, map[string]any{"name": "p5", "graph": bad}).want(t, "create protocol 5", http.StatusUnprocessableEntity)
	})
}

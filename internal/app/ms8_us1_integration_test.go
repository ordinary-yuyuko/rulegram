//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestMS8US1(t *testing.T) {
	e := m8aStart(t)
	id, ver := e.only(t, m8aFullGraph(m8aGroupUp(e.glA), m8aGroupModel()))

	t.Run("AS1 下载单张清掉本群的东西", func(t *testing.T) {
		r := e.exportBP(e.owner, t, e.gid, id)
		f := m8aDecode(t, r)
		if f.Format != "rulegram.blueprints" || f.Version != 1 || f.Folder != nil || len(f.Blueprints) != 1 {
			t.Fatalf("file %+v", f)
		}
		g := f.Blueprints[0].Graph
		d := g.node(t, "d1")
		if d.Config["llm_upstream"] != nil || d.Config["model"] != nil || string(d.Config["protocol"]) != `"openai-compatible"` {
			t.Errorf("decision %v", d.Config)
		}
		if d.Description != "问一下钱" {
			t.Errorf("description %q", d.Description)
		}
		dm := g.node(t, "dm")
		if string(dm.Config["to"]) != `"selected"` || string(dm.Config["selected"]) != `[]` {
			t.Errorf("dm %v", dm.Config)
		}
		var ms []map[string]any
		if err := json.Unmarshal(g.node(t, "sm").Config["mentions"], &ms); err != nil || len(ms) != 1 || ms[0]["username"] != "spamwatch" || ms[0]["id"] != nil {
			t.Errorf("mentions %v %v", ms, err)
		}
		text := string(r.body)
		for _, s := range []string{`"llm_upstream"`, `"kind":"group"`, m8aModel, strconv.FormatInt(m8aAdmin1, 10), strconv.FormatInt(m8aAdmin2, 10), strconv.FormatInt(m8aMention, 10)} {
			if strings.Contains(text, s) {
				t.Errorf("file contains %s: %s", s, text)
			}
		}
	})

	t.Run("AS2 下载当前版本", func(t *testing.T) {
		g := m8aFullGraph(m8aGroupUp(e.glA), m8aGroupModel())
		g["nodes"].([]any)[1].(map[string]any)["name"] = "第三版的判断"
		e.save(t, id, ver, g)
		f := m8aDecode(t, e.exportBP(e.owner, t, e.gid, id))
		if n := f.Blueprints[0].Graph.node(t, "d1").Name; n != "第三版的判断" {
			t.Fatalf("name %q", n)
		}
	})

	fid := e.folderAt(t, e.gid, "导出组")
	names := []string{"甲", "乙", "丙"}
	for i, n := range names {
		g := srcRecord("")
		g["nodes"].([]any)[0].(map[string]any)["description"] = "源" + n
		e.mustCreateAt(t, e.gid, map[string]any{"name": n, "description": "简介" + n, "on_failure": []string{"stop", "continue", "stop"}[i], "graph": g, "folder_id": fid})
	}

	t.Run("AS3 下载蓝图组", func(t *testing.T) {
		f := m8aDecode(t, e.exportFolder(e.owner, t, e.gid, fid))
		if f.Folder == nil || f.Folder.Name != "导出组" || len(f.Blueprints) != 3 {
			t.Fatalf("file %+v", f)
		}
		for i, it := range f.Blueprints {
			want := []string{"stop", "continue", "stop"}[i]
			src := it.Graph.node(t, "src")
			if it.Name != names[i] || it.Description != "简介"+names[i] || it.OnFailure != want || it.Graph.Schema != 2 || src.Description != "源"+names[i] || src.Position["x"] != 0 {
				t.Errorf("item %d %+v", i, it)
			}
		}
	})

	t.Run("AS4 文件只有约定的键", func(t *testing.T) {
		for _, r := range []gcResp{e.exportBP(e.owner, t, e.gid, id), e.exportFolder(e.owner, t, e.gid, fid)} {
			var top map[string]json.RawMessage
			mustJSON(t, r.body, &top)
			var items []map[string]json.RawMessage
			mustJSON(t, top["blueprints"], &items)
			keys := func(m map[string]json.RawMessage) string {
				var ks []string
				for k := range m {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				return strings.Join(ks, ",")
			}
			if k := keys(top); k != "blueprints,format,version" && k != "blueprints,folder,format,version" {
				t.Errorf("top keys %s", k)
			}
			for _, it := range items {
				if k := keys(it); k != "description,graph,name,on_failure" {
					t.Errorf("item keys %s", k)
				}
			}
		}
	})

	t.Run("AS5 默认蓝图组能下载", func(t *testing.T) {
		var def int64
		for _, f := range e.layout(t).Folders {
			if f.IsDefault {
				def = f.ID
			}
		}
		f := m8aDecode(t, e.exportFolder(e.owner, t, e.gid, def))
		if len(f.Blueprints) == 0 {
			t.Fatalf("default folder file %+v", f)
		}
	})

	t.Run("AS6 LLM上游被删", func(t *testing.T) {
		gone := e.mustCreate(t, e.owner, e.gid, "OpenAI gone", gcKey2)
		d := e.mustCreateAt(t, e.gid, map[string]any{"name": "gone", "graph": m8aFullGraph(m8aGroupUp(gone), m8aGroupModel())})
		if r := e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(gone)), nil); r.code != http.StatusNoContent {
			if err := e.DB.Where("id = ?", gone).Delete(&store.GroupLLMUpstream{}).Error; err != nil {
				t.Fatal(err)
			}
		}
		f := m8aDecode(t, e.exportBP(e.owner, t, e.gid, d.ID))
		if c := f.Blueprints[0].Graph.node(t, "d1").Config; c["protocol"] != nil || c["llm_upstream"] != nil {
			t.Fatalf("decision %v", c)
		}
	})

	t.Run("AS7 权限", func(t *testing.T) {
		f := m8aDecode(t, e.exportBP(e.admin, t, e.gid, id))
		if f.Format != "rulegram.blueprints" || f.Version != 1 {
			t.Fatalf("admin %+v", f)
		}
		m8aDecode(t, e.exportFolder(e.admin, t, e.gid, fid))
		list := e.call(t, e.plain, http.MethodGet, bpPath(e.gid), nil)
		if list.code < 400 {
			t.Fatalf("plain list %d", list.code)
		}
		e.exportBP(e.plain, t, e.gid, id).want(t, "plain export", list.code)
		e.exportFolder(e.plain, t, e.gid, fid).want(t, "plain export folder", list.code)
		anon := e.NewBrowser()
		e.exportBP(anon, t, e.gid, id).want(t, "anon", http.StatusUnauthorized)
		e.exportFolder(anon, t, e.gid, fid).want(t, "anon folder", http.StatusUnauthorized)
		other := e.mustCreateAt(t, e.gidB, map[string]any{"name": "b", "event": "message"})
		e.exportBP(e.owner, t, e.gid, other.ID).want(t, "other group", http.StatusNotFound)
		empty := e.folderAt(t, e.gid, "空的")
		e.exportFolder(e.owner, t, e.gid, empty).wantReason(t, "empty folder", http.StatusConflict, "folder_empty")
	})
}

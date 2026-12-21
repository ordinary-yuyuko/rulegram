//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestMS8US4(t *testing.T) {
	e := m8aStart(t)
	withDesc := func(desc string) map[string]any {
		g := srcRecord("")
		g["nodes"].([]any)[1].(map[string]any)["description"] = desc
		return g
	}

	t.Run("AS1 写简介", func(t *testing.T) {
		d := e.mustCreateAt(t, e.gid, map[string]any{"name": "简介", "event": "message"})
		desc := strings.Repeat("简", 50)
		e.saveAt(t, e.gid, d.ID, 1, withDesc(desc)).want(t, "save", http.StatusCreated)
		got, body := e.getAt(t, e.gid, d.ID)
		if got.CurrentVersion != 2 || !strings.Contains(string(body), desc) {
			t.Fatalf("detail %s", body)
		}
		f := m8aDecode(t, e.exportBP(e.owner, t, e.gid, d.ID))
		if n := f.Blueprints[0].Graph.node(t, "r1"); n.Description != desc {
			t.Fatalf("exported %q", n.Description)
		}
	})

	t.Run("AS2 简介不合规", func(t *testing.T) {
		d := e.mustCreateAt(t, e.gid, map[string]any{"name": "坏简介", "event": "message"})
		e.saveAt(t, e.gid, d.ID, 1, withDesc(strings.Repeat("长", 121))).wantGraphError(t, "too long", "nodes/r1/description", "too_long")
		e.saveAt(t, e.gid, d.ID, 1, withDesc("a\nb")).wantGraphError(t, "newline", "nodes/r1/description", "invalid_chars")
	})

	t.Run("AS3 以前的版本照常", func(t *testing.T) {
		id, ver := e.only(t, srcRecord(""))
		v := store.BlueprintVersion{}
		if err := e.DB.Where("blueprint_id = ? AND version = ?", id, ver).Take(&v).Error; err != nil {
			t.Fatal(err)
		}
		if strings.Contains(v.Graph, `"description"`) {
			t.Fatalf("stored %s", v.Graph)
		}
		before, all := e.byBlueprint(t, id), e.recordCount(t)
		e.push(models.Message{Text: "老版本"})
		e.WaitRecords(t, e.gid, all+1, plWait)
		e.WaitIdle(t)
		if e.byBlueprint(t, id) != before+1 {
			t.Fatalf("records %d -> %d", before, e.byBlueprint(t, id))
		}
		_, body := e.getAt(t, e.gid, id)
		var d struct {
			Graph json.RawMessage `json:"graph"`
		}
		mustJSON(t, body, &d)
		e.saveAt(t, e.gid, id, ver, d.Graph).want(t, "resave", http.StatusCreated)
		v2 := store.BlueprintVersion{}
		if err := e.DB.Where("blueprint_id = ? AND version = ?", id, ver+1).Take(&v2).Error; err != nil {
			t.Fatal(err)
		}
		if strings.Contains(v2.Graph, `"description"`) {
			t.Fatalf("resaved %s", v2.Graph)
		}
	})

	t.Run("AS4 编辑器选项", func(t *testing.T) {
		r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprint-options", nil)
		r.want(t, "getBlueprintOptions", http.StatusOK)
		var o struct {
			Limits map[string]int `json:"limits"`
		}
		mustJSON(t, r.body, &o)
		if o.Limits["node_description"] != 120 {
			t.Fatalf("limits %v", o.Limits)
		}
	})
}

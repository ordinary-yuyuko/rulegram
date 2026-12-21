//go:build integration

package app_test

import (
	"net/http"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestMS8US3(t *testing.T) {
	e := m8aStart(t)
	fid := e.folderAt(t, e.gid, "要删的")
	var ids []int64
	for _, name := range []string{"删甲", "删乙"} {
		d := e.mustCreateAt(t, e.gid, map[string]any{"name": name, "graph": srcRecord(""), "folder_id": fid})
		e.setEnabled(t, d.ID, true)
		ids = append(ids, d.ID)
	}
	e.push(models.Message{Text: "第一条"})
	e.push(models.Message{Text: "第二条"})
	e.WaitRecords(t, e.gid, 4, plWait)
	e.WaitIdle(t)

	t.Run("AS1 删有蓝图的蓝图组", func(t *testing.T) {
		e.call(t, e.owner, http.MethodDelete, fdPath(e.gid, gcIDs(fid)), nil).want(t, "deleteBlueprintFolder", http.StatusNoContent)
		for _, f := range e.layout(t).Folders {
			if f.ID == fid {
				t.Fatal("folder still listed")
			}
			for _, b := range f.Blueprints {
				if b.ID == ids[0] || b.ID == ids[1] {
					t.Fatalf("blueprint %d still listed", b.ID)
				}
			}
		}
		per := map[int64]int{}
		for _, r := range e.list(t, e.owner, nil).Items {
			per[r.BlueprintID]++
		}
		if per[ids[0]] != 2 || per[ids[1]] != 2 {
			t.Fatalf("records %v", per)
		}
		e.mustCreateAt(t, e.gid, map[string]any{"name": "删甲", "event": "message"})
	})

	t.Run("AS2 默认蓝图组删不掉", func(t *testing.T) {
		for _, f := range e.layout(t).Folders {
			if f.IsDefault {
				e.call(t, e.owner, http.MethodDelete, fdPath(e.gid, gcIDs(f.ID)), nil).wantReason(t, "default", http.StatusConflict, "folder_is_default")
			}
		}
	})
}

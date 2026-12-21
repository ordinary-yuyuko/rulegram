//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	m8aChatA   = int64(-1008001)
	m8aChatB   = int64(-1008002)
	m8aAdmin1  = int64(9100001)
	m8aAdmin2  = int64(9100002)
	m8aMention = int64(9100003)
	m8aModel   = "m-b"
)

type m8aEnv struct {
	*plEnv
	gidB     int64
	glA, glB int64
}

type m8aFileItem struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	OnFailure   string    `json:"on_failure"`
	Graph       m8aGraphJ `json:"graph"`
}

type m8aGraphJ struct {
	Schema int              `json:"schema"`
	Nodes  []m8aNodeJ       `json:"nodes"`
	Edges  []map[string]any `json:"edges"`
}

type m8aNodeJ struct {
	ID          string                     `json:"id"`
	Kind        string                     `json:"kind"`
	Ref         string                     `json:"ref"`
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Position    map[string]float64         `json:"position"`
	Config      map[string]json.RawMessage `json:"config"`
}

type m8aFile struct {
	Format     string                 `json:"format"`
	Version    int                    `json:"version"`
	Folder     *struct{ Name string } `json:"folder"`
	Blueprints []m8aFileItem          `json:"blueprints"`
}

func m8aStart(t *testing.T) *m8aEnv {
	t.Helper()
	e := &m8aEnv{plEnv: plStart(t, m8aChatA, models.ChatTypeSupergroup, nil)}
	e.gidB = e.addGroup(t, m8aChatB, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
	e.glA = e.mustCreate(t, e.owner, e.gid, "OpenAI A", gcKey1)
	e.glB = e.mustCreate(t, e.owner, e.gidB, "OpenAI B", gcKey2)
	return e
}

func m8aDecision(id string, up map[string]any, model map[string]any) map[string]any {
	cfg := map[string]any{
		"blocks":    []string{"message", "sender"},
		"questions": []any{map[string]any{"name": "money", "type": "yes_no", "instructions": "是否包含金钱相关内容", "options": []any{}}},
	}
	if up != nil {
		cfg["llm_upstream"] = up
	}
	if model != nil {
		cfg["model"] = model
	}
	return map[string]any{"id": id, "kind": "decision", "ref": id, "name": "判断" + id, "description": "问一下钱", "position": map[string]any{"x": 240, "y": 40}, "config": cfg}
}

func m8aGroupUp(id int64) map[string]any {
	return map[string]any{"kind": "group", "id": id}
}

func m8aGroupModel() map[string]any {
	return map[string]any{"model_id": m8aModel, "extra_params": ""}
}

func m8aFullGraph(up map[string]any, model map[string]any) map[string]any {
	src := plSource(false, true, false)
	src["position"] = map[string]any{"x": 10, "y": 20}
	cond := map[string]any{"id": "c1", "kind": "condition", "ref": "c1", "name": "条件", "position": map[string]any{"x": 360, "y": 0}, "config": map[string]any{"expr": "d1.money.answer == \"yes\""}}
	dm := map[string]any{"id": "dm", "kind": "dm_admins", "ref": "a1", "name": "私聊", "position": map[string]any{"x": 480, "y": 0},
		"config": map[string]any{"to": "selected", "selected": []int64{m8aAdmin1, m8aAdmin2}, "text": "看看"}}
	send := map[string]any{"id": "sm", "kind": "send_message", "ref": "a2", "name": "提醒", "position": map[string]any{"x": 600, "y": 0},
		"config": map[string]any{"text": "注意", "mention_admins": false, "mentions": []any{map[string]any{"id": m8aMention}, map[string]any{"username": "spamwatch"}}, "delete_after": 0}}
	rec := plRecord("")
	ns := []any{src, m8aDecision("d1", up, model), cond, dm, send, rec}
	es := []any{
		edge("e1", "src", "d1"), edge("e2", "d1", "c1"),
		map[string]any{"id": "e3", "from": map[string]any{"node": "c1", "port": "yes"}, "to": map[string]any{"node": "dm", "port": "in"}},
		edge("e4", "dm", "sm"), edge("e5", "sm", "r1"),
		map[string]any{"id": "e6", "from": map[string]any{"node": "d1", "port": "result"}, "to": map[string]any{"node": "c1", "port": "d1"}},
	}
	return graph2(ns, es)
}

func (e *m8aEnv) createAt(t *testing.T, c *http.Client, gid int64, body map[string]any) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPost, bpPath(gid), body)
}

func (e *m8aEnv) mustCreateAt(t *testing.T, gid int64, body map[string]any) bpDetailJSON {
	t.Helper()
	r := e.createAt(t, e.owner, gid, body)
	r.want(t, "createBlueprint", http.StatusCreated)
	var d bpDetailJSON
	mustJSON(t, r.body, &d)
	return d
}

func (e *m8aEnv) saveAt(t *testing.T, gid, id int64, base int, g any) gcResp {
	t.Helper()
	return e.call(t, e.owner, http.MethodPost, bpPath(gid, gcIDs(id), "versions"), map[string]any{"base_version": base, "graph": g})
}

func (e *m8aEnv) folderAt(t *testing.T, gid int64, name string) int64 {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPost, fdPath(gid), map[string]any{"name": name})
	r.want(t, "createBlueprintFolder", http.StatusCreated)
	return gcID(t, r.body)
}

func (e *m8aEnv) checkAt(t *testing.T, gid int64, g any) gcResp {
	t.Helper()
	return e.call(t, e.owner, http.MethodPost, "/api/groups/"+gcIDs(gid)+"/blueprint-check", map[string]any{"graph": g})
}

func (e *m8aEnv) getAt(t *testing.T, gid, id int64) (bpDetailJSON, []byte) {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(gid, gcIDs(id)), nil)
	r.want(t, "getBlueprint", http.StatusOK)
	var d bpDetailJSON
	mustJSON(t, r.body, &d)
	return d, r.body
}

func (e *m8aEnv) exportBP(c *http.Client, t *testing.T, gid, id int64) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodGet, bpPath(gid, gcIDs(id), "file"), nil)
}

func (e *m8aEnv) exportFolder(c *http.Client, t *testing.T, gid, id int64) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodGet, fdPath(gid, gcIDs(id), "file"), nil)
}

func m8aDecode(t *testing.T, r gcResp) m8aFile {
	t.Helper()
	r.want(t, "export", http.StatusOK)
	var f m8aFile
	mustJSON(t, r.body, &f)
	return f
}

func (g m8aGraphJ) node(t *testing.T, id string) m8aNodeJ {
	t.Helper()
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("no node %s in %+v", id, g)
	return m8aNodeJ{}
}

type m8aProblems struct {
	Errors []struct {
		Location string `json:"location"`
		Code     string `json:"code"`
	} `json:"errors"`
	Graph *m8aGraphJ `json:"graph"`
}

func m8aCheckResult(t *testing.T, r gcResp) (m8aProblems, map[string]json.RawMessage) {
	t.Helper()
	r.want(t, "checkBlueprintGraph", http.StatusOK)
	var p m8aProblems
	mustJSON(t, r.body, &p)
	var keys map[string]json.RawMessage
	mustJSON(t, r.body, &keys)
	return p, keys
}

func (e *m8aEnv) setBlueprintLimit(t *testing.T, gid int64, n int) {
	t.Helper()
	if err := e.DB.Model(&store.Group{}).Where("id = ?", gid).Update("blueprint_limit", n).Error; err != nil {
		t.Fatal(err)
	}
}

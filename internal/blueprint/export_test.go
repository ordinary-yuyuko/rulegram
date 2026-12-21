package blueprint_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/grants"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type countingUpstreams struct {
	byID  map[int64]llmupstreams.NodeCheck
	calls map[llmupstreams.LLMUpstreamRef]int
	err   error
}

func (c *countingUpstreams) Check(_ context.Context, _ int64, ref llmupstreams.LLMUpstreamRef, _ llmupstreams.ModelChoice) (llmupstreams.NodeCheck, error) {
	c.calls[ref]++
	if c.err != nil {
		return llmupstreams.NodeCheck{}, c.err
	}
	return c.byID[ref.ID], nil
}

func (c *countingUpstreams) ListForGroup(context.Context, int64) (llmupstreams.GroupLLMUpstreamsView, error) {
	return llmupstreams.GroupLLMUpstreamsView{}, nil
}

type exportEnv struct {
	svc  *blueprint.Service
	db   *gorm.DB
	gid  int64
	ups  *countingUpstreams
	def  *store.BlueprintFolder
	next int
}

func newExportEnv(t *testing.T) *exportEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	g := store.Group{ChatID: -1001, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	ups := &countingUpstreams{byID: map[int64]llmupstreams.NodeCheck{
		4: {Found: true, PresetFound: true, Protocol: "openai-compatible"},
	}, calls: map[llmupstreams.LLMUpstreamRef]int{}}
	e := &exportEnv{svc: blueprint.New(blueprint.Options{DB: db, LLMUpstreams: ups}), db: db, gid: g.ID, ups: ups}
	yes := true
	e.def = &store.BlueprintFolder{GroupID: g.ID, Name: store.DefaultFolderName, Position: 0, Enabled: true, IsDefault: &yes, CreatedBy: 1}
	if err := db.Create(e.def).Error; err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *exportEnv) group(t *testing.T, chatID int64) int64 {
	t.Helper()
	g := store.Group{ChatID: chatID, Title: "other", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := e.db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func (e *exportEnv) folder(t *testing.T, groupID int64, name string, pos int) *store.BlueprintFolder {
	t.Helper()
	return seedFolder(t, e.db, groupID, name, pos, true)
}

func (e *exportEnv) blueprint(t *testing.T, groupID, folderID int64, name, desc, onFailure string, pos int, graph string) int64 {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	b := &store.Blueprint{GroupID: groupID, FolderID: folderID, Position: pos, Name: name, Description: desc, Event: "message", Enabled: true,
		OnFailure: onFailure, CurrentVersion: 1, SourceConfig: "{}", CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	if err := store.InsertBlueprint(ctx, e.db, b); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertVersion(ctx, e.db, &store.BlueprintVersion{BlueprintID: b.ID, GroupID: groupID, Version: 1, Graph: graph, SavedBy: 1, SavedAt: now}); err != nil {
		t.Fatal(err)
	}
	return b.ID
}

func graphText(t *testing.T, g blueprint.Graph) string {
	t.Helper()
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func dmNode(id string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: "dm_admins", Ref: id, Name: "私聊" + id, Config: raw(map[string]any{"to": "selected", "selected": []int64{5001, 5002}, "text": "看看"})}
}

func exportGraph() blueprint.Graph {
	d1, d2 := decision("d1", 4, "message"), decision("d2", 4, "message")
	d1.Description = "  先问一下  "
	return blueprint.Graph{Schema: 2,
		Nodes: []blueprint.GraphNode{src("message"), d1, d2, dmNode("m1"), sink()},
		Edges: []blueprint.Edge{
			link("e1", "src", "d1"), link("e2", "d1", "d2"), link("e3", "d2", "m1"), link("e4", "m1", "r1"),
			{ID: "e5", From: blueprint.PortRef{Node: "src", Port: "message"}, To: blueprint.PortRef{Node: "d1", Port: "event"}},
			{ID: "e6", From: blueprint.PortRef{Node: "src", Port: "message"}, To: blueprint.PortRef{Node: "d2", Port: "event"}},
		}}
}

func cfgMap(t *testing.T, n blueprint.GraphNode) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(n.Config, &m); err != nil {
		t.Fatalf("%s config %s: %v", n.ID, n.Config, err)
	}
	return m
}

func findNode(t *testing.T, g blueprint.Graph, id string) blueprint.GraphNode {
	t.Helper()
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("no node %s", id)
	return blueprint.GraphNode{}
}

func rowCounts(t *testing.T, db *gorm.DB) [3]int64 {
	t.Helper()
	var c [3]int64
	for i, m := range []any{&store.BlueprintFolder{}, &store.Blueprint{}, &store.BlueprintVersion{}} {
		if err := db.Model(m).Count(&c[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestExportBlueprint(t *testing.T) {
	ctx := context.Background()
	e := newExportEnv(t)
	orig := exportGraph()
	id := e.blueprint(t, e.gid, e.def.ID, "bp", "简介", "stop", 0, graphText(t, orig))
	before := rowCounts(t, e.db)

	f, err := e.svc.Export(ctx, e.gid, id)
	if err != nil {
		t.Fatal(err)
	}
	if rowCounts(t, e.db) != before {
		t.Fatalf("export wrote rows")
	}
	if f.Format != "rulegram.blueprints" || f.Version != 1 || f.Folder != nil || len(f.Blueprints) != 1 {
		t.Fatalf("file = %+v", f)
	}
	it := f.Blueprints[0]
	if it.Name != "bp" || it.Description != "简介" || it.OnFailure != "stop" {
		t.Fatalf("item = %+v", it)
	}
	if e.ups.calls[llmupstreams.LLMUpstreamRef{Kind: "group", ID: 4}] != 1 {
		t.Errorf("checker calls = %v", e.ups.calls)
	}
	for _, id := range []string{"d1", "d2"} {
		m := cfgMap(t, findNode(t, it.Graph, id))
		if string(m["protocol"]) != `"openai-compatible"` || m["llm_upstream"] != nil || m["model"] != nil {
			t.Errorf("%s config = %v", id, m)
		}
	}
	if d := findNode(t, it.Graph, "d1").Description; d != "  先问一下  " {
		t.Errorf("node description = %q", d)
	}
	if m := cfgMap(t, findNode(t, it.Graph, "m1")); string(m["selected"]) != `[]` || string(m["to"]) != `"selected"` {
		t.Errorf("dm config = %v", m)
	}
	if !reflect.DeepEqual(it.Graph.Edges, orig.Edges) {
		t.Errorf("edges = %+v", it.Graph.Edges)
	}
	for i, n := range it.Graph.Nodes {
		o := orig.Nodes[i]
		if n.ID != o.ID || n.Kind != o.Kind || n.Ref != o.Ref || n.Name != o.Name || n.Position != o.Position {
			t.Errorf("node %d = %+v", i, n)
		}
	}

	v, err := blueprint.ValidateGraph(ctx, it.Graph, e.gid, nil, grants.Set{})
	if err != nil {
		t.Fatal(err)
	}
	want := []blueprint.FieldError{
		{Field: "nodes/d1/config/llm_upstream", Code: "required"},
		{Field: "nodes/d1/config/model", Code: "required"},
		{Field: "nodes/d2/config/llm_upstream", Code: "required"},
		{Field: "nodes/d2/config/model", Code: "required"},
		{Field: "nodes/m1/config/selected", Code: "required"},
	}
	if !reflect.DeepEqual(v.Errors, want) {
		t.Errorf("validate cleared = %+v", v.Errors)
	}

	other := e.group(t, -1002)
	cv, err := e.svc.CheckGraph(ctx, other, it.Graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, fe := range cv.Errors {
		if fe.Code != "required" {
			t.Errorf("check in other group: %+v", cv.Errors)
		}
	}
	if !reflect.DeepEqual(cv.Errors, want) {
		t.Errorf("check in other group = %+v", cv.Errors)
	}
}

func TestExportDeletedUpstream(t *testing.T) {
	ctx := context.Background()
	e := newExportEnv(t)
	id := e.blueprint(t, e.gid, e.def.ID, "bp", "", "continue", 0, graphText(t, exportGraph()))
	delete(e.ups.byID, 4)
	f, err := e.svc.Export(ctx, e.gid, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"d1", "d2"} {
		m := cfgMap(t, findNode(t, f.Blueprints[0].Graph, id))
		if m["protocol"] != nil || m["llm_upstream"] != nil {
			t.Errorf("%s config = %v", id, m)
		}
	}
}

func TestExportCheckerError(t *testing.T) {
	e := newExportEnv(t)
	id := e.blueprint(t, e.gid, e.def.ID, "bp", "", "continue", 0, graphText(t, exportGraph()))
	boom := errors.New("db down")
	e.ups.err = boom
	if _, err := e.svc.Export(context.Background(), e.gid, id); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestExportFolder(t *testing.T) {
	ctx := context.Background()
	e := newExportEnv(t)
	fo := e.folder(t, e.gid, "反垃圾", 1)
	e.blueprint(t, e.gid, fo.ID, "c", "第三", "continue", 2, graphText(t, simple("message")))
	e.blueprint(t, e.gid, fo.ID, "a", "第一", "stop", 0, graphText(t, exportGraph()))
	e.blueprint(t, e.gid, fo.ID, "b", "第二", "continue", 1, graphText(t, simple("message")))
	before := rowCounts(t, e.db)

	f, err := e.svc.ExportFolder(ctx, e.gid, fo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rowCounts(t, e.db) != before {
		t.Fatalf("export wrote rows")
	}
	if f.Format != "rulegram.blueprints" || f.Version != 1 || f.Folder == nil || f.Folder.Name != "反垃圾" {
		t.Fatalf("file = %+v", f)
	}
	var got [][3]string
	for _, it := range f.Blueprints {
		got = append(got, [3]string{it.Name, it.Description, it.OnFailure})
		if it.Graph.Schema != 2 || len(it.Graph.Nodes) == 0 {
			t.Errorf("%s graph = %+v", it.Name, it.Graph)
		}
	}
	if want := [][3]string{{"a", "第一", "stop"}, {"b", "第二", "continue"}, {"c", "第三", "continue"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("items = %v", got)
	}
	if m := cfgMap(t, findNode(t, f.Blueprints[0].Graph, "d1")); string(m["protocol"]) != `"openai-compatible"` || m["llm_upstream"] != nil {
		t.Errorf("d1 config = %v", m)
	}

	e.blueprint(t, e.gid, e.def.ID, "x", "", "continue", 0, graphText(t, simple("message")))
	df, err := e.svc.ExportFolder(ctx, e.gid, e.def.ID)
	if err != nil || df.Folder == nil || df.Folder.Name != store.DefaultFolderName || len(df.Blueprints) != 1 {
		t.Fatalf("default folder: %+v %v", df, err)
	}
}

func TestExportSchema1(t *testing.T) {
	e := newExportEnv(t)
	v1 := `{"schema":1,"nodes":[{"id":"a","kind":"event_source","name":"消息源","position":{"x":0,"y":0},"config":{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true}},{"id":"c","kind":"record_sink","name":"记录","position":{"x":1,"y":0},"config":{"image_storage":"metadata"}}],"edges":[{"id":"e1","from":{"node":"a","port":"out"},"to":{"node":"c","port":"in"}}]}`
	id := e.blueprint(t, e.gid, e.def.ID, "old", "", "continue", 0, v1)
	f, err := e.svc.Export(context.Background(), e.gid, id)
	if err != nil {
		t.Fatal(err)
	}
	if g := f.Blueprints[0].Graph; g.Schema != 2 || g.Nodes[0].Ref != "src" {
		t.Fatalf("graph = %+v", g)
	}
}

func TestExportErrors(t *testing.T) {
	ctx := context.Background()
	e := newExportEnv(t)
	empty := e.folder(t, e.gid, "空", 1)
	if _, err := e.svc.ExportFolder(ctx, e.gid, empty.ID); reason(err) != "folder_empty" {
		t.Fatalf("empty folder: %v", err)
	}
	other := e.group(t, -1002)
	ofo := e.folder(t, other, "别人", 0)
	oid := e.blueprint(t, other, ofo.ID, "o", "", "continue", 0, graphText(t, simple("message")))
	if _, err := e.svc.Export(ctx, e.gid, oid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group blueprint: %v", err)
	}
	if _, err := e.svc.ExportFolder(ctx, e.gid, ofo.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group folder: %v", err)
	}
	if _, err := e.svc.Export(ctx, e.gid, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing blueprint: %v", err)
	}
}

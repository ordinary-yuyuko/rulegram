package blueprint_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func newService(t *testing.T) (*blueprint.Service, *gorm.DB, int64) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	g := store.Group{ChatID: -1001, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return blueprint.New(blueprint.Options{DB: db}), db, g.ID
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func src(event string) blueprint.GraphNode {
	cfg := map[string]any{"event": "message", "edits": true,
		"exclude":        map[string]any{"admins": false, "bots": true, "channel_forwards": true},
		"sender_profile": false}
	if event == "member_join" {
		cfg = map[string]any{"event": "member_join", "exclude": map[string]any{"bots": true, "added_by_admins": false}, "sender_profile": true}
	}
	return blueprint.GraphNode{ID: "src", Kind: "event_source", Ref: "src", Name: "消息源", Config: raw(cfg)}
}

func sink() blueprint.GraphNode {
	return blueprint.GraphNode{ID: "r1", Kind: "record_sink", Ref: "r1", Name: "记录", Config: raw(map[string]any{"image_storage": "metadata"})}
}

func decision(id string, glID int64, event string) blueprint.GraphNode {
	blocks := []string{"message"}
	if event == "member_join" {
		blocks = []string{"member"}
	}
	return blueprint.GraphNode{ID: id, Kind: "decision", Ref: id, Name: "判断" + id, Config: raw(map[string]any{
		"llm_upstream": map[string]any{"kind": "group", "id": glID},
		"model":        map[string]any{"model_id": "m", "extra_params": ""},
		"blocks":       blocks,
		"questions":    []any{map[string]any{"name": "q", "type": "yes_no", "instructions": "x", "options": []any{}}},
	})}
}

func link(id, from, to string) blueprint.Edge {
	return blueprint.Edge{ID: id, From: blueprint.PortRef{Node: from, Port: "out"}, To: blueprint.PortRef{Node: to, Port: "in"}}
}

func simple(event string) blueprint.Graph {
	return blueprint.Graph{Schema: 2, Nodes: []blueprint.GraphNode{src(event), sink()}, Edges: []blueprint.Edge{link("e1", "src", "r1")}}
}

func reason(err error) string {
	var oe *blueprint.OpError
	if errors.As(err, &oe) {
		return oe.Reason
	}
	return ""
}

func TestSaveVersions(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	d, err := svc.Create(ctx, gid, 7, blueprint.CreateInput{Name: "bp", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	if d.CurrentVersion != 1 || d.Graph.Schema != 2 || d.Graph.Nodes[0].Name != blueprint.DefaultSourceName || d.Graph.Nodes[0].Ref != "src" {
		t.Fatalf("created: %+v", d)
	}

	res, err := svc.Save(ctx, gid, d.ID, 8, 1, simple("message"))
	if err != nil || res.Version.Version != 2 || res.Version.SavedBy.TelegramID != 8 {
		t.Fatalf("save: %+v %v", res, err)
	}
	b, _ := store.GetBlueprint(ctx, db, gid, d.ID)
	if b.CurrentVersion != 2 || b.Event != "message" || !strings.Contains(b.SourceConfig, `"edits":true`) || !strings.Contains(b.SourceConfig, `"admins":false`) {
		t.Fatalf("after v2: %+v", b)
	}
	v1, _ := store.GetVersion(ctx, db, gid, d.ID, 1)
	if v1.ReplacedAt == nil {
		t.Fatal("v1 not marked replaced")
	}

	if _, err := svc.Save(ctx, gid, d.ID, 8, 1, simple("message")); reason(err) != blueprint.ReasonVersionConflict ||
		!strings.Contains(err.Error(), "current version is 2") {
		t.Fatalf("stale save: %v", err)
	}

	if _, err := svc.Save(ctx, gid, d.ID, 8, 2, simple("member_join")); err != nil {
		t.Fatal(err)
	}
	b, _ = store.GetBlueprint(ctx, db, gid, d.ID)
	if b.CurrentVersion != 3 || b.Event != "member_join" || !strings.Contains(b.SourceConfig, `"added_by_admins":false`) {
		t.Fatalf("after v3: %+v", b)
	}

	bad := simple("message")
	bad.Edges = nil
	_, err = svc.Save(ctx, gid, d.ID, 8, 3, bad)
	var oe *blueprint.OpError
	if !errors.As(err, &oe) || oe.Reason != blueprint.ReasonGraphInvalid || len(oe.Fields) == 0 || oe.Fields[0].Field != "nodes/r1" {
		t.Fatalf("invalid graph: %v", err)
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		return store.InsertVersion(ctx, tx, &store.BlueprintVersion{BlueprintID: d.ID, GroupID: gid, Version: 3, Graph: "{}", SavedBy: 1, SavedAt: time.Now()})
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("duplicate version insert: %v", err)
	}

	vs, err := svc.ListVersions(ctx, gid, d.ID, 0, 10)
	if err != nil || len(vs) != 3 || vs[0].Version != 3 || vs[2].Version != 1 {
		t.Fatalf("versions: %+v %v", vs, err)
	}
	if _, err := svc.GetVersion(ctx, gid, d.ID, 9); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing version: %v", err)
	}
}

func enrichedSimple() blueprint.Graph {
	g := simple("message")
	g.Nodes[0].Config = raw(map[string]any{"event": "message", "edits": true,
		"exclude":        map[string]any{"admins": false, "bots": true, "channel_forwards": true},
		"sender_profile": false, "references": true, "public_pages": true, "images": true, "personal_channel": true})
	return g
}

func TestSaveTurnsOffNotGranted(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	yes := true
	if err := db.Model(&store.Group{}).Where("id = ?", gid).Update("grant_images", &yes).Error; err != nil {
		t.Fatal(err)
	}
	d, err := svc.Create(ctx, gid, 7, blueprint.CreateInput{Name: "bp", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Save(ctx, gid, d.ID, 8, 1, enrichedSimple())
	if err != nil {
		t.Fatal(err)
	}
	want := []blueprint.TurnedOff{{NodeID: "src", Field: "references"}, {NodeID: "src", Field: "public_pages"}, {NodeID: "src", Field: "personal_channel"}}
	if !reflect.DeepEqual(res.TurnedOff, want) {
		t.Errorf("turned off %+v", res.TurnedOff)
	}
	for _, w := range res.Warnings {
		if w.Code == blueprint.CodeNotGranted {
			t.Errorf("warning %+v", w)
		}
	}
	v, _ := store.GetVersion(ctx, db, gid, d.ID, 2)
	b, _ := store.GetBlueprint(ctx, db, gid, d.ID)
	for _, s := range []string{v.Graph, b.SourceConfig} {
		for _, f := range []string{`"references":false`, `"public_pages":false`, `"personal_channel":false`, `"images":true`} {
			if !strings.Contains(s, f) {
				t.Errorf("%s missing in %s", f, s)
			}
		}
	}

	res, err = svc.Save(ctx, gid, d.ID, 8, 2, simple("message"))
	if err != nil || res.TurnedOff == nil || len(res.TurnedOff) != 0 {
		t.Errorf("nothing to turn off: %+v %v", res, err)
	}
}

func protoGraph(withProtocol bool) blueprint.Graph {
	cfg := map[string]any{
		"llm_upstream": map[string]any{"kind": "platform", "id": 3},
		"model":        map[string]any{"preset_id": 11},
		"blocks":       []string{"message"},
		"questions":    []any{map[string]any{"name": "q", "type": "yes_no", "instructions": "x", "options": []any{}}},
	}
	if withProtocol {
		cfg["protocol"] = "jev"
	}
	d := blueprint.GraphNode{ID: "d1", Kind: "decision", Ref: "d1", Name: "判断", Config: raw(cfg)}
	return blueprint.Graph{Schema: 2, Nodes: []blueprint.GraphNode{src("message"), d, sink()}, Edges: []blueprint.Edge{
		link("e1", "src", "d1"), link("e2", "d1", "r1"),
		{ID: "e3", From: blueprint.PortRef{Node: "src", Port: "message"}, To: blueprint.PortRef{Node: "d1", Port: "event"}},
	}}
}

func savedGraph(t *testing.T, db *gorm.DB, gid, id int64, version int) blueprint.Graph {
	t.Helper()
	v, err := store.GetVersion(context.Background(), db, gid, id, version)
	if err != nil {
		t.Fatal(err)
	}
	var g blueprint.Graph
	if err := json.Unmarshal([]byte(v.Graph), &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestSavePrepare(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	d, err := svc.Create(ctx, gid, 7, blueprint.CreateInput{Name: "bp", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}

	sent := protoGraph(true)
	if _, err := svc.Save(ctx, gid, d.ID, 8, 1, sent); err != nil {
		t.Fatalf("save with protocol: %v", err)
	}
	got := savedGraph(t, db, gid, d.ID, 2)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(got.Nodes[1].Config, &m); err != nil || m["protocol"] != nil || len(m) != 4 {
		t.Fatalf("saved decision config %s", got.Nodes[1].Config)
	}
	for _, i := range []int{0, 2} {
		if string(got.Nodes[i].Config) != string(sent.Nodes[i].Config) {
			t.Errorf("node %s config %s, sent %s", got.Nodes[i].ID, got.Nodes[i].Config, sent.Nodes[i].Config)
		}
	}

	plain := protoGraph(false)
	if _, err := svc.Save(ctx, gid, d.ID, 8, 2, plain); err != nil {
		t.Fatal(err)
	}
	if got := savedGraph(t, db, gid, d.ID, 3); string(got.Nodes[1].Config) != string(plain.Nodes[1].Config) {
		t.Errorf("decision config %s, sent %s", got.Nodes[1].Config, plain.Nodes[1].Config)
	}

	v1 := simple("message")
	v1.Schema = 1
	if _, err := svc.Save(ctx, gid, d.ID, 8, 3, v1); err != nil {
		t.Fatalf("save schema 1: %v", err)
	}
	if got := savedGraph(t, db, gid, d.ID, 4); got.Schema != 2 || got.Nodes[0].Ref != "src" {
		t.Errorf("schema 1 saved as %+v", got)
	}

	v3 := simple("message")
	v3.Schema = 3
	_, err = svc.Save(ctx, gid, d.ID, 8, 4, v3)
	var oe *blueprint.OpError
	if !errors.As(err, &oe) || oe.Reason != blueprint.ReasonGraphInvalid || len(oe.Fields) != 1 || oe.Fields[0].Field != "graph" || oe.Fields[0].Code != blueprint.CodeSchemaUnsupported {
		t.Fatalf("schema 3: %v", err)
	}
}

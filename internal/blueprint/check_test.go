package blueprint_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func checkGraph(expr string) blueprint.Graph {
	return blueprint.Graph{
		Schema: 2,
		Nodes: []blueprint.GraphNode{
			src("message"),
			{ID: "c", Kind: "condition", Ref: "c1", Name: "条件", Config: raw(map[string]string{"expr": expr})},
		},
		Edges: []blueprint.Edge{
			{ID: "e1", From: blueprint.PortRef{Node: "src", Port: "out"}, To: blueprint.PortRef{Node: "c", Port: "in"}},
			{ID: "e2", From: blueprint.PortRef{Node: "src", Port: "reply_sender"}, To: blueprint.PortRef{Node: "c", Port: "src.reply_sender"}},
		},
	}
}

func TestCheckGraph(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)

	v, err := svc.CheckGraph(ctx, gid, checkGraph("src.reply_sender != nil"))
	if err != nil || len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Fatalf("ok: %+v %v", v, err)
	}
	in := v.RefInputs["c"].Inputs
	if len(in) != 1 || in[0] != (blueprint.ConditionInput{Port: "src.reply_sender", Node: "src", Var: "reply_sender", Type: "participant", From: 0, To: 16}) {
		t.Errorf("conditions %+v", v.RefInputs)
	}
	if rs := v.Scope["src"].Fields["reply_sender"]; rs.Kind != "struct" || !rs.Nullable || rs.Fields["is_bot"].Kind != "bool" {
		t.Errorf("scope %+v", v.Scope)
	}

	for _, expr := range []string{"src.reply_sender.is_bot", "src.reply_sender.nmae == \"x\"", "src.reply_sender != nil"} {
		g := checkGraph(expr)
		checked, err := svc.CheckGraph(ctx, gid, g)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := blueprint.ValidateGraph(ctx, g, gid, nil, grants.Set{}, false)
		if err != nil || !reflect.DeepEqual(checked.Errors, saved.Errors) || !reflect.DeepEqual(checked.Warnings, saved.Warnings) {
			t.Errorf("%s: check %+v %+v save %+v %+v", expr, checked.Errors, checked.Warnings, saved.Errors, saved.Warnings)
		}
	}

	g := checkGraph("src.reply_sender != nil")
	g.Edges = g.Edges[:1]
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 1 || v.Errors[0].Field != "nodes/c/ports/src.reply_sender" || len(v.RefInputs["c"].Inputs) != 1 || len(v.Scope) != 2 {
		t.Errorf("structural: %+v %v", v, err)
	}

	g.Schema = 3
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 1 || v.Errors[0].Code != blueprint.CodeSchemaUnsupported || v.RefInputs == nil || len(v.RefInputs) != 0 || v.Scope == nil || len(v.Scope) != 0 {
		t.Errorf("schema: %+v %v", v, err)
	}
}

func TestCheckGraphNotGranted(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	g := enrichedSimple()
	v, err := svc.CheckGraph(ctx, gid, g)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, w := range v.Warnings {
		if w.Code == blueprint.CodeNotGranted {
			n++
		}
	}
	if n != 4 {
		t.Errorf("not granted %d: %+v", n, v.Warnings)
	}
	yes := true
	if err := db.Model(&store.Group{}).Where("id = ?", gid).Updates(map[string]any{
		"grant_references": &yes, "grant_public_pages": &yes, "grant_images": &yes, "grant_personal_channel": &yes,
	}).Error; err != nil {
		t.Fatal(err)
	}
	v, _ = svc.CheckGraph(ctx, gid, g)
	for _, w := range v.Warnings {
		if w.Code == blueprint.CodeNotGranted {
			t.Errorf("granted: %+v", w)
		}
	}
}

func TestCheckGraphUpgrade(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)

	v2 := simple("message")
	v, err := svc.CheckGraph(ctx, gid, v2)
	if err != nil || v.Graph != nil || len(v.Errors) != 0 {
		t.Fatalf("schema 2: %+v %v", v, err)
	}

	v1 := blueprint.Graph{Schema: 1, Nodes: []blueprint.GraphNode{
		{ID: "a", Kind: "event_source", Name: "消息源", Config: src("message").Config},
		{ID: "b", Kind: "decision", Name: "判断", Config: decision("x", 4, "message").Config},
		{ID: "c", Kind: "record_sink", Name: "记录", Config: sink().Config},
	}, Edges: []blueprint.Edge{link("e1", "a", "b"), link("e2", "b", "c")}}
	v, err = svc.CheckGraph(ctx, gid, v1)
	if err != nil || v.Graph == nil || v.Graph.Schema != 2 || len(v.Errors) != 0 {
		t.Fatalf("schema 1: %+v %v", v, err)
	}
	if refs := []string{v.Graph.Nodes[0].Ref, v.Graph.Nodes[1].Ref, v.Graph.Nodes[2].Ref}; !reflect.DeepEqual(refs, []string{"src", "d1", "r1"}) || len(v.Graph.Edges) != 3 {
		t.Errorf("upgraded %+v", v.Graph)
	}
	broken := v1
	broken.Edges = v1.Edges[:1]
	v, err = svc.CheckGraph(ctx, gid, broken)
	if err != nil || v.Graph == nil || len(v.Errors) == 0 {
		t.Fatalf("schema 1 broken: %+v %v", v, err)
	}
	want, _ := blueprint.ValidateGraph(ctx, *v.Graph, gid, nil, grants.Set{}, false)
	if !reflect.DeepEqual(v.Errors, want.Errors) {
		t.Errorf("errors %+v, upgraded graph gives %+v", v.Errors, want.Errors)
	}
}

func TestCheckGraphProtocolWithoutUpstream(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)
	d := blueprint.GraphNode{ID: "d1", Kind: "decision", Ref: "d1", Name: "判断", Config: raw(map[string]any{
		"protocol": "jev", "model": map[string]any{}, "blocks": []string{"message"},
		"questions": []any{map[string]any{"name": "money", "type": "yes_no", "instructions": "x", "options": []any{}}},
	})}
	c := blueprint.GraphNode{ID: "c1", Kind: "condition", Ref: "c1", Name: "条件", Config: raw(map[string]string{"expr": "d1.money.prob >= 0.5"})}
	g := blueprint.Graph{Schema: 2, Nodes: []blueprint.GraphNode{src("message"), d, c, sink()}, Edges: []blueprint.Edge{
		link("e1", "src", "d1"), link("e2", "d1", "c1"),
		{ID: "e3", From: blueprint.PortRef{Node: "src", Port: "message"}, To: blueprint.PortRef{Node: "d1", Port: "event"}},
		{ID: "e4", From: blueprint.PortRef{Node: "d1", Port: "result"}, To: blueprint.PortRef{Node: "c1", Port: "d1"}},
		{ID: "e5", From: blueprint.PortRef{Node: "c1", Port: "yes"}, To: blueprint.PortRef{Node: "r1", Port: "in"}},
	}}
	v, err := svc.CheckGraph(ctx, gid, g)
	if err != nil {
		t.Fatal(err)
	}
	if want := []blueprint.FieldError{{Field: "nodes/d1/config/llm_upstream", Code: "required"}}; !reflect.DeepEqual(v.Errors, want) {
		t.Errorf("errors %+v", v.Errors)
	}
}

func TestCheckGraphKVReadInScope(t *testing.T) {
	svc, _, gid := newService(t)
	g := blueprint.Graph{
		Schema: 2,
		Nodes: []blueprint.GraphNode{
			src("message"),
			{ID: "k", Kind: "kv_read", Ref: "warn", Name: "读", Config: raw(map[string]any{"op": "get", "key": "warn:{{ src.sender.id }}", "max_wait": 10})},
			{ID: "c3", Kind: "condition", Ref: "c3", Name: "条件", Config: raw(map[string]any{"expr": "warn.exists and warn.number != nil and warn.number >= 3"})},
		},
		Edges: []blueprint.Edge{
			link("e1", "src", "k"),
			link("e2", "k", "c3"),
			{ID: "e3", From: blueprint.PortRef{Node: "src", Port: "sender"}, To: blueprint.PortRef{Node: "k", Port: "src.sender"}},
			{ID: "e4", From: blueprint.PortRef{Node: "k", Port: "result"}, To: blueprint.PortRef{Node: "c3", Port: "warn"}},
		},
	}
	v, err := svc.CheckGraph(context.Background(), gid, g)
	if err != nil || len(v.Errors) != 0 {
		t.Fatalf("check: %+v %v", v.Errors, err)
	}
	sh := v.Scope["warn"]
	for name, kind := range map[string]string{"exists": "bool", "value": "string", "number": "number", "bool": "bool", "full": "bool"} {
		if string(sh.Fields[name].Kind) != kind {
			t.Errorf("warn.%s = %+v, want %s", name, sh.Fields[name], kind)
		}
	}
}

func TestCheckGraphKV(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	g := blueprint.Graph{
		Schema: 2,
		Nodes: []blueprint.GraphNode{
			src("message"),
			{ID: "k", Kind: "kv_write", Ref: "kvdb1", Name: "写", Config: raw(map[string]any{"op": "incr", "key": "warn:{{ src.sender.id }}", "max_wait": 10})},
		},
		Edges: []blueprint.Edge{
			link("e1", "src", "k"),
			{ID: "e2", From: blueprint.PortRef{Node: "src", Port: "sender"}, To: blueprint.PortRef{Node: "k", Port: "src.sender"}},
		},
	}
	v, err := svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Fatalf("check: %+v %v", v, err)
	}
	if in := v.RefInputs["k"].Inputs; len(in) != 1 || in[0].Port != "src.sender" || in[0].Var != "sender" || in[0].Type != "participant" {
		t.Errorf("ref inputs %+v", v.RefInputs)
	}
	if sh := v.Scope["kvdb1"]; sh.Fields["value"].Kind != "number" || sh.Fields["full"].Kind != "bool" {
		t.Errorf("scope %+v", v.Scope)
	}
	if err := db.Model(&store.Group{}).Where("id = ?", gid).Update("kv_disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Warnings) != 1 || v.Warnings[0].Code != blueprint.CodeGroupKVDisabled || v.Warnings[0].Location != "nodes/k/config/key" {
		t.Fatalf("disabled: %+v %v", v.Warnings, err)
	}
}

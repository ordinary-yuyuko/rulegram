package blueprint_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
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
		saved, err := blueprint.ValidateGraph(ctx, g, gid, nil)
		if err != nil || !reflect.DeepEqual(checked.Errors, saved.Errors) || !reflect.DeepEqual(checked.Warnings, saved.Warnings) {
			t.Errorf("%s: check %+v %+v save %+v %+v", expr, checked.Errors, checked.Warnings, saved.Errors, saved.Warnings)
		}
	}

	g := checkGraph("src.reply_sender != nil")
	g.Edges = g.Edges[:1]
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 1 || v.Errors[0].Field != "nodes/c/ports/src.reply_sender" || len(v.RefInputs["c"].Inputs) != 1 || len(v.Scope) != 1 {
		t.Errorf("structural: %+v %v", v, err)
	}

	g.Schema = 1
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 1 || v.Errors[0].Code != blueprint.CodeSchemaUnsupported || v.RefInputs == nil || len(v.RefInputs) != 0 || v.Scope == nil || len(v.Scope) != 0 {
		t.Errorf("schema: %+v %v", v, err)
	}
}

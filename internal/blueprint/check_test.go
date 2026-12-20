package blueprint_test

import (
	"context"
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
	in := v.Conditions["c"].Inputs
	if len(in) != 1 || in[0] != (blueprint.ConditionInput{Port: "src.reply_sender", Node: "src", Var: "reply_sender", Type: "participant", From: 0, To: 16}) {
		t.Errorf("conditions %+v", v.Conditions)
	}
	if v.Scope["src"].Fields["reply_sender"].Kind != "opaque" {
		t.Errorf("scope %+v", v.Scope)
	}

	g := checkGraph("src.reply_sender != nil")
	g.Edges = g.Edges[:1]
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 1 || v.Errors[0].Field != "nodes/c/ports/src.reply_sender" || len(v.Conditions["c"].Inputs) != 1 || len(v.Scope) != 1 {
		t.Errorf("structural: %+v %v", v, err)
	}

	g.Schema = 1
	v, err = svc.CheckGraph(ctx, gid, g)
	if err != nil || len(v.Errors) != 1 || v.Errors[0].Code != blueprint.CodeSchemaUnsupported || v.Conditions == nil || len(v.Conditions) != 0 || v.Scope == nil || len(v.Scope) != 0 {
		t.Errorf("schema: %+v %v", v, err)
	}
}

package blueprint_test

import (
	"context"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
)

func TestGroupLLMUpstreamUsers(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)
	a, err := svc.Create(ctx, gid, 7, "a", "message", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, gid, 7, "b", "message", "")
	if err != nil {
		t.Fatal(err)
	}
	uses := func(glID int64) blueprint.Graph {
		return blueprint.Graph{Schema: 2,
			Nodes: []blueprint.GraphNode{src("message"), decision("d1", glID, "message"), sink()},
			Edges: []blueprint.Edge{link("e1", "src", "d1"), link("e2", "d1", "r1"),
				{ID: "e3", From: blueprint.PortRef{Node: "src", Port: "message"}, To: blueprint.PortRef{Node: "d1", Port: "event"}}}}
	}
	if _, err := svc.Save(ctx, gid, a.ID, 7, 1, uses(5)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, gid, b.ID, 7, 1, uses(5)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, gid, b.ID, 7, 2, simple("message")); err != nil {
		t.Fatal(err)
	}
	refs, err := svc.GroupLLMUpstreamUsers(ctx, gid, 5)
	if err != nil || len(refs) != 1 || refs[0].BlueprintID != a.ID || refs[0].BlueprintName != "a" || refs[0].NodeID != "d1" || refs[0].NodeName != "判断d1" {
		t.Fatalf("refs: %+v %v", refs, err)
	}
	if refs, _ := svc.GroupLLMUpstreamUsers(ctx, gid, 6); len(refs) != 0 {
		t.Fatalf("other upstream: %+v", refs)
	}
}

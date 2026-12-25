package blueprint_test

import (
	"context"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestGroupLLMUpstreamUsers(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	a, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "b", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	uses := func(glID int64) blueprint.Graph {
		return blueprint.Graph{Schema: 2,
			Nodes: []blueprint.GraphNode{src("message"), decision("d1", glID, "message"), sink()},
			Edges: []blueprint.Edge{link("e1", "src", "d1"), link("e2", "d1", "r1"),
				{ID: "e3", From: blueprint.PortRef{Node: "src", Port: "message"}, To: blueprint.PortRef{Node: "d1", Port: "event"}}}}
	}
	if _, err := svc.Save(ctx, gid, a.ID, 7, ownerSaver, 1, uses(5)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, gid, b.ID, 7, ownerSaver, 1, uses(5)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, gid, b.ID, 7, ownerSaver, 2, simple("message")); err != nil {
		t.Fatal(err)
	}
	refs, err := svc.GroupLLMUpstreamUsers(ctx, gid, 5)
	if err != nil || len(refs) != 1 || refs[0].BlueprintID != a.ID || refs[0].BlueprintName != "a" || refs[0].NodeID != "d1" || refs[0].NodeName != "判断d1" {
		t.Fatalf("refs: %+v %v", refs, err)
	}
	if refs, _ := svc.GroupLLMUpstreamUsers(ctx, gid, 6); len(refs) != 0 {
		t.Fatalf("other upstream: %+v", refs)
	}

	old, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "old", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	v1 := `{"schema":1,"nodes":[{"id":"src","kind":"event_source","name":"消息源","position":{"x":0,"y":0},"config":{"event":"message","edits":false,"exclude":{"admins":false,"bots":true,"channel_forwards":true},"sender_profile":false}},{"id":"x","kind":"decision","name":"旧判断","position":{"x":0,"y":0},"config":{"llm_upstream":{"kind":"group","id":9},"model":{"model_id":"m","extra_params":""},"blocks":["message"],"questions":[{"name":"q","type":"yes_no","instructions":"x","options":[]}]}}],"edges":[{"id":"e1","from":{"node":"src","port":"out"},"to":{"node":"x","port":"in"}}]}`
	if err := db.Model(&store.BlueprintVersion{}).Where("blueprint_id = ?", old.ID).Update("graph", v1).Error; err != nil {
		t.Fatal(err)
	}
	if refs, err := svc.GroupLLMUpstreamUsers(ctx, gid, 9); err != nil || len(refs) != 1 || refs[0].BlueprintID != old.ID || refs[0].NodeID != "x" {
		t.Fatalf("old graph: %+v %v", refs, err)
	}
}

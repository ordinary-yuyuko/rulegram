package blueprint

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/nodes"
)

const (
	pendSendCfg = `{"text":"{{ d.money.answer }}","mention_admins":false,"mentions":[],"delete_after":0}`
	pendDMCfg   = `{"to":"owner","selected":[],"text":"看看"}`
)

func pendGraph() Graph {
	return Graph{
		Schema: 2,
		Nodes: []GraphNode{
			node("src", nodes.KindEventSource, "消息源", srcMsg),
			node("d", nodes.KindDecision, "决策", decCfg),
			node("m", nodes.KindSendMessage, "提醒", pendSendCfg),
			node("dm", nodes.KindDMAdmins, "私聊", pendDMCfg),
			node("r", nodes.KindRecordSink, "记录", `{"image_storage":"metadata"}`),
		},
		Edges: []Edge{
			edge("e1", "src", "out", "d", "in"),
			edge("e2", "d", "out", "m", "in"),
			edge("e3", "m", "out", "dm", "in"),
			edge("e4", "dm", "out", "r", "in"),
			edge("u1", "src", "message", "d", "event"),
			edge("u2", "d", "result", "m", "d"),
		},
	}
}

func cloneGraph(g Graph) Graph {
	b, _ := json.Marshal(g)
	var out Graph
	_ = json.Unmarshal(b, &out)
	return out
}

func nodeAt(g *Graph, id string) *GraphNode {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

func changedIDs(m map[string]bool) []string {
	var out []string
	for _, id := range []string{"m", "dm"} {
		if m[id] {
			out = append(out, id)
		}
	}
	return out
}

func TestChangedSendNodes(t *testing.T) {
	prev := pendGraph()
	cases := []struct {
		name string
		edit func(g *Graph)
		want []string
	}{
		{"own config", func(g *Graph) {
			nodeAt(g, "m").Config = json.RawMessage(`{"text":"{{ d.money.answer }}","mention_admins":true,"mentions":[],"delete_after":0}`)
		}, []string{"m"}},
		{"add data edge", func(g *Graph) {
			g.Edges = append(g.Edges, edge("u3", "src", "message", "dm", "about"))
		}, []string{"dm"}},
		{"change data edge source", func(g *Graph) {
			g.Nodes = append(g.Nodes, node("d2", nodes.KindDecision, "决策2", decCfg))
			for i := range g.Edges {
				if g.Edges[i].ID == "u2" {
					g.Edges[i].From.Node = "d2"
				}
			}
		}, []string{"m"}},
		{"upstream config", func(g *Graph) {
			nodeAt(g, "d").Config = json.RawMessage(choiceCfg("money", "a", "b"))
		}, []string{"m"}},
		{"upstream ref", func(g *Graph) { nodeAt(g, "d").Ref = "d9" }, []string{"m"}},
		{"new node", func(g *Graph) {
			g.Nodes = append(g.Nodes, node("m2", nodes.KindSendMessage, "提醒2", pendSendCfg))
		}, nil},
		{"position", func(g *Graph) { nodeAt(g, "m").Position = Position{X: 10, Y: 20} }, nil},
		{"name", func(g *Graph) {
			nodeAt(g, "m").Name = "改名"
			nodeAt(g, "m").Description = "简介"
		}, nil},
		{"exec edge", func(g *Graph) {
			g.Edges = append(g.Edges, edge("e9", "src", "out", "dm", "in"))
			for i := range g.Edges {
				if g.Edges[i].ID == "e2" {
					g.Edges[i].From.Node = "src"
				}
			}
		}, nil},
		{"unrelated config", func(g *Graph) { nodeAt(g, "r").Config = json.RawMessage(`{"image_storage":"full"}`) }, nil},
		{"key order", func(g *Graph) {
			nodeAt(g, "m").Config = json.RawMessage(`{"delete_after":0,"mentions":[],"mention_admins":false,"text":"{{ d.money.answer }}"}`)
			nodeAt(g, "d").Config = json.RawMessage(`{"questions":[{"options":[],"instructions":"x","type":"yes_no","name":"money"}],"blocks":["message","sender"],"model":{"preset_id":11},"llm_upstream":{"id":3,"kind":"platform"}}`)
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next := cloneGraph(prev)
			c.edit(&next)
			got := ChangedSendNodes(&prev, next)
			if !reflect.DeepEqual(changedIDs(got), c.want) {
				t.Fatalf("changed %v, want %v", got, c.want)
			}
			if c.name == "new node" && !got["m2"] {
				t.Fatalf("new node not changed: %v", got)
			}
		})
	}
	t.Run("no prev", func(t *testing.T) {
		got := ChangedSendNodes(nil, prev)
		if !reflect.DeepEqual(got, map[string]bool{"m": true, "dm": true}) {
			t.Fatalf("changed %v", got)
		}
	})
}

func TestSendKinds(t *testing.T) {
	if got := SendKinds(); !reflect.DeepEqual(got, []string{nodes.KindSendMessage, nodes.KindDMAdmins}) {
		t.Fatalf("send kinds %v", got)
	}
}

func TestPendingAfterSave(t *testing.T) {
	prev := pendGraph()
	prev.Nodes = append(prev.Nodes,
		node("keep", nodes.KindSendMessage, "没动", pendSendCfg),
		node("gone", nodes.KindSendMessage, "要删", pendSendCfg),
		node("held", nodes.KindDMAdmins, "待启用又改", pendDMCfg),
		node("heldkeep", nodes.KindDMAdmins, "待启用没动", pendDMCfg),
	)
	prevPending := []string{"gone", "held", "heldkeep"}

	next := cloneGraph(prev)
	next.Nodes = append(next.Nodes, node("added", nodes.KindSendMessage, "新增", pendSendCfg))
	nodeAt(&next, "m").Config = json.RawMessage(`{"text":"改过","mention_admins":false,"mentions":[],"delete_after":0}`)
	nodeAt(&next, "held").Config = json.RawMessage(`{"to":"admins","selected":[],"text":"看看"}`)
	kept := next.Nodes[:0]
	for _, n := range next.Nodes {
		if n.ID != "gone" {
			kept = append(kept, n)
		}
	}
	next.Nodes = kept

	cases := []struct {
		who  Saver
		want []string
	}{
		{SaverOwner, []string{"heldkeep"}},
		{SaverAdminHeld, []string{"added", "held", "heldkeep", "m"}},
		{SaverAdminFree, []string{"held", "heldkeep"}},
	}
	for _, c := range cases {
		got := PendingAfterSave(&prev, prevPending, next, c.who)
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("who %d: %v, want %v", c.who, got, c.want)
		}
	}

	t.Run("no prev", func(t *testing.T) {
		g := pendGraph()
		if got := PendingAfterSave(nil, nil, g, SaverAdminHeld); !reflect.DeepEqual(got, []string{"dm", "m"}) {
			t.Fatalf("admin held %v", got)
		}
		for _, who := range []Saver{SaverOwner, SaverAdminFree} {
			if got := PendingAfterSave(nil, nil, g, who); got == nil || len(got) != 0 {
				t.Fatalf("who %d: %#v", who, got)
			}
		}
	})

	t.Run("non-send ids dropped", func(t *testing.T) {
		g := pendGraph()
		if got := PendingAfterSave(&g, []string{"r", "m"}, g, SaverAdminFree); !reflect.DeepEqual(got, []string{"m"}) {
			t.Fatalf("pending %v", got)
		}
	})
}

func TestChangedSendNodesUpgradesOldSchema(t *testing.T) {
	v1 := map[string]any{
		"schema": 1,
		"nodes": []map[string]any{
			{"id": "src", "kind": nodes.KindEventSource, "name": "消息源", "position": Position{}, "config": json.RawMessage(srcMsg)},
			{"id": "d", "kind": nodes.KindDecision, "name": "决策", "position": Position{}, "config": json.RawMessage(decCfg)},
			{"id": "m", "kind": nodes.KindSendMessage, "name": "提醒", "position": Position{}, "config": json.RawMessage(`{"text":"hi","mention_admins":false,"mentions":[],"delete_after":0}`)},
		},
		"edges": []Edge{edge("e1", "src", "out", "d", "in"), edge("e2", "d", "out", "m", "in"), edge("e3", "d", "result", "m", "d")},
	}
	b, err := json.Marshal(v1)
	if err != nil {
		t.Fatal(err)
	}
	var raw Graph
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	next, err := DecodeGraph(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if nodeAt(&raw, "d").Ref == nodeAt(&next, "d").Ref {
		t.Fatal("upgrade did not change the upstream ref; test proves nothing")
	}
	if got := ChangedSendNodes(&raw, next); len(got) != 0 {
		t.Fatalf("changed %v", got)
	}
	if got := PendingAfterSave(&raw, nil, next, SaverAdminHeld); len(got) != 0 {
		t.Fatalf("pending %v", got)
	}
}

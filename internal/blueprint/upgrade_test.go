package blueprint

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/nodes"
)

type v1Node struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Name     string          `json:"name"`
	Position Position        `json:"position"`
	Config   json.RawMessage `json:"config"`
}

func v1Text(t *testing.T, ns []v1Node, es []Edge) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"schema": 1, "nodes": ns, "edges": es})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func refs(g Graph) []string {
	var r []string
	for _, n := range g.Nodes {
		r = append(r, n.Ref)
	}
	return r
}

func TestDecodeGraphUpgradesSchema1(t *testing.T) {
	ms4 := []v1Node{
		{ID: "a", Kind: nodes.KindEventSource, Name: "消息源", Config: json.RawMessage(srcMsg)},
		{ID: "b", Kind: nodes.KindDecision, Name: "决策", Config: json.RawMessage(decCfg)},
		{ID: "c", Kind: nodes.KindRecordSink, Name: "记录", Config: json.RawMessage(`{"image_storage":"metadata"}`)},
	}
	ms4Edges := []Edge{edge("e1", "a", "out", "b", "in"), edge("e2", "b", "out", "c", "in")}

	t.Run("ms4 graph", func(t *testing.T) {
		g, err := DecodeGraph(v1Text(t, ms4, ms4Edges))
		if err != nil {
			t.Fatal(err)
		}
		if g.Schema != 2 {
			t.Fatalf("schema %d", g.Schema)
		}
		if want := []string{"src", "d1", "r1"}; !reflect.DeepEqual(refs(g), want) {
			t.Fatalf("refs %v", refs(g))
		}
		want := append(append([]Edge{}, ms4Edges...), edge("u1", "a", "message", "b", "event"))
		if !reflect.DeepEqual(g.Edges, want) {
			t.Fatalf("edges %+v", g.Edges)
		}
		fe, _, err := validate(context.Background(), g, 1, fakeChecker{})
		if err != nil || len(fe) != 0 {
			t.Fatalf("validate %v %v", fe, err)
		}
	})

	t.Run("two decisions", func(t *testing.T) {
		ns := []v1Node{ms4[0], ms4[1], {ID: "x", Kind: nodes.KindDecision, Name: "决策2", Config: json.RawMessage(decCfg)}, ms4[2], {ID: "s", Kind: nodes.KindStop, Name: "停", Config: json.RawMessage(`{}`)}}
		g, err := DecodeGraph(v1Text(t, ns, nil))
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"src", "d1", "d2", "r1", "s1"}; !reflect.DeepEqual(refs(g), want) {
			t.Fatalf("refs %v", refs(g))
		}
		want := []Edge{edge("u1", "a", "message", "b", "event"), edge("u2", "a", "message", "x", "event")}
		if !reflect.DeepEqual(g.Edges, want) {
			t.Fatalf("edges %+v", g.Edges)
		}
	})

	t.Run("member join", func(t *testing.T) {
		ns := []v1Node{{ID: "a", Kind: nodes.KindEventSource, Name: "入群", Config: json.RawMessage(srcJoin)}, ms4[1]}
		g, err := DecodeGraph(v1Text(t, ns, nil))
		if err != nil {
			t.Fatal(err)
		}
		if want := []Edge{edge("u1", "a", "member_join", "b", "event")}; !reflect.DeepEqual(g.Edges, want) {
			t.Fatalf("edges %+v", g.Edges)
		}
	})

	t.Run("existing u1", func(t *testing.T) {
		es := []Edge{edge("u1", "a", "out", "b", "in")}
		g, err := DecodeGraph(v1Text(t, ms4[:2], es))
		if err != nil {
			t.Fatal(err)
		}
		if want := append(slices.Clone(es), edge("u2", "a", "message", "b", "event")); !reflect.DeepEqual(g.Edges, want) {
			t.Fatalf("edges %+v", g.Edges)
		}
	})

	t.Run("deterministic", func(t *testing.T) {
		s := v1Text(t, ms4, ms4Edges)
		g1, err1 := DecodeGraph(s)
		g2, err2 := DecodeGraph(s)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		b1, _ := json.Marshal(g1)
		b2, _ := json.Marshal(g2)
		if string(b1) != string(b2) {
			t.Fatalf("%s != %s", b1, b2)
		}
	})

	t.Run("question id with dash", func(t *testing.T) {
		cfg := `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"is-spam","type":"yes_no","instructions":"x","options":[]}]}`
		ns := []v1Node{ms4[0], {ID: "b", Kind: nodes.KindDecision, Name: "决策", Config: json.RawMessage(cfg)}, ms4[2]}
		g, err := DecodeGraph(v1Text(t, ns, ms4Edges))
		if err != nil {
			t.Fatal(err)
		}
		fe, _, err := validate(context.Background(), g, 1, fakeChecker{})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range fe {
			if e.Code == nodes.CodeInvalidChars {
				found = true
			}
		}
		if !found {
			t.Fatalf("want invalid_chars, got %v", fe)
		}
	})
}

func TestDecodeGraphRejectsUnknownSchema(t *testing.T) {
	for _, s := range []string{`{"schema":0,"nodes":[],"edges":[]}`, `{"schema":3,"nodes":[],"edges":[]}`} {
		if _, err := DecodeGraph(s); err == nil {
			t.Fatalf("%s: want error", s)
		}
	}
}

package blueprint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

type fakeChecker struct {
	byID map[int64]llmupstreams.NodeCheck
	err  error
}

func (f fakeChecker) Check(_ context.Context, _ int64, ref llmupstreams.LLMUpstreamRef, _ llmupstreams.ModelChoice) (llmupstreams.NodeCheck, error) {
	if f.err != nil {
		return llmupstreams.NodeCheck{}, f.err
	}
	if c, ok := f.byID[ref.ID]; ok {
		return c, nil
	}
	return llmupstreams.NodeCheck{Found: true, PresetFound: true}, nil
}

const (
	srcMsg  = `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true}`
	srcJoin = `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true}`
	decCfg  = `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message","sender"],"questions":[{"name":"money","type":"yes_no","instructions":"x","options":[]}]}`
)

func node(id, kind, name, cfg string) GraphNode {
	return GraphNode{ID: id, Kind: kind, Name: name, Config: json.RawMessage(cfg)}
}

func edge(id, from, fp, to, tp string) Edge {
	return Edge{ID: id, From: PortRef{from, fp}, To: PortRef{to, tp}}
}

func baseGraph() Graph {
	return Graph{
		Schema: 1,
		Nodes: []GraphNode{
			node("src", nodes.KindEventSource, "消息源", srcMsg),
			node("d", nodes.KindDecision, "决策", decCfg),
			node("r", nodes.KindRecordSink, "记录", `{"label":"疑似广告"}`),
		},
		Edges: []Edge{edge("e1", "src", "out", "d", "in"), edge("e2", "d", "out", "r", "in")},
	}
}

func TestValidateGraph(t *testing.T) {
	fe := func(f, c string) FieldError { return FieldError{Field: f, Code: c} }
	cases := []struct {
		name  string
		mod   func(g *Graph)
		chk   fakeChecker
		errs  []FieldError
		warns []Warning
	}{
		{name: "valid", mod: func(*Graph) {}},
		{name: "schema", mod: func(g *Graph) { g.Schema = 2 }, errs: []FieldError{fe("graph", CodeSchemaUnsupported)}},
		{name: "too many nodes", mod: func(g *Graph) {
			for i := 0; i < nodes.MaxNodes; i++ {
				g.Nodes = append(g.Nodes, node(fmt.Sprintf("s%d", i), nodes.KindStop, fmt.Sprintf("s%d", i), `{}`))
			}
		}, errs: []FieldError{fe("graph", CodeTooManyNodes)}},
		{name: "source missing, no unreachable", mod: func(g *Graph) {
			g.Nodes = g.Nodes[1:]
			g.Edges = g.Edges[1:]
		}, errs: []FieldError{fe("graph", CodeSourceMissing), fe("nodes/d", CodeInputUnconnected)}},
		{name: "source extra", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("src2", nodes.KindEventSource, "源2", srcMsg))
		}, errs: []FieldError{fe("nodes/src2", CodeSourceExtra)}},
		{name: "node id invalid", mod: func(g *Graph) { g.Nodes[2].ID = "bad id"; g.Edges = g.Edges[:1] },
			errs: []FieldError{fe("nodes/bad id", CodeIDInvalid)}},
		{name: "node id duplicate", mod: func(g *Graph) { g.Nodes[2].ID = "d" },
			errs: []FieldError{fe("nodes/d", CodeIDDuplicate)}},
		{name: "edge id invalid", mod: func(g *Graph) { g.Edges[0].ID = "" },
			errs: []FieldError{fe("edges/", CodeIDInvalid)}},
		{name: "edge id duplicate", mod: func(g *Graph) { g.Edges[1].ID = "e1" },
			errs: []FieldError{fe("edges/e1", CodeIDDuplicate)}},
		{name: "name invalid", mod: func(g *Graph) { g.Nodes[1].Name = " x" },
			errs: []FieldError{fe("nodes/d/name", CodeNameInvalid)}},
		{name: "name too long", mod: func(g *Graph) { g.Nodes[1].Name = strings.Repeat("名", 33) },
			errs: []FieldError{fe("nodes/d/name", CodeNameInvalid)}},
		{name: "name duplicate", mod: func(g *Graph) { g.Nodes[2].Name = "决策" },
			errs: []FieldError{fe("nodes/r/name", CodeNameDuplicate)}},
		{name: "position", mod: func(g *Graph) { g.Nodes[1].Position.X = 1e6 + 1 },
			errs: []FieldError{fe("nodes/d/position", CodePositionInvalid)}},
		{name: "position nan", mod: func(g *Graph) { g.Nodes[1].Position.Y = math.NaN() },
			errs: []FieldError{fe("nodes/d/position", CodePositionInvalid)}},
		{name: "config field path", mod: func(g *Graph) {
			g.Nodes[1].Config = json.RawMessage(`{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"k","type":"choice","instructions":"x","options":[{"name":"a","description":""},{"name":"b","description":""},{"name":"a b","description":""}]}]}`)
		}, errs: []FieldError{fe("nodes/d/config/questions/0/options/2/name", nodes.CodeInvalidChars)}},
		{name: "config yes on choice", mod: func(g *Graph) {
			g.Nodes[1].Config = json.RawMessage(`{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"k","type":"choice","instructions":"x","yes":"y","no":"","options":[{"name":"a","description":""},{"name":"b","description":""}]}]}`)
		}, errs: []FieldError{fe("nodes/d/config/questions/0/yes", nodes.CodeNotApplicable)}},
		{name: "config one option", mod: func(g *Graph) {
			g.Nodes[1].Config = json.RawMessage(`{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"k","type":"choice","instructions":"x","options":[{"name":"a","description":""}]}]}`)
		}, errs: []FieldError{fe("nodes/d/config/questions/0/options", nodes.CodeOutOfRange)}},
		{name: "config yes no ok", mod: func(g *Graph) {
			g.Nodes[1].Config = json.RawMessage(`{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"k","type":"yes_no","instructions":"x","yes":"转账","no":"闲聊","options":[]}]}`)
		}},
		{name: "config not object", mod: func(g *Graph) { g.Nodes[2].Config = json.RawMessage(`[]`) },
			errs: []FieldError{fe("nodes/r/config", nodes.CodeNotObject)}},
		{name: "material mismatch", mod: func(g *Graph) { g.Nodes[0].Config = json.RawMessage(srcJoin) },
			errs: []FieldError{fe("nodes/d/config/blocks/0", nodes.CodeMaterialMismatch), fe("nodes/d/config/blocks/1", nodes.CodeMaterialMismatch)}},
		{name: "edge endpoint node", mod: func(g *Graph) { g.Edges[1].To.Node = "nope" },
			errs: []FieldError{fe("edges/e2", CodeEdgeEndpointInvalid)}},
		{name: "edge endpoint port, no cycle", mod: func(g *Graph) {
			g.Edges = append(g.Edges, edge("e3", "r", "out", "d", "in"), edge("e4", "d", "in", "src", "out"))
		}, errs: []FieldError{fe("edges/e3", CodeEdgeEndpointInvalid), fe("edges/e4", CodeEdgeEndpointInvalid)}},
		{name: "output taken", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("r2", nodes.KindRecordSink, "记录2", `{"label":null}`))
			g.Edges = append(g.Edges, edge("e3", "d", "out", "r2", "in"))
		}, errs: []FieldError{fe("edges/e3", CodeOutputTaken)}},
		{name: "cycle", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes,
				node("s1", nodes.KindStop, "终1", `{}`), node("s2", nodes.KindStop, "终2", `{}`))
			g.Edges = append(g.Edges, edge("e3", "s1", "out", "s2", "in"), edge("e4", "s2", "out", "s1", "in"))
		}, errs: []FieldError{fe("nodes/s1", CodeCycle), fe("nodes/s2", CodeCycle), fe("nodes/s1", CodeUnreachable), fe("nodes/s2", CodeUnreachable)}},
		{name: "unreachable and unconnected", mod: func(g *Graph) { g.Edges = g.Edges[:1] },
			errs: []FieldError{fe("nodes/r", CodeUnreachable), fe("nodes/r", CodeInputUnconnected)}},
		{name: "llm upstream not found", chk: fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {}}},
			mod: func(*Graph) {}, errs: []FieldError{fe("nodes/d/config/llm_upstream", CodeLLMUpstreamNotFound)}},
		{name: "preset not found", chk: fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {Found: true}}},
			mod: func(*Graph) {}, errs: []FieldError{fe("nodes/d/config/model/preset_id", CodePresetNotFound)}},
	}
	for _, code := range []string{"llm_upstream_disabled", "no_key", "no_models", "template_disabled", "params_invalid", "params_protected", "params_not_in_preset"} {
		cases = append(cases, struct {
			name  string
			mod   func(g *Graph)
			chk   fakeChecker
			errs  []FieldError
			warns []Warning
		}{name: "warning " + code, mod: func(*Graph) {},
			chk:   fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {Found: true, PresetFound: true, Reason: code}}},
			warns: []Warning{{Location: "nodes/d", Code: code}}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := baseGraph()
			tc.mod(&g)
			errs, warns, err := ValidateGraph(context.Background(), g, 1, tc.chk)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(errs, tc.errs) {
				t.Errorf("errs = %v, want %v", errs, tc.errs)
			}
			if !reflect.DeepEqual(warns, tc.warns) {
				t.Errorf("warns = %v, want %v", warns, tc.warns)
			}
		})
	}
}

func TestValidateGraphConfigCodes(t *testing.T) {
	cases := []struct{ kind, cfg, field, code string }{
		{nodes.KindDecision, `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[]}`, "questions", nodes.CodeRequired},
		{nodes.KindDecision, `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"` + strings.Repeat("a", 33) + `","type":"yes_no","instructions":"x","options":[]}]}`, "questions/0/name", nodes.CodeTooLong},
		{nodes.KindDecision, `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message","message"],"questions":[{"name":"a","type":"yes_no","instructions":"x","options":[]}]}`, "blocks/1", nodes.CodeDuplicate},
		{nodes.KindDecision, `{"llm_upstream":{"kind":"platform","id":-1},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"a","type":"yes_no","instructions":"x","options":[]}]}`, "llm_upstream/id", nodes.CodeOutOfRange},
		{nodes.KindDecision, `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11,"model_id":"m"},"blocks":["message"],"questions":[{"name":"a","type":"yes_no","instructions":"x","options":[]}]}`, "model/model_id", nodes.CodeNotApplicable},
		{nodes.KindDecision, `{"llm_upstream":{"kind":"x","id":3},"model":{},"blocks":["message"],"questions":[{"name":"a","type":"yes_no","instructions":"x","options":[]}]}`, "llm_upstream/kind", nodes.CodeUnknownValue},
		{nodes.KindRecordSink, `{"label":"a","x":1}`, "x", nodes.CodeUnknownValue},
	}
	for _, tc := range cases {
		g := baseGraph()
		g.Nodes[1].Kind, g.Nodes[1].Config = tc.kind, json.RawMessage(tc.cfg)
		errs, _, err := ValidateGraph(context.Background(), g, 1, fakeChecker{})
		if err != nil {
			t.Fatal(err)
		}
		want := FieldError{Field: "nodes/d/config/" + tc.field, Code: tc.code}
		if len(errs) == 0 || errs[0] != want {
			t.Errorf("%s: errs = %v, want first %v", tc.cfg, errs, want)
		}
	}
}

func TestValidateGraphCapsErrors(t *testing.T) {
	g := baseGraph()
	for i := 0; i < 60; i++ {
		g.Edges = append(g.Edges, edge(fmt.Sprintf("x%d", i), "nope", "out", "nope", "in"),
			edge(fmt.Sprintf("y%d", i), "nope", "out", "nope", "in"))
	}
	errs, _, err := ValidateGraph(context.Background(), g, 1, fakeChecker{})
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != MaxGraphErrors {
		t.Fatalf("len = %d", len(errs))
	}
}

func TestValidateGraphCheckerError(t *testing.T) {
	boom := errors.New("boom")
	_, _, err := ValidateGraph(context.Background(), baseGraph(), 1, fakeChecker{err: boom})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

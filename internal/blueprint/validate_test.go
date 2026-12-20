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
	return GraphNode{ID: id, Kind: kind, Ref: id, Name: name, Config: json.RawMessage(cfg)}
}

func choiceCfg(q string, opts ...string) string {
	var b strings.Builder
	for i, o := range opts {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"name":"` + o + `","description":""}`)
	}
	return `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message"],"questions":[{"name":"` + q + `","type":"choice","instructions":"x","options":[` + b.String() + `]}]}`
}

func edge(id, from, fp, to, tp string) Edge {
	return Edge{ID: id, From: PortRef{from, fp}, To: PortRef{to, tp}}
}

func baseGraph() Graph {
	return Graph{
		Schema: 2,
		Nodes: []GraphNode{
			node("src", nodes.KindEventSource, "消息源", srcMsg),
			node("d", nodes.KindDecision, "决策", decCfg),
			node("r", nodes.KindRecordSink, "记录", `{"label":"疑似广告"}`),
		},
		Edges: []Edge{edge("e1", "src", "out", "d", "in"), edge("e2", "d", "out", "r", "in"), edge("e3", "src", "message", "d", "event")},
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
		{name: "schema", mod: func(g *Graph) { g.Schema = 1 }, errs: []FieldError{fe("graph", CodeSchemaUnsupported)}},
		{name: "too many nodes", mod: func(g *Graph) {
			for i := 0; i < nodes.MaxNodes; i++ {
				g.Nodes = append(g.Nodes, node(fmt.Sprintf("s%d", i), nodes.KindStop, fmt.Sprintf("s%d", i), `{}`))
			}
		}, errs: []FieldError{fe("graph", CodeTooManyNodes)}},
		{name: "source missing, no unreachable", mod: func(g *Graph) {
			g.Nodes = g.Nodes[1:]
			g.Edges = g.Edges[1:2]
		}, errs: []FieldError{fe("graph", CodeSourceMissing), fe("nodes/d/ports/in", CodeInputUnconnected), fe("nodes/d/ports/event", CodeInputUnconnected)}},
		{name: "source extra", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("src2", nodes.KindEventSource, "源2", srcMsg))
		}, errs: []FieldError{fe("nodes/src2", CodeSourceExtra)}},
		{name: "node id invalid", mod: func(g *Graph) { g.Nodes[2].ID = "bad id"; g.Edges = []Edge{g.Edges[0], g.Edges[2]} },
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
		{name: "edge endpoint port", mod: func(g *Graph) {
			g.Edges = append(g.Edges, edge("e4", "r", "nope", "d", "in"), edge("e5", "d", "in", "src", "out"))
		}, errs: []FieldError{fe("edges/e4", CodeEdgeEndpointInvalid), fe("edges/e5", CodeEdgeEndpointInvalid)}},
		{name: "bad port suppresses cycle", mod: func(g *Graph) {
			g.Edges = append(g.Edges, edge("e4", "r", "out", "d", "in"), edge("e5", "r", "nope", "d", "in"))
		}, errs: []FieldError{fe("edges/e5", CodeEdgeEndpointInvalid)}},
		{name: "output taken", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("r2", nodes.KindRecordSink, "记录2", `{"label":null}`))
			g.Edges = append(g.Edges, edge("e4", "d", "out", "r2", "in"))
		}, errs: []FieldError{fe("edges/e4", CodeOutputTaken)}},
		{name: "edge kind mismatch", mod: func(g *Graph) {
			g.Edges = append(g.Edges, edge("e4", "src", "sender", "r", "in"))
		}, errs: []FieldError{fe("edges/e4", CodeEdgeKindMismatch)}},
		{name: "input taken", mod: func(g *Graph) {
			g.Edges = append(g.Edges, edge("e4", "src", "reply_message", "d", "event"), edge("e5", "src", "message", "d", "event"))
		}, errs: []FieldError{fe("edges/e4", CodeInputTaken), fe("edges/e5", CodeInputTaken)}},
		{name: "edge type mismatch", mod: func(g *Graph) { g.Edges[2].From.Port = "sender" },
			errs: []FieldError{{Field: "edges/e3", Code: CodeEdgeTypeMismatch, Param: "event,participant"}}},
		{name: "member join event input", mod: func(g *Graph) {
			g.Nodes[0].Config = json.RawMessage(srcJoin)
			g.Nodes[1].Config = json.RawMessage(strings.Replace(decCfg, `["message","sender"]`, `["member"]`, 1))
			g.Edges[2].From.Port = "member_join"
		}},
		{name: "config failure skips data input", mod: func(g *Graph) {
			g.Nodes[1].Config = json.RawMessage(`[]`)
			g.Edges[2].From.Port = "sender"
		}, errs: []FieldError{fe("nodes/d/config", nodes.CodeNotObject)}},
		{name: "config failure skips unconnected", mod: func(g *Graph) {
			g.Nodes[1].Config = json.RawMessage(`[]`)
			g.Edges = g.Edges[:2]
		}, errs: []FieldError{fe("nodes/d/config", nodes.CodeNotObject)}},
		{name: "cycle", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes,
				node("s1", nodes.KindStop, "终1", `{}`), node("s2", nodes.KindStop, "终2", `{}`))
			g.Edges = append(g.Edges, edge("e4", "s1", "out", "s2", "in"), edge("e5", "s2", "out", "s1", "in"))
		}, errs: []FieldError{fe("nodes/s1", CodeCycle), fe("nodes/s2", CodeCycle), fe("nodes/s1", CodeUnreachable), fe("nodes/s2", CodeUnreachable)}},
		{name: "unreachable and unconnected", mod: func(g *Graph) { g.Edges = []Edge{g.Edges[0], g.Edges[2]} },
			errs: []FieldError{fe("nodes/r", CodeUnreachable), fe("nodes/r/ports/in", CodeInputUnconnected)}},
		{name: "data line does not reach", mod: func(g *Graph) { g.Edges = g.Edges[1:] },
			errs: []FieldError{fe("nodes/d", CodeUnreachable), fe("nodes/r", CodeUnreachable), fe("nodes/d/ports/in", CodeInputUnconnected)}},
		{name: "event input unconnected", mod: func(g *Graph) { g.Edges = g.Edges[:2] },
			errs: []FieldError{fe("nodes/d/ports/event", CodeInputUnconnected)}},
		{name: "ref empty", mod: func(g *Graph) { g.Nodes[1].Ref = "" },
			errs: []FieldError{fe("nodes/d/ref", CodeRefInvalid)}},
		{name: "ref leading digit", mod: func(g *Graph) { g.Nodes[1].Ref = "1d" },
			errs: []FieldError{fe("nodes/d/ref", CodeRefInvalid)}},
		{name: "ref too long", mod: func(g *Graph) { g.Nodes[1].Ref = strings.Repeat("引", 33) },
			errs: []FieldError{fe("nodes/d/ref", CodeRefInvalid)}},
		{name: "ref chinese ok", mod: func(g *Graph) { g.Nodes[1].Ref = "判断_1" }},
		{name: "ref duplicate", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("s1", nodes.KindStop, "终1", `{}`), node("s2", nodes.KindStop, "终2", `{}`))
			g.Nodes[2].Ref, g.Nodes[3].Ref, g.Nodes[4].Ref = "d", "d", "d"
			g.Edges = append(g.Edges, edge("e4", "r", "out", "s1", "in"), edge("e5", "s1", "out", "s2", "in"))
		}, errs: []FieldError{fe("nodes/r/ref", CodeRefDuplicate), fe("nodes/s1/ref", CodeRefDuplicate), fe("nodes/s2/ref", CodeRefDuplicate)}},
		{name: "ref keyword", mod: func(g *Graph) { g.Nodes[2].Ref = "and" },
			errs: []FieldError{fe("nodes/r/ref", CodeRefReserved)}},
		{name: "ref builtin", mod: func(g *Graph) { g.Nodes[2].Ref = "len" },
			errs: []FieldError{fe("nodes/r/ref", CodeRefReserved)}},
		{name: "question id chars", mod: func(g *Graph) { g.Nodes[1].Config = json.RawMessage(choiceCfg("ad-kind", "a", "b")) },
			errs: []FieldError{fe("nodes/d/config/questions/0/name", nodes.CodeInvalidChars)}},
		{name: "option id chars", mod: func(g *Graph) { g.Nodes[1].Config = json.RawMessage(choiceCfg("k", "a", "1b", "c-d")) },
			errs: []FieldError{fe("nodes/d/config/questions/0/options/1/name", nodes.CodeInvalidChars), fe("nodes/d/config/questions/0/options/2/name", nodes.CodeInvalidChars)}},
		{name: "option id reserved", mod: func(g *Graph) { g.Nodes[1].Config = json.RawMessage(choiceCfg("k", "a", "uncertain")) },
			errs: []FieldError{fe("nodes/d/config/questions/0/options/1/name", CodeReserved)}},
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

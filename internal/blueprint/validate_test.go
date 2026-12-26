package blueprint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv/kvtest"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/nodes"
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
			node("r", nodes.KindRecordSink, "记录", `{"image_storage":"metadata"}`),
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
			for i := range nodes.MaxNodes {
				g.Nodes = append(g.Nodes, node(fmt.Sprintf("s%d", i), nodes.KindStop, fmt.Sprintf("s%d", i), `{}`))
			}
		}, errs: []FieldError{fe("graph", CodeTooManyNodes)}},
		{name: "source missing, no unreachable", mod: func(g *Graph) {
			g.Nodes = g.Nodes[1:]
			g.Edges = g.Edges[1:2]
		}, errs: []FieldError{fe("graph", CodeSourceMissing), fe("nodes/d/ports/in", CodeInputUnconnected), fe("nodes/d/ports/event", CodeInputUnconnected)}},
		{name: "record extra", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("r2", nodes.KindRecordSink, "记录2", `{"image_storage":"metadata"}`))
			g.Edges = append(g.Edges, edge("e4", "r", "out", "r2", "in"))
		}, errs: []FieldError{fe("nodes/r2", CodeRecordExtra)}},
		{name: "record extra three", mod: func(g *Graph) {
			g.Nodes = append(g.Nodes, node("r2", nodes.KindRecordSink, "记录2", `{"image_storage":"metadata"}`), node("r3", nodes.KindRecordSink, "记录3", `{"image_storage":"metadata"}`))
			g.Edges = append(g.Edges, edge("e4", "r", "out", "r2", "in"), edge("e5", "r2", "out", "r3", "in"))
		}, errs: []FieldError{fe("nodes/r2", CodeRecordExtra), fe("nodes/r3", CodeRecordExtra)}},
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
			g.Nodes = append(g.Nodes, node("r2", nodes.KindStop, "记录2", `{}`))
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
		{name: "ref run", mod: func(g *Graph) { g.Nodes[2].Ref = "run" },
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
	for _, code := range []string{"llm_upstream_disabled", "no_key", "no_models", "quota_zero", "template_disabled", "params_invalid", "params_protected", "params_not_in_preset"} {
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
			errs, warns, err := validate(context.Background(), g, 1, tc.chk)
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
		{nodes.KindRecordSink, `{"image_storage":"metadata","x":1}`, "x", nodes.CodeUnknownValue},
		{nodes.KindRecordSink, `{"image_storage":"metadata","label":"a"}`, "label", nodes.CodeNotApplicable},
		{nodes.KindAddLabels, `{"labels":["a","a"]}`, "labels/1", nodes.CodeDuplicate},
	}
	for _, tc := range cases {
		g := baseGraph()
		at := 1
		if tc.kind == nodes.KindRecordSink {
			at = 2
		}
		g.Nodes[at].Kind, g.Nodes[at].Config = tc.kind, json.RawMessage(tc.cfg)
		errs, _, err := validate(context.Background(), g, 1, fakeChecker{})
		if err != nil {
			t.Fatal(err)
		}
		want := FieldError{Field: "nodes/" + g.Nodes[at].ID + "/config/" + tc.field, Code: tc.code}
		if len(errs) == 0 || errs[0] != want {
			t.Errorf("%s: errs = %v, want first %v", tc.cfg, errs, want)
		}
	}
}

func TestValidateGraphCapsErrors(t *testing.T) {
	g := baseGraph()
	for i := range 60 {
		g.Edges = append(g.Edges, edge(fmt.Sprintf("x%d", i), "nope", "out", "nope", "in"),
			edge(fmt.Sprintf("y%d", i), "nope", "out", "nope", "in"))
	}
	errs, _, err := validate(context.Background(), g, 1, fakeChecker{})
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != MaxGraphErrors {
		t.Fatalf("len = %d", len(errs))
	}
}

func TestValidateGraphCheckerError(t *testing.T) {
	boom := errors.New("boom")
	_, _, err := validate(context.Background(), baseGraph(), 1, fakeChecker{err: boom})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func validate(ctx context.Context, g Graph, groupID int64, chk nodes.Checker) ([]FieldError, []Warning, error) {
	v, err := ValidateGraph(ctx, g, groupID, chk, allGranted(), false)
	return v.Errors, v.Warnings, err
}

func us1Graph(expr string) Graph {
	return Graph{
		Schema: 2,
		Nodes: []GraphNode{
			{ID: "source", Kind: nodes.KindEventSource, Ref: "src", Name: "消息源", Config: json.RawMessage(srcMsg)},
			{ID: "k3f9a2", Kind: nodes.KindDecision, Ref: "d1", Name: "金钱", Config: json.RawMessage(decCfg)},
			{ID: "p7c1x0", Kind: nodes.KindCondition, Ref: "c1", Name: "条件", Config: json.RawMessage(`{"expr":` + strconvQuote(expr) + `}`)},
			{ID: "q2m8d4", Kind: nodes.KindRecordSink, Ref: "r1", Name: "记录", Config: json.RawMessage(`{"image_storage":"metadata"}`)},
			{ID: "w5t3n9", Kind: nodes.KindStop, Ref: "s1", Name: "终结", Config: json.RawMessage(`{}`)},
		},
		Edges: []Edge{
			edge("e1", "source", "out", "k3f9a2", "in"),
			edge("e2", "source", "message", "k3f9a2", "event"),
			edge("e3", "k3f9a2", "out", "p7c1x0", "in"),
			edge("e4", "k3f9a2", "result", "p7c1x0", "d1"),
			edge("e5", "p7c1x0", "yes", "q2m8d4", "in"),
			edge("e6", "q2m8d4", "out", "w5t3n9", "in"),
		},
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var jevChecker = fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {Found: true, PresetFound: true, Protocol: "jev"}}}

func TestValidateConditionGraph(t *testing.T) {
	v, err := ValidateGraph(context.Background(), us1Graph("d1.money.prob >= 0.5"), 1, jevChecker, allGranted(), false)
	if err != nil || len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Fatalf("errs %+v warns %+v err %v", v.Errors, v.Warnings, err)
	}
	want := map[string]Condition{"p7c1x0": {Inputs: []ConditionInput{{Port: "d1", Node: "k3f9a2", Var: "result", Type: nodes.TypeDecision, From: 0, To: 8}}}}
	if !reflect.DeepEqual(v.RefInputs, want) {
		t.Errorf("conditions %+v", v.RefInputs)
	}
	if v.Scope["d1"].Fields["money"].Fields["prob"].Kind != "number" || v.Scope["src"].Fields["reply_sender"].Kind != "struct" || !v.Scope["src"].Fields["reply_sender"].Nullable || v.Scope["src"].Fields["sender"].Fields["id"].Kind != "number" || v.Scope["run"].Fields["at"].Kind != "number" || len(v.Scope) != 3 {
		t.Errorf("scope %+v", v.Scope)
	}

	g := us1Graph("d1.money.prob >= 0.5")
	g.Edges[3] = edge("e4", "source", "sender", "p7c1x0", "d1")
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if !reflect.DeepEqual(v.Errors, []FieldError{{Field: "edges/e4", Code: CodeEdgeRefMismatch, Param: "d1"}}) {
		t.Errorf("ref mismatch errs %+v", v.Errors)
	}

	g = us1Graph("src.reply_sender != nil")
	g.Edges[3] = edge("e4", "source", "sender", "p7c1x0", "src.reply_sender")
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if !reflect.DeepEqual(v.Errors, []FieldError{{Field: "edges/e4", Code: CodeEdgeRefMismatch, Param: "src.reply_sender"}}) {
		t.Errorf("src ref mismatch errs %+v", v.Errors)
	}

	g = us1Graph("d1.money.prob >= 0.5 and d3.x.prob > 0.1")
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 1 || v.Errors[0].Field != "nodes/p7c1x0/config/expr" || v.Errors[0].Code != "expr_unknown_name" || v.Errors[0].Param != "d3" || *v.Errors[0].From != 25 {
		t.Errorf("unknown root errs %+v", v.Errors)
	}
	if len(v.RefInputs["p7c1x0"].Inputs) != 1 {
		t.Errorf("unknown root conditions %+v", v.RefInputs)
	}

	g = us1Graph("d1.mony.prob >= 0.5")
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 1 || v.Errors[0].Code != "expr_unknown_field" || v.Errors[0].Param != "mony" || *v.Errors[0].From != 3 || *v.Errors[0].To != 7 {
		t.Errorf("unknown field errs %+v", v.Errors)
	}

	v, _ = ValidateGraph(context.Background(), us1Graph("d1.mony.prob >= 50"), 1, fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {}}}, allGranted(), false)
	if !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/k3f9a2/config/llm_upstream", Code: CodeLLMUpstreamNotFound}}) {
		t.Errorf("upstream missing errs %+v", v.Errors)
	}
	v, _ = ValidateGraph(context.Background(), us1Graph("d1.mony.prob >= 0.5"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || v.Scope["d1"].Kind != "any" {
		t.Errorf("nil checker errs %+v scope %+v", v.Errors, v.Scope)
	}

	v, _ = ValidateGraph(context.Background(), us1Graph("d1.money.prob >= 50"), 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 1 || v.Warnings[0].Location != "nodes/p7c1x0/config/expr" || v.Warnings[0].Code != "expr_out_of_range" || v.Warnings[0].From == nil {
		t.Errorf("out of range errs %+v warns %+v", v.Errors, v.Warnings)
	}

	g = us1Graph("d1.money.prob >=")
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 1 || v.Errors[0].Code != "expr_syntax" || v.Errors[0].From == nil {
		t.Errorf("syntax errs %+v", v.Errors)
	}
	if _, ok := v.RefInputs["p7c1x0"]; ok {
		t.Errorf("syntax conditions %+v", v.RefInputs)
	}

	g = us1Graph("d1.money.prob >= 0.5")
	g.Edges = g.Edges[:3]
	g.Edges = append(g.Edges, edge("e5", "p7c1x0", "yes", "q2m8d4", "in"), edge("e6", "q2m8d4", "out", "w5t3n9", "in"))
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/p7c1x0/ports/d1", Code: CodeInputUnconnected}}) {
		t.Errorf("unconnected errs %+v", v.Errors)
	}

	for _, expr := range []string{"true", "false", "src != nil", "run.at > 0", "int(run.at) % 86400 < 3600"} {
		v, _ = ValidateGraph(context.Background(), func() Graph { g := us1Graph(expr); g.Edges = append(g.Edges[:3], g.Edges[4:]...); return g }(), 1, jevChecker, allGranted(), false)
		if len(v.Errors) != 0 || len(v.RefInputs["p7c1x0"].Inputs) != 0 {
			t.Errorf("%s: errs %+v conds %+v", expr, v.Errors, v.RefInputs)
		}
	}

	v, _ = ValidateGraph(context.Background(), Graph{Schema: 1}, 1, nil, allGranted(), false)
	if v.RefInputs == nil || v.Scope == nil || len(v.Errors) != 1 {
		t.Errorf("schema: %+v", v)
	}
}

func TestValidateGraphExprCodes(t *testing.T) {
	loc := "nodes/p7c1x0/config/expr"
	long := strings.Repeat("d1.money.prob >= 0.5 or ", 42) + "true"
	cases := []struct {
		name  string
		mod   func(g *Graph)
		errs  []FieldError
		warns []Warning
	}{
		{name: "required", mod: setExpr(""), errs: []FieldError{{Field: loc, Code: nodes.CodeRequired}}},
		{name: "syntax", mod: setExpr("d1.money.prob >="), errs: []FieldError{{Field: loc, Code: "expr_syntax", From: new(15), To: new(16)}}},
		{name: "unknown name builtin", mod: setExpr("now() != nil and d1.money.prob > 0"), errs: []FieldError{{Field: loc, Code: "expr_unknown_name", From: new(0), To: new(3), Param: "now"}}},
		{name: "unknown name root", mod: setExpr("d1.money.prob > 0 and d3.x.prob > 0"), errs: []FieldError{{Field: loc, Code: "expr_unknown_name", From: new(22), To: new(24), Param: "d3"}}},
		{name: "unknown field", mod: setExpr("d1.mony.prob >= 0.5"), errs: []FieldError{{Field: loc, Code: "expr_unknown_field", From: new(3), To: new(7), Param: "mony"}}},
		{name: "type mismatch", mod: setExpr("d1.money.answer == 1"), errs: []FieldError{{Field: loc, Code: "expr_type_mismatch", From: new(16), To: new(18)}}},
		{name: "not bool", mod: setExpr("d1.money.prob"), errs: []FieldError{{Field: loc, Code: "expr_not_bool", From: new(0), To: new(13)}}},
		{name: "value not allowed", mod: setExpr(`d1.money.answer == "uncertain"`), errs: []FieldError{{Field: loc, Code: "expr_value_not_allowed", From: new(19), To: new(30), Param: "uncertain", Detail: "yes,no"}}},
		{name: "9 only nil", mod: func(g *Graph) {
			setExpr(`d1.money.prob > 0 and src.sender == "x"`)(g)
			g.Edges = append(g.Edges, edge("e7", "source", "sender", "p7c1x0", "src.sender"))
		}, errs: []FieldError{{Field: loc, Code: "expr_type_mismatch", From: new(33), To: new(35)}}},
		{name: "optional chain", mod: setExpr(`d1?.money?.answer == "yes"`), errs: []FieldError{{Field: loc, Code: "expr_optional_chain", From: new(0), To: new(17)}}},
		{name: "too long", mod: setExpr(long), errs: []FieldError{{Field: loc, Code: "expr_too_long", From: new(0), To: new(len(long))}}},
		{name: "too complex nested predicate", mod: setExpr("count([1, 2], count([1, 2], # > 0) == 2) == 2 and d1.money.prob > 0"), errs: []FieldError{{Field: loc, Code: "expr_too_complex", From: new(28), To: new(33)}}},
		{name: "syntax skips data input edge and unconnected", mod: func(g *Graph) {
			setExpr("d1.money.prob >= and")(g)
			g.Edges = append(g.Edges, edge("e7", "source", "sender", "p7c1x0", "d1"), edge("e8", "source", "sender", "p7c1x0", "zz"))
		}, errs: []FieldError{{Field: loc, Code: "expr_syntax", From: new(17), To: new(20)}}},
		{name: "syntax still checks exec edges", mod: func(g *Graph) {
			setExpr("d1.money.prob >=")(g)
			g.Edges = append(g.Edges, edge("e7", "source", "out", "p7c1x0", "in"))
		}, errs: []FieldError{{Field: loc, Code: "expr_syntax", From: new(15), To: new(16)}, {Field: "edges/e7", Code: CodeOutputTaken}}},
		{name: "ref removed leaves edge", mod: setExpr("true"), errs: []FieldError{{Field: "edges/e4", Code: CodeEdgeEndpointInvalid}}},
		{name: "event changed leaves var edge", mod: func(g *Graph) {
			setExpr("d1.money.prob > 0 and src.reply_sender != nil")(g)
			g.Edges = append(g.Edges, edge("e7", "source", "reply_sender", "p7c1x0", "src.reply_sender"))
			g.Nodes[0].Config = json.RawMessage(srcJoin)
			g.Nodes[1].Config = json.RawMessage(strings.Replace(decCfg, `["message","sender"]`, `["member"]`, 1))
			g.Edges[1].From.Port = "member_join"
		}, errs: []FieldError{{Field: "edges/e7", Code: CodeEdgeEndpointInvalid}, {Field: loc, Code: "expr_unknown_field", From: new(26), To: new(38), Param: "reply_sender"}}},
		{name: "out of range", mod: setExpr("d1.money.prob >= 50"), warns: []Warning{{Location: loc, Code: "expr_out_of_range", From: new(17), To: new(19)}}},
		{name: "in range", mod: setExpr("d1.money.prob >= 0.5")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := us1Graph("true")
			tc.mod(&g)
			v, err := ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(v.Errors, tc.errs) {
				t.Errorf("errs = %s, want %s", dump(v.Errors), dump(tc.errs))
			}
			if !reflect.DeepEqual(v.Warnings, tc.warns) {
				t.Errorf("warns = %s, want %s", dump(v.Warnings), dump(tc.warns))
			}
		})
	}
}

func srcCondGraph(srcCfg, expr string, vars ...string) Graph {
	g := Graph{
		Schema: 2,
		Nodes: []GraphNode{
			{ID: "source", Kind: nodes.KindEventSource, Ref: "src", Name: "消息源", Config: json.RawMessage(srcCfg)},
			{ID: "c", Kind: nodes.KindCondition, Ref: "c1", Name: "条件", Config: json.RawMessage(`{"expr":` + strconvQuote(expr) + `}`)},
		},
		Edges: []Edge{edge("e0", "source", "out", "c", "in")},
	}
	for i, v := range vars {
		g.Edges = append(g.Edges, edge("v"+strconv.Itoa(i), "source", v, "c", "src."+v))
	}
	return g
}

func TestValidateSourceFields(t *testing.T) {
	ctx := context.Background()
	v, _ := ValidateGraph(ctx, srcCondGraph(srcMsg, "src.reply_sender.is_bot", "reply_sender"), 1, nil, allGranted(), false)
	want := []Warning{{Location: "nodes/c/config/expr", Code: condexpr.CodeMaybeNil, From: new(0), To: new(23), Param: "src.reply_sender"}}
	if len(v.Errors) != 0 || !reflect.DeepEqual(v.Warnings, want) {
		t.Errorf("maybe nil: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	v, _ = ValidateGraph(ctx, srcCondGraph(srcMsg, "src.reply_sender != nil and src.reply_sender.is_bot", "reply_sender"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("nil checked: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}

	adminsOff := strings.Replace(srcMsg, `"admins":true`, `"admins":false`, 1)
	v, _ = ValidateGraph(ctx, srcCondGraph(adminsOff, "src.sender.is_bot", "sender"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 1 || v.Warnings[0].Code != condexpr.CodeMaybeNil || v.Warnings[0].Param != "src.sender" {
		t.Errorf("admins off: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	v, _ = ValidateGraph(ctx, srcCondGraph(srcMsg, "src.sender.is_bot", "sender"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("admins on: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}

	v, _ = ValidateGraph(ctx, srcCondGraph(srcMsg, "src.reply_sender != nil", "reply_sender"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("4.5 graph: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}

	for ev, cfg := range map[string]string{nodes.EventMessage: srcMsg, nodes.EventMemberJoin: srcJoin} {
		for _, ev := range nodes.Events[ev].Vars {
			for _, f := range nodes.FieldTable[ev.Type] {
				expr := "src." + ev.Name + "." + f.Name + " != nil"
				v, _ := ValidateGraph(ctx, srcCondGraph(cfg, expr, ev.Name), 1, nil, allGranted(), false)
				if len(v.Errors) != 0 {
					t.Errorf("%s: %s", expr, dump(v.Errors))
				}
			}
		}
	}
}

func setExpr(expr string) func(*Graph) {
	return func(g *Graph) { g.Nodes[2].Config = json.RawMessage(`{"expr":` + strconvQuote(expr) + `}`) }
}

func dump(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func maybeNilGraph(expr string) Graph {
	g := us1Graph("d1.money.prob >= 0.5")
	g.Nodes = append(g.Nodes,
		GraphNode{ID: "d2id", Kind: nodes.KindDecision, Ref: "d2", Name: "复核", Config: json.RawMessage(decCfg)},
		GraphNode{ID: "c2id", Kind: nodes.KindCondition, Ref: "c2", Name: "条件2", Config: json.RawMessage(`{"expr":` + strconvQuote(expr) + `}`)},
	)
	g.Edges[4] = edge("e5", "p7c1x0", "yes", "c2id", "in")
	g.Edges = append(g.Edges,
		edge("e7", "p7c1x0", "no", "d2id", "in"),
		edge("e8", "source", "message", "d2id", "event"),
		edge("e9", "c2id", "yes", "q2m8d4", "in"),
		edge("m1", "d2id", "result", "c2id", "d2"),
	)
	return g
}

func TestValidateMaybeNil(t *testing.T) {
	v, err := ValidateGraph(context.Background(), maybeNilGraph(`d2.money.answer == "yes"`), 1, jevChecker, allGranted(), false)
	if err != nil || len(v.Errors) != 0 || !reflect.DeepEqual(v.Warnings, []Warning{{Location: "edges/m1", Code: CodeMaybeNil}}) {
		t.Fatalf("errs %+v warns %+v err %v", v.Errors, v.Warnings, err)
	}
	v, _ = ValidateGraph(context.Background(), maybeNilGraph(`d2 != nil and d2.money.answer == "yes"`), 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Fatalf("nil checked: errs %+v warns %+v", v.Errors, v.Warnings)
	}
	g := maybeNilGraph(`d2.money.answer == "yes"`)
	g.Nodes = append(g.Nodes, GraphNode{ID: "lost", Kind: nodes.KindStop, Ref: "s9", Name: "孤立", Config: json.RawMessage(`{}`)})
	v, _ = ValidateGraph(context.Background(), g, 1, jevChecker, allGranted(), false)
	if len(v.Errors) == 0 || len(v.Warnings) != 0 {
		t.Fatalf("structural error: errs %+v warns %+v", v.Errors, v.Warnings)
	}
	v, _ = ValidateGraph(context.Background(), us1Graph("d1.money.prob >= 0.5"), 1, jevChecker, allGranted(), false)
	if len(v.Warnings) != 0 {
		t.Fatalf("on every path: warns %+v", v.Warnings)
	}
}

func actionGraph(kind, cfg string) Graph {
	return Graph{
		Schema: 2,
		Nodes: []GraphNode{
			{ID: "source", Kind: nodes.KindEventSource, Ref: "src", Name: "消息源", Config: json.RawMessage(srcMsg)},
			{ID: "act1", Kind: kind, Ref: "a1", Name: "处理", Config: json.RawMessage(cfg)},
		},
		Edges: []Edge{edge("e1", "source", "out", "act1", "in")},
	}
}

func TestValidateActionNodes(t *testing.T) {
	ctx := context.Background()
	for kind, port := range map[string]string{nodes.KindDeleteMessage: "message", nodes.KindKick: "participant", nodes.KindBan: "participant", nodes.KindMute: "participant"} {
		cfg := `{}`
		if kind == nodes.KindMute {
			cfg = `{"seconds":3600}`
		}
		g := actionGraph(kind, cfg)
		from := "sender"
		if port == "message" {
			from = "message"
		}
		g.Edges = append(g.Edges, edge("e2", "source", from, "act1", port))
		if v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); err != nil || len(v.Errors) != 0 {
			t.Errorf("%s: errs %+v err %v", kind, v.Errors, err)
		}
		g.Edges = g.Edges[:1]
		if v, _ := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/ports/" + port, Code: CodeInputUnconnected}}) {
			t.Errorf("%s unconnected: %+v", kind, v.Errors)
		}
	}

	g := actionGraph(nodes.KindKick, `{}`)
	g.Edges = append(g.Edges, edge("e2", "source", "message", "act1", "participant"))
	if v, _ := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); len(v.Errors) != 1 || v.Errors[0].Field != "edges/e2" || v.Errors[0].Code != CodeEdgeTypeMismatch {
		t.Errorf("type mismatch: %+v", v.Errors)
	}

	for _, s := range []string{"-1", "31622401"} {
		g := actionGraph(nodes.KindMute, `{"seconds":`+s+`}`)
		g.Edges = append(g.Edges, edge("e2", "source", "sender", "act1", "participant"))
		if v, _ := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/config/seconds", Code: nodes.CodeOutOfRange}}) {
			t.Errorf("seconds %s: %+v", s, v.Errors)
		}
	}

	g = us1Graph("d1.money.prob >= 0.5 and a1 != nil")
	g.Nodes = append(g.Nodes, GraphNode{ID: "act1", Kind: nodes.KindKick, Ref: "a1", Name: "踢出", Config: json.RawMessage(`{}`)})
	g.Edges = append(g.Edges, edge("e7", "p7c1x0", "no", "act1", "in"), edge("e8", "source", "sender", "act1", "participant"))
	v, _ := ValidateGraph(ctx, g, 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 1 || v.Errors[0].Code != "expr_unknown_name" || v.Errors[0].Param != "a1" {
		t.Errorf("a1 ref: %+v", v.Errors)
	}
}

func sendCfgJSON(text string) string {
	return `{"text":` + strconvQuote(text) + `,"mention_admins":false,"mentions":[],"delete_after":0}`
}

func sendGraph(text string, vars ...string) Graph {
	g := actionGraph(nodes.KindSendMessage, sendCfgJSON(text))
	for i, v := range vars {
		g.Edges = append(g.Edges, edge("v"+strconv.Itoa(i), "source", v, "act1", "src."+v))
	}
	return g
}

func TestValidateSendMessage(t *testing.T) {
	ctx := context.Background()
	v, _ := ValidateGraph(ctx, sendGraph("{{ src.sender.name }} 的消息已删除", "sender"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("optional ports: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	if in := v.RefInputs["act1"].Inputs; len(in) != 1 || in[0].Port != "src.sender" || in[0].Var != "sender" || in[0].From != 3 {
		t.Errorf("ref inputs %s", dump(v.RefInputs))
	}

	g := us1Graph("d1.money.prob >= 0.5")
	g.Nodes = append(g.Nodes, GraphNode{ID: "act1", Kind: nodes.KindSendMessage, Ref: "a1", Name: "提醒", Config: json.RawMessage(sendCfgJSON("{{ d1.money.answer }}"))})
	g.Edges = append(g.Edges, edge("e7", "p7c1x0", "no", "act1", "in"))
	v, _ = ValidateGraph(ctx, g, 1, jevChecker, allGranted(), false)
	if !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/ports/d1", Code: CodeInputUnconnected}}) {
		t.Errorf("unconnected: %s", dump(v.Errors))
	}

	g = actionGraph(nodes.KindSendMessage, sendCfgJSON("{{ src.sender.name }}"))
	g.Edges = append(g.Edges, edge("v0", "source", "reply_sender", "act1", "src.sender"))
	v, _ = ValidateGraph(ctx, g, 1, nil, allGranted(), false)
	if len(v.Errors) != 1 || v.Errors[0].Field != "edges/v0" || v.Errors[0].Code != CodeEdgeRefMismatch {
		t.Errorf("ref mismatch: %s", dump(v.Errors))
	}

	v, _ = ValidateGraph(ctx, sendGraph("ab {{ src.sender }}", "sender"), 1, nil, allGranted(), false)
	want := []FieldError{{Field: "nodes/act1/config/text", Code: condexpr.CodeTplNeedField, From: new(6), To: new(16), Param: "src.sender"}}
	if !reflect.DeepEqual(v.Errors, want) {
		t.Errorf("need field: %s", dump(v.Errors))
	}

	g = actionGraph(nodes.KindSendMessage, sendCfgJSON("{{ src.sender.name >= }}"))
	v, _ = ValidateGraph(ctx, g, 1, nil, allGranted(), false)
	if len(v.Errors) != 1 || v.Errors[0].Field != "nodes/act1/config/text" || v.Errors[0].Code != condexpr.CodeSyntax || v.Errors[0].From == nil {
		t.Errorf("syntax: %s", dump(v.Errors))
	}

	g = maybeNilGraph(`d2.money.answer == "yes"`)
	g.Nodes = append(g.Nodes, GraphNode{ID: "act1", Kind: nodes.KindSendMessage, Ref: "a1", Name: "提醒", Config: json.RawMessage(sendCfgJSON("{{ d2.money.answer }}"))})
	g.Edges = append(g.Edges, edge("e10", "c2id", "no", "act1", "in"), edge("m2", "d2id", "result", "act1", "d2"))
	v, _ = ValidateGraph(ctx, g, 1, jevChecker, allGranted(), false)
	if len(v.Errors) != 0 || !reflect.DeepEqual(v.Warnings, []Warning{{Location: "edges/m1", Code: CodeMaybeNil}}) {
		t.Errorf("maybe nil: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}

	v, _ = ValidateGraph(ctx, sendGraph("{{ src.reply_sender.name }}", "reply_sender"), 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("reply_sender: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}

	g = sendGraph("  ")
	v, _ = ValidateGraph(ctx, g, 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || !reflect.DeepEqual(v.Warnings, []Warning{{Location: "nodes/act1/config/text", Code: CodeMessageEmpty}}) {
		t.Errorf("empty: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	g.Edges = append(g.Edges, edge("e2", "source", "sender", "act1", nodes.PortMention))
	v, _ = ValidateGraph(ctx, g, 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("mention connected: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	g = actionGraph(nodes.KindSendMessage, `{"text":"","mention_admins":true,"mentions":[],"delete_after":0}`)
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("mention admins: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	g = actionGraph(nodes.KindSendMessage, `{"text":"","mention_admins":false,"mentions":[{"id":1}],"delete_after":169201}`)
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/config/delete_after", Code: nodes.CodeOutOfRange}}) {
		t.Errorf("delete_after: %s", dump(v.Errors))
	}

	g = sendGraph("x")
	g.Edges = append(g.Edges, edge("e3", "source", "message", "act1", nodes.PortReply))
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); len(v.Errors) != 0 {
		t.Errorf("reply: %s", dump(v.Errors))
	}
}

func TestValidateDMAdmins(t *testing.T) {
	ctx := context.Background()
	g := actionGraph(nodes.KindDMAdmins, `{"to":"selected","selected":[],"text":""}`)
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/config/selected", Code: nodes.CodeRequired}}) {
		t.Errorf("required: %s", dump(v.Errors))
	}
	g = actionGraph(nodes.KindDMAdmins, `{"to":"owner","selected":[5001],"text":""}`)
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/config/selected", Code: nodes.CodeNotApplicable}}) {
		t.Errorf("not applicable: %s", dump(v.Errors))
	}

	g = actionGraph(nodes.KindDMAdmins, `{"to":"owner","selected":[],"text":"{{ src.sender.name }} 可疑"}`)
	g.Edges = append(g.Edges, edge("v0", "source", "sender", "act1", "src.sender"))
	v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("about unconnected: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
	if in := v.RefInputs["act1"].Inputs; len(in) != 1 || in[0].Port != "src.sender" || in[0].Var != "sender" {
		t.Errorf("ref inputs %s", dump(v.RefInputs))
	}
	g.Edges = append(g.Edges, edge("e3", "source", "message", "act1", nodes.PortAbout))
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); len(v.Errors) != 0 {
		t.Errorf("about: %s", dump(v.Errors))
	}

	g = actionGraph(nodes.KindDMAdmins, `{"to":"owner","selected":[],"text":"ab {{ src.sender }}"}`)
	g.Edges = append(g.Edges, edge("v0", "source", "sender", "act1", "src.sender"))
	want := []FieldError{{Field: "nodes/act1/config/text", Code: condexpr.CodeTplNeedField, From: new(6), To: new(16), Param: "src.sender"}}
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); !reflect.DeepEqual(v.Errors, want) {
		t.Errorf("template check: %s", dump(v.Errors))
	}

	g = actionGraph(nodes.KindDMAdmins, `{"to":"owner","selected":[],"text":""}`)
	if v, _ := ValidateGraph(ctx, g, 1, nil, allGranted(), false); len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Errorf("empty text: errs %s warns %s", dump(v.Errors), dump(v.Warnings))
	}
}

func TestValidateJoinRequest(t *testing.T) {
	ctx := context.Background()
	srcJR := `{"event":"join_request"}`
	decJR := `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["member","join_request"],"questions":[{"name":"spam","type":"yes_no","instructions":"x","options":[]}]}`
	g := Graph{
		Schema: 2,
		Nodes: []GraphNode{
			{ID: "source", Kind: nodes.KindEventSource, Ref: "src", Name: "消息源", Config: json.RawMessage(srcJR)},
			{ID: "d", Kind: nodes.KindDecision, Ref: "d1", Name: "决策", Config: json.RawMessage(decJR)},
			{ID: "dm", Kind: nodes.KindDMAdmins, Ref: "a2", Name: "私聊", Config: json.RawMessage(`{"to":"owner","selected":[],"text":"{{ src.applicant.name }}"}`)},
			{ID: "ok", Kind: nodes.KindApproveJoinRequest, Ref: "a1", Name: "批准", Config: json.RawMessage(`{}`)},
		},
		Edges: []Edge{
			edge("e1", "source", "out", "d", "in"), edge("e2", "source", "join_request", "d", "event"),
			edge("e3", "d", "out", "dm", "in"), edge("e4", "source", "join_request", "dm", nodes.PortAbout),
			edge("e5", "source", "applicant", "dm", "src.applicant"),
			edge("e6", "dm", "out", "ok", "in"), edge("e7", "source", "join_request", "ok", "join_request"),
		},
	}
	if v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); err != nil || len(v.Errors) != 0 {
		t.Fatalf("join request graph: %s %v", dump(v.Errors), err)
	}

	for _, kind := range []string{nodes.KindApproveJoinRequest, nodes.KindDeclineJoinRequest} {
		g := actionGraph(kind, `{}`)
		if v, _ := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); !reflect.DeepEqual(v.Errors, []FieldError{{Field: "nodes/act1/ports/join_request", Code: CodeInputUnconnected}}) {
			t.Errorf("%s on message source: %s", kind, dump(v.Errors))
		}
	}

	g = actionGraph(nodes.KindDeclineJoinRequest, `{}`)
	g.Nodes[0].Config = json.RawMessage(`{"event":"join_request","exclude":{"bots":true}}`)
	if v, _ := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false); len(v.Errors) == 0 || v.Errors[0] != (FieldError{Field: "nodes/source/config/exclude", Code: nodes.CodeNotApplicable}) {
		t.Errorf("exclude: %s", dump(v.Errors))
	}
}

func TestValidateNotGranted(t *testing.T) {
	ctx := context.Background()
	for _, it := range []grants.Item{grants.References, grants.PublicPages, grants.Images, grants.PersonalChannel} {
		g := baseGraph()
		g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", srcAllOn)
		v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, withGrant(allGranted(), it, false), false)
		if err != nil {
			t.Fatal(err)
		}
		var got []Warning
		for _, w := range v.Warnings {
			if w.Code == CodeNotGranted {
				got = append(got, w)
			}
		}
		want := []Warning{{Location: "nodes/src/config/" + string(it), Code: CodeNotGranted, Param: string(it)}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v", it, got)
		}
		v, _ = ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false)
		for _, w := range v.Warnings {
			if w.Code == CodeNotGranted {
				t.Errorf("%s granted: %+v", it, w)
			}
		}
	}
}

func TestValidatePublicPagesInactive(t *testing.T) {
	ctx := context.Background()
	src := func(refs, pages bool) string {
		return fmt.Sprintf(`{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"references":%v,"public_pages":%v}`, refs, pages)
	}
	inactive := func(v Validation) []Warning {
		var got []Warning
		for _, w := range v.Warnings {
			if w.Code == CodePublicPagesInactive {
				got = append(got, w)
			}
		}
		return got
	}
	for _, c := range []struct {
		refs, pages, want bool
	}{{false, true, true}, {true, true, false}, {false, false, false}, {true, false, false}} {
		g := baseGraph()
		g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", src(c.refs, c.pages))
		v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false)
		if err != nil {
			t.Fatal(err)
		}
		got := inactive(v)
		if !c.want && len(got) != 0 {
			t.Errorf("references %v public_pages %v: %+v", c.refs, c.pages, got)
		}
		if c.want && !reflect.DeepEqual(got, []Warning{{Location: "nodes/src/config/public_pages", Code: CodePublicPagesInactive}}) {
			t.Errorf("references %v public_pages %v: %+v", c.refs, c.pages, got)
		}
	}

	g := baseGraph()
	g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", src(false, true))
	gs := withGrant(allGranted(), grants.PublicPages, false)
	off, _ := TurnOff(g, gs)
	v, err := ValidateGraph(ctx, off, 1, fakeChecker{}, gs, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := inactive(v); len(got) != 0 {
		t.Errorf("after turning off: %+v", got)
	}
}

func TestValidateImagesNotAllowed(t *testing.T) {
	srcImages := `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"images":true}`
	noImages := fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {Found: true, PresetFound: true}}}
	withImages := fakeChecker{byID: map[int64]llmupstreams.NodeCheck{3: {Found: true, PresetFound: true, AllowImages: true}}}
	has := func(ws []Warning) bool {
		for _, w := range ws {
			if w.Code == llmupstreams.ReasonImagesNotAllowed {
				if w.Location != "nodes/d/config/llm_upstream" {
					t.Errorf("location %q", w.Location)
				}
				return true
			}
		}
		return false
	}
	g := baseGraph()
	g.Nodes[0].Config = json.RawMessage(srcImages)
	for _, tc := range []struct {
		name string
		g    Graph
		chk  fakeChecker
		gs   grants.Set
		want bool
	}{
		{"on granted", g, noImages, allGranted(), true},
		{"on not granted", g, noImages, grants.Set{}, true},
		{"on allowed", g, withImages, allGranted(), false},
		{"off", baseGraph(), noImages, allGranted(), false},
	} {
		v, err := ValidateGraph(context.Background(), tc.g, 1, tc.chk, tc.gs, false)
		if err != nil || has(v.Warnings) != tc.want {
			t.Errorf("%s: warns %s err %v", tc.name, dump(v.Warnings), err)
		}
	}
	off, _ := TurnOff(g, grants.Set{})
	v, err := ValidateGraph(context.Background(), off, 1, noImages, grants.Set{}, false)
	if err != nil || has(v.Warnings) {
		t.Errorf("turned off: warns %s err %v", dump(v.Warnings), err)
	}
}

func TestValidateLabelsNotKept(t *testing.T) {
	ctx := context.Background()
	kept := func(v Validation) []Warning {
		var got []Warning
		for _, w := range v.Warnings {
			if w.Code == CodeLabelsNotKept {
				got = append(got, w)
			}
		}
		return got
	}
	g := baseGraph()
	g.Nodes = append(g.Nodes, node("l1", nodes.KindAddLabels, "标签1", `{"labels":["ad"]}`), node("l2", nodes.KindAddLabels, "标签2", `{"labels":["link"]}`))
	g.Edges = append(g.Edges, edge("e4", "r", "out", "l1", "in"), edge("e5", "l1", "out", "l2", "in"))
	v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false)
	if err != nil || len(v.Errors) != 0 {
		t.Fatalf("errs %v %v", v.Errors, err)
	}
	if got := kept(v); len(got) != 0 {
		t.Fatalf("with record sink: %+v", got)
	}
	g.Nodes = append(g.Nodes[:2], g.Nodes[3:]...)
	g.Edges = []Edge{g.Edges[0], g.Edges[2], edge("e2", "d", "out", "l1", "in"), g.Edges[4]}
	v, err = ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false)
	if err != nil || len(v.Errors) != 0 {
		t.Fatalf("errs %v %v", v.Errors, err)
	}
	want := []Warning{{Location: "nodes/l1", Code: CodeLabelsNotKept}, {Location: "nodes/l2", Code: CodeLabelsNotKept}}
	if got := kept(v); !reflect.DeepEqual(got, want) {
		t.Fatalf("without record sink: %+v", got)
	}
}

func TestValidateImageStorage(t *testing.T) {
	ctx := context.Background()
	srcImages := `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"images":true}`
	pick := func(v Validation, code string) []Warning {
		var got []Warning
		for _, w := range v.Warnings {
			if w.Code == code {
				got = append(got, w)
			}
		}
		return got
	}
	stored := func(src string) Graph {
		g := baseGraph()
		g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", src)
		g.Nodes[2] = node("r", nodes.KindRecordSink, "记录", `{"image_storage":"stored"}`)
		return g
	}
	inactive := []Warning{{Location: "nodes/r/config/image_storage", Code: CodeImageStorageInactive}}
	notGranted := []Warning{{Location: "nodes/r/config/image_storage", Code: CodeNotGranted, Param: "image_storage"}}

	v, err := ValidateGraph(ctx, stored(srcImages), 1, fakeChecker{}, withGrant(allGranted(), grants.ImageStorage, false), false)
	if err != nil {
		t.Fatal(err)
	}
	if got := pick(v, CodeNotGranted); !reflect.DeepEqual(got, notGranted) {
		t.Errorf("not granted: %+v", got)
	}
	if got := pick(v, CodeImageStorageInactive); len(got) != 0 {
		t.Errorf("images on: %+v", got)
	}
	v, _ = ValidateGraph(ctx, stored(srcImages), 1, fakeChecker{}, allGranted(), false)
	if got := pick(v, CodeNotGranted); len(got) != 0 {
		t.Errorf("granted: %+v", got)
	}

	join := stored(srcJoin)
	join.Nodes[1].Config = json.RawMessage(`{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["member"],"questions":[{"name":"spam","type":"yes_no","instructions":"x","options":[]}]}`)
	join.Edges[2] = edge("e3", "src", nodes.VarMemberJoin, "d", "event")
	for name, g := range map[string]Graph{"images off": stored(srcMsg), "join": join} {
		v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), false)
		if err != nil || len(v.Errors) != 0 {
			t.Fatalf("%s: %v %v", name, v.Errors, err)
		}
		if got := pick(v, CodeImageStorageInactive); !reflect.DeepEqual(got, inactive) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	v, _ = ValidateGraph(ctx, baseGraph(), 1, fakeChecker{}, allGranted(), false)
	if got := pick(v, CodeImageStorageInactive); len(got) != 0 {
		t.Errorf("metadata: %+v", got)
	}

	gs := withGrant(allGranted(), grants.Images, false)
	off, _ := TurnOff(stored(srcImages), gs)
	v, _ = ValidateGraph(ctx, off, 1, fakeChecker{}, gs, false)
	if got := pick(v, CodeImageStorageInactive); !reflect.DeepEqual(got, inactive) {
		t.Errorf("after turning images off: %+v", got)
	}
}

func TestValidateNodeDescription(t *testing.T) {
	g := baseGraph()
	g.Nodes[0].Description = strings.Repeat("长", nodes.MaxNodeDescription+1)
	g.Nodes[1].Description = "a\nb"
	g.Nodes[2].Description = "  简介  "
	errs, _, err := validate(context.Background(), g, 1, fakeChecker{})
	if err != nil {
		t.Fatal(err)
	}
	want := []FieldError{
		{Field: "nodes/src/description", Code: nodes.CodeTooLong},
		{Field: "nodes/d/description", Code: nodes.CodeInvalidChars},
	}
	if !reflect.DeepEqual(errs, want) {
		t.Fatalf("errs = %+v", errs)
	}
}

func kvGraph(write, read, expr string) Graph {
	cfg := func(cmd string) string {
		c := kvtest.Config(cmd)
		c["max_wait"] = 10
		b, _ := json.Marshal(c)
		return string(b)
	}
	return Graph{
		Schema: 2,
		Nodes: []GraphNode{
			node("src", nodes.KindEventSource, "消息源", srcMsg),
			{ID: "w", Kind: nodes.KindKVWrite, Ref: "kvdb1", Name: "写", Config: json.RawMessage(cfg(write))},
			{ID: "g", Kind: nodes.KindKVRead, Ref: "kvdb2", Name: "读", Config: json.RawMessage(cfg(read))},
			{ID: "c", Kind: nodes.KindCondition, Ref: "c1", Name: "条件", Config: json.RawMessage(`{"expr":` + strconvQuote(expr) + `}`)},
		},
		Edges: []Edge{
			edge("e1", "src", "out", "w", "in"), edge("e2", "w", "out", "g", "in"), edge("e3", "g", "out", "c", "in"),
			edge("e4", "src", "sender", "w", "src.sender"), edge("e5", "src", "sender", "g", "src.sender"),
			edge("e6", "g", "result", "c", "kvdb2"),
		},
	}
}

func TestValidateKVNodes(t *testing.T) {
	ctx := context.Background()
	run := func(g Graph, disabled bool) Validation {
		t.Helper()
		v, err := ValidateGraph(ctx, g, 1, fakeChecker{}, allGranted(), disabled)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	codes := func(ws []Warning, code string) []string {
		var out []string
		for _, w := range ws {
			if w.Code == code {
				out = append(out, w.Location)
			}
		}
		return out
	}

	v := run(kvGraph("INCR warn:{{ src.sender.id }}", "GET warn:{{ src.sender.id }}", "kvdb2.number >= 3"), false)
	if len(v.Errors) != 0 || len(v.Warnings) != 0 {
		t.Fatalf("ok graph: %+v %+v", v.Errors, v.Warnings)
	}
	if sh := v.Scope["kvdb2"]; sh.Fields["number"].Kind != condexpr.KindNumber || !sh.Fields["number"].Nullable || v.Scope["kvdb1"].Fields["value"].Kind != condexpr.KindNumber {
		t.Errorf("scope %+v", v.Scope)
	}
	if in := v.RefInputs["w"].Inputs; len(in) != 1 || in[0].Port != "src.sender" || in[0].Node != "src" {
		t.Errorf("ref inputs %+v", v.RefInputs)
	}

	v = run(kvGraph("INCR warn:{{ src.sender.id }}", "GET warn:{{ src.sender.id }}", "kvdb2.nope == 1"), false)
	if len(v.Errors) != 1 || v.Errors[0].Field != "nodes/c/config/expr" || v.Errors[0].Code != condexpr.CodeUnknownField {
		t.Errorf("unknown field: %+v", v.Errors)
	}

	v = run(kvGraph("SET seen:{{ src.sender.name }} 1", "GET warn:{{ src.sender.id }}", "kvdb2.exists"), false)
	if len(v.Errors) != 0 || !reflect.DeepEqual(codes(v.Warnings, CodeKVKeyFreeText), []string{"nodes/w/config/key"}) {
		t.Errorf("free text: %+v %+v", v.Errors, v.Warnings)
	}
	v = run(kvGraph("SET seen:{{ src.sender.id }}:{{ src.sender.is_bot }} {{ src.sender.name }}", "GET warn:{{ src.sender.id }}", "kvdb2.exists"), false)
	if len(codes(v.Warnings, CodeKVKeyFreeText)) != 0 {
		t.Errorf("id key warned: %+v", v.Warnings)
	}

	v = run(kvGraph("INCR warn:{{ src.sender.id }}", "GET warn:{{ src.sender.id }}", "kvdb2.exists"), true)
	if len(v.Errors) != 0 || !reflect.DeepEqual(codes(v.Warnings, CodeGroupKVDisabled), []string{"nodes/w/config/key", "nodes/g/config/key"}) {
		t.Errorf("disabled: %+v %+v", v.Errors, v.Warnings)
	}
	if v := run(baseGraph(), true); len(v.Warnings) != 0 {
		t.Errorf("no kv nodes, disabled: %+v", v.Warnings)
	}

	v = run(kvGraph("INCRBY warn:{{ src.sender.id }} {{ src.sender.nope }}", "GET warn:{{ src.sender.id }}", "kvdb2.exists"), false)
	if len(v.Errors) != 1 || v.Errors[0].Field != "nodes/w/config/amount" || v.Errors[0].From == nil {
		t.Errorf("amount field error: %+v", v.Errors)
	}
	v = run(kvGraph("HINCRBY h:{{ src.sender.id }} f {{ src.sender.id }}", "GET warn:{{ src.sender.id }}", "kvdb2.exists"), false)
	if in := v.RefInputs["w"].Inputs; len(v.Errors) != 0 || len(in) != 1 || in[0].Field != "key" {
		t.Errorf("deduped ref inputs %+v %+v", in, v.Errors)
	}

	g := kvGraph("INCR k", "SET k 1", "true")
	g.Nodes[1].Config = json.RawMessage(`{"op":"keys","key":"*","max_wait":10}`)
	g.Nodes[2].Config = json.RawMessage(`{"op":"set","key":"k","value":"1","max_wait":10}`)
	v = run(g, false)
	got := map[string]string{}
	for _, e := range v.Errors {
		got[e.Field] = e.Code
	}
	if got["nodes/w/config/op"] != nodes.CodeUnknownValue || got["nodes/g/config/op"] != nodes.CodeUnknownValue {
		t.Errorf("structural: %+v", v.Errors)
	}
}

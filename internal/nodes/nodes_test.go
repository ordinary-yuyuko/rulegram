package nodes

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
)

func mustKind(t *testing.T, name string) Kind {
	t.Helper()
	k, ok := Get(name)
	if !ok {
		t.Fatalf("no kind %s", name)
	}
	return k
}

func TestRegistryAndPorts(t *testing.T) {
	in := Port{Name: PortIn, Kind: PortExecIn, Required: true}
	out := Port{Name: PortOut, Kind: PortExecOut}
	msgSrc := &EventSourceConfig{Event: EventMessage}
	joinSrc := &EventSourceConfig{Event: EventMemberJoin}
	cases := []struct {
		kind   string
		prefix string
		cfg    Config
		ports  []Port
	}{
		{KindEventSource, "src", nil, []Port{out}},
		{KindEventSource, "src", msgSrc, []Port{out,
			{Name: VarMessage, Kind: PortVar, Type: TypeMessage},
			{Name: VarSender, Kind: PortVar, Type: TypeParticipant},
			{Name: VarReplyMessage, Kind: PortVar, Type: TypeMessage},
			{Name: VarReplySender, Kind: PortVar, Type: TypeParticipant}}},
		{KindEventSource, "src", joinSrc, []Port{out,
			{Name: VarMemberJoin, Kind: PortVar, Type: TypeMemberJoin},
			{Name: VarMember, Kind: PortVar, Type: TypeParticipant},
			{Name: VarInviter, Kind: PortVar, Type: TypeParticipant}}},
		{KindDecision, "d", nil, []Port{in,
			{Name: PortEvent, Kind: PortDataIn, Type: TypeEvent, Required: true},
			out,
			{Name: PortResult, Kind: PortVar, Type: TypeDecision}}},
		{KindRecordSink, "r", nil, []Port{in, out}},
		{KindStop, "s", nil, []Port{in, out}},
	}
	if len(All()) != 16 {
		t.Fatalf("All() = %d kinds", len(All()))
	}
	for _, tc := range cases {
		k := mustKind(t, tc.kind)
		if k.RefPrefix() != tc.prefix || k.AcceptsNil() {
			t.Errorf("%s prefix %q acceptsNil %v", tc.kind, k.RefPrefix(), k.AcceptsNil())
		}
		if got := k.Ports(tc.cfg); !reflect.DeepEqual(got, tc.ports) {
			t.Errorf("%s ports(%v) = %+v", tc.kind, tc.cfg, got)
		}
	}
	if mustKind(t, KindDecision).RefVar("money") != PortResult || mustKind(t, KindEventSource).RefVar("sender") != "sender" {
		t.Error("RefVar")
	}
	for _, name := range []string{KindRecordSink, KindStop} {
		if _, ok := mustKind(t, name).Shape(nil, ""); ok {
			t.Errorf("%s has shape", name)
		}
	}
	if _, ok := Get("nope"); ok {
		t.Fatal("Get(nope) ok")
	}
}

func TestSourceShape(t *testing.T) {
	k := mustKind(t, KindEventSource)
	type v struct {
		name, typ string
		nullable  bool
	}
	for ev, fields := range map[string][]v{
		EventMessage:     {{VarMessage, TypeMessage, false}, {VarSender, TypeParticipant, true}, {VarReplyMessage, TypeMessage, true}, {VarReplySender, TypeParticipant, true}},
		EventMemberJoin:  {{VarMemberJoin, TypeMemberJoin, false}, {VarMember, TypeParticipant, false}, {VarInviter, TypeParticipant, true}},
		EventJoinRequest: {{VarJoinRequest, TypeJoinRequest, false}, {VarApplicant, TypeParticipant, false}},
	} {
		want := condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
		for _, f := range fields {
			sh, _ := TypeShape(f.typ)
			sh.Nullable = f.nullable
			want.Fields[f.name] = sh
		}
		got, ok := k.Shape(&EventSourceConfig{Event: ev}, "")
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s shape = %+v %v", ev, got, ok)
		}
	}
	got, _ := k.Shape(&EventSourceConfig{Event: EventMessage, Exclude: Exclude{Admins: true}}, "")
	if got.Fields[VarSender].Nullable {
		t.Error("sender nullable with admins excluded")
	}
	if _, ok := k.Shape(nil, ""); ok {
		t.Error("nil config has shape")
	}
}

func TestDecisionFields(t *testing.T) {
	p, c := 0.9, 0.7
	cfg := &DecisionConfig{Questions: []Question{
		{Name: "spam", Type: llmclient.TypeYesNo},
		{Name: "kind", Type: llmclient.TypeChoice, Options: []Option{{Name: "ad"}, {Name: "chat"}}},
	}}
	answers := map[string]llmclient.Answer{
		"spam": {Yes: true, Probability: &p},
		"kind": {Choice: "ad", Probability: &p, Probabilities: map[string]float64{"ad": 0.9, "chat": 0.1}, Confidence: &c},
	}
	num := condexpr.Shape{Kind: condexpr.KindNumber, Unit: true}
	str := func(v ...string) condexpr.Shape { return condexpr.Shape{Kind: condexpr.KindString, Values: v} }
	st := func(f map[string]condexpr.Shape) condexpr.Shape {
		return condexpr.Shape{Kind: condexpr.KindStruct, Fields: f}
	}
	cases := []struct {
		protocol string
		shape    condexpr.Shape
		value    map[string]any
	}{
		{llmclient.ProtocolJev,
			st(map[string]condexpr.Shape{
				"spam": st(map[string]condexpr.Shape{"answer": str("yes", "no"), "prob": num}),
				"kind": st(map[string]condexpr.Shape{"answer": str("ad", "chat"), "prob": num,
					"probs": st(map[string]condexpr.Shape{"ad": num, "chat": num}), "confidence": num}),
			}),
			map[string]any{
				"spam": map[string]any{"answer": "yes", "prob": 0.9},
				"kind": map[string]any{"answer": "ad", "prob": 0.9, "probs": map[string]any{"ad": 0.9, "chat": 0.1}, "confidence": 0.7},
			}},
		{"openai-compatible",
			st(map[string]condexpr.Shape{
				"spam": st(map[string]condexpr.Shape{"answer": str("yes", "no", "uncertain")}),
				"kind": st(map[string]condexpr.Shape{"answer": str("ad", "chat", "uncertain")}),
			}),
			map[string]any{
				"spam": map[string]any{"answer": "yes"},
				"kind": map[string]any{"answer": "ad"},
			}},
		{llmclient.ProtocolOpenRouterDecisions,
			st(map[string]condexpr.Shape{
				"spam": st(map[string]condexpr.Shape{"answer": str("yes", "no"), "prob": num}),
				"kind": st(map[string]condexpr.Shape{"answer": str("ad", "chat"), "prob": num,
					"probs": st(map[string]condexpr.Shape{"ad": num, "chat": num}), "confidence": num}),
			}),
			map[string]any{
				"spam": map[string]any{"answer": "yes", "prob": 0.9},
				"kind": map[string]any{"answer": "ad", "prob": 0.9, "probs": map[string]any{"ad": 0.9, "chat": 0.1}, "confidence": 0.7},
			}},
		{llmclient.ProtocolOpenRouterLLM,
			st(map[string]condexpr.Shape{
				"spam": st(map[string]condexpr.Shape{"answer": str("yes", "no", "uncertain")}),
				"kind": st(map[string]condexpr.Shape{"answer": str("ad", "chat", "uncertain")}),
			}),
			map[string]any{
				"spam": map[string]any{"answer": "yes"},
				"kind": map[string]any{"answer": "ad"},
			}},
	}
	k := mustKind(t, KindDecision)
	for _, tc := range cases {
		got, ok := k.Shape(cfg, tc.protocol)
		if !ok || !reflect.DeepEqual(got, tc.shape) {
			t.Errorf("%s shape = %+v", tc.protocol, got)
		}
		v := DecisionValue{Protocol: tc.protocol, Questions: cfg.Questions, Answers: answers}
		if !reflect.DeepEqual(v.Shape(), tc.shape) {
			t.Errorf("%s value shape = %+v", tc.protocol, v.Shape())
		}
		m := v.Map()
		if !reflect.DeepEqual(m, tc.value) {
			t.Errorf("%s value = %+v", tc.protocol, m)
		}
		for q, qs := range tc.shape.Fields {
			if len(m[q].(map[string]any)) != len(qs.Fields) {
				t.Errorf("%s %s: value fields differ from shape", tc.protocol, q)
			}
		}
	}
	if got, ok := k.Shape(cfg, ""); !ok || got.Kind != condexpr.KindAny {
		t.Errorf("empty protocol shape = %+v %v", got, ok)
	}
	if _, ok := k.Shape(nil, llmclient.ProtocolJev); ok {
		t.Error("nil config has shape")
	}
}

type parseCase struct {
	name string
	cfg  string
	errs []FieldError
}

func runParse(t *testing.T, kind string, cfg *EventSourceConfig, cases []parseCase) {
	t.Helper()
	var src *Source
	if cfg != nil {
		src = &Source{Ref: "src", Config: cfg}
	}
	k := mustKind(t, kind)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, errs := k.ParseConfig(json.RawMessage(tc.cfg), src)
			if !reflect.DeepEqual(errs, tc.errs) {
				t.Fatalf("errs = %v, want %v", errs, tc.errs)
			}
			if c == nil && len(tc.errs) == 0 {
				t.Fatalf("config = %v with errs %v", c, errs)
			}
		})
	}
}

func TestEventSourceConfig(t *testing.T) {
	runParse(t, KindEventSource, nil, []parseCase{
		{"message", `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true}`, nil},
		{"join", `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":false}`, nil},
		{"not object", `"x"`, []FieldError{{Path: "", Code: CodeNotObject}}},
		{"event missing", `{}`, []FieldError{{Path: "event", Code: CodeRequired}}},
		{"event unknown", `{"event":"x"}`, []FieldError{{Path: "event", Code: CodeUnknownValue}}},
		{"join edits", `{"event":"member_join","edits":true,"exclude":{"bots":true,"added_by_admins":true,"admins":true},"sender_profile":true}`,
			[]FieldError{{Path: "edits", Code: CodeNotApplicable}, {Path: "exclude/admins", Code: CodeNotApplicable}}},
		{"message missing", `{"event":"message","exclude":{"bots":true},"sender_profile":1}`,
			[]FieldError{{Path: "edits", Code: CodeRequired}, {Path: "exclude/admins", Code: CodeRequired}, {Path: "exclude/channel_forwards", Code: CodeRequired}, {Path: "sender_profile", Code: CodeUnknownValue}}},
		{"enrich unknown", `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true,"enrich":{}}`,
			[]FieldError{{Path: "enrich", Code: CodeUnknownValue}}},
		{"exclude not object", `{"event":"member_join","exclude":[],"sender_profile":true}`, []FieldError{{Path: "exclude", Code: CodeNotObject}}},
		{"join request", `{"event":"join_request"}`, nil},
		{"join request extras", `{"event":"join_request","edits":false,"exclude":{"bots":true},"sender_profile":true}`,
			[]FieldError{{Path: "edits", Code: CodeNotApplicable}, {Path: "exclude", Code: CodeNotApplicable}, {Path: "sender_profile", Code: CodeNotApplicable}}},
	})
	c, errs := mustKind(t, KindEventSource).ParseConfig(json.RawMessage(`{"event":"join_request"}`), nil)
	if b, err := json.Marshal(c); errs != nil || err != nil || string(b) != `{"event":"join_request","references":false,"public_pages":false,"personal_channel":false}` {
		t.Errorf("join request round trip %s %v %v", b, errs, err)
	}
}

func TestDefaultSourceConfigJSON(t *testing.T) {
	for ev, want := range map[string]string{
		EventMessage:     `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"references":false,"public_pages":false,"images":false,"personal_channel":false}`,
		EventMemberJoin:  `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true,"references":false,"public_pages":false,"personal_channel":false}`,
		EventJoinRequest: `{"event":"join_request","references":false,"public_pages":false,"personal_channel":false}`,
	} {
		b, err := json.Marshal(DefaultSourceConfig(ev))
		if err != nil || string(b) != want {
			t.Errorf("%s: %s %v", ev, b, err)
		}
		if _, errs := mustKind(t, KindEventSource).ParseConfig(b, nil); errs != nil {
			t.Errorf("%s: default does not parse: %v", ev, errs)
		}
	}
}

func dec(up, model, blocks, questions string) string {
	return `{"llm_upstream":` + up + `,"model":` + model + `,"blocks":` + blocks + `,"questions":` + questions + `}`
}

const (
	plat = `{"kind":"platform","id":3}`
	grp  = `{"kind":"group","id":4}`
	q1   = `[{"name":"money","type":"yes_no","instructions":"x","options":[]}]`
	blk  = `["message","sender"]`
)

func TestDecisionConfig(t *testing.T) {
	msg := DefaultSourceConfig(EventMessage)
	long := strings.Repeat("a", 1001)
	many := "[" + strings.Repeat(`{"name":"q","type":"yes_no","instructions":"x","options":[]},`, MaxQuestions) + `{"name":"q","type":"yes_no","instructions":"x","options":[]}]`
	opts := make([]string, MaxOptions+1)
	for i := range opts {
		opts[i] = `{"name":"o` + idx(i) + `","description":""}`
	}
	manyOpts := `[{"name":"k","type":"choice","instructions":"x","options":[` + strings.Join(opts, ",") + `]}]`
	c, errs := mustKind(t, KindDecision).ParseConfig(json.RawMessage(dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":"y","no":"n","options":[]},{"name":"b","type":"yes_no","instructions":"x","options":[]}]`)), &Source{Config: &msg})
	if qs := c.(*DecisionConfig).Questions; len(errs) != 0 || qs[0].Yes != "y" || qs[0].No != "n" || qs[1].Yes != "" || qs[1].No != "" {
		t.Fatalf("yes/no = %+v %v", c, errs)
	}
	runParse(t, KindDecision, &msg, []parseCase{
		{"platform", dec(plat, `{"preset_id":11}`, blk, q1), nil},
		{"platform params", dec(plat, `{"preset_id":11,"extra_params":"{\"t\":1}"}`, blk, q1), nil},
		{"group", dec(grp, `{"model_id":"gpt","extra_params":""}`, `["reply"]`, `[{"name":"k","type":"choice","instructions":"x","options":[{"name":"a","description":"推广"},{"name":"b","description":""}]}]`), nil},
		{"upstream missing", `{"model":{},"blocks":["message"],"questions":` + q1 + `}`, []FieldError{{Path: "llm_upstream", Code: CodeRequired}}},
		{"upstream kind", dec(`{"kind":"x","id":3}`, `{}`, blk, q1), []FieldError{{Path: "llm_upstream/kind", Code: CodeUnknownValue}}},
		{"upstream id", dec(`{"kind":"group"}`, `{"model_id":"m"}`, blk, q1), []FieldError{{Path: "llm_upstream/id", Code: CodeRequired}}},
		{"preset required", dec(plat, `{}`, blk, q1), []FieldError{{Path: "model/preset_id", Code: CodeRequired}}},
		{"preset with model_id", dec(plat, `{"preset_id":1,"model_id":"m"}`, blk, q1), []FieldError{{Path: "model/model_id", Code: CodeNotApplicable}}},
		{"model_id required", dec(grp, `{"model_id":" "}`, blk, q1), []FieldError{{Path: "model/model_id", Code: CodeRequired}}},
		{"model_id with preset", dec(grp, `{"preset_id":1,"model_id":"m"}`, blk, q1), []FieldError{{Path: "model/preset_id", Code: CodeNotApplicable}}},
		{"model_id too long", dec(grp, `{"model_id":"`+strings.Repeat("m", 201)+`"}`, blk, q1), []FieldError{{Path: "model/model_id", Code: CodeTooLong}}},
		{"model_id control", dec(grp, `{"model_id":"a\u0001"}`, blk, q1), []FieldError{{Path: "model/model_id", Code: CodeInvalidChars}}},
		{"params not object", dec(grp, `{"model_id":"m","extra_params":"[1]"}`, blk, q1), []FieldError{{Path: "model/extra_params", Code: CodeNotObject}}},
		{"model unknown key", dec(plat, `{"preset_id":1,"x":1}`, blk, q1), []FieldError{{Path: "model/x", Code: CodeUnknownValue}}},
		{"model not object", dec(plat, `3`, blk, q1), []FieldError{{Path: "model", Code: CodeNotObject}}},
		{"blocks empty", dec(plat, `{"preset_id":1}`, `[]`, q1), []FieldError{{Path: "blocks", Code: CodeRequired}}},
		{"blocks unknown", dec(plat, `{"preset_id":1}`, `["x"]`, q1), []FieldError{{Path: "blocks/0", Code: CodeUnknownValue}}},
		{"blocks duplicate", dec(plat, `{"preset_id":1}`, `["message","message"]`, q1), []FieldError{{Path: "blocks/1", Code: CodeDuplicate}}},
		{"blocks mismatch", dec(plat, `{"preset_id":1}`, `["message","join"]`, q1), []FieldError{{Path: "blocks/1", Code: CodeMaterialMismatch}}},
		{"questions empty", dec(plat, `{"preset_id":1}`, blk, `[]`), []FieldError{{Path: "questions", Code: CodeRequired}}},
		{"questions too many", dec(plat, `{"preset_id":1}`, blk, many), []FieldError{{Path: "questions", Code: CodeTooMany}}},
		{"question name", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a b","type":"yes_no","instructions":"x","options":[]}]`), []FieldError{{Path: "questions/0/name", Code: CodeInvalidChars}}},
		{"question name dup", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","options":[]},{"name":"a","type":"yes_no","instructions":"x","options":[]}]`), []FieldError{{Path: "questions/1/name", Code: CodeDuplicate}}},
		{"question name long", dec(plat, `{"preset_id":1}`, blk, `[{"name":"`+strings.Repeat("问", 33)+`","type":"yes_no","instructions":"x","options":[]}]`), []FieldError{{Path: "questions/0/name", Code: CodeTooLong}}},
		{"question type", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"x","instructions":"x","options":[]}]`), []FieldError{{Path: "questions/0/type", Code: CodeUnknownValue}}},
		{"instructions empty", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"","options":[]}]`), []FieldError{{Path: "questions/0/instructions", Code: CodeRequired}}},
		{"instructions long", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"`+long+`","options":[]}]`), []FieldError{{Path: "questions/0/instructions", Code: CodeTooLong}}},
		{"yes_no options", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","options":[{"name":"a","description":""}]}]`), []FieldError{{Path: "questions/0/options", Code: CodeNotApplicable}}},
		{"choice no options", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[]}]`), []FieldError{{Path: "questions/0/options", Code: CodeRequired}}},
		{"choice too many", dec(plat, `{"preset_id":1}`, blk, manyOpts), []FieldError{{Path: "questions/0/options", Code: CodeTooMany}}},
		{"option dup", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[{"name":"o","description":""},{"name":"o","description":""}]}]`), []FieldError{{Path: "questions/0/options/1/name", Code: CodeDuplicate}}},
		{"option description", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[{"name":"o","description":"`+long+`"},{"name":"p","description":""}]}]`), []FieldError{{Path: "questions/0/options/0/description", Code: CodeTooLong}}},
		{"choice one option", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[{"name":"o","description":""}]}]`), []FieldError{{Path: "questions/0/options", Code: CodeOutOfRange}}},
		{"yes no texts", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":"转账","no":"","options":[]}]`), nil},
		{"yes too long", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":"`+long+`","no":"`+long+`","options":[]}]`), []FieldError{{Path: "questions/0/yes", Code: CodeTooLong}, {Path: "questions/0/no", Code: CodeTooLong}}},
		{"yes not string", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":1,"options":[]}]`), []FieldError{{Path: "questions/0/yes", Code: CodeUnknownValue}}},
		{"choice yes", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","yes":"y","no":"","options":[{"name":"o","description":""},{"name":"p","description":""}]}]`), []FieldError{{Path: "questions/0/yes", Code: CodeNotApplicable}}},
		{"unknown key", `{"llm_upstream":` + plat + `,"model":{"preset_id":1},"blocks":["message"],"questions":` + q1 + `,"zz":1}`, []FieldError{{Path: "zz", Code: CodeUnknownValue}}},
	})
}

type fakeChecker llmupstreams.NodeCheck

func (f fakeChecker) Check(context.Context, int64, llmupstreams.LLMUpstreamRef, llmupstreams.ModelChoice) (llmupstreams.NodeCheck, error) {
	return llmupstreams.NodeCheck(f), nil
}

func TestDecisionWarnings(t *testing.T) {
	k := mustKind(t, KindDecision)
	c, errs := k.ParseConfig(json.RawMessage(dec(plat, `{"preset_id":11}`, blk, q1)), nil)
	if errs != nil {
		t.Fatal(errs)
	}
	ws := k.Warnings(context.Background(), fakeChecker{Found: true, PresetFound: true, Reason: "no_key"}, 1, c)
	if !reflect.DeepEqual(ws, []Warning{{"no_key"}}) {
		t.Fatalf("warnings = %v", ws)
	}
	if ws := k.Warnings(context.Background(), fakeChecker{Found: true, PresetFound: true}, 1, c); ws != nil {
		t.Fatalf("warnings = %v", ws)
	}
}

func TestStopConfig(t *testing.T) {
	runParse(t, KindStop, nil, []parseCase{
		{"empty", `{}`, nil},
		{"field", `{"a":1}`, []FieldError{{Path: "a", Code: CodeUnknownValue}}},
		{"not object", `null`, []FieldError{{Path: "", Code: CodeNotObject}}},
	})
}

func TestIdentProblem(t *testing.T) {
	cases := []struct {
		s    string
		want string
	}{
		{"d1", ""},
		{"广告", ""},
		{"_x", ""},
		{"𠀀", ""},
		{strings.Repeat("a", 32), ""},
		{"1a", CodeInvalidChars},
		{"a-b", CodeInvalidChars},
		{"a.b", CodeInvalidChars},
		{"", CodeRequired},
		{strings.Repeat("a", 33), CodeTooLong},
	}
	for _, c := range cases {
		if got := IdentProblem(c.s); got != c.want {
			t.Errorf("%q: got %q, want %q", c.s, got, c.want)
		}
	}
}

func TestParticipantValue(t *testing.T) {
	group := material.Chat{ID: -1001, Type: "supergroup"}
	uname := "alice"
	cname := "news"
	for _, tc := range []struct {
		name string
		msg  *material.Message
		want ParticipantValue
	}{
		{"user", &material.Message{ID: 1, From: &material.Person{ID: 9, Name: "Alice", Username: &uname}},
			ParticipantValue{ID: 9, Name: "Alice", Username: "alice"}},
		{"bot", &material.Message{ID: 1, From: &material.Person{ID: 10, Name: "Helper", IsBot: true}},
			ParticipantValue{ID: 10, Name: "Helper", IsBot: true}},
		{"premium", &material.Message{ID: 1, From: &material.Person{ID: 11, Name: "Bob", IsPremium: true}},
			ParticipantValue{ID: 11, Name: "Bob", IsPremium: true}},
		{"channel", &material.Message{ID: 1, From: &material.Person{ID: 136817688, IsBot: true}, SenderChat: &material.Chat{ID: -1007, Type: "channel", Title: "News", Username: &cname}},
			ParticipantValue{ID: -1007, Name: "News", Username: "news", IsChannel: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: material.Snapshot{Event: EventMessage, Chat: group, Message: tc.msg}}
			res, err := mustKind(t, KindEventSource).Run(context.Background(), env, &EventSourceConfig{Event: EventMessage}, nil)
			if err != nil || !reflect.DeepEqual(res.Vars[VarSender], tc.want) {
				t.Fatalf("sender = %+v %v, want %+v", res.Vars[VarSender], err, tc.want)
			}
		})
	}
}

func TestDecisionJoinRequestBlocks(t *testing.T) {
	if got := DefaultBlocks(EventJoinRequest); !reflect.DeepEqual(got, []string{material.BlockMember, material.BlockJoinRequest}) {
		t.Errorf("default blocks %v", got)
	}
	jr := DefaultSourceConfig(EventJoinRequest)
	runParse(t, KindDecision, &jr, []parseCase{
		{"member and join_request", dec(plat, `{"preset_id":1}`, `["member","join_request"]`, q1), nil},
		{"sender mismatch", dec(plat, `{"preset_id":1}`, `["member","sender"]`, q1), []FieldError{{Path: "blocks/1", Code: CodeMaterialMismatch}}},
	})
}

func TestValidNodeDescription(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"120 ascii", strings.Repeat("a", 120), ""},
		{"121 ascii", strings.Repeat("a", 121), CodeTooLong},
		{"newline", "a\nb", CodeInvalidChars},
		{"tab", "a\tb", CodeInvalidChars},
		{"invalid utf8", "a\xffb", CodeInvalidChars},
		{"empty", "", ""},
		{"120 han", strings.Repeat("汉", 120), ""},
		{"121 han", strings.Repeat("汉", 121), CodeTooLong},
		{"surrounding spaces", "  a b  ", ""},
	}
	if MaxNodeDescription != 120 {
		t.Fatalf("MaxNodeDescription = %d", MaxNodeDescription)
	}
	for _, c := range cases {
		if got := ValidNodeDescription(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

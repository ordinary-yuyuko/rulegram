package nodes

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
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
	want := map[string][2][]string{
		KindEventSource: {nil, {PortOut}},
		KindDecision:    {{PortIn}, {PortOut}},
		KindRecordSink:  {{PortIn}, nil},
		KindStop:        {{PortIn}, {PortOut}},
	}
	if len(All()) != len(want) {
		t.Fatalf("All() = %d kinds", len(All()))
	}
	for _, k := range All() {
		w, ok := want[k.Name()]
		if !ok {
			t.Fatalf("unexpected kind %s", k.Name())
		}
		if !reflect.DeepEqual(k.Inputs(nil), w[0]) || !reflect.DeepEqual(k.Outputs(nil), w[1]) {
			t.Errorf("%s ports = %v %v", k.Name(), k.Inputs(nil), k.Outputs(nil))
		}
	}
	if _, ok := Get("nope"); ok {
		t.Fatal("Get(nope) ok")
	}
}

type parseCase struct {
	name string
	cfg  string
	errs []FieldError
}

func runParse(t *testing.T, kind string, src *EventSourceConfig, cases []parseCase) {
	t.Helper()
	k := mustKind(t, kind)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, errs := k.ParseConfig(json.RawMessage(tc.cfg), src)
			if !reflect.DeepEqual(errs, tc.errs) {
				t.Fatalf("errs = %v, want %v", errs, tc.errs)
			}
			if (c == nil) != (len(tc.errs) > 0) {
				t.Fatalf("config = %v with errs %v", c, errs)
			}
		})
	}
}

func TestEventSourceConfig(t *testing.T) {
	runParse(t, KindEventSource, nil, []parseCase{
		{"message", `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true}`, nil},
		{"join", `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":false}`, nil},
		{"not object", `"x"`, []FieldError{{"", CodeNotObject}}},
		{"event missing", `{}`, []FieldError{{"event", CodeRequired}}},
		{"event unknown", `{"event":"x"}`, []FieldError{{"event", CodeUnknownValue}}},
		{"join edits", `{"event":"member_join","edits":true,"exclude":{"bots":true,"added_by_admins":true,"admins":true},"sender_profile":true}`,
			[]FieldError{{"edits", CodeNotApplicable}, {"exclude/admins", CodeNotApplicable}}},
		{"message missing", `{"event":"message","exclude":{"bots":true},"sender_profile":1}`,
			[]FieldError{{"edits", CodeRequired}, {"exclude/admins", CodeRequired}, {"exclude/channel_forwards", CodeRequired}, {"sender_profile", CodeUnknownValue}}},
		{"enrich unknown", `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true,"enrich":{}}`,
			[]FieldError{{"enrich", CodeUnknownValue}}},
		{"exclude not object", `{"event":"member_join","exclude":[],"sender_profile":true}`, []FieldError{{"exclude", CodeNotObject}}},
	})
}

func TestDefaultSourceConfigJSON(t *testing.T) {
	for ev, want := range map[string]string{
		EventMessage:    `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true}`,
		EventMemberJoin: `{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true}`,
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
	c, errs := mustKind(t, KindDecision).ParseConfig(json.RawMessage(dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":"y","no":"n","options":[]},{"name":"b","type":"yes_no","instructions":"x","options":[]}]`)), &msg)
	if qs := c.(*DecisionConfig).Questions; len(errs) != 0 || qs[0].Yes != "y" || qs[0].No != "n" || qs[1].Yes != "" || qs[1].No != "" {
		t.Fatalf("yes/no = %+v %v", c, errs)
	}
	runParse(t, KindDecision, &msg, []parseCase{
		{"platform", dec(plat, `{"preset_id":11}`, blk, q1), nil},
		{"platform params", dec(plat, `{"preset_id":11,"extra_params":"{\"t\":1}"}`, blk, q1), nil},
		{"group", dec(grp, `{"model_id":"gpt","extra_params":""}`, `["reply"]`, `[{"name":"k","type":"choice","instructions":"x","options":[{"name":"a","description":"推广"},{"name":"b","description":""}]}]`), nil},
		{"upstream missing", `{"model":{},"blocks":["message"],"questions":` + q1 + `}`, []FieldError{{"llm_upstream", CodeRequired}}},
		{"upstream kind", dec(`{"kind":"x","id":3}`, `{}`, blk, q1), []FieldError{{"llm_upstream/kind", CodeUnknownValue}}},
		{"upstream id", dec(`{"kind":"group"}`, `{"model_id":"m"}`, blk, q1), []FieldError{{"llm_upstream/id", CodeRequired}}},
		{"preset required", dec(plat, `{}`, blk, q1), []FieldError{{"model/preset_id", CodeRequired}}},
		{"preset with model_id", dec(plat, `{"preset_id":1,"model_id":"m"}`, blk, q1), []FieldError{{"model/model_id", CodeNotApplicable}}},
		{"model_id required", dec(grp, `{"model_id":" "}`, blk, q1), []FieldError{{"model/model_id", CodeRequired}}},
		{"model_id with preset", dec(grp, `{"preset_id":1,"model_id":"m"}`, blk, q1), []FieldError{{"model/preset_id", CodeNotApplicable}}},
		{"model_id too long", dec(grp, `{"model_id":"`+strings.Repeat("m", 201)+`"}`, blk, q1), []FieldError{{"model/model_id", CodeTooLong}}},
		{"model_id control", dec(grp, `{"model_id":"a\u0001"}`, blk, q1), []FieldError{{"model/model_id", CodeInvalidChars}}},
		{"params not object", dec(grp, `{"model_id":"m","extra_params":"[1]"}`, blk, q1), []FieldError{{"model/extra_params", CodeNotObject}}},
		{"model unknown key", dec(plat, `{"preset_id":1,"x":1}`, blk, q1), []FieldError{{"model/x", CodeUnknownValue}}},
		{"model not object", dec(plat, `3`, blk, q1), []FieldError{{"model", CodeNotObject}}},
		{"blocks empty", dec(plat, `{"preset_id":1}`, `[]`, q1), []FieldError{{"blocks", CodeRequired}}},
		{"blocks unknown", dec(plat, `{"preset_id":1}`, `["x"]`, q1), []FieldError{{"blocks/0", CodeUnknownValue}}},
		{"blocks duplicate", dec(plat, `{"preset_id":1}`, `["message","message"]`, q1), []FieldError{{"blocks/1", CodeDuplicate}}},
		{"blocks mismatch", dec(plat, `{"preset_id":1}`, `["message","join"]`, q1), []FieldError{{"blocks/1", CodeMaterialMismatch}}},
		{"questions empty", dec(plat, `{"preset_id":1}`, blk, `[]`), []FieldError{{"questions", CodeRequired}}},
		{"questions too many", dec(plat, `{"preset_id":1}`, blk, many), []FieldError{{"questions", CodeTooMany}}},
		{"question name", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a b","type":"yes_no","instructions":"x","options":[]}]`), []FieldError{{"questions/0/name", CodeInvalidChars}}},
		{"question name dup", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","options":[]},{"name":"a","type":"yes_no","instructions":"x","options":[]}]`), []FieldError{{"questions/1/name", CodeDuplicate}}},
		{"question name long", dec(plat, `{"preset_id":1}`, blk, `[{"name":"`+strings.Repeat("问", 33)+`","type":"yes_no","instructions":"x","options":[]}]`), []FieldError{{"questions/0/name", CodeTooLong}}},
		{"question type", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"x","instructions":"x","options":[]}]`), []FieldError{{"questions/0/type", CodeUnknownValue}}},
		{"instructions empty", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"","options":[]}]`), []FieldError{{"questions/0/instructions", CodeRequired}}},
		{"instructions long", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"`+long+`","options":[]}]`), []FieldError{{"questions/0/instructions", CodeTooLong}}},
		{"yes_no options", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","options":[{"name":"a","description":""}]}]`), []FieldError{{"questions/0/options", CodeNotApplicable}}},
		{"choice no options", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[]}]`), []FieldError{{"questions/0/options", CodeRequired}}},
		{"choice too many", dec(plat, `{"preset_id":1}`, blk, manyOpts), []FieldError{{"questions/0/options", CodeTooMany}}},
		{"option dup", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[{"name":"o","description":""},{"name":"o","description":""}]}]`), []FieldError{{"questions/0/options/1/name", CodeDuplicate}}},
		{"option description", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[{"name":"o","description":"`+long+`"},{"name":"p","description":""}]}]`), []FieldError{{"questions/0/options/0/description", CodeTooLong}}},
		{"choice one option", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","options":[{"name":"o","description":""}]}]`), []FieldError{{"questions/0/options", CodeOutOfRange}}},
		{"yes no texts", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":"转账","no":"","options":[]}]`), nil},
		{"yes too long", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":"`+long+`","no":"`+long+`","options":[]}]`), []FieldError{{"questions/0/yes", CodeTooLong}, {"questions/0/no", CodeTooLong}}},
		{"yes not string", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"yes_no","instructions":"x","yes":1,"options":[]}]`), []FieldError{{"questions/0/yes", CodeUnknownValue}}},
		{"choice yes", dec(plat, `{"preset_id":1}`, blk, `[{"name":"a","type":"choice","instructions":"x","yes":"y","no":"","options":[{"name":"o","description":""},{"name":"p","description":""}]}]`), []FieldError{{"questions/0/yes", CodeNotApplicable}}},
		{"unknown key", `{"llm_upstream":` + plat + `,"model":{"preset_id":1},"blocks":["message"],"questions":` + q1 + `,"zz":1}`, []FieldError{{"zz", CodeUnknownValue}}},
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

func TestRecordSinkConfig(t *testing.T) {
	runParse(t, KindRecordSink, nil, []parseCase{
		{"label", `{"label":"疑似广告"}`, nil},
		{"null", `{"label":null}`, nil},
		{"missing", `{}`, []FieldError{{"label", CodeRequired}}},
		{"empty", `{"label":""}`, []FieldError{{"label", CodeRequired}}},
		{"long", `{"label":"` + strings.Repeat("a", 33) + `"}`, []FieldError{{"label", CodeTooLong}}},
		{"space edge", `{"label":"a "}`, []FieldError{{"label", CodeInvalidChars}}},
		{"control", `{"label":"a\nb"}`, []FieldError{{"label", CodeInvalidChars}}},
		{"type", `{"label":1}`, []FieldError{{"label", CodeUnknownValue}}},
	})
}

func TestStopConfig(t *testing.T) {
	runParse(t, KindStop, nil, []parseCase{
		{"empty", `{}`, nil},
		{"field", `{"a":1}`, []FieldError{{"a", CodeUnknownValue}}},
		{"not object", `null`, []FieldError{{"", CodeNotObject}}},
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

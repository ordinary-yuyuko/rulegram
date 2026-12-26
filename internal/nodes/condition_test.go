package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
)

func condSrc() *Source {
	return &Source{Ref: "src", Config: &EventSourceConfig{Event: EventMessage}}
}

func parseCond(t *testing.T, expr string) *ConditionConfig {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"expr": expr})
	c, errs := mustKind(t, KindCondition).ParseConfig(raw, condSrc())
	if len(errs) > 0 {
		t.Fatalf("ParseConfig(%q) errs %+v", expr, errs)
	}
	return c.(*ConditionConfig)
}

func TestConditionKind(t *testing.T) {
	k := mustKind(t, KindCondition)
	if k.RefPrefix() != "c" || !k.AcceptsNil() || k.RefVar("x") != "" {
		t.Fatalf("prefix %q acceptsNil %v", k.RefPrefix(), k.AcceptsNil())
	}
	if _, ok := k.Shape(parseCond(t, "true"), ""); ok {
		t.Fatal("condition has shape")
	}
}

func TestConditionPorts(t *testing.T) {
	k := mustKind(t, KindCondition)
	in := Port{Name: PortIn, Kind: PortExecIn, Required: true}
	yes := Port{Name: PortYes, Kind: PortExecOut}
	no := Port{Name: PortNo, Kind: PortExecOut}
	ref := func(n string) Port { return Port{Name: n, Kind: PortDataIn, Type: TypeRef, Required: true} }
	cases := []struct {
		expr  string
		ports []Port
	}{
		{"true", []Port{in, yes, no}},
		{"false", []Port{in, yes, no}},
		{"src != nil", []Port{in, yes, no}},
		{"run.at > 0 and d1.a.prob > 0.1", []Port{in, ref("d1"), yes, no}},
		{"src.reply_sender != nil and d1.money.prob >= 0.5 and d1.money.answer == \"yes\"", []Port{in, ref("src.reply_sender"), ref("d1"), yes, no}},
		{"d1.a.prob > 0.1 or d1.b.prob > 0.1 or d1[\"a\"].prob > 0.2", []Port{in, ref("d1"), yes, no}},
		{"let x = d1.a.prob; x > 0.5", []Port{in, ref("d1"), yes, no}},
	}
	for _, tc := range cases {
		if got := k.Ports(parseCond(t, tc.expr)); !reflect.DeepEqual(got, tc.ports) {
			t.Errorf("%q ports = %+v", tc.expr, got)
		}
	}
	if got := k.Ports(nil); !reflect.DeepEqual(got, []Port{in, yes, no}) {
		t.Errorf("Ports(nil) = %+v", got)
	}
	c := parseCond(t, "d1.money.prob >= 0.5 and src.sender != nil")
	want := []RefInput{
		{Port: "d1", Root: "d1", Field: "money", From: 0, To: 8, Paths: []string{"d1.money.prob"}},
		{Port: "src.sender", Root: "src", Field: "sender", From: 25, To: 35},
	}
	if !reflect.DeepEqual(c.Refs, want) {
		t.Errorf("refs = %+v", c.Refs)
	}
}

func TestConditionConfig(t *testing.T) {
	k := mustKind(t, KindCondition)
	ip := func(i int) *int { return &i }
	cases := []struct {
		raw  string
		want []FieldError
	}{
		{`{}`, []FieldError{{Path: "expr", Code: CodeRequired}}},
		{`{"expr": ""}`, []FieldError{{Path: "expr", Code: CodeRequired}}},
		{`{"expr": 1}`, []FieldError{{Path: "expr", Code: CodeUnknownValue}}},
		{`{"expr": "true", "x": 1}`, []FieldError{{Path: "x", Code: CodeUnknownValue}}},
		{`[]`, []FieldError{{Path: "", Code: CodeNotObject}}},
		{`{"expr": "` + strings.Repeat("a", condexpr.MaxLen+1) + `"}`, []FieldError{{Path: "expr", Code: condexpr.CodeTooLong, From: ip(0), To: ip(condexpr.MaxLen + 1)}}},
	}
	for _, tc := range cases {
		_, errs := k.ParseConfig(json.RawMessage(tc.raw), condSrc())
		if !reflect.DeepEqual(errs, tc.want) {
			t.Errorf("%.40s: errs %+v", tc.raw, errs)
		}
	}
	_, errs := k.ParseConfig(json.RawMessage(`{"expr": "d1.money.prob >="}`), condSrc())
	if len(errs) != 1 || errs[0].Path != "expr" || errs[0].Code != condexpr.CodeSyntax || errs[0].From == nil || errs[0].To == nil {
		t.Fatalf("syntax errs %+v", errs)
	}
}

func TestConditionRun(t *testing.T) {
	k := mustKind(t, KindCondition)
	dv := DecisionValue{
		Protocol:  llmclient.ProtocolJev,
		Questions: []Question{{Name: "money", Type: llmclient.TypeYesNo}},
		Answers:   map[string]llmclient.Answer{"money": {Yes: true, Probability: new(0.8)}},
	}
	dc := &DecisionConfig{Questions: dv.Questions}
	saved, _ := mustKind(t, KindDecision).Shape(dc, llmclient.ProtocolJev)
	if !reflect.DeepEqual(dv.Shape(), saved) {
		t.Fatalf("run shape %+v != saved %+v", dv.Shape(), saved)
	}

	c := parseCond(t, "d1.money.prob >= 0.5")
	res, err := k.Run(context.Background(), &fakeEnv{}, c, map[string]Value{"d1": dv})
	if err != nil || res.Port != PortYes || res.Step.Condition == nil {
		t.Fatalf("res %+v err %v", res, err)
	}
	co := res.Step.Condition
	if co.Expr != c.Expr || co.Result == nil || !*co.Result || co.Error != nil ||
		!reflect.DeepEqual(co.Reads, []condexpr.Read{{Path: "d1.money.prob", Value: 0.8}}) {
		t.Fatalf("step %+v", co)
	}

	dv.Answers["money"] = llmclient.Answer{Probability: new(0.2)}
	res, err = k.Run(context.Background(), &fakeEnv{}, c, map[string]Value{"d1": dv})
	if err != nil || res.Port != PortNo || *res.Step.Condition.Result {
		t.Fatalf("low: res %+v err %v", res, err)
	}

	src := parseCond(t, "src.reply_sender != nil")
	for _, tc := range []struct {
		v    Value
		port string
	}{{ParticipantValue{ID: 5}, PortYes}, {nil, PortNo}} {
		res, err = k.Run(context.Background(), &fakeEnv{}, src, map[string]Value{"src.reply_sender": tc.v})
		if err != nil || res.Port != tc.port {
			t.Errorf("reply_sender %v: res %+v err %v", tc.v, res, err)
		}
	}
	for _, tc := range []struct{ expr, port string }{{"true", PortYes}, {"false", PortNo}, {"src != nil", PortYes}} {
		res, err = k.Run(context.Background(), &fakeEnv{}, parseCond(t, tc.expr), map[string]Value{})
		if err != nil || res.Port != tc.port {
			t.Errorf("%s: res %+v err %v", tc.expr, res, err)
		}
	}

	at := parseCond(t, "run.at == 1700000000 and int(run.at) % 86400 == 80000")
	res, err = k.Run(context.Background(), &fakeEnv{runAt: 1700000000}, at, map[string]Value{})
	if err != nil || res.Port != PortYes {
		t.Errorf("run.at: res %+v err %v", res, err)
	}

	nilDec := parseCond(t, "d2.ad.answer == \"yes\"")
	res, err = k.Run(context.Background(), &fakeEnv{}, nilDec, map[string]Value{"d2": nil})
	var ee *ExprError
	if !errors.As(err, &ee) || ee.Issue.Code != condexpr.CodeOther || res.Port != "" {
		t.Fatalf("nil any: res %+v err %v", res, err)
	}
	if co := res.Step.Condition; co == nil || co.Expr != nilDec.Expr || co.Result != nil || co.Error == nil || co.Error.Code != condexpr.CodeOther ||
		!reflect.DeepEqual(co.Reads, []condexpr.Read{{Path: "d2.ad.answer", Nil: true, NilAt: "d2"}}) {
		t.Fatalf("nil any step %+v", res.Step.Condition)
	}

	changed := parseCond(t, "d1.money.prob >= 0.5")
	dv.Protocol = llmclient.ProtocolAnthropic
	_, err = k.Run(context.Background(), &fakeEnv{}, changed, map[string]Value{"d1": dv})
	if !errors.As(err, &ee) || ee.Issue.Code != condexpr.CodeUnknownField || ee.Issue.Param != "prob" {
		t.Fatalf("protocol changed: err %v", err)
	}
}

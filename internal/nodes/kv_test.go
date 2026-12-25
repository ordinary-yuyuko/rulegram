package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/material"
)

type kvm = map[string]any

func kvCfg(t *testing.T, kind string, fields kvm) *KVConfig {
	t.Helper()
	m := kvm{"max_wait": 10}
	for k, v := range fields {
		m[k] = v
	}
	raw, _ := json.Marshal(m)
	c, errs := mustKind(t, kind).ParseConfig(raw, condSrc())
	if len(errs) > 0 {
		t.Fatalf("ParseConfig(%s) errs %+v", raw, errs)
	}
	return c.(*KVConfig)
}

func TestKVKinds(t *testing.T) {
	for _, name := range []string{KindKVRead, KindKVWrite} {
		k := mustKind(t, name)
		if k.RefPrefix() != "kvdb" || !k.AcceptsNil() || k.RefVar("x") != PortResult {
			t.Errorf("%s prefix %q acceptsNil %v refVar %q", name, k.RefPrefix(), k.AcceptsNil(), k.RefVar("x"))
		}
		if _, ok := k.Shape(nil, ""); ok {
			t.Errorf("%s: shape without config", name)
		}
		if w := k.Warnings(context.Background(), nil, 1, nil); w != nil {
			t.Errorf("%s warnings %+v", name, w)
		}
		if _, ok := k.(Exporter); ok {
			t.Errorf("%s is an exporter", name)
		}
		want := []Port{{Name: PortIn, Kind: PortExecIn, Required: true}, {Name: PortOut, Kind: PortExecOut}, {Name: PortResult, Kind: PortVar, Type: TypeKV}}
		if got := k.Ports(nil); !reflect.DeepEqual(got, want) {
			t.Errorf("%s ports(nil) = %+v", name, got)
		}
	}
}

func TestKVPortsAndRefs(t *testing.T) {
	k := mustKind(t, KindKVWrite)
	key := "warn:{{ src.sender.id }}"
	amount := "{{ d1.ad.answer == \"yes\" ? 2 : 1 }}{{ src.sender.id }}"
	c := kvCfg(t, KindKVWrite, kvm{"op": "incr", "key": key, "amount": amount})
	ports := k.Ports(c)
	want := []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: PortResult, Kind: PortVar, Type: TypeKV},
		{Name: "src.sender", Kind: PortDataIn, Type: TypeRef, Required: true},
		{Name: "d1", Kind: PortDataIn, Type: TypeRef, Required: true},
	}
	if !reflect.DeepEqual(ports, want) {
		t.Fatalf("ports %+v", ports)
	}
	if c.Refs[0].In != "key" || c.Refs[1].In != "amount" {
		t.Errorf("ref fields %+v", c.Refs)
	}
	var _ RefConfig = c
	if got := c.RefTexts(); !reflect.DeepEqual(got, []RefText{{Field: "key", Text: key, Template: true}, {Field: "amount", Text: amount, Template: true}}) {
		t.Errorf("RefTexts %+v", got)
	}
	sh, ok := k.Shape(c, "")
	if !ok || !reflect.DeepEqual(sh, c.Cmd.Shape()) || sh.Fields["value"].Kind != condexpr.KindNumber || c.Cmd.Name != "INCRBY" {
		t.Errorf("shape %+v %v", sh, ok)
	}
	rsh, _ := mustKind(t, KindKVRead).Shape(kvCfg(t, KindKVRead, kvm{"op": "get", "key": "k"}), "")
	if !rsh.Fields["number"].Nullable || rsh.Fields["exists"].Kind != condexpr.KindBool {
		t.Errorf("GET shape %+v", rsh)
	}
	def := kvCfg(t, KindKVWrite, kvm{"op": "hash_incr", "key": "h", "field": "f"})
	if !reflect.DeepEqual(def.Fields, []KVField{{"key", "h"}, {"field", "f"}, {"amount", "1"}}) {
		t.Errorf("default amount %+v", def.Fields)
	}
}

func TestKVConfigErrors(t *testing.T) {
	parse := func(kind string, raw string) []FieldError {
		_, errs := mustKind(t, kind).ParseConfig(json.RawMessage(raw), condSrc())
		return errs
	}
	cases := []struct {
		kind, raw, path, code string
	}{
		{KindKVWrite, `{"op":"incr","key":"k"}`, "max_wait", CodeRequired},
		{KindKVWrite, `{"op":"incr","key":"k","max_wait":0}`, "max_wait", CodeOutOfRange},
		{KindKVWrite, `{"op":"incr","key":"k","max_wait":61}`, "max_wait", CodeOutOfRange},
		{KindKVWrite, `{"key":"k","max_wait":10}`, "op", CodeRequired},
		{KindKVRead, `{"op":"set","key":"k","value":"1","max_wait":10}`, "op", CodeUnknownValue},
		{KindKVWrite, `{"op":"get","key":"k","max_wait":10}`, "op", CodeUnknownValue},
		{KindKVWrite, `{"op":"flushall","key":"k","max_wait":10}`, "op", CodeUnknownValue},
		{KindKVWrite, `{"op":"incr","max_wait":10}`, "key", CodeRequired},
		{KindKVWrite, `{"op":"set","key":"k","max_wait":10}`, "value", CodeRequired},
		{KindKVWrite, `{"op":"hash_set","key":"k","value":"v","max_wait":10}`, "field", CodeRequired},
		{KindKVWrite, `{"op":"expire","key":"k","max_wait":10}`, "seconds", CodeRequired},
		{KindKVWrite, `{"op":"set","key":"k","value":"{{ src.sender.id","max_wait":10}`, "value", condexpr.CodeTplUnclosed},
		{KindKVWrite, `{"op":"set","key":"a b","value":"v","max_wait":10}`, "key", groupkv.CodeKeyInvalid},
		{KindKVWrite, `{"op":"set","key":"","value":"v","max_wait":10}`, "key", groupkv.CodeKeyInvalid},
		{KindKVWrite, `{"op":"set","key":"` + strings.Repeat("k", 257) + `","value":"v","max_wait":10}`, "key", groupkv.CodeTooLarge},
		{KindKVWrite, `{"op":"incr","key":"k","amount":"1.5","max_wait":10}`, "amount", groupkv.CodeNotInteger},
		{KindKVWrite, `{"op":"expire","key":"k","seconds":"0","max_wait":10}`, "seconds", CodeOutOfRange},
		{KindKVWrite, `{"op":"set","key":"k","value":"v","if":"maybe","max_wait":10}`, "if", CodeUnknownValue},
		{KindKVWrite, `{"op":"set","key":"k","value":"v","expiry":"forever","max_wait":10}`, "expiry", CodeUnknownValue},
		{KindKVWrite, `{"op":"set","key":"k","value":"v","expiry":"seconds","max_wait":10}`, "expires_in", CodeRequired},
		{KindKVWrite, `{"op":"set","key":"k","value":"v","expiry":"seconds","expires_in":"0","max_wait":10}`, "expires_in", groupkv.CodeNotInteger},
		{KindKVWrite, `{"op":"set","key":"k","value":"v","expires_in":"5","max_wait":10}`, "expires_in", CodeNotApplicable},
		{KindKVWrite, `{"op":"incr","key":"k","value":"v","max_wait":10}`, "value", CodeNotApplicable},
		{KindKVWrite, `{"op":"incr","key":"k","if":"absent","max_wait":10}`, "if", CodeNotApplicable},
		{KindKVWrite, `{"op":"incr","key":"k","command":"INCR k","max_wait":10}`, "command", CodeUnknownValue},
	}
	for _, tc := range cases {
		errs := parse(tc.kind, tc.raw)
		if len(errs) != 1 || errs[0].Path != tc.path || errs[0].Code != tc.code {
			t.Errorf("%s %s: errs %+v", tc.kind, tc.raw, errs)
			continue
		}
		static := tc.code == groupkv.CodeKeyInvalid || tc.code == groupkv.CodeTooLarge || tc.code == groupkv.CodeNotInteger || tc.code == CodeOutOfRange && tc.path == "seconds"
		if static && (errs[0].From == nil || errs[0].To == nil || *errs[0].From != 0) {
			t.Errorf("%s: no position %+v", tc.raw, errs[0])
		}
	}
	c := kvCfg(t, KindKVWrite, kvm{"op": "set", "key": "k", "value": "1", "if": "absent", "expiry": "seconds", "expires_in": "5"})
	if c.MaxWait != 10 || c.Cmd.Name != "SET" || !c.Cmd.NX || c.Cmd.XX || c.Cmd.TTL != 5*time.Second || c.Op != "set" {
		t.Errorf("config %+v", c)
	}
	keep := kvCfg(t, KindKVWrite, kvm{"op": "set", "key": "k", "value": "1", "if": "present", "expiry": "keep"})
	if !keep.Cmd.XX || !keep.Cmd.KeepTTL || keep.Cmd.TTL != 0 {
		t.Errorf("keep %+v", keep.Cmd)
	}
	tpl := kvCfg(t, KindKVWrite, kvm{"op": "incr", "key": "{{ src.sender.name }}", "amount": "{{ src.sender.name }}"})
	if tpl.Cmd.Name != "INCRBY" {
		t.Errorf("templates skip static checks: %+v", tpl)
	}
}

type kvCall struct {
	req KVRequest
}

type kvEnv struct {
	fakeEnv
	calls []kvCall
	out   KVOutcome
	err   error
}

func (e *kvEnv) KV(_ context.Context, req KVRequest) (KVOutcome, error) {
	e.calls = append(e.calls, kvCall{req})
	return e.out, e.err
}

func TestKVRunRendersEachArg(t *testing.T) {
	k := mustKind(t, KindKVWrite)
	c := kvCfg(t, KindKVWrite, kvm{"op": "set", "key": "note:{{ src.sender.id }}", "value": "{{ src.sender.name }}"})
	env := &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}, out: KVOutcome{Result: groupkv.Result{Fields: map[string]any{"ok": true, "full": false}}, Waited: 1500 * time.Millisecond}}
	res, err := k.Run(context.Background(), env, c, map[string]Value{"src.sender": ParticipantValue{ID: 42, Name: "x EX 1"}})
	if err != nil || res.Port != PortOut {
		t.Fatalf("run %+v %v", res, err)
	}
	if len(env.calls) != 1 {
		t.Fatalf("calls %+v", env.calls)
	}
	req := env.calls[0].req
	if req.Cmd.Name != "SET" || req.MaxWait != 10*time.Second || len(req.Args) != 2 || string(req.Args[0]) != "note:42" || string(req.Args[1]) != "x EX 1" || req.Cmd.TTL != 0 {
		t.Fatalf("req %+v args %q", req, req.Args)
	}
	kvv, ok := res.Vars[PortResult].(KVValue)
	if !ok || kvv.Cmd.Name != "SET" || kvv.Result.Fields["ok"] != true {
		t.Fatalf("vars %+v", res.Vars)
	}
	tr := res.Step.KV
	if tr == nil || tr.Op != "set" || !tr.Write || tr.Waited != 1500*time.Millisecond || !reflect.DeepEqual(tr.Args, map[string]string{"key": "note:42", "value": "x EX 1"}) ||
		tr.Result == nil || tr.Result.Fields["ok"] != true || tr.Error != nil {
		t.Fatalf("trace %+v", tr)
	}

	opts := kvCfg(t, KindKVWrite, kvm{"op": "set", "key": "cd:{{ src.sender.id }}", "value": "1", "if": "absent", "expiry": "seconds", "expires_in": "{{ src.sender.id * 10 }}"})
	env = &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}, out: KVOutcome{Result: groupkv.Result{Fields: map[string]any{"ok": true, "full": false}}, DryRun: true}}
	res, err = k.Run(context.Background(), env, opts, map[string]Value{"src.sender": ParticipantValue{ID: 42}})
	if err != nil || !reflect.DeepEqual(res.Step.KV.Args, map[string]string{"key": "cd:42", "value": "1", "expires_in": "420"}) || !res.Step.KV.DryRun {
		t.Fatalf("opts trace %+v %v", res.Step.KV, err)
	}
	if got := env.calls[0].req; len(got.Args) != 2 || !got.Cmd.NX || got.Cmd.TTL != 420*time.Second {
		t.Fatalf("options req: %+v", got)
	}
}

func TestKVRunChecksBeforeEnv(t *testing.T) {
	k := mustKind(t, KindKVWrite)
	long := strings.Repeat("a", 4097)
	cases := []struct {
		cfg    kvm
		sender ParticipantValue
		reason string
	}{
		{kvm{"op": "incr", "key": "{{ src.sender.username }}"}, ParticipantValue{ID: 1}, groupkv.ReasonKeyEmpty},
		{kvm{"op": "incr", "key": "{{ src.sender.name }}"}, ParticipantValue{ID: 1, Name: "a b"}, groupkv.ReasonKeyInvalid},
		{kvm{"op": "incr", "key": "{{ src.sender.name }}"}, ParticipantValue{ID: 1, Name: strings.Repeat("k", 257)}, groupkv.ReasonTooLarge},
		{kvm{"op": "set", "key": "k", "value": "{{ src.sender.name }}"}, ParticipantValue{ID: 1, Name: long}, groupkv.ReasonTooLarge},
		{kvm{"op": "incr", "key": "k", "amount": "{{ src.sender.name }}"}, ParticipantValue{ID: 1, Name: "1.5"}, groupkv.ReasonNotInteger},
		{kvm{"op": "set", "key": "k", "value": "v", "expiry": "seconds", "expires_in": "{{ src.sender.name }}"}, ParticipantValue{ID: 1, Name: "0"}, groupkv.ReasonNotInteger},
	}
	for _, tc := range cases {
		env := &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}}
		res, err := k.Run(context.Background(), env, kvCfg(t, KindKVWrite, tc.cfg), map[string]Value{"src.sender": tc.sender})
		var ge *groupkv.Error
		if !errors.As(err, &ge) || ge.Reason != tc.reason {
			t.Errorf("%v: err %v", tc.cfg, err)
		}
		if len(env.calls) != 0 {
			t.Errorf("%v: env.KV called", tc.cfg)
		}
		if res.Step.KV == nil || res.Step.KV.Op == "" || len(res.Step.KV.Args) == 0 || res.Step.KV.Result != nil {
			t.Errorf("%v: trace %+v", tc.cfg, res.Step.KV)
		}
	}
}

func TestKVRunFailures(t *testing.T) {
	k := mustKind(t, KindKVWrite)
	c := kvCfg(t, KindKVWrite, kvm{"op": "incr", "key": "warn:{{ src.sender.id }}"})
	env := &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}, out: KVOutcome{Waited: 2 * time.Second}, err: &groupkv.Error{Reason: groupkv.ReasonBusy}}
	res, err := k.Run(context.Background(), env, c, map[string]Value{"src.sender": ParticipantValue{ID: 42}})
	var ge *groupkv.Error
	if !errors.As(err, &ge) || ge.Reason != groupkv.ReasonBusy || res.Port != "" {
		t.Fatalf("err %v res %+v", err, res)
	}
	if tr := res.Step.KV; tr == nil || tr.Op != "incr" || tr.Waited != 2*time.Second || !reflect.DeepEqual(tr.Args, map[string]string{"key": "warn:42", "amount": "1"}) || tr.Result != nil {
		t.Fatalf("trace %+v", res.Step.KV)
	}

	value := "{{ src.sender.id / src.sender.bio }}"
	bad := kvCfg(t, KindKVWrite, kvm{"op": "set", "key": "k", "value": value})
	env = &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}}
	res, err = k.Run(context.Background(), env, bad, map[string]Value{"src.sender": ParticipantValue{ID: 42}})
	var ee *ExprError
	if !errors.As(err, &ee) || len(env.calls) != 0 {
		t.Fatalf("render err %v calls %d", err, len(env.calls))
	}
	tr := res.Step.KV
	if tr == nil || tr.Op != "set" || !reflect.DeepEqual(tr.Args, map[string]string{"key": "k"}) || tr.Error == nil || tr.ErrorField != "value" {
		t.Fatalf("render trace %+v", tr)
	}
	if tr.Error.From < 0 || tr.Error.To > len(value) || ee.Issue != *tr.Error {
		t.Fatalf("issue %+v in %q", tr.Error, value)
	}
}

func TestKVExprValue(t *testing.T) {
	cmd, _ := groupkv.Lookup("GET")
	v := KVValue{Cmd: cmd, Result: groupkv.Result{Fields: map[string]any{"exists": true, "value": "3", "number": int64(3), "bool": nil, "full": false}}}
	sh, val := ExprValue(v, TypeKV, material.Chat{})
	if !reflect.DeepEqual(sh, cmd.Shape()) || !reflect.DeepEqual(val, v.Result.Fields) {
		t.Fatalf("ExprValue %+v %+v", sh, val)
	}
	if _, ok := FieldTable[TypeKV]; ok {
		t.Error("kv in FieldTable")
	}
	if _, ok := TypeGroups[TypeKV]; ok {
		t.Error("kv in TypeGroups")
	}
}

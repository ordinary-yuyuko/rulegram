package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/rulegram/internal/condexpr"
	"github.com/madousho-ai/rulegram/internal/groupkv"
	"github.com/madousho-ai/rulegram/internal/material"
)

func kvCfg(t *testing.T, kind, command string) *KVConfig {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"command": command, "max_wait": 10})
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
	line := "INCRBY warn:{{ src.sender.id }} {{ d1.ad.answer == \"yes\" ? 2 : 1 }}"
	c := kvCfg(t, KindKVWrite, line)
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
	var _ RefConfig = c
	if f, text, tpl := c.RefText(); f != "command" || text != line || !tpl {
		t.Errorf("RefText %q %q %v", f, text, tpl)
	}
	renamed := kvCfg(t, KindKVWrite, strings.ReplaceAll(line, "d1.", "dd.")+"")
	if renamed.Refs[1].Root != "dd" || renamed.Refs[1].Port != "dd" {
		t.Errorf("renamed refs %+v", renamed.Refs)
	}
	sh, ok := k.Shape(c, "")
	if !ok || !reflect.DeepEqual(sh, c.Cmd.Shape()) || sh.Fields["value"].Kind != condexpr.KindNumber {
		t.Errorf("shape %+v %v", sh, ok)
	}
	rsh, _ := mustKind(t, KindKVRead).Shape(kvCfg(t, KindKVRead, "GET k"), "")
	if !rsh.Fields["number"].Nullable || rsh.Fields["exists"].Kind != condexpr.KindBool {
		t.Errorf("GET shape %+v", rsh)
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
		{KindKVWrite, `{"command":"INCR k"}`, "max_wait", CodeRequired},
		{KindKVWrite, `{"command":"INCR k","max_wait":0}`, "max_wait", CodeOutOfRange},
		{KindKVWrite, `{"command":"INCR k","max_wait":61}`, "max_wait", CodeOutOfRange},
		{KindKVWrite, `{"max_wait":10}`, "command", CodeRequired},
		{KindKVWrite, `{"command":"   ","max_wait":10}`, "command", CodeRequired},
		{KindKVRead, `{"command":"SET k 1","max_wait":10}`, "command", groupkv.CodeWrongNode},
		{KindKVWrite, `{"command":"GET k","max_wait":10}`, "command", groupkv.CodeWrongNode},
		{KindKVWrite, `{"command":"FLUSHALL","max_wait":10}`, "command", groupkv.CodeUnknownCommand},
		{KindKVWrite, `{"command":"SET k \"a","max_wait":10}`, "command", groupkv.CodeSyntax},
		{KindKVWrite, `{"command":"SET k {{ src.sender.id","max_wait":10}`, "command", condexpr.CodeTplUnclosed},
		{KindKVWrite, `{"command":"INCR k","max_wait":10,"extra":1}`, "extra", ""},
	}
	for _, tc := range cases {
		errs := parse(tc.kind, tc.raw)
		if len(errs) == 0 || errs[0].Path != tc.path || (tc.code != "" && errs[0].Code != tc.code) {
			t.Errorf("%s %s: errs %+v", tc.kind, tc.raw, errs)
			continue
		}
		if tc.path == "command" && tc.code != CodeRequired && (errs[0].From == nil || errs[0].To == nil) {
			t.Errorf("%s: no position %+v", tc.raw, errs[0])
		}
	}
	c := kvCfg(t, KindKVWrite, "set k 1 ex 5 nx")
	if c.MaxWait != 10 || c.Cmd.Name != "SET" || c.Command != "set k 1 ex 5 nx" {
		t.Errorf("config %+v", c)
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
	c := kvCfg(t, KindKVWrite, "SET note:{{ src.sender.id }} {{ src.sender.name }}")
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
	if tr == nil || tr.Command != "SET" || !tr.Write || tr.Waited != 1500*time.Millisecond || !reflect.DeepEqual(tr.Args, []string{"note:42", "x EX 1"}) ||
		tr.Result == nil || tr.Result.Fields["ok"] != true || tr.Error != nil {
		t.Fatalf("trace %+v", tr)
	}

	opts := kvCfg(t, KindKVWrite, "SET cd:{{ src.sender.id }} 1 EX 600 NX")
	env = &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}, out: KVOutcome{Result: groupkv.Result{Fields: map[string]any{"ok": true, "full": false}}, DryRun: true}}
	res, err = k.Run(context.Background(), env, opts, map[string]Value{"src.sender": ParticipantValue{ID: 42}})
	if err != nil || !reflect.DeepEqual(res.Step.KV.Args, []string{"cd:42", "1", "EX", "600", "NX"}) || !res.Step.KV.DryRun {
		t.Fatalf("opts trace %+v %v", res.Step.KV, err)
	}
	if got := env.calls[0].req.Args; len(got) != 2 {
		t.Fatalf("options passed as args: %q", got)
	}
}

func TestKVRunChecksBeforeEnv(t *testing.T) {
	k := mustKind(t, KindKVWrite)
	long := strings.Repeat("a", 4097)
	cases := []struct {
		line   string
		sender ParticipantValue
		reason string
	}{
		{"INCR {{ src.sender.username }}", ParticipantValue{ID: 1}, groupkv.ReasonKeyEmpty},
		{"INCR {{ src.sender.name }}", ParticipantValue{ID: 1, Name: "a b"}, groupkv.ReasonKeyInvalid},
		{"INCR {{ src.sender.name }}", ParticipantValue{ID: 1, Name: strings.Repeat("k", 257)}, groupkv.ReasonTooLarge},
		{"SET k {{ src.sender.name }}", ParticipantValue{ID: 1, Name: long}, groupkv.ReasonTooLarge},
		{"INCRBY k {{ src.sender.name }}", ParticipantValue{ID: 1, Name: "1.5"}, groupkv.ReasonNotInteger},
	}
	for _, tc := range cases {
		env := &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}}
		res, err := k.Run(context.Background(), env, kvCfg(t, KindKVWrite, tc.line), map[string]Value{"src.sender": tc.sender})
		var ge *groupkv.Error
		if !errors.As(err, &ge) || ge.Reason != tc.reason {
			t.Errorf("%s: err %v", tc.line, err)
		}
		if len(env.calls) != 0 {
			t.Errorf("%s: env.KV called", tc.line)
		}
		if res.Step.KV == nil || res.Step.KV.Command == "" || len(res.Step.KV.Args) == 0 || res.Step.KV.Result != nil {
			t.Errorf("%s: trace %+v", tc.line, res.Step.KV)
		}
	}
}

func TestKVRunFailures(t *testing.T) {
	k := mustKind(t, KindKVWrite)
	c := kvCfg(t, KindKVWrite, "INCR warn:{{ src.sender.id }}")
	env := &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}, out: KVOutcome{Waited: 2 * time.Second}, err: &groupkv.Error{Reason: groupkv.ReasonBusy}}
	res, err := k.Run(context.Background(), env, c, map[string]Value{"src.sender": ParticipantValue{ID: 42}})
	var ge *groupkv.Error
	if !errors.As(err, &ge) || ge.Reason != groupkv.ReasonBusy || res.Port != "" {
		t.Fatalf("err %v res %+v", err, res)
	}
	if tr := res.Step.KV; tr == nil || tr.Command != "INCR" || tr.Waited != 2*time.Second || !reflect.DeepEqual(tr.Args, []string{"warn:42"}) || tr.Result != nil {
		t.Fatalf("trace %+v", res.Step.KV)
	}

	bad := kvCfg(t, KindKVWrite, "SET k {{ src.sender.id / src.sender.bio }}")
	env = &kvEnv{fakeEnv: fakeEnv{snap: runSnap()}}
	res, err = k.Run(context.Background(), env, bad, map[string]Value{"src.sender": ParticipantValue{ID: 42}})
	var ee *ExprError
	if !errors.As(err, &ee) || len(env.calls) != 0 {
		t.Fatalf("render err %v calls %d", err, len(env.calls))
	}
	tr := res.Step.KV
	if tr == nil || tr.Command != "SET" || tr.Args == nil || len(tr.Args) != 0 || tr.Error == nil {
		t.Fatalf("render trace %+v", tr)
	}
	start := strings.Index(bad.Command, "{{")
	if tr.Error.From < start || tr.Error.To > len(bad.Command) || ee.Issue != *tr.Error {
		t.Fatalf("issue %+v in %q", tr.Error, bad.Command)
	}
}

func TestKVExprValue(t *testing.T) {
	cmd, _ := groupkv.Parse("GET k", false)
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

package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/madousho-ai/rulegram/internal/condexpr"
	"github.com/madousho-ai/rulegram/internal/groupkv"
)

const (
	KVMaxWaitMin = 1
	KVMaxWaitMax = 60
)

type KVConfig struct {
	Command string
	MaxWait int
	Cmd     groupkv.Command
	Refs    []RefInput
	src     refSource
}

func (c *KVConfig) RefInputs() []RefInput { return c.Refs }

func (c *KVConfig) RefText() (string, string, bool) { return "command", c.Command, true }

type KVValue struct {
	Cmd    groupkv.Command
	Result groupkv.Result
}

type KVTrace struct {
	Command string
	Args    []string
	Write   bool
	DryRun  bool
	Waited  time.Duration
	Result  *groupkv.Result
	Error   *condexpr.Issue
}

type kvNode struct {
	kind  string
	write bool
}

func (n kvNode) Name() string { return n.kind }

func (kvNode) RefPrefix() string { return "kvdb" }

func (n kvNode) ParseConfig(raw json.RawMessage, src *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	rs := newRefSource(src)
	c := KVConfig{src: rs}
	if s, ok := o.str("command"); ok {
		c.Command = s
		cmd, issues := groupkv.Parse(s, n.write)
		for _, is := range issues {
			from, to := is.From, is.To
			fe := FieldError{Path: "command", Code: is.Code, Param: is.Param, Detail: is.Detail}
			if is.Code != CodeRequired {
				fe.From, fe.To = &from, &to
			}
			errs = append(errs, fe)
		}
		if len(issues) == 0 {
			c.Cmd = cmd
			c.Command, c.Refs = parseTemplateField(o, "command", rs, &errs)
		}
	}
	w, _ := o.intIn("max_wait", KVMaxWaitMin, KVMaxWaitMax)
	c.MaxWait = int(w)
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func (kvNode) Ports(c Config) []Port {
	ps := []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: PortResult, Kind: PortVar, Type: TypeKV},
	}
	if kc, ok := c.(*KVConfig); ok && kc != nil {
		for _, r := range kc.Refs {
			ps = append(ps, Port{Name: r.Port, Kind: PortDataIn, Type: TypeRef, Required: true})
		}
	}
	return ps
}

func (kvNode) AcceptsNil() bool { return true }

func (kvNode) Shape(c Config, _ string) (condexpr.Shape, bool) {
	kc, ok := c.(*KVConfig)
	if !ok || kc == nil {
		return condexpr.Shape{}, false
	}
	return kc.Cmd.Shape(), true
}

func (kvNode) RefVar(string) string { return PortResult }

func (kvNode) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (n kvNode) Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error) {
	kc, ok := c.(*KVConfig)
	if !ok || kc == nil {
		return Result{}, fmt.Errorf("nodes: %s config is %T", n.kind, c)
	}
	cmd := kc.Cmd
	tr := &KVTrace{Command: cmd.Name, Write: cmd.Write, Args: []string{}}
	scope, values := refValues(ctx, env, kc.src, kc.Refs, in)
	args := make([][]byte, len(cmd.Args))
	texts := make([]string, len(cmd.Args))
	for i, a := range cmd.Args {
		r, iss := condexpr.Render(a.Text, scope, values)
		if iss != nil {
			is := *iss
			is.From, is.To = a.LinePos(is.From), a.LinePos(is.To)
			tr.Error = &is
			return Result{Step: StepOutput{KV: tr}}, &ExprError{Issue: is}
		}
		args[i], texts[i] = []byte(r.Text), r.Text
	}
	tr.Args = append(texts, cmd.Opts...)
	if err := groupkv.CheckArgs(cmd, args); err != nil {
		return Result{Step: StepOutput{KV: tr}}, err
	}
	out, err := env.KV(ctx, KVRequest{Cmd: cmd, Args: args, MaxWait: time.Duration(kc.MaxWait) * time.Second})
	tr.Waited, tr.DryRun = out.Waited, out.DryRun
	if err != nil {
		return Result{Step: StepOutput{KV: tr}}, err
	}
	res := out.Result
	tr.Result = &res
	return Result{Port: PortOut, Vars: map[string]Value{PortResult: KVValue{Cmd: cmd, Result: res}}, Step: StepOutput{KV: tr}}, nil
}

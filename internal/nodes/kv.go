package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
)

const (
	KVMaxWaitMin = 1
	KVMaxWaitMax = 60
)

const (
	KVIfAlways  = "always"
	KVIfAbsent  = "absent"
	KVIfPresent = "present"

	KVExpiryClear   = "clear"
	KVExpiryKeep    = "keep"
	KVExpirySeconds = "seconds"
)

var kvTemplateFields = []string{"key", "member", "field", "value", "amount", "seconds", "expires_in"}

type KVField struct {
	Name string
	Text string
}

type KVConfig struct {
	Op        string
	Key       string
	Fields    []KVField
	ExpiresIn *KVField
	MaxWait   int
	Cmd       groupkv.Command
	Refs      []RefInput
	src       refSource
}

func (c *KVConfig) RefInputs() []RefInput { return c.Refs }

func (c *KVConfig) RefTexts() []RefText {
	out := make([]RefText, 0, len(c.Fields)+1)
	for _, f := range c.Fields {
		out = append(out, RefText{Field: f.Name, Text: f.Text, Template: true})
	}
	if c.ExpiresIn != nil {
		out = append(out, RefText{Field: c.ExpiresIn.Name, Text: c.ExpiresIn.Text, Template: true})
	}
	return out
}

type KVValue struct {
	Cmd    groupkv.Command
	Result groupkv.Result
}

type KVTrace struct {
	Op         string
	Args       map[string]string
	Write      bool
	DryRun     bool
	Waited     time.Duration
	Result     *groupkv.Result
	Error      *condexpr.Issue
	ErrorField string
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
	used := map[string]bool{}
	if op, ok := o.str("op"); ok {
		cmd, known := groupkv.OpCommand(op, n.write)
		if !known {
			o.fail("op", CodeUnknownValue)
		} else {
			c.Op, c.Cmd = op, cmd
			for i, name := range cmd.Params() {
				used[name] = true
				text, ok := n.templateField(o, name, rs, &errs, &c.Refs)
				if !ok {
					if name != "amount" || o.has(name) {
						continue
					}
					text = "1"
				}
				if name == "key" {
					c.Key = text
				}
				c.Fields = append(c.Fields, KVField{Name: name, Text: text})
				if !isTemplate(text) {
					if fe, bad := checkKVParam(cmd, i, name, text); bad {
						errs = append(errs, fe)
					}
				}
			}
			if op == "set" {
				used["if"], used["expiry"] = true, true
				c.parseSetOptions(n, o, rs, &errs, used)
			}
		}
	}
	for _, name := range append(kvTemplateFields, "if", "expiry") {
		if c.Op == "" {
			o.get(name)
		} else if !used[name] {
			o.forbid(name)
		}
	}
	w := o.intIn("max_wait", KVMaxWaitMin, KVMaxWaitMax)
	c.MaxWait = int(w)
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func checkKVParam(cmd groupkv.Command, i int, name, text string) (FieldError, bool) {
	if reason := groupkv.CheckParam(cmd, i, []byte(text)); reason != "" {
		if reason == groupkv.ReasonKeyEmpty {
			reason = groupkv.CodeKeyInvalid
		}
		return spanError(name, reason, text), true
	}
	if name == "seconds" {
		if _, ok := groupkv.ParsePositive([]byte(text), time.Second); !ok {
			return spanError(name, CodeOutOfRange, text), true
		}
	}
	return FieldError{}, false
}

func (c *KVConfig) parseSetOptions(n kvNode, o *obj, rs refSource, errs *[]FieldError, used map[string]bool) {
	switch v := optEnum(o, "if", KVIfAlways, KVIfAbsent, KVIfPresent); v {
	case KVIfAbsent:
		c.Cmd.NX = true
	case KVIfPresent:
		c.Cmd.XX = true
	}
	switch optEnum(o, "expiry", KVExpiryClear, KVExpiryKeep, KVExpirySeconds) {
	case KVExpiryKeep:
		c.Cmd.KeepTTL = true
	case KVExpirySeconds:
		used["expires_in"] = true
		text, ok := n.templateField(o, "expires_in", rs, errs, &c.Refs)
		if !ok {
			return
		}
		c.ExpiresIn = &KVField{Name: "expires_in", Text: text}
		if !isTemplate(text) {
			ttl, ok := groupkv.ParsePositive([]byte(text), time.Second)
			if !ok {
				*errs = append(*errs, spanError("expires_in", groupkv.CodeNotInteger, text))
				return
			}
			c.Cmd.TTL = ttl
		}
	}
}

func optEnum(o *obj, key string, def string, allowed ...string) string {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		return def
	}
	s, ok := o.str(key)
	if !ok {
		return def
	}
	if s == def {
		return s
	}
	if slices.Contains(allowed, s) {
		return s
	}
	o.fail(key, CodeUnknownValue)
	return def
}

func (kvNode) templateField(o *obj, name string, rs refSource, errs *[]FieldError, refs *[]RefInput) (string, bool) {
	if raw, ok := o.fields[name]; !ok || isNull(raw) {
		o.get(name)
		if name != "amount" {
			o.fail(name, CodeRequired)
		}
		return "", false
	}
	n := len(*errs)
	text, rf := parseTemplateField(o, name, rs, errs)
	if len(*errs) > n {
		return "", false
	}
	for _, r := range rf {
		r.In = name
		dup := false
		for _, have := range *refs {
			dup = dup || have.Port == r.Port
		}
		if !dup {
			*refs = append(*refs, r)
		}
	}
	return text, true
}

func isTemplate(text string) bool {
	return strings.Contains(text, "{{")
}

func spanError(field, code, text string) FieldError {
	from, to := 0, utf16Len(text)
	return FieldError{Path: field, Code: code, From: &from, To: &to}
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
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
	tr := &KVTrace{Op: kc.Op, Write: cmd.Write, Args: map[string]string{}}
	scope, values := refValues(ctx, env, kc.src, kc.Refs, in)
	render := func(f KVField) ([]byte, error) {
		r, iss := condexpr.Render(f.Text, scope, values)
		if iss != nil {
			tr.Error, tr.ErrorField = iss, f.Name
			return nil, &ExprError{Issue: *iss}
		}
		tr.Args[f.Name] = r.Text
		return []byte(r.Text), nil
	}
	args := make([][]byte, len(kc.Fields))
	for i, f := range kc.Fields {
		b, err := render(f)
		if err != nil {
			return Result{Step: StepOutput{KV: tr}}, err
		}
		args[i] = b
	}
	var ttl []byte
	if kc.ExpiresIn != nil {
		b, err := render(*kc.ExpiresIn)
		if err != nil {
			return Result{Step: StepOutput{KV: tr}}, err
		}
		ttl = b
	}
	if err := groupkv.CheckArgs(cmd, args); err != nil {
		return Result{Step: StepOutput{KV: tr}}, err
	}
	if kc.ExpiresIn != nil {
		d, ok := groupkv.ParsePositive(ttl, time.Second)
		if !ok {
			return Result{Step: StepOutput{KV: tr}}, &groupkv.Error{Reason: groupkv.ReasonNotInteger}
		}
		cmd.TTL = d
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

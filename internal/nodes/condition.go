package nodes

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
)

type ConditionConfig struct {
	Expr   string
	SrcRef string
	Refs   []RefInput
	src    refSource
}

func (c *ConditionConfig) FromSource(r RefInput) bool {
	return c.SrcRef != "" && r.Root == c.SrcRef
}

func (c *ConditionConfig) RefInputs() []RefInput { return c.Refs }

func (c *ConditionConfig) RefTexts() []RefText {
	return []RefText{{Field: "expr", Text: c.Expr, Template: false}}
}

type ConditionOutput struct {
	Expr   string
	Result *bool
	Reads  []condexpr.Read
	Error  *condexpr.Issue
}

type ExprError struct {
	Issue condexpr.Issue
}

func (e *ExprError) Error() string { return "nodes: condition " + e.Issue.Code }

type condition struct{}

func (condition) Name() string { return KindCondition }

func (condition) RefPrefix() string { return "c" }

func (condition) ParseConfig(raw json.RawMessage, src *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	rs := newRefSource(src)
	c := ConditionConfig{SrcRef: rs.Ref, src: rs}
	if s, ok := o.str("expr"); ok {
		if s == "" {
			o.fail("expr", CodeRequired)
		} else if refs, iss := condexpr.Refs(s); iss != nil {
			from, to := iss.From, iss.To
			errs = append(errs, FieldError{Path: "expr", Code: iss.Code, From: &from, To: &to, Param: iss.Param, Detail: iss.Detail})
		} else {
			c.Expr = s
			c.Refs = refInputs(refs, rs)
		}
	}
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func (condition) Ports(c Config) []Port {
	ps := []Port{{Name: PortIn, Kind: PortExecIn, Required: true}}
	if cc, ok := c.(*ConditionConfig); ok && cc != nil {
		for _, r := range cc.Refs {
			ps = append(ps, Port{Name: r.Port, Kind: PortDataIn, Type: TypeRef, Required: true})
		}
	}
	return append(ps, Port{Name: PortYes, Kind: PortExecOut}, Port{Name: PortNo, Kind: PortExecOut})
}

func (condition) AcceptsNil() bool { return true }

func (condition) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (condition) RefVar(string) string { return "" }

func (condition) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (condition) Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error) {
	cc, ok := c.(*ConditionConfig)
	if !ok || cc == nil {
		return Result{}, fmt.Errorf("nodes: condition config is %T", c)
	}
	scope, values := refValues(ctx, env, cc.src, cc.Refs, in)
	// 每次执行都按这次的值重新编译、不缓存：保存之后LLM上游的协议可能变了，只有用这次的形状重新编译，才报得出「字段不存在」，而不是读到一个空值。
	res, iss := condexpr.Eval(cc.Expr, scope, values)
	out := &ConditionOutput{Expr: cc.Expr, Reads: res.Reads}
	if iss != nil {
		out.Error = iss
		return Result{Step: StepOutput{Condition: out}}, &ExprError{Issue: *iss}
	}
	v := res.Value
	out.Result = &v
	port := PortNo
	if v {
		port = PortYes
	}
	return Result{Port: port, Step: StepOutput{Condition: out}}, nil
}

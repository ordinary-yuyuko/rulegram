package nodes

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
)

type StopConfig struct{}

type stop struct{}

func (stop) Name() string { return KindStop }

func (stop) RefPrefix() string { return "s" }

func (stop) ParseConfig(raw json.RawMessage, _ *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &StopConfig{}, nil
}

func (stop) Ports(Config) []Port {
	return []Port{{Name: PortIn, Kind: PortExecIn, Required: true}, {Name: PortOut, Kind: PortExecOut}}
}

func (stop) AcceptsNil() bool { return false }

func (stop) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (stop) RefVar(string) string { return "" }

func (stop) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (stop) Run(_ context.Context, env Env, _ Config, _ map[string]Value) (Result, error) {
	env.StopFolder()
	return Result{Port: PortOut}, nil
}

package nodes

import (
	"context"
	"encoding/json"
)

type StopConfig struct{}

type stop struct{}

func (stop) Name() string { return KindStop }

func (stop) ParseConfig(raw json.RawMessage, _ *EventSourceConfig) (Config, []FieldError) {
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

func (stop) Inputs(Config) []string  { return []string{PortIn} }
func (stop) Outputs(Config) []string { return []string{PortOut} }

func (stop) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (stop) Run(_ context.Context, env Env, _ Config) (string, StepOutput, error) {
	env.StopFolder()
	return PortOut, StepOutput{}, nil
}

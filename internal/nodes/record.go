package nodes

import (
	"context"
	"encoding/json"
)

type RecordSinkConfig struct {
	Label *string
}

type recordSink struct{}

func (recordSink) Name() string { return KindRecordSink }

func (recordSink) ParseConfig(raw json.RawMessage, _ *EventSourceConfig) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	var c RecordSinkConfig
	if v, ok := o.get("label"); !ok {
		o.fail("label", CodeRequired)
	} else if !isNull(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			o.fail("label", CodeUnknownValue)
		} else if code := labelName(s); code != "" {
			o.fail("label", code)
		} else {
			c.Label = &s
		}
	}
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func (recordSink) Inputs(Config) []string  { return []string{PortIn} }
func (recordSink) Outputs(Config) []string { return nil }

func (recordSink) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (recordSink) Run(context.Context, Env, Config) (string, StepOutput, error) {
	return "", StepOutput{}, errNotImplemented
}

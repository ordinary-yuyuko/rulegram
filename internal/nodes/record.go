package nodes

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
)

type RecordSinkConfig struct {
	Label *string
}

type recordSink struct{}

func (recordSink) Name() string { return KindRecordSink }

func (recordSink) RefPrefix() string { return "r" }

func (recordSink) ParseConfig(raw json.RawMessage, _ *Source) (Config, []FieldError) {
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

func (recordSink) Ports(Config) []Port {
	return []Port{{Name: PortIn, Kind: PortExecIn, Required: true}, {Name: PortOut, Kind: PortExecOut}}
}

func (recordSink) AcceptsNil() bool { return false }

func (recordSink) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (recordSink) RefVar(string) string { return "" }

func (recordSink) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (recordSink) Run(context.Context, Env, Config, map[string]Value) (Result, error) {
	return Result{Port: PortOut}, nil
}

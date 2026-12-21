package nodes

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
)

const (
	MaxLabelsPerNode   = 10
	MaxLabelsPerRecord = 10
)

type AddLabelsConfig struct {
	Labels []string
}

type addLabels struct{}

func (addLabels) Name() string { return KindAddLabels }

func (addLabels) RefPrefix() string { return "l" }

func (addLabels) ParseConfig(raw json.RawMessage, _ *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	var c AddLabelsConfig
	if items, ok := o.array("labels"); ok {
		switch {
		case len(items) == 0:
			o.fail("labels", CodeRequired)
		case len(items) > MaxLabelsPerNode:
			o.fail("labels", CodeTooMany)
		default:
			seen := map[string]bool{}
			for i, it := range items {
				key := join("labels", idx(i))
				var s string
				if err := json.Unmarshal(it, &s); err != nil {
					o.fail(key, CodeUnknownValue)
					continue
				}
				if code := labelName(s); code != "" {
					o.fail(key, code)
					continue
				}
				if seen[s] {
					o.fail(key, CodeDuplicate)
					continue
				}
				seen[s] = true
				c.Labels = append(c.Labels, s)
			}
		}
	}
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func (addLabels) Ports(Config) []Port {
	return []Port{{Name: PortIn, Kind: PortExecIn, Required: true}, {Name: PortOut, Kind: PortExecOut}}
}

func (addLabels) AcceptsNil() bool { return false }

func (addLabels) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (addLabels) RefVar(string) string { return "" }

func (addLabels) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (addLabels) Run(_ context.Context, _ Env, c Config, _ map[string]Value) (Result, error) {
	return Result{Port: PortOut, Step: StepOutput{Labels: append([]string(nil), c.(*AddLabelsConfig).Labels...)}}, nil
}

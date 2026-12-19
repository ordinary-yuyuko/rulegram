package nodes

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

const (
	UpstreamPlatform = "platform"
	UpstreamGroup    = "group"
)

const maxModelID = 200

var blocksByEvent = map[string][]string{
	EventMessage:    {"sender", "reply", "message"},
	EventMemberJoin: {"member", "join"},
}

func DefaultBlocks(event string) []string {
	switch event {
	case EventMessage:
		return []string{"message", "sender"}
	case EventMemberJoin:
		return []string{"member", "join"}
	}
	return nil
}

type Option struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Question struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Instructions string   `json:"instructions"`
	Options      []Option `json:"options"`
}

type DecisionConfig struct {
	LLMUpstream llmupstreams.LLMUpstreamRef
	Model       llmupstreams.ModelChoice
	Blocks      []string
	Questions   []Question
}

type decision struct{}

func (decision) Name() string { return KindDecision }

func (decision) ParseConfig(raw json.RawMessage, src *EventSourceConfig) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	var c DecisionConfig

	upKind := ""
	if up, ok := o.sub("llm_upstream"); ok {
		if k, ok := up.str("kind"); ok {
			if k == UpstreamPlatform || k == UpstreamGroup {
				upKind = k
			} else {
				up.fail("kind", CodeUnknownValue)
			}
		}
		c.LLMUpstream.Kind = upKind
		c.LLMUpstream.ID, _ = up.int("id")
		up.finish()
	}

	if m, ok := o.sub("model"); ok {
		switch upKind {
		case UpstreamPlatform:
			c.Model.PresetID, _ = m.int("preset_id")
			m.forbid("model_id")
		case UpstreamGroup:
			m.forbid("preset_id")
			if s, ok := m.str("model_id"); ok {
				s = strings.TrimSpace(s)
				switch {
				case s == "":
					m.fail("model_id", CodeRequired)
				case llmclient.ValidModelID(s):
					c.Model.ModelID = s
				case textLen(s, maxModelID) == CodeTooLong:
					m.fail("model_id", CodeTooLong)
				default:
					m.fail("model_id", CodeInvalidChars)
				}
			}
		default:
			m.get("preset_id")
			m.get("model_id")
		}
		if raw, ok := m.get("extra_params"); ok && !isNull(raw) {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				m.fail("extra_params", CodeNotObject)
			} else if norm, code := llmclient.NormalizeParams(s); code == llmclient.ParamsTooLarge {
				m.fail("extra_params", CodeTooLong)
			} else if code != "" {
				m.fail("extra_params", CodeNotObject)
			} else {
				c.Model.ExtraParams = json.RawMessage(norm)
			}
		}
		m.finish()
	}

	if blocks, ok := o.array("blocks"); ok {
		if len(blocks) == 0 {
			o.fail("blocks", CodeRequired)
		}
		seen := map[string]bool{}
		for i, b := range blocks {
			p := "blocks/" + idx(i)
			var s string
			if err := json.Unmarshal(b, &s); err != nil || !knownBlock(s) {
				errs = append(errs, FieldError{p, CodeUnknownValue})
				continue
			}
			if seen[s] {
				errs = append(errs, FieldError{p, CodeDuplicate})
				continue
			}
			seen[s] = true
			if src != nil && !contains(blocksByEvent[src.Event], s) {
				errs = append(errs, FieldError{p, CodeMaterialMismatch})
				continue
			}
			c.Blocks = append(c.Blocks, s)
		}
	}

	if qs, ok := o.array("questions"); ok {
		switch {
		case len(qs) == 0:
			o.fail("questions", CodeRequired)
		case len(qs) > MaxQuestions:
			o.fail("questions", CodeTooMany)
		default:
			seen := map[string]bool{}
			for i, qr := range qs {
				if q, ok := parseQuestion(qr, "questions/"+idx(i), &errs, seen); ok {
					c.Questions = append(c.Questions, q)
				}
			}
		}
	}
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func parseQuestion(raw json.RawMessage, path string, errs *[]FieldError, seen map[string]bool) (Question, bool) {
	n := len(*errs)
	q, ok := parseObj(raw, path, errs)
	if !ok {
		return Question{}, false
	}
	var out Question
	if s, ok := q.str("name"); ok {
		if code := identName(s); code != "" {
			q.fail("name", code)
		} else if seen[s] {
			q.fail("name", CodeDuplicate)
		} else {
			seen[s] = true
			out.Name = s
		}
	}
	if t, ok := q.str("type"); ok {
		if t != llmclient.TypeYesNo && t != llmclient.TypeChoice {
			q.fail("type", CodeUnknownValue)
		} else {
			out.Type = t
		}
	}
	if s, ok := q.str("instructions"); ok {
		if s == "" {
			q.fail("instructions", CodeRequired)
		} else if code := textLen(s, MaxInstructions); code != "" {
			q.fail("instructions", code)
		} else {
			out.Instructions = s
		}
	}
	var opts []json.RawMessage
	if raw, ok := q.get("options"); ok && !isNull(raw) {
		if err := json.Unmarshal(raw, &opts); err != nil {
			q.fail("options", CodeUnknownValue)
		}
	}
	switch out.Type {
	case llmclient.TypeYesNo:
		if len(opts) > 0 {
			q.fail("options", CodeNotApplicable)
		}
	case llmclient.TypeChoice:
		switch {
		case len(opts) == 0:
			q.fail("options", CodeRequired)
		case len(opts) > MaxOptions:
			q.fail("options", CodeTooMany)
		default:
			names := map[string]bool{}
			for i, or := range opts {
				op, ok := parseObj(or, path+"/options/"+idx(i), errs)
				if !ok {
					continue
				}
				var opt Option
				if s, ok := op.str("name"); ok {
					if code := identName(s); code != "" {
						op.fail("name", code)
					} else if names[s] {
						op.fail("name", CodeDuplicate)
					} else {
						names[s] = true
						opt.Name = s
					}
				}
				if s, ok := op.str("description"); ok {
					if code := textLen(s, MaxInstructions); code != "" {
						op.fail("description", code)
					}
					opt.Description = s
				}
				op.finish()
				out.Options = append(out.Options, opt)
			}
		}
	}
	q.finish()
	return out, len(*errs) == n
}

func knownBlock(s string) bool {
	for _, bs := range blocksByEvent {
		if contains(bs, s) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (decision) Inputs(Config) []string  { return []string{PortIn} }
func (decision) Outputs(Config) []string { return []string{PortOut} }

func (decision) Warnings(ctx context.Context, chk Checker, groupID int64, c Config) []Warning {
	dc, ok := c.(*DecisionConfig)
	if !ok || chk == nil {
		return nil
	}
	nc, err := chk.Check(ctx, groupID, dc.LLMUpstream, dc.Model)
	if err != nil || !nc.Found || !nc.PresetFound || nc.Reason == "" {
		return nil
	}
	return []Warning{{Code: nc.Reason}}
}

func (decision) Run(context.Context, Env, Config) (string, StepOutput, error) {
	return "", StepOutput{}, errNotImplemented
}

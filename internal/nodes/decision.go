package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
)

const (
	UpstreamPlatform = "platform"
	UpstreamGroup    = "group"
)

const (
	ProfileSkipped = "skipped"
	ProfileFailed  = "failed"
)

const maxModelID = 200

func DefaultBlocks(event string) []string {
	return Events[event].DefaultBlocks
}

type Option struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Question struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Instructions string   `json:"instructions"`
	Yes          string   `json:"yes"`
	No           string   `json:"no"`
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

func (decision) RefPrefix() string { return "d" }

func (decision) ParseConfig(raw json.RawMessage, src *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	var c DecisionConfig
	// 下载的文件在这里带着LLM上游的协议，供导入时对照；看着没用，但删掉这一行，finish() 会让导入的图全部报 unknown_value。
	o.get("protocol")

	upKind := parseUpstream(o, &c)
	if m, ok := o.sub("model"); ok {
		parseModel(m, upKind, &c)
	}
	if blocks, ok := o.array("blocks"); ok {
		parseBlocks(o, blocks, src, &errs, &c)
	}
	if qs, ok := o.array("questions"); ok {
		parseQuestions(o, qs, &errs, &c)
	}
	o.finish()
	if len(errs) > 0 {
		for _, e := range errs {
			if !upstreamPath(e.Path) {
				return nil, errs
			}
		}
		return &c, errs
	}
	return &c, nil
}

func parseUpstream(o *obj, c *DecisionConfig) string {
	upKind := ""
	up, ok := o.sub("llm_upstream")
	if !ok {
		return upKind
	}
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
	return upKind
}

func parseModel(m *obj, upKind string, c *DecisionConfig) {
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

func parseBlocks(o *obj, blocks []json.RawMessage, src *Source, errs *[]FieldError, c *DecisionConfig) {
	if len(blocks) == 0 {
		o.fail("blocks", CodeRequired)
	}
	seen := map[string]bool{}
	for i, b := range blocks {
		p := "blocks/" + idx(i)
		var s string
		if err := json.Unmarshal(b, &s); err != nil || !knownBlock(s) {
			*errs = append(*errs, FieldError{Path: p, Code: CodeUnknownValue})
			continue
		}
		if seen[s] {
			*errs = append(*errs, FieldError{Path: p, Code: CodeDuplicate})
			continue
		}
		seen[s] = true
		if src != nil && src.Config != nil && !contains(Events[src.Config.Event].Blocks, s) {
			*errs = append(*errs, FieldError{Path: p, Code: CodeMaterialMismatch})
			continue
		}
		c.Blocks = append(c.Blocks, s)
	}
}

func parseQuestions(o *obj, qs []json.RawMessage, errs *[]FieldError, c *DecisionConfig) {
	switch {
	case len(qs) == 0:
		o.fail("questions", CodeRequired)
	case len(qs) > MaxQuestions:
		o.fail("questions", CodeTooMany)
	default:
		seen := map[string]bool{}
		for i, qr := range qs {
			if q, ok := parseQuestion(qr, "questions/"+idx(i), errs, seen); ok {
				c.Questions = append(c.Questions, q)
			}
		}
	}
}

func upstreamPath(p string) bool {
	for _, k := range []string{"llm_upstream", "model"} {
		if p == k || strings.HasPrefix(p, k+"/") {
			return true
		}
	}
	return false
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
	parseYesNo(q, &out)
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
		case len(opts) < MinOptions:
			q.fail("options", CodeOutOfRange)
		case len(opts) > MaxOptions:
			q.fail("options", CodeTooMany)
		default:
			out.Options = parseOptions(opts, path, errs)
		}
	}
	q.finish()
	return out, len(*errs) == n
}

func parseYesNo(q *obj, out *Question) {
	for _, k := range []string{"yes", "no"} {
		raw, ok := q.get(k)
		if !ok || isNull(raw) {
			continue
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			q.fail(k, CodeUnknownValue)
			continue
		}
		if code := textLen(s, MaxInstructions); code != "" {
			q.fail(k, code)
			continue
		}
		if s != "" && out.Type == llmclient.TypeChoice {
			q.fail(k, CodeNotApplicable)
			continue
		}
		if k == "yes" {
			out.Yes = s
		} else {
			out.No = s
		}
	}
}

func parseOptions(opts []json.RawMessage, path string, errs *[]FieldError) []Option {
	var out []Option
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
		out = append(out, opt)
	}
	return out
}

func knownBlock(s string) bool {
	for _, ev := range Events {
		bs := ev.Blocks
		if contains(bs, s) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func (decision) Ports(Config) []Port {
	return []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortEvent, Kind: PortDataIn, Type: TypeEvent, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: PortResult, Kind: PortVar, Type: TypeDecision},
	}
}

func (decision) AcceptsNil() bool { return false }

func (decision) Shape(c Config, protocol string) (condexpr.Shape, bool) {
	dc, ok := c.(*DecisionConfig)
	if !ok || dc == nil {
		return condexpr.Shape{}, false
	}
	if protocol == "" {
		return condexpr.Shape{Kind: condexpr.KindAny}, true
	}
	return DecisionValue{Protocol: protocol, Questions: dc.Questions}.Shape(), true
}

func (decision) RefVar(string) string { return PortResult }

type decisionField struct {
	name  string
	when  func(jev, choice bool) bool
	shape func(q Question, jev bool) condexpr.Shape
	value func(a llmclient.Answer) any
}

var decisionFields = []decisionField{
	{
		name: "answer",
		when: func(bool, bool) bool { return true },
		shape: func(q Question, jev bool) condexpr.Shape {
			var vals []string
			if q.Type == llmclient.TypeChoice {
				for _, o := range q.Options {
					vals = append(vals, o.Name)
				}
			} else {
				vals = []string{"yes", "no"}
			}
			if !jev {
				vals = append(vals, "uncertain")
			}
			return condexpr.Shape{Kind: condexpr.KindString, Values: vals}
		},
		value: func(a llmclient.Answer) any { return a.Word() },
	},
	{
		name:  "prob",
		when:  func(jev, _ bool) bool { return jev },
		shape: func(Question, bool) condexpr.Shape { return condexpr.Shape{Kind: condexpr.KindNumber, Unit: true} },
		value: func(a llmclient.Answer) any { return floatOrNil(a.Probability) },
	},
	{
		name: "probs",
		when: func(jev, choice bool) bool { return jev && choice },
		shape: func(q Question, _ bool) condexpr.Shape {
			s := condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
			for _, o := range q.Options {
				s.Fields[o.Name] = condexpr.Shape{Kind: condexpr.KindNumber, Unit: true}
			}
			return s
		},
		value: func(a llmclient.Answer) any {
			m := make(map[string]any, len(a.Probabilities))
			for k, v := range a.Probabilities {
				m[k] = v
			}
			return m
		},
	},
	{
		name:  "confidence",
		when:  func(jev, choice bool) bool { return jev && choice },
		shape: func(Question, bool) condexpr.Shape { return condexpr.Shape{Kind: condexpr.KindNumber, Unit: true} },
		value: func(a llmclient.Answer) any { return floatOrNil(a.Confidence) },
	},
}

func floatOrNil(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func (v DecisionValue) Shape() condexpr.Shape {
	jev := llmclient.IsDecisionProtocol(v.Protocol)
	s := condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
	for _, q := range v.Questions {
		qs := condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
		for _, f := range decisionFields {
			if f.when(jev, q.Type == llmclient.TypeChoice) {
				qs.Fields[f.name] = f.shape(q, jev)
			}
		}
		s.Fields[q.Name] = qs
	}
	return s
}

func (v DecisionValue) Map() map[string]any {
	jev := llmclient.IsDecisionProtocol(v.Protocol)
	m := make(map[string]any, len(v.Questions))
	for _, q := range v.Questions {
		a, ok := v.Answers[q.Name]
		if !ok {
			continue
		}
		qm := map[string]any{}
		for _, f := range decisionFields {
			if f.when(jev, q.Type == llmclient.TypeChoice) {
				qm[f.name] = f.value(a)
			}
		}
		m[q.Name] = qm
	}
	return m
}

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

func (decision) Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error) {
	dc, ok := c.(*DecisionConfig)
	if !ok {
		return Result{}, fmt.Errorf("nodes: decision config is %T", c)
	}
	snap := env.Snapshot()
	switch ev := in[PortEvent].(type) {
	case MessageValue:
		if ev.Message == nil {
			return Result{}, errors.New("nodes: decision event message is nil")
		}
		snap.Message = ev.Message
		if !ev.Current {
			m := *ev.Message
			m.Reply, m.Quote = nil, nil
			snap.Message = &m
		}
	case JoinValue:
		if ev.Join == nil {
			return Result{}, errors.New("nodes: decision event join is nil")
		}
		snap.Join = ev.Join
	case JoinRequestValue:
		if ev.JoinRequest == nil {
			return Result{}, errors.New("nodes: decision event join request is nil")
		}
		snap.JoinRequest = ev.JoinRequest
	default:
		return Result{}, fmt.Errorf("nodes: decision event is %T", in[PortEvent])
	}
	out := &DecisionOutput{LLMUpstream: dc.LLMUpstream, Model: dc.Model.ModelID}
	en := env.Enrich(ctx, snap, dc.Blocks, dc.LLMUpstream)
	imgs := imagesOutput(en)
	out.Missing = en.Missing
	extra := en.Extra
	mat, err := material.Render(snap, dc.Blocks, extra)
	if err != nil {
		return Result{Step: StepOutput{Decision: out, Images: imgs}}, err
	}
	out.Material = mat
	qs := make([]llmclient.Question, len(dc.Questions))
	for i, q := range dc.Questions {
		qs[i] = llmclient.Question{ID: q.Name, Type: q.Type, Instructions: q.Instructions, Yes: q.Yes, No: q.No}
		for _, o := range q.Options {
			qs[i].Options = append(qs[i].Options, llmclient.Option{Name: o.Name, Description: o.Description})
		}
	}
	res, err := env.Invoke(ctx, llmupstreams.InvokeRequest{
		GroupID:     env.GroupID(),
		LLMUpstream: dc.LLMUpstream,
		Model:       dc.Model,
		Content:     mat,
		Questions:   qs,
		TaskRef:     env.TaskID(),
		Images:      en.Images,
	})
	if res.Model != "" {
		out.Model = res.Model
	}
	out.LLMUpstreamName = res.LLMUpstreamName
	out.Response, out.ResponseTruncated = res.Response, res.ResponseTruncated
	out.KeyType = res.KeyType
	out.Requests = res.Requests
	out.InputTokens = res.InputTokens
	out.OutputTokens = res.OutputTokens
	out.Duration = res.Duration
	out.Attempts = res.Attempts
	if qe, ok := errors.AsType[*llmupstreams.QuotaError](err); ok {
		reset := qe.ResetAt
		out.QuotaResetAt = &reset
	}
	if err != nil {
		return Result{Step: StepOutput{Decision: out, Images: imgs}}, err
	}
	out.Answers = res.Answers
	return Result{
		Port: PortOut,
		Vars: map[string]Value{PortResult: DecisionValue{Protocol: res.Protocol, Questions: dc.Questions, Answers: res.Answers}},
		Step: StepOutput{Decision: out, Images: imgs},
	}, nil
}

func imagesOutput(en Enriched) *ImagesOutput {
	if en.Used == nil && en.NoImages == "" {
		return nil
	}
	out := &ImagesOutput{Sent: []SentImage{}, Reason: en.NoImages}
	for _, img := range en.Images {
		out.Sent = append(out.Sent, SentImage{Ref: img.Ref, Image: en.Used[img.Ref]})
	}
	return out
}

func SenderTarget(snap material.Snapshot) int64 {
	switch {
	case snap.JoinRequest != nil:
		return 0
	case snap.Join != nil:
		return snap.Join.Member.ID
	case snap.Message != nil && snap.Message.SenderChat != nil:
		return snap.Message.SenderChat.ID
	case snap.Message != nil && snap.Message.From != nil:
		return snap.Message.From.ID
	}
	return 0
}

func SenderProfile(ctx context.Context, env Env, snap material.Snapshot, blocks []string) (*material.Profile, []Missing) {
	if snap.JoinRequest != nil || (!contains(blocks, "sender") && !contains(blocks, "member")) {
		return nil, nil
	}
	p := env.Profile(ctx, SenderTarget(snap))
	if p.Data != nil {
		return p.Data, nil
	}
	if p.Status != ProfileSkipped {
		return nil, []Missing{{Kind: "sender", Status: ProfileFailed}}
	}
	return nil, nil
}

func (decision) ExportConfig(raw json.RawMessage) (json.RawMessage, error) {
	m, ok := rawObject(raw)
	if !ok {
		return raw, nil
	}
	delete(m, "llm_upstream")
	delete(m, "model")
	return encodeObject(m)
}

func DecisionUpstream(raw json.RawMessage) (llmupstreams.LLMUpstreamRef, bool) {
	m, ok := rawObject(raw)
	if !ok {
		return llmupstreams.LLMUpstreamRef{}, false
	}
	var up struct {
		Kind string `json:"kind"`
		ID   int64  `json:"id"`
	}
	if err := json.Unmarshal(m["llm_upstream"], &up); err != nil || (up.Kind != UpstreamPlatform && up.Kind != UpstreamGroup) {
		return llmupstreams.LLMUpstreamRef{}, false
	}
	return llmupstreams.LLMUpstreamRef{Kind: up.Kind, ID: up.ID}, true
}

func WithDecisionProtocol(raw json.RawMessage, protocol string) (json.RawMessage, error) {
	m, ok := rawObject(raw)
	if !ok {
		return nil, errors.New("nodes: decision config is not an object")
	}
	p, err := json.Marshal(protocol)
	if err != nil {
		return nil, err
	}
	m["protocol"] = p
	return encodeObject(m)
}

func StripDecisionProtocol(raw json.RawMessage) (json.RawMessage, bool, error) {
	m, ok := rawObject(raw)
	if !ok {
		return raw, false, nil
	}
	if _, ok := m["protocol"]; !ok {
		return raw, false, nil
	}
	delete(m, "protocol")
	out, err := encodeObject(m)
	return out, true, err
}

package nodes

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
)

const (
	KindDeleteMessage = actions.ActionDeleteMessage
	KindKick          = actions.ActionKick
	KindBan           = actions.ActionBan
	KindMute          = actions.ActionMute

	KindApproveJoinRequest = actions.ActionApproveJoinRequest
	KindDeclineJoinRequest = actions.ActionDeclineJoinRequest
)

const (
	PortMessage     = "message"
	PortParticipant = "participant"
	PortJoinRequest = "join_request"
)

const MaxMuteSeconds = 31622400

type ActionConfig struct{}

type MuteConfig struct {
	Seconds int
}

type actionNode struct {
	kind  string
	input string
	typ   string
}

func (a actionNode) Name() string { return a.kind }

func (actionNode) RefPrefix() string { return "a" }

func (a actionNode) ParseConfig(raw json.RawMessage, _ *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	var c Config = &ActionConfig{}
	if a.kind == KindMute {
		n, _ := o.intIn("seconds", 0, MaxMuteSeconds)
		c = &MuteConfig{Seconds: int(n)}
	}
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return c, nil
}

func (a actionNode) Ports(Config) []Port {
	return []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: a.input, Kind: PortDataIn, Type: a.typ, Required: true},
	}
}

func (actionNode) AcceptsNil() bool { return false }

func (actionNode) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (actionNode) RefVar(string) string { return "" }

func (actionNode) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (a actionNode) Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error) {
	req := actions.Request{Action: a.kind}
	tr := &ActionTrace{Action: a.kind}
	switch v := in[a.input].(type) {
	case MessageValue:
		if v.Message == nil {
			return Result{}, fmt.Errorf("nodes: %s: empty message", a.kind)
		}
		req.MessageID = v.Message.ID
		id := v.Message.ID
		tr.MessageID = &id
	case ParticipantValue:
		req.Target = &actions.Target{ID: v.ID, Name: v.Name, IsChannel: v.IsChannel}
		t := *req.Target
		tr.Target = &t
	case JoinRequestValue:
		if v.JoinRequest == nil {
			return Result{}, fmt.Errorf("nodes: %s: empty join request", a.kind)
		}
		p := v.JoinRequest.Applicant
		req.Target = &actions.Target{ID: p.ID, Name: p.Name}
		t := *req.Target
		tr.Target = &t
	default:
		return Result{}, fmt.Errorf("nodes: %s: unexpected input %T", a.kind, v)
	}
	if mc, ok := c.(*MuteConfig); ok {
		req.Seconds = mc.Seconds
		s := mc.Seconds
		tr.Seconds = &s
	}
	res := env.Act(ctx, req)
	tr.Result, tr.Reason, tr.Raw, tr.Effective, tr.Attempts = res.Result, res.Reason, res.Raw, res.Effective, res.Attempts
	out := Result{Step: StepOutput{Action: tr}}
	if res.Result == actions.ResultFailed {
		return out, &ActionError{Reason: res.Reason, Raw: res.Raw}
	}
	out.Port = PortOut
	return out, nil
}

package nodes

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const KindDMAdmins = actions.ActionDMAdmins

const PortAbout = "@about"

const (
	DMToOwner    = "owner"
	DMToAdmins   = "admins"
	DMToSelected = "selected"
)

const MaxDMRecipients = 50

type DMAdminsConfig struct {
	To       string
	Selected []int64
	Text     string
	SrcRef   string
	Refs     []RefInput
	src      refSource
}

func (c *DMAdminsConfig) RefInputs() []RefInput { return c.Refs }

func (c *DMAdminsConfig) RefTexts() []RefText {
	return []RefText{{Field: "text", Text: c.Text, Template: true}}
}

type dmAdmins struct{}

func (dmAdmins) Name() string { return KindDMAdmins }

func (dmAdmins) RefPrefix() string { return "a" }

func (dmAdmins) ParseConfig(raw json.RawMessage, src *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	rs := newRefSource(src)
	c := DMAdminsConfig{SrcRef: rs.Ref, src: rs, Selected: []int64{}}
	to, toOK := o.str("to")
	if toOK {
		switch to {
		case DMToOwner, DMToAdmins, DMToSelected:
			c.To = to
		default:
			o.fail("to", CodeUnknownValue)
			toOK = false
		}
	}
	if items, ok := o.array("selected"); ok {
		switch {
		case toOK && c.To != DMToSelected && len(items) > 0:
			o.fail("selected", CodeNotApplicable)
		case toOK && c.To == DMToSelected && len(items) == 0:
			o.fail("selected", CodeRequired)
		case len(items) > MaxDMRecipients:
			o.fail("selected", CodeTooMany)
		default:
			seen := map[int64]bool{}
			for i, item := range items {
				var id int64
				path := join("selected", idx(i))
				if err := json.Unmarshal(item, &id); err != nil || id <= 0 {
					errs = append(errs, FieldError{Path: path, Code: CodeOutOfRange})
					continue
				}
				if seen[id] {
					errs = append(errs, FieldError{Path: path, Code: CodeDuplicate})
				}
				seen[id] = true
				c.Selected = append(c.Selected, id)
			}
		}
	}
	c.Text, c.Refs = parseTemplateField(o, "text", rs, &errs)
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func (dmAdmins) Ports(c Config) []Port {
	ps := []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: PortAbout, Kind: PortDataIn, Type: TypeEvent},
	}
	if dc, ok := c.(*DMAdminsConfig); ok && dc != nil {
		for _, r := range dc.Refs {
			ps = append(ps, Port{Name: r.Port, Kind: PortDataIn, Type: TypeRef, Required: true})
		}
	}
	return ps
}

func (dmAdmins) AcceptsNil() bool { return true }

func (dmAdmins) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (dmAdmins) RefVar(string) string { return "" }

func (dmAdmins) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func dmRecipients(c *DMAdminsConfig, admins []Admin) []actions.Recipient {
	var out []actions.Recipient
	add := func(a Admin) { out = append(out, actions.Recipient{TgID: a.TgID, Name: a.Name, Language: a.Language}) }
	switch c.To {
	case DMToOwner:
		for _, a := range admins {
			if a.Type == store.AdminTypeOwner {
				add(a)
			}
		}
	case DMToAdmins:
		for _, a := range admins {
			add(a)
		}
	case DMToSelected:
		for _, id := range c.Selected {
			for _, a := range admins {
				if a.TgID == id {
					add(a)
					break
				}
			}
		}
	}
	return out
}

func (dmAdmins) Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error) {
	dc, ok := c.(*DMAdminsConfig)
	if !ok || dc == nil {
		return Result{}, fmt.Errorf("nodes: dm_admins config is %T", c)
	}
	tr := &ActionTrace{Action: KindDMAdmins}
	scope, values := refValues(ctx, env, dc.src, dc.Refs, in)
	rendered, iss := condexpr.Render(dc.Text, scope, values)
	tr.Reads = rendered.Reads
	if iss != nil {
		tr.Error = iss
		return Result{Step: StepOutput{Action: tr}}, &ExprError{Issue: *iss}
	}
	tr.Text = rendered.Text

	admins, err := env.Admins(ctx)
	if err != nil {
		return Result{Step: StepOutput{Action: tr}}, fmt.Errorf("nodes: dm_admins: read group admins: %w", err)
	}
	dm := &actions.DM{Recipients: dmRecipients(dc, admins), Text: rendered.Text, RecordURL: env.RecordURL()}
	if v, ok := in[PortAbout].(MessageValue); ok && v.Message != nil {
		if env.Deleted(v.Message.ID) {
			dm.AboutDeleted = true
		} else {
			dm.AboutURL = material.MessageLink(env.Snapshot().Chat, v.Message.ID)
		}
	}

	res := env.Act(ctx, actions.Request{Action: KindDMAdmins, DM: dm})
	tr.Result, tr.Reason, tr.Raw, tr.Truncated, tr.Attempts = res.Result, res.Reason, res.Raw, res.Truncated, res.Attempts
	tr.Recipients = res.Recipients
	if tr.Recipients == nil {
		tr.Recipients = []actions.RecipientResult{}
	}
	out := Result{Step: StepOutput{Action: tr}}
	if res.Result == actions.ResultFailed {
		return out, &ActionError{Reason: res.Reason, Raw: res.Raw}
	}
	out.Port = PortOut
	return out, nil
}

func (dmAdmins) ExportConfig(raw json.RawMessage) (json.RawMessage, error) {
	m, ok := rawObject(raw)
	if !ok {
		return raw, nil
	}
	if _, ok := m["selected"]; ok {
		m["selected"] = json.RawMessage(`[]`)
	}
	return encodeObject(m)
}

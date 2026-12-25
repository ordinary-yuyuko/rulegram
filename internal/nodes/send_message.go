package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const KindSendMessage = actions.ActionSendMessage

const (
	PortMention = "@mention"
	PortReply   = "@reply"
)

const (
	MaxMentions = 20
	// bot 只能删发出不满 48 小时的消息；正好 48 小时的任务到点时已经删不掉，所以上限是 47 小时。
	MaxDeleteAfter = 47 * 3600
)

type MentionSpec struct {
	ID       int64
	Username string
}

type SendMessageConfig struct {
	Text          string
	MentionAdmins bool
	Mentions      []MentionSpec
	DeleteAfter   int
	SrcRef        string
	Refs          []RefInput
	src           refSource
}

func (c *SendMessageConfig) RefInputs() []RefInput { return c.Refs }

func (c *SendMessageConfig) RefTexts() []RefText {
	return []RefText{{Field: "text", Text: c.Text, Template: true}}
}

type sendMessage struct{}

func (sendMessage) Name() string { return KindSendMessage }

func (sendMessage) RefPrefix() string { return "a" }

func validUsername(s string) bool {
	if len(s) < 4 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func parseTemplateField(o *obj, key string, rs refSource, errs *[]FieldError) (string, []RefInput) {
	s, ok := o.str(key)
	if !ok || s == "" {
		return s, nil
	}
	refs, iss := condexpr.TemplateRefs(s)
	if iss != nil {
		from, to := iss.From, iss.To
		*errs = append(*errs, FieldError{Path: join(o.path, key), Code: iss.Code, From: &from, To: &to, Param: iss.Param, Detail: iss.Detail})
		return s, nil
	}
	return s, refInputs(refs, rs)
}

func (sendMessage) ParseConfig(raw json.RawMessage, src *Source) (Config, []FieldError) {
	var errs []FieldError
	o, ok := parseObj(raw, "", &errs)
	if !ok {
		return nil, errs
	}
	rs := newRefSource(src)
	c := SendMessageConfig{SrcRef: rs.Ref, src: rs, Mentions: []MentionSpec{}}
	c.Text, c.Refs = parseTemplateField(o, "text", rs, &errs)
	c.MentionAdmins = o.bool("mention_admins")
	if items, ok := o.array("mentions"); ok {
		if len(items) > MaxMentions {
			o.fail("mentions", CodeTooMany)
		} else {
			ids := map[int64]bool{}
			names := map[string]bool{}
			for i, item := range items {
				path := join("mentions", idx(i))
				m, ok := parseObj(item, path, &errs)
				if !ok {
					continue
				}
				hasID, hasName := m.has("id"), m.has("username")
				if hasID == hasName {
					m.get("id")
					m.get("username")
					errs = append(errs, FieldError{Path: path, Code: CodeRequired})
					m.finish()
					continue
				}
				var spec MentionSpec
				if hasID {
					id, ok := m.int("id")
					if ok {
						if ids[id] {
							errs = append(errs, FieldError{Path: path, Code: CodeDuplicate})
						}
						ids[id] = true
						spec.ID = id
					}
				} else if u, ok := m.str("username"); ok {
					u = strings.TrimPrefix(u, "@")
					if !validUsername(u) {
						m.fail("username", CodeInvalidChars)
					} else {
						key := strings.ToLower(u)
						if names[key] {
							errs = append(errs, FieldError{Path: path, Code: CodeDuplicate})
						}
						names[key] = true
						spec.Username = u
					}
				}
				m.finish()
				c.Mentions = append(c.Mentions, spec)
			}
		}
	}
	n := o.intIn("delete_after", 0, MaxDeleteAfter)
	c.DeleteAfter = int(n)
	o.finish()
	if len(errs) > 0 {
		return nil, errs
	}
	return &c, nil
}

func (sendMessage) Ports(c Config) []Port {
	ps := []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: PortMention, Kind: PortDataIn, Type: TypeParticipant},
		{Name: PortReply, Kind: PortDataIn, Type: TypeMessage},
	}
	if sc, ok := c.(*SendMessageConfig); ok && sc != nil {
		for _, r := range sc.Refs {
			ps = append(ps, Port{Name: r.Port, Kind: PortDataIn, Type: TypeRef, Required: true})
		}
	}
	return ps
}

func (sendMessage) AcceptsNil() bool { return true }

func (sendMessage) Shape(Config, string) (condexpr.Shape, bool) { return condexpr.Shape{}, false }

func (sendMessage) RefVar(string) string { return "" }

func (sendMessage) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func adminMention(a Admin, source string) actions.Mention {
	return actions.Mention{TgID: a.TgID, Name: a.Name, Username: a.Username, Source: source}
}

func (sendMessage) Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error) {
	sc, ok := c.(*SendMessageConfig)
	if !ok || sc == nil {
		return Result{}, fmt.Errorf("nodes: send_message config is %T", c)
	}
	tr := &ActionTrace{Action: KindSendMessage}
	scope, values := refValues(ctx, env, sc.src, sc.Refs, in)
	rendered, iss := condexpr.Render(sc.Text, scope, values)
	tr.Reads = rendered.Reads
	if iss != nil {
		tr.Error = iss
		return Result{Step: StepOutput{Action: tr}}, &ExprError{Issue: *iss}
	}
	tr.Text = rendered.Text

	var mentions []actions.Mention
	if p, ok := in[PortMention].(ParticipantValue); ok {
		mentions = append(mentions, actions.Mention{TgID: p.ID, Name: p.Name, Username: p.Username, IsChannel: p.IsChannel, Source: actions.MentionEvent})
	}
	needAdmins := sc.MentionAdmins
	for _, m := range sc.Mentions {
		needAdmins = needAdmins || m.ID != 0
	}
	if needAdmins {
		admins, err := env.Admins(ctx)
		if err != nil {
			return Result{Step: StepOutput{Action: tr}}, fmt.Errorf("nodes: send_message: read group admins: %w", err)
		}
		if sc.MentionAdmins {
			sorted := append([]Admin(nil), admins...)
			sort.SliceStable(sorted, func(i, j int) bool {
				return sorted[i].Type == store.AdminTypeOwner && sorted[j].Type != store.AdminTypeOwner
			})
			for _, a := range sorted {
				mentions = append(mentions, adminMention(a, actions.MentionAdmins))
			}
		}
		for _, m := range sc.Mentions {
			if m.ID == 0 {
				continue
			}
			for _, a := range admins {
				if a.TgID == m.ID {
					mentions = append(mentions, adminMention(a, actions.MentionFixed))
					break
				}
			}
		}
	}
	for _, m := range sc.Mentions {
		if m.ID == 0 {
			mentions = append(mentions, actions.Mention{Username: m.Username, Source: actions.MentionFixed})
		}
	}
	msg := &actions.Message{Mentions: mentions, Text: rendered.Text, DeleteAfter: sc.DeleteAfter}
	if v, ok := in[PortReply].(MessageValue); ok && v.Message != nil && !env.Deleted(v.Message.ID) {
		msg.ReplyTo = v.Message.ID
		id := v.Message.ID
		tr.ReplyTo = &id
	}
	tr.Mentions = mentions
	da := sc.DeleteAfter
	tr.DeleteAfter = &da

	res := env.Act(ctx, actions.Request{Action: KindSendMessage, Message: msg})
	tr.Result, tr.Reason, tr.Raw, tr.Effective, tr.Truncated, tr.Attempts = res.Result, res.Reason, res.Raw, res.Effective, res.Truncated, res.Attempts
	if res.SentMessageID != 0 {
		id := res.SentMessageID
		tr.MessageID = &id
	}
	out := Result{Step: StepOutput{Action: tr}}
	if res.Result == actions.ResultFailed {
		return out, &ActionError{Reason: res.Reason, Raw: res.Raw}
	}
	out.Port = PortOut
	return out, nil
}

func (sendMessage) ExportConfig(raw json.RawMessage) (json.RawMessage, error) {
	m, ok := rawObject(raw)
	if !ok {
		return raw, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(m["mentions"], &items); err != nil {
		return raw, nil //nolint:nilerr // malformed mentions are exported as-is, like a non-object config above
	}
	kept := []json.RawMessage{}
	for _, it := range items {
		f, ok := rawObject(it)
		if ok {
			if _, hasID := f["id"]; hasID {
				continue
			}
		}
		kept = append(kept, it)
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	m["mentions"] = b
	return encodeObject(m)
}

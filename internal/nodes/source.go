package nodes

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

const (
	EventMessage     = material.EventMessage
	EventMemberJoin  = material.EventMemberJoin
	EventJoinRequest = material.EventJoinRequest
)

type Exclude struct {
	Admins          bool
	Bots            bool
	ChannelForwards bool
	AddedByAdmins   bool
}

type EventSourceConfig struct {
	Event           string
	Edits           bool
	Exclude         Exclude
	SenderProfile   bool
	References      bool
	PublicPages     bool
	Images          bool
	PersonalChannel bool
}

var sourceFields = []string{"edits", "exclude", "sender_profile", "references", "public_pages", "images", "personal_channel"}

func DefaultSourceConfig(event string) EventSourceConfig {
	return EventSourceConfig{
		Event:         event,
		Exclude:       Exclude{Admins: true, Bots: true, ChannelForwards: true, AddedByAdmins: true},
		SenderProfile: true,
	}
}

func (c EventSourceConfig) MarshalJSON() ([]byte, error) {
	info, ok := Events[c.Event]
	if !ok {
		info = Events[EventMessage]
	}
	ev, err := json.Marshal(c.Event)
	if err != nil {
		return nil, err
	}
	buf := append([]byte(`{"event":`), ev...)
	for _, f := range info.ConfigFields {
		var v any
		switch f {
		case "edits":
			v = c.Edits
		case "exclude":
			if c.Event == EventMemberJoin {
				v = struct {
					Bots          bool `json:"bots"`
					AddedByAdmins bool `json:"added_by_admins"`
				}{c.Exclude.Bots, c.Exclude.AddedByAdmins}
			} else {
				v = struct {
					Admins          bool `json:"admins"`
					Bots            bool `json:"bots"`
					ChannelForwards bool `json:"channel_forwards"`
				}{c.Exclude.Admins, c.Exclude.Bots, c.Exclude.ChannelForwards}
			}
		case "sender_profile":
			v = c.SenderProfile
		case "references":
			v = c.References
		case "public_pages":
			v = c.PublicPages
		case "images":
			v = c.Images
		case "personal_channel":
			v = c.PersonalChannel
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		buf = append(buf, `,"`+f+`":`...)
		buf = append(buf, b...)
	}
	return append(buf, '}'), nil
}

type eventSource struct{}

func (eventSource) Name() string { return KindEventSource }

func parseSource(raw json.RawMessage, errs *[]FieldError) (EventSourceConfig, bool) {
	n := len(*errs)
	o, ok := parseObj(raw, "", errs)
	if !ok {
		return EventSourceConfig{}, true
	}
	var c EventSourceConfig
	ev, ok := o.str("event")
	if _, known := Events[ev]; ok && !known {
		o.fail("event", CodeUnknownValue)
		ok = false
	}
	if !ok {
		for _, f := range sourceFields {
			o.get(f)
		}
		o.finish()
		return c, true
	}
	c.Event = ev
	have := Events[ev].ConfigFields
	for _, f := range sourceFields {
		if !contains(have, f) {
			o.forbid(f)
			continue
		}
		switch f {
		case "edits":
			c.Edits = o.bool(f)
		case "exclude":
			if ex, ok := o.sub(f); ok {
				c.Exclude.Bots = ex.bool("bots")
				if ev == EventMessage {
					c.Exclude.Admins = ex.bool("admins")
					c.Exclude.ChannelForwards = ex.bool("channel_forwards")
					ex.forbid("added_by_admins")
				} else {
					c.Exclude.AddedByAdmins = ex.bool("added_by_admins")
					ex.forbid("admins")
					ex.forbid("channel_forwards")
				}
				ex.finish()
			}
		case "sender_profile":
			c.SenderProfile = o.bool(f)
		case "references":
			c.References = o.optBool(f)
		case "public_pages":
			c.PublicPages = o.optBool(f)
		case "images":
			c.Images = o.optBool(f)
		case "personal_channel":
			c.PersonalChannel = o.optBool(f)
		}
	}
	o.finish()
	return c, len(*errs) > n
}

func (eventSource) RefPrefix() string { return "src" }

func (eventSource) ParseConfig(raw json.RawMessage, _ *Source) (Config, []FieldError) {
	var errs []FieldError
	c, bad := parseSource(raw, &errs)
	if bad {
		return nil, errs
	}
	return &c, nil
}

func sourceVars(event string) []Port {
	var ps []Port
	for _, v := range Events[event].Vars {
		ps = append(ps, Port{Name: v.Name, Kind: PortVar, Type: v.Type})
	}
	return ps
}

func sourceEvent(c Config) string {
	if sc, ok := c.(*EventSourceConfig); ok && sc != nil {
		return sc.Event
	}
	return ""
}

func (eventSource) Ports(c Config) []Port {
	return append([]Port{{Name: PortOut, Kind: PortExecOut}}, sourceVars(sourceEvent(c))...)
}

func (eventSource) AcceptsNil() bool { return false }

func (eventSource) Shape(c Config, _ string) (condexpr.Shape, bool) {
	sc, ok := c.(*EventSourceConfig)
	if !ok || sc == nil {
		return condexpr.Shape{}, false
	}
	ev, ok := Events[sc.Event]
	if !ok {
		return condexpr.Shape{}, false
	}
	s := condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
	for _, v := range ev.Vars {
		sh, _ := TypeShape(v.Type)
		sh.Nullable = v.Nullable || (sc.Event == EventMessage && v.Name == VarSender && !sc.Exclude.Admins)
		s.Fields[v.Name] = sh
	}
	return s, true
}

func (eventSource) RefVar(first string) string { return first }

func (eventSource) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (eventSource) Run(_ context.Context, env Env, c Config, _ map[string]Value) (Result, error) {
	ev := sourceEvent(c)
	vars := map[string]Value{}
	for _, p := range sourceVars(ev) {
		vars[p.Name] = nil
	}
	snap := env.Snapshot()
	switch ev {
	case EventMessage:
		if m := snap.Message; m != nil {
			vars[VarMessage] = MessageValue{Message: m, Current: true}
			vars[VarSender] = participant(m, snap.Chat.ID)
			if m.Reply != nil {
				vars[VarReplyMessage] = MessageValue{Message: m.Reply}
				vars[VarReplySender] = participant(m.Reply, snap.Chat.ID)
			}
		}
	case EventMemberJoin:
		if j := snap.Join; j != nil {
			vars[VarMemberJoin] = JoinValue{Join: j}
			vars[VarMember] = person(j.Member)
			if material.JoinMethod(*j) == material.JoinByAdded {
				vars[VarInviter] = person(j.Actor)
			}
		}
	case EventJoinRequest:
		if r := snap.JoinRequest; r != nil {
			vars[VarJoinRequest] = JoinRequestValue{JoinRequest: r}
			applicant := person(r.Applicant)
			bio := r.Bio
			applicant.Bio = &bio
			vars[VarApplicant] = applicant
		}
	}
	return Result{Port: PortOut, Vars: vars}, nil
}

func participant(m *material.Message, groupChatID int64) Value {
	switch {
	case m.SenderChat != nil && m.SenderChat.ID == groupChatID:
		// An anonymous group admin posts as the group itself; giving the group's
		// chat ID here would make milestone 5's kick target the group.
		return nil
	case m.SenderChat != nil:
		return channel(*m.SenderChat)
	case m.From != nil:
		return person(*m.From)
	}
	return nil
}

func person(p material.Person) ParticipantValue {
	return ParticipantValue{ID: p.ID, Name: p.Name, Username: deref(p.Username), IsBot: p.IsBot, IsPremium: p.IsPremium}
}

func channel(c material.Chat) ParticipantValue {
	return ParticipantValue{ID: c.ID, Name: c.Title, Username: deref(c.Username), IsChannel: true}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

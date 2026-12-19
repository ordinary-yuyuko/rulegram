package nodes

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

const (
	EventMessage    = material.EventMessage
	EventMemberJoin = material.EventMemberJoin
)

type Exclude struct {
	Admins          bool
	Bots            bool
	ChannelForwards bool
	AddedByAdmins   bool
}

type EventSourceConfig struct {
	Event         string
	Edits         bool
	Exclude       Exclude
	SenderProfile bool
}

func DefaultSourceConfig(event string) EventSourceConfig {
	return EventSourceConfig{
		Event:         event,
		Exclude:       Exclude{Admins: true, Bots: true, ChannelForwards: true, AddedByAdmins: true},
		SenderProfile: true,
	}
}

func (c EventSourceConfig) MarshalJSON() ([]byte, error) {
	if c.Event == EventMemberJoin {
		return json.Marshal(struct {
			Event   string `json:"event"`
			Exclude struct {
				Bots          bool `json:"bots"`
				AddedByAdmins bool `json:"added_by_admins"`
			} `json:"exclude"`
			SenderProfile bool `json:"sender_profile"`
		}{Event: c.Event, Exclude: struct {
			Bots          bool `json:"bots"`
			AddedByAdmins bool `json:"added_by_admins"`
		}{c.Exclude.Bots, c.Exclude.AddedByAdmins}, SenderProfile: c.SenderProfile})
	}
	return json.Marshal(struct {
		Event   string `json:"event"`
		Edits   bool   `json:"edits"`
		Exclude struct {
			Admins          bool `json:"admins"`
			Bots            bool `json:"bots"`
			ChannelForwards bool `json:"channel_forwards"`
		} `json:"exclude"`
		SenderProfile bool `json:"sender_profile"`
	}{Event: c.Event, Edits: c.Edits, Exclude: struct {
		Admins          bool `json:"admins"`
		Bots            bool `json:"bots"`
		ChannelForwards bool `json:"channel_forwards"`
	}{c.Exclude.Admins, c.Exclude.Bots, c.Exclude.ChannelForwards}, SenderProfile: c.SenderProfile})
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
	if ok && ev != EventMessage && ev != EventMemberJoin {
		o.fail("event", CodeUnknownValue)
		ok = false
	}
	if !ok {
		o.get("edits")
		o.get("exclude")
		o.get("sender_profile")
		o.finish()
		return c, true
	}
	c.Event = ev
	if ev == EventMessage {
		c.Edits = o.bool("edits")
	} else {
		o.forbid("edits")
	}
	if ex, ok := o.sub("exclude"); ok {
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
	c.SenderProfile = o.bool("sender_profile")
	o.finish()
	return c, len(*errs) > n
}

func (eventSource) ParseConfig(raw json.RawMessage, _ *EventSourceConfig) (Config, []FieldError) {
	var errs []FieldError
	c, bad := parseSource(raw, &errs)
	if bad {
		return nil, errs
	}
	return &c, nil
}

func (eventSource) Inputs(Config) []string  { return nil }
func (eventSource) Outputs(Config) []string { return []string{PortOut} }

func (eventSource) Warnings(context.Context, Checker, int64, Config) []Warning { return nil }

func (eventSource) Run(context.Context, Env, Config) (string, StepOutput, error) {
	return "", StepOutput{}, errNotImplemented
}

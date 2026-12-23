package userbots

import (
	"context"
	"time"

	"github.com/madousho-ai/rulegram/internal/groups"
	"github.com/madousho-ai/rulegram/internal/store"
)

type Owner struct {
	TelegramID  int64
	DisplayName *string
}

type Current struct {
	Kind             string
	BotID            *int64
	Username         string
	Name             string
	Owner            *Owner
	Status           string
	IsAdmin          *bool
	ReadsAllMessages *bool
	DMLink           string
}

type Candidate struct {
	Kind       string
	BotID      *int64
	Username   string
	Name       string
	Selectable bool
	Why        string
}

type View struct {
	Current          *Current
	Implicit         bool
	Serving          bool
	NotServingReason string
	UnboundReason    *string
	UnboundAt        *time.Time
	MainBotStatus    string
	Candidates       []Candidate
}

type InstanceGrant struct {
	Exception *bool
	Default   bool
	Effective bool
}

func (s *Service) InstanceGrant(ctx context.Context, groupID int64) (InstanceGrant, error) {
	g, err := s.o.Groups.Group(ctx, groupID)
	if err != nil {
		return InstanceGrant{}, err
	}
	mode, err := s.o.Groups.Mode(ctx)
	if err != nil {
		return InstanceGrant{}, err
	}
	return InstanceGrant{Exception: g.InstanceBotGrant, Default: groups.InstanceBotGranted(nil, mode), Effective: groups.InstanceBotGranted(g.InstanceBotGrant, mode)}, nil
}

func (s *Service) SetInstanceGrant(ctx context.Context, groupID int64, exception *bool) error {
	return store.SetInstanceBotGrant(ctx, s.o.DB, groupID, exception)
}

func (s *Service) View(ctx context.Context, groupID int64) (View, error) {
	d, err := s.o.Groups.Detail(ctx, groupID)
	if err != nil {
		return View{}, err
	}
	mode, err := s.o.Groups.Mode(ctx)
	if err != nil {
		return View{}, err
	}
	g := d.Group
	v := View{
		Implicit:         d.ServiceBot.Implicit,
		Serving:          d.Serving,
		NotServingReason: d.NotServingReason,
		MainBotStatus:    g.BotStatus,
	}
	if g.ServiceBotKind == store.ServiceBotKindNone {
		v.UnboundReason, v.UnboundAt = g.UnboundReason, g.UnboundAt
	}
	switch d.ServiceBot.Kind {
	case store.ServiceBotKindInstance:
		v.Current = &Current{Kind: store.ServiceBotKindInstance, Status: g.BotStatus}
	case store.ServiceBotKindUser:
		v.Current = &Current{Kind: store.ServiceBotKindUser, BotID: d.ServiceBot.BotID}
	}
	instance := Candidate{Kind: store.ServiceBotKindInstance, Selectable: groups.InstanceBotGranted(g.InstanceBotGrant, mode)}
	if !instance.Selectable {
		instance.Why = groups.WhyInstanceNotGranted
	}
	v.Candidates = []Candidate{instance}
	return v, nil
}

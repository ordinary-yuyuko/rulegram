package blueprint

import (
	"context"

	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

type PortOption struct {
	Name     string
	Kind     string
	Type     string
	Required bool
}

type NodeKindOption struct {
	Kind      string
	RefPrefix string
	Ports     []PortOption
}

type VarOption struct {
	Name string
	Type string
}

type EventOption struct {
	Event         string
	Blocks        []string
	DefaultBlocks []string
	Vars          []VarOption
}

type PresetOption struct {
	ID          int64
	DisplayName string
}

type LLMUpstreamOption struct {
	ID       int64
	Name     string
	Protocol string
	Usable   bool
	Reason   *string
	Presets  []PresetOption
}

type Limits struct {
	Nodes        int
	Questions    int
	Options      int
	Instructions int
	Name         int
	Description  int
	Label        int
	Ref          int
	Expr         int
	MuteSeconds  int
}

type EditorOptions struct {
	NodeKinds         []NodeKindOption
	Events            []EventOption
	PlatformUpstreams []LLMUpstreamOption
	GroupUpstreams    []LLMUpstreamOption
	TypeGroups        map[string][]string
	Limits            Limits
}

func portOptions(ps []nodes.Port) []PortOption {
	out := make([]PortOption, 0, len(ps))
	for _, p := range ps {
		out = append(out, PortOption{Name: p.Name, Kind: p.Kind, Type: p.Type, Required: p.Required})
	}
	return out
}

func eventVars(event string) []VarOption {
	k, _ := nodes.Get(nodes.KindEventSource)
	out := []VarOption{}
	for _, p := range k.Ports(&nodes.EventSourceConfig{Event: event}) {
		if p.Kind == nodes.PortVar {
			out = append(out, VarOption{Name: p.Name, Type: p.Type})
		}
	}
	return out
}

func (s *Service) Options(ctx context.Context, groupID int64) (*EditorOptions, error) {
	out := &EditorOptions{
		NodeKinds:         []NodeKindOption{},
		PlatformUpstreams: []LLMUpstreamOption{},
		GroupUpstreams:    []LLMUpstreamOption{},
		Events: []EventOption{
			{Event: nodes.EventMessage, Blocks: []string{material.BlockSender, material.BlockReply, material.BlockMessage}, DefaultBlocks: nodes.DefaultBlocks(nodes.EventMessage), Vars: eventVars(nodes.EventMessage)},
			{Event: nodes.EventMemberJoin, Blocks: []string{material.BlockMember, material.BlockJoin}, DefaultBlocks: nodes.DefaultBlocks(nodes.EventMemberJoin), Vars: eventVars(nodes.EventMemberJoin)},
		},
		TypeGroups: map[string][]string{nodes.TypeEvent: {nodes.TypeMessage, nodes.TypeMemberJoin}},
		Limits: Limits{
			Nodes: nodes.MaxNodes, Questions: nodes.MaxQuestions, Options: nodes.MaxOptions,
			Instructions: nodes.MaxInstructions, Name: nodes.MaxName, Description: MaxDescription, Label: nodes.MaxName,
			Ref: nodes.MaxRef, Expr: condexpr.MaxLen,
			MuteSeconds: nodes.MaxMuteSeconds,
		},
	}
	for _, k := range nodes.All() {
		out.NodeKinds = append(out.NodeKinds, NodeKindOption{Kind: k.Name(), RefPrefix: k.RefPrefix(), Ports: portOptions(k.Ports(nil))})
	}
	if s.o.LLMUpstreams == nil {
		return out, nil
	}
	v, err := s.o.LLMUpstreams.ListForGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	for _, p := range v.PlatformLLMUpstreams {
		o := LLMUpstreamOption{ID: p.ID, Name: p.Name, Protocol: p.Protocol, Usable: p.Usable, Reason: p.UnusableReason, Presets: []PresetOption{}}
		for _, m := range p.Presets {
			o.Presets = append(o.Presets, PresetOption{ID: m.ID, DisplayName: m.DisplayName})
		}
		out.PlatformUpstreams = append(out.PlatformUpstreams, o)
	}
	for _, g := range v.GroupLLMUpstreams {
		out.GroupUpstreams = append(out.GroupUpstreams, LLMUpstreamOption{ID: g.ID, Name: g.Name, Protocol: g.Protocol, Usable: g.Usable, Reason: g.UnusableReason})
	}
	return out, nil
}

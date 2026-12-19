package blueprint

import (
	"context"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

type NodeKindOption struct {
	Kind    string
	Inputs  []string
	Outputs []string
}

type EventOption struct {
	Event         string
	Blocks        []string
	DefaultBlocks []string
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
	Label        int
}

type EditorOptions struct {
	NodeKinds         []NodeKindOption
	Events            []EventOption
	PlatformUpstreams []LLMUpstreamOption
	GroupUpstreams    []LLMUpstreamOption
	Limits            Limits
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s *Service) Options(ctx context.Context, groupID int64) (*EditorOptions, error) {
	out := &EditorOptions{
		NodeKinds:         []NodeKindOption{},
		PlatformUpstreams: []LLMUpstreamOption{},
		GroupUpstreams:    []LLMUpstreamOption{},
		Events: []EventOption{
			{Event: nodes.EventMessage, Blocks: []string{material.BlockSender, material.BlockReply, material.BlockMessage}, DefaultBlocks: nodes.DefaultBlocks(nodes.EventMessage)},
			{Event: nodes.EventMemberJoin, Blocks: []string{material.BlockMember, material.BlockJoin}, DefaultBlocks: nodes.DefaultBlocks(nodes.EventMemberJoin)},
		},
		Limits: Limits{
			Nodes: nodes.MaxNodes, Questions: nodes.MaxQuestions, Options: nodes.MaxOptions,
			Instructions: nodes.MaxInstructions, Name: nodes.MaxName, Label: nodes.MaxName,
		},
	}
	for _, k := range nodes.All() {
		out.NodeKinds = append(out.NodeKinds, NodeKindOption{Kind: k.Name(), Inputs: nonNil(k.Inputs(nil)), Outputs: nonNil(k.Outputs(nil))})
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

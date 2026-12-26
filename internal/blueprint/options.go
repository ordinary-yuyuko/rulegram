package blueprint

import (
	"context"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/nodes"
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
	Name     string
	Type     string
	Nullable bool
}

type EventOption struct {
	Event         string
	Blocks        []string
	DefaultBlocks []string
	ConfigFields  []string
	Vars          []VarOption
}

type PresetOption struct {
	ID          int64
	DisplayName string
}

type LLMUpstreamOption struct {
	ID          int64
	Name        string
	Protocol    string
	AllowImages bool
	Usable      bool
	Reason      *string
	Presets     []PresetOption
}

type Limits struct {
	Nodes           int
	Questions       int
	Options         int
	Instructions    int
	Name            int
	Description     int
	Label           int
	LabelsPerNode   int
	LabelsPerRecord int
	Ref             int
	Expr            int
	MuteSeconds     int
	Template        int
	DeleteAfter     int
	Mentions        int
	DMRecipients    int
	NodeDescription int
	KVMaxWaitMin    int
	KVMaxWaitMax    int
}

type EditorOptions struct {
	NodeKinds         []NodeKindOption
	Events            []EventOption
	PlatformUpstreams []LLMUpstreamOption
	GroupUpstreams    []LLMUpstreamOption
	TypeGroups        map[string][]string
	Limits            Limits
	ServiceKinds      []string
	SendKinds         []string
	Grants            grants.Set
}

func portOptions(ps []nodes.Port) []PortOption {
	out := make([]PortOption, 0, len(ps))
	for _, p := range ps {
		out = append(out, PortOption{Name: p.Name, Kind: p.Kind, Type: p.Type, Required: p.Required})
	}
	return out
}

func eventVars(event string) []VarOption {
	out := []VarOption{}
	for _, v := range nodes.Events[event].Vars {
		out = append(out, VarOption{Name: v.Name, Type: v.Type, Nullable: v.Nullable})
	}
	return out
}

func typeGroups() map[string][]string {
	out := make(map[string][]string, len(nodes.TypeGroups))
	for k, v := range nodes.TypeGroups {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func limits() Limits {
	return Limits{
		Nodes: nodes.MaxNodes, Questions: nodes.MaxQuestions, Options: nodes.MaxOptions,
		Instructions: nodes.MaxInstructions, Name: nodes.MaxName, Description: MaxDescription, Label: nodes.MaxName,
		LabelsPerNode: nodes.MaxLabelsPerNode, LabelsPerRecord: nodes.MaxLabelsPerRecord,
		Ref: nodes.MaxRef, Expr: condexpr.MaxLen,
		MuteSeconds: nodes.MaxMuteSeconds,
		Template:    condexpr.MaxTemplateLen, DeleteAfter: nodes.MaxDeleteAfter, Mentions: nodes.MaxMentions,
		DMRecipients: nodes.MaxDMRecipients, NodeDescription: nodes.MaxNodeDescription,
		KVMaxWaitMin: nodes.KVMaxWaitMin, KVMaxWaitMax: nodes.KVMaxWaitMax,
	}
}

func eventOptions() []EventOption {
	out := []EventOption{}
	for _, ev := range nodes.EventOrder {
		info := nodes.Events[ev]
		out = append(out, EventOption{Event: ev, Blocks: info.Blocks, DefaultBlocks: info.DefaultBlocks, ConfigFields: append([]string(nil), info.ConfigFields...), Vars: eventVars(ev)})
	}
	return out
}

func nodeKindOptions() []NodeKindOption {
	out := []NodeKindOption{}
	for _, k := range nodes.All() {
		out = append(out, NodeKindOption{Kind: k.Name(), RefPrefix: k.RefPrefix(), Ports: portOptions(k.Ports(nil))})
	}
	return out
}

func StaticOptions() *EditorOptions {
	return &EditorOptions{
		NodeKinds:         nodeKindOptions(),
		PlatformUpstreams: []LLMUpstreamOption{},
		GroupUpstreams:    []LLMUpstreamOption{},
		Events:            eventOptions(),
		TypeGroups:        typeGroups(),
		ServiceKinds:      append([]string(nil), groups.ServiceKinds...),
		SendKinds:         SendKinds(),
		Limits:            limits(),
	}
}

func (s *Service) Options(ctx context.Context, groupID int64) (*EditorOptions, error) {
	out := StaticOptions()
	gs, err := s.grantsFor(ctx, groupID)
	if err != nil {
		return nil, err
	}
	out.Grants = gs
	if s.o.LLMUpstreams == nil {
		return out, nil
	}
	v, err := s.o.LLMUpstreams.ListForGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	for _, p := range v.PlatformLLMUpstreams {
		o := LLMUpstreamOption{ID: p.ID, Name: p.Name, Protocol: p.Protocol, AllowImages: p.AllowImages, Usable: p.Usable, Reason: p.UnusableReason, Presets: []PresetOption{}}
		for _, m := range p.Presets {
			o.Presets = append(o.Presets, PresetOption{ID: m.ID, DisplayName: m.DisplayName})
		}
		out.PlatformUpstreams = append(out.PlatformUpstreams, o)
	}
	for _, g := range v.GroupLLMUpstreams {
		out.GroupUpstreams = append(out.GroupUpstreams, LLMUpstreamOption{ID: g.ID, Name: g.Name, Protocol: g.Protocol, AllowImages: g.AllowImages, Usable: g.Usable, Reason: g.UnusableReason})
	}
	return out, nil
}

package blueprint

import (
	"sort"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/nodes"
)

type RefPort struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
}

type RefNodeKind struct {
	Kind      string    `json:"kind"`
	RefPrefix string    `json:"ref_prefix"`
	Ports     []RefPort `json:"ports"`
}

type RefVar struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable,omitempty"`
}

type RefEvent struct {
	Event         string   `json:"event"`
	Vars          []RefVar `json:"vars"`
	Blocks        []string `json:"blocks"`
	DefaultBlocks []string `json:"default_blocks"`
	ConfigFields  []string `json:"config_fields"`
}

type RefField struct {
	Name  string         `json:"name"`
	Shape condexpr.Shape `json:"shape"`
}

type RefType struct {
	Type   string     `json:"type"`
	Fields []RefField `json:"fields"`
}

type RefRun struct {
	Root  string         `json:"root"`
	Shape condexpr.Shape `json:"shape"`
}

type RefExpr struct {
	MaxLen    int      `json:"max_len"`
	MaxNodes  int      `json:"max_nodes"`
	Functions []string `json:"functions"`
}

type RefKVOp struct {
	Op     string         `json:"op"`
	Write  bool           `json:"write,omitempty"`
	Result condexpr.Shape `json:"result"`
}

type RefDecisionAnswer struct {
	Decision     bool           `json:"decision_protocol"`
	QuestionType string         `json:"question_type"`
	Shape        condexpr.Shape `json:"shape"`
}

type Reference struct {
	NodeKinds    []RefNodeKind       `json:"node_kinds"`
	Events       []RefEvent          `json:"events"`
	Types        []RefType           `json:"types"`
	TypeGroups   map[string][]string `json:"type_groups"`
	Run          RefRun              `json:"run"`
	Expr         RefExpr             `json:"expr"`
	KVOps        []RefKVOp           `json:"kv_ops"`
	Decision     []RefDecisionAnswer `json:"decision"`
	Limits       map[string]int      `json:"limits"`
	ServiceKinds []string            `json:"service_kinds"`
	SendKinds    []string            `json:"send_kinds"`
}

func kvOps() []RefKVOp {
	out := []RefKVOp{}
	for _, write := range []bool{false, true} {
		ops := groupkv.ReadOps
		if write {
			ops = groupkv.WriteOps
		}
		for _, op := range ops {
			cmd, ok := groupkv.OpCommand(op, write)
			if !ok {
				continue
			}
			out = append(out, RefKVOp{Op: op, Write: write, Result: cmd.Shape()})
		}
	}
	return out
}

func decisionAnswers() []RefDecisionAnswer {
	yesNo := nodes.Question{Name: "q", Type: llmclient.TypeYesNo}
	choice := nodes.Question{Name: "q", Type: llmclient.TypeChoice, Options: []nodes.Option{{Name: "a"}, {Name: "b"}}}
	out := []RefDecisionAnswer{}
	for _, p := range []string{llmclient.ProtocolOpenAI, llmclient.ProtocolJev} {
		for _, q := range []nodes.Question{yesNo, choice} {
			s := nodes.DecisionValue{Protocol: p, Questions: []nodes.Question{q}}.Shape()
			out = append(out, RefDecisionAnswer{Decision: llmclient.IsDecisionProtocol(p), QuestionType: q.Type, Shape: s.Fields[q.Name]})
		}
	}
	return out
}

func BuildReference() Reference {
	out := Reference{
		TypeGroups:   typeGroups(),
		Run:          RefRun{Root: nodes.RunRoot, Shape: nodes.RunShape},
		Expr:         RefExpr{MaxLen: condexpr.MaxLen, MaxNodes: condexpr.MaxNodes, Functions: condexpr.Functions()},
		ServiceKinds: append([]string(nil), groups.ServiceKinds...),
		SendKinds:    SendKinds(),
		KVOps:        kvOps(),
		Decision:     decisionAnswers(),
	}
	for _, k := range nodeKindOptions() {
		rk := RefNodeKind{Kind: k.Kind, RefPrefix: k.RefPrefix, Ports: []RefPort{}}
		for _, p := range k.Ports {
			rk.Ports = append(rk.Ports, RefPort(p))
		}
		out.NodeKinds = append(out.NodeKinds, rk)
	}
	for _, e := range eventOptions() {
		re := RefEvent{Event: e.Event, Vars: []RefVar{}, Blocks: e.Blocks, DefaultBlocks: e.DefaultBlocks, ConfigFields: e.ConfigFields}
		for _, v := range e.Vars {
			re.Vars = append(re.Vars, RefVar(v))
		}
		out.Events = append(out.Events, re)
	}
	types := make([]string, 0, len(nodes.FieldTable))
	for t := range nodes.FieldTable {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		rt := RefType{Type: t, Fields: []RefField{}}
		for _, f := range nodes.FieldTable[t] {
			rt.Fields = append(rt.Fields, RefField{Name: f.Name, Shape: f.Shape})
		}
		out.Types = append(out.Types, rt)
	}
	l := limits()
	out.Limits = map[string]int{
		"nodes": l.Nodes, "questions": l.Questions, "options": l.Options, "instructions": l.Instructions,
		"name": l.Name, "description": l.Description, "label": l.Label,
		"labels_per_node": l.LabelsPerNode, "labels_per_record": l.LabelsPerRecord, "ref": l.Ref,
		"expr": l.Expr, "mute_seconds": l.MuteSeconds, "template": l.Template, "delete_after": l.DeleteAfter,
		"mentions": l.Mentions, "dm_recipients": l.DMRecipients, "node_description": l.NodeDescription,
		"kv_max_wait_min": l.KVMaxWaitMin, "kv_max_wait_max": l.KVMaxWaitMax,
	}
	return out
}

package blueprint

import (
	"context"
	"math"
	"regexp"

	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

const MaxGraphErrors = 100

const (
	CodeSchemaUnsupported   = "schema_unsupported"
	CodeTooManyNodes        = "too_many_nodes"
	CodeSourceMissing       = "source_missing"
	CodeSourceExtra         = "source_extra"
	CodeIDInvalid           = "id_invalid"
	CodeIDDuplicate         = "id_duplicate"
	CodeNameInvalid         = "name_invalid"
	CodeNameDuplicate       = "name_duplicate"
	CodePositionInvalid     = "position_invalid"
	CodeEdgeEndpointInvalid = "edge_endpoint_invalid"
	CodeOutputTaken         = "output_taken"
	CodeCycle               = "cycle"
	CodeUnreachable         = "unreachable"
	CodeInputUnconnected    = "input_unconnected"
	CodeLLMUpstreamNotFound = "llm_upstream_not_found"
	CodePresetNotFound      = "preset_not_found"
	maxPosition             = 1e6
)

type Warning struct {
	Location string
	Code     string
}

var graphIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

type validator struct {
	errs []FieldError
}

func (v *validator) add(field, code string) {
	v.errs = append(v.errs, FieldError{Field: field, Code: code})
}

func nodeLoc(id string) string { return "nodes/" + id }

func ValidateGraph(ctx context.Context, g Graph, groupID int64, chk nodes.Checker) ([]FieldError, []Warning, error) {
	v := &validator{}
	errs, warns, err := v.run(ctx, g, groupID, chk)
	if len(errs) > MaxGraphErrors {
		errs = errs[:MaxGraphErrors]
	}
	return errs, warns, err
}

func (v *validator) run(ctx context.Context, g Graph, groupID int64, chk nodes.Checker) ([]FieldError, []Warning, error) {
	if g.Schema != GraphSchemaVersion {
		v.add("graph", CodeSchemaUnsupported)
		return v.errs, nil, nil
	}
	if len(g.Nodes) > nodes.MaxNodes {
		v.add("graph", CodeTooManyNodes)
		return v.errs, nil, nil
	}

	idsOK := true
	byID := map[string]int{}
	for i, n := range g.Nodes {
		switch {
		case !graphIDRe.MatchString(n.ID):
			v.add(nodeLoc(n.ID), CodeIDInvalid)
			idsOK = false
		case hasKey(byID, n.ID):
			v.add(nodeLoc(n.ID), CodeIDDuplicate)
			idsOK = false
		default:
			byID[n.ID] = i
		}
	}
	edgeIDs := map[string]bool{}
	for _, e := range g.Edges {
		switch {
		case !graphIDRe.MatchString(e.ID):
			v.add("edges/"+e.ID, CodeIDInvalid)
			idsOK = false
		case edgeIDs[e.ID]:
			v.add("edges/"+e.ID, CodeIDDuplicate)
			idsOK = false
		default:
			edgeIDs[e.ID] = true
		}
	}

	kinds := make([]nodes.Kind, len(g.Nodes))
	configs := make([]nodes.Config, len(g.Nodes))
	names := map[string]bool{}
	sources := []int{}
	for i, n := range g.Nodes {
		loc := nodeLoc(n.ID)
		if !nodes.ValidNodeName(n.Name) {
			v.add(loc+"/name", CodeNameInvalid)
		} else if names[n.Name] {
			v.add(loc+"/name", CodeNameDuplicate)
		} else {
			names[n.Name] = true
		}
		if !validCoord(n.Position.X) || !validCoord(n.Position.Y) {
			v.add(loc+"/position", CodePositionInvalid)
		}
		k, ok := nodes.Get(n.Kind)
		if !ok {
			v.add(loc+"/kind", nodes.CodeUnknownValue)
			continue
		}
		kinds[i] = k
		if n.Kind == nodes.KindEventSource {
			sources = append(sources, i)
		}
	}

	var src *nodes.EventSourceConfig
	for j, i := range sources {
		if j > 0 {
			v.add(nodeLoc(g.Nodes[i].ID), CodeSourceExtra)
		}
		c := v.parse(g.Nodes[i], kinds[i], nil)
		configs[i] = c
		if j == 0 {
			src, _ = c.(*nodes.EventSourceConfig)
		}
	}
	if len(sources) == 0 {
		v.add("graph", CodeSourceMissing)
	}
	for i, n := range g.Nodes {
		if kinds[i] == nil || n.Kind == nodes.KindEventSource {
			continue
		}
		configs[i] = v.parse(n, kinds[i], src)
	}

	if idsOK && v.checkEdges(g, byID, kinds, configs) {
		v.checkReach(g, byID, sources)
		v.checkInputs(g, kinds, configs)
	}

	var warns []Warning
	for i, n := range g.Nodes {
		if configs[i] == nil {
			continue
		}
		if dc, ok := configs[i].(*nodes.DecisionConfig); ok {
			if chk == nil {
				continue
			}
			nc, err := chk.Check(ctx, groupID, dc.LLMUpstream, dc.Model)
			if err != nil {
				return nil, nil, err
			}
			loc := nodeLoc(n.ID)
			switch {
			case !nc.Found:
				v.add(loc+"/config/llm_upstream", CodeLLMUpstreamNotFound)
			case !nc.PresetFound:
				v.add(loc+"/config/model/preset_id", CodePresetNotFound)
			case nc.Reason != "":
				warns = append(warns, Warning{Location: loc, Code: nc.Reason})
			}
			continue
		}
		for _, w := range kinds[i].Warnings(ctx, chk, groupID, configs[i]) {
			warns = append(warns, Warning{Location: nodeLoc(n.ID), Code: w.Code})
		}
	}
	return v.errs, warns, nil
}

func (v *validator) parse(n GraphNode, k nodes.Kind, src *nodes.EventSourceConfig) nodes.Config {
	c, fes := k.ParseConfig(n.Config, src)
	for _, fe := range fes {
		f := nodeLoc(n.ID) + "/config"
		if fe.Path != "" {
			f += "/" + fe.Path
		}
		v.add(f, fe.Code)
	}
	if len(fes) > 0 {
		return nil
	}
	return c
}

func (v *validator) checkEdges(g Graph, byID map[string]int, kinds []nodes.Kind, configs []nodes.Config) bool {
	ok := true
	taken := map[portKey]bool{}
	for _, e := range g.Edges {
		loc := "edges/" + e.ID
		fi, fok := byID[e.From.Node]
		ti, tok := byID[e.To.Node]
		if !fok || !tok || kinds[fi] == nil || kinds[ti] == nil ||
			!contains(kinds[fi].Outputs(configs[fi]), e.From.Port) ||
			!contains(kinds[ti].Inputs(configs[ti]), e.To.Port) {
			v.add(loc, CodeEdgeEndpointInvalid)
			ok = false
			continue
		}
		key := portKey{Node: e.From.Node, Port: e.From.Port}
		if taken[key] {
			v.add(loc, CodeOutputTaken)
			ok = false
			continue
		}
		taken[key] = true
	}
	return ok
}

func (v *validator) checkReach(g Graph, byID map[string]int, sources []int) {
	adj := make([][]int, len(g.Nodes))
	for _, e := range g.Edges {
		adj[byID[e.From.Node]] = append(adj[byID[e.From.Node]], byID[e.To.Node])
	}

	const (
		white = iota
		gray
		black
	)
	color := make([]int, len(g.Nodes))
	onCycle := make([]bool, len(g.Nodes))
	var stack []int
	var visit func(int)
	visit = func(u int) {
		color[u] = gray
		stack = append(stack, u)
		for _, w := range adj[u] {
			switch color[w] {
			case white:
				visit(w)
			case gray:
				for j := len(stack) - 1; j >= 0; j-- {
					onCycle[stack[j]] = true
					if stack[j] == w {
						break
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[u] = black
	}
	for i := range g.Nodes {
		if color[i] == white {
			visit(i)
		}
	}
	for i, n := range g.Nodes {
		if onCycle[i] {
			v.add(nodeLoc(n.ID), CodeCycle)
		}
	}

	if len(sources) == 0 {
		return
	}
	seen := make([]bool, len(g.Nodes))
	queue := []int{sources[0]}
	seen[sources[0]] = true
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, w := range adj[u] {
			if !seen[w] {
				seen[w] = true
				queue = append(queue, w)
			}
		}
	}
	for i, n := range g.Nodes {
		if !seen[i] && n.Kind != nodes.KindEventSource {
			v.add(nodeLoc(n.ID), CodeUnreachable)
		}
	}
}

func (v *validator) checkInputs(g Graph, kinds []nodes.Kind, configs []nodes.Config) {
	in := map[portKey]bool{}
	for _, e := range g.Edges {
		in[portKey{Node: e.To.Node, Port: e.To.Port}] = true
	}
	for i, n := range g.Nodes {
		if kinds[i] == nil {
			continue
		}
		for _, p := range kinds[i].Inputs(configs[i]) {
			if !in[portKey{Node: n.ID, Port: p}] {
				v.add(nodeLoc(n.ID), CodeInputUnconnected)
				break
			}
		}
	}
}

func validCoord(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) <= maxPosition
}

func hasKey(m map[string]int, k string) bool {
	_, ok := m[k]
	return ok
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type portKey struct {
	Node string
	Port string
}

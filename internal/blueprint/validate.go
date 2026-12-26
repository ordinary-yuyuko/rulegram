package blueprint

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/nodes"
)

const MaxGraphErrors = 100

const (
	CodeSchemaUnsupported    = "schema_unsupported"
	CodeTooManyNodes         = "too_many_nodes"
	CodeSourceMissing        = "source_missing"
	CodeSourceExtra          = "source_extra"
	CodeRecordExtra          = "record_extra"
	CodeLabelsNotKept        = "labels_not_kept"
	CodeIDInvalid            = "id_invalid"
	CodeIDDuplicate          = "id_duplicate"
	CodeNameInvalid          = "name_invalid"
	CodeNameDuplicate        = "name_duplicate"
	CodePositionInvalid      = "position_invalid"
	CodeEdgeEndpointInvalid  = "edge_endpoint_invalid"
	CodeOutputTaken          = "output_taken"
	CodeInputTaken           = "input_taken"
	CodeEdgeKindMismatch     = "edge_kind_mismatch"
	CodeEdgeTypeMismatch     = "edge_type_mismatch"
	CodeEdgeRefMismatch      = "edge_ref_mismatch"
	CodeRefInvalid           = "ref_invalid"
	CodeRefDuplicate         = "ref_duplicate"
	CodeRefReserved          = "ref_reserved"
	CodeReserved             = "reserved"
	CodeCycle                = "cycle"
	CodeUnreachable          = "unreachable"
	CodeInputUnconnected     = "input_unconnected"
	CodeLLMUpstreamNotFound  = "llm_upstream_not_found"
	CodePresetNotFound       = "preset_not_found"
	CodeMaybeNil             = "maybe_nil"
	CodeMessageEmpty         = "message_empty"
	CodeNotGranted           = "not_granted"
	CodePublicPagesInactive  = "public_pages_inactive"
	CodeImageStorageInactive = "image_storage_inactive"
	CodeGroupKVDisabled      = "group_kv_disabled"
	CodeKVKeyFreeText        = "kv_key_free_text"
	maxPosition              = 1e6
	reservedOption           = "uncertain"
)

type Warning struct {
	Location string
	Code     string
	From     *int   `json:"from,omitempty"`
	To       *int   `json:"to,omitempty"`
	Param    string `json:"param,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

var graphIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

type validator struct {
	errs    []FieldError
	partial map[string]bool
}

func (v *validator) add(field, code string) {
	v.errs = append(v.errs, FieldError{Field: field, Code: code})
}

func nodeLoc(id string) string { return "nodes/" + id }

type ConditionInput struct {
	Port string `json:"port"`
	Node string `json:"node"`
	Var  string `json:"var"`
	Type string `json:"type"`
	From int    `json:"from"`
	To   int    `json:"to"`
	// Field names the config field From/To point into, for nodes with several template fields.
	Field string `json:"field,omitempty"`
}

type Condition struct {
	Inputs []ConditionInput `json:"inputs"`
}

type Validation struct {
	Errors    []FieldError
	Warnings  []Warning
	RefInputs map[string]Condition
	Scope     condexpr.Scope
	Graph     *Graph
}

func ValidateGraph(ctx context.Context, g Graph, groupID int64, chk nodes.Checker, gs grants.Set, kvDisabled bool) (Validation, error) {
	v := &validator{partial: map[string]bool{}}
	res := Validation{RefInputs: map[string]Condition{}, Scope: condexpr.Scope{}}
	warns, err := v.run(ctx, g, groupID, chk, gs, kvDisabled, &res)
	if err != nil {
		return Validation{}, err
	}
	res.Errors, res.Warnings = v.errs, warns
	if len(res.Errors) > MaxGraphErrors {
		res.Errors = res.Errors[:MaxGraphErrors]
	}
	return res, nil
}

type graphState struct {
	g       Graph
	idsOK   bool
	byID    map[string]int
	kinds   []nodes.Kind
	configs []nodes.Config
	failed  []bool
	refOK   []bool
	sources []int
	sinks   int
	ports   [][]nodes.Port
	checks  []*llmupstreams.NodeCheck
}

func (v *validator) run(ctx context.Context, g Graph, groupID int64, chk nodes.Checker, gs grants.Set, kvDisabled bool, res *Validation) ([]Warning, error) {
	if g.Schema != GraphSchemaVersion {
		v.add("graph", CodeSchemaUnsupported)
		return nil, nil
	}
	if len(g.Nodes) > nodes.MaxNodes {
		v.add("graph", CodeTooManyNodes)
		return nil, nil
	}

	st := &graphState{g: g}
	v.checkIDs(st)
	v.checkNodes(st)
	v.parseConfigs(st)
	st.ports = make([][]nodes.Port, len(g.Nodes))
	for i := range g.Nodes {
		if st.kinds[i] != nil {
			st.ports[i] = st.kinds[i].Ports(st.configs[i])
		}
	}
	if err := v.checkUpstreams(ctx, st, chk, groupID); err != nil {
		return nil, err
	}
	r := buildScope(st, res)

	if st.idsOK && v.checkEdges(g, st.byID, st.kinds, st.ports, st.failed, r) {
		v.checkCycles(g, st.byID, st.ports)
		v.checkReach(g, st.byID, st.ports, st.sources)
		v.checkInputs(g, st.ports, st.failed, r)
	}

	warns, nilChecked := v.checkRefTexts(st, r, res)
	warns = append(warns, configWarnings(st, gs, kvDisabled, res.Scope)...)

	if len(v.errs) == 0 && len(st.sources) > 0 {
		warns = append(warns, maybeNil(g, st.byID, st.ports, st.configs, st.sources[0], nilChecked)...)
	}

	return v.nodeWarnings(ctx, st, chk, groupID, warns), nil
}

func (v *validator) checkIDs(st *graphState) {
	st.idsOK = true
	st.byID = map[string]int{}
	for i, n := range st.g.Nodes {
		switch {
		case !graphIDRe.MatchString(n.ID):
			v.add(nodeLoc(n.ID), CodeIDInvalid)
			st.idsOK = false
		case hasKey(st.byID, n.ID):
			v.add(nodeLoc(n.ID), CodeIDDuplicate)
			st.idsOK = false
		default:
			st.byID[n.ID] = i
		}
	}
	edgeIDs := map[string]bool{}
	for _, e := range st.g.Edges {
		switch {
		case !graphIDRe.MatchString(e.ID):
			v.add("edges/"+e.ID, CodeIDInvalid)
			st.idsOK = false
		case edgeIDs[e.ID]:
			v.add("edges/"+e.ID, CodeIDDuplicate)
			st.idsOK = false
		default:
			edgeIDs[e.ID] = true
		}
	}
}

func (v *validator) checkNodes(st *graphState) {
	n := len(st.g.Nodes)
	st.kinds = make([]nodes.Kind, n)
	st.configs = make([]nodes.Config, n)
	st.failed = make([]bool, n)
	st.refOK = make([]bool, n)
	st.sources = []int{}
	names := map[string]bool{}
	refs := map[string]bool{}
	for i, n := range st.g.Nodes {
		loc := nodeLoc(n.ID)
		switch {
		case !nodes.ValidNodeName(n.Name):
			v.add(loc+"/name", CodeNameInvalid)
		case names[n.Name]:
			v.add(loc+"/name", CodeNameDuplicate)
		default:
			names[n.Name] = true
		}
		if c := nodes.ValidNodeDescription(n.Description); c != "" {
			v.add(loc+"/description", c)
		}
		switch {
		case nodes.IdentProblem(n.Ref) != "":
			v.add(loc+"/ref", CodeRefInvalid)
		case condexpr.Reserved(n.Ref), n.Ref == nodes.RunRoot:
			v.add(loc+"/ref", CodeRefReserved)
		case refs[n.Ref]:
			v.add(loc+"/ref", CodeRefDuplicate)
		default:
			refs[n.Ref] = true
			st.refOK[i] = true
		}
		if !validCoord(n.Position.X) || !validCoord(n.Position.Y) {
			v.add(loc+"/position", CodePositionInvalid)
		}
		k, ok := nodes.Get(n.Kind)
		if !ok {
			v.add(loc+"/kind", nodes.CodeUnknownValue)
			continue
		}
		st.kinds[i] = k
		if n.Kind == nodes.KindEventSource {
			st.sources = append(st.sources, i)
		}
		if n.Kind == nodes.KindRecordSink {
			if st.sinks++; st.sinks > 1 {
				v.add(loc, CodeRecordExtra)
			}
		}
	}
}

func (v *validator) parseConfigs(st *graphState) {
	var src *nodes.Source
	for j, i := range st.sources {
		if j > 0 {
			v.add(nodeLoc(st.g.Nodes[i].ID), CodeSourceExtra)
		}
		c := v.parse(st.g.Nodes[i], st.kinds[i], nil)
		st.configs[i], st.failed[i] = c, c == nil
		if sc, ok := c.(*nodes.EventSourceConfig); ok && j == 0 {
			src = &nodes.Source{Ref: st.g.Nodes[i].Ref, Config: sc}
		}
	}
	if len(st.sources) == 0 {
		v.add("graph", CodeSourceMissing)
	}
	for i, n := range st.g.Nodes {
		if st.kinds[i] == nil || n.Kind == nodes.KindEventSource {
			continue
		}
		c := v.parse(n, st.kinds[i], src)
		st.configs[i], st.failed[i] = c, c == nil
		if dc, ok := c.(*nodes.DecisionConfig); ok {
			v.tightenIdents(n, dc)
		}
	}
}

func (v *validator) checkUpstreams(ctx context.Context, st *graphState, chk nodes.Checker, groupID int64) error {
	st.checks = make([]*llmupstreams.NodeCheck, len(st.g.Nodes))
	for i := range st.g.Nodes {
		if dc, ok := st.configs[i].(*nodes.DecisionConfig); ok && chk != nil && !v.partial[st.g.Nodes[i].ID] {
			nc, err := chk.Check(ctx, groupID, dc.LLMUpstream, dc.Model)
			if err != nil {
				return err
			}
			st.checks[i] = &nc
		}
	}
	return nil
}

func buildScope(st *graphState, res *Validation) *refResolver {
	owners := map[string]int{}
	res.Scope[nodes.RunRoot] = nodes.RunShape
	for i, n := range st.g.Nodes {
		if !st.refOK[i] || st.kinds[i] == nil || st.configs[i] == nil {
			continue
		}
		if _, ok := st.kinds[i].Shape(st.configs[i], ""); !ok {
			continue
		}
		protocol := ""
		if nc := st.checks[i]; nc != nil && nc.Found {
			protocol = nc.Protocol
		}
		if _, isDec := st.configs[i].(*nodes.DecisionConfig); !isDec {
			protocol = ""
		}
		owners[n.Ref] = i
		res.Scope[n.Ref], _ = st.kinds[i].Shape(st.configs[i], protocol)
	}
	return &refResolver{kinds: st.kinds, configs: st.configs, ports: st.ports, owners: owners}
}

func (v *validator) checkRefTexts(st *graphState, r *refResolver, res *Validation) ([]Warning, map[int]map[string]bool) {
	var warns []Warning
	nilChecked := map[int]map[string]bool{}
	for i, n := range st.g.Nodes {
		rc, ok := st.configs[i].(nodes.RefConfig)
		if !ok {
			continue
		}
		cond := Condition{Inputs: []ConditionInput{}}
		for _, ref := range rc.RefInputs() {
			if o, varName, ok := r.target(i, ref.Port); ok {
				p, _ := findPort(st.ports[o], varName)
				cond.Inputs = append(cond.Inputs, ConditionInput{Port: ref.Port, Node: st.g.Nodes[o].ID, Var: varName, Type: p.Type, From: ref.From, To: ref.To, Field: ref.In})
			}
		}
		res.RefInputs[n.ID] = cond
		for _, rt := range rc.RefTexts() {
			warns = append(warns, v.checkRefText(nodeLoc(n.ID)+"/config/"+rt.Field, rt, res.Scope, i, nilChecked)...)
		}
	}
	return warns, nilChecked
}

func (v *validator) checkRefText(loc string, rt nodes.RefText, scope condexpr.Scope, i int, nilChecked map[int]map[string]bool) []Warning {
	var errs, ws []condexpr.Issue
	if rt.Template {
		errs, ws = condexpr.CheckTemplate(rt.Text, scope)
	} else {
		var nc []string
		errs, ws, nc = condexpr.Check(rt.Text, scope)
		nilChecked[i] = map[string]bool{}
		for _, p := range nc {
			nilChecked[i][p] = true
		}
	}
	for _, is := range errs {
		from, to := is.From, is.To
		v.errs = append(v.errs, FieldError{Field: loc, Code: is.Code, From: &from, To: &to, Param: is.Param, Detail: is.Detail})
	}
	var warns []Warning
	for _, is := range ws {
		from, to := is.From, is.To
		warns = append(warns, Warning{Location: loc, Code: is.Code, From: &from, To: &to, Param: is.Param, Detail: is.Detail})
	}
	return warns
}

func configWarnings(st *graphState, gs grants.Set, kvDisabled bool, scope condexpr.Scope) []Warning {
	g, configs := st.g, st.configs
	var warns []Warning
	warns = append(warns, messageEmpty(g, configs)...)
	warns = append(warns, notGranted(g, configs, gs)...)
	warns = append(warns, publicPagesInactive(g, configs)...)
	warns = append(warns, imageStorageInactive(g, configs)...)
	warns = append(warns, kvWarnings(g, configs, scope, kvDisabled)...)
	if st.sinks == 0 {
		for _, n := range g.Nodes {
			if n.Kind == nodes.KindAddLabels {
				warns = append(warns, Warning{Location: nodeLoc(n.ID), Code: CodeLabelsNotKept})
			}
		}
	}
	return warns
}

func (v *validator) nodeWarnings(ctx context.Context, st *graphState, chk nodes.Checker, groupID int64, warns []Warning) []Warning {
	imagesOn := false
	for _, c := range st.configs {
		if sc, ok := c.(*nodes.EventSourceConfig); ok && sc.Images {
			imagesOn = true
		}
	}
	for i, n := range st.g.Nodes {
		if st.configs[i] == nil {
			continue
		}
		if _, ok := st.configs[i].(*nodes.DecisionConfig); ok {
			warns = v.upstreamFindings(nodeLoc(n.ID), st.checks[i], imagesOn, warns)
			continue
		}
		for _, w := range st.kinds[i].Warnings(ctx, chk, groupID, st.configs[i]) {
			warns = append(warns, Warning{Location: nodeLoc(n.ID), Code: w.Code})
		}
	}
	return warns
}

func (v *validator) upstreamFindings(loc string, nc *llmupstreams.NodeCheck, imagesOn bool, warns []Warning) []Warning {
	if nc == nil {
		return warns
	}
	switch {
	case !nc.Found:
		v.add(loc+"/config/llm_upstream", CodeLLMUpstreamNotFound)
	case !nc.PresetFound:
		v.add(loc+"/config/model/preset_id", CodePresetNotFound)
	case nc.Reason != "":
		warns = append(warns, Warning{Location: loc, Code: nc.Reason})
	}
	if imagesOn && nc.Found && nc.PresetFound && !nc.AllowImages {
		warns = append(warns, Warning{Location: loc + "/config/llm_upstream", Code: llmupstreams.ReasonImagesNotAllowed})
	}
	return warns
}

func maybeNil(g Graph, byID map[string]int, ports [][]nodes.Port, configs []nodes.Config, src int, nilChecked map[int]map[string]bool) []Warning {
	adj := adjacency(g, byID, ports, true)
	var warns []Warning
	for _, e := range g.Edges {
		fi, ti := byID[e.From.Node], byID[e.To.Node]
		if fi == src || edgeIsExec(e, byID, ports) {
			continue
		}
		if rc, ok := configs[ti].(nodes.RefConfig); ok {
			if isTemplateConfig(rc) {
				continue
			}
			if root := refRoot(rc, e.To.Port); root != "" && nilChecked[ti][root] {
				continue
			}
		}
		if reachableWithout(adj, src, ti, fi) {
			warns = append(warns, Warning{Location: "edges/" + e.ID, Code: CodeMaybeNil})
		}
	}
	return warns
}

func kvWarnings(g Graph, configs []nodes.Config, scope condexpr.Scope, disabled bool) []Warning {
	var warns []Warning
	for i, n := range g.Nodes {
		kc, ok := configs[i].(*nodes.KVConfig)
		if !ok || kc.Op == "" {
			continue
		}
		loc := nodeLoc(n.ID) + "/config/key"
		if disabled {
			warns = append(warns, Warning{Location: loc, Code: CodeGroupKVDisabled})
		}
		kinds, _ := condexpr.TemplateKinds(kc.Key, scope)
		for _, k := range kinds {
			if k != condexpr.KindNumber && k != condexpr.KindBool {
				warns = append(warns, Warning{Location: loc, Code: CodeKVKeyFreeText})
				break
			}
		}
	}
	return warns
}

func messageEmpty(g Graph, configs []nodes.Config) []Warning {
	mentioned := map[string]bool{}
	for _, e := range g.Edges {
		if e.To.Port == nodes.PortMention {
			mentioned[e.To.Node] = true
		}
	}
	var warns []Warning
	for i, n := range g.Nodes {
		sc, ok := configs[i].(*nodes.SendMessageConfig)
		if !ok || strings.TrimSpace(sc.Text) != "" || sc.MentionAdmins || len(sc.Mentions) > 0 || mentioned[n.ID] {
			continue
		}
		warns = append(warns, Warning{Location: nodeLoc(n.ID) + "/config/text", Code: CodeMessageEmpty})
	}
	return warns
}

func isTemplateConfig(rc nodes.RefConfig) bool {
	for _, rt := range rc.RefTexts() {
		if !rt.Template {
			return false
		}
	}
	return true
}

func refRoot(rc nodes.RefConfig, port string) string {
	for _, r := range rc.RefInputs() {
		if r.Port == port {
			return r.Root
		}
	}
	return ""
}

func reachableWithout(adj [][]int, from, to, skip int) bool {
	seen := make([]bool, len(adj))
	seen[from], seen[skip] = true, true
	queue := []int{from}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		if u == to {
			return true
		}
		for _, w := range adj[u] {
			if !seen[w] {
				seen[w] = true
				queue = append(queue, w)
			}
		}
	}
	return false
}

type refResolver struct {
	kinds   []nodes.Kind
	configs []nodes.Config
	ports   [][]nodes.Port
	owners  map[string]int
}

func (r *refResolver) target(i int, port string) (int, string, bool) {
	rc, ok := r.configs[i].(nodes.RefConfig)
	if !ok {
		return 0, "", false
	}
	for _, ref := range rc.RefInputs() {
		if ref.Port != port {
			continue
		}
		o, ok := r.owners[ref.Root]
		if !ok {
			return 0, "", false
		}
		name := r.kinds[o].RefVar(ref.Field)
		if p, ok := findPort(r.ports[o], name); !ok || p.Kind != nodes.PortVar {
			return 0, "", false
		}
		return o, name, true
	}
	return 0, "", false
}

func (v *validator) parse(n GraphNode, k nodes.Kind, src *nodes.Source) nodes.Config {
	c, fes := k.ParseConfig(n.Config, src)
	for _, fe := range fes {
		f := nodeLoc(n.ID) + "/config"
		if fe.Path != "" {
			f += "/" + fe.Path
		}
		v.errs = append(v.errs, FieldError{Field: f, Code: fe.Code, From: fe.From, To: fe.To, Param: fe.Param, Detail: fe.Detail})
	}
	if len(fes) > 0 && c == nil {
		return nil
	}
	if len(fes) > 0 {
		v.partial[n.ID] = true
	}
	return c
}

// The stricter question/option ID rules live here instead of in ParseConfig:
// the runner calls ParseConfig on every step, so tightening it there would
// stop versions saved under the old rules from executing at all.
func (v *validator) tightenIdents(n GraphNode, dc *nodes.DecisionConfig) {
	base := nodeLoc(n.ID) + "/config/questions/"
	for i, q := range dc.Questions {
		qp := base + strconv.Itoa(i)
		if nodes.IdentProblem(q.Name) != "" {
			v.add(qp+"/name", nodes.CodeInvalidChars)
		}
		for j, o := range q.Options {
			op := qp + "/options/" + strconv.Itoa(j) + "/name"
			switch {
			case nodes.IdentProblem(o.Name) != "":
				v.add(op, nodes.CodeInvalidChars)
			case o.Name == reservedOption:
				v.add(op, CodeReserved)
			}
		}
	}
}

func findPort(ps []nodes.Port, name string) (nodes.Port, bool) {
	for _, p := range ps {
		if p.Name == name {
			return p, true
		}
	}
	return nodes.Port{}, false
}

func isOutput(p nodes.Port) bool { return p.Kind == nodes.PortExecOut || p.Kind == nodes.PortVar }
func isInput(p nodes.Port) bool  { return p.Kind == nodes.PortExecIn || p.Kind == nodes.PortDataIn }

func typeAccepts(in, have string) bool {
	return in == nodes.TypeRef || nodes.TypeAccepts(in, have)
}

func (v *validator) checkEdges(g Graph, byID map[string]int, kinds []nodes.Kind, ports [][]nodes.Port, failed []bool, r *refResolver) bool {
	ok := true
	execTaken := map[portKey]bool{}
	dataTaken := map[portKey]bool{}
	for _, e := range g.Edges {
		loc := "edges/" + e.ID
		fi, fok := byID[e.From.Node]
		ti, tok := byID[e.To.Node]
		if !fok || !tok || kinds[fi] == nil || kinds[ti] == nil {
			v.add(loc, CodeEdgeEndpointInvalid)
			ok = false
			continue
		}
		fp, fpok := findPort(ports[fi], e.From.Port)
		tp, tpok := findPort(ports[ti], e.To.Port)
		if failed[ti] && (!tpok || tp.Kind == nodes.PortDataIn) {
			continue
		}
		if failed[fi] && !fpok {
			continue
		}
		if !fpok || !tpok || !isOutput(fp) || !isInput(tp) {
			v.add(loc, CodeEdgeEndpointInvalid)
			ok = false
			continue
		}
		if (fp.Kind == nodes.PortExecOut) != (tp.Kind == nodes.PortExecIn) {
			v.add(loc, CodeEdgeKindMismatch)
			ok = false
			continue
		}
		if fp.Kind == nodes.PortExecOut {
			key := portKey{Node: e.From.Node, Port: e.From.Port}
			if execTaken[key] {
				v.add(loc, CodeOutputTaken)
				ok = false
				continue
			}
			execTaken[key] = true
			continue
		}
		key := portKey{Node: e.To.Node, Port: e.To.Port}
		if dataTaken[key] {
			v.add(loc, CodeInputTaken)
			ok = false
			continue
		}
		dataTaken[key] = true
		if tp.Type == nodes.TypeRef {
			if o, name, found := r.target(ti, tp.Name); !found || o != fi || name != fp.Name {
				v.errs = append(v.errs, FieldError{Field: loc, Code: CodeEdgeRefMismatch, Param: tp.Name})
				ok = false
			}
			continue
		}
		if !typeAccepts(tp.Type, fp.Type) {
			v.errs = append(v.errs, FieldError{Field: loc, Code: CodeEdgeTypeMismatch, Param: tp.Type + "," + fp.Type})
			ok = false
		}
	}
	return ok
}

func edgeIsExec(e Edge, byID map[string]int, ports [][]nodes.Port) bool {
	p, _ := findPort(ports[byID[e.From.Node]], e.From.Port)
	return p.Kind == nodes.PortExecOut
}

func adjacency(g Graph, byID map[string]int, ports [][]nodes.Port, exec bool) [][]int {
	adj := make([][]int, len(g.Nodes))
	for _, e := range g.Edges {
		fi, fok := byID[e.From.Node]
		ti, tok := byID[e.To.Node]
		if !fok || !tok {
			continue
		}
		if p, ok := findPort(ports[fi], e.From.Port); !ok || (p.Kind == nodes.PortExecOut) != exec {
			continue
		}
		adj[fi] = append(adj[fi], ti)
	}
	return adj
}

func markCycles(adj [][]int, onCycle []bool) {
	const (
		white = iota
		gray
		black
	)
	color := make([]int, len(adj))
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
				for _, s := range slices.Backward(stack) {
					onCycle[s] = true
					if s == w {
						break
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[u] = black
	}
	for i := range adj {
		if color[i] == white {
			visit(i)
		}
	}
}

func (v *validator) checkCycles(g Graph, byID map[string]int, ports [][]nodes.Port) {
	onCycle := make([]bool, len(g.Nodes))
	markCycles(adjacency(g, byID, ports, true), onCycle)
	markCycles(adjacency(g, byID, ports, false), onCycle)
	for i, n := range g.Nodes {
		if onCycle[i] {
			v.add(nodeLoc(n.ID), CodeCycle)
		}
	}
}

func (v *validator) checkReach(g Graph, byID map[string]int, ports [][]nodes.Port, sources []int) {
	if len(sources) == 0 {
		return
	}
	adj := adjacency(g, byID, ports, true)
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

func (v *validator) checkInputs(g Graph, ports [][]nodes.Port, failed []bool, r *refResolver) {
	in := map[portKey]bool{}
	for _, e := range g.Edges {
		in[portKey{Node: e.To.Node, Port: e.To.Port}] = true
	}
	for i, n := range g.Nodes {
		if failed[i] {
			continue
		}
		for _, p := range ports[i] {
			if p.Type == nodes.TypeRef {
				if _, _, ok := r.target(i, p.Name); !ok {
					continue
				}
			}
			if p.Required && isInput(p) && !in[portKey{Node: n.ID, Port: p.Name}] {
				v.add(nodeLoc(n.ID)+"/ports/"+p.Name, CodeInputUnconnected)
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

type portKey struct {
	Node string
	Port string
}

func notGranted(g Graph, configs []nodes.Config, gs grants.Set) []Warning {
	var warns, records []Warning
	for i, n := range g.Nodes {
		if rc, ok := configs[i].(*nodes.RecordSinkConfig); ok && rc.ImageStorage == nodes.ImageStorageStored && !gs.ImageStorage {
			records = append(records, Warning{Location: nodeLoc(n.ID) + "/config/image_storage", Code: CodeNotGranted, Param: string(grants.ImageStorage)})
		}
		sc, ok := configs[i].(*nodes.EventSourceConfig)
		if !ok {
			continue
		}
		for _, sw := range sourceSwitches {
			if *sw.on(sc) && !granted(gs, sw.item) {
				warns = append(warns, Warning{Location: nodeLoc(n.ID) + "/config/" + string(sw.item), Code: CodeNotGranted, Param: string(sw.item)})
			}
		}
	}
	return append(warns, records...)
}

func imageStorageInactive(g Graph, configs []nodes.Config) []Warning {
	images := false
	for _, c := range configs {
		if sc, ok := c.(*nodes.EventSourceConfig); ok && sc.Images && hasField(sc.Event, "images") {
			images = true
		}
	}
	if images {
		return nil
	}
	var warns []Warning
	for i, n := range g.Nodes {
		if rc, ok := configs[i].(*nodes.RecordSinkConfig); ok && rc.ImageStorage == nodes.ImageStorageStored {
			warns = append(warns, Warning{Location: nodeLoc(n.ID) + "/config/image_storage", Code: CodeImageStorageInactive})
		}
	}
	return warns
}

func hasField(event, field string) bool {
	return slices.Contains(nodes.Events[event].ConfigFields, field)
}

func publicPagesInactive(g Graph, configs []nodes.Config) []Warning {
	var warns []Warning
	for i, n := range g.Nodes {
		if sc, ok := configs[i].(*nodes.EventSourceConfig); ok && sc.PublicPages && !sc.References {
			warns = append(warns, Warning{Location: nodeLoc(n.ID) + "/config/public_pages", Code: CodePublicPagesInactive})
		}
	}
	return warns
}

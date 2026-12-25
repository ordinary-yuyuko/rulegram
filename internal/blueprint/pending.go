package blueprint

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/madousho-ai/madoumaki/internal/nodes"
)

type Saver int

const (
	SaverOwner Saver = iota
	SaverAdminHeld
	SaverAdminFree
)

type SaverInfo struct {
	IsRoot    bool
	AdminType string
}

func SendKinds() []string { return []string{nodes.KindSendMessage, nodes.KindDMAdmins} }

func isSendKind(kind string) bool { return slices.Contains(SendKinds(), kind) }

func upgraded(g Graph) Graph {
	if g.Schema != 1 {
		return g
	}
	c := g
	c.Nodes = slices.Clone(g.Nodes)
	c.Edges = slices.Clone(g.Edges)
	return upgradeGraph(c)
}

func canonicalJSON(raw json.RawMessage) string {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return string(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

func isExecPort(kind, port string) bool {
	k, ok := nodes.Get(kind)
	if !ok {
		return false
	}
	p, ok := findPort(k.Ports(nil), port)
	return ok && p.Kind == nodes.PortExecOut
}

type upstreamKey struct {
	FromNode, FromPort, ToPort string
	Kind, Ref, Config          string
}

// 只比数据线的上游：它们决定文案里读到什么；执行线的上游是触发条件，规定了不管。
func sendInputs(g Graph) (map[string]string, map[string][]upstreamKey) {
	byID := make(map[string]GraphNode, len(g.Nodes))
	cfg := make(map[string]string, len(g.Nodes))
	for _, n := range g.Nodes {
		byID[n.ID] = n
		if isSendKind(n.Kind) {
			cfg[n.ID] = canonicalJSON(n.Config)
		}
	}
	in := map[string][]upstreamKey{}
	for _, e := range g.Edges {
		to, ok := byID[e.To.Node]
		if !ok || !isSendKind(to.Kind) {
			continue
		}
		from, ok := byID[e.From.Node]
		if !ok || isExecPort(from.Kind, e.From.Port) {
			continue
		}
		in[to.ID] = append(in[to.ID], upstreamKey{
			FromNode: e.From.Node, FromPort: e.From.Port, ToPort: e.To.Port,
			Kind: from.Kind, Ref: from.Ref, Config: canonicalJSON(from.Config),
		})
	}
	for id := range in {
		slices.SortFunc(in[id], func(a, b upstreamKey) int {
			for _, p := range [][2]string{{a.FromNode, b.FromNode}, {a.FromPort, b.FromPort}, {a.ToPort, b.ToPort}, {a.Kind, b.Kind}, {a.Ref, b.Ref}, {a.Config, b.Config}} {
				if p[0] != p[1] {
					if p[0] < p[1] {
						return -1
					}
					return 1
				}
			}
			return 0
		})
		in[id] = slices.Compact(in[id])
	}
	return cfg, in
}

func ChangedSendNodes(prev *Graph, next Graph) map[string]bool {
	nextCfg, nextIn := sendInputs(upgraded(next))
	out := map[string]bool{}
	if prev == nil {
		for id := range nextCfg {
			out[id] = true
		}
		return out
	}
	prevCfg, prevIn := sendInputs(upgraded(*prev))
	for id, c := range nextCfg {
		pc, ok := prevCfg[id]
		if !ok || pc != c || !slices.Equal(prevIn[id], nextIn[id]) {
			out[id] = true
		}
	}
	return out
}

func PendingAfterSave(prev *Graph, prevPending []string, next Graph, who Saver) []string {
	present := map[string]bool{}
	for _, n := range next.Nodes {
		if isSendKind(n.Kind) {
			present[n.ID] = true
		}
	}
	set := map[string]bool{}
	for _, id := range prevPending {
		if present[id] {
			set[id] = true
		}
	}
	if who != SaverAdminFree {
		for id := range ChangedSendNodes(prev, next) {
			if who == SaverOwner {
				delete(set, id)
			} else {
				set[id] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

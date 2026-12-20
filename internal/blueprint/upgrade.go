package blueprint

import (
	"encoding/json"
	"strconv"

	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

var upgradeRefPrefix = map[string]string{
	nodes.KindDecision:   "d",
	nodes.KindRecordSink: "r",
	nodes.KindStop:       "s",
}

func upgradeGraph(g Graph) Graph {
	counts := map[string]int{}
	var src *GraphNode
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Kind == nodes.KindEventSource && src == nil {
			n.Ref = "src"
			src = n
			continue
		}
		p, ok := upgradeRefPrefix[n.Kind]
		if !ok {
			p = n.Kind
		}
		counts[p]++
		n.Ref = p + strconv.Itoa(counts[p])
	}
	if src != nil {
		var cfg struct {
			Event string `json:"event"`
		}
		_ = json.Unmarshal(src.Config, &cfg)
		port := nodes.VarMessage
		if cfg.Event == nodes.EventMemberJoin {
			port = nodes.VarMemberJoin
		}
		used := map[string]bool{}
		for _, e := range g.Edges {
			used[e.ID] = true
		}
		next := 1
		for _, n := range g.Nodes {
			if n.Kind != nodes.KindDecision {
				continue
			}
			id := "u" + strconv.Itoa(next)
			for used[id] {
				next++
				id = "u" + strconv.Itoa(next)
			}
			used[id] = true
			next++
			g.Edges = append(g.Edges, Edge{ID: id, From: PortRef{Node: src.ID, Port: port}, To: PortRef{Node: n.ID, Port: "event"}})
		}
	}
	g.Schema = GraphSchemaVersion
	return g
}

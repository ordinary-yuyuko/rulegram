package blueprint

import (
	"context"

	"github.com/madousho-ai/madoumaki/internal/nodes"
)

func normalize(g Graph) (Graph, bool) {
	if g.Schema == 1 {
		return upgradeGraph(g), true
	}
	return g, false
}

type prepared struct {
	Graph        Graph
	Validation   Validation
	TurnedOff    []TurnedOff
	Event        string
	SourceConfig string
}

func (s *Service) prepare(ctx context.Context, groupID int64, g Graph) (prepared, error) {
	gs, kvOff, err := s.groupState(ctx, groupID)
	if err != nil {
		return prepared{}, err
	}
	g, _ = normalize(g)
	g, off := TurnOff(g, gs)
	nodesOut := make([]GraphNode, len(g.Nodes))
	copy(nodesOut, g.Nodes)
	for i, n := range nodesOut {
		if n.Kind != nodes.KindDecision {
			continue
		}
		// 协议只是导入时对照用的提示；留在库里的话，导入后换成别的协议的LLM上游，库里这个值就是错的。
		cfg, had, err := nodes.StripDecisionProtocol(n.Config)
		if err != nil {
			return prepared{}, err
		}
		if had {
			nodesOut[i].Config = cfg
		}
	}
	g.Nodes = nodesOut
	val, err := ValidateGraph(ctx, g, groupID, s.checker(), gs, kvOff)
	if err != nil {
		return prepared{}, err
	}
	p := prepared{Graph: g, Validation: val, TurnedOff: off}
	if len(val.Errors) > 0 {
		return p, nil
	}
	p.Event, p.SourceConfig, err = sourceOf(g)
	if err != nil {
		return prepared{}, err
	}
	return p, nil
}

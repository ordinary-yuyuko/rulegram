package blueprint

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func (s *Service) GroupLLMUpstreamUsers(ctx context.Context, groupID, groupLLMUpstreamID int64) ([]llmupstreams.NodeRef, error) {
	bs, err := store.ListBlueprints(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	var out []llmupstreams.NodeRef
	for _, b := range bs {
		v, err := store.GetVersion(ctx, s.o.DB, groupID, b.ID, b.CurrentVersion)
		if err != nil {
			return nil, err
		}
		g, err := DecodeGraph(v.Graph)
		if err != nil {
			return nil, err
		}
		for _, n := range g.Nodes {
			if n.Kind != nodes.KindDecision {
				continue
			}
			var c struct {
				LLMUpstream struct {
					Kind string `json:"kind"`
					ID   int64  `json:"id"`
				} `json:"llm_upstream"`
			}
			if json.Unmarshal(n.Config, &c) != nil {
				continue
			}
			if c.LLMUpstream.Kind == nodes.UpstreamGroup && c.LLMUpstream.ID == groupLLMUpstreamID {
				out = append(out, llmupstreams.NodeRef{BlueprintID: b.ID, BlueprintName: b.Name, NodeID: n.ID, NodeName: n.Name})
			}
		}
	}
	return out, nil
}

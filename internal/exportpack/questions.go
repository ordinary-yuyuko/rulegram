package exportpack

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const graphCacheSize = 64

type versionGetter func(ctx context.Context, groupID, id int64) (*store.BlueprintVersion, error)

type graphCache struct {
	get    versionGetter
	order  []int64
	graphs map[int64]*blueprint.Graph
}

func newGraphCache(get versionGetter) *graphCache {
	return &graphCache{get: get, graphs: map[int64]*blueprint.Graph{}}
}

func (c *graphCache) len() int { return len(c.graphs) }

func (c *graphCache) graph(ctx context.Context, groupID, versionID int64) (*blueprint.Graph, error) {
	if g, ok := c.graphs[versionID]; ok {
		i := slices.Index(c.order, versionID)
		c.order = append(slices.Delete(c.order, i, i+1), versionID)
		return g, nil
	}
	var g *blueprint.Graph
	v, err := c.get(ctx, groupID, versionID)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return nil, err
	default:
		if decoded, err := blueprint.DecodeGraph(v.Graph); err == nil {
			g = &decoded
		}
	}
	if len(c.order) >= graphCacheSize {
		delete(c.graphs, c.order[0])
		c.order = c.order[1:]
	}
	c.graphs[versionID] = g
	c.order = append(c.order, versionID)
	return g, nil
}

type outQuestion struct {
	ID           string      `json:"id"`
	Type         string      `json:"type"`
	Instructions string      `json:"instructions"`
	Yes          string      `json:"yes"`
	No           string      `json:"no"`
	Options      []outOption `json:"options"`
}

type outOption struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (r *row) questions(nodeID string) []outQuestion {
	if r.graph == nil {
		return nil
	}
	for _, n := range r.graph.Nodes {
		if n.ID != nodeID {
			continue
		}
		if n.Kind != nodes.KindDecision {
			return nil
		}
		var cfg struct {
			Questions []nodes.Question `json:"questions"`
		}
		if json.Unmarshal(n.Config, &cfg) != nil || cfg.Questions == nil {
			return nil
		}
		out := make([]outQuestion, len(cfg.Questions))
		for i, q := range cfg.Questions {
			o := outQuestion{ID: q.Name, Type: q.Type, Instructions: r.text(q.Instructions), Yes: r.text(q.Yes), No: r.text(q.No), Options: []outOption{}}
			for _, op := range q.Options {
				o.Options = append(o.Options, outOption{Name: op.Name, Description: r.text(op.Description)})
			}
			out[i] = o
		}
		return out
	}
	return nil
}

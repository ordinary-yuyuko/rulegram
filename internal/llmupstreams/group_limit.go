package llmupstreams

import (
	"context"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func (s *Service) EffectiveGroupLimit(ctx context.Context, g *store.Group) (limit int, custom bool, err error) {
	return effectiveGroupLimit(ctx, s.o.DB.WithContext(ctx), g)
}

func effectiveGroupLimit(ctx context.Context, db *gorm.DB, g *store.Group) (int, bool, error) {
	if g.LLMUpstreamLimit != nil {
		return *g.LLMUpstreamLimit, true, nil
	}
	limit, _, _, err := store.GetGroupLLMUpstreamLimit(ctx, db)
	return limit, false, err
}

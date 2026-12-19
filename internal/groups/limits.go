package groups

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	minGroupLimit = 1
	maxGroupLimit = 1000
)

var ErrInvalidLimit = errors.New("limit must be between 1 and 1000")

func (s *Service) SetLimits(ctx context.Context, groupID int64, blueprintLimit, llmUpstreamLimit *int) error {
	for _, l := range []*int{blueprintLimit, llmUpstreamLimit} {
		if l != nil && (*l < minGroupLimit || *l > maxGroupLimit) {
			return ErrInvalidLimit
		}
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&store.Group{}).Where("id = ?", groupID).UpdateColumns(map[string]any{
			"blueprint_limit":    blueprintLimit,
			"llm_upstream_limit": llmUpstreamLimit,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return store.ErrNotFound
		}
		return nil
	})
}

package groups

import (
	"context"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func (s *Service) SetLLMUpstreamDelegation(ctx context.Context, groupID int64, enabled bool) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&store.Group{}).Where("id = ?", groupID).UpdateColumn("llm_upstream_delegation", enabled)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return store.ErrNotFound
		}
		return nil
	})
}

func (s *Service) SetRecordExportDelegation(ctx context.Context, groupID int64, enabled bool) error {
	res := s.o.DB.WithContext(ctx).Model(&store.Group{}).Where("id = ?", groupID).UpdateColumn("record_export_delegation", enabled)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Service) SetServiceBotDelegation(ctx context.Context, groupID int64, enabled bool) error {
	return s.setSwitch(ctx, groupID, "service_bot_delegation", enabled)
}

func (s *Service) SetSendNodesDelegation(ctx context.Context, groupID int64, enabled bool) error {
	return s.setSwitch(ctx, groupID, "send_nodes_delegation", enabled)
}

func (s *Service) setSwitch(ctx context.Context, groupID int64, column string, enabled bool) error {
	res := s.o.DB.WithContext(ctx).Model(&store.Group{}).Where("id = ?", groupID).UpdateColumn(column, enabled)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return store.ErrNotFound
	}
	return nil
}

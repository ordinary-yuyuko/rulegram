package groupkv

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/store"
)

const (
	sweepBatch      = 500
	sweepMaxBatches = 20
	purgeBatch      = 500
)

func (s *Service) SweepExpired(ctx context.Context) error {
	var ids []int64
	if err := s.o.DB.WithContext(ctx).Model(&store.GroupKVStats{}).Order("group_id").Pluck("group_id", &ids).Error; err != nil {
		return err
	}
	failed := 0
	for _, gid := range ids {
		if err := s.sweepGroup(ctx, gid); err != nil {
			s.o.Logger.Warn("group kv sweep failed", "group_id", gid, "err", err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d groups failed", failed)
	}
	return nil
}

func (s *Service) sweepGroup(ctx context.Context, groupID int64) error {
	for range sweepMaxBatches {
		var more bool
		err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if _, err := store.TouchGroupKV(ctx, tx, groupID); err != nil {
				return err
			}
			n, m, err := store.DeleteGroupKVBatch(ctx, tx, groupID, true, s.o.Clock(), sweepBatch)
			if err != nil {
				return err
			}
			more = m
			return store.AddGroupKVItems(ctx, tx, groupID, -n)
		})
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	return nil
}

func PurgeBatch(ctx context.Context, tx *gorm.DB, groupID int64) (bool, error) {
	if _, err := store.TouchGroupKV(ctx, tx, groupID); err != nil {
		return false, err
	}
	n, more, err := store.DeleteGroupKVBatch(ctx, tx, groupID, false, time.Time{}, purgeBatch)
	if err != nil {
		return false, err
	}
	if err := store.AddGroupKVItems(ctx, tx, groupID, -n); err != nil {
		return false, err
	}
	return more, nil
}

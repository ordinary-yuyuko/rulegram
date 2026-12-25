package retention

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const purgeBatch = 500

var (
	purgeMaxBatches  = 200
	beforePurgeFinal func(groupID int64)
)

type GroupState struct {
	BotStatus string
	LeftAt    *time.Time
	PurgedAt  *time.Time
}

func stateOf(g *store.Group) GroupState {
	return GroupState{BotStatus: g.BotStatus, LeftAt: g.LeftAt, PurgedAt: g.PurgedAt}
}

func purgeDue(g GroupState, afterLeft time.Duration, now time.Time) bool {
	if afterLeft == 0 || g.BotStatus != store.BotStatusLeft || g.LeftAt == nil {
		return false
	}
	if !g.LeftAt.Before(now.Add(-afterLeft)) {
		return false
	}
	return g.PurgedAt == nil || g.PurgedAt.Before(*g.LeftAt)
}

func (s *Service) PurgeAt(botStatus string, leftAt, purgedAt *time.Time) *time.Time {
	if s.o.AfterLeft == 0 || botStatus != store.BotStatusLeft || leftAt == nil {
		return nil
	}
	if purgedAt != nil && !purgedAt.Before(*leftAt) {
		return nil
	}
	at := leftAt.Add(s.o.AfterLeft)
	return &at
}

var errNoLongerDue = errors.New("group no longer due for purge")

// lockDue is run at the start of every purge transaction: purging takes many transactions and the bot
// can be added back between two of them; without looking again a group that just came back is wiped.
func (s *Service) lockDue(ctx context.Context, tx *gorm.DB, groupID int64) (*store.Group, error) {
	g, err := store.LockGroupByID(ctx, tx, groupID)
	if err != nil {
		return nil, err
	}
	if !purgeDue(stateOf(g), s.o.AfterLeft, s.o.Clock()) {
		return nil, errNoLongerDue
	}
	return g, nil
}

// 必须先锁计数行再 lockDue：写命令先改计数行，同一事务里再改它自己刚产生的版本时，外键检查会去拿
// groups 行的 KEY SHARE；这里要是先拿 groups 行的 FOR UPDATE 再等计数行，两边顺序相反会死锁。
func (s *Service) lockDueKV(ctx context.Context, tx *gorm.DB, groupID int64) (*store.Group, error) {
	if _, err := store.TouchGroupKV(ctx, tx, groupID); err != nil {
		return nil, err
	}
	return s.lockDue(ctx, tx, groupID)
}

func (s *Service) sweepLeft(ctx context.Context) error {
	if s.o.AfterLeft == 0 {
		return nil
	}
	groups, err := store.ListPurgeCandidates(ctx, s.o.DB, s.o.Clock().Add(-s.o.AfterLeft))
	if err != nil {
		return err
	}
	failed := 0
	for i := range groups {
		if err := s.purgeGroup(ctx, groups[i].ID); err != nil {
			s.o.Log.WarnContext(ctx, "group data purge failed", "group_id", groups[i].ID, "err", err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d groups failed", failed)
	}
	return nil
}

func (s *Service) purgeGroup(ctx context.Context, groupID int64) error {
	err := s.purgeGroupSteps(ctx, groupID)
	if errors.Is(err, errNoLongerDue) {
		return nil
	}
	return err
}

func (s *Service) purgeGroupSteps(ctx context.Context, groupID int64) error {
	batches := 0
	for _, t := range []store.Trimmable{store.TrimRecords, store.TrimActionLogs} {
		for more := true; more; {
			if batches >= purgeMaxBatches {
				return nil
			}
			batches++
			err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if _, err := s.lockDue(ctx, tx, groupID); err != nil {
					return err
				}
				var err error
				_, more, err = store.DeleteOldest(ctx, tx, t, groupID, math.MaxInt64, time.Time{}, purgeBatch)
				return err
			})
			if err != nil {
				return err
			}
		}
	}
	if s.o.GroupKV != nil {
		for more := true; more; {
			if batches >= purgeMaxBatches {
				return nil
			}
			batches++
			err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if _, err := s.lockDueKV(ctx, tx, groupID); err != nil {
					return err
				}
				var err error
				more, err = groupkv.PurgeBatch(ctx, tx, groupID)
				return err
			})
			if err != nil {
				return err
			}
		}
	}
	ids, err := store.ListGroupBlueprintIDs(ctx, s.o.DB, groupID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.o.KV.DropTraces(ctx, id); err != nil {
			s.o.Log.WarnContext(ctx, "drop blueprint traces failed", "group_id", groupID, "blueprint_id", id, "err", err)
		}
	}
	if beforePurgeFinal != nil {
		beforePurgeFinal(groupID)
	}
	var g *store.Group
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if g, err = s.lockDueKV(ctx, tx, groupID); err != nil {
			return err
		}
		return store.PurgeGroupContent(ctx, tx, groupID, s.o.Clock())
	})
	if err != nil {
		return err
	}
	s.o.Log.InfoContext(ctx, "group data purged", "group_id", g.ID, "chat_id", g.ChatID, "left_at", g.LeftAt)
	return nil
}

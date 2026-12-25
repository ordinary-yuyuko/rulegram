package userbots

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const retryEvery = time.Minute

func (s *Service) SetDisabled(ctx context.Context, botID, by int64, disabled bool) error {
	var notices []groups.Notice
	var changed bool
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if !disabled {
			changed, err = store.UnblockUserBot(ctx, tx, botID)
			return err
		}
		if changed, err = store.BlockUserBot(ctx, tx, botID, by, s.now()); err != nil || !changed {
			return err
		}
		b, err := store.GetUserBot(ctx, tx, botID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if notices, err = s.unbindUsing(ctx, tx, b, ReasonDisabled, b.OwnerTgID); err != nil {
			return err
		}
		notices = append(notices, s.dm(b.OwnerTgID, botmsg.KindUserBotDisabled, map[string]string{"username": b.Username}))
		return nil
	})
	if err != nil {
		return err
	}
	if changed {
		s.changed(ctx)
	}
	sendAll(ctx, notices)
	return nil
}

func (s *Service) SetBanned(ctx context.Context, tgID, by int64, banned bool) error {
	var notices []groups.Notice
	var changed bool
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if changed, err = store.SetRegistrantBanned(ctx, tx, tgID, banned, by, s.now()); err != nil || !changed || !banned {
			return err
		}
		bots, err := store.ListUserBotsByOwner(ctx, tx, tgID)
		if err != nil {
			return err
		}
		for i := range bots {
			ns, err := s.unbindUsing(ctx, tx, &bots[i], ReasonRegistrantBanned, 0)
			if err != nil {
				return err
			}
			notices = append(notices, ns...)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if changed {
		s.changed(ctx)
	}
	sendAll(ctx, notices)
	return nil
}

func (s *Service) SetBotLimit(ctx context.Context, tgID int64, limit *int) error {
	if limit != nil && (*limit < 0 || *limit > 100) {
		return &InputError{Field: "bot_limit", Code: "out_of_range"}
	}
	res := s.o.DB.WithContext(ctx).Model(&store.User{}).Where("telegram_id = ?", tgID).UpdateColumn("bot_limit", limit)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return &ConflictError{Reason: "no_account"}
	}
	return nil
}

func (s *Service) DeleteBot(ctx context.Context, botID, by int64) error {
	b, err := s.ownBot(ctx, botID, by)
	if err != nil {
		return err
	}
	var notices []groups.Notice
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if notices, err = s.unbindUsing(ctx, tx, b, ReasonDeleted, 0); err != nil {
			return err
		}
		res := tx.Where("bot_id = ? AND owner_tg_id = ?", botID, by).Delete(&store.UserBot{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotRegistrant
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.changed(ctx)
	sendAll(ctx, notices)
	return nil
}

func (s *Service) UnbindMine(ctx context.Context, botID, groupID, by int64) error {
	if _, err := s.ownBot(ctx, botID, by); err != nil {
		return err
	}
	var changed bool
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		changed, err = store.ClearUserServiceBot(ctx, tx, groupID, botID, ReasonRegistrant, s.now())
		return err
	})
	if err != nil {
		return err
	}
	if !changed {
		return &ConflictError{Reason: "not_bound"}
	}
	return nil
}

func (s *Service) Retry(ctx context.Context, botID, by int64) error {
	b, err := s.ownBot(ctx, botID, by)
	if err != nil {
		return err
	}
	if b.OccupiedSince == nil {
		return &ConflictError{Reason: "not_occupied"}
	}
	ok, wait, err := s.o.KV.TakeCooldown(ctx, kv.UserBotRetryKey(botID), retryEvery)
	if err != nil {
		return err
	}
	if !ok {
		return &RateLimitError{Reason: "bot_retry_rate_limited", RetryAfter: wait}
	}
	s.changed(ctx)
	return nil
}

package userbots

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/jobs"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const recycleMarkTTL = 48 * time.Hour

func (s *Service) Job() jobs.Job {
	return jobs.Job{Name: "user-bot-recycle", Every: time.Hour, Run: s.runRecycleOnce}
}

func (s *Service) runRecycleOnce(ctx context.Context) error {
	key := kv.BotsRecycleKey(s.now().In(s.o.Location).Format("2006-01-02"))
	ok, err := s.o.KV.SetNX(ctx, key, recycleMarkTTL)
	if err != nil || !ok {
		return err
	}
	if err := s.Recycle(ctx); err != nil {
		if derr := s.o.KV.Del(context.WithoutCancel(ctx), key); derr != nil {
			s.o.Log.WarnContext(ctx, "drop user bot recycle marker failed", "err", derr)
		}
		return err
	}
	return nil
}

func deadWhy(why string) bool {
	switch why {
	case groups.WhyTokenInvalid, groups.WhyOccupied, groups.WhyBotAbsent, groups.WhyMainBotAbsent:
		return true
	}
	return false
}

func (s *Service) Recycle(ctx context.Context) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.RecycleDays == 0 {
		return nil
	}
	now := s.now()
	cutoff := now.Add(-time.Duration(settings.RecycleDays) * 24 * time.Hour)
	var failed []string
	for _, step := range []struct {
		name string
		run  func(context.Context, time.Time, time.Time) error
	}{
		{"dead bindings", s.recycleDeadBindings},
		{"idle bots", s.recycleIdleBots},
		{"accounts", s.recycleAccounts},
		{"left chats", s.recycleLeftChats},
	} {
		if err := step.run(ctx, now, cutoff); err != nil {
			s.o.Log.WarnContext(ctx, "user bot recycle step failed", "step", step.name, "err", err)
			failed = append(failed, step.name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("user bot recycle: %v failed", failed)
	}
	return nil
}

func (s *Service) notRootOwner(column string) (string, []any) {
	if len(s.o.RootIDs) == 0 {
		return "1 = 1", nil
	}
	return column + " NOT IN ?", []any{s.o.RootIDs}
}

func (s *Service) recycleDeadBindings(ctx context.Context, now, cutoff time.Time) error {
	notRoot, args := s.notRootOwner("ub.owner_tg_id")
	var list []store.Group
	err := s.o.DB.WithContext(ctx).
		Where("service_bot_kind = ?", store.ServiceBotKindUser).
		Where("EXISTS (SELECT 1 FROM user_bots ub WHERE ub.bot_id = groups.service_bot_id AND "+notRoot+")", args...).
		Order("id").Find(&list).Error
	if err != nil {
		return err
	}
	var errs []error
	for i := range list {
		if err := s.recycleDeadBinding(ctx, &list[i], now, cutoff); err != nil {
			errs = append(errs, fmt.Errorf("group %d: %w", list[i].ID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) recycleDeadBinding(ctx context.Context, g *store.Group, now, cutoff time.Time) error {
	if g.ServiceBotID == nil {
		return nil
	}
	botID := *g.ServiceBotID
	st, err := s.o.Groups.ServiceState(ctx, g)
	if err != nil {
		return err
	}
	if !deadWhy(st.Why) {
		if g.ServiceBotDownSince == nil {
			return nil
		}
		return s.o.DB.WithContext(ctx).Model(&store.Group{}).Where("id = ? AND service_bot_down_since IS NOT NULL", g.ID).
			UpdateColumn("service_bot_down_since", nil).Error
	}
	if g.ServiceBotDownSince == nil {
		return s.o.DB.WithContext(ctx).Model(&store.Group{}).
			Where("id = ? AND service_bot_kind = ? AND service_bot_id = ? AND service_bot_down_since IS NULL", g.ID, store.ServiceBotKindUser, botID).
			UpdateColumn("service_bot_down_since", now).Error
	}
	if !g.ServiceBotDownSince.Before(cutoff) {
		return nil
	}
	var notices []groups.Notice
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		changed, err := store.ClearDeadUserServiceBot(ctx, tx, g.ID, botID, cutoff, ReasonDeadBinding, now)
		if err != nil || !changed {
			return err
		}
		b, err := store.GetUserBot(ctx, tx, botID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		notices, err = s.unboundNotices(ctx, tx, g, b, ReasonDeadBinding, 0)
		return err
	})
	if err != nil {
		return err
	}
	sendAll(ctx, notices)
	return nil
}

func inUseByBot(column string) string {
	return "EXISTS (SELECT 1 FROM groups g WHERE g.service_bot_kind = '" + store.ServiceBotKindUser + "' AND g.service_bot_id = " + column + ")"
}

func (s *Service) recycleIdleBots(ctx context.Context, _, cutoff time.Time) error {
	notRoot, args := s.notRootOwner("owner_tg_id")
	var gone []store.UserBot
	err := s.o.DB.WithContext(ctx).Clauses(clause.Returning{}).
		Where("idle_since IS NOT NULL AND idle_since < ?", cutoff).
		Where("NOT "+inUseByBot("user_bots.bot_id")).
		Where(notRoot, args...).
		Delete(&gone).Error
	if err != nil {
		return err
	}
	if len(gone) == 0 {
		return nil
	}
	s.changed(ctx)
	for _, b := range gone {
		s.dm(b.OwnerTgID, botmsg.KindUserBotRecycled, map[string]string{"username": b.Username}).Send(ctx)
	}
	return nil
}

func (s *Service) recycleAccounts(ctx context.Context, _, cutoff time.Time) error {
	notRoot, args := s.notRootOwner("users.telegram_id")
	deleted := 0
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var gone []store.User
		err := tx.Clauses(clause.Returning{Columns: []clause.Column{{Name: "telegram_id"}}}).
			Where("last_used_at IS NOT NULL AND last_used_at < ?", cutoff).
			Where(notRoot, args...).
			Where("NOT EXISTS (SELECT 1 FROM group_admins ga JOIN groups g ON g.id = ga.group_id WHERE ga.telegram_id = users.telegram_id AND g.bot_status = ?)", store.BotStatusPresent).
			Where("NOT EXISTS (SELECT 1 FROM user_bots ub WHERE ub.owner_tg_id = users.telegram_id AND " + inUseByBot("ub.bot_id") + ")").
			Delete(&gone).Error
		if err != nil || len(gone) == 0 {
			return err
		}
		ids := make([]int64, len(gone))
		for i, u := range gone {
			ids[i] = u.TelegramID
		}
		res := tx.Where("owner_tg_id IN ?", ids).Where("NOT " + inUseByBot("user_bots.bot_id")).Delete(&store.UserBot{})
		if res.Error != nil {
			return res.Error
		}
		deleted = int(res.RowsAffected)
		return nil
	})
	if err != nil {
		return err
	}
	if deleted > 0 {
		s.changed(ctx)
	}
	return nil
}

func (s *Service) recycleLeftChats(ctx context.Context, _, cutoff time.Time) error {
	notRoot, args := s.notRootOwner("ub.owner_tg_id")
	return s.o.DB.WithContext(ctx).
		Where("status = ? AND left_at IS NOT NULL AND left_at < ?", store.BotStatusLeft, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM user_bots ub WHERE ub.bot_id = user_bot_chats.bot_id AND NOT ("+notRoot+"))", args...).
		Delete(&store.UserBotChat{}).Error
}

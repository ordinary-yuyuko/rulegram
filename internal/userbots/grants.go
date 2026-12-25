package userbots

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
)

var ErrNotRegistrant = fmt.Errorf("user bot: caller is not its registrant: %w", store.ErrNotFound)

var _ groups.AdminsHook = (*Service)(nil)

func (s *Service) ensureGrant(ctx context.Context, tx *gorm.DB, botID int64, g *store.Group) error {
	if g.AdminsSyncedAt == nil {
		return nil
	}
	c, err := store.GetUserBotChat(ctx, tx, botID, g.ChatID)
	if errors.Is(err, store.ErrNotFound) || err == nil && c.Status != store.BotStatusPresent {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := store.GetUserBot(ctx, tx, botID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	admin, err := isGroupAdmin(ctx, tx, g.ID, b.OwnerTgID)
	if err != nil {
		return err
	}
	_, err = store.CreateUserBotGrantIfAbsent(ctx, tx, store.UserBotGrant{BotID: botID, GroupID: g.ID, Allowed: admin, OwnerWasAdmin: admin, ChangedAt: s.now()})
	return err
}

func isGroupAdmin(ctx context.Context, tx *gorm.DB, groupID, tgID int64) (bool, error) {
	var n int64
	err := tx.WithContext(ctx).Model(&store.GroupAdmin{}).Where("group_id = ? AND telegram_id = ?", groupID, tgID).Count(&n).Error
	return n > 0, err
}

func (s *Service) ownBot(ctx context.Context, botID, by int64) (*store.UserBot, error) {
	b, err := store.GetUserBot(ctx, s.o.DB, botID)
	if err != nil {
		return nil, err
	}
	if b.OwnerTgID != by {
		return nil, ErrNotRegistrant
	}
	return b, nil
}

func (s *Service) SetGrant(ctx context.Context, botID, groupID, by int64, allowed bool) error {
	b, err := s.ownBot(ctx, botID, by)
	if err != nil {
		return err
	}
	g, err := store.GetGroup(ctx, s.o.DB, groupID)
	if errors.Is(err, store.ErrNotFound) {
		return &ConflictError{Reason: groups.WhyMainBotAbsent}
	}
	if err != nil {
		return err
	}
	now := s.now()
	var notices []groups.Notice
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if !allowed {
			changed, err := store.ClearUserServiceBot(ctx, tx, groupID, botID, ReasonGrantOff, now)
			if err != nil {
				return err
			}
			if changed {
				if notices, err = s.unboundNotices(ctx, tx, g, b, ReasonGrantOff, 0); err != nil {
					return err
				}
			}
		}
		res := tx.Model(&store.UserBotGrant{}).Where("bot_id = ? AND group_id = ?", botID, groupID).UpdateColumns(map[string]any{
			"allowed": allowed, "changed_by": by, "changed_at": now, "auto_off_reason": nil, "auto_off_at": nil,
		})
		if res.Error != nil || res.RowsAffected > 0 {
			return res.Error
		}
		admin, err := isGroupAdmin(ctx, tx, groupID, b.OwnerTgID)
		if err != nil {
			return err
		}
		return store.SaveUserBotGrant(ctx, tx, store.UserBotGrant{BotID: botID, GroupID: groupID, Allowed: allowed, OwnerWasAdmin: admin, ChangedBy: &by, ChangedAt: now})
	})
	if err != nil {
		return err
	}
	sendAll(ctx, notices)
	return nil
}

func (s *Service) AdminsReplaced(ctx context.Context, tx *gorm.DB, g *store.Group, admins []store.GroupAdmin) ([]groups.Notice, error) {
	inList := make(map[int64]bool, len(admins))
	for _, a := range admins {
		inList[a.TelegramID] = true
	}
	grants, err := store.ListUserBotGrantsByGroup(ctx, tx, g.ID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var notices []groups.Notice
	for _, gr := range grants {
		b, err := store.GetUserBot(ctx, tx, gr.BotID)
		if err != nil {
			return nil, err
		}
		has := inList[b.OwnerTgID]
		switch {
		// Only the true→false edge turns the grant off; a registrant who is not an admin and
		// lends the bot by hand must not see it closed again on the next refresh.
		case gr.OwnerWasAdmin && !has:
			reason := ReasonLostAdmin
			gr.OwnerWasAdmin, gr.Allowed, gr.AutoOffReason, gr.AutoOffAt, gr.ChangedBy, gr.ChangedAt = false, false, &reason, &now, nil, now
			if err := store.SaveUserBotGrant(ctx, tx, gr); err != nil {
				return nil, err
			}
			changed, err := store.ClearUserServiceBot(ctx, tx, g.ID, b.BotID, ReasonLostAdmin, now)
			if err != nil {
				return nil, err
			}
			if changed {
				ns, err := s.unboundNotices(ctx, tx, g, b, ReasonLostAdmin, 0)
				if err != nil {
					return nil, err
				}
				notices = append(notices, ns...)
			}
		case !gr.OwnerWasAdmin && has:
			if err := tx.Model(&store.UserBotGrant{}).Where("bot_id = ? AND group_id = ?", gr.BotID, g.ID).
				UpdateColumn("owner_was_admin", true).Error; err != nil {
				return nil, err
			}
		}
	}
	var present []int64
	if err := tx.WithContext(ctx).Model(&store.UserBotChat{}).Where("chat_id = ? AND status = ?", g.ChatID, store.BotStatusPresent).
		Pluck("bot_id", &present).Error; err != nil {
		return nil, err
	}
	for _, id := range present {
		if err := s.ensureGrant(ctx, tx, id, g); err != nil {
			return nil, err
		}
	}
	return notices, nil
}

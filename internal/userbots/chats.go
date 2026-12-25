package userbots

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	seenEvery  = 10 * time.Minute
	probeEvery = time.Second
)

type Chat struct {
	ID    int64
	Title string
	Type  string
}

func (s *Service) ObserveSelf(ctx context.Context, botID int64, chat Chat, status string, isAdmin bool) error {
	now := s.now()
	c := store.UserBotChat{BotID: botID, ChatID: chat.ID, Status: status, IsAdmin: isAdmin, Title: chat.Title, Type: chat.Type, SeenAt: now}
	if status != store.BotStatusPresent {
		c.Status, c.LeftAt = store.BotStatusLeft, &now
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.UpsertUserBotChat(ctx, tx, c); err != nil {
			return err
		}
		if c.Status != store.BotStatusPresent {
			return nil
		}
		return s.ensureGrantByChat(ctx, tx, botID, chat.ID)
	})
	if errors.Is(err, store.ErrForeignKey) {
		return nil
	}
	if err == nil {
		s.markSeen(botID, chat.ID, now)
	}
	return err
}

func (s *Service) Seen(ctx context.Context, botID int64, chat Chat) error {
	now := s.now()
	s.seenMu.Lock()
	last, ok := s.seen[[2]int64{botID, chat.ID}]
	s.seenMu.Unlock()
	if ok && now.Sub(last) < seenEvery {
		return nil
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.TouchUserBotChat(ctx, tx, store.UserBotChat{BotID: botID, ChatID: chat.ID, Title: chat.Title, Type: chat.Type, SeenAt: now}); err != nil {
			return err
		}
		return s.ensureGrantByChat(ctx, tx, botID, chat.ID)
	})
	if errors.Is(err, store.ErrForeignKey) {
		return nil
	}
	if err == nil {
		s.markSeen(botID, chat.ID, now)
	}
	return err
}

func (s *Service) markSeen(botID, chatID int64, at time.Time) {
	s.seenMu.Lock()
	s.seen[[2]int64{botID, chatID}] = at
	s.seenMu.Unlock()
}

func (s *Service) Probe(ctx context.Context, botID int64, list []store.Group) {
	for i, g := range list {
		if i > 0 {
			if err := s.o.Wait(ctx, probeEvery); err != nil {
				return
			}
		}
		m, err := s.o.TG.GetChatMember(ctx, g.ChatID, botID)
		if err != nil {
			s.o.Log.InfoContext(ctx, "probe user bot membership failed", "bot_id", botID, "chat_id", g.ChatID, "err", err)
			continue
		}
		if !m.Present {
			continue
		}
		if err := s.ObserveSelf(ctx, botID, Chat{ID: g.ChatID, Title: g.Title, Type: g.Type}, store.BotStatusPresent, m.IsAdmin); err != nil {
			s.o.Log.InfoContext(ctx, "record probed user bot membership failed", "bot_id", botID, "chat_id", g.ChatID, "err", err)
		}
	}
}

func (s *Service) probeOwnerGroups(ctx context.Context, botID, owner int64) {
	if s.o.TG == nil {
		return
	}
	var list []store.Group
	err := s.o.DB.WithContext(ctx).Model(&store.Group{}).
		Joins("JOIN group_admins ON group_admins.group_id = groups.id").
		Where("group_admins.telegram_id = ? AND groups.bot_status = ?", owner, store.BotStatusPresent).
		Order("groups.id").Find(&list).Error
	if err != nil {
		s.o.Log.WarnContext(ctx, "list groups to probe failed", "bot_id", botID, "err", err)
		return
	}
	s.Probe(ctx, botID, list)
}

func (s *Service) ensureGrantByChat(ctx context.Context, tx *gorm.DB, botID, chatID int64) error {
	var g store.Group
	err := tx.WithContext(ctx).Where("chat_id = ?", chatID).Take(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.ensureGrant(ctx, tx, botID, &g)
}

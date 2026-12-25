package userbots

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonManual     = "manual"
	ReasonRegistrant = "registrant"

	ReasonBotCheckFailed = "bot_check_failed"
)

type Actor struct {
	TelegramID int64
	IsRoot     bool
}

type Choice struct {
	Kind  string
	BotID *int64
}

func (s *Service) Select(ctx context.Context, groupID int64, actor Actor, choice Choice) error {
	switch choice.Kind {
	case store.ServiceBotKindInstance:
		if choice.BotID != nil {
			return &InputError{Field: "bot_id", Code: "must_be_null"}
		}
	case store.ServiceBotKindUser:
		if choice.BotID == nil || *choice.BotID <= 0 {
			return &InputError{Field: "bot_id", Code: "required"}
		}
		return s.selectUser(ctx, groupID, *choice.BotID)
	default:
		return &InputError{Field: "kind", Code: "unknown_value"}
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.SetServiceBot(ctx, tx, groupID, choice.Kind, 0, s.now()); err != nil {
			return err
		}
		var g store.Group
		if err := tx.Take(&g, groupID).Error; err != nil {
			return err
		}
		mode, err := store.GetAccessMode(ctx, tx)
		if err != nil {
			return err
		}
		if !groups.InstanceBotGranted(g.InstanceBotGrant, mode.Value) {
			return &ConflictError{Reason: groups.WhyInstanceNotGranted}
		}
		return nil
	})
}

func (s *Service) selectUser(ctx context.Context, groupID, botID int64) error {
	g, err := s.o.Groups.Group(ctx, groupID)
	if err != nil {
		return err
	}
	if _, err := store.GetUserBot(ctx, s.o.DB, botID); errors.Is(err, store.ErrNotFound) {
		return &ConflictError{Reason: groups.WhyBotMissing}
	} else if err != nil {
		return err
	}
	m, err := s.o.TG.GetChatMember(ctx, g.ChatID, botID)
	if err != nil {
		s.o.Log.InfoContext(ctx, "check user bot membership failed", "bot_id", botID, "chat_id", g.ChatID, "err", err)
		return &UnavailableError{Reason: ReasonBotCheckFailed}
	}
	status := store.BotStatusLeft
	if m.Present {
		status = store.BotStatusPresent
	}
	if err := s.ObserveSelf(ctx, botID, Chat{ID: g.ChatID, Title: g.Title, Type: g.Type}, status, m.IsAdmin); err != nil {
		return err
	}
	if !m.Present {
		return &ConflictError{Reason: groups.WhyBotAbsent}
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.SetServiceBot(ctx, tx, groupID, store.ServiceBotKindUser, botID, s.now()); err != nil {
			return err
		}
		why, err := userBotWhy(ctx, tx, g, botID)
		if err != nil {
			return err
		}
		if why != "" {
			return &ConflictError{Reason: why}
		}
		return nil
	})
}

func userBotWhy(ctx context.Context, tx *gorm.DB, g *store.Group, botID int64) (string, error) {
	b, err := store.GetUserBot(ctx, tx, botID)
	if errors.Is(err, store.ErrNotFound) {
		return groups.WhyBotMissing, nil
	}
	if err != nil {
		return "", err
	}
	why, err := botWhy(ctx, tx, b)
	if err != nil || why != "" {
		return why, err
	}
	c, err := store.GetUserBotChat(ctx, tx, botID, g.ChatID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if c == nil || c.Status != store.BotStatusPresent {
		return groups.WhyBotAbsent, nil
	}
	return grantWhy(ctx, tx, botID, g.ID)
}

func botWhy(ctx context.Context, db *gorm.DB, b *store.UserBot) (string, error) {
	if blocked, err := store.IsUserBotBlocked(ctx, db, b.BotID); err != nil || blocked {
		return groups.WhyBotDisabled, err
	}
	if banned, err := store.IsRegistrantBanned(ctx, db, b.OwnerTgID); err != nil || banned {
		return groups.WhyRegistrantBanned, err
	}
	if b.TokenState != store.UserBotTokenOK {
		return groups.WhyTokenInvalid, nil
	}
	if b.OccupiedSince != nil {
		return groups.WhyOccupied, nil
	}
	return "", nil
}

func grantWhy(ctx context.Context, db *gorm.DB, botID, groupID int64) (string, error) {
	gr, err := store.GetUserBotGrant(ctx, db, botID, groupID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if gr == nil || !gr.Allowed {
		return groups.WhyNotAllowed, nil
	}
	return "", nil
}

func (s *Service) Unbind(ctx context.Context, groupID int64, reason string, by int64) error {
	var notices []groups.Notice
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		was, changed, err := store.ClearServiceBot(ctx, tx, groupID, reason, s.now())
		if err != nil || !changed || was.Kind != store.ServiceBotKindUser {
			return err
		}
		b, err := store.GetUserBot(ctx, tx, was.BotID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		var g store.Group
		if err := tx.Take(&g, groupID).Error; err != nil {
			return err
		}
		notices, err = s.unboundNotices(ctx, tx, &g, b, reason, 0)
		return err
	})
	if err != nil {
		return err
	}
	sendAll(ctx, notices)
	return nil
}

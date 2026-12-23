package userbots

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/groups"
	"github.com/madousho-ai/rulegram/internal/store"
)

const (
	ReasonManual     = "manual"
	ReasonRegistrant = "registrant"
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
		return &ConflictError{Reason: groups.WhyBotMissing}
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

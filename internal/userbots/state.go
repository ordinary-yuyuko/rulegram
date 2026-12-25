package userbots

import (
	"context"
	"time"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func (s *Service) MarkTokenInvalid(ctx context.Context, botID, tokenRev int64) {
	ctx = context.WithoutCancel(ctx)
	// Conditional on token_rev: a late 401 for a token that has since been replaced must not mark
	// the new one invalid.
	res := s.o.DB.WithContext(ctx).Model(&store.UserBot{}).
		Where("bot_id = ? AND token_rev = ? AND token_state = ?", botID, tokenRev, store.UserBotTokenOK).
		UpdateColumns(map[string]any{"token_state": store.UserBotTokenInvalid, "token_invalid_at": s.now()})
	if res.Error != nil {
		s.o.Log.WarnContext(ctx, "mark user bot token invalid failed", "bot_id", botID, "err", res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}
	s.changed(ctx)
	b, err := store.GetUserBot(ctx, s.o.DB, botID)
	if err != nil {
		s.o.Log.WarnContext(ctx, "load user bot failed", "bot_id", botID, "err", err)
		return
	}
	s.dm(b.OwnerTgID, botmsg.KindUserBotTokenInvalid, map[string]string{"username": b.Username}).Send(ctx)
}

func (s *Service) MarkOccupied(ctx context.Context, botID int64, at time.Time) {
	ctx = context.WithoutCancel(ctx)
	res := s.o.DB.WithContext(ctx).Model(&store.UserBot{}).Where("bot_id = ? AND occupied_since IS NULL", botID).
		UpdateColumn("occupied_since", at.UTC().Truncate(time.Microsecond))
	if res.Error != nil {
		s.o.Log.WarnContext(ctx, "mark user bot occupied failed", "bot_id", botID, "err", res.Error)
		return
	}
	if res.RowsAffected > 0 {
		s.changed(ctx)
	}
}

func (s *Service) ClearOccupied(ctx context.Context, botID int64) {
	ctx = context.WithoutCancel(ctx)
	res := s.o.DB.WithContext(ctx).Model(&store.UserBot{}).Where("bot_id = ? AND occupied_since IS NOT NULL", botID).
		UpdateColumn("occupied_since", nil)
	if res.Error != nil {
		s.o.Log.WarnContext(ctx, "clear user bot occupied failed", "bot_id", botID, "err", res.Error)
		return
	}
	if res.RowsAffected > 0 {
		s.changed(ctx)
	}
}

package userbots

import (
	"context"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Want struct {
	BotID         int64
	Rev           int64
	Token         string
	OccupiedSince *time.Time
	RetryNow      bool
}

func (s *Service) Wanted(ctx context.Context) ([]Want, error) {
	var bots []store.UserBot
	err := s.o.DB.WithContext(ctx).
		Where("token_state = ? AND token_ciphertext IS NOT NULL", store.UserBotTokenOK).
		Where("NOT EXISTS (SELECT 1 FROM user_bot_blocks b WHERE b.bot_id = user_bots.bot_id)").
		Where("NOT EXISTS (SELECT 1 FROM bot_registrants r WHERE r.tg_id = user_bots.owner_tg_id AND r.banned = ?)", true).
		Order("bot_id").Find(&bots).Error
	if err != nil {
		return nil, err
	}
	out := make([]Want, 0, len(bots))
	for _, b := range bots {
		tok, err := s.o.Key.Open(secrets.UserBotOwner(b.BotID), b.TokenCiphertext)
		if err != nil {
			s.o.Log.WarnContext(ctx, "open user bot token failed", "bot_id", b.BotID, "err", err)
			continue
		}
		w := Want{BotID: b.BotID, Rev: b.TokenRev, Token: string(tok), OccupiedSince: b.OccupiedSince}
		if b.OccupiedSince != nil && s.o.KV != nil {
			if ok, err := s.o.KV.Exists(ctx, kv.UserBotRetryKey(b.BotID)); err == nil {
				w.RetryNow = ok
			}
		}
		out = append(out, w)
	}
	return out, nil
}

package actions

import (
	"context"
	"fmt"
	"strconv"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	SettingSendPerMinute = "actions.send_per_minute"
	DefaultSendPerMinute = 5
	MinSendPerMinute     = 1
	MaxSendPerMinute     = 20
)

func SendPerMinute(ctx context.Context, db *gorm.DB) (int, error) {
	s, err := store.GetSetting(ctx, db, SettingSendPerMinute)
	if err != nil {
		return 0, err
	}
	if s == nil {
		return DefaultSendPerMinute, nil
	}
	n, err := strconv.Atoi(s.Value)
	if err != nil {
		return 0, fmt.Errorf("setting %s: %w", SettingSendPerMinute, err)
	}
	return n, nil
}

func (s *Service) allowSend(ctx context.Context, groupID int64) (bool, error) {
	limit, err := SendPerMinute(ctx, s.o.DB)
	if err != nil {
		return false, err
	}
	ok, _, err := s.o.KV.AllowKey(ctx, kv.SendRateKey(groupID), limit, s.o.SendWindow)
	return ok, err
}

// The slot is taken before calling Telegram. Taking it after the send would let several DMs
// racing within the same minute all go out.
func (s *Service) reserveDM(ctx context.Context, groupID, userID int64) (bool, int, error) {
	return s.o.KV.ReserveDM(ctx, groupID, userID, s.o.DMWindow)
}

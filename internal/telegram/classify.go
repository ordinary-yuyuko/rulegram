package telegram

import (
	"errors"
	"strings"
	"time"

	"github.com/go-telegram/bot"
)

type ErrKind int

const (
	KindTransient ErrKind = iota
	KindGone
	KindMigrated
	KindRateLimited
)

func (k ErrKind) String() string {
	switch k {
	case KindGone:
		return "gone"
	case KindMigrated:
		return "migrated"
	case KindRateLimited:
		return "rate_limited"
	default:
		return "transient"
	}
}

// Classify sorts a Telegram error by what it says about the bot's presence in the chat.
// Only "chat not found" is matched by description: other 400s include malformed requests,
// and treating them as gone would mark the bot as absent from a group it is still in.
func Classify(err error) (kind ErrKind, migrateTo int64, retryAfter time.Duration) {
	var mig *bot.MigrateError
	if errors.As(err, &mig) {
		return KindMigrated, int64(mig.MigrateToChatID), 0
	}
	var tmr *bot.TooManyRequestsError
	if errors.As(err, &tmr) {
		return KindRateLimited, 0, time.Duration(tmr.RetryAfter) * time.Second
	}
	if errors.Is(err, bot.ErrorForbidden) {
		return KindGone, 0, 0
	}
	if errors.Is(err, bot.ErrorBadRequest) && strings.Contains(strings.ToLower(err.Error()), "chat not found") {
		return KindGone, 0, 0
	}
	return KindTransient, 0, 0
}

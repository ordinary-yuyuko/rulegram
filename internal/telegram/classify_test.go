package telegram

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-telegram/bot"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		kind      ErrKind
		migrateTo int64
		retry     time.Duration
	}{
		{"basic group upgraded", &bot.MigrateError{Message: "bad request: group chat was upgraded to a supergroup chat", MigrateToChatID: -1001234}, KindMigrated, -1001234, 0},
		{"kicked from basic group", fmt.Errorf("%w, %s", bot.ErrorForbidden, "Forbidden: bot was kicked from the group chat"), KindGone, 0, 0},
		{"banned in supergroup", fmt.Errorf("%w, %s", bot.ErrorForbidden, "Forbidden: bot was kicked from the supergroup chat"), KindGone, 0, 0},
		{"not a member of private supergroup", fmt.Errorf("%w, %s", bot.ErrorForbidden, "Forbidden: bot is not a member of the supergroup chat"), KindGone, 0, 0},
		{"chat not found", fmt.Errorf("%w, %s", bot.ErrorBadRequest, "Bad Request: chat not found"), KindGone, 0, 0},
		{"rate limited", &bot.TooManyRequestsError{Message: "too many requests, Too Many Requests: retry after 30", RetryAfter: 30}, KindRateLimited, 0, 30 * time.Second},
		{"other bad request", fmt.Errorf("%w, %s", bot.ErrorBadRequest, "Bad Request: user not found"), KindTransient, 0, 0},
		{"server error", errors.New("error response from telegram for method getChatAdministrators, 502 Bad Gateway"), KindTransient, 0, 0},
		{"network error", fmt.Errorf("error do request for method getChat, %w", context.DeadlineExceeded), KindTransient, 0, 0},
		{"unknown error", errors.New("something else"), KindTransient, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, to, retry := Classify(tt.err)
			if kind != tt.kind || to != tt.migrateTo || retry != tt.retry {
				t.Errorf("Classify = (%v, %d, %v), want (%v, %d, %v)", kind, to, retry, tt.kind, tt.migrateTo, tt.retry)
			}
		})
	}
}

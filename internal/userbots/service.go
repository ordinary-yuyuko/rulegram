package userbots

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type MainBot interface {
	SendGroupMessage(ctx context.Context, chatID int64, text string) error
	GetChatMember(ctx context.Context, chatID, userID int64) (telegram.MemberState, error)
}

type LoginEligibility interface {
	Eligible(ctx context.Context, telegramID int64, atLogin bool) (authz.Eligibility, error)
}

type Options struct {
	DB     *gorm.DB
	Groups *groups.Service
	Clock  func() time.Time

	KV            *kv.Store
	TG            MainBot
	Main          *telegram.Client
	MainBotID     int64
	Endpoint      string
	HTTPClient    *http.Client
	Key           secrets.Key
	BotFatherID   int64
	RootIDs       []int64
	Location      *time.Location
	DefaultLocale string
	Log           *slog.Logger
	Eligibility   LoginEligibility
	Wait          func(ctx context.Context, d time.Duration) error
	Background    func(func())
}

type Service struct {
	o Options

	seenMu sync.Mutex
	seen   map[[2]int64]time.Time

	clients clientCache
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Location == nil {
		o.Location = time.UTC
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Wait == nil {
		o.Wait = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	if o.Background == nil {
		o.Background = func(f func()) { go f() }
	}
	return &Service{o: o, seen: map[[2]int64]time.Time{}, clients: clientCache{items: map[int64]*cachedClient{}}}
}

func (s *Service) now() time.Time { return s.o.Clock().UTC().Truncate(time.Microsecond) }

func (s *Service) isRoot(tgID int64) bool { return slices.Contains(s.o.RootIDs, tgID) }

func (s *Service) changed(ctx context.Context) {
	if s.o.KV == nil {
		return
	}
	if err := s.o.KV.Publish(context.WithoutCancel(ctx), kv.BotsChangedChannel); err != nil {
		s.o.Log.WarnContext(ctx, "publish bots changed failed", "err", err)
	}
}

type ConflictError struct {
	Reason string
}

func (e *ConflictError) Error() string { return "service bot: " + e.Reason }

type UnavailableError struct {
	Reason string
}

func (e *UnavailableError) Error() string { return "service bot: " + e.Reason }

type InputError struct {
	Field string
	Code  string
}

func (e *InputError) Error() string { return "service bot: invalid " + e.Field }

type RateLimitError struct {
	Reason     string
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return "user bot: " + e.Reason }

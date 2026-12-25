package groups

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

const (
	DefaultSyncTimeout    = 10 * time.Second
	DefaultBackoff        = 5 * time.Second
	DefaultProbeCooldown  = 60 * time.Second
	DefaultManualCooldown = time.Minute
)

type Telegram interface {
	GetChatAdministrators(ctx context.Context, chatID int64) ([]telegram.ChatMember, error)
	GetMyMembership(ctx context.Context, chatID, botID int64) (bool, error)
	GetChat(ctx context.Context, chatID int64) (telegram.ChatInfo, error)
	LeaveChat(ctx context.Context, chatID int64) error
	SendGroupMessage(ctx context.Context, chatID int64, text string) error
}

type Options struct {
	DB            *gorm.DB
	KV            *kv.Store
	TG            Telegram
	Clock         func() time.Time
	BotID         int64
	Log           *slog.Logger
	LeaveNotice   bool
	AdminRefresh  time.Duration
	DefaultLocale string
	// Lifetime is the process lifetime. Group syncs derive from it rather than from the request
	// that triggered them, because other callers may be waiting on the same sync.
	Lifetime context.Context

	SyncTimeout    time.Duration
	Backoff        time.Duration
	ProbeCooldown  time.Duration
	ManualCooldown time.Duration
}

type Service struct {
	o          Options
	flights    flights
	adminsHook AdminsHook
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Lifetime == nil {
		o.Lifetime = context.Background()
	}
	if o.SyncTimeout == 0 {
		o.SyncTimeout = DefaultSyncTimeout
	}
	if o.Backoff == 0 {
		o.Backoff = DefaultBackoff
	}
	if o.ProbeCooldown == 0 {
		o.ProbeCooldown = DefaultProbeCooldown
	}
	if o.ManualCooldown == 0 {
		o.ManualCooldown = DefaultManualCooldown
	}
	return &Service{o: o, flights: flights{m: map[flightKey]*inflight{}}}
}

// PostgreSQL keeps microseconds; truncating keeps times read back equal to the ones written.
func (s *Service) now() time.Time { return s.o.Clock().UTC().Truncate(time.Microsecond) }

func (s *Service) AdminRefresh() time.Duration { return s.o.AdminRefresh }

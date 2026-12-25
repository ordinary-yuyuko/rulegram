package auth

import (
	"context"
	"crypto/rand"
	"math/big"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Clock interface {
	Now() time.Time
}

type Random interface {
	Bytes(n int) []byte
	Intn(n int) int
}

type Notifier interface {
	EditLoginMessage(ctx context.Context, chatID, messageID int64, lang string, kind botmsg.MessageKind) error
}

type EligibilityResult int

const (
	EligibleNo EligibilityResult = iota
	EligibleYes
	EligibleUnknown
	EligibleBotsOnly
)

type Eligibility interface {
	Eligible(ctx context.Context, telegramID int64, atLogin bool) (EligibilityResult, error)
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

type CryptoRandom struct{}

func (CryptoRandom) Bytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func (CryptoRandom) Intn(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(v.Int64())
}

type Service struct {
	db          *gorm.DB
	redis       *redis.Client
	kv          *kv.Store
	clock       Clock
	random      Random
	notifier    Notifier
	eligibility Eligibility
	rootIDs     map[int64]struct{}
	publicURL   string
	botUsername string
}

type Options struct {
	DB          *gorm.DB
	Redis       *redis.Client
	Clock       Clock
	Random      Random
	Notifier    Notifier
	Eligibility Eligibility
	RootIDs     []int64
	PublicURL   string
	BotUsername string
}

func NewService(o Options) *Service {
	if o.Clock == nil {
		o.Clock = SystemClock{}
	}
	if o.Random == nil {
		o.Random = CryptoRandom{}
	}
	roots := make(map[int64]struct{}, len(o.RootIDs))
	for _, id := range o.RootIDs {
		roots[id] = struct{}{}
	}
	return &Service{
		db:          o.DB,
		redis:       o.Redis,
		kv:          kv.NewStore(o.Redis),
		clock:       o.Clock,
		random:      o.Random,
		notifier:    o.Notifier,
		eligibility: o.Eligibility,
		rootIDs:     roots,
		publicURL:   o.PublicURL,
		botUsername: o.BotUsername,
	}
}

type Current struct {
	User      store.User
	SessionID string
}

type currentKey struct{}

func WithCurrent(ctx context.Context, c Current) context.Context {
	return context.WithValue(ctx, currentKey{}, c)
}

func CurrentFrom(ctx context.Context) (Current, bool) {
	c, ok := ctx.Value(currentKey{}).(Current)
	return c, ok
}

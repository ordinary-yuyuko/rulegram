package retention

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/kv"
)

type Options struct {
	DB        *gorm.DB
	KV        *kv.Store
	Log       *slog.Logger
	Clock     func() time.Time
	AfterLeft time.Duration
	GC        func(ctx context.Context, groupID int64) error
	DayBefore func(now time.Time, days int) time.Time
	GroupKV   *groupkv.Service
}

const Unlimited = -1

type Limits struct{ Records, Days int }

type Own struct{ Records, Days *int }

type Service struct {
	o Options
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o}
}

const ReasonInvalidInput = "invalid_input"

type FieldError struct {
	Field string
	Code  string
}

type OpError struct {
	Reason string
	Fields []FieldError
}

func (e *OpError) Error() string {
	var b strings.Builder
	b.WriteString(e.Reason)
	for _, f := range e.Fields {
		b.WriteString(" [")
		b.WriteString(f.Field)
		b.WriteString(" ")
		b.WriteString(f.Code)
		b.WriteString("]")
	}
	return b.String()
}

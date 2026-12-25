package groupkv

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

const Unlimited = -1

const (
	keyItemLimit = "group_kv.item_limit"
	keyRate      = "group_kv.rate"
	keyBurst     = "group_kv.burst"

	maxItemLimit = 10_000_000
	maxRate      = 1000
	maxBurst     = 10_000

	CodeOutOfRange        = "out_of_range"
	CodeRateBurstMismatch = "rate_burst_mismatch"
)

var defaultLimits = Limits{ItemLimit: 2000, Rate: 10, Burst: 30}

type Limits struct {
	ItemLimit int
	Rate      int
	Burst     int
}

type GroupSettings struct {
	ItemLimit *int
	Rate      *int
	Burst     *int
	Disabled  bool
}

type Effective struct {
	Limits

	Disabled     bool
	OwnItemLimit bool
	OwnRate      bool
}

type FieldError struct {
	Field string
	Code  string
}

type SettingsError struct {
	Fields []FieldError
}

func (e *SettingsError) Error() string { return "group kv: invalid settings" }

func inRange(v, hi int) bool { return v == Unlimited || (v >= 1 && v <= hi) }

func checkLimits(itemLimit, rate, burst *int) error {
	var fs []FieldError
	if itemLimit != nil && !inRange(*itemLimit, maxItemLimit) {
		fs = append(fs, FieldError{"item_limit", CodeOutOfRange})
	}
	switch {
	case (rate == nil) != (burst == nil):
		fs = append(fs, FieldError{"rate", CodeRateBurstMismatch})
	case rate == nil:
	case (*rate == Unlimited) != (*burst == Unlimited):
		fs = append(fs, FieldError{"rate", CodeRateBurstMismatch})
	default:
		if !inRange(*rate, maxRate) {
			fs = append(fs, FieldError{"rate", CodeOutOfRange})
		}
		if !inRange(*burst, maxBurst) {
			fs = append(fs, FieldError{"burst", CodeOutOfRange})
		}
	}
	if len(fs) > 0 {
		return &SettingsError{Fields: fs}
	}
	return nil
}

func settingInt(m map[string]string, key string, def int) int {
	if n, err := strconv.Atoi(m[key]); err == nil {
		return n
	}
	return def
}

func (s *Service) Defaults(ctx context.Context) (Limits, error) {
	return defaultsIn(ctx, s.o.DB)
}

func defaultsIn(ctx context.Context, db *gorm.DB) (Limits, error) {
	m, err := store.GetSettings(ctx, db, keyItemLimit, keyRate, keyBurst)
	if err != nil {
		return Limits{}, err
	}
	return Limits{
		ItemLimit: settingInt(m, keyItemLimit, defaultLimits.ItemLimit),
		Rate:      settingInt(m, keyRate, defaultLimits.Rate),
		Burst:     settingInt(m, keyBurst, defaultLimits.Burst),
	}, nil
}

func (s *Service) SetDefaults(ctx context.Context, l Limits, by int64) error {
	if err := checkLimits(&l.ItemLimit, &l.Rate, &l.Burst); err != nil {
		return err
	}
	at := s.o.Clock()
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, kv := range []struct {
			key string
			v   int
		}{{keyItemLimit, l.ItemLimit}, {keyRate, l.Rate}, {keyBurst, l.Burst}} {
			if err := store.PutSetting(ctx, tx, kv.key, strconv.Itoa(kv.v), by, at); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) SetGroup(ctx context.Context, groupID int64, g GroupSettings) error {
	if err := checkLimits(g.ItemLimit, g.Rate, g.Burst); err != nil {
		return err
	}
	return store.SetGroupKVSettings(ctx, s.o.DB, groupID, g.ItemLimit, g.Rate, g.Burst, g.Disabled)
}

func (s *Service) Effective(ctx context.Context, groupID int64) (Effective, error) {
	return effectiveIn(ctx, s.o.DB, groupID)
}

const cacheFor = 500 * time.Millisecond

type cachedEffective struct {
	e  Effective
	at time.Time
}

func (s *Service) Cached(ctx context.Context, groupID int64) (Effective, error) {
	now := s.o.Clock()
	s.mu.Lock()
	c, ok := s.cache[groupID]
	s.mu.Unlock()
	if ok && now.Sub(c.at) < cacheFor && !now.Before(c.at) {
		return c.e, nil
	}
	e, err := s.Effective(ctx, groupID)
	if err != nil {
		return Effective{}, err
	}
	s.mu.Lock()
	s.cache[groupID] = cachedEffective{e: e, at: now}
	s.mu.Unlock()
	return e, nil
}

func effectiveIn(ctx context.Context, db *gorm.DB, groupID int64) (Effective, error) {
	g, err := store.GetGroup(ctx, db, groupID)
	if err != nil {
		return Effective{}, err
	}
	def, err := defaultsIn(ctx, db)
	if err != nil {
		return Effective{}, err
	}
	e := Effective{Limits: def, Disabled: g.KVDisabled}
	if g.KVItemLimit != nil {
		e.ItemLimit, e.OwnItemLimit = *g.KVItemLimit, true
	}
	if g.KVRate != nil && g.KVBurst != nil {
		e.Rate, e.Burst, e.OwnRate = *g.KVRate, *g.KVBurst, true
	}
	return e, nil
}

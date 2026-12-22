package recordexports

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	keyWindowStart     = "record_exports.window_start"
	keyWindowEnd       = "record_exports.window_end"
	keyConcurrency     = "record_exports.concurrency"
	keyBatchGapMinutes = "record_exports.batch_gap_minutes"
	keyLimitCount      = "record_exports.limit_count"
	keyLimitPeriod     = "record_exports.limit_period"
	keyTTLDays         = "record_exports.ttl_days"
	keyMaxBytes        = "record_exports.max_bytes"

	PeriodDay  = "day"
	PeriodWeek = "week"

	Unlimited = -1

	codeOutOfRange    = "out_of_range"
	codeInvalidFormat = "invalid_format"
)

type Settings struct {
	WindowStart     string
	WindowEnd       string
	Concurrency     int
	BatchGapMinutes int
	LimitCount      int
	LimitPeriod     string
	TTLDays         int
	MaxBytes        int64
}

var defaultSettings = Settings{WindowStart: "03:00", WindowEnd: "06:00", Concurrency: 1, BatchGapMinutes: 5,
	LimitCount: 1, LimitPeriod: PeriodDay, TTLDays: 7, MaxBytes: 2147483648}

func validClock(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	_, err := time.Parse("15:04", s)
	return err == nil
}

func checkSettings(s Settings) []FieldError {
	var fs []FieldError
	add := func(bad bool, field, code string) {
		if bad {
			fs = append(fs, FieldError{Field: field, Code: code})
		}
	}
	add(!validClock(s.WindowStart), "window_start", codeInvalidFormat)
	add(!validClock(s.WindowEnd), "window_end", codeInvalidFormat)
	add(s.Concurrency < 1 || s.Concurrency > 8, "concurrency", codeOutOfRange)
	add(s.BatchGapMinutes < 0 || s.BatchGapMinutes > 120, "batch_gap_minutes", codeOutOfRange)
	add(s.LimitCount < Unlimited || s.LimitCount > 100, "limit_count", codeOutOfRange)
	add(s.LimitPeriod != PeriodDay && s.LimitPeriod != PeriodWeek, "limit_period", codeOutOfRange)
	add(s.TTLDays < 1 || s.TTLDays > 30, "ttl_days", codeOutOfRange)
	add(s.MaxBytes < 104857600 || s.MaxBytes > 10737418240, "max_bytes", codeOutOfRange)
	return fs
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return settingsIn(ctx, s.o.DB)
}

func settingsIn(ctx context.Context, db *gorm.DB) (Settings, error) {
	m, err := store.GetSettings(ctx, db, keyWindowStart, keyWindowEnd, keyConcurrency, keyBatchGapMinutes,
		keyLimitCount, keyLimitPeriod, keyTTLDays, keyMaxBytes)
	if err != nil {
		return Settings{}, err
	}
	d := defaultSettings
	str := func(key, def string) string {
		if v, ok := m[key]; ok {
			return v
		}
		return def
	}
	num := func(key string, def int64) int64 {
		v, ok := m[key]
		if !ok {
			return def
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return def
		}
		return n
	}
	return Settings{
		WindowStart:     str(keyWindowStart, d.WindowStart),
		WindowEnd:       str(keyWindowEnd, d.WindowEnd),
		Concurrency:     int(num(keyConcurrency, int64(d.Concurrency))),
		BatchGapMinutes: int(num(keyBatchGapMinutes, int64(d.BatchGapMinutes))),
		LimitCount:      int(num(keyLimitCount, int64(d.LimitCount))),
		LimitPeriod:     str(keyLimitPeriod, d.LimitPeriod),
		TTLDays:         int(num(keyTTLDays, int64(d.TTLDays))),
		MaxBytes:        num(keyMaxBytes, d.MaxBytes),
	}, nil
}

func (s *Service) SetSettings(ctx context.Context, in Settings, by int64) error {
	if fs := checkSettings(in); len(fs) > 0 {
		return &OpError{Reason: ReasonInvalidInput, Fields: fs}
	}
	at := s.o.Clock()
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, kv := range []struct{ key, v string }{
			{keyWindowStart, in.WindowStart},
			{keyWindowEnd, in.WindowEnd},
			{keyConcurrency, strconv.Itoa(in.Concurrency)},
			{keyBatchGapMinutes, strconv.Itoa(in.BatchGapMinutes)},
			{keyLimitCount, strconv.Itoa(in.LimitCount)},
			{keyLimitPeriod, in.LimitPeriod},
			{keyTTLDays, strconv.Itoa(in.TTLDays)},
			{keyMaxBytes, strconv.FormatInt(in.MaxBytes, 10)},
		} {
			if err := store.PutSetting(ctx, tx, kv.key, kv.v, by, at); err != nil {
				return err
			}
		}
		return nil
	})
}

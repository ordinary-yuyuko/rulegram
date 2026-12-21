package retention

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	keyRecords   = "retention.records"
	keyDays      = "retention.days"
	keyUsageDays = "retention.usage_days"

	defaultRecords   = 10000
	defaultDays      = 90
	defaultUsageDays = 92

	maxRecords   = 10_000_000
	maxDays      = 3650
	minUsageDays = 35

	codeOutOfRange = "out_of_range"
)

func inRange(v, lo, hi int, unlimitedOK bool) bool {
	return (unlimitedOK && v == Unlimited) || (v >= lo && v <= hi)
}

func invalid(fields []FieldError) error {
	if len(fields) == 0 {
		return nil
	}
	return &OpError{Reason: ReasonInvalidInput, Fields: fields}
}

func checkLimits(l Limits) []FieldError {
	var fs []FieldError
	if !inRange(l.Records, 1, maxRecords, true) {
		fs = append(fs, FieldError{Field: "records", Code: codeOutOfRange})
	}
	if !inRange(l.Days, 1, maxDays, true) {
		fs = append(fs, FieldError{Field: "days", Code: codeOutOfRange})
	}
	return fs
}

func settingInt(m map[string]string, key string, def int) int {
	v, ok := m[key]
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func (s *Service) Defaults(ctx context.Context) (Limits, error) {
	return defaultsIn(ctx, s.o.DB)
}

func defaultsIn(ctx context.Context, db *gorm.DB) (Limits, error) {
	m, err := store.GetSettings(ctx, db, keyRecords, keyDays)
	if err != nil {
		return Limits{}, err
	}
	return Limits{Records: settingInt(m, keyRecords, defaultRecords), Days: settingInt(m, keyDays, defaultDays)}, nil
}

func (s *Service) UsageDays(ctx context.Context) (int, error) {
	m, err := store.GetSettings(ctx, s.o.DB, keyUsageDays)
	if err != nil {
		return 0, err
	}
	return settingInt(m, keyUsageDays, defaultUsageDays), nil
}

func (s *Service) SetInstance(ctx context.Context, def Limits, usageDays int, by int64) error {
	fs := checkLimits(def)
	if !inRange(usageDays, minUsageDays, maxDays, true) {
		fs = append(fs, FieldError{Field: "usage_days", Code: codeOutOfRange})
	}
	if err := invalid(fs); err != nil {
		return err
	}
	at := s.o.Clock()
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, kv := range []struct {
			key string
			v   int
		}{{keyRecords, def.Records}, {keyDays, def.Days}, {keyUsageDays, usageDays}} {
			if err := store.PutSetting(ctx, tx, kv.key, strconv.Itoa(kv.v), by, at); err != nil {
				return err
			}
		}
		return nil
	})
}

func exceptionOf(g *store.Group) *Limits {
	if g.RetentionCapRecords == nil || g.RetentionCapDays == nil {
		return nil
	}
	return &Limits{Records: *g.RetentionCapRecords, Days: *g.RetentionCapDays}
}

func ownOf(g *store.Group) Own {
	return Own{Records: g.RetentionRecords, Days: g.RetentionDays}
}

func (s *Service) Group(ctx context.Context, groupID int64) (Effective, error) {
	g, err := store.GetGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return Effective{}, err
	}
	def, err := s.Defaults(ctx)
	if err != nil {
		return Effective{}, err
	}
	return EffectiveOf(def, exceptionOf(g), ownOf(g)), nil
}

func (s *Service) SetOwn(ctx context.Context, groupID int64, own Own) error {
	var fs []FieldError
	if own.Records != nil && !inRange(*own.Records, 1, maxRecords, false) {
		fs = append(fs, FieldError{Field: "records", Code: codeOutOfRange})
	}
	if own.Days != nil && !inRange(*own.Days, 1, maxDays, false) {
		fs = append(fs, FieldError{Field: "days", Code: codeOutOfRange})
	}
	if err := invalid(fs); err != nil {
		return err
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		g, err := store.LockGroupByID(ctx, tx, groupID)
		if err != nil {
			return err
		}
		def, err := defaultsIn(ctx, tx)
		if err != nil {
			return err
		}
		e := EffectiveOf(def, exceptionOf(g), Own{})
		if own.Records != nil && wider(*own.Records, e.Cap.Records) {
			fs = append(fs, FieldError{Field: "records", Code: codeOutOfRange})
		}
		if own.Days != nil && wider(*own.Days, e.Cap.Days) {
			fs = append(fs, FieldError{Field: "days", Code: codeOutOfRange})
		}
		if err := invalid(fs); err != nil {
			return err
		}
		g.RetentionRecords, g.RetentionDays = own.Records, own.Days
		return store.UpdateGroup(ctx, tx, g, "retention_records", "retention_days")
	})
}

func (s *Service) setCap(ctx context.Context, groupID int64, records, days *int) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		g, err := store.LockGroupByID(ctx, tx, groupID)
		if err != nil {
			return err
		}
		g.RetentionCapRecords, g.RetentionCapDays = records, days
		return store.UpdateGroup(ctx, tx, g, "retention_cap_records", "retention_cap_days")
	})
}

func (s *Service) SetException(ctx context.Context, groupID int64, l Limits) error {
	if err := invalid(checkLimits(l)); err != nil {
		return err
	}
	return s.setCap(ctx, groupID, &l.Records, &l.Days)
}

func (s *Service) ClearException(ctx context.Context, groupID int64) error {
	return s.setCap(ctx, groupID, nil, nil)
}

func (s *Service) UsageRetention(ctx context.Context) (int, string, error) {
	days, err := s.UsageDays(ctx)
	if err != nil || days == Unlimited {
		return days, "", err
	}
	return days, s.o.DayBefore(s.o.Clock(), days).Format(time.DateOnly), nil
}

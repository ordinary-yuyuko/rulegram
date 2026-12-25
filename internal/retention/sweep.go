package retention

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/jobs"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	sweepEvery   = 10 * time.Minute
	sweepLockTTL = 9 * time.Minute

	trimBatch      = 500
	trimMaxBatches = 20

	usageBatch      = 1000
	usageMaxBatches = 50
	usageExtraDays  = 2
)

func (s *Service) Job() jobs.Job {
	return jobs.Job{Name: "retention-sweep", Every: sweepEvery, Run: func(ctx context.Context) error {
		ok, err := s.o.KV.SetNX(ctx, kv.RetentionSweepKey(), sweepLockTTL)
		if err != nil || !ok {
			return err
		}
		// The lock is never released: there is no way here to delete it only if it is still ours, so
		// deleting could drop a lock another process just took, while sweeping twice only deletes again.
		return s.Sweep(ctx)
	}}
}

func (s *Service) Sweep(ctx context.Context) error {
	var errs []error
	for _, step := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"records", s.sweepRecords},
		{"usage", s.sweepUsage},
		{"left groups", s.sweepLeft},
		{"group kv", s.sweepGroupKV},
	} {
		if err := step.run(ctx); err != nil {
			s.o.Log.WarnContext(ctx, "retention sweep failed", "step", step.name, "err", err)
			errs = append(errs, fmt.Errorf("%s: %w", step.name, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) sweepRecords(ctx context.Context) error {
	def, err := s.Defaults(ctx)
	if err != nil {
		return err
	}
	var groups []store.Group
	err = s.o.DB.WithContext(ctx).Model(&store.Group{}).
		Select("id, retention_cap_records, retention_cap_days, retention_records, retention_days").
		Order("id").Find(&groups).Error
	if err != nil {
		return err
	}
	failed := 0
	for i := range groups {
		g := &groups[i]
		e := EffectiveOf(def, exceptionOf(g), ownOf(g))
		if e.Records == Unlimited && e.Days == Unlimited {
			continue
		}
		if err := s.trimGroup(ctx, g.ID, e.Limits); err != nil {
			s.o.Log.WarnContext(ctx, "retention sweep group failed", "group_id", g.ID, "err", err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d groups failed", failed)
	}
	return nil
}

func (s *Service) trimGroup(ctx context.Context, groupID int64, l Limits) error {
	var errs []error
	for _, t := range []store.Trimmable{store.TrimRecords, store.TrimActionLogs} {
		n, err := s.trimTable(ctx, t, groupID, l)
		if err != nil {
			errs = append(errs, err)
		}
		if t == store.TrimRecords && n > 0 && s.o.GC != nil {
			if err := s.o.GC(ctx, groupID); err != nil {
				errs = append(errs, fmt.Errorf("gc: %w", err))
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Service) trimTable(ctx context.Context, t store.Trimmable, groupID int64, l Limits) (int, error) {
	var below int64
	var before time.Time
	if l.Records != Unlimited {
		id, ok, err := store.NthNewestID(ctx, s.o.DB, t, groupID, l.Records)
		if err != nil {
			return 0, err
		}
		if ok {
			below = id
		}
	}
	if l.Days != Unlimited {
		before = s.o.Clock().Add(-time.Duration(l.Days) * 24 * time.Hour)
	}
	if below == 0 && before.IsZero() {
		return 0, nil
	}
	total := 0
	for range trimMaxBatches {
		var n int
		var more bool
		err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			n, more, err = store.DeleteOldest(ctx, tx, t, groupID, below, before, trimBatch)
			return err
		})
		if err != nil {
			return total, err
		}
		total += n
		if !more {
			break
		}
	}
	return total, nil
}

func (s *Service) sweepUsage(ctx context.Context) error {
	days, err := s.UsageDays(ctx)
	if err != nil || days == Unlimited {
		return err
	}
	// The usage page and quotas count whole days in quota.timezone, so the oldest kept day can start a
	// little earlier than N times 24 hours ago; keeping less would cut a piece off that day.
	before := s.o.DayBefore(s.o.Clock(), days+usageExtraDays)
	for range usageMaxBatches {
		var n int
		err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			n, err = store.DeleteUsageBefore(ctx, tx, before, usageBatch)
			return err
		})
		if err != nil {
			return err
		}
		if n < usageBatch {
			break
		}
	}
	return nil
}

func (s *Service) sweepGroupKV(ctx context.Context) error {
	if s.o.GroupKV == nil {
		return nil
	}
	return s.o.GroupKV.SweepExpired(ctx)
}

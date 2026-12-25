package grants

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	MinLookups       = 1
	MaxLookups       = 50
	MinWindowSeconds = 1
	MaxWindowSeconds = 60

	defaultLookups       = 12
	defaultWindowSeconds = 10

	keyBudgetLookups = "budget.lookups"
	keyBudgetWindow  = "budget.window_seconds"
)

type Budget struct{ Lookups, Window int }

func (b Budget) Duration() time.Duration { return time.Duration(b.Window) * time.Second }

type BudgetOverride struct{ Lookups, Window *int }

type FieldError struct{ Field, Code string }

type InputError struct{ Fields []FieldError }

func (e *InputError) Error() string { return "invalid lookup budget" }

func checkBudget(lookups, window *int) error {
	var fs []FieldError
	if lookups != nil && (*lookups < MinLookups || *lookups > MaxLookups) {
		fs = append(fs, FieldError{"lookups", "out_of_range"})
	}
	if window != nil && (*window < MinWindowSeconds || *window > MaxWindowSeconds) {
		fs = append(fs, FieldError{"window_seconds", "out_of_range"})
	}
	if fs != nil {
		return &InputError{Fields: fs}
	}
	return nil
}

func (s *Service) BudgetDefaults(ctx context.Context) (Budget, error) {
	rows, err := store.GetSettings(ctx, s.db, keyBudgetLookups, keyBudgetWindow)
	if err != nil {
		return Budget{}, err
	}
	num := func(k string, def int) int {
		if n, err := strconv.Atoi(rows[k]); err == nil {
			return n
		}
		return def
	}
	return Budget{Lookups: num(keyBudgetLookups, defaultLookups), Window: num(keyBudgetWindow, defaultWindowSeconds)}, nil
}

func (s *Service) SetBudgetDefaults(ctx context.Context, b Budget, by int64) error {
	if err := checkBudget(&b.Lookups, &b.Window); err != nil {
		return err
	}
	now := time.Now().UTC()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.PutSetting(ctx, tx, keyBudgetLookups, strconv.Itoa(b.Lookups), by, now); err != nil {
			return err
		}
		return store.PutSetting(ctx, tx, keyBudgetWindow, strconv.Itoa(b.Window), by, now)
	})
}

func EffectiveBudget(d Budget, g *store.Group) Budget {
	if g.LookupBudgetCount != nil {
		d.Lookups = *g.LookupBudgetCount
	}
	if g.LookupBudgetWindow != nil {
		d.Window = *g.LookupBudgetWindow
	}
	return d
}

func (s *Service) BudgetFor(ctx context.Context, g *store.Group) (Budget, error) {
	d, err := s.BudgetDefaults(ctx)
	if err != nil {
		return Budget{}, err
	}
	return EffectiveBudget(d, g), nil
}

func (s *Service) SetGroupBudget(ctx context.Context, groupID int64, o BudgetOverride) error {
	if err := checkBudget(o.Lookups, o.Window); err != nil {
		return err
	}
	res := s.db.WithContext(ctx).Model(&store.Group{}).Where("id = ?", groupID).Updates(map[string]any{
		"lookup_budget_count":          o.Lookups,
		"lookup_budget_window_seconds": o.Window,
		"updated_at":                   time.Now().UTC(),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return store.ErrNotFound
	}
	return nil
}

type GroupBudgetView struct {
	Override  BudgetOverride
	Defaults  Budget
	Effective Budget
	Custom    bool
}

func (s *Service) GroupBudget(ctx context.Context, groupID int64) (GroupBudgetView, error) {
	g, err := store.GetGroup(ctx, s.db, groupID)
	if err != nil {
		return GroupBudgetView{}, err
	}
	d, err := s.BudgetDefaults(ctx)
	if err != nil {
		return GroupBudgetView{}, err
	}
	return GroupBudgetView{
		Override:  BudgetOverride{Lookups: g.LookupBudgetCount, Window: g.LookupBudgetWindow},
		Defaults:  d,
		Effective: EffectiveBudget(d, g),
		Custom:    g.LookupBudgetCount != nil || g.LookupBudgetWindow != nil,
	}, nil
}

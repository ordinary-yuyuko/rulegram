package blueprint

import (
	"context"
	"fmt"
	"strconv"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	minGroupLimit = 1
	maxGroupLimit = 1000
)

const (
	SettingDryRunPerMinute = "dryrun.per_minute"
	DefaultDryRunPerMinute = 10
	MinDryRunPerMinute     = 1
	MaxDryRunPerMinute     = 60
)

type LimitView struct {
	Count  int
	Limit  int
	Custom bool
}

type GroupLimits struct {
	Blueprints   LimitView
	LLMUpstreams LimitView
}

func (s *Service) DefaultGroupLimit(ctx context.Context) (int, error) {
	return store.GetBlueprintGroupLimit(ctx, s.o.DB.WithContext(ctx))
}

func (s *Service) SetDefaultGroupLimit(ctx context.Context, n int, by int64) error {
	if n < minGroupLimit || n > maxGroupLimit {
		return invalid("group_limit", "out_of_range")
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.SetBlueprintGroupLimit(ctx, tx, n, by, s.now())
	})
}

func (s *Service) SendPerMinute(ctx context.Context) (int, error) {
	return actions.SendPerMinute(ctx, s.o.DB.WithContext(ctx))
}

func (s *Service) SetSendPerMinute(ctx context.Context, n int, by int64) error {
	return s.SetRootSettings(ctx, nil, &n, nil, by)
}

func (s *Service) DryRunPerMinute(ctx context.Context) (int, error) {
	st, err := store.GetSetting(ctx, s.o.DB.WithContext(ctx), SettingDryRunPerMinute)
	if err != nil {
		return 0, err
	}
	if st == nil {
		return DefaultDryRunPerMinute, nil
	}
	n, err := strconv.Atoi(st.Value)
	if err != nil {
		return 0, fmt.Errorf("setting %s: %w", SettingDryRunPerMinute, err)
	}
	return n, nil
}

func (s *Service) SetRootSettings(ctx context.Context, groupLimit, sendPerMinute, dryRunPerMinute *int, by int64) error {
	if groupLimit != nil && (*groupLimit < minGroupLimit || *groupLimit > maxGroupLimit) {
		return invalid("group_limit", "out_of_range")
	}
	if sendPerMinute != nil && (*sendPerMinute < actions.MinSendPerMinute || *sendPerMinute > actions.MaxSendPerMinute) {
		return invalid("send_per_minute", "out_of_range")
	}
	if dryRunPerMinute != nil && (*dryRunPerMinute < MinDryRunPerMinute || *dryRunPerMinute > MaxDryRunPerMinute) {
		return invalid("dry_run_per_minute", "out_of_range")
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if groupLimit != nil {
			if err := store.SetBlueprintGroupLimit(ctx, tx, *groupLimit, by, s.now()); err != nil {
				return err
			}
		}
		if sendPerMinute != nil {
			if err := store.PutSetting(ctx, tx, actions.SettingSendPerMinute, strconv.Itoa(*sendPerMinute), by, s.now()); err != nil {
				return err
			}
		}
		if dryRunPerMinute != nil {
			return store.PutSetting(ctx, tx, SettingDryRunPerMinute, strconv.Itoa(*dryRunPerMinute), by, s.now())
		}
		return nil
	})
}

func (s *Service) GroupLimitsFor(ctx context.Context, groupIDs []int64) (map[int64]GroupLimits, error) {
	out := make(map[int64]GroupLimits, len(groupIDs))
	if len(groupIDs) == 0 {
		return out, nil
	}
	db := s.o.DB.WithContext(ctx)
	var gs []store.Group
	if err := db.Select("id", "blueprint_limit", "llm_upstream_limit").Where("id IN ?", groupIDs).Find(&gs).Error; err != nil {
		return nil, err
	}
	type count struct {
		GroupID int64
		N       int
	}
	var bc, uc []count
	if err := db.Model(&store.Blueprint{}).Select("group_id, COUNT(*) AS n").Where("group_id IN ?", groupIDs).Group("group_id").Scan(&bc).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&store.GroupLLMUpstream{}).Select("group_id, COUNT(*) AS n").Where("group_id IN ?", groupIDs).Group("group_id").Scan(&uc).Error; err != nil {
		return nil, err
	}
	bpDefault, err := store.GetBlueprintGroupLimit(ctx, db)
	if err != nil {
		return nil, err
	}
	upDefault, _, _, err := store.GetGroupLLMUpstreamLimit(ctx, db)
	if err != nil {
		return nil, err
	}
	bn := make(map[int64]int, len(bc))
	for _, c := range bc {
		bn[c.GroupID] = c.N
	}
	un := make(map[int64]int, len(uc))
	for _, c := range uc {
		un[c.GroupID] = c.N
	}
	for _, g := range gs {
		l := GroupLimits{
			Blueprints:   LimitView{Count: bn[g.ID], Limit: bpDefault},
			LLMUpstreams: LimitView{Count: un[g.ID], Limit: upDefault},
		}
		if g.BlueprintLimit != nil {
			l.Blueprints.Limit, l.Blueprints.Custom = *g.BlueprintLimit, true
		}
		if g.LLMUpstreamLimit != nil {
			l.LLMUpstreams.Limit, l.LLMUpstreams.Custom = *g.LLMUpstreamLimit, true
		}
		out[g.ID] = l
	}
	return out, nil
}

package llmupstreams

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type GroupQuotaView struct {
	GroupID    int64
	GroupTitle string
	Quota      QuotaSettings
	UpdatedBy  Actor
	UpdatedAt  time.Time
}

func exceptionSettings(q store.LLMUpstreamGroupQuota) QuotaSettings {
	return QuotaSettings{Unit: q.QuotaUnit, Period: q.QuotaPeriod, Limit: q.QuotaLimit, InputTokens: q.QuotaInputTokens, OutputTokens: q.QuotaOutputTokens, CacheTokens: q.QuotaCacheTokens}
}

func (s *Service) ListGroupQuotas(ctx context.Context, upstreamID int64) ([]GroupQuotaView, error) {
	if _, err := store.GetLLMUpstream(ctx, s.o.DB, upstreamID); err != nil {
		return nil, err
	}
	rows, err := store.ListGroupQuotasOfLLMUpstream(ctx, s.o.DB, upstreamID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.UpdatedBy)
	}
	actor, err := s.actors(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]GroupQuotaView, 0, len(rows))
	for _, r := range rows {
		out = append(out, GroupQuotaView{GroupID: r.GroupID, GroupTitle: r.GroupTitle, Quota: exceptionSettings(r.LLMUpstreamGroupQuota), UpdatedBy: actor(r.UpdatedBy), UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

// A tokens exception is limited by its token fields and has a null limit, so a null limit alone does not mean
// unlimited once any token field is set.
func validGroupQuota(q QuotaSettings) (QuotaSettings, []FieldError) {
	tokens := q.Limit == nil && q.Unit != nil && *q.Unit == QuotaUnitTokens &&
		(q.InputTokens != nil || q.OutputTokens != nil || q.CacheTokens != nil)
	if !tokens && (q.Limit == nil || *q.Limit == 0) {
		return QuotaSettings{Limit: q.Limit}, nil
	}
	return validQuota(q, "", 1)
}

func (s *Service) SetGroupQuota(ctx context.Context, by, upstreamID, groupID int64, q QuotaSettings) (*GroupQuotaView, error) {
	q, fields := validGroupQuota(q)
	if err := invalid(fields); err != nil {
		return nil, err
	}
	var g store.Group
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.GetLLMUpstream(ctx, tx, upstreamID); err != nil {
			return err
		}
		if err := tx.Take(&g, groupID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return store.ErrNotFound
			}
			return err
		}
		return store.UpsertGroupQuota(ctx, tx, &store.LLMUpstreamGroupQuota{
			LLMUpstreamID: upstreamID, GroupID: groupID, QuotaUnit: q.Unit, QuotaPeriod: q.Period, QuotaLimit: q.Limit,
			QuotaInputTokens: q.InputTokens, QuotaOutputTokens: q.OutputTokens, QuotaCacheTokens: q.CacheTokens,
			UpdatedBy: by, UpdatedAt: s.o.Clock(),
		})
	})
	if err != nil {
		return nil, err
	}
	row, err := store.GetGroupQuota(ctx, s.o.DB, upstreamID, groupID)
	if err != nil {
		return nil, err
	}
	actor, err := s.actors(ctx, row.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return &GroupQuotaView{GroupID: groupID, GroupTitle: g.Title, Quota: exceptionSettings(*row), UpdatedBy: actor(row.UpdatedBy), UpdatedAt: row.UpdatedAt}, nil
}

func (s *Service) DeleteGroupQuota(ctx context.Context, upstreamID, groupID int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.DeleteGroupQuota(ctx, tx, upstreamID, groupID)
	})
}

type GroupQuotaOverview struct {
	LLMUpstreamID   int64
	LLMUpstreamName string
	Default         QuotaSettings
	Exception       *GroupQuotaView
}

func (s *Service) GroupQuotasOfGroup(ctx context.Context, groupID int64) ([]GroupQuotaOverview, error) {
	var g store.Group
	if err := s.o.DB.WithContext(ctx).Take(&g, groupID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, store.ErrNotFound
		}
		return nil, err
	}
	var ups []store.LLMUpstream
	if err := s.o.DB.WithContext(ctx).Order("id").Find(&ups).Error; err != nil {
		return nil, err
	}
	exs, err := store.ListGroupQuotasOfGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]store.LLMUpstreamGroupQuota, len(exs))
	ids := make([]int64, 0, len(exs))
	for _, ex := range exs {
		byID[ex.LLMUpstreamID] = ex
		ids = append(ids, ex.UpdatedBy)
	}
	actor, err := s.actors(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]GroupQuotaOverview, 0, len(ups))
	for _, u := range ups {
		o := GroupQuotaOverview{
			LLMUpstreamID:   u.ID,
			LLMUpstreamName: u.Name,
			Default:         QuotaSettings{Unit: u.QuotaUnit, Period: u.QuotaPeriod, Limit: u.QuotaLimit, InputTokens: u.QuotaInputTokens, OutputTokens: u.QuotaOutputTokens, CacheTokens: u.QuotaCacheTokens},
		}
		if ex, ok := byID[u.ID]; ok {
			o.Exception = &GroupQuotaView{GroupID: groupID, GroupTitle: g.Title, Quota: exceptionSettings(ex), UpdatedBy: actor(ex.UpdatedBy), UpdatedAt: ex.UpdatedAt}
		}
		out = append(out, o)
	}
	return out, nil
}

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
	return QuotaSettings{Unit: q.QuotaUnit, Period: q.QuotaPeriod, Limit: q.QuotaLimit}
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

func validGroupQuota(q QuotaSettings) (QuotaSettings, []FieldError) {
	if q.Limit == nil || *q.Limit == 0 {
		return QuotaSettings{Limit: q.Limit}, nil
	}
	var fe []FieldError
	if q.Unit == nil {
		fe = append(fe, FieldError{"unit", CodeRequired})
	} else if !validQuotaUnit(*q.Unit) {
		fe = append(fe, FieldError{"unit", CodeNotSupported})
	}
	if q.Period == nil {
		fe = append(fe, FieldError{"period", CodeRequired})
	} else if !validQuotaPeriod(*q.Period) {
		fe = append(fe, FieldError{"period", CodeNotSupported})
	}
	if *q.Limit < 0 || *q.Limit > maxQuotaLimit {
		fe = append(fe, FieldError{"limit", CodeOutOfRange})
	}
	return q, fe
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

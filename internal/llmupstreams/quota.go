package llmupstreams

import (
	"context"
	"fmt"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type QuotaSettings struct {
	Unit   *string
	Period *string
	Limit  *int64
}

const (
	QuotaUnitCalls   = "calls"
	QuotaUnitTokens  = "tokens"
	QuotaPeriodWeek  = "week"
	QuotaPeriodMonth = "month"
	maxQuotaLimit    = 1_000_000_000_000_000
)

const (
	QuotaKindUnlimited = "unlimited"
	QuotaKindZero      = "zero"
	QuotaKindLimited   = "limited"
)

type QuotaLimit struct {
	Kind   string
	Unit   string
	Period string
	Limit  int64
}

func EffectiveQuota(u store.LLMUpstream, ex *store.LLMUpstreamGroupQuota) QuotaLimit {
	if ex != nil {
		if ex.QuotaLimit == nil {
			return QuotaLimit{Kind: QuotaKindUnlimited}
		}
		if *ex.QuotaLimit == 0 {
			return QuotaLimit{Kind: QuotaKindZero}
		}
		return limited(ex.QuotaUnit, ex.QuotaPeriod, ex.QuotaLimit)
	}
	return limited(u.QuotaUnit, u.QuotaPeriod, u.QuotaLimit)
}

func limited(unit, period *string, limit *int64) QuotaLimit {
	if unit == nil || period == nil || limit == nil {
		return QuotaLimit{Kind: QuotaKindUnlimited}
	}
	return QuotaLimit{Kind: QuotaKindLimited, Unit: *unit, Period: *period, Limit: *limit}
}

func PeriodBounds(now time.Time, period string, loc *time.Location) (start, next time.Time) {
	y, m, d := now.In(loc).Date()
	switch period {
	case QuotaPeriodWeek:
		back := (int(now.In(loc).Weekday()) + 6) % 7
		return dayStart(y, m, d-back, loc), dayStart(y, m, d-back+7, loc)
	case QuotaPeriodMonth:
		return dayStart(y, m, 1, loc), dayStart(y, m+1, 1, loc)
	}
	return time.Time{}, time.Time{}
}

// Some zones switch DST at midnight, so that day has no 00:00 and time.Date
// returns 23:00 of the previous day; using it as a period start would count
// the previous period's last hour of usage into the new one.
func dayStart(y int, m time.Month, d int, loc *time.Location) time.Time {
	want := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	for {
		ty, tm, td := t.Date()
		if !time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC).Before(want) {
			return t
		}
		t = t.Add(time.Hour)
	}
}

type QuotaStatus struct {
	Unit     string
	Period   string
	Limit    int64
	Used     int64
	NoTokens int64
	ResetAt  time.Time
}

func (s *Service) QuotaStatus(ctx context.Context, groupID int64) (map[int64]QuotaStatus, error) {
	var ups []store.LLMUpstream
	if err := s.o.DB.WithContext(ctx).Find(&ups).Error; err != nil {
		return nil, fmt.Errorf("llmupstreams: quota status llm upstreams: %w", err)
	}
	exs, err := store.ListGroupQuotasOfGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, fmt.Errorf("llmupstreams: quota status group quotas: %w", err)
	}
	exByID := make(map[int64]*store.LLMUpstreamGroupQuota, len(exs))
	for i := range exs {
		exByID[exs[i].LLMUpstreamID] = &exs[i]
	}
	now := s.o.Clock()
	out := map[int64]QuotaStatus{}
	for _, u := range ups {
		q := EffectiveQuota(u, exByID[u.ID])
		if q.Kind != QuotaKindLimited {
			continue
		}
		start, next := PeriodBounds(now, q.Period, s.o.Location)
		t, err := store.QuotaUsage(ctx, s.o.DB, groupID, u.ID, start)
		if err != nil {
			return nil, fmt.Errorf("llmupstreams: quota status usage: %w", err)
		}
		used := t.Calls
		if q.Unit == QuotaUnitTokens {
			used = t.Tokens
		}
		out[u.ID] = QuotaStatus{Unit: q.Unit, Period: q.Period, Limit: q.Limit, Used: used, NoTokens: t.NoTokens, ResetAt: next}
	}
	return out, nil
}

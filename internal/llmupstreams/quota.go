package llmupstreams

import (
	"context"
	"fmt"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type QuotaSettings struct {
	Unit         *string
	Period       *string
	Limit        *int64
	InputTokens  *int64
	OutputTokens *int64
	CacheTokens  *int64
}

const (
	QuotaUnitCalls   = "calls"
	QuotaUnitTokens  = "tokens"
	QuotaPeriodWeek  = "week"
	QuotaPeriodMonth = "month"
	maxQuotaLimit    = 1_000_000_000_000_000
	QuotaNoLimit     = -1
)

const (
	MeterCalls        = "calls"
	MeterInputTokens  = "input_tokens"
	MeterOutputTokens = "output_tokens"
	MeterCacheTokens  = "cache_tokens"
)

const (
	QuotaKindUnlimited = "unlimited"
	QuotaKindZero      = "zero"
	QuotaKindLimited   = "limited"
)

type QuotaLimit struct {
	Kind         string
	Unit         string
	Period       string
	Limit        int64
	InputTokens  int64
	OutputTokens int64
	CacheTokens  int64
}

func EffectiveQuota(u store.LLMUpstream, ex *store.LLMUpstreamGroupQuota) QuotaLimit {
	if ex != nil {
		if ex.QuotaLimit != nil && *ex.QuotaLimit == 0 {
			return QuotaLimit{Kind: QuotaKindZero}
		}
		return limited(QuotaSettings{Unit: ex.QuotaUnit, Period: ex.QuotaPeriod, Limit: ex.QuotaLimit,
			InputTokens: ex.QuotaInputTokens, OutputTokens: ex.QuotaOutputTokens, CacheTokens: ex.QuotaCacheTokens})
	}
	return limited(QuotaSettings{Unit: u.QuotaUnit, Period: u.QuotaPeriod, Limit: u.QuotaLimit,
		InputTokens: u.QuotaInputTokens, OutputTokens: u.QuotaOutputTokens, CacheTokens: u.QuotaCacheTokens})
}

func limited(q QuotaSettings) QuotaLimit {
	if q.Unit == nil || q.Period == nil {
		return QuotaLimit{Kind: QuotaKindUnlimited}
	}
	if *q.Unit == QuotaUnitTokens {
		if q.InputTokens == nil || q.OutputTokens == nil || q.CacheTokens == nil {
			return QuotaLimit{Kind: QuotaKindUnlimited}
		}
		return QuotaLimit{Kind: QuotaKindLimited, Unit: *q.Unit, Period: *q.Period,
			InputTokens: *q.InputTokens, OutputTokens: *q.OutputTokens, CacheTokens: *q.CacheTokens}
	}
	if q.Limit == nil {
		return QuotaLimit{Kind: QuotaKindUnlimited}
	}
	return QuotaLimit{Kind: QuotaKindLimited, Unit: *q.Unit, Period: *q.Period, Limit: *q.Limit}
}

type QuotaMeter struct {
	Name  string
	Limit int64
	Used  int64
}

// Meters lists every limited kind of q with its usage; a tokens quota leaves out the kinds set to -1.
func (q QuotaLimit) Meters(t store.UsageTotals) []QuotaMeter {
	if q.Unit != QuotaUnitTokens {
		return []QuotaMeter{{MeterCalls, q.Limit, t.Calls}}
	}
	all := []QuotaMeter{
		{MeterInputTokens, q.InputTokens, t.InputTokens},
		{MeterOutputTokens, q.OutputTokens, t.OutputTokens},
		{MeterCacheTokens, q.CacheTokens, t.CacheTokens},
	}
	out := all[:0]
	for _, m := range all {
		if m.Limit != QuotaNoLimit {
			out = append(out, m)
		}
	}
	return out
}

func exhausted(ms []QuotaMeter) *QuotaMeter {
	for i := range ms {
		if ms[i].Used >= ms[i].Limit {
			return &ms[i]
		}
	}
	return nil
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
	Limit    QuotaLimit
	Usage    store.UsageTotals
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
		out[u.ID] = QuotaStatus{Unit: q.Unit, Period: q.Period, Limit: q, Usage: t, NoTokens: t.NoTokens, ResetAt: next}
	}
	return out, nil
}

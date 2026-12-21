package llmupstreams

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const maxUsageDays = 92

type UsageQuery struct {
	From, To time.Time
	GroupID  *int64
	Upstream *LLMUpstreamRef
}

type UsageRow struct {
	Day          string
	GroupID      int64
	Upstream     LLMUpstreamRef
	QuotaUnit    string
	Source       string
	Requests     int64
	OK           int64
	InputTokens  int64
	OutputTokens int64
	CacheTokens  int64
	NoTokens     int64
}

type UsageGroup struct {
	ID    int64
	Title string
}

type UsageUpstream struct {
	Kind string
	ID   int64
	Name string
}

type UsageView struct {
	Timezone  string
	Rows      []UsageRow
	Groups    []UsageGroup
	Upstreams []UsageUpstream
}

func (s *Service) Usage(ctx context.Context, q UsageQuery) (UsageView, error) {
	fy, fm, fd := q.From.Date()
	ty, tm, td := q.To.Date()
	from := time.Date(fy, fm, fd, 0, 0, 0, 0, time.UTC)
	n := int(time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC).Sub(from).Hours()/24) + 1
	if n < 1 || n > maxUsageDays {
		return UsageView{}, invalid([]FieldError{{"to", CodeOutOfRange}})
	}
	loc := s.o.Location
	bounds := make([]time.Time, n+1)
	days := make([]string, n)
	for i := range bounds {
		bounds[i] = dayStart(fy, fm, fd+i, loc)
		if i < n {
			days[i] = from.AddDate(0, 0, i).Format(time.DateOnly)
		}
	}
	f := store.UsageFilter{Bounds: bounds, GroupID: q.GroupID}
	if q.Upstream != nil {
		f.LLMUpstreamKind, f.LLMUpstreamID = &q.Upstream.Kind, &q.Upstream.ID
	}
	raw, err := store.UsageSummary(ctx, s.o.DB, f)
	if err != nil {
		return UsageView{}, fmt.Errorf("llmupstreams: usage summary: %w", err)
	}

	groupSet, platSet, ownSet := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, r := range raw {
		groupSet[r.GroupID] = true
		if r.LLMUpstreamKind == store.LLMUpstreamKindPlatform {
			platSet[r.LLMUpstreamID] = true
		} else {
			ownSet[r.LLMUpstreamID] = true
		}
	}
	db := s.o.DB.WithContext(ctx)
	var groups []store.Group
	if len(groupSet) > 0 {
		if err := db.Select("id", "title").Where("id IN ?", keys(groupSet)).Order("id").Find(&groups).Error; err != nil {
			return UsageView{}, fmt.Errorf("llmupstreams: usage groups: %w", err)
		}
	}
	var plats []store.LLMUpstream
	var exs []store.LLMUpstreamGroupQuota
	if len(platSet) > 0 {
		if err := db.Where("id IN ?", keys(platSet)).Find(&plats).Error; err != nil {
			return UsageView{}, fmt.Errorf("llmupstreams: usage llm upstreams: %w", err)
		}
		if err := db.Where("llm_upstream_id IN ? AND group_id IN ?", keys(platSet), keys(groupSet)).Find(&exs).Error; err != nil {
			return UsageView{}, fmt.Errorf("llmupstreams: usage group quotas: %w", err)
		}
	}
	var owns []store.GroupLLMUpstream
	if len(ownSet) > 0 {
		if err := db.Select("id", "name").Where("id IN ?", keys(ownSet)).Find(&owns).Error; err != nil {
			return UsageView{}, fmt.Errorf("llmupstreams: usage group llm upstreams: %w", err)
		}
	}

	platByID := make(map[int64]store.LLMUpstream, len(plats))
	for _, p := range plats {
		platByID[p.ID] = p
	}
	type pair struct{ upstream, group int64 }
	exByPair := make(map[pair]*store.LLMUpstreamGroupQuota, len(exs))
	for i := range exs {
		exByPair[pair{exs[i].LLMUpstreamID, exs[i].GroupID}] = &exs[i]
	}

	v := UsageView{Timezone: loc.String(), Rows: make([]UsageRow, 0, len(raw)), Groups: make([]UsageGroup, 0, len(groups)), Upstreams: []UsageUpstream{}}
	for _, r := range raw {
		row := UsageRow{
			Day: days[r.Day], GroupID: r.GroupID, Upstream: LLMUpstreamRef{Kind: r.LLMUpstreamKind, ID: r.LLMUpstreamID}, Source: r.Source,
			Requests: r.Requests, OK: r.OK, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheTokens: r.CacheTokens, NoTokens: r.NoTokens,
		}
		if p, ok := platByID[r.LLMUpstreamID]; ok && r.LLMUpstreamKind == store.LLMUpstreamKindPlatform {
			if eq := EffectiveQuota(p, exByPair[pair{p.ID, r.GroupID}]); eq.Kind == QuotaKindLimited {
				row.QuotaUnit = eq.Unit
			}
		}
		v.Rows = append(v.Rows, row)
	}
	for _, g := range groups {
		v.Groups = append(v.Groups, UsageGroup{ID: g.ID, Title: g.Title})
	}
	for _, o := range owns {
		v.Upstreams = append(v.Upstreams, UsageUpstream{Kind: store.LLMUpstreamKindGroup, ID: o.ID, Name: o.Name})
	}
	for _, p := range plats {
		v.Upstreams = append(v.Upstreams, UsageUpstream{Kind: store.LLMUpstreamKindPlatform, ID: p.ID, Name: p.Name})
	}
	sort.Slice(v.Upstreams, func(i, j int) bool {
		a, b := v.Upstreams[i], v.Upstreams[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
	return v, nil
}

func keys(m map[int64]bool) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

package llmupstreams

import (
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return loc
}

func TestDayStart(t *testing.T) {
	cases := []struct {
		loc     string
		y       int
		m       time.Month
		d       int
		want    string
		dayLong time.Duration
	}{
		{"America/Havana", 2026, 3, 8, "2026-03-08T01:00:00-04:00", 23 * time.Hour},
		{"America/Sao_Paulo", 2018, 11, 4, "2018-11-04T01:00:00-02:00", 23 * time.Hour},
		{"America/Santiago", 2026, 9, 6, "2026-09-06T01:00:00-03:00", 23 * time.Hour},
		{"Asia/Beirut", 2026, 3, 29, "2026-03-29T01:00:00+03:00", 23 * time.Hour},
		{"Africa/Cairo", 2026, 4, 24, "2026-04-24T01:00:00+03:00", 23 * time.Hour},
		{"Europe/Berlin", 2026, 3, 30, "2026-03-30T00:00:00+02:00", 24 * time.Hour},
		{"Europe/Berlin", 2026, 10, 26, "2026-10-26T00:00:00+01:00", 24 * time.Hour},
		{"UTC", 2026, 12, 21, "2026-12-21T00:00:00Z", 24 * time.Hour},
		{"Asia/Shanghai", 2026, 12, 21, "2026-12-21T00:00:00+08:00", 24 * time.Hour},
	}
	for _, c := range cases {
		loc := mustLoc(t, c.loc)
		got := DayStart(c.y, c.m, c.d, loc)
		want, _ := time.Parse(time.RFC3339, c.want)
		if !got.Equal(want) {
			t.Errorf("%s %d-%d-%d: got %v want %v", c.loc, c.y, c.m, c.d, got, want)
		}
		if gy, gm, gd := got.In(loc).Date(); gy != c.y || gm != c.m || gd != c.d {
			t.Errorf("%s: calendar day %d-%d-%d", c.loc, gy, gm, gd)
		}
		if l := DayStart(c.y, c.m, c.d+1, loc).Sub(got); l != c.dayLong {
			t.Errorf("%s %d-%d-%d: day length %v want %v", c.loc, c.y, c.m, c.d, l, c.dayLong)
		}
	}
}

func TestPeriodBounds(t *testing.T) {
	cases := []struct {
		name, loc, period, now, start, next string
	}{
		{"havana month dst at midnight", "America/Havana", "month", "2026-03-08T12:00:00-04:00", "2026-03-01T00:00:00-05:00", "2026-04-01T00:00:00-04:00"},
		{"havana week containing dst day", "America/Havana", "week", "2026-03-08T00:30:00-05:00", "2026-03-02T00:00:00-05:00", "2026-03-09T00:00:00-04:00"},
		{"sao paulo week", "America/Sao_Paulo", "week", "2018-11-05T00:30:00-02:00", "2018-11-05T00:00:00-02:00", "2018-11-12T00:00:00-02:00"},
		{"santiago week", "America/Santiago", "week", "2026-09-06T01:30:00-03:00", "2026-08-31T00:00:00-04:00", "2026-09-07T00:00:00-03:00"},
		{"beirut week", "Asia/Beirut", "week", "2026-03-29T12:00:00+03:00", "2026-03-23T00:00:00+02:00", "2026-03-30T00:00:00+03:00"},
		{"cairo month", "Africa/Cairo", "month", "2026-04-24T12:00:00+03:00", "2026-04-01T00:00:00+02:00", "2026-05-01T00:00:00+03:00"},
		{"berlin week 167h", "Europe/Berlin", "week", "2026-03-30T00:00:00+02:00", "2026-03-30T00:00:00+02:00", "2026-04-06T00:00:00+02:00"},
		{"berlin week before spring", "Europe/Berlin", "week", "2026-03-29T23:59:00+02:00", "2026-03-23T00:00:00+01:00", "2026-03-30T00:00:00+02:00"},
		{"berlin week 169h", "Europe/Berlin", "week", "2026-10-26T08:00:00+01:00", "2026-10-26T00:00:00+01:00", "2026-11-02T00:00:00+01:00"},
		{"utc sunday 23:59", "UTC", "week", "2026-12-27T23:59:00Z", "2026-12-21T00:00:00Z", "2026-12-28T00:00:00Z"},
		{"utc monday 0:00", "UTC", "week", "2026-12-28T00:00:00Z", "2026-12-28T00:00:00Z", "2027-01-04T00:00:00Z"},
		{"shanghai sunday 23:59", "Asia/Shanghai", "week", "2026-12-27T23:59:00+08:00", "2026-12-21T00:00:00+08:00", "2026-12-28T00:00:00+08:00"},
		{"shanghai monday 0:00", "Asia/Shanghai", "week", "2026-12-28T00:00:00+08:00", "2026-12-28T00:00:00+08:00", "2027-01-04T00:00:00+08:00"},
		{"shanghai now in utc still uses loc", "Asia/Shanghai", "week", "2026-12-27T16:30:00Z", "2026-12-28T00:00:00+08:00", "2027-01-04T00:00:00+08:00"},
		{"cross-year week", "UTC", "week", "2027-01-01T10:00:00Z", "2026-12-28T00:00:00Z", "2027-01-04T00:00:00Z"},
		{"february", "UTC", "month", "2026-02-15T10:00:00Z", "2026-02-01T00:00:00Z", "2026-03-01T00:00:00Z"},
		{"february leap", "Asia/Shanghai", "month", "2028-02-29T23:59:00+08:00", "2028-02-01T00:00:00+08:00", "2028-03-01T00:00:00+08:00"},
		{"december to january", "Asia/Shanghai", "month", "2026-12-31T23:59:00+08:00", "2026-12-01T00:00:00+08:00", "2027-01-01T00:00:00+08:00"},
		{"month first instant", "UTC", "month", "2027-01-01T00:00:00Z", "2027-01-01T00:00:00Z", "2027-02-01T00:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			loc := mustLoc(t, c.loc)
			now, _ := time.Parse(time.RFC3339, c.now)
			wantStart, _ := time.Parse(time.RFC3339, c.start)
			wantNext, _ := time.Parse(time.RFC3339, c.next)
			start, next := PeriodBounds(now, c.period, loc)
			if !start.Equal(wantStart) || !next.Equal(wantNext) {
				t.Fatalf("got [%v, %v) want [%v, %v)", start, next, wantStart, wantNext)
			}
			if now.Before(start) || !now.Before(next) {
				t.Fatalf("now %v outside [%v, %v)", now, start, next)
			}
		})
	}
}

func TestEffectiveQuota(t *testing.T) {
	s := func(v string) *string { return &v }
	n := func(v int64) *int64 { return &v }
	unlimitedDefault := store.LLMUpstream{}
	numDefault := store.LLMUpstream{QuotaUnit: s("tokens"), QuotaPeriod: s("month"), QuotaInputTokens: n(1000), QuotaOutputTokens: n(-1), QuotaCacheTokens: n(0)}
	zeroDefault := store.LLMUpstream{QuotaUnit: s("calls"), QuotaPeriod: s("week"), QuotaLimit: n(0)}
	cases := []struct {
		name string
		u    store.LLMUpstream
		ex   *store.LLMUpstreamGroupQuota
		want QuotaLimit
	}{
		{"exception zero", numDefault, &store.LLMUpstreamGroupQuota{QuotaLimit: n(0)}, QuotaLimit{Kind: QuotaKindZero}},
		{"exception zero, default unlimited", unlimitedDefault, &store.LLMUpstreamGroupQuota{QuotaLimit: n(0)}, QuotaLimit{Kind: QuotaKindZero}},
		{"exception empty", numDefault, &store.LLMUpstreamGroupQuota{}, QuotaLimit{Kind: QuotaKindUnlimited}},
		{"exception number overrides unit and period", numDefault, &store.LLMUpstreamGroupQuota{QuotaUnit: s("calls"), QuotaPeriod: s("week"), QuotaLimit: n(5)}, QuotaLimit{Kind: QuotaKindLimited, Unit: "calls", Period: "week", Limit: 5}},
		{"exception number, default unlimited", unlimitedDefault, &store.LLMUpstreamGroupQuota{QuotaUnit: s("calls"), QuotaPeriod: s("week"), QuotaLimit: n(3)}, QuotaLimit{Kind: QuotaKindLimited, Unit: "calls", Period: "week", Limit: 3}},
		{"no exception, default unlimited", unlimitedDefault, nil, QuotaLimit{Kind: QuotaKindUnlimited}},
		{"no exception, default number", numDefault, nil, QuotaLimit{Kind: QuotaKindLimited, Unit: "tokens", Period: "month", InputTokens: 1000, OutputTokens: -1, CacheTokens: 0}},
		{"exception tokens", unlimitedDefault, &store.LLMUpstreamGroupQuota{QuotaUnit: s("tokens"), QuotaPeriod: s("week"), QuotaInputTokens: n(-1), QuotaOutputTokens: n(5), QuotaCacheTokens: n(-1)}, QuotaLimit{Kind: QuotaKindLimited, Unit: "tokens", Period: "week", InputTokens: -1, OutputTokens: 5, CacheTokens: -1}},
		{"tokens without kinds is unlimited", store.LLMUpstream{QuotaUnit: s("tokens"), QuotaPeriod: s("month"), QuotaLimit: n(10)}, nil, QuotaLimit{Kind: QuotaKindUnlimited}},
		{"no exception, default zero is limited", zeroDefault, nil, QuotaLimit{Kind: QuotaKindLimited, Unit: "calls", Period: "week", Limit: 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EffectiveQuota(c.u, c.ex); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestQuotaExhausted(t *testing.T) {
	tok := QuotaLimit{Kind: QuotaKindLimited, Unit: QuotaUnitTokens, InputTokens: 100, OutputTokens: QuotaNoLimit, CacheTokens: 0}
	cases := []struct {
		name string
		q    QuotaLimit
		t    store.UsageTotals
		want string
	}{
		{"calls under", QuotaLimit{Unit: QuotaUnitCalls, Limit: 3}, store.UsageTotals{Calls: 2, InputTokens: 1e9}, ""},
		{"calls at limit", QuotaLimit{Unit: QuotaUnitCalls, Limit: 3}, store.UsageTotals{Calls: 3}, MeterCalls},
		{"cache 0 rejects at once", tok, store.UsageTotals{}, MeterCacheTokens},
		{"input reaches limit", QuotaLimit{Unit: QuotaUnitTokens, InputTokens: 100, OutputTokens: -1, CacheTokens: -1}, store.UsageTotals{InputTokens: 100, OutputTokens: 1e12}, MeterInputTokens},
		{"-1 kinds never exhaust", QuotaLimit{Unit: QuotaUnitTokens, InputTokens: -1, OutputTokens: 10, CacheTokens: -1}, store.UsageTotals{InputTokens: 1e12, CacheTokens: 1e12, OutputTokens: 9}, ""},
		{"output only", QuotaLimit{Unit: QuotaUnitTokens, InputTokens: 50, OutputTokens: 10, CacheTokens: 50}, store.UsageTotals{InputTokens: 49, OutputTokens: 10, CacheTokens: 49}, MeterOutputTokens},
	}
	for _, c := range cases {
		got := ""
		if m := exhausted(c.q.Meters(c.t)); m != nil {
			got = m.Name
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

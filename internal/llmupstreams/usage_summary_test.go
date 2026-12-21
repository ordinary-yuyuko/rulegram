package llmupstreams

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func (e *invEnv) addUsage(t *testing.T, at time.Time, gid int64, kind string, id int64, outcome, source string, in, out *int64) {
	t.Helper()
	r := store.UsageRecord{At: at.UTC(), GroupID: gid, LLMUpstreamKind: kind, LLMUpstreamID: id, RequestedModel: "m", KeyType: KeyTypePlatform,
		InputTokens: in, OutputTokens: out, Outcome: outcome, Source: source}
	if err := store.InsertUsageRecord(context.Background(), e.db, &r); err != nil {
		t.Fatal(err)
	}
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestUsage(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	e.svc.o.Location = mustLoc(t, "Asia/Shanghai")
	cid, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", cid).Update("name", "平台 GPT").Error; err != nil {
		t.Fatal(err)
	}
	e.setDefaultQuota(t, cid, calls(10))
	a, b, c := e.group(t, -100), e.group(t, -200), e.group(t, -300)
	if err := e.db.Model(&store.Group{}).Where("id = ?", a).Update("title", "群 A").Error; err != nil {
		t.Fatal(err)
	}
	e.setGroupQuota(t, cid, a, tokens(1000))
	e.setGroupQuota(t, cid, c, QuotaSettings{})
	tpl := e.template(t, "tpl", e.fake.OpenAIURL())
	gu, err := e.svc.CreateGroupLLMUpstream(ctx, 1, a, CreateGroupLLMUpstreamInput{TemplateID: tpl, Name: "自带", Key: gcKey})
	if err != nil {
		t.Fatal(err)
	}
	const gone = int64(987654)
	plat, grp := store.LLMUpstreamKindPlatform, store.LLMUpstreamKindGroup
	n5 := ptr[int64](5)

	e.addUsage(t, time.Date(2026, 12, 19, 15, 59, 0, 0, time.UTC), a, plat, cid, store.OutcomeOK, SourceBlueprint, n5, n5)
	e.addUsage(t, time.Date(2026, 12, 19, 16, 30, 0, 0, time.UTC), a, plat, cid, store.OutcomeOK, SourceBlueprint, n5, nil)
	e.addUsage(t, time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC), a, plat, cid, "rate_limited", SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 12, 19, 17, 1, 0, 0, time.UTC), a, plat, cid, store.OutcomeOK, SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC), a, plat, cid, store.OutcomeOK, SourceDryRun, n5, n5)
	e.addUsage(t, time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC), b, plat, cid, store.OutcomeOK, SourceBlueprint, n5, n5)
	e.addUsage(t, time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC), c, plat, cid, store.OutcomeOK, SourceBlueprint, n5, n5)
	e.addUsage(t, time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC), a, grp, gu.ID, store.OutcomeOK, SourceBlueprint, n5, n5)
	e.addUsage(t, time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC), a, grp, gone, store.OutcomeOK, SourceBlueprint, n5, n5)
	e.addUsage(t, time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC), a, plat, cid, store.OutcomeOK, SourceBlueprint, n5, n5)

	v, err := e.svc.Usage(ctx, UsageQuery{From: day(2026, 12, 20), To: day(2026, 12, 21)})
	if err != nil {
		t.Fatal(err)
	}
	pref := LLMUpstreamRef{Kind: plat, ID: cid}
	want := []UsageRow{
		{Day: "2026-12-20", GroupID: a, Upstream: pref, QuotaUnit: QuotaUnitTokens, Source: SourceBlueprint, Requests: 3, OK: 2, InputTokens: 5, NoTokens: 1},
		{Day: "2026-12-20", GroupID: a, Upstream: pref, QuotaUnit: QuotaUnitTokens, Source: SourceDryRun, Requests: 1, OK: 1, InputTokens: 5, OutputTokens: 5},
		{Day: "2026-12-20", GroupID: b, Upstream: pref, QuotaUnit: QuotaUnitCalls, Source: SourceBlueprint, Requests: 1, OK: 1, InputTokens: 5, OutputTokens: 5},
		{Day: "2026-12-20", GroupID: c, Upstream: pref, Source: SourceBlueprint, Requests: 1, OK: 1, InputTokens: 5, OutputTokens: 5},
		{Day: "2026-12-21", GroupID: a, Upstream: LLMUpstreamRef{Kind: grp, ID: gu.ID}, Source: SourceBlueprint, Requests: 1, OK: 1, InputTokens: 5, OutputTokens: 5},
		{Day: "2026-12-21", GroupID: a, Upstream: LLMUpstreamRef{Kind: grp, ID: gone}, Source: SourceBlueprint, Requests: 1, OK: 1, InputTokens: 5, OutputTokens: 5},
	}
	if v.Timezone != "Asia/Shanghai" || !reflect.DeepEqual(v.Rows, want) {
		t.Fatalf("view %s rows:\n%+v\nwant:\n%+v", v.Timezone, v.Rows, want)
	}
	if len(v.Groups) != 3 || v.Groups[0] != (UsageGroup{ID: a, Title: "群 A"}) {
		t.Fatalf("groups %+v", v.Groups)
	}
	wantUp := []UsageUpstream{{Kind: grp, ID: gu.ID, Name: "自带"}, {Kind: plat, ID: cid, Name: "平台 GPT"}}
	if !reflect.DeepEqual(v.Upstreams, wantUp) {
		t.Fatalf("upstreams %+v", v.Upstreams)
	}

	v, err = e.svc.Usage(ctx, UsageQuery{From: day(2026, 12, 20), To: day(2026, 12, 21), GroupID: &b})
	if err != nil || len(v.Rows) != 1 || v.Rows[0].GroupID != b || len(v.Groups) != 1 {
		t.Fatalf("by group %+v %v", v, err)
	}
	v, err = e.svc.Usage(ctx, UsageQuery{From: day(2026, 12, 20), To: day(2026, 12, 21), Upstream: &LLMUpstreamRef{Kind: grp, ID: gu.ID}})
	if err != nil || len(v.Rows) != 1 || v.Rows[0].Upstream.ID != gu.ID {
		t.Fatalf("by upstream %+v %v", v, err)
	}
	v, err = e.svc.Usage(ctx, UsageQuery{From: day(2026, 1, 1), To: day(2026, 1, 1)})
	if err != nil || v.Rows == nil || len(v.Rows) != 0 || v.Groups == nil || v.Upstreams == nil {
		t.Fatalf("empty %+v %v", v, err)
	}

	if _, err := e.svc.Usage(ctx, UsageQuery{From: day(2026, 1, 1), To: day(2026, 4, 2)}); err != nil {
		t.Fatalf("92 days: %v", err)
	}
	for _, q := range []UsageQuery{
		{From: day(2026, 1, 1), To: day(2026, 4, 3)},
		{From: day(2026, 1, 2), To: day(2026, 1, 1)},
	} {
		op := wantOp(t, err2(e.svc.Usage(ctx, q)), ReasonInvalidInput)
		if !reflect.DeepEqual(op.Fields, []FieldError{{"to", CodeOutOfRange}}) {
			t.Fatalf("%+v: %+v", q, op.Fields)
		}
	}
}

func err2[T any](_ T, err error) error { return err }

func TestUsageDSTDay(t *testing.T) {
	e := invSetup(t)
	e.svc.o.Location = mustLoc(t, "America/New_York")
	cid, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	g := e.group(t, -100)
	plat := store.LLMUpstreamKindPlatform
	e.addUsage(t, time.Date(2026, 3, 8, 4, 59, 0, 0, time.UTC), g, plat, cid, store.OutcomeOK, SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 3, 8, 5, 0, 0, 0, time.UTC), g, plat, cid, store.OutcomeOK, SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 3, 9, 3, 59, 0, 0, time.UTC), g, plat, cid, store.OutcomeOK, SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 3, 9, 4, 0, 0, 0, time.UTC), g, plat, cid, store.OutcomeOK, SourceBlueprint, nil, nil)
	v, err := e.svc.Usage(context.Background(), UsageQuery{From: day(2026, 3, 7), To: day(2026, 3, 9)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range v.Rows {
		got[r.Day] = r.Requests
	}
	if !reflect.DeepEqual(got, map[string]int64{"2026-03-07": 1, "2026-03-08": 2, "2026-03-09": 1}) {
		t.Fatalf("rows %+v", v.Rows)
	}
}

func TestQuotaStatus(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	e.svc.o.Clock = func() time.Time { return now }
	limitedDefault, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	e.setDefaultQuota(t, limitedDefault, calls(10))
	unlimitedDefault, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	exUnlimited, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	e.setDefaultQuota(t, exUnlimited, calls(10))
	exZero, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	e.setDefaultQuota(t, exZero, calls(10))
	zeroDefault, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	e.setDefaultQuota(t, zeroDefault, calls(0))
	g, other := e.group(t, -100), e.group(t, -200)
	e.setGroupQuota(t, unlimitedDefault, g, tokensIn(QuotaPeriodMonth, 500, -1, 100))
	e.setGroupQuota(t, exUnlimited, g, QuotaSettings{})
	e.setGroupQuota(t, exZero, g, QuotaSettings{Limit: ptr[int64](0)})
	plat := store.LLMUpstreamKindPlatform
	n7 := ptr[int64](7)
	e.addUsage(t, now.Add(-time.Hour), g, plat, limitedDefault, store.OutcomeOK, SourceBlueprint, n7, n7)
	e.addUsage(t, now.Add(-time.Hour), g, plat, limitedDefault, store.OutcomeOK, SourceDryRun, nil, nil)
	e.addUsage(t, now.Add(-time.Hour), g, plat, limitedDefault, "rate_limited", SourceBlueprint, nil, nil)
	e.addUsage(t, now.Add(-time.Hour), other, plat, limitedDefault, store.OutcomeOK, SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), g, plat, limitedDefault, store.OutcomeOK, SourceBlueprint, nil, nil)
	e.addUsage(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), g, plat, unlimitedDefault, store.OutcomeOK, SourceBlueprint, n7, n7)
	e.addUsage(t, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), g, plat, unlimitedDefault, store.OutcomeOK, SourceBlueprint, nil, nil)

	st, err := e.svc.QuotaStatus(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]QuotaStatus{
		limitedDefault: {Unit: QuotaUnitCalls, Period: QuotaPeriodWeek, Limit: QuotaLimit{Kind: QuotaKindLimited, Unit: QuotaUnitCalls, Period: QuotaPeriodWeek, Limit: 10},
			Usage: store.UsageTotals{Calls: 2, InputTokens: 7, OutputTokens: 7, NoTokens: 1}, NoTokens: 1, ResetAt: time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)},
		unlimitedDefault: {Unit: QuotaUnitTokens, Period: QuotaPeriodMonth,
			Limit: QuotaLimit{Kind: QuotaKindLimited, Unit: QuotaUnitTokens, Period: QuotaPeriodMonth, InputTokens: 500, OutputTokens: -1, CacheTokens: 100},
			Usage: store.UsageTotals{Calls: 2, InputTokens: 7, OutputTokens: 7, NoTokens: 1}, NoTokens: 1, ResetAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		zeroDefault: {Unit: QuotaUnitCalls, Period: QuotaPeriodWeek, Limit: QuotaLimit{Kind: QuotaKindLimited, Unit: QuotaUnitCalls, Period: QuotaPeriodWeek},
			ResetAt: time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)},
	}
	if len(st) != len(want) {
		t.Fatalf("status %+v", st)
	}
	for id, w := range want {
		if got, ok := st[id]; !ok || got.Unit != w.Unit || got.Period != w.Period || got.Limit != w.Limit || got.Usage != w.Usage ||
			got.NoTokens != w.NoTokens || !got.ResetAt.Equal(w.ResetAt) {
			t.Errorf("%d: got %+v want %+v", id, got, w)
		}
	}
}

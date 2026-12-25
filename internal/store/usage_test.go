package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

//go:fix inline
func i64(v int64) *int64 { return new(v) }

func addUsage(t *testing.T, db *gorm.DB, r store.UsageRecord) {
	t.Helper()
	if r.RequestedModel == "" {
		r.RequestedModel = "m"
	}
	if r.KeyType == "" {
		r.KeyType = "platform"
	}
	if r.Source == "" {
		r.Source = "blueprint"
	}
	if r.Outcome == "" {
		r.Outcome = store.OutcomeOK
	}
	if r.LLMUpstreamKind == "" {
		r.LLMUpstreamKind = store.LLMUpstreamKindPlatform
	}
	if err := store.InsertUsageRecord(context.Background(), db, &r); err != nil {
		t.Fatal(err)
	}
}

func TestQuotaUsage(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	since := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	in := since.Add(time.Hour)

	got, err := store.QuotaUsage(ctx, db, 1, 10, since)
	if err != nil || got != (store.UsageTotals{}) {
		t.Fatalf("empty: %+v %v", got, err)
	}

	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, InputTokens: new(int64(5)), OutputTokens: new(int64(7)), CacheTokens: new(int64(9))})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, InputTokens: new(int64(3)), CacheTokens: new(int64(2))})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, OutputTokens: new(int64(4)), Source: "dry_run"})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10})
	addUsage(t, db, store.UsageRecord{At: since, GroupID: 1, LLMUpstreamID: 10, InputTokens: new(int64(1))})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, Outcome: "unparseable", InputTokens: new(int64(100))})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, Outcome: store.OutcomeCanceled})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 2, LLMUpstreamID: 10, InputTokens: new(int64(100))})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 11, InputTokens: new(int64(100))})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, LLMUpstreamKind: store.LLMUpstreamKindGroup, InputTokens: new(int64(100))})
	addUsage(t, db, store.UsageRecord{At: since.Add(-time.Second), GroupID: 1, LLMUpstreamID: 10, InputTokens: new(int64(100))})

	got, err = store.QuotaUsage(ctx, db, 1, 10, since)
	want := store.UsageTotals{Calls: 5, InputTokens: 5 + 3 + 1, OutputTokens: 7 + 4, CacheTokens: 9 + 2, NoTokens: 1}
	if err != nil || got != want {
		t.Fatalf("got %+v want %+v (%v)", got, want, err)
	}
}

func TestGroupQuotaExceptions(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	gb := store.Group{ChatID: -3001, Title: "b-group", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	ga := store.Group{ChatID: -3002, Title: "a-group", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	for _, g := range []*store.Group{&gb, &ga} {
		if err := db.Create(g).Error; err != nil {
			t.Fatal(err)
		}
	}
	u := store.LLMUpstream{Name: "u", Protocol: store.ProtocolOpenAI, BaseURL: "https://u", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	v := store.LLMUpstream{Name: "v", Protocol: store.ProtocolOpenAI, BaseURL: "https://v", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	for _, x := range []*store.LLMUpstream{&u, &v} {
		if err := db.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	set := func(q store.LLMUpstreamGroupQuota) {
		t.Helper()
		if err := tx(t, db, func(tx *gorm.DB) error { return store.UpsertGroupQuota(ctx, tx, &q) }); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := store.GetGroupQuota(ctx, db, u.ID, gb.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, QuotaUnit: new("calls"), QuotaPeriod: new("week"), QuotaLimit: new(int64(3)), UpdatedBy: 1, UpdatedAt: now})
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: ga.ID, QuotaLimit: new(int64(0)), UpdatedBy: 1, UpdatedAt: now})
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: v.ID, GroupID: gb.ID, UpdatedBy: 1, UpdatedAt: now})

	got, err := store.GetGroupQuota(ctx, db, u.ID, gb.ID)
	if err != nil || *got.QuotaUnit != "calls" || *got.QuotaPeriod != "week" || *got.QuotaLimit != 3 {
		t.Fatalf("get: %+v %v", got, err)
	}
	later := now.Add(time.Hour)
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, QuotaUnit: new("tokens"), QuotaPeriod: new("month"), QuotaLimit: new(int64(1000)), UpdatedBy: 2, UpdatedAt: later})
	got, err = store.GetGroupQuota(ctx, db, u.ID, gb.ID)
	if err != nil || *got.QuotaUnit != "tokens" || *got.QuotaPeriod != "month" || *got.QuotaLimit != 1000 || got.UpdatedBy != 2 || !got.UpdatedAt.Equal(later) {
		t.Fatalf("update: %+v %v", got, err)
	}
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, UpdatedBy: 3, UpdatedAt: later})
	got, err = store.GetGroupQuota(ctx, db, u.ID, gb.ID)
	if err != nil || got.QuotaUnit != nil || got.QuotaPeriod != nil || got.QuotaLimit != nil {
		t.Fatalf("update to unlimited: %+v %v", got, err)
	}
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, QuotaUnit: new("calls"), QuotaPeriod: new("week"), QuotaLimit: new(int64(3)), UpdatedBy: 1, UpdatedAt: now})

	rows, err := store.ListGroupQuotasOfLLMUpstream(ctx, db, u.ID)
	if err != nil || len(rows) != 2 || rows[0].GroupID != ga.ID || rows[0].GroupTitle != "a-group" || rows[1].GroupID != gb.ID || rows[1].GroupTitle != "b-group" {
		t.Fatalf("list of upstream: %+v %v", rows, err)
	}
	if rows[0].QuotaUnit != nil || rows[0].QuotaPeriod != nil || rows[0].QuotaLimit == nil || *rows[0].QuotaLimit != 0 {
		t.Fatalf("zero row: %+v", rows[0])
	}

	mine, err := store.ListGroupQuotasOfGroup(ctx, db, gb.ID)
	if err != nil || len(mine) != 2 {
		t.Fatalf("list of group: %+v %v", mine, err)
	}
	byUp := map[int64]store.LLMUpstreamGroupQuota{}
	for _, r := range mine {
		byUp[r.LLMUpstreamID] = r
	}
	if r := byUp[v.ID]; r.QuotaLimit != nil || r.QuotaUnit != nil {
		t.Fatalf("unlimited row: %+v", r)
	}
	if r := byUp[u.ID]; r.QuotaLimit == nil || *r.QuotaLimit != 3 {
		t.Fatalf("limited row: %+v", r)
	}

	if err := tx(t, db, func(tx *gorm.DB) error { return store.DeleteGroupQuota(ctx, tx, u.ID, gb.ID) }); err != nil {
		t.Fatal(err)
	}
	if err := tx(t, db, func(tx *gorm.DB) error { return store.DeleteGroupQuota(ctx, tx, u.ID, gb.ID) }); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if rows, _ := store.ListGroupQuotasOfLLMUpstream(ctx, db, u.ID); len(rows) != 1 || rows[0].GroupID != ga.ID {
		t.Fatalf("after delete: %+v", rows)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.UpsertGroupQuota(ctx, tx, &store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID + v.ID + 100, GroupID: gb.ID, UpdatedBy: 1, UpdatedAt: now})
	})
	if !errors.Is(err, store.ErrForeignKey) {
		t.Fatalf("missing upstream: %v", err)
	}
}

func TestUsageSummary(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	loc := time.FixedZone("UTC+8", 8*3600)
	d0 := time.Date(2026, 12, 18, 0, 0, 0, 0, loc)
	d1 := d0.AddDate(0, 0, 1)
	d2 := d0.AddDate(0, 0, 2)
	d3 := d0.AddDate(0, 0, 3)
	bounds := []time.Time{d0, d1, d2, d3}

	addUsage(t, db, store.UsageRecord{At: d0.UTC(), GroupID: 1, LLMUpstreamID: 10, InputTokens: new(int64(2)), OutputTokens: new(int64(3)), CacheTokens: new(int64(6))})
	addUsage(t, db, store.UsageRecord{At: d1.Add(-time.Second).UTC(), GroupID: 1, LLMUpstreamID: 10})
	addUsage(t, db, store.UsageRecord{At: d0.Add(time.Hour).UTC(), GroupID: 1, LLMUpstreamID: 10, Outcome: "timeout", InputTokens: new(int64(1))})
	addUsage(t, db, store.UsageRecord{At: d0.Add(time.Hour).UTC(), GroupID: 1, LLMUpstreamID: 10, Outcome: "timeout"})
	addUsage(t, db, store.UsageRecord{At: d0.Add(time.Hour).UTC(), GroupID: 1, LLMUpstreamID: 10, Source: "dry_run", OutputTokens: new(int64(4))})
	addUsage(t, db, store.UsageRecord{At: d1.UTC(), GroupID: 1, LLMUpstreamID: 10, LLMUpstreamKind: store.LLMUpstreamKindGroup, InputTokens: new(int64(9))})
	addUsage(t, db, store.UsageRecord{At: d2.Add(time.Hour).UTC(), GroupID: 2, LLMUpstreamID: 11})
	addUsage(t, db, store.UsageRecord{At: d0.Add(-time.Second).UTC(), GroupID: 1, LLMUpstreamID: 10})
	addUsage(t, db, store.UsageRecord{At: d3.UTC(), GroupID: 1, LLMUpstreamID: 10})

	rows, err := store.UsageSummary(ctx, db, store.UsageFilter{Bounds: bounds})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.UsageSummaryRow{
		{Day: 0, GroupID: 1, LLMUpstreamKind: "platform", LLMUpstreamID: 10, Source: "blueprint", Requests: 4, OK: 2, InputTokens: 3, OutputTokens: 3, CacheTokens: 6, NoTokens: 1},
		{Day: 0, GroupID: 1, LLMUpstreamKind: "platform", LLMUpstreamID: 10, Source: "dry_run", Requests: 1, OK: 1, OutputTokens: 4},
		{Day: 1, GroupID: 1, LLMUpstreamKind: "group", LLMUpstreamID: 10, Source: "blueprint", Requests: 1, OK: 1, InputTokens: 9},
		{Day: 2, GroupID: 2, LLMUpstreamKind: "platform", LLMUpstreamID: 11, Source: "blueprint", Requests: 1, OK: 1, NoTokens: 1},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows %+v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("row %d: got %+v want %+v", i, rows[i], want[i])
		}
	}

	rows, err = store.UsageSummary(ctx, db, store.UsageFilter{Bounds: bounds, GroupID: new(int64(2))})
	if err != nil || len(rows) != 1 || rows[0].GroupID != 2 {
		t.Fatalf("by group: %+v %v", rows, err)
	}
	kind := store.LLMUpstreamKindGroup
	rows, err = store.UsageSummary(ctx, db, store.UsageFilter{Bounds: bounds, LLMUpstreamKind: &kind, LLMUpstreamID: new(int64(10))})
	if err != nil || len(rows) != 1 || rows[0].LLMUpstreamKind != "group" || rows[0].Day != 1 {
		t.Fatalf("by upstream: %+v %v", rows, err)
	}
	rows, err = store.UsageSummary(ctx, db, store.UsageFilter{Bounds: []time.Time{d1, d2}})
	if err != nil || len(rows) != 1 || rows[0].Day != 0 || rows[0].LLMUpstreamKind != "group" {
		t.Fatalf("single day: %+v %v", rows, err)
	}
}

func TestDeleteUsageBefore(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	line := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for i := range 5 {
		addUsage(t, db, store.UsageRecord{At: line.Add(-time.Duration(i+1) * time.Hour), GroupID: 1, LLMUpstreamID: 1})
	}
	addUsage(t, db, store.UsageRecord{At: line, GroupID: 1, LLMUpstreamID: 1})
	addUsage(t, db, store.UsageRecord{At: line.Add(time.Hour), GroupID: 2, LLMUpstreamID: 1})
	del := func() int {
		var n int
		if err := db.Transaction(func(tx *gorm.DB) error {
			var err error
			n, err = store.DeleteUsageBefore(ctx, tx, line, 3)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := del(); n != 3 {
		t.Fatalf("first batch %d", n)
	}
	if n := del(); n != 2 {
		t.Fatalf("second batch %d", n)
	}
	if n := del(); n != 0 {
		t.Fatalf("third batch %d", n)
	}
	var left int64
	db.Model(&store.UsageRecord{}).Count(&left)
	if left != 2 {
		t.Fatalf("left %d", left)
	}
}

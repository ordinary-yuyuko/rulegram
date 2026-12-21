package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func i64(v int64) *int64 { return &v }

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

	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, InputTokens: i64(5), OutputTokens: i64(7)})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, InputTokens: i64(3)})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, OutputTokens: i64(4), Source: "dry_run"})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10})
	addUsage(t, db, store.UsageRecord{At: since, GroupID: 1, LLMUpstreamID: 10, InputTokens: i64(1)})
	// none of these count
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, Outcome: "unparseable", InputTokens: i64(100)})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, Outcome: store.OutcomeCanceled})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 2, LLMUpstreamID: 10, InputTokens: i64(100)})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 11, InputTokens: i64(100)})
	addUsage(t, db, store.UsageRecord{At: in, GroupID: 1, LLMUpstreamID: 10, LLMUpstreamKind: store.LLMUpstreamKindGroup, InputTokens: i64(100)})
	addUsage(t, db, store.UsageRecord{At: since.Add(-time.Second), GroupID: 1, LLMUpstreamID: 10, InputTokens: i64(100)})

	got, err = store.QuotaUsage(ctx, db, 1, 10, since)
	want := store.UsageTotals{Calls: 5, Tokens: 5 + 7 + 3 + 4 + 1, NoTokens: 1}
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
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, QuotaUnit: ptr("calls"), QuotaPeriod: ptr("week"), QuotaLimit: i64(3), UpdatedBy: 1, UpdatedAt: now})
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: ga.ID, QuotaLimit: i64(0), UpdatedBy: 1, UpdatedAt: now})
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: v.ID, GroupID: gb.ID, UpdatedBy: 1, UpdatedAt: now})

	got, err := store.GetGroupQuota(ctx, db, u.ID, gb.ID)
	if err != nil || *got.QuotaUnit != "calls" || *got.QuotaPeriod != "week" || *got.QuotaLimit != 3 {
		t.Fatalf("get: %+v %v", got, err)
	}
	later := now.Add(time.Hour)
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, QuotaUnit: ptr("tokens"), QuotaPeriod: ptr("month"), QuotaLimit: i64(1000), UpdatedBy: 2, UpdatedAt: later})
	got, err = store.GetGroupQuota(ctx, db, u.ID, gb.ID)
	if err != nil || *got.QuotaUnit != "tokens" || *got.QuotaPeriod != "month" || *got.QuotaLimit != 1000 || got.UpdatedBy != 2 || !got.UpdatedAt.Equal(later) {
		t.Fatalf("update: %+v %v", got, err)
	}
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, UpdatedBy: 3, UpdatedAt: later})
	got, err = store.GetGroupQuota(ctx, db, u.ID, gb.ID)
	if err != nil || got.QuotaUnit != nil || got.QuotaPeriod != nil || got.QuotaLimit != nil {
		t.Fatalf("update to unlimited: %+v %v", got, err)
	}
	set(store.LLMUpstreamGroupQuota{LLMUpstreamID: u.ID, GroupID: gb.ID, QuotaUnit: ptr("calls"), QuotaPeriod: ptr("week"), QuotaLimit: i64(3), UpdatedBy: 1, UpdatedAt: now})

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


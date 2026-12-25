package groupkv

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

//go:fix inline
func ip(n int) *int { return new(n) }

func settingsCodes(t *testing.T, err error) map[string]string {
	t.Helper()
	var se *SettingsError
	if !errors.As(err, &se) {
		t.Fatalf("want *SettingsError, got %v", err)
	}
	out := map[string]string{}
	for _, f := range se.Fields {
		out[f.Field] = f.Code
	}
	return out
}

func newGroupRow(t *testing.T, db *gorm.DB, chatID int64) int64 {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := store.CreateGroup(context.Background(), db, g); err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func TestSettingsDefaults(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	s := New(Options{DB: db})
	d, err := s.Defaults(ctx)
	if err != nil || d != (Limits{ItemLimit: 2000, Rate: 10, Burst: 30}) {
		t.Fatalf("defaults %+v %v", d, err)
	}
	for _, c := range []struct {
		l    Limits
		want map[string]string
	}{
		{Limits{0, 10, 30}, map[string]string{"item_limit": CodeOutOfRange}},
		{Limits{10_000_001, 10, 30}, map[string]string{"item_limit": CodeOutOfRange}},
		{Limits{-2, 10, 30}, map[string]string{"item_limit": CodeOutOfRange}},
		{Limits{5, 1001, 30}, map[string]string{"rate": CodeOutOfRange}},
		{Limits{5, 10, 10_001}, map[string]string{"burst": CodeOutOfRange}},
		{Limits{5, 0, 30}, map[string]string{"rate": CodeOutOfRange}},
		{Limits{5, -1, 30}, map[string]string{"rate": CodeRateBurstMismatch}},
		{Limits{5, 10, -1}, map[string]string{"rate": CodeRateBurstMismatch}},
	} {
		if got := settingsCodes(t, s.SetDefaults(ctx, c.l, 1)); len(got) != len(c.want) || got[firstKey(c.want)] != c.want[firstKey(c.want)] {
			t.Errorf("%+v: %v", c.l, got)
		}
	}
	for _, l := range []Limits{{-1, -1, -1}, {10_000_000, 1000, 10_000}, {1, 1, 1}} {
		if err := s.SetDefaults(ctx, l, 1); err != nil {
			t.Fatalf("%+v: %v", l, err)
		}
		if got, err := s.Defaults(ctx); err != nil || got != l {
			t.Errorf("read back %+v %v, want %+v", got, err, l)
		}
	}
	m, err := store.GetSettings(ctx, db, "group_kv.item_limit", "group_kv.rate", "group_kv.burst")
	if err != nil || m["group_kv.item_limit"] != "1" || m["group_kv.rate"] != "1" || m["group_kv.burst"] != "1" {
		t.Errorf("stored %v %v", m, err)
	}
}

func firstKey(m map[string]string) string {
	for k := range m {
		return k
	}
	return ""
}

func TestSettingsGroup(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	s := New(Options{DB: db})
	a := newGroupRow(t, db, -1)
	b := newGroupRow(t, db, -2)

	e, err := s.Effective(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if e != (Effective{Limits: Limits{2000, 10, 30}}) {
		t.Fatalf("effective %+v", e)
	}

	for _, c := range []struct {
		g    GroupSettings
		code string
	}{
		{GroupSettings{ItemLimit: new(0)}, CodeOutOfRange},
		{GroupSettings{ItemLimit: new(10_000_001)}, CodeOutOfRange},
		{GroupSettings{Rate: new(5)}, CodeRateBurstMismatch},
		{GroupSettings{Burst: new(5)}, CodeRateBurstMismatch},
		{GroupSettings{Rate: new(-1), Burst: new(5)}, CodeRateBurstMismatch},
		{GroupSettings{Rate: new(1001), Burst: new(5)}, CodeOutOfRange},
		{GroupSettings{Rate: new(5), Burst: new(10_001)}, CodeOutOfRange},
	} {
		got := settingsCodes(t, s.SetGroup(ctx, a, c.g))
		found := false
		for _, code := range got {
			found = found || code == c.code
		}
		if !found {
			t.Errorf("%+v: %v, want %s", c.g, got, c.code)
		}
	}
	if err := s.SetGroup(ctx, 999999, GroupSettings{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing group: %v", err)
	}

	if err := s.SetGroup(ctx, a, GroupSettings{ItemLimit: new(5000), Rate: new(20), Burst: new(40)}); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Effective(ctx, a)
	if e != (Effective{Limits: Limits{5000, 20, 40}, OwnItemLimit: true, OwnRate: true}) {
		t.Errorf("own %+v", e)
	}
	if err := s.SetGroup(ctx, a, GroupSettings{Rate: new(-1), Burst: new(-1), Disabled: true}); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Effective(ctx, a)
	if e != (Effective{Limits: Limits{2000, -1, -1}, OwnRate: true, Disabled: true}) {
		t.Errorf("unlimited %+v", e)
	}

	if err := s.SetDefaults(ctx, Limits{100, 3, 4}, 1); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Effective(ctx, a); e.Limits != (Limits{100, -1, -1}) {
		t.Errorf("a after new defaults %+v", e)
	}
	if e, _ := s.Effective(ctx, b); e != (Effective{Limits: Limits{100, 3, 4}}) {
		t.Errorf("b after new defaults %+v", e)
	}
	if err := s.SetGroup(ctx, a, GroupSettings{}); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Effective(ctx, a); e != (Effective{Limits: Limits{100, 3, 4}}) {
		t.Errorf("a back to defaults %+v", e)
	}
	if _, err := s.Effective(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("effective of a missing group: %v", err)
	}
}

func TestSettingsCached(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	s := New(Options{DB: db, Clock: func() time.Time { return now }})
	gid := newGroupRow(t, db, -1001)
	if e, err := s.Cached(ctx, gid); err != nil || e.Rate != 10 || e.Disabled {
		t.Fatalf("first %+v %v", e, err)
	}
	if err := s.SetGroup(ctx, gid, GroupSettings{Rate: new(3), Burst: new(4), Disabled: true}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(499 * time.Millisecond)
	if e, err := s.Cached(ctx, gid); err != nil || e.Rate != 10 || e.Disabled {
		t.Fatalf("within 500ms %+v %v", e, err)
	}
	now = now.Add(time.Millisecond)
	if e, err := s.Cached(ctx, gid); err != nil || e.Rate != 3 || e.Burst != 4 || !e.Disabled {
		t.Fatalf("after 500ms %+v %v", e, err)
	}
	if e, err := s.Effective(ctx, gid); err != nil || e.Rate != 3 {
		t.Fatalf("effective %+v %v", e, err)
	}
	other := newGroupRow(t, db, -1002)
	if e, err := s.Cached(ctx, other); err != nil || e.Rate != 10 {
		t.Fatalf("other %+v %v", e, err)
	}
}

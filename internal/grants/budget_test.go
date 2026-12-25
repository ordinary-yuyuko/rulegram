package grants_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

//go:fix inline
func ip(v int) *int { return new(v) }

func TestBudgetDefaultsUnset(t *testing.T) {
	svc := grants.New(testdb.Open(t))
	d, err := svc.BudgetDefaults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d != (grants.Budget{Lookups: 12, Window: 10}) {
		t.Fatalf("defaults = %+v", d)
	}
	if d.Duration() != 10*time.Second {
		t.Fatalf("duration = %v", d.Duration())
	}
}

func TestBudgetDefaultsRoundTripAndBounds(t *testing.T) {
	ctx := context.Background()
	svc := grants.New(testdb.Open(t))
	if err := svc.SetBudgetDefaults(ctx, grants.Budget{Lookups: 20, Window: 30}, 1); err != nil {
		t.Fatal(err)
	}
	d, err := svc.BudgetDefaults(ctx)
	if err != nil || d != (grants.Budget{Lookups: 20, Window: 30}) {
		t.Fatalf("defaults = %+v, %v", d, err)
	}
	for _, c := range []struct {
		in    grants.Budget
		field string
	}{
		{grants.Budget{Lookups: 0, Window: 10}, "lookups"},
		{grants.Budget{Lookups: 51, Window: 10}, "lookups"},
		{grants.Budget{Lookups: 8, Window: 0}, "window_seconds"},
		{grants.Budget{Lookups: 8, Window: 61}, "window_seconds"},
	} {
		err := svc.SetBudgetDefaults(ctx, c.in, 1)
		var ie *grants.InputError
		if !errors.As(err, &ie) || len(ie.Fields) != 1 || ie.Fields[0].Field != c.field || ie.Fields[0].Code != "out_of_range" {
			t.Fatalf("%+v: err = %v", c.in, err)
		}
	}
	if d, _ := svc.BudgetDefaults(ctx); d != (grants.Budget{Lookups: 20, Window: 30}) {
		t.Fatalf("invalid input changed defaults: %+v", d)
	}
}

func TestGroupBudgetOverride(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	g := store.Group{ChatID: -1, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	svc := grants.New(db)
	if err := svc.SetBudgetDefaults(ctx, grants.Budget{Lookups: 5, Window: 20}, 1); err != nil {
		t.Fatal(err)
	}
	if b, err := svc.BudgetFor(ctx, &g); err != nil || b != (grants.Budget{Lookups: 5, Window: 20}) {
		t.Fatalf("follow default: %+v, %v", b, err)
	}
	if err := svc.SetGroupBudget(ctx, g.ID, grants.BudgetOverride{Lookups: new(12)}); err != nil {
		t.Fatal(err)
	}
	v, err := svc.GroupBudget(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Override.Lookups == nil || *v.Override.Lookups != 12 || v.Override.Window != nil ||
		v.Defaults != (grants.Budget{Lookups: 5, Window: 20}) || v.Effective != (grants.Budget{Lookups: 12, Window: 20}) || !v.Custom {
		t.Fatalf("view = %+v", v)
	}
	var stored store.Group
	if err := db.First(&stored, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if b, _ := svc.BudgetFor(ctx, &stored); b != (grants.Budget{Lookups: 12, Window: 20}) {
		t.Fatalf("effective = %+v", b)
	}
	err = svc.SetGroupBudget(ctx, g.ID, grants.BudgetOverride{Lookups: new(51), Window: new(0)})
	var ie *grants.InputError
	if !errors.As(err, &ie) || len(ie.Fields) != 2 {
		t.Fatalf("err = %v", err)
	}
	if err := svc.SetGroupBudget(ctx, g.ID, grants.BudgetOverride{}); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.GroupBudget(ctx, g.ID); v.Custom || v.Effective != (grants.Budget{Lookups: 5, Window: 20}) {
		t.Fatalf("cleared view = %+v", v)
	}
	if err := svc.SetGroupBudget(ctx, 999, grants.BudgetOverride{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group err = %v", err)
	}
}

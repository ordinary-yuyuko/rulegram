package runner

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type budgetGrants struct {
	set    grants.Set
	budget grants.Budget
	seen   *store.Group
}

func (b *budgetGrants) For(context.Context, *store.Group) (grants.Set, error) { return b.set, nil }

func (b *budgetGrants) BudgetFor(_ context.Context, g *store.Group) (grants.Budget, error) {
	b.seen = g
	return b.budget, nil
}

func TestTaskSessionUsesGroupBudget(t *testing.T) {
	g := &store.Group{ID: 3}
	gr := &budgetGrants{set: grants.Set{References: true}, budget: grants.Budget{Lookups: 2, Window: 30}}
	r := New(Options{Enrich: enrich.New(enrich.Options{}), Grants: gr, Log: slog.Default()})
	task := newTaskState()
	r.prepareTask(context.Background(), task, g, 7001, slog.Default())
	if gr.seen != g || !task.grants.References {
		t.Fatalf("grants not resolved for group: %+v %+v", gr.seen, task.grants)
	}
	n, w := task.session.Lookups().Limit()
	if n != 2 || w != 30*time.Second {
		t.Fatalf("session budget = %d %v", n, w)
	}
	if left := task.session.Downloads(); left == nil {
		t.Fatal("no download budget")
	}
}

func TestTaskSessionWithoutGrantsUsesEnrichBudget(t *testing.T) {
	r := New(Options{Enrich: enrich.New(enrich.Options{}), Log: slog.Default()})
	task := newTaskState()
	r.prepareTask(context.Background(), task, &store.Group{ID: 3}, 7001, slog.Default())
	if n, w := task.session.Lookups().Limit(); n != enrich.DefaultBudget.Lookups || w != enrich.DefaultBudget.Window {
		t.Fatalf("session budget = %d %v", n, w)
	}
}

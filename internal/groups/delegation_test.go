package groups

import (
	"context"
	"errors"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestSetLLMUpstreamDelegation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	g := h.seed(t, -80, store.BotStatusPresent, 0)

	var before store.Group
	if err := h.db.First(&before, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.svc.SetLLMUpstreamDelegation(ctx, g.ID, true); err != nil {
		t.Fatal(err)
	}
	var after store.Group
	if err := h.db.First(&after, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !after.LLMUpstreamDelegation {
		t.Fatal("delegation not written")
	}
	after.LLMUpstreamDelegation = before.LLMUpstreamDelegation
	if after.ChatID != before.ChatID || after.Title != before.Title || after.Type != before.Type ||
		after.BotStatus != before.BotStatus || !after.JoinedAt.Equal(before.JoinedAt) ||
		!after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("other columns changed: before %+v after %+v", before, after)
	}

	title := "Renamed"
	if err := h.svc.Observe(ctx, Observation{ChatID: -80, Title: &title}); err != nil {
		t.Fatal(err)
	}
	var observed store.Group
	if err := h.db.First(&observed, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if observed.Title != title {
		t.Fatalf("observe did not write title: %q", observed.Title)
	}
	if !observed.LLMUpstreamDelegation {
		t.Fatal("observe write-back lost delegation")
	}

	if err := h.svc.SetLLMUpstreamDelegation(ctx, g.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := h.db.First(&observed, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if observed.LLMUpstreamDelegation {
		t.Fatal("delegation not cleared")
	}

	if err := h.svc.SetLLMUpstreamDelegation(ctx, g.ID+1000, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: got %v", err)
	}
}

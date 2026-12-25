package groups

import (
	"context"
	"errors"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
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

func TestServiceBotAndSendNodesDelegation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	g := h.seed(t, -81, store.BotStatusPresent, 0)
	before := *h.group(t, g.ChatID)

	sets := []struct {
		name string
		set  func(context.Context, int64, bool) error
		get  func(*store.Group) bool
	}{
		{"service_bot_delegation", h.svc.SetServiceBotDelegation, func(g *store.Group) bool { return g.ServiceBotDelegation }},
		{"send_nodes_delegation", h.svc.SetSendNodesDelegation, func(g *store.Group) bool { return g.SendNodesDelegation }},
	}
	for _, c := range sets {
		for _, v := range []bool{true, false} {
			if err := c.set(ctx, g.ID, v); err != nil {
				t.Fatal(err)
			}
			after := h.group(t, g.ChatID)
			if c.get(after) != v {
				t.Fatalf("%s = %v, want %v", c.name, c.get(after), v)
			}
			if after.ServiceBotDelegation != (c.name == "service_bot_delegation" && v) ||
				after.SendNodesDelegation != (c.name == "send_nodes_delegation" && v) {
				t.Fatalf("%s=%v touched the other switch: %+v", c.name, v, after)
			}
			if after.Title != before.Title || after.BotStatus != before.BotStatus || !after.UpdatedAt.Equal(before.UpdatedAt) ||
				after.ServiceBotEpoch != before.ServiceBotEpoch || after.ServiceBotKind != before.ServiceBotKind {
				t.Fatalf("%s changed other columns: before %+v after %+v", c.name, before, after)
			}
		}
		if err := c.set(ctx, g.ID+1000, true); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s on a missing group: %v", c.name, err)
		}
	}

	if err := h.svc.SetServiceBotDelegation(ctx, g.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.SetSendNodesDelegation(ctx, g.ID, true); err != nil {
		t.Fatal(err)
	}
	d, err := h.svc.Detail(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.ServiceBot.Delegation || !d.SendNodes.Delegation {
		t.Fatalf("detail switches: %+v %+v", d.ServiceBot, d.SendNodes)
	}
}

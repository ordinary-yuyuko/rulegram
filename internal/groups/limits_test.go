package groups

import (
	"context"
	"errors"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestSetLimits(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	g := h.seed(t, -81, store.BotStatusPresent, 0)
	ip := func(n int) *int { return &n }
	var before store.Group
	if err := h.db.First(&before, g.ID).Error; err != nil {
		t.Fatal(err)
	}

	if err := h.svc.SetLimits(ctx, g.ID, ip(30), ip(5)); err != nil {
		t.Fatal(err)
	}
	var got store.Group
	if err := h.db.First(&got, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.BlueprintLimit == nil || *got.BlueprintLimit != 30 || got.LLMUpstreamLimit == nil || *got.LLMUpstreamLimit != 5 {
		t.Fatalf("limits not written: %+v", got)
	}
	if got.Title != before.Title || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("other columns changed: %+v", got)
	}

	if err := h.svc.SetLimits(ctx, g.ID, nil, ip(1000)); err != nil {
		t.Fatal(err)
	}
	got = store.Group{}
	if err := h.db.First(&got, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.BlueprintLimit != nil || got.LLMUpstreamLimit == nil || *got.LLMUpstreamLimit != 1000 {
		t.Fatalf("clear failed: %+v", got)
	}

	for _, bad := range []int{0, 1001, -1} {
		if err := h.svc.SetLimits(ctx, g.ID, ip(bad), nil); !errors.Is(err, ErrInvalidLimit) {
			t.Fatalf("limit %d: got %v", bad, err)
		}
		if err := h.svc.SetLimits(ctx, g.ID, nil, ip(bad)); !errors.Is(err, ErrInvalidLimit) {
			t.Fatalf("llm limit %d: got %v", bad, err)
		}
	}

	if err := h.svc.SetLimits(ctx, g.ID+1000, ip(3), nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: got %v", err)
	}
}

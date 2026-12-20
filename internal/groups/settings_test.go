package groups

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestSettings(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	g := h.seed(t, -82, store.BotStatusPresent, 0)

	got, err := h.svc.Settings(ctx, g.ID)
	if err != nil || len(got.DeleteServiceMessages) != 0 || got.MuteChannelAsBan {
		t.Fatalf("default = %+v, %v", got, err)
	}

	set, err := h.svc.SetSettings(ctx, g.ID, Settings{DeleteServiceMessages: []string{ServiceJoin, ServicePin, ServiceJoin}, MuteChannelAsBan: true})
	want := []string{ServiceJoin, ServicePin}
	if err != nil || !slices.Equal(set.DeleteServiceMessages, want) || !set.MuteChannelAsBan {
		t.Fatalf("set = %+v, %v", set, err)
	}
	var row store.Group
	if err := h.db.First(&row, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.DeleteServiceMessages != `["join","pin"]` || !row.MuteChannelAsBan {
		t.Fatalf("row = %q %v", row.DeleteServiceMessages, row.MuteChannelAsBan)
	}
	if !DeletesServiceMessage(&row, ServicePin) || DeletesServiceMessage(&row, ServiceLeave) {
		t.Fatal("DeletesServiceMessage wrong")
	}

	if _, err := h.svc.SetSettings(ctx, g.ID, Settings{DeleteServiceMessages: []string{ServiceLeave}}); err != nil {
		t.Fatal(err)
	}
	got, err = h.svc.Settings(ctx, g.ID)
	if err != nil || !slices.Equal(got.DeleteServiceMessages, []string{ServiceLeave}) || got.MuteChannelAsBan {
		t.Fatalf("replaced = %+v, %v", got, err)
	}

	if _, err := h.svc.SetSettings(ctx, g.ID, Settings{DeleteServiceMessages: []string{ServiceJoin, "bogus"}, MuteChannelAsBan: true}); !errors.Is(err, ErrUnknownServiceKind) {
		t.Fatalf("unknown kind err = %v", err)
	}
	got, _ = h.svc.Settings(ctx, g.ID)
	if !slices.Equal(got.DeleteServiceMessages, []string{ServiceLeave}) || got.MuteChannelAsBan {
		t.Fatalf("rejected write changed settings: %+v", got)
	}

	if _, err := h.svc.SetSettings(ctx, 999999, Settings{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group err = %v", err)
	}
	if _, err := h.svc.Settings(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group read err = %v", err)
	}
}

package blueprint_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestSendPerMinute(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	if n, err := svc.SendPerMinute(ctx); err != nil || n != 5 {
		t.Fatalf("default %d %v", n, err)
	}
	for _, bad := range []int{0, 21} {
		err := svc.SetSendPerMinute(ctx, bad, 1)
		var oe *blueprint.OpError
		if !errors.As(err, &oe) || oe.Reason != blueprint.ReasonInvalidInput || oe.Fields[0].Field != "send_per_minute" || oe.Fields[0].Code != "out_of_range" {
			t.Fatalf("%d: %v", bad, err)
		}
	}
	if err := svc.SetSendPerMinute(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.SendPerMinute(ctx); err != nil || n != 1 {
		t.Fatalf("after set %d %v", n, err)
	}
	g, s := 30, 20
	if err := svc.SetRootSettings(ctx, &g, &s, nil, 1); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.SendPerMinute(ctx); n != 20 {
		t.Fatalf("after root set %d", n)
	}
	if n, _ := svc.DefaultGroupLimit(ctx); n != 30 {
		t.Fatalf("group limit %d", n)
	}
}

func TestDryRunPerMinute(t *testing.T) {
	ctx := context.Background()
	svc, db, _ := newService(t)
	if n, err := svc.DryRunPerMinute(ctx); err != nil || n != 10 {
		t.Fatalf("default %d %v", n, err)
	}
	for _, bad := range []int{0, 61} {
		err := svc.SetRootSettings(ctx, nil, nil, &bad, 1)
		var oe *blueprint.OpError
		if !errors.As(err, &oe) || oe.Reason != blueprint.ReasonInvalidInput || oe.Fields[0].Field != "dry_run_per_minute" || oe.Fields[0].Code != "out_of_range" {
			t.Fatalf("%d: %v", bad, err)
		}
	}
	for _, n := range []int{1, 60} {
		if err := svc.SetRootSettings(ctx, nil, nil, &n, 1); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.DryRunPerMinute(ctx); err != nil || got != n {
			t.Fatalf("after set %d: %d %v", n, got, err)
		}
	}
	st, err := store.GetSetting(ctx, db, "dryrun.per_minute")
	if err != nil || st == nil || st.Value != "60" {
		t.Fatalf("setting row %+v %v", st, err)
	}
}

package blueprint_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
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
	if err := svc.SetRootSettings(ctx, &g, &s, 1); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.SendPerMinute(ctx); n != 20 {
		t.Fatalf("after root set %d", n)
	}
	if n, _ := svc.DefaultGroupLimit(ctx); n != 30 {
		t.Fatalf("group limit %d", n)
	}
}

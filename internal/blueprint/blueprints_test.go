package blueprint_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestValidName(t *testing.T) {
	for name, want := range map[string]string{
		"ad-check": "", strings.Repeat("名", 32): "", "": "required", strings.Repeat("名", 33): "too_long",
		"a b": "invalid_chars", "a\tb": "invalid_chars", "a\u3000b": "invalid_chars", "a\x01": "invalid_chars", "\xff": "invalid_chars",
	} {
		if got := blueprint.ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCreateLimitAndUpdate(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	one := 1
	if err := db.Model(&store.Group{}).Where("id = ?", gid).Update("blueprint_limit", one).Error; err != nil {
		t.Fatal(err)
	}
	d, err := svc.Create(ctx, gid, 7, "a", "message", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, gid, 7, "b", "message", ""); reason(err) != blueprint.ReasonLimitReached {
		t.Fatalf("over limit: %v", err)
	}
	on := true
	stop := "stop"
	u, err := svc.Update(ctx, gid, d.ID, blueprint.Patch{Debug: &on, OnFailure: &stop})
	if err != nil || u.DebugUntil == nil || u.OnFailure != "stop" || u.CurrentVersion != 1 {
		t.Fatalf("update: %+v %v", u, err)
	}
	if err := svc.Delete(ctx, gid, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, gid, 7, "a", "message", ""); err != nil {
		t.Fatalf("reuse name after delete: %v", err)
	}
}

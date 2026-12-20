package blueprint_test

import (
	"context"
	"reflect"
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

func TestOptionsPortsAndVars(t *testing.T) {
	svc, _, gid := newService(t)
	o, err := svc.Options(context.Background(), gid)
	if err != nil {
		t.Fatal(err)
	}
	var dec *blueprint.NodeKindOption
	for i := range o.NodeKinds {
		if o.NodeKinds[i].Kind == "decision" {
			dec = &o.NodeKinds[i]
		}
	}
	want := []blueprint.PortOption{
		{Name: "in", Kind: "exec_in", Required: true},
		{Name: "event", Kind: "data_in", Type: "event", Required: true},
		{Name: "out", Kind: "exec_out"},
		{Name: "result", Kind: "var", Type: "decision"},
	}
	if dec == nil || dec.RefPrefix != "d" || !reflect.DeepEqual(dec.Ports, want) {
		t.Fatalf("decision: %+v", dec)
	}
	if len(o.Events) != 2 || len(o.Events[0].Vars) != 4 || o.Events[1].Vars[0] != (blueprint.VarOption{Name: "member_join", Type: "member_join"}) {
		t.Fatalf("events: %+v", o.Events)
	}
	if !reflect.DeepEqual(o.TypeGroups, map[string][]string{"event": {"message", "member_join"}}) || o.Limits.Ref != 32 || o.Limits.Expr != 1000 {
		t.Fatalf("groups/limits: %+v %+v", o.TypeGroups, o.Limits)
	}
}

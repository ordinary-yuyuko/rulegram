package blueprint_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/grants"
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
	d, err := svc.Create(ctx, gid, 7, "a", "", "message", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, gid, 7, "b", "", "message", ""); reason(err) != blueprint.ReasonLimitReached {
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
	if _, err := svc.Create(ctx, gid, 7, "a", "", "message", ""); err != nil {
		t.Fatalf("reuse name after delete: %v", err)
	}
}

func TestOptionsPortsAndVars(t *testing.T) {
	svc, _, gid := newService(t)
	o, err := svc.Options(context.Background(), gid)
	if err != nil {
		t.Fatal(err)
	}
	if o.Limits.NodeDescription != 120 {
		t.Errorf("limits.node_description = %d", o.Limits.NodeDescription)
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
	if len(o.Events) != 3 || len(o.Events[0].Vars) != 4 || o.Events[1].Vars[0] != (blueprint.VarOption{Name: "member_join", Type: "member_join"}) ||
		!reflect.DeepEqual(o.Events[2], blueprint.EventOption{Event: "join_request", Blocks: []string{"member", "join_request"}, DefaultBlocks: []string{"member", "join_request"},
			ConfigFields: []string{"references", "public_pages", "personal_channel"},
			Vars:         []blueprint.VarOption{{Name: "join_request", Type: "join_request"}, {Name: "applicant", Type: "participant"}}}) {
		t.Fatalf("events: %+v", o.Events)
	}
	if !reflect.DeepEqual(o.Events[0].ConfigFields, []string{"edits", "exclude", "sender_profile", "references", "public_pages", "images", "personal_channel"}) ||
		!reflect.DeepEqual(o.Events[1].ConfigFields, []string{"exclude", "sender_profile", "references", "public_pages", "personal_channel"}) {
		t.Fatalf("config_fields: %v %v", o.Events[0].ConfigFields, o.Events[1].ConfigFields)
	}
	if !reflect.DeepEqual(o.TypeGroups, map[string][]string{"event": {"message", "member_join", "join_request"}}) || o.Limits.Ref != 32 || o.Limits.Expr != 1000 || o.Limits.DMRecipients != 50 || o.Limits.LabelsPerNode != 10 || o.Limits.LabelsPerRecord != 10 {
		t.Fatalf("groups/limits: %+v %+v", o.TypeGroups, o.Limits)
	}
	if want := []string{"join", "leave", "pin", "chat_info", "video_chat", "auto_delete_timer"}; !reflect.DeepEqual(o.ServiceKinds, want) {
		t.Fatalf("service_kinds: %v", o.ServiceKinds)
	}
}

func TestDescription(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)
	field := func(err error) string {
		var oe *blueprint.OpError
		if !errors.As(err, &oe) || len(oe.Fields) != 1 {
			return ""
		}
		return oe.Fields[0].Field + "/" + oe.Fields[0].Code
	}
	long := strings.Repeat("简", blueprint.MaxDescription+1)
	if _, err := svc.Create(ctx, gid, 7, "x", long, "message", ""); field(err) != "description/too_long" {
		t.Fatalf("create too long: %v", err)
	}
	d, err := svc.Create(ctx, gid, 7, "a", "拦截 广告", "message", "")
	if err != nil || d.Description != "拦截 广告" {
		t.Fatalf("create: %+v %v", d, err)
	}
	if _, err := svc.Update(ctx, gid, d.ID, blueprint.Patch{Description: &long}); field(err) != "description/too_long" {
		t.Fatalf("patch too long: %v", err)
	}
	nl := "a\nb"
	if _, err := svc.Update(ctx, gid, d.ID, blueprint.Patch{Description: &nl}); field(err) != "description/invalid_chars" {
		t.Fatalf("patch newline: %v", err)
	}
	max := strings.Repeat("简", blueprint.MaxDescription)
	u, err := svc.Update(ctx, gid, d.ID, blueprint.Patch{Description: &max})
	if err != nil || u.Description != max || u.CurrentVersion != 1 {
		t.Fatalf("patch: %+v %v", u, err)
	}
	on := true
	u, err = svc.Update(ctx, gid, d.ID, blueprint.Patch{Enabled: &on})
	if err != nil || u.Description != max {
		t.Fatalf("absent keeps: %+v %v", u, err)
	}
	empty := ""
	u, err = svc.Update(ctx, gid, d.ID, blueprint.Patch{Description: &empty})
	if err != nil || u.Description != "" {
		t.Fatalf("clear: %+v %v", u, err)
	}
	l, err := svc.Layout(ctx, gid, 7)
	if err != nil || l.Folders[0].Blueprints[0].Description != "" {
		t.Fatalf("layout: %+v %v", l, err)
	}
}

func TestCreateTurnedOffAndOptionsGrants(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	d, err := svc.Create(ctx, gid, 7, "a", "", "message", "")
	if err != nil || d.TurnedOff == nil || len(d.TurnedOff) != 0 {
		t.Fatalf("create: %+v %v", d, err)
	}
	yes := true
	if err := db.Model(&store.Group{}).Where("id = ?", gid).Update("grant_public_pages", &yes).Error; err != nil {
		t.Fatal(err)
	}
	o, err := svc.Options(ctx, gid)
	if err != nil || o.Grants != (grants.Set{PublicPages: true}) {
		t.Errorf("grants %+v %v", o.Grants, err)
	}
}

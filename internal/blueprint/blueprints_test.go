package blueprint_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/store"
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
	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "b", Event: "message"}); reason(err) != blueprint.ReasonLimitReached {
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
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"}); err != nil {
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
	if o.Limits.KVMaxWaitMin != 1 || o.Limits.KVMaxWaitMax != 60 {
		t.Errorf("kv limits %+v", o.Limits)
	}
	for _, kind := range []string{"kv_read", "kv_write"} {
		found := false
		for _, k := range o.NodeKinds {
			if k.Kind == kind {
				found = true
				if k.RefPrefix != "kvdb" || !reflect.DeepEqual(k.Ports, []blueprint.PortOption{{Name: "in", Kind: "exec_in", Required: true}, {Name: "out", Kind: "exec_out"}, {Name: "result", Kind: "var", Type: "kv"}}) {
					t.Errorf("%s: %+v", kind, k)
				}
			}
		}
		if !found {
			t.Errorf("%s missing from node_kinds", kind)
		}
	}
	if want := []string{"join", "leave", "pin", "chat_info", "video_chat", "auto_delete_timer"}; !reflect.DeepEqual(o.ServiceKinds, want) {
		t.Fatalf("service_kinds: %v", o.ServiceKinds)
	}
	if want := []string{"send_message", "dm_admins"}; !reflect.DeepEqual(o.SendKinds, want) {
		t.Fatalf("send_kinds: %v", o.SendKinds)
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
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "x", Description: long, Event: "message"}); field(err) != "description/too_long" {
		t.Fatalf("create too long: %v", err)
	}
	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Description: "拦截 广告", Event: "message"})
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
	longest := strings.Repeat("简", blueprint.MaxDescription)
	u, err := svc.Update(ctx, gid, d.ID, blueprint.Patch{Description: &longest})
	if err != nil || u.Description != longest || u.CurrentVersion != 1 {
		t.Fatalf("patch: %+v %v", u, err)
	}
	on := true
	u, err = svc.Update(ctx, gid, d.ID, blueprint.Patch{Enabled: &on})
	if err != nil || u.Description != longest {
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
	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"})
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

func createFields(err error) []blueprint.FieldError {
	var oe *blueprint.OpError
	if !errors.As(err, &oe) {
		return nil
	}
	return oe.Fields
}

func countBlueprints(t *testing.T, db *gorm.DB, gid int64) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&store.Blueprint{}).Where("group_id = ?", gid).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateWithoutGraph(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"}); err != nil {
		t.Fatal(err)
	}
	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "b", Event: "message"})
	if err != nil || !d.Enabled || len(d.Graph.Nodes) != 1 || d.Graph.Nodes[0].Kind != "event_source" || d.OnFailure != "continue" {
		t.Fatalf("create: %+v %v", d, err)
	}
	l, err := svc.Layout(ctx, gid, 7)
	if err != nil || len(l.Folders) != 1 || !l.Folders[0].IsDefault || len(l.Folders[0].Blueprints) != 2 || l.Folders[0].Blueprints[1].ID != d.ID {
		t.Fatalf("layout: %+v %v", l, err)
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "c"}); !reflect.DeepEqual(createFields(err), []blueprint.FieldError{{Field: "event", Code: "required"}}) || reason(err) != blueprint.ReasonInvalidInput {
		t.Fatalf("no event: %v", err)
	}
}

func TestCreateWithGraph(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	g := protoGraph(true)
	g.Nodes[0] = src("member_join")
	g.Nodes[1] = decision("d1", 4, "member_join")
	cfg := map[string]json.RawMessage{}
	_ = json.Unmarshal(g.Nodes[1].Config, &cfg)
	cfg["protocol"] = json.RawMessage(`"jev"`)
	g.Nodes[1].Config = raw(cfg)
	g.Edges[2].From.Port = "member_join"
	g.Nodes[0].Config = raw(map[string]any{"event": "member_join", "exclude": map[string]any{"bots": true, "added_by_admins": false}, "sender_profile": true, "personal_channel": true})

	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Description: "导入", Graph: &g, OnFailure: "stop"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Enabled || d.Event != "member_join" || d.OnFailure != "stop" || d.Description != "导入" || d.CurrentVersion != 1 {
		t.Fatalf("detail: %+v", d)
	}
	if !reflect.DeepEqual(d.TurnedOff, []blueprint.TurnedOff{{NodeID: "src", Field: "personal_channel"}}) || d.Warnings == nil {
		t.Fatalf("turned off %+v warnings %+v", d.TurnedOff, d.Warnings)
	}
	stored := savedGraph(t, db, gid, d.ID, 1)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(stored.Nodes[1].Config, &m); err != nil || m["protocol"] != nil {
		t.Fatalf("stored decision %s", stored.Nodes[1].Config)
	}
	if len(stored.Nodes) != 3 || !reflect.DeepEqual(stored.Edges, g.Edges) || strings.Contains(string(stored.Nodes[0].Config), `"personal_channel":true`) {
		t.Fatalf("stored graph %+v", stored)
	}

	same := simple("member_join")
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "b", Event: "member_join", Graph: &same}); err != nil {
		t.Fatalf("event matches: %v", err)
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "c", Event: "message", Graph: &same}); !reflect.DeepEqual(createFields(err), []blueprint.FieldError{{Field: "event", Code: "mismatch"}}) {
		t.Fatalf("event mismatch: %v", err)
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "c", SourceName: "源", Graph: &same}); !reflect.DeepEqual(createFields(err), []blueprint.FieldError{{Field: "source_name", Code: "not_applicable"}}) {
		t.Fatalf("source name: %v", err)
	}

	v1 := simple("message")
	v1.Schema = 1
	d1, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "v1", Graph: &v1})
	if err != nil {
		t.Fatalf("schema 1: %v", err)
	}
	if got := savedGraph(t, db, gid, d1.ID, 1); got.Schema != 2 || got.Nodes[0].Ref != "src" {
		t.Fatalf("schema 1 stored %+v", got)
	}

	n := countBlueprints(t, db, gid)
	bad := simple("message")
	bad.Edges = nil
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "bad", Graph: &bad}); reason(err) != blueprint.ReasonGraphInvalid || len(createFields(err)) == 0 {
		t.Fatalf("graph invalid: %v", err)
	}
	if countBlueprints(t, db, gid) != n {
		t.Fatal("invalid graph created a blueprint")
	}

	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Graph: &same}); reason(err) != blueprint.ReasonNameTaken {
		t.Fatalf("name taken: %v", err)
	}
	if err := db.Model(&store.Group{}).Where("id = ?", gid).Update("blueprint_limit", int(n)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "z", Graph: &same}); reason(err) != blueprint.ReasonLimitReached {
		t.Fatalf("limit: %v", err)
	}
}

func TestCreateOnFailure(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)
	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"})
	if err != nil || d.OnFailure != "continue" {
		t.Fatalf("default: %+v %v", d, err)
	}
	d, err = svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "b", Event: "message", OnFailure: "stop"})
	if err != nil || d.OnFailure != "stop" {
		t.Fatalf("stop: %+v %v", d, err)
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "c", Event: "message", OnFailure: "x"}); !reflect.DeepEqual(createFields(err), []blueprint.FieldError{{Field: "on_failure", Code: "unknown_value"}}) {
		t.Fatalf("x: %v", err)
	}
}

func TestCreateInFolder(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	f, err := svc.CreateFolder(ctx, gid, 7, "导入")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, name := range []string{"a", "b", "c"} {
		g := simple("message")
		d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: name, Graph: &g, FolderID: &f.ID})
		if err != nil || d.FolderID != f.ID {
			t.Fatalf("%s: %+v %v", name, d, err)
		}
		ids = append(ids, d.ID)
	}
	prev := -1
	for _, id := range ids {
		b, err := store.GetBlueprint(ctx, db, gid, id)
		if err != nil || b.FolderID != f.ID || b.Position <= prev {
			t.Fatalf("blueprint %d: %+v %v", id, b, err)
		}
		prev = b.Position
	}

	other := store.Group{ChatID: -1002, Title: "o", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	of := seedFolder(t, db, other.ID, "别人", 0, true)
	n := countBlueprints(t, db, gid)
	for _, fid := range []int64{of.ID, 99999} {
		g := simple("message")
		if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "x", Graph: &g, FolderID: &fid}); reason(err) != blueprint.ReasonFolderNotFound {
			t.Fatalf("folder %d: %v", fid, err)
		}
	}
	if countBlueprints(t, db, gid) != n {
		t.Fatal("created into a foreign folder")
	}
}

func TestCreateWithGraphPendingSendNodes(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	g := sendGraph("a", "b")
	cases := []struct {
		name  string
		saver blueprint.SaverInfo
		on    bool
		want  []string
	}{
		{"held", adminSaver, false, []string{"m1", "m2"}},
		{"free", adminSaver, true, []string{}},
		{"owner", ownerSaver, false, []string{}},
		{"root", rootSaver, false, []string{}},
	}
	for _, c := range cases {
		setSendDelegation(t, db, gid, c.on)
		d, err := svc.Create(ctx, gid, 7, c.saver, blueprint.CreateInput{Name: c.name, Graph: &g})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(d.PendingSendNodes, c.want) || !reflect.DeepEqual(storedPending(t, db, gid, d.ID, 1), c.want) {
			t.Fatalf("%s: pending %v", c.name, d.PendingSendNodes)
		}
	}
	setSendDelegation(t, db, gid, false)
	d, err := svc.Create(ctx, gid, 7, adminSaver, blueprint.CreateInput{Name: "empty", Event: "message"})
	if err != nil || len(d.PendingSendNodes) != 0 {
		t.Fatalf("no graph: %+v %v", d, err)
	}
}

func TestExportOmitsPendingSendNodes(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	g := sendGraph("a")
	d, err := svc.Create(ctx, gid, 7, adminSaver, blueprint.CreateInput{Name: "bp", Graph: &g})
	if err != nil || len(d.PendingSendNodes) != 1 {
		t.Fatalf("create %+v %v", d, err)
	}
	f, err := svc.Export(ctx, gid, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f) //nolint:musttag // only scans the encoded text for leaked marks; key names do not matter
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "pending") {
		t.Fatalf("export carries marks: %s", b)
	}
	if storedPending(t, db, gid, d.ID, 1)[0] != "m1" {
		t.Fatal("stored pending lost")
	}
}

package blueprint_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestFolderRejections(t *testing.T) {
	ctx := context.Background()
	svc, _, gid := newService(t)
	lv, err := svc.Layout(ctx, gid, 7)
	if err != nil {
		t.Fatal(err)
	}
	def := lv.Folders[0]
	if !def.IsDefault {
		t.Fatalf("default: %+v", def)
	}
	if err := svc.DeleteFolder(ctx, gid, def.ID); reason(err) != blueprint.ReasonFolderIsDefault {
		t.Fatalf("delete default: %v", err)
	}
	off := false
	name := "主"
	if u, err := svc.UpdateFolder(ctx, gid, def.ID, blueprint.FolderPatch{Name: &name, Enabled: &off}); err != nil || u.Name != "主" || u.Enabled {
		t.Fatalf("update default: %+v %v", u, err)
	}

	f, err := svc.CreateFolder(ctx, gid, 7, "广告")
	if err != nil || !f.Enabled || len(f.Blueprints) != 0 {
		t.Fatalf("create: %+v %v", f, err)
	}
	if _, err := svc.CreateFolder(ctx, gid, 7, "广告"); reason(err) != blueprint.ReasonNameTaken {
		t.Fatalf("dup name: %v", err)
	}
	if _, err := svc.CreateFolder(ctx, gid, 7, "a b"); reason(err) != blueprint.ReasonInvalidInput {
		t.Fatalf("bad name: %v", err)
	}

	d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "bp", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: def.ID}, {ID: f.ID, BlueprintIDs: []int64{d.ID}}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteFolder(ctx, gid, f.ID); err != nil {
		t.Fatalf("delete non-empty: %v", err)
	}
	if _, err := svc.Get(ctx, gid, d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("blueprint after folder delete: %v", err)
	}

	for i := 1; i < blueprint.MaxFolders; i++ {
		if _, err := svc.CreateFolder(ctx, gid, 7, fmt.Sprintf("f%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateFolder(ctx, gid, 7, "over"); reason(err) != blueprint.ReasonLimitReached {
		t.Fatalf("over limit: %v", err)
	}
	if err := svc.DeleteFolder(ctx, gid, 1<<40); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestSetLayout(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	a, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "b", Event: "message"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := svc.CreateFolder(ctx, gid, 7, "x")
	if err != nil {
		t.Fatal(err)
	}
	lv, _ := svc.Layout(ctx, gid, 7)
	def := lv.Folders[0].ID

	if _, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: def, BlueprintIDs: []int64{a.ID}}, {ID: f.ID}}); reason(err) != blueprint.ReasonLayoutChanged {
		t.Fatalf("missing blueprint: %v", err)
	}
	if _, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: def, BlueprintIDs: []int64{a.ID, b.ID}}}); reason(err) != blueprint.ReasonLayoutChanged {
		t.Fatalf("missing folder: %v", err)
	}
	if _, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: def, BlueprintIDs: []int64{a.ID, b.ID, 1 << 40}}, {ID: f.ID}}); reason(err) != blueprint.ReasonLayoutChanged {
		t.Fatalf("extra blueprint: %v", err)
	}
	if _, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: def, BlueprintIDs: []int64{a.ID}}, {ID: f.ID, BlueprintIDs: []int64{a.ID, b.ID}}}); reason(err) != blueprint.ReasonInvalidInput {
		t.Fatalf("dup blueprint: %v", err)
	}
	if _, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: def, BlueprintIDs: []int64{a.ID, b.ID}}, {ID: def}}); reason(err) != blueprint.ReasonInvalidInput {
		t.Fatalf("dup folder: %v", err)
	}

	before, err := store.GetBlueprint(ctx, db, gid, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.SetLayout(ctx, gid, []blueprint.LayoutFolder{{ID: f.ID, BlueprintIDs: []int64{b.ID, a.ID}}, {ID: def}})
	if err != nil {
		t.Fatal(err)
	}
	after, err := store.GetBlueprint(ctx, db, gid, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("moving a blueprint changed updated_at: %v → %v", before.UpdatedAt, after.UpdatedAt)
	}
	if out.Folders[0].ID != f.ID || len(out.Folders[0].Blueprints) != 2 || out.Folders[0].Blueprints[0].ID != b.ID || len(out.Folders[1].Blueprints) != 0 {
		t.Fatalf("layout: %+v", out)
	}
	var fs []store.BlueprintFolder
	db.Where("group_id = ?", gid).Order("position").Find(&fs)
	var bs []store.Blueprint
	db.Where("group_id = ?", gid).Order("position").Find(&bs)
	if fs[0].ID != f.ID || fs[0].Position != 0 || fs[1].Position != 1 {
		t.Fatalf("folder positions: %+v", fs)
	}
	if bs[0].ID != b.ID || bs[0].Position != 0 || bs[1].ID != a.ID || bs[1].Position != 1 || bs[0].FolderID != f.ID || bs[1].FolderID != f.ID {
		t.Fatalf("blueprint positions: %+v", bs)
	}
}

func TestDeleteFolderWithBlueprints(t *testing.T) {
	ctx := context.Background()
	svc, db, gid := newService(t)
	f, err := svc.CreateFolder(ctx, gid, 7, "广告")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, name := range []string{"a", "b"} {
		g := simple("message")
		d, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: name, Graph: &g, FolderID: &f.ID})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
		v, err := store.GetVersion(ctx, db, gid, d.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		r := &store.ExecutionRecord{CreatedAt: time.Now().UTC(), GroupID: gid, BlueprintID: d.ID, BlueprintName: name, VersionID: v.ID, Event: "message", Trigger: "live", TaskID: "t" + name, Summary: "{}", Trace: "{}"}
		if err := store.InsertRecord(ctx, db, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.DeleteFolder(ctx, gid, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetFolder(ctx, db, gid, f.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("folder: %v", err)
	}
	for _, id := range ids {
		if _, err := store.GetBlueprint(ctx, db, gid, id); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("blueprint %d: %v", id, err)
		}
		v, err := store.GetVersion(ctx, db, gid, id, 1)
		if err != nil || v.ReplacedAt == nil {
			t.Fatalf("version of %d: %+v %v", id, v, err)
		}
		var n int64
		if err := db.Model(&store.ExecutionRecord{}).Where("blueprint_id = ?", id).Count(&n).Error; err != nil || n != 1 {
			t.Fatalf("records of %d: %d %v", id, n, err)
		}
	}
	if _, err := svc.Create(ctx, gid, 7, ownerSaver, blueprint.CreateInput{Name: "a", Event: "message"}); err != nil {
		t.Fatalf("reuse name: %v", err)
	}

	empty, err := svc.CreateFolder(ctx, gid, 7, "空")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteFolder(ctx, gid, empty.ID); err != nil {
		t.Fatalf("empty: %v", err)
	}
	other := store.Group{ChatID: -1002, Title: "o", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	of := seedFolder(t, db, other.ID, "别人", 0, true)
	if err := svc.DeleteFolder(ctx, gid, of.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group: %v", err)
	}
}

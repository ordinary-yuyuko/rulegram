package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func newBlueprintGroup(t *testing.T, db *gorm.DB, chatID int64) store.Group {
	t.Helper()
	g := store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func TestBlueprintFolders(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)

	var a store.BlueprintFolder
	err := tx(t, db, func(tx *gorm.DB) error {
		a = store.BlueprintFolder{GroupID: g.ID, Name: "a", Position: 0, Enabled: true, CreatedBy: 1}
		return store.InsertFolder(ctx, tx, &a)
	})
	if err != nil {
		t.Fatal(err)
	}
	var def *store.BlueprintFolder
	if err := tx(t, db, func(tx *gorm.DB) (err error) { def, err = store.EnsureDefaultFolder(ctx, tx, g.ID, 7); return err }); err != nil {
		t.Fatal(err)
	}
	if def.Name != store.DefaultFolderName || def.IsDefault == nil || !*def.IsDefault || def.Position != 0 || def.CreatedBy != 7 {
		t.Fatalf("default folder: %+v", def)
	}
	var again *store.BlueprintFolder
	if err := tx(t, db, func(tx *gorm.DB) (err error) { again, err = store.EnsureDefaultFolder(ctx, tx, g.ID, 8); return err }); err != nil || again.ID != def.ID {
		t.Fatalf("ensure twice: %+v %v", again, err)
	}
	fs, err := store.ListFolders(ctx, db, g.ID)
	if err != nil || len(fs) != 2 || fs[0].ID != def.ID || fs[1].ID != a.ID || fs[1].Position != 1 {
		t.Fatalf("list folders: %+v %v", fs, err)
	}
	if n, err := store.CountFolders(ctx, db, g.ID); err != nil || n != 2 {
		t.Fatalf("count: %d %v", n, err)
	}
	if n, err := store.CountFolders(ctx, db, other.ID); err != nil || n != 0 {
		t.Fatalf("count other: %d %v", n, err)
	}

	err = tx(t, db, func(tx *gorm.DB) error {
		return store.InsertFolder(ctx, tx, &store.BlueprintFolder{GroupID: g.ID, Name: "a", Position: 2, Enabled: true, CreatedBy: 1})
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup folder: %v", err)
	}

	a.Name, a.Enabled = "b", false
	if err := tx(t, db, func(tx *gorm.DB) error { return store.UpdateFolder(ctx, tx, &a, "name", "enabled") }); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetFolder(ctx, db, g.ID, a.ID); err != nil || got.Name != "b" || got.Enabled {
		t.Fatalf("get after update: %+v %v", got, err)
	}
	if _, err := store.GetFolder(ctx, db, other.ID, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get other group: %v", err)
	}
	wrong := a
	wrong.GroupID, wrong.Name = other.ID, "c"
	if err := tx(t, db, func(tx *gorm.DB) error { return store.UpdateFolder(ctx, tx, &wrong, "name") }); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update other group: %v", err)
	}
	if err := tx(t, db, func(tx *gorm.DB) error { return store.DeleteFolder(ctx, tx, other.ID, a.ID) }); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete other group: %v", err)
	}
	if err := tx(t, db, func(tx *gorm.DB) error { return store.DeleteFolder(ctx, tx, g.ID, a.ID) }); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetFolder(ctx, db, g.ID, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
}

func TestBlueprintsAndVersions(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	now := time.Now().UTC().Truncate(time.Second)

	var def *store.BlueprintFolder
	var b1, b2 store.Blueprint
	err := tx(t, db, func(tx *gorm.DB) (err error) {
		if def, err = store.EnsureDefaultFolder(ctx, tx, g.ID, 1); err != nil {
			return err
		}
		if p, err := store.MaxPositionInFolder(ctx, tx, g.ID, def.ID); err != nil || p != -1 {
			t.Errorf("max position empty: %d %v", p, err)
		}
		b2 = store.Blueprint{GroupID: g.ID, FolderID: def.ID, Position: 1, Name: "b2", Event: store.EventMessage, Enabled: true,
			OnFailure: store.OnFailureContinue, CurrentVersion: 1, SourceConfig: "{}", CreatedBy: 1}
		b1 = b2
		b1.Position, b1.Name = 0, "b1"
		if err := store.InsertBlueprint(ctx, tx, &b2); err != nil {
			return err
		}
		return store.InsertBlueprint(ctx, tx, &b1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := store.MaxPositionInFolder(ctx, db, g.ID, def.ID); err != nil || p != 1 {
		t.Fatalf("max position: %d %v", p, err)
	}
	if p, err := store.MaxPositionInFolder(ctx, db, other.ID, def.ID); err != nil || p != -1 {
		t.Fatalf("max position other group: %d %v", p, err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		dup := b1
		dup.ID = 0
		return store.InsertBlueprint(ctx, tx, &dup)
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup blueprint: %v", err)
	}

	bs, err := store.ListBlueprints(ctx, db, g.ID)
	if err != nil || len(bs) != 2 || bs[0].ID != b1.ID || bs[1].ID != b2.ID {
		t.Fatalf("list: %+v %v", bs, err)
	}
	if bs, err := store.ListBlueprints(ctx, db, other.ID); err != nil || len(bs) != 0 {
		t.Fatalf("list other: %+v %v", bs, err)
	}
	if n, err := store.CountBlueprints(ctx, db, g.ID); err != nil || n != 2 {
		t.Fatalf("count: %d %v", n, err)
	}
	if _, err := store.GetBlueprint(ctx, db, other.ID, b1.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get other group: %v", err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		if _, err := store.LockBlueprint(ctx, tx, other.ID, b1.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("lock other group: %v", err)
		}
		got, err := store.LockBlueprint(ctx, tx, g.ID, b1.ID)
		if err != nil || got.Name != "b1" {
			t.Errorf("lock: %+v %v", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	until := now.Add(time.Hour)
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.UpdateBlueprintFields(ctx, tx, g.ID, b1.ID, map[string]any{"enabled": false, "debug_until": until, "current_version": 2})
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetBlueprint(ctx, db, g.ID, b1.ID)
	if err != nil || got.Enabled || got.DebugUntil == nil || !got.DebugUntil.Equal(until) || got.CurrentVersion != 2 || got.Name != "b1" {
		t.Fatalf("after update: %+v %v", got, err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.UpdateBlueprintFields(ctx, tx, other.ID, b1.ID, map[string]any{"enabled": true})
	})
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update other group: %v", err)
	}

	vs := make([]store.BlueprintVersion, 3)
	err = tx(t, db, func(tx *gorm.DB) error {
		for i := range vs {
			vs[i] = store.BlueprintVersion{BlueprintID: b1.ID, GroupID: g.ID, Version: i + 1, Graph: "{}", SavedBy: 1, SavedAt: now}
			if err := store.InsertVersion(ctx, tx, &vs[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.InsertVersion(ctx, tx, &store.BlueprintVersion{BlueprintID: b1.ID, GroupID: g.ID, Version: 3, Graph: "{}", SavedBy: 1, SavedAt: now})
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup version: %v", err)
	}
	if v, err := store.GetVersion(ctx, db, g.ID, b1.ID, 2); err != nil || v.ID != vs[1].ID {
		t.Fatalf("get version: %+v %v", v, err)
	}
	if _, err := store.GetVersion(ctx, db, other.ID, b1.ID, 2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get version other group: %v", err)
	}
	if _, err := store.GetVersion(ctx, db, g.ID, b1.ID, 9); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing version: %v", err)
	}
	if v, err := store.GetVersionByID(ctx, db, g.ID, vs[0].ID); err != nil || v.Version != 1 {
		t.Fatalf("get by id: %+v %v", v, err)
	}
	if _, err := store.GetVersionByID(ctx, db, other.ID, vs[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get by id other group: %v", err)
	}

	page, err := store.ListVersions(ctx, db, g.ID, b1.ID, 0, 2)
	if err != nil || len(page) != 2 || page[0].Version != 3 || page[1].Version != 2 {
		t.Fatalf("list versions: %+v %v", page, err)
	}
	page, err = store.ListVersions(ctx, db, g.ID, b1.ID, 2, 2)
	if err != nil || len(page) != 1 || page[0].Version != 1 {
		t.Fatalf("list versions before 2: %+v %v", page, err)
	}
	if page, err := store.ListVersions(ctx, db, other.ID, b1.ID, 0, 10); err != nil || len(page) != 0 {
		t.Fatalf("list versions other group: %+v %v", page, err)
	}

	if err := tx(t, db, func(tx *gorm.DB) error { return store.MarkReplaced(ctx, tx, g.ID, b1.ID, 2, now) }); err != nil {
		t.Fatal(err)
	}
	if v, _ := store.GetVersion(ctx, db, g.ID, b1.ID, 2); v.ReplacedAt == nil || !v.ReplacedAt.Equal(now) {
		t.Fatalf("replaced_at: %+v", v)
	}
	if v, _ := store.GetVersion(ctx, db, g.ID, b1.ID, 3); v.ReplacedAt != nil {
		t.Fatalf("v3 replaced: %+v", v)
	}
	if err := tx(t, db, func(tx *gorm.DB) error { return store.MarkReplaced(ctx, tx, other.ID, b1.ID, 3, now) }); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("mark replaced other group: %v", err)
	}

	if err := tx(t, db, func(tx *gorm.DB) error { return store.DeleteBlueprint(ctx, tx, other.ID, b2.ID) }); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete other group: %v", err)
	}
	if err := tx(t, db, func(tx *gorm.DB) error { return store.DeleteBlueprint(ctx, tx, g.ID, b2.ID) }); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetBlueprint(ctx, db, g.ID, b2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
}

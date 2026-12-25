package groupkv

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func newBlueprintRow(t *testing.T, db *gorm.DB, groupID int64, name string, pos int) int64 {
	t.Helper()
	ctx := context.Background()
	var b store.Blueprint
	err := db.Transaction(func(tx *gorm.DB) error {
		def, err := store.EnsureDefaultFolder(ctx, tx, groupID, 1)
		if err != nil {
			return err
		}
		b = store.Blueprint{GroupID: groupID, FolderID: def.ID, Position: pos, Name: name, Event: store.EventMessage, Enabled: true,
			OnFailure: store.OnFailureContinue, CurrentVersion: 1, SourceConfig: "{}", CreatedBy: 1}
		return store.InsertBlueprint(ctx, tx, &b)
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.ID
}

func TestMarkBusy(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	b1 := newBlueprintRow(t, f.db, f.gid, "b1", 0)
	b2 := newBlueprintRow(t, f.db, f.gid, "b2", 1)
	newBlueprintRow(t, f.db, f.gid, "b3", 2)
	t0 := f.now
	if err := f.s.MarkBusy(ctx, b1, f.gid, "n1", "节点1", t0); err != nil {
		t.Fatal(err)
	}
	if !f.mr.Exists(kv.GroupKVBusyMarkKey(b1)) {
		t.Fatal("no mark")
	}
	if ttl := f.mr.TTL(kv.GroupKVBusyMarkKey(b1)); ttl != 24*time.Hour {
		t.Fatalf("ttl %v", ttl)
	}
	if v, _ := f.mr.Get(kv.GroupKVBusyKey(f.gid, t0)); v != "1" {
		t.Fatalf("bucket %q", v)
	}
	if err := f.s.MarkBusy(ctx, b2, f.gid, "n2", "节点2", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkBusy(ctx, b1, f.gid, "n3", "节点3", t0.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	fs, err := f.s.BusyFailures(ctx, f.gid)
	if err != nil {
		t.Fatal(err)
	}
	want := []BusyFailure{
		{BlueprintID: b2, BlueprintName: "b2", At: t0.Add(time.Minute), NodeID: "n2", NodeName: "节点2"},
		{BlueprintID: b1, BlueprintName: "b1", At: t0.Add(-time.Minute), NodeID: "n3", NodeName: "节点3"},
	}
	if len(fs) != 2 {
		t.Fatalf("failures %+v", fs)
	}
	for i := range want {
		if fs[i].BlueprintID != want[i].BlueprintID || fs[i].BlueprintName != want[i].BlueprintName || !fs[i].At.Equal(want[i].At) ||
			fs[i].NodeID != want[i].NodeID || fs[i].NodeName != want[i].NodeName {
			t.Fatalf("failure %d: %+v, want %+v", i, fs[i], want[i])
		}
	}
	other := newGroupRow(t, f.db, -1002)
	if fs, err := f.s.BusyFailures(ctx, other); err != nil || len(fs) != 0 {
		t.Fatalf("other %+v %v", fs, err)
	}
}

func TestBusyCounts(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	other := newGroupRow(t, f.db, -1002)
	for range 3 {
		if err := f.s.MarkBusy(ctx, 1, f.gid, "n", "n", f.now); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.mr.Set(kv.GroupKVBusyKey(f.gid, f.now.Add(-25*time.Hour)), "5"); err != nil {
		t.Fatal(err)
	}
	if err := f.mr.Set(kv.GroupKVBusyKey(f.gid, f.now.Add(-23*time.Hour)), "2"); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.BusyCounts(ctx, []int64{f.gid, other})
	if err != nil || got[f.gid] != 5 || got[other] != 0 {
		t.Fatalf("counts %v %v", got, err)
	}
}

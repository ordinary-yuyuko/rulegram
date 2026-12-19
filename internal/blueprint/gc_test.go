package blueprint_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type gcFixture struct {
	db  *gorm.DB
	now time.Time
	bp  map[int64]int64
	ver map[int64]int
}

func (f *gcFixture) version(t *testing.T, groupID int64, replaced *time.Time) int64 {
	t.Helper()
	if _, ok := f.bp[groupID]; !ok {
		fo := seedFolder(t, f.db, groupID, "默认", 0, true)
		b := &store.Blueprint{GroupID: groupID, FolderID: fo.ID, Name: "bp", Event: "message", Enabled: true, CurrentVersion: 1, SourceConfig: "{}", CreatedBy: 1}
		if err := f.db.Create(b).Error; err != nil {
			t.Fatal(err)
		}
		f.bp[groupID] = b.ID
	}
	f.ver[groupID]++
	v := &store.BlueprintVersion{BlueprintID: f.bp[groupID], GroupID: groupID, Version: f.ver[groupID], Graph: "{}", SavedBy: 1, SavedAt: f.now.Add(-48 * time.Hour), ReplacedAt: replaced}
	if err := f.db.Create(v).Error; err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func (f *gcFixture) record(t *testing.T, groupID, versionID int64) {
	t.Helper()
	r := &store.ExecutionRecord{CreatedAt: f.now, GroupID: groupID, BlueprintID: f.bp[groupID], BlueprintName: "bp", VersionID: versionID, Event: "message", Trigger: "live", TaskID: "t", Summary: "{}", Trace: "{}"}
	if err := f.db.Omit("Group", "Version").Create(r).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *gcFixture) exists(t *testing.T, id int64) bool {
	t.Helper()
	var n int64
	if err := f.db.Model(&store.BlueprintVersion{}).Where("id = ?", id).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestGC(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f := &gcFixture{db: db, now: now, bp: map[int64]int64{}, ver: map[int64]int{}}
	svc := blueprint.New(blueprint.Options{DB: db, Clock: func() time.Time { return now }})
	at := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }

	g1 := seedGroup(t, db, -1001).ID
	old := f.version(t, g1, at(2*time.Hour))
	old2 := f.version(t, g1, at(3*time.Hour))
	recent := f.version(t, g1, at(30*time.Minute))
	referenced := f.version(t, g1, at(5*time.Hour))
	current := f.version(t, g1, nil)
	f.record(t, g1, referenced)

	g2 := seedGroup(t, db, -1002).ID
	g2old := f.version(t, g2, at(2*time.Hour))
	g2cur := f.version(t, g2, nil)

	g3 := seedGroup(t, db, -1003).ID
	f.version(t, g3, nil)

	if n, err := svc.PreviewGC(ctx, g1); err != nil || n != 2 {
		t.Fatalf("preview g1 = %d, %v", n, err)
	}
	if gs, vs, err := svc.PreviewAllGC(ctx); err != nil || gs != 2 || vs != 3 {
		t.Fatalf("preview all = %d, %d, %v", gs, vs, err)
	}

	if n, err := svc.RunGC(ctx, g1); err != nil || n != 2 {
		t.Fatalf("run g1 = %d, %v", n, err)
	}
	for _, id := range []int64{old, old2} {
		if f.exists(t, id) {
			t.Errorf("version %d should be deleted", id)
		}
	}
	for _, id := range []int64{recent, referenced, current, g2old, g2cur} {
		if !f.exists(t, id) {
			t.Errorf("version %d should remain", id)
		}
	}
	if n, err := svc.RunGC(ctx, g1); err != nil || n != 0 {
		t.Fatalf("rerun g1 = %d, %v", n, err)
	}

	later := blueprint.New(blueprint.Options{DB: db, Clock: func() time.Time { return now.Add(time.Hour) }})
	res, err := later.RunAllGC(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].GroupID != g1 || res[0].Deleted != 1 || res[0].Error != nil ||
		res[1].GroupID != g2 || res[1].Title != "G" || res[1].Deleted != 1 || res[1].Error != nil {
		t.Fatalf("run all = %+v", res)
	}
	if f.exists(t, recent) || f.exists(t, g2old) || !f.exists(t, referenced) || !f.exists(t, current) || !f.exists(t, g2cur) {
		t.Fatal("unexpected versions after run all")
	}
}

func TestGCForeignKeyCollision(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f := &gcFixture{db: db, now: now, bp: map[int64]int64{}, ver: map[int64]int{}}
	svc := blueprint.New(blueprint.Options{DB: db, Clock: func() time.Time { return now }})
	at := now.Add(-2 * time.Hour)

	g1 := seedGroup(t, db, -1001).ID
	v1 := f.version(t, g1, &at)
	v1free := f.version(t, g1, &at)
	f.record(t, g1, v1)
	g2 := seedGroup(t, db, -1002).ID
	v2 := f.version(t, g2, &at)

	collide := true
	err := db.Callback().Raw().Before("gorm:raw").Register("test:gc_collide", func(d *gorm.DB) {
		sql := d.Statement.SQL.String()
		if !collide || !strings.HasPrefix(sql, "DELETE FROM blueprint_versions") {
			return
		}
		collide = false
		i := strings.Index(sql, " AND NOT EXISTS")
		d.Statement.SQL.Reset()
		d.Statement.SQL.WriteString(sql[:i])
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.RunAllGC(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].GroupID != g1 || res[0].Error == nil || *res[0].Error != "internal" || res[0].Deleted != 0 ||
		res[1].GroupID != g2 || res[1].Error != nil || res[1].Deleted != 1 {
		t.Fatalf("run all = %+v", res)
	}
	if !f.exists(t, v1) || !f.exists(t, v1free) || f.exists(t, v2) {
		t.Fatal("unexpected versions")
	}
}

package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

var poolT0 = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func putPool(t *testing.T, db *gorm.DB, key string, at time.Time) {
	t.Helper()
	if err := store.PutPoolImage(context.Background(), db, store.PoolImage{Key: key, Bytes: 1, Width: 1, Height: 1}, at); err != nil {
		t.Fatal(err)
	}
}

func addRefs(t *testing.T, db *gorm.DB, refs ...store.ImageRef) {
	t.Helper()
	if err := store.InsertImageRefs(context.Background(), db, refs); err != nil {
		t.Fatal(err)
	}
}

func refCount(t *testing.T, db *gorm.DB, key string, strong bool) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&store.ImageRef{}).Where("image_key = ? AND strong = ?", key, strong).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPutPoolImage(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	if err := store.PutPoolImage(ctx, db, store.PoolImage{Key: "AQADk", Bytes: 10, Width: 2, Height: 3}, poolT0); err != nil {
		t.Fatal(err)
	}
	if err := store.PutPoolImage(ctx, db, store.PoolImage{Key: "AQADK", Bytes: 20, Width: 4, Height: 5}, poolT0); err != nil {
		t.Fatal(err)
	}
	later := poolT0.Add(time.Hour)
	if err := store.PutPoolImage(ctx, db, store.PoolImage{Key: "AQADk", Bytes: 11, Width: 6, Height: 7, Paired: true}, later); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&store.PoolImage{}).Count(&n).Error; err != nil || n != 2 {
		t.Fatalf("rows %d, %v", n, err)
	}
	for _, want := range []store.PoolImage{
		{Key: "AQADk", Bytes: 11, Width: 6, Height: 7, Paired: true, PutAt: later},
		{Key: "AQADK", Bytes: 20, Width: 4, Height: 5, PutAt: poolT0},
	} {
		got, err := store.GetPoolImage(ctx, db, want.Key)
		if err != nil {
			t.Fatal(err)
		}
		if !got.PutAt.Equal(want.PutAt) {
			t.Errorf("%s put_at %v, want %v", want.Key, got.PutAt, want.PutAt)
		}
		got.PutAt = want.PutAt
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	if _, err := store.GetPoolImage(ctx, db, "aqadk"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other case: %v", err)
	}
}

func TestUnheldImages(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	exp := poolT0.Add(24 * time.Hour)
	putPool(t, db, "strong", poolT0)
	putPool(t, db, "both", poolT0)
	putPool(t, db, "weak", poolT0.Add(time.Minute))
	putPool(t, db, "none", poolT0)
	putPool(t, db, "recent", poolT0.Add(time.Hour))
	addRefs(t, db,
		store.ImageRef{GroupID: g.ID, Key: "strong", Strong: true, ExpiresAt: &exp},
		store.ImageRef{GroupID: g.ID, Key: "both", Strong: true, ExpiresAt: &exp},
		store.ImageRef{GroupID: g.ID, Key: "both", ExpiresAt: &exp},
		store.ImageRef{GroupID: g.ID, Key: "weak", ExpiresAt: &exp})
	addRefs(t, db)
	for limit, want := range map[int][]string{100: {"none", "weak"}, 1: {"none"}} {
		got, err := store.UnheldImages(ctx, db, poolT0.Add(time.Hour), limit)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("limit %d: %v, %v, want %v", limit, got, err, want)
		}
	}
}

func TestDeletePoolImage(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	exp := poolT0.Add(24 * time.Hour)
	for _, k := range []string{"held", "weak", "other"} {
		putPool(t, db, k, poolT0)
		addRefs(t, db, store.ImageRef{GroupID: g.ID, Key: k, ExpiresAt: &exp})
	}
	addRefs(t, db, store.ImageRef{GroupID: g.ID, Key: "held", Strong: true, ExpiresAt: &exp})
	before := poolT0.Add(time.Minute)

	for _, c := range []struct {
		name, key    string
		before       time.Time
		unheldOnly   bool
		n            int64
		weak, strong int64
	}{
		{"held, unheld only", "held", before, true, 0, 1, 1},
		{"held, too recent", "held", poolT0, false, 0, 1, 1},
		{"held, any", "held", before, false, 1, 0, 1},
		{"weak, too recent", "weak", poolT0, true, 0, 1, 0},
		{"weak, unheld only", "weak", before, true, 1, 0, 0},
		{"weak, already gone", "weak", before, true, 0, 0, 0},
	} {
		n, err := store.DeletePoolImage(ctx, db, c.key, c.before, c.unheldOnly)
		if err != nil || n != c.n {
			t.Fatalf("%s: deleted %d, %v, want %d", c.name, n, err, c.n)
		}
		if w, s := refCount(t, db, c.key, false), refCount(t, db, c.key, true); w != c.weak || s != c.strong {
			t.Fatalf("%s: weak %d strong %d, want %d %d", c.name, w, s, c.weak, c.strong)
		}
	}
	if _, err := store.GetPoolImage(ctx, db, "other"); err != nil {
		t.Errorf("other image: %v", err)
	}
	if n := refCount(t, db, "other", false); n != 1 {
		t.Errorf("other image's weak refs = %d", n)
	}
}

func TestFindImageRef(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	other := newBlueprintGroup(t, db, -200)
	v := newRecordVersion(t, db, g.ID, 5, 1)
	r := store.ExecutionRecord{CreatedAt: poolT0, GroupID: g.ID, BlueprintID: 5, BlueprintName: "bp", VersionID: v.ID,
		Event: "message", Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	if err := store.InsertRecord(ctx, db, &r); err != nil {
		t.Fatal(err)
	}
	exp := poolT0.Add(24 * time.Hour)
	addRefs(t, db,
		store.ImageRef{GroupID: g.ID, Key: "strong", Strong: true, RecordID: &r.ID},
		store.ImageRef{GroupID: g.ID, Key: "weak", RecordID: &r.ID},
		store.ImageRef{GroupID: g.ID, Key: "expiring", ExpiresAt: &exp})
	for _, c := range []struct {
		name  string
		group int64
		key   string
		at    time.Time
		found bool
	}{
		{"strong", g.ID, "strong", exp, true},
		{"weak", g.ID, "weak", exp, true},
		{"before expiry", g.ID, "expiring", exp.Add(-time.Second), true},
		{"at expiry", g.ID, "expiring", exp, false},
		{"other group", other.ID, "strong", poolT0, false},
		{"other case", g.ID, "STRONG", poolT0, false},
	} {
		err := store.FindImageRef(ctx, db, c.group, c.key, c.at)
		if c.found && err != nil || !c.found && !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if n, err := store.DeleteExpiredImageRefs(ctx, db, exp.Add(time.Second)); err != nil || n != 1 {
		t.Fatalf("expired deleted %d, %v", n, err)
	}
	if n := refCount(t, db, "strong", true) + refCount(t, db, "weak", false); n != 2 {
		t.Fatalf("record refs left = %d", n)
	}
}

func TestOversizeMarks(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	first, second := poolT0.Add(time.Hour), poolT0.Add(2*time.Hour)
	for _, m := range []struct {
		uid string
		at  time.Time
	}{{"AQADk", first}, {"AQADk", second}, {"AQADK", first}} {
		if err := store.PutOversizeMark(ctx, db, m.uid, m.at); err != nil {
			t.Fatal(err)
		}
	}
	var rows []store.OversizeMark
	if err := db.Order("expires_at").Find(&rows).Error; err != nil || len(rows) != 2 || rows[1].FileUniqueID != "AQADk" || !rows[1].ExpiresAt.Equal(second) {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	has := func(uid string, at time.Time, want bool) {
		t.Helper()
		if got, err := store.HasOversizeMark(ctx, db, uid, at); err != nil || got != want {
			t.Errorf("%s at %v: %v, %v, want %v", uid, at, got, err, want)
		}
	}
	has("AQADk", second.Add(-time.Second), true)
	has("AQADk", second, false)
	has("AQADK", first, false)
	has("other", poolT0, false)
	for _, want := range []int64{1, 0} {
		if n, err := store.DeleteExpiredOversizeMarks(ctx, db, first); err != nil || n != want {
			t.Fatalf("deleted %d, %v, want %d", n, err, want)
		}
	}
	has("AQADk", first, true)
	has("AQADK", poolT0, false)
}

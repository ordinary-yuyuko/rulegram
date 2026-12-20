package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func imgHash(c byte) string { return strings.Repeat(string(c), 64) }

func TestStoredImages(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newBlueprintGroup(t, db, -100)
	t0 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	a, b, c := imgHash('a'), imgHash('b'), imgHash('c')

	if err := store.PutStoredImage(ctx, db, store.StoredImage{Hash: a, Bytes: 10, Width: 2, Height: 3}, t0); err != nil {
		t.Fatal(err)
	}
	if err := store.PutStoredImage(ctx, db, store.StoredImage{Hash: a, Bytes: 10, Width: 2, Height: 3}, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var rows []store.StoredImage
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].PutAt.Equal(t0.Add(time.Hour)) || rows[0].Bytes != 10 || rows[0].Width != 2 || rows[0].Height != 3 {
		t.Fatalf("rows %+v", rows)
	}
	for _, h := range []string{b, c} {
		if err := store.PutStoredImage(ctx, db, store.StoredImage{Hash: h, Bytes: 1, Width: 1, Height: 1}, t0); err != nil {
			t.Fatal(err)
		}
	}

	v := newRecordVersion(t, db, g.ID, 5, 1)
	r := store.ExecutionRecord{CreatedAt: t0, GroupID: g.ID, BlueprintID: 5, BlueprintName: "bp", VersionID: v.ID,
		Event: "message", Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	if err := store.InsertRecord(ctx, db, &r); err != nil {
		t.Fatal(err)
	}
	exp := t0.Add(24 * time.Hour)
	if err := store.InsertImageRefs(ctx, db, []store.ImageRef{{GroupID: g.ID, Hash: b, RecordID: &r.ID}, {GroupID: g.ID, Hash: c, ExpiresAt: &exp}}); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertImageRefs(ctx, db, nil); err != nil {
		t.Fatal(err)
	}

	cutoff := t0.Add(30 * time.Minute)
	cands, err := store.UnreferencedImages(ctx, db, cutoff, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 0 {
		t.Fatalf("candidates %v, want none", cands)
	}

	if err := store.FindImageRef(ctx, db, g.ID, b, t0); err != nil {
		t.Fatalf("record ref: %v", err)
	}
	if err := store.FindImageRef(ctx, db, g.ID, c, exp.Add(-time.Second)); err != nil {
		t.Fatalf("unexpired ref: %v", err)
	}
	if err := store.FindImageRef(ctx, db, g.ID, c, exp); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired ref: %v", err)
	}
	if err := store.FindImageRef(ctx, db, g.ID+1, b, t0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group: %v", err)
	}

	n, err := store.DeleteExpiredImageRefs(ctx, db, exp.Add(time.Second))
	if err != nil || n != 1 {
		t.Fatalf("expired deleted %d, %v", n, err)
	}
	cands, err = store.UnreferencedImages(ctx, db, cutoff, 100)
	if err != nil || len(cands) != 1 || cands[0] != c {
		t.Fatalf("candidates %v, %v", cands, err)
	}

	if n, err := store.DeleteUnreferencedImage(ctx, db, b, cutoff); err != nil || n != 0 {
		t.Fatalf("referenced deleted %d, %v", n, err)
	}
	if n, err := store.DeleteUnreferencedImage(ctx, db, a, cutoff); err != nil || n != 0 {
		t.Fatalf("recent deleted %d, %v", n, err)
	}
	if n, err := store.DeleteUnreferencedImage(ctx, db, c, cutoff); err != nil || n != 1 {
		t.Fatalf("unreferenced deleted %d, %v", n, err)
	}

	if err := db.Delete(&r).Error; err != nil {
		t.Fatal(err)
	}
	var refs int64
	db.Model(&store.ImageRef{}).Count(&refs)
	if refs != 0 {
		t.Fatalf("refs after record delete = %d", refs)
	}
	if n, err := store.DeleteUnreferencedImage(ctx, db, b, cutoff); err != nil || n != 1 {
		t.Fatalf("after cascade deleted %d, %v", n, err)
	}
}

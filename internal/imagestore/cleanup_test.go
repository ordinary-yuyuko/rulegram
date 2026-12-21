package imagestore_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/imagestore"
	"github.com/ordinary-yuyuko/rulegram/internal/imaging"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestCleanup(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	g := newGroup(t, e.db, -100)
	rid := newRecord(t, e.db, g.ID)

	kept, expired, recent, gone := img('a', "a"), img('b', "b"), img('c', "c"), img('d', "d")
	for _, im := range []imaging.Image{kept, expired, gone} {
		if err := e.s.Put(ctx, im); err != nil {
			t.Fatal(err)
		}
	}
	exp := e.clk.now.Add(24 * time.Hour)
	if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{
		{GroupID: g.ID, Hash: kept.Hash, RecordID: &rid},
		{GroupID: g.ID, Hash: expired.Hash, ExpiresAt: &exp},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filePath(e.dir, gone.Hash)); err != nil {
		t.Fatal(err)
	}
	e.clk.now = exp.Add(time.Hour - time.Minute)
	if err := e.s.Put(ctx, recent); err != nil {
		t.Fatal(err)
	}
	e.clk.now = exp.Add(time.Hour)

	refs, files, err := e.s.Cleanup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if refs != 1 || files != 2 {
		t.Fatalf("cleanup refs=%d files=%d, want 1 and 2", refs, files)
	}
	for _, c := range []struct {
		im   imaging.Image
		want bool
	}{{kept, true}, {recent, true}, {expired, false}, {gone, false}} {
		_, err := os.Stat(filePath(e.dir, c.im.Hash))
		if (err == nil) != c.want {
			t.Errorf("%s file present = %v, want %v", c.im.Hash[:1], err == nil, c.want)
		}
		var n int64
		e.db.Model(&store.StoredImage{}).Where("hash = ?", c.im.Hash).Count(&n)
		if (n == 1) != c.want {
			t.Errorf("%s row present = %v, want %v", c.im.Hash[:1], n == 1, c.want)
		}
	}
	var n int64
	e.db.Model(&store.ImageRef{}).Count(&n)
	if n != 1 {
		t.Errorf("refs left = %d, want 1", n)
	}

	if err := e.db.Exec("DELETE FROM execution_records WHERE id = ?", rid).Error; err != nil {
		t.Fatal(err)
	}
	e.clk.now = e.clk.now.Add(2 * time.Hour)
	refs, files, err = e.s.Cleanup(ctx)
	if err != nil || refs != 0 || files != 2 {
		t.Fatalf("second cleanup refs=%d files=%d err=%v", refs, files, err)
	}
	if c := countFiles(t, e.dir); c != 0 {
		t.Errorf("files left = %d", c)
	}
}

func TestCleanupRacingPut(t *testing.T) {
	ctx := context.Background()
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			e := setup(t)
			g := newGroup(t, e.db, -100)
			im := img('a', "a")
			if err := e.s.Put(ctx, im); err != nil {
				t.Fatal(err)
			}
			e.clk.now = e.clk.now.Add(2 * time.Hour)
			put := func(string) {
				exp := e.clk.now.Add(time.Hour)
				if err := e.s.Put(ctx, im); err != nil {
					t.Fatal(err)
				}
				if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{{GroupID: g.ID, Hash: im.Hash, ExpiresAt: &exp}}); err != nil {
					t.Fatal(err)
				}
			}
			if when == "before" {
				imagestore.SetCleanupHook(e.s, put, nil)
			} else {
				imagestore.SetCleanupHook(e.s, nil, put)
			}
			if _, _, err := e.s.Cleanup(ctx); err != nil {
				t.Fatal(err)
			}
			got, err := e.s.Read(ctx, g.ID, im.Hash)
			if err != nil || string(got) != string(im.PNG) {
				t.Fatalf("read after racing cleanup: %v", err)
			}
			if c := countFiles(t, e.dir); c != 1 {
				t.Errorf("files = %d, want 1", c)
			}
		})
	}
}

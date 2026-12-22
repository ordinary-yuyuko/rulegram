package imagestore_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/imagestore"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestCleanup(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	g := newGroup(t, e.db, -100)
	rid := newRecord(t, e.db, g.ID)

	kept, expired, recent, gone, weak := img("kept", "a"), img("expired", "b"), img("recent", "c"), img("gone", "d"), img("weak", "e")
	for _, im := range []keyed{kept, expired, gone, weak} {
		if err := e.s.Put(ctx, im.key, im.im, false); err != nil {
			t.Fatal(err)
		}
	}
	exp := e.clk.now.Add(24 * time.Hour)
	if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{
		{GroupID: g.ID, Key: kept.key, Strong: true, RecordID: &rid},
		{GroupID: g.ID, Key: kept.key, RecordID: &rid},
		{GroupID: g.ID, Key: weak.key, RecordID: &rid},
		{GroupID: g.ID, Key: expired.key, Strong: true, ExpiresAt: &exp},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filePath(e.dir, gone.key)); err != nil {
		t.Fatal(err)
	}
	e.clk.now = exp.Add(time.Hour - time.Minute)
	if err := e.s.Put(ctx, recent.key, recent.im, false); err != nil {
		t.Fatal(err)
	}
	e.clk.now = exp.Add(time.Hour)

	refs, files, err := e.s.Cleanup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if refs != 1 || files != 3 {
		t.Fatalf("cleanup refs=%d files=%d, want 1 and 3", refs, files)
	}
	for _, c := range []struct {
		im   keyed
		want bool
	}{{kept, true}, {recent, true}, {expired, false}, {gone, false}, {weak, false}} {
		_, err := os.Stat(filePath(e.dir, c.im.key))
		if (err == nil) != c.want {
			t.Errorf("%s file present = %v, want %v", c.im.key, err == nil, c.want)
		}
		var n int64
		e.db.Model(&store.PoolImage{}).Where("image_key = ?", c.im.key).Count(&n)
		if (n == 1) != c.want {
			t.Errorf("%s row present = %v, want %v", c.im.key, n == 1, c.want)
		}
	}
	var n int64
	e.db.Model(&store.ImageRef{}).Count(&n)
	if n != 2 {
		t.Errorf("refs left = %d, want 2", n)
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
			im := img("AQADa", "a")
			if err := e.s.Put(ctx, im.key, im.im, false); err != nil {
				t.Fatal(err)
			}
			e.clk.now = e.clk.now.Add(2 * time.Hour)
			put := func(string) {
				exp := e.clk.now.Add(time.Hour)
				if err := e.s.Put(ctx, im.key, im.im, false); err != nil {
					t.Fatal(err)
				}
				if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{{GroupID: g.ID, Key: im.key, Strong: true, ExpiresAt: &exp}}); err != nil {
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
			got, err := e.s.Read(ctx, g.ID, im.key)
			if err != nil || string(got) != string(im.im.PNG) {
				t.Fatalf("read after racing cleanup: %v", err)
			}
			if c := countFiles(t, e.dir); c != 1 {
				t.Errorf("files = %d, want 1", c)
			}
		})
	}
}

func TestCleanupOversizeMarks(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	if err := e.s.MarkOversize(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	e.clk.now = e.clk.now.Add(time.Hour)
	if err := e.s.MarkOversize(ctx, "new"); err != nil {
		t.Fatal(err)
	}
	e.clk.now = e.clk.now.Add(imagestore.OversizeTTL - time.Minute)
	if refs, files, err := e.s.Cleanup(ctx); err != nil || refs != 0 || files != 0 {
		t.Fatalf("cleanup refs=%d files=%d err=%v", refs, files, err)
	}
	var rows []store.OversizeMark
	if err := e.db.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].FileUniqueID != "new" {
		t.Fatalf("marks %+v, %v", rows, err)
	}
}

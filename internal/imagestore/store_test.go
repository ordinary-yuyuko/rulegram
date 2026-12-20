package imagestore_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/imagestore"
	"github.com/ordinary-yuyuko/rulegram/internal/imaging"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func img(c byte, body string) imaging.Image {
	return imaging.Image{PNG: []byte(body), Width: 4, Height: 3, Hash: strings.Repeat(string(c), 64)}
}

func newGroup(t *testing.T, db *gorm.DB, chatID int64) store.Group {
	t.Helper()
	g := store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func newRecord(t *testing.T, db *gorm.DB, groupID int64) int64 {
	t.Helper()
	v := store.BlueprintVersion{BlueprintID: 5, GroupID: groupID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	r := store.ExecutionRecord{CreatedAt: time.Now().UTC(), GroupID: groupID, BlueprintID: 5, BlueprintName: "bp", VersionID: v.ID,
		Event: "message", Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
	if err := store.InsertRecord(context.Background(), db, &r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

type env struct {
	db  *gorm.DB
	clk *clock
	dir string
	s   *imagestore.Store
}

func setup(t *testing.T) env {
	db := testutil.OpenTestDB(t)
	clk := &clock{now: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	dir := filepath.Join(t.TempDir(), "images")
	if err := imagestore.CheckDir(dir, true); err != nil {
		t.Fatal(err)
	}
	return env{db, clk, dir, imagestore.New(imagestore.Options{Dir: dir, DB: db, Clock: clk.Now})}
}

func filePath(dir, hash string) string { return filepath.Join(dir, hash[:2], hash+".png") }

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPutTwice(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	a := img('a', "png-a")
	if err := e.s.Put(ctx, a); err != nil {
		t.Fatal(err)
	}
	e.clk.now = e.clk.now.Add(48 * time.Hour)
	if err := e.s.Put(ctx, a); err != nil {
		t.Fatal(err)
	}
	if n := countFiles(t, e.dir); n != 1 {
		t.Fatalf("files = %d, want 1", n)
	}
	b, err := os.ReadFile(filePath(e.dir, a.Hash))
	if err != nil || string(b) != "png-a" {
		t.Fatalf("file %q, %v", b, err)
	}
	var rows []store.StoredImage
	if err := e.db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].PutAt.Equal(e.clk.now) || rows[0].Bytes != 5 || rows[0].Width != 4 || rows[0].Height != 3 {
		t.Fatalf("rows %+v", rows)
	}
}

func TestOpen(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	g := newGroup(t, e.db, -100)
	other := newGroup(t, e.db, -200)
	a, b, missing := img('a', "png-a"), img('b', "png-b"), img('c', "png-c")
	for _, im := range []imaging.Image{a, b, missing} {
		if err := e.s.Put(ctx, im); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filePath(e.dir, missing.Hash)); err != nil {
		t.Fatal(err)
	}
	rid := newRecord(t, e.db, g.ID)
	exp := e.clk.now.Add(24 * time.Hour)
	if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{
		{GroupID: g.ID, Hash: a.Hash, RecordID: &rid},
		{GroupID: g.ID, Hash: b.Hash, ExpiresAt: &exp},
		{GroupID: g.ID, Hash: missing.Hash, RecordID: &rid},
	}); err != nil {
		t.Fatal(err)
	}

	rc, n, err := e.s.Open(ctx, g.ID, a.Hash)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	if string(body) != "png-a" || n != 5 {
		t.Fatalf("open %q %d", body, n)
	}
	if got, err := e.s.Read(ctx, g.ID, b.Hash); err != nil || string(got) != "png-b" {
		t.Fatalf("read %q, %v", got, err)
	}

	notFound := func(name string, gid int64, hash string) {
		t.Helper()
		if _, _, err := e.s.Open(ctx, gid, hash); !errors.Is(err, imagestore.ErrNotFound) {
			t.Errorf("%s: Open err = %v", name, err)
		}
		if _, err := e.s.Read(ctx, gid, hash); !errors.Is(err, imagestore.ErrNotFound) {
			t.Errorf("%s: Read err = %v", name, err)
		}
	}
	notFound("other group", other.ID, a.Hash)
	notFound("file gone", g.ID, missing.Hash)
	notFound("bad hash", g.ID, "../../etc/passwd")
	e.clk.now = exp
	notFound("expired trace ref", g.ID, b.Hash)
}

func TestCheckDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "images")
	if err := imagestore.CheckDir(dir, true); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("dir not created: %v", err)
	}
	if n := countFiles(t, dir); n != 0 {
		t.Fatalf("probe left behind: %d files", n)
	}

	if err := imagestore.CheckDir(filepath.Join(root, "absent"), false); err == nil {
		t.Error("http role with missing dir: want error")
	}

	blocker := filepath.Join(root, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := imagestore.CheckDir(filepath.Join(blocker, "images"), true); err == nil {
		t.Error("worker role with unusable dir: want error")
	}

	ro := filepath.Join(root, "ro")
	if err := os.Mkdir(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	if err := imagestore.CheckDir(ro, false); err != nil {
		t.Errorf("http role with read-only dir: %v", err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	if err := imagestore.CheckDir(ro, true); err == nil || !strings.Contains(err.Error(), ro) {
		t.Errorf("worker role with read-only dir: err = %v", err)
	}
}

func TestJob(t *testing.T) {
	e := setup(t)
	j := e.s.Job()
	if j.Name != "image-cleanup" || j.Every != time.Hour || j.Run == nil {
		t.Fatalf("job %+v", j)
	}
}

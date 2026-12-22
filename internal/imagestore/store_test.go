package imagestore_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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

type keyed struct {
	key string
	im  imaging.Image
}

func img(key, body string) keyed {
	return keyed{key, imaging.Image{PNG: []byte(body), Width: 4, Height: 3}}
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

func filePath(dir, key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(dir, fmt.Sprintf("%02x", sum[0]), key+".png")
}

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
	a := img("AQADa", "png-a")
	if err := e.s.Put(ctx, a.key, a.im, false); err != nil {
		t.Fatal(err)
	}
	e.clk.now = e.clk.now.Add(48 * time.Hour)
	if err := e.s.Put(ctx, a.key, a.im, false); err != nil {
		t.Fatal(err)
	}
	if n := countFiles(t, e.dir); n != 1 {
		t.Fatalf("files = %d, want 1", n)
	}
	b, err := os.ReadFile(filePath(e.dir, a.key))
	if err != nil || string(b) != "png-a" {
		t.Fatalf("file %q, %v", b, err)
	}
	var rows []store.PoolImage
	if err := e.db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != a.key || rows[0].Paired || !rows[0].PutAt.Equal(e.clk.now) || rows[0].Bytes != 5 || rows[0].Width != 4 || rows[0].Height != 3 {
		t.Fatalf("rows %+v", rows)
	}
	if err := os.Remove(filePath(e.dir, a.key)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Put(ctx, a.key, a.im, true); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filePath(e.dir, a.key)); err != nil || string(b) != "png-a" {
		t.Fatalf("file after removal %q, %v", b, err)
	}
	if row, err := store.GetPoolImage(ctx, e.db, a.key); err != nil || !row.Paired {
		t.Fatalf("row %+v, %v", row, err)
	}
}

func TestPutInvalidKey(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	for _, key := range []string{"", "upload:0", "../x", strings.Repeat("a", 71)} {
		if err := e.s.Put(ctx, key, img("", "x").im, false); err == nil {
			t.Errorf("Put(%q): want error", key)
		}
	}
	var n int64
	if err := e.db.Model(&store.PoolImage{}).Count(&n).Error; err != nil || n != 0 || countFiles(t, e.dir) != 0 {
		t.Fatalf("rows %d files %d, %v", n, countFiles(t, e.dir), err)
	}
}

func TestOpen(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	g := newGroup(t, e.db, -100)
	other := newGroup(t, e.db, -200)
	a, b, weak, missing := img("AQADa", "png-a"), img("AQADA", "png-b"), img("AQADw-first", "png-w"), img("AQADm", "png-c")
	for _, im := range []keyed{a, b, weak, missing} {
		if err := e.s.Put(ctx, im.key, im.im, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filePath(e.dir, missing.key)); err != nil {
		t.Fatal(err)
	}
	rid := newRecord(t, e.db, g.ID)
	exp := e.clk.now.Add(24 * time.Hour)
	if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{
		{GroupID: g.ID, Key: a.key, Strong: true, RecordID: &rid},
		{GroupID: g.ID, Key: b.key, Strong: true, ExpiresAt: &exp},
		{GroupID: g.ID, Key: weak.key, RecordID: &rid},
		{GroupID: g.ID, Key: missing.key, Strong: true, RecordID: &rid},
	}); err != nil {
		t.Fatal(err)
	}

	rc, n, err := e.s.Open(ctx, g.ID, a.key)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	if string(body) != "png-a" || n != 5 {
		t.Fatalf("open %q %d", body, n)
	}
	if got, err := e.s.Read(ctx, g.ID, b.key); err != nil || string(got) != "png-b" {
		t.Fatalf("read %q, %v", got, err)
	}
	if got, err := e.s.Read(ctx, g.ID, weak.key); err != nil || string(got) != "png-w" {
		t.Fatalf("read by weak ref %q, %v", got, err)
	}

	notFound := func(name string, gid int64, key string) {
		t.Helper()
		if _, _, err := e.s.Open(ctx, gid, key); !errors.Is(err, imagestore.ErrNotFound) {
			t.Errorf("%s: Open err = %v", name, err)
		}
		if _, err := e.s.Read(ctx, gid, key); !errors.Is(err, imagestore.ErrNotFound) {
			t.Errorf("%s: Read err = %v", name, err)
		}
	}
	notFound("other group", other.ID, a.key)
	notFound("other group, weak", other.ID, weak.key)
	notFound("file gone", g.ID, missing.key)
	notFound("bad key", g.ID, "../../etc/passwd")
	e.clk.now = exp
	notFound("expired trace ref", g.ID, b.key)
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

package imagestore_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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

func TestCheckDirCase(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "images")
	var asked []string
	fold := func(name string) (os.FileInfo, error) {
		asked = append(asked, name)
		es, err := os.ReadDir(filepath.Dir(name))
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if strings.EqualFold(e.Name(), filepath.Base(name)) {
				return e.Info()
			}
		}
		return nil, os.ErrNotExist
	}
	t.Cleanup(imagestore.SetProbeStat(fold))
	err := imagestore.CheckDir(dir, true)
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "case-insensitive") {
		t.Errorf("case-insensitive dir: err = %v", err)
	}
	if len(asked) != 1 || filepath.Dir(asked[0]) != dir || filepath.Base(asked[0]) != strings.ToUpper(filepath.Base(asked[0])) {
		t.Errorf("looked up %v, want one upper-case name in %s", asked, dir)
	}
	if n := countFiles(t, dir); n != 0 {
		t.Errorf("probe left behind: %d files", n)
	}
	asked = nil
	if err := imagestore.CheckDir(dir, false); err != nil || len(asked) != 0 {
		t.Errorf("http role: err = %v, looked up %v", err, asked)
	}
}

func TestJob(t *testing.T) {
	e := setup(t)
	j := e.s.Job()
	if j.Name != "image-cleanup" || j.Every != time.Hour || j.Run == nil {
		t.Fatalf("job %+v", j)
	}
}

func (e env) put(t *testing.T, ims ...keyed) {
	t.Helper()
	for _, im := range ims {
		if err := e.s.Put(context.Background(), im.key, im.im, false); err != nil {
			t.Fatal(err)
		}
	}
}

func (e env) lookup(t *testing.T, uid string, frames, repair bool, want ...string) {
	t.Helper()
	imgs, oversize := e.s.Lookup(context.Background(), uid, frames, repair)
	if oversize {
		t.Errorf("%s: oversize", uid)
	}
	var got []string
	for _, im := range imgs {
		if im.Width != 4 || im.Height != 3 {
			t.Errorf("%s: size %dx%d", uid, im.Width, im.Height)
		}
		got = append(got, string(im.PNG))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: images %q, want %q", uid, got, want)
	}
}

func TestLookupStatic(t *testing.T) {
	e := setup(t)
	e.put(t, img("AQADa", "png-a"))
	e.lookup(t, "AQADa", false, true, "png-a")
	e.lookup(t, "AQADA", false, true)
	e.lookup(t, "AQADa", true, true)
	for _, uid := range []string{"", "upload:0", "../x", strings.Repeat("a", 65)} {
		e.lookup(t, uid, false, true)
	}
}

func TestLookupGIF(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.put(t, img("one-first", "1f"), img("two-last", "2l"), img("nofile-last", "3l"))
	for _, im := range []keyed{img("two-first", "2f"), img("norow-first", "4f"), img("nofile-first", "3f")} {
		if err := e.s.Put(ctx, im.key, im.im, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filePath(e.dir, "nofile-last")); err != nil {
		t.Fatal(err)
	}
	e.lookup(t, "one", true, true, "1f")
	e.lookup(t, "two", true, true, "2f", "2l")
	e.lookup(t, "norow", true, true)
	e.lookup(t, "nofile", true, true)
	e.lookup(t, "absent", true, true)
}

func TestLookupRepair(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		age    time.Duration
		repair bool
		kept   bool
	}{
		{"old", time.Hour + time.Second, true, false},
		{"recent", time.Hour - time.Second, true, true},
		{"old, no repair", time.Hour + time.Second, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			g := newGroup(t, e.db, -100)
			e.put(t, img("AQADa", "png-a"))
			exp := e.clk.now.Add(24 * time.Hour)
			if err := store.InsertImageRefs(ctx, e.db, []store.ImageRef{
				{GroupID: g.ID, Key: "AQADa", ExpiresAt: &exp},
				{GroupID: g.ID, Key: "AQADa", Strong: true, ExpiresAt: &exp},
			}); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filePath(e.dir, "AQADa")); err != nil {
				t.Fatal(err)
			}
			e.clk.now = e.clk.now.Add(c.age)
			e.lookup(t, "AQADa", false, c.repair)
			_, err := store.GetPoolImage(ctx, e.db, "AQADa")
			if c.kept && err != nil || !c.kept && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("row: %v", err)
			}
			var weak, strong int64
			e.db.Model(&store.ImageRef{}).Where("NOT strong").Count(&weak)
			e.db.Model(&store.ImageRef{}).Where("strong").Count(&strong)
			if (weak == 1) != c.kept || strong != 1 {
				t.Errorf("weak refs %d strong refs %d", weak, strong)
			}
		})
	}
}

func TestLookupUnreadableDir(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.put(t, img("AQADa", "png-a"))
	if err := os.RemoveAll(e.dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.clk.now = e.clk.now.Add(2 * time.Hour)
	e.lookup(t, "AQADa", false, true)
	if _, err := store.GetPoolImage(ctx, e.db, "AQADa"); err != nil {
		t.Errorf("row: %v", err)
	}
}

func TestLookupOversize(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.put(t, img("both", "png"))
	for _, uid := range []string{"both", "marked", "gif"} {
		if err := e.s.MarkOversize(ctx, uid); err != nil {
			t.Fatal(err)
		}
	}
	check := func(uid string, frames, want bool) {
		t.Helper()
		imgs, oversize := e.s.Lookup(ctx, uid, frames, true)
		if len(imgs) != 0 || oversize != want {
			t.Errorf("%s: %d images, oversize %v, want %v", uid, len(imgs), oversize, want)
		}
	}
	e.lookup(t, "both", false, true, "png")
	check("marked", false, true)
	check("gif", true, true)
	check("absent", false, false)
	e.clk.now = e.clk.now.Add(imagestore.OversizeTTL - time.Second)
	check("marked", false, true)
	e.clk.now = e.clk.now.Add(time.Second)
	check("marked", false, false)
}

func TestMarkOversize(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	for _, uid := range []string{"", "upload:0", strings.Repeat("a", 65)} {
		if err := e.s.MarkOversize(ctx, uid); err != nil {
			t.Errorf("%q: %v", uid, err)
		}
	}
	var rows []store.OversizeMark
	if err := e.db.Find(&rows).Error; err != nil || len(rows) != 0 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	if err := e.s.MarkOversize(ctx, "AQADa"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Find(&rows).Error; err != nil || len(rows) != 1 || !rows[0].ExpiresAt.Equal(e.clk.now.Add(7*24*time.Hour)) {
		t.Fatalf("rows %+v, %v", rows, err)
	}
}

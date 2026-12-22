package exportpack

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type fakeImages struct {
	db   *gorm.DB
	data map[string][]byte
	fail map[string]error
}

func (f *fakeImages) Open(ctx context.Context, groupID int64, key string) (io.ReadCloser, int64, error) {
	var n int64
	if err := f.db.WithContext(ctx).Model(&store.Group{}).Count(&n).Error; err != nil {
		return nil, 0, err
	}
	if err, ok := f.fail[key]; ok {
		return nil, 0, err
	}
	b, ok := f.data[key]
	if !ok {
		return nil, 0, store.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

var packedAt = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

type buildEnv struct {
	db      *gorm.DB
	group   store.Group
	version store.BlueprintVersion
	imgs    *fakeImages
	dir     string
}

func newBuildEnv(t *testing.T) *buildEnv {
	t.Helper()
	db, g := questionsDB(t)
	return &buildEnv{db: db, group: g, version: saveVersion(t, db, g.ID, 1, nil), dir: t.TempDir(),
		imgs: &fakeImages{db: db, data: map[string][]byte{}, fail: map[string]error{}}}
}

func (e *buildEnv) addRaw(t *testing.T, trace string, event string) int64 {
	t.Helper()
	r := store.ExecutionRecord{CreatedAt: packedAt.Add(-time.Hour), GroupID: e.group.ID, BlueprintID: 7, BlueprintName: "bp",
		VersionID: e.version.ID, Event: event, Trigger: "auto", TaskID: "task", Summary: "{}", Trace: trace}
	if err := store.InsertRecord(context.Background(), e.db, &r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func (e *buildEnv) add(t *testing.T, tr records.Trace) int64 {
	t.Helper()
	tr.V = records.TraceVersion
	tr.GroupID, tr.VersionID = e.group.ID, e.version.ID
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	return e.addRaw(t, string(b), tr.Event)
}

func (e *buildEnv) input(t *testing.T, mode string, n int) Input {
	t.Helper()
	maxID, err := store.MaxRecordID(context.Background(), e.db, e.group.ID)
	if err != nil {
		t.Fatal(err)
	}
	return Input{ExportID: 9, Attempt: 1, Group: e.group, MaxRecordID: maxID, LimitMode: mode, LimitN: n,
		SubmittedAt: packedAt.Add(-time.Minute), MaxBytes: 1 << 30, TempDir: e.dir}
}

func (e *buildEnv) build(ctx context.Context, in Input, progress func(Progress)) (*Artifact, error) {
	return Build(ctx, Deps{DB: e.db, Images: e.imgs, Clock: func() time.Time { return packedAt }}, in, progress)
}

func (e *buildEnv) mustBuild(t *testing.T, in Input) (*Artifact, pack) {
	t.Helper()
	art, err := e.build(context.Background(), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(e.dir)
	if len(entries) != 1 {
		t.Fatalf("temp dir after success: %v", entries)
	}
	return art, readPack(t, art.Path)
}

func (e *buildEnv) assertEmptyDir(t *testing.T) {
	t.Helper()
	if entries, _ := os.ReadDir(e.dir); len(entries) != 0 {
		t.Fatalf("temp dir not empty: %v", entries)
	}
}

type pack struct {
	files    []*zip.File
	names    []string
	lines    []map[string]any
	manifest map[string]any
	doc      string
}

func readPack(t *testing.T, path string) pack {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { zr.Close() })
	var p pack
	var doc strings.Builder
	for _, f := range zr.File {
		p.files = append(p.files, f)
		p.names = append(p.names, f.Name)
		doc.WriteString(f.Name + "\n")
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		switch f.Name {
		case "records.jsonl":
			doc.Write(b)
			if len(b) > 0 && b[len(b)-1] != '\n' {
				t.Fatal("records.jsonl does not end with a newline")
			}
			sc := bufio.NewScanner(bytes.NewReader(b))
			sc.Buffer(nil, 1<<24)
			for sc.Scan() {
				var m map[string]any
				if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
					t.Fatal(err)
				}
				p.lines = append(p.lines, m)
			}
		case "manifest.json":
			doc.Write(b)
			if err := json.Unmarshal(b, &p.manifest); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.doc = doc.String()
	return p
}

func (p pack) ids() []int64 {
	var out []int64
	for _, l := range p.lines {
		out = append(out, int64(l["id"].(float64)))
	}
	return out
}

func imageTrace(name string, keys ...string) records.Trace {
	tr := messageTrace(material.Person{ID: 4242, Name: name, Username: sp("bob")}, "hi "+name)
	for i, k := range keys {
		k := k
		tr.Images = append(tr.Images, records.ImageEntry{ID: "im" + string(rune('a'+i)), Kind: "photo", Owner: "message", Key: &k, FileID: "fid_" + k, FileUniqueID: k, Status: "ok"})
	}
	return tr
}

func TestBuildPack(t *testing.T) {
	e := newBuildEnv(t)
	e.imgs.data["AQADk1"] = []byte("png-one")
	e.imgs.data["AQADk3"] = []byte("png-three")
	id1 := e.add(t, imageTrace("one", "AQADk1"))
	id2 := e.add(t, imageTrace("two", "AQADk1", "AQADgone", "AQADk3"))
	id3 := e.add(t, imageTrace("three"))
	in := e.input(t, "all", 0)
	in.WithImages = true
	bp := int64(7)
	in.Filter = store.RecordFilter{BlueprintID: &bp, Event: "message"}
	art, p := e.mustBuild(t, in)

	if !slices.Equal(p.names, []string{"images/AQADk1.png", "images/AQADk3.png", "records.jsonl", "manifest.json"}) {
		t.Fatalf("entries %v", p.names)
	}
	for _, f := range p.files {
		want := uint16(zip.Deflate)
		if strings.HasPrefix(f.Name, "images/") {
			want = zip.Store
		}
		if f.Method != want || !f.Modified.Equal(packedAt) {
			t.Errorf("%s: method %d modified %v", f.Name, f.Method, f.Modified)
		}
	}
	if !slices.Equal(p.ids(), []int64{id1, id2, id3}) {
		t.Fatalf("ids %v", p.ids())
	}
	for _, l := range p.lines {
		if got := keysOf(l); !slices.Equal(got, []string{"blueprint", "created_at", "edited", "event", "id", "images", "labels", "trace"}) {
			t.Fatalf("keys %v", got)
		}
	}
	if got := anyStrings(p.lines[0]["images"]); !slices.Equal(got, []string{"images/AQADk1.png"}) {
		t.Errorf("line 1 images %v", got)
	}
	if got := anyStrings(p.lines[1]["images"]); !slices.Equal(got, []string{"images/AQADk1.png", "images/AQADk3.png"}) {
		t.Errorf("line 2 images %v", got)
	}
	if got, ok := p.lines[2]["images"].([]any); !ok || len(got) != 0 {
		t.Errorf("line 3 images %v", p.lines[2]["images"])
	}
	entries := p.lines[1]["trace"].(map[string]any)["images"].([]any)
	files := []any{}
	for _, en := range entries {
		files = append(files, en.(map[string]any)["file"])
	}
	if files[0] != "images/AQADk1.png" || files[1] != nil || files[2] != "images/AQADk3.png" {
		t.Errorf("entry files %v", files)
	}
	if art.Records != 3 || art.Images != 2 || art.SkippedImages != 1 || art.SkippedRecords != 0 || art.Path == "" {
		t.Errorf("artifact %+v", art)
	}
	if fi, err := os.Stat(art.Path); err != nil || fi.Size() != art.Size {
		t.Errorf("size %d vs %v", art.Size, fi)
	}
	want := map[string]any{
		"format": "rulegram.record-export", "format_version": 1.0,
		"group":                 map[string]any{"id": float64(e.group.ID), "title": e.group.Title, "username": nil},
		"filter":                map[string]any{"blueprint_id": 7.0, "event": "message"},
		"limit":                 map[string]any{"mode": "all", "n": 0.0},
		"with_images":           true,
		"redaction":             nil,
		"ids_are_dataset_local": false,
		"submitted_at":          in.SubmittedAt.Format(time.RFC3339),
		"packed_at":             packedAt.Format(time.RFC3339),
		"records":               3.0, "skipped_records": 0.0, "images": 2.0, "skipped_images": 1.0,
	}
	if got, _ := json.Marshal(p.manifest); string(got) != mustJSON(want) {
		t.Errorf("manifest\n got %s\nwant %s", got, mustJSON(want))
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestBuildManifestRedacted(t *testing.T) {
	e := newBuildEnv(t)
	e.imgs.data["AQADk1"] = []byte("png")
	tr := imageTrace("one", "AQADk1")
	tr.Snapshot.Chat.Username = sp("thegroup")
	e.add(t, tr)
	since, until := packedAt.Add(-48*time.Hour), packedAt
	for _, opts := range [][]string{{"group"}, {"names"}, {}} {
		in := e.input(t, "newest", 5)
		in.WithImages = true
		in.Redaction = &opts
		in.Filter = store.RecordFilter{Labels: []string{"ad", "spam"}, Since: &since, Until: &until}
		e.addLabels(t, "ad")
		_, p := e.mustBuild(t, in)
		os.Remove(e.dir + "/" + TempBase(9, 1) + ".zip")
		group := map[string]any{"id": float64(e.group.ID), "title": e.group.Title, "username": "thegroup"}
		if slices.Contains(opts, "group") {
			group = map[string]any{"id": 1.0, "title": "group_1", "username": nil}
		}
		want := map[string]any{
			"format": "rulegram.record-export", "format_version": 1.0, "group": group,
			"filter":                map[string]any{"labels": []any{"ad", "spam"}, "since": since.Format(time.RFC3339), "until": until.Format(time.RFC3339)},
			"limit":                 map[string]any{"mode": "newest", "n": 5.0},
			"with_images":           true,
			"redaction":             toAnySlice(opts),
			"ids_are_dataset_local": slices.Contains(opts, "group"),
			"submitted_at":          in.SubmittedAt.Format(time.RFC3339),
			"packed_at":             packedAt.Format(time.RFC3339),
			"records":               1.0, "skipped_records": 0.0, "images": 1.0, "skipped_images": 0.0,
		}
		if got, _ := json.Marshal(p.manifest); string(got) != mustJSON(want) {
			t.Errorf("%v manifest\n got %s\nwant %s", opts, got, mustJSON(want))
		}
		if !slices.Contains(p.names, "images/000001.png") || strings.Contains(p.doc, "AQADk1") || strings.Contains(p.doc, "fid_") {
			t.Errorf("%v: image not renamed or key leaked: %v", opts, p.names)
		}
	}
}

func toAnySlice(ss []string) []any {
	out := []any{}
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

func (e *buildEnv) addLabels(t *testing.T, label string) {
	t.Helper()
	var ids []int64
	e.db.Model(&store.ExecutionRecord{}).Where("group_id = ?", e.group.ID).Pluck("id", &ids)
	for _, id := range ids {
		var n int64
		e.db.Model(&store.ExecutionRecordLabel{}).Where("record_id = ?", id).Count(&n)
		if n == 0 {
			if err := store.InsertRecordLabels(context.Background(), e.db, id, e.group.ID, []string{label}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestBuildLimits(t *testing.T) {
	old := pageSize
	pageSize = 2
	t.Cleanup(func() { pageSize = old })
	e := newBuildEnv(t)
	var ids []int64
	for i := range 5 {
		ids = append(ids, e.add(t, imageTrace("p"+string(rune('a'+i)))))
	}
	cases := []struct {
		mode string
		n    int
		want []int64
	}{
		{"all", 0, ids},
		{"newest", 5, ids}, {"newest", 3, ids[2:]}, {"newest", 8, ids},
		{"oldest", 5, ids}, {"oldest", 3, ids[:3]}, {"oldest", 8, ids},
	}
	for _, c := range cases {
		art, p := e.mustBuild(t, e.input(t, c.mode, c.n))
		os.Remove(art.Path)
		if !slices.Equal(p.ids(), c.want) || art.Records != len(c.want) || p.manifest["records"] != float64(len(c.want)) {
			t.Errorf("%s %d: %v (records %d), want %v", c.mode, c.n, p.ids(), art.Records, c.want)
		}
	}

	in := map[string]Input{"all": e.input(t, "all", 0), "newest": e.input(t, "newest", 3), "oldest": e.input(t, "oldest", 3)}
	if _, err := store.DeleteRecordsByIDs(context.Background(), e.db, e.group.ID, []int64{ids[1], ids[3]}); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string][]int64{"all": {ids[0], ids[2], ids[4]}, "newest": {ids[0], ids[2], ids[4]}, "oldest": {ids[0], ids[2], ids[4]}} {
		art, p := e.mustBuild(t, in[mode])
		os.Remove(art.Path)
		if !slices.Equal(p.ids(), want) || art.Records != 3 {
			t.Errorf("after delete %s: %v", mode, p.ids())
		}
	}
	extra := e.add(t, imageTrace("late"))
	art, p := e.mustBuild(t, in["newest"])
	os.Remove(art.Path)
	if slices.Contains(p.ids(), extra) {
		t.Error("record newer than MaxRecordID exported")
	}
}

func TestBuildFillsAfterDelete(t *testing.T) {
	e := newBuildEnv(t)
	var ids []int64
	for i := range 6 {
		ids = append(ids, e.add(t, imageTrace("p"+string(rune('a'+i)))))
	}
	newest, oldest := e.input(t, "newest", 3), e.input(t, "oldest", 3)
	if _, err := store.DeleteRecordsByIDs(context.Background(), e.db, e.group.ID, []int64{ids[1], ids[4]}); err != nil {
		t.Fatal(err)
	}
	art, p := e.mustBuild(t, oldest)
	os.Remove(art.Path)
	if !slices.Equal(p.ids(), []int64{ids[0], ids[2], ids[3]}) {
		t.Errorf("oldest: %v", p.ids())
	}
	_, p = e.mustBuild(t, newest)
	if !slices.Equal(p.ids(), []int64{ids[2], ids[3], ids[5]}) {
		t.Errorf("newest: %v", p.ids())
	}
}

func TestBuildNoOpenCursor(t *testing.T) {
	old := pageSize
	pageSize = 2
	t.Cleanup(func() { pageSize = old })
	e := newBuildEnv(t)
	e.imgs.data["AQADk1"] = []byte("png")
	for range 5 {
		e.add(t, imageTrace("p", "AQADk1", "AQADmissing"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	in := e.input(t, "all", 0)
	in.WithImages = true
	calls := 0
	art, err := e.build(ctx, in, func(Progress) {
		calls++
		var n int64
		if err := e.db.WithContext(ctx).Model(&store.ExecutionRecord{}).Count(&n).Error; err != nil {
			t.Errorf("query in progress callback: %v", err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if art.Records != 5 || calls < 3 {
		t.Fatalf("records %d, progress calls %d", art.Records, calls)
	}
}

func TestBuildEmptyAndUnreadable(t *testing.T) {
	e := newBuildEnv(t)
	if _, err := e.build(context.Background(), e.input(t, "all", 0), nil); !errors.Is(err, ErrEmpty) {
		t.Fatalf("no records: %v", err)
	}
	e.assertEmptyDir(t)
	e.add(t, imageTrace("x"))
	in := e.input(t, "newest", 3)
	in.Filter.Event = "member_join"
	if _, err := e.build(context.Background(), in, nil); !errors.Is(err, ErrEmpty) {
		t.Fatalf("no match: %v", err)
	}
	e.assertEmptyDir(t)

	e2 := newBuildEnv(t)
	e2.addRaw(t, "not json", "message")
	e2.addRaw(t, `{"v":1}`, "message")
	if _, err := e2.build(context.Background(), e2.input(t, "all", 0), nil); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("unreadable: %v", err)
	}
	e2.assertEmptyDir(t)
	good := e2.add(t, imageTrace("ok"))
	art, p := e2.mustBuild(t, e2.input(t, "all", 0))
	if art.Records != 1 || art.SkippedRecords != 2 || p.manifest["skipped_records"] != 2.0 || !slices.Equal(p.ids(), []int64{good}) {
		t.Fatalf("partial: %+v %v", art, p.manifest)
	}
}

func TestBuildImageErrors(t *testing.T) {
	e := newBuildEnv(t)
	e.imgs.fail["AQADbad"] = errors.New("disk on fire")
	e.add(t, imageTrace("x", "AQADbad"))
	in := e.input(t, "all", 0)
	in.WithImages = true
	_, err := e.build(context.Background(), in, nil)
	if err == nil || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrEmpty) || errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v", err)
	}
	e.assertEmptyDir(t)

	in.WithImages = false
	art, p := e.mustBuild(t, in)
	if art.Images != 0 || len(p.names) != 2 {
		t.Fatalf("without images: %v", p.names)
	}
}

func TestBuildSizeLimit(t *testing.T) {
	old := pageSize
	pageSize = 2
	t.Cleanup(func() { pageSize = old })
	e := newBuildEnv(t)
	for i := range 20 {
		e.add(t, imageTrace(noise(i, 3000)))
	}
	in := e.input(t, "all", 0)
	in.MaxBytes = 4000
	calls := 0
	_, err := e.build(context.Background(), in, func(Progress) { calls++ })
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if calls > 5 {
		t.Errorf("kept going for %d pages after the limit", calls)
	}
	e.assertEmptyDir(t)

	e2 := newBuildEnv(t)
	e2.imgs.data["AQADbig"] = bytes.Repeat([]byte{7}, 10000)
	e2.add(t, imageTrace("x", "AQADbig"))
	in = e2.input(t, "all", 0)
	in.WithImages, in.MaxBytes = true, 5000
	if _, err := e2.build(context.Background(), in, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("big image: %v", err)
	}
	e2.assertEmptyDir(t)
}

func TestBuildIDLimit(t *testing.T) {
	old := maxIDs
	maxIDs = 3
	t.Cleanup(func() { maxIDs = old })
	e := newBuildEnv(t)
	for i := range 5 {
		e.add(t, messageTrace(material.Person{ID: int64(100 + i), Name: "P"}, "x"))
	}
	in := e.input(t, "all", 0)
	in.Redaction = &[]string{"user_ids"}
	if _, err := e.build(context.Background(), in, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	e.assertEmptyDir(t)
}

func TestBuildCancel(t *testing.T) {
	old := pageSize
	pageSize = 1
	t.Cleanup(func() { pageSize = old })
	e := newBuildEnv(t)
	for range 4 {
		e.add(t, imageTrace("x"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err := e.build(ctx, e.input(t, "all", 0), func(Progress) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	e.assertEmptyDir(t)
}

func TestBuildGroupUsernameFromLatestRecord(t *testing.T) {
	e := newBuildEnv(t)
	old := imageTrace("a")
	old.Snapshot.Chat.Username = sp("oldname")
	e.add(t, old)
	cur := imageTrace("b")
	cur.Snapshot.Chat.Username = sp("newname")
	in := e.input(t, "all", 0)
	e.add(t, cur)
	in.Filter.Event = "message"
	in.Redaction = &[]string{"group"}
	_, p := e.mustBuild(t, in)
	if p.manifest["group"].(map[string]any)["username"] != nil {
		t.Fatal("redacted group username")
	}
	os.Remove(e.dir + "/" + TempBase(9, 1) + ".zip")
	in.Redaction = nil
	_, p = e.mustBuild(t, in)
	if got := p.manifest["group"].(map[string]any)["username"]; got != "newname" {
		t.Fatalf("username = %v", got)
	}
}

func fixtureEnv(t *testing.T) (*buildEnv, fixture) {
	t.Helper()
	fx := newFixture(t)
	db, g := questionsDB(t)
	gb, _ := json.Marshal(fx.Graph)
	v := store.BlueprintVersion{BlueprintID: 7, GroupID: g.ID, Version: 1, Graph: string(gb), SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	e := &buildEnv{db: db, group: g, version: v, dir: t.TempDir(), imgs: &fakeImages{db: db, data: map[string][]byte{"AQADpic": []byte("png"), "AQADavatar": []byte("ava")}, fail: map[string]error{}}}
	pic, ava := "AQADpic", "AQADavatar"
	fx.Trace.Images = append(fx.Trace.Images,
		records.ImageEntry{ID: "ok_pic", Kind: "photo", Owner: "message", FileID: "fid_pic", FileUniqueID: pic, Key: &pic, Status: "ok"},
		records.ImageEntry{ID: "ok_ava", Kind: "sender_avatar", Owner: "sender", FileID: "fid_ava", FileUniqueID: ava, Key: &ava, Status: "ok"})
	var marks []mark
	for _, m := range fx.Marks {
		if m.Path != "v" && m.Path != "version_id" && m.Path != "group_id" {
			marks = append(marks, m)
		}
	}
	fx.Marks = marks
	e.add(t, fx.Trace)
	return e, fx
}

func buildFixture(t *testing.T, opts []string) (pack, *buildEnv) {
	t.Helper()
	e, _ := fixtureEnv(t)
	in := e.input(t, "all", 0)
	in.WithImages = true
	if opts != nil {
		in.Redaction = &opts
	}
	_, p := e.mustBuild(t, in)
	return p, e
}

func TestBuildWholePackLeak(t *testing.T) {
	_, fx := fixtureEnv(t)
	p, _ := buildFixture(t, nil)
	checkMarks(t, fx, p.doc, func(string) bool { return false })
	if !slices.Contains(p.names, "images/AQADpic.png") || !slices.Contains(p.names, "images/AQADavatar.png") {
		t.Fatalf("images %v", p.names)
	}
	for _, opt := range allOptions {
		t.Run(opt, func(t *testing.T) {
			p, _ := buildFixture(t, []string{opt})
			checkMarks(t, fx, p.doc, func(o string) bool { return o == opt || o == "*" })
			noImageIDs(t, p)
		})
	}
	p, _ = buildFixture(t, allOptions)
	checkMarks(t, fx, p.doc, func(o string) bool { return o != "" })
	noImageIDs(t, p)
	p, _ = buildFixture(t, []string{})
	checkMarks(t, fx, p.doc, func(o string) bool { return o == "*" })
	noImageIDs(t, p)
	if !slices.Equal(p.names[:2], []string{"images/000001.png", "images/000002.png"}) {
		t.Fatalf("names %v", p.names)
	}
}

func noImageIDs(t *testing.T, p pack) {
	t.Helper()
	for _, s := range []string{"AQADpic", "AQADavatar", "fid_pic", "fid_ava"} {
		if strings.Contains(p.doc, s) {
			t.Errorf("%s in redacted pack", s)
		}
	}
}

func TestBuildProfilesDropsAvatarImage(t *testing.T) {
	p, _ := buildFixture(t, []string{"profiles"})
	if len(p.names) != 3 || p.names[0] != "images/000001.png" || p.manifest["images"] != 1.0 {
		t.Fatalf("names %v manifest %v", p.names, p.manifest["images"])
	}
	if strings.Contains(p.doc, "ok_ava") {
		t.Fatal("avatar entry present")
	}
}

func noise(seed, n int) string {
	var b strings.Builder
	h := sha256.Sum256([]byte{byte(seed)})
	for b.Len() < n {
		b.WriteString(hex.EncodeToString(h[:]))
		h = sha256.Sum256(h[:])
	}
	return b.String()
}

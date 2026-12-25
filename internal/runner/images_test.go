package runner

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"maps"
	"regexp"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type imgTG struct {
	files     map[string][]byte
	status    map[string]telegram.FileStatus
	avatars   map[int64]string
	downloads []string
}

func (f *imgTG) GetUserProfile(_ context.Context, id int64) (telegram.Profile, string, error) {
	p := telegram.Profile{ID: id, Type: "private"}
	if uid, ok := f.avatars[id]; ok {
		p.Photo = telegram.ProfilePhoto{BigFileID: "F" + uid, BigFileUniqueID: uid}
	}
	return p, telegram.ProfileOK, nil
}

func (f *imgTG) DownloadFile(_ context.Context, file material.File, _ int64) ([]byte, telegram.FileStatus, error) {
	f.downloads = append(f.downloads, file.FileUniqueID)
	if st, ok := f.status[file.FileUniqueID]; ok {
		return nil, st, nil
	}
	b, ok := f.files[file.FileUniqueID]
	if !ok {
		return nil, telegram.FileUnavailable, nil
	}
	return b, telegram.FileOK, nil
}

type acceptLLM struct {
	allow bool
	asked []llmupstreams.LLMUpstreamRef
}

func (a *acceptLLM) Invoke(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return llmupstreams.InvokeResult{}, nil
}

func (a *acceptLLM) AcceptsImages(_ context.Context, _ int64, ref llmupstreams.LLMUpstreamRef) (bool, error) {
	a.asked = append(a.asked, ref)
	return a.allow, nil
}

func testPNG(t *testing.T, w, h int, c uint8) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = c
	}
	m.Set(0, 0, color.RGBA{1, 2, 3, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type imgFixture struct {
	r   *Runner
	tg  *imgTG
	llm *acceptLLM
}

func newImgFixture(t *testing.T, allow bool, refs ...string) *imgFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	tg := &imgTG{files: map[string][]byte{"up": testPNG(t, 800, 600, 200), "uav": testPNG(t, 64, 64, 90)},
		status: map[string]telegram.FileStatus{}, avatars: map[int64]string{9: "uav"}}
	ps := profiles.New(profiles.Options{DB: testdb.Open(t), KV: kv.NewStore(rc), Fetchers: map[profiles.Kind]profiles.Fetcher{
		profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{7001, tg}},
	}})
	llm := &acceptLLM{allow: allow}
	o := Options{Enrich: enrich.New(enrich.Options{Profiles: ps, Bots: onlyBot[enrich.Downloader]{7001, tg}}), LLMUpstreams: llm}
	if len(refs) > 0 {
		i := 0
		o.ImageRef = func() string {
			r := refs[i%len(refs)]
			i++
			return r
		}
	}
	return &imgFixture{r: New(o), tg: tg, llm: llm}
}

func (f *imgFixture) env(task *taskState, src nodes.EventSourceConfig, id int64) (*env, *records.Trace) {
	tr := &records.Trace{ID: fmt.Sprintf("t1-%d", id), TaskID: "t1", BlueprintID: id}
	e := envFor(f.r, testGroup(), task, tr)
	e.src = src
	e.snap = refSnap("")
	e.startEnrichment()
	return e, tr
}

func (f *imgFixture) task() *taskState {
	ts := newTaskState()
	ts.session = f.r.o.Enrich.Session(7001, enrich.Limit{})
	ts.grants = allGrants()
	return ts
}

func photoSnap(text string, uids ...string) material.Snapshot {
	s := refSnap(text)
	for _, u := range uids {
		s.Message.Media = append(s.Message.Media, material.Media{Type: "photo",
			Files: []material.File{{Role: material.RoleOriginal, FileID: "F" + u, FileUniqueID: u, Width: 800, Height: 600}}})
	}
	return s
}

var imgSrc = nodes.EventSourceConfig{Event: nodes.EventMessage, Images: true}

var refRE = regexp.MustCompile(`^img_[0-9a-f]{8}$`)

func TestEnrichImagesDisallowed(t *testing.T) {
	f := newImgFixture(t, false)
	e, tr := f.env(f.task(), imgSrc, 5)
	up := llmupstreams.LLMUpstreamRef{Kind: nodes.UpstreamGroup, ID: 3}
	got := e.Enrich(context.Background(), photoSnap("hi", "up"), []string{"message", "sender"}, up)
	if len(f.tg.downloads) != 0 || got.NoImages != nodes.ReasonLLMUpstreamDisallowsImages || len(got.Images) != 0 || got.Extra.Images != nil {
		t.Fatalf("got %+v downloads %v", got, f.tg.downloads)
	}
	if len(f.llm.asked) != 1 || f.llm.asked[0] != up || len(tr.Images) != 0 {
		t.Fatalf("asked %v images %+v", f.llm.asked, tr.Images)
	}
}

func TestEnrichImagesAllowed(t *testing.T) {
	f := newImgFixture(t, true)
	e, tr := f.env(f.task(), imgSrc, 5)
	snap := photoSnap("hi", "up", "gone")
	blocks := []string{"sender", "message"}
	got := e.Enrich(context.Background(), snap, blocks, llmupstreams.LLMUpstreamRef{Kind: nodes.UpstreamGroup, ID: 3})
	if got.NoImages != "" || len(got.Images) != 2 {
		t.Fatalf("got %+v", got)
	}
	mat, err := material.Render(snap, blocks, got.Extra)
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for _, img := range got.Images {
		if !refRE.MatchString(img.Ref) || len(img.PNG) == 0 {
			t.Fatalf("image %q", img.Ref)
		}
		at := strings.Index(string(mat), `"`+img.Ref+`"`)
		if at < 0 || at < last {
			t.Fatalf("ref %s not in order in %s", img.Ref, mat)
		}
		last = at
		id := got.Used[img.Ref]
		found := false
		for _, it := range tr.Images {
			found = found || it.ID == id && it.Status == enrich.StatusImageOK
		}
		if !found {
			t.Fatalf("ref %s -> %q not in %+v", img.Ref, id, tr.Images)
		}
	}
	if len(tr.Images) != 3 {
		t.Fatalf("entries %+v", tr.Images)
	}
	for i, it := range tr.Images {
		if it.ID != fmt.Sprintf("i%d", i+1) {
			t.Fatalf("ids %+v", tr.Images)
		}
		if it.Status == enrich.StatusImageOK {
			if it.Width == nil || it.Height == nil || it.Bytes == nil || it.Key == nil || *it.Key != it.FileUniqueID {
				t.Fatalf("ok entry %+v", it)
			}
			continue
		}
		if it.FileUniqueID != "gone" || it.Width != nil || it.Height != nil || it.Bytes != nil || it.Key != nil {
			t.Fatalf("missing entry %+v", it)
		}
	}
	byKind := map[string]records.ImageEntry{}
	for _, it := range tr.Images {
		byKind[it.Kind+"|"+it.FileUniqueID] = it
	}
	if it := byKind["photo|up"]; it.Owner != "message" || it.Media == nil || *it.Media != 0 || *it.Width != 512 || *it.Height != 384 {
		t.Fatalf("photo %+v", it)
	}
	if it := byKind["sender_avatar|uav"]; it.Owner != "sender" || it.Media != nil {
		t.Fatalf("avatar %+v", it)
	}
}

func TestEnrichImagesOncePerTask(t *testing.T) {
	f := newImgFixture(t, true)
	task := f.task()
	a, ta := f.env(task, imgSrc, 5)
	b, tb := f.env(task, imgSrc, 6)
	snap := photoSnap("hi", "up")
	ga := a.Enrich(context.Background(), snap, []string{"message"}, llmupstreams.LLMUpstreamRef{})
	ga2 := a.Enrich(context.Background(), snap, []string{"message"}, llmupstreams.LLMUpstreamRef{})
	gb := b.Enrich(context.Background(), snap, []string{"message"}, llmupstreams.LLMUpstreamRef{})
	if len(f.tg.downloads) != 1 || len(ga.Images) != 1 || len(ga2.Images) != 1 || len(gb.Images) != 1 {
		t.Fatalf("downloads %v", f.tg.downloads)
	}
	if len(ta.Images) != 1 || len(tb.Images) != 1 || ga.Used[ga.Images[0].Ref] != "i1" || ga2.Used[ga2.Images[0].Ref] != "i1" {
		t.Fatalf("entries %+v %+v", ta.Images, tb.Images)
	}
}

func TestEnrichImagesRefAvoidsMaterial(t *testing.T) {
	f := newImgFixture(t, true, "img_0badc0de", "img_0badc0de", "img_12345678")
	e, _ := f.env(f.task(), imgSrc, 5)
	got := e.Enrich(context.Background(), photoSnap("see img_0badc0de", "up"), []string{"message"}, llmupstreams.LLMUpstreamRef{})
	if len(got.Images) != 1 || got.Images[0].Ref != "img_12345678" {
		t.Fatalf("images %+v", got.Images)
	}
}

func TestEnrichImagesDefaultRef(t *testing.T) {
	f := newImgFixture(t, true)
	e, _ := f.env(f.task(), imgSrc, 5)
	got := e.Enrich(context.Background(), photoSnap("hi", "up"), []string{"message", "sender"}, llmupstreams.LLMUpstreamRef{})
	if len(got.Images) != 2 || got.Images[0].Ref == got.Images[1].Ref {
		t.Fatalf("images %+v", got.Images)
	}
	for _, img := range got.Images {
		if !refRE.MatchString(img.Ref) {
			t.Fatalf("ref %q", img.Ref)
		}
	}
}

func TestEnrichImagesOffAndJoin(t *testing.T) {
	f := newImgFixture(t, true)
	e, tr := f.env(f.task(), nodes.EventSourceConfig{Event: nodes.EventMessage}, 5)
	got := e.Enrich(context.Background(), photoSnap("hi", "up"), []string{"message", "sender"}, llmupstreams.LLMUpstreamRef{})
	if got.Used != nil || got.NoImages != "" || got.Images != nil || len(f.tg.downloads) != 0 || len(f.llm.asked) != 0 || tr.Images != nil {
		t.Fatalf("off %+v", got)
	}
	j, tj := f.env(f.task(), nodes.EventSourceConfig{Event: nodes.EventMemberJoin, Images: true}, 6)
	snap := material.Snapshot{V: material.SchemaVersion, Event: material.EventMemberJoin, Chat: material.Chat{ID: -1001},
		Join: &material.Join{Member: material.Person{ID: 9}, Actor: material.Person{ID: 9}}}
	got = j.Enrich(context.Background(), snap, []string{"member"}, llmupstreams.LLMUpstreamRef{})
	if got.Used != nil || got.Images != nil || len(f.tg.downloads) != 0 || len(f.llm.asked) != 0 || tj.Images != nil {
		t.Fatalf("join %+v", got)
	}
}

func TestEnrichImagesFailuresOnlyWarn(t *testing.T) {
	for _, st := range []string{string(telegram.FileTooLarge), string(telegram.FileFailed), enrich.StatusOverBudget} {
		t.Run(st, func(t *testing.T) {
			f := newImgFixture(t, true)
			task := f.task()
			if st == enrich.StatusOverBudget {
				left, _ := task.session.Downloads().Take()
				task.session.Downloads().Spend(left)
			} else {
				f.tg.status["up"] = telegram.FileStatus(st)
			}
			e, tr := f.env(task, imgSrc, 5)
			got := e.Enrich(context.Background(), photoSnap("hi", "up"), []string{"message"}, llmupstreams.LLMUpstreamRef{})
			if len(got.Images) != 0 || got.Used == nil || got.NoImages != "" || len(tr.Images) != 1 || tr.Images[0].Status != st {
				t.Fatalf("got %+v entries %+v", got, tr.Images)
			}
		})
	}
}

func TestEnrichImagesTooLargeRecorded(t *testing.T) {
	f := newImgFixture(t, true)
	e, tr := f.env(f.task(), imgSrc, 5)
	snap := refSnap("hi")
	snap.Message.Media = []material.Media{
		{Type: "photo", Files: []material.File{{Role: material.RoleOriginal, FileID: "Fbig", FileUniqueID: "big", Width: 2000, Height: 1500, Bytes: 5 << 20}}},
		{Type: "document", MimeType: "image/gif", Files: []material.File{{Role: material.RoleOriginal, FileID: "Fgif", FileUniqueID: "gif", Width: 400, Height: 300, Bytes: 5 << 20}}},
	}
	got := e.Enrich(context.Background(), snap, []string{"message"}, llmupstreams.LLMUpstreamRef{})
	if len(got.Images) != 0 || len(f.tg.downloads) != 0 || len(tr.Images) != 2 {
		t.Fatalf("got %+v entries %+v downloads %v", got, tr.Images, f.tg.downloads)
	}
	want := []struct{ kind, uid string }{{material.KindPhoto, "big"}, {material.KindGIFFirst, "gif"}}
	for i, it := range tr.Images {
		if it.Status != string(telegram.FileTooLarge) || it.Kind != want[i].kind || it.FileUniqueID != want[i].uid ||
			it.Owner != records.ImageOwnerMessage || it.Media == nil || *it.Media != i || it.Width != nil {
			t.Fatalf("entry %d %+v", i, it)
		}
	}
}

func TestEnrichImagesWithoutKey(t *testing.T) {
	f := newImgFixture(t, true)
	f.tg.files["a:b"] = testPNG(t, 40, 30, 200)
	e, tr := f.env(f.task(), imgSrc, 5)
	got := e.Enrich(context.Background(), photoSnap("hi", "a:b"), []string{"message"}, llmupstreams.LLMUpstreamRef{})
	if len(got.Images) != 1 || len(tr.Images) != 1 {
		t.Fatalf("images %+v entries %+v", got.Images, tr.Images)
	}
	if it := tr.Images[0]; it.Status != enrich.StatusImageOK || it.Key != nil || it.Width == nil || *it.Width != 40 || it.Height == nil || *it.Height != 30 || it.Bytes == nil {
		t.Fatalf("entry %+v", it)
	}
}

type pairSink map[string]bool

func (p pairSink) Put(_ context.Context, key string, _ imaging.Image, paired bool) error {
	p[key] = paired
	return nil
}

func TestStoreImagesPaired(t *testing.T) {
	puts := pairSink{}
	r := New(Options{Images: puts})
	tr := &records.Trace{ImageStorage: &records.ImageStorage{Wanted: records.ImageStorageStored, Actual: records.ImageStorageStored}}
	ev := &env{pngs: map[string]*imaging.Image{}}
	sent := &records.DecisionImages{}
	for i, c := range []struct{ uid, kind, status string }{
		{"two", material.KindGIFFirst, enrich.StatusImageOK},
		{"two", material.KindGIFLast, enrich.StatusImageOK},
		{"one", material.KindGIFFirst, enrich.StatusImageOK},
		{"half", material.KindGIFFirst, enrich.StatusImageOK},
		{"half", material.KindGIFLast, "failed"},
		{"photo", material.KindPhoto, enrich.StatusImageOK},
	} {
		it := records.ImageEntry{ID: fmt.Sprintf("i%d", i+1), Kind: c.kind, FileUniqueID: c.uid, Status: c.status}
		if c.status == enrich.StatusImageOK {
			key, _ := material.ImageKey(c.uid, c.kind)
			it.Key = &key
			ev.pngs[it.ID] = &imaging.Image{PNG: []byte("x")}
		}
		tr.Images = append(tr.Images, it)
		sent.Sent = append(sent.Sent, records.SentImage{Image: it.ID})
	}
	tr.Steps = []records.Step{{Decision: &records.DecisionStep{Images: sent}}}
	r.storeImages(tr, ev, slog.Default())
	want := pairSink{"two-first": true, "two-last": false, "one-first": false, "half-first": false, "photo": false}
	if !maps.Equal(puts, want) {
		t.Fatalf("puts %v, want %v", puts, want)
	}
}

type putCounter struct {
	n   map[string]int
	err error
}

func (p *putCounter) Put(_ context.Context, key string, _ imaging.Image, _ bool) error {
	p.n[key]++
	return p.err
}

func TestStoreImagesSameKey(t *testing.T) {
	for _, c := range []struct {
		err  error
		want map[string]bool
	}{
		{nil, map[string]bool{"i1": true, "i2": true, "i3": true, "i4": false}},
		{context.Canceled, map[string]bool{"i1": false, "i2": false, "i3": true, "i4": false}},
	} {
		puts := &putCounter{n: map[string]int{}, err: c.err}
		tr := &records.Trace{ImageStorage: &records.ImageStorage{Wanted: records.ImageStorageStored, Actual: records.ImageStorageStored}}
		ev := &env{pngs: map[string]*imaging.Image{}, pooled: map[string]bool{"i1": true, "i3": true}}
		for id, key := range map[string]string{"i1": "same", "i2": "same", "i3": "unsent", "i4": "dropped"} {
			tr.Images = append(tr.Images, records.ImageEntry{ID: id, Kind: material.KindPhoto, FileUniqueID: key, Key: &key, Status: enrich.StatusImageOK})
			ev.pngs[id] = &imaging.Image{PNG: []byte("x")}
		}
		tr.Steps = []records.Step{{Decision: &records.DecisionStep{Images: &records.DecisionImages{Sent: []records.SentImage{{Image: "i1"}, {Image: "i2"}}}}}}
		New(Options{Images: puts}).storeImages(tr, ev, slog.Default())
		if !maps.Equal(puts.n, map[string]int{"same": 1}) {
			t.Errorf("puts %v", puts.n)
		}
		for _, it := range tr.Images {
			if it.Stored != c.want[it.ID] {
				t.Errorf("put error %v: %s stored %v, want %v", c.err, it.ID, it.Stored, c.want[it.ID])
			}
		}
	}
}

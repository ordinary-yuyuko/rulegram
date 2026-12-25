package enrich

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"slices"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type dlResp struct {
	b    []byte
	st   telegram.FileStatus
	took time.Duration
}

type fakeDL struct {
	fakeTG
	c     *clock
	files map[string]dlResp
	got   []string
}

func (f *fakeDL) DownloadFile(ctx context.Context, file material.File, limit int64) ([]byte, telegram.FileStatus, error) {
	f.got = append(f.got, file.FileUniqueID)
	r, ok := f.files[file.FileUniqueID]
	if !ok {
		return nil, telegram.FileFailed, context.DeadlineExceeded
	}
	f.c.advance(r.took)
	if r.st != telegram.FileOK {
		return nil, r.st, context.Canceled
	}
	return r.b, telegram.FileOK, nil
}

func pngBytes(t *testing.T, c color.Color) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < 16; i++ {
		m.Set(i%4, i/4, c)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gifBytes(t *testing.T, colors ...color.Color) []byte {
	t.Helper()
	g := &gif.GIF{}
	for _, c := range colors {
		p := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White, c})
		for i := range p.Pix {
			p.Pix[i] = 2
		}
		g.Image = append(g.Image, p)
		g.Delay = append(g.Delay, 1)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newImgSession(files map[string]dlResp) (*Session, *fakeDL, *clock) {
	c := newClock()
	dl := &fakeDL{c: c, files: files}
	return New(Options{Bots: downloads{dl}, Clock: c.Now}).Session(7001, Limit{}), dl, c
}

func pick(uid, kind string, frames bool) material.Pick {
	return material.Pick{File: material.File{Role: material.RoleOriginal, FileID: "id-" + uid, FileUniqueID: uid}, Kind: kind, Frames: frames}
}

func TestImageOnceInSession(t *testing.T) {
	s, dl, _ := newImgSession(map[string]dlResp{"a": {b: pngBytes(t, color.White), st: telegram.FileOK}})
	ctx := context.Background()
	r := s.Image(ctx, pick("a", material.KindPhoto, false), nil)
	if len(r) != 1 || r[0].Status != StatusImageOK || r[0].Source != SourceFetched || r[0].Image == nil ||
		r[0].Kind != material.KindPhoto || r[0].FileID != "id-a" || r[0].FileUniqueID != "a" || r[0].Key != "a" {
		t.Fatalf("first = %+v", r)
	}
	r = s.Image(ctx, pick("a", material.KindSenderAvatar, false), nil)
	if len(r) != 1 || r[0].Status != StatusImageOK || r[0].Source != SourceTask || r[0].Image == nil || r[0].Key != "a" {
		t.Fatalf("second = %+v", r)
	}
	if len(dl.got) != 1 {
		t.Fatalf("downloads = %v", dl.got)
	}
}

func TestImageDownloadBudget(t *testing.T) {
	s, dl, _ := newImgSession(map[string]dlResp{
		"a": {b: pngBytes(t, color.White), st: telegram.FileOK, took: 6 * time.Second},
		"b": {b: pngBytes(t, color.Black), st: telegram.FileOK, took: 4 * time.Second},
		"c": {b: pngBytes(t, color.White), st: telegram.FileOK},
	})
	ctx := context.Background()
	for _, uid := range []string{"a", "b"} {
		if r := s.Image(ctx, pick(uid, material.KindPhoto, false), nil); r[0].Status != StatusImageOK {
			t.Fatalf("%s = %+v", uid, r)
		}
	}
	r := s.Image(ctx, pick("c", material.KindPhoto, false), nil)
	if len(r) != 1 || r[0].Status != StatusOverBudget || r[0].Image != nil {
		t.Fatalf("c = %+v", r)
	}
	if len(dl.got) != 2 {
		t.Fatalf("downloads = %v", dl.got)
	}
}

func TestImageGIFFrames(t *testing.T) {
	s, _, _ := newImgSession(map[string]dlResp{
		"two": {b: gifBytes(t, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}), st: telegram.FileOK},
		"one": {b: gifBytes(t, color.RGBA{255, 0, 0, 255}), st: telegram.FileOK},
	})
	ctx := context.Background()
	r := s.Image(ctx, pick("two", material.KindGIFFirst, true), nil)
	if len(r) != 2 || r[0].Kind != material.KindGIFFirst || r[1].Kind != material.KindGIFLast ||
		r[0].Image == nil || r[1].Image == nil || bytes.Equal(r[0].Image.PNG, r[1].Image.PNG) || r[0].Key != "two-first" || r[1].Key != "two-last" {
		t.Fatalf("two = %+v", r)
	}
	r = s.Image(ctx, pick("one", material.KindGIFFirst, true), nil)
	if len(r) != 1 || r[0].Kind != material.KindGIFFirst || r[0].Status != StatusImageOK || r[0].Key != "one-first" {
		t.Fatalf("one = %+v", r)
	}
}

func TestImageInvalidFileUniqueID(t *testing.T) {
	s, dl, _ := newImgSession(map[string]dlResp{"upload:0": {b: pngBytes(t, color.White), st: telegram.FileOK}})
	r := s.Image(context.Background(), pick("upload:0", material.KindPhoto, false), nil)
	if len(r) != 1 || r[0].Status != StatusImageOK || r[0].Source != SourceFetched || r[0].Image == nil || r[0].Key != "" {
		t.Fatalf("result = %+v", r)
	}
	if len(dl.got) != 1 {
		t.Fatalf("downloads = %v", dl.got)
	}
}

func hugeGIF(t *testing.T) []byte {
	t.Helper()
	g := &gif.GIF{}
	for i := 0; i < 1001; i++ {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black}))
		g.Delay = append(g.Delay, 0)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImageGIFFallback(t *testing.T) {
	thumb := &material.Pick{File: material.File{Role: material.RoleThumbnail, FileID: "id-th", FileUniqueID: "th"}, Kind: material.KindThumbnail}
	s, dl, _ := newImgSession(map[string]dlResp{
		"huge": {b: hugeGIF(t), st: telegram.FileOK},
		"big":  {st: telegram.FileTooLarge},
		"th":   {b: pngBytes(t, color.White), st: telegram.FileOK},
	})
	ctx := context.Background()
	for _, uid := range []string{"huge", "big"} {
		r := s.Image(ctx, pick(uid, material.KindGIFFirst, true), thumb)
		if len(r) != 1 || r[0].Kind != material.KindThumbnail || r[0].Status != StatusImageOK || r[0].FileUniqueID != "th" || r[0].Key != "th" {
			t.Fatalf("%s = %+v", uid, r)
		}
	}
	if len(dl.got) != 3 {
		t.Fatalf("downloads = %v", dl.got)
	}
}

func hugePNG(t *testing.T) []byte {
	t.Helper()
	b := pngBytes(t, color.White)
	binary.BigEndian.PutUint32(b[16:], 1<<16)
	binary.BigEndian.PutUint32(b[20:], 1<<16)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

func TestImageStatuses(t *testing.T) {
	huge := hugePNG(t)
	s, _, _ := newImgSession(map[string]dlResp{
		"tl":  {st: telegram.FileTooLarge},
		"un":  {st: telegram.FileUnavailable},
		"fa":  {st: telegram.FileFailed},
		"bad": {b: []byte("not an image"), st: telegram.FileOK},
		"dim": {b: huge, st: telegram.FileOK},
	})
	want := map[string]string{"tl": "too_large", "un": "unavailable", "fa": "failed", "bad": "decode_failed", "dim": "too_large"}
	for uid, st := range want {
		r := s.Image(context.Background(), pick(uid, material.KindPhoto, false), nil)
		if len(r) != 1 || r[0].Status != st || r[0].Image != nil || r[0].Source != SourceFetched || r[0].Key != "" {
			t.Errorf("%s = %+v want %s", uid, r, st)
		}
	}
}

func (f *fakeTG) DownloadFile(context.Context, material.File, int64) ([]byte, telegram.FileStatus, error) {
	return nil, telegram.FileFailed, context.Canceled
}

func (f *fakeLookup) DownloadFile(context.Context, material.File, int64) ([]byte, telegram.FileStatus, error) {
	return nil, telegram.FileFailed, context.Canceled
}

func TestImageFromSeed(t *testing.T) {
	s, dl, _ := newImgSession(map[string]dlResp{"b": {b: pngBytes(t, color.White), st: telegram.FileOK}})
	img := &imaging.Image{}
	last := &imaging.Image{}
	s.Seed(Seed{Images: map[string][]ImageResult{
		"a":        {{Kind: material.KindPhoto, FileID: "id-a", FileUniqueID: "a", Image: img, Status: StatusImageOK}},
		"upload:0": {{Kind: material.KindPhoto, FileUniqueID: "upload:0", Image: img, Status: StatusImageOK}},
		"g": {
			{Kind: material.KindGIFFirst, FileID: "id-g", FileUniqueID: "g", Image: img, Status: StatusImageOK},
			{Kind: material.KindGIFLast, FileID: "id-g", FileUniqueID: "g", Image: last, Status: StatusImageOK},
		},
	}})
	ctx := context.Background()
	gr := s.Image(ctx, pick("g", material.KindGIFFirst, true), nil)
	if len(gr) != 2 || gr[0].Kind != material.KindGIFFirst || gr[0].Image != img || gr[1].Kind != material.KindGIFLast || gr[1].Image != last ||
		gr[0].Source != SourceSample || gr[1].Source != SourceSample {
		t.Fatalf("g = %+v", gr)
	}
	for _, uid := range []string{"a", "upload:0"} {
		r := s.Image(ctx, pick(uid, material.KindPhoto, false), nil)
		if len(r) != 1 || r[0].Source != SourceSample || r[0].Image != img || r[0].Status != StatusImageOK || r[0].FileUniqueID != uid {
			t.Fatalf("%s = %+v", uid, r)
		}
	}
	r := s.Image(ctx, pick("b", material.KindPhoto, false), nil)
	if len(r) != 1 || r[0].Source != SourceFetched {
		t.Fatalf("b = %+v", r)
	}
	if len(dl.got) != 1 || dl.got[0] != "b" {
		t.Fatalf("downloads = %v", dl.got)
	}
}

type poolCall struct {
	uid            string
	frames, repair bool
}

type fakePool struct {
	images   map[string][]imaging.Image
	oversize map[string]bool
	markErr  error
	got      []poolCall
	marked   []string
}

func (p *fakePool) Lookup(_ context.Context, uid string, frames, repair bool) ([]imaging.Image, bool) {
	p.got = append(p.got, poolCall{uid, frames, repair})
	return p.images[uid], p.oversize[uid]
}

func (p *fakePool) MarkOversize(_ context.Context, uid string) error {
	p.marked = append(p.marked, uid)
	return p.markErr
}

func newPoolSession(pool *fakePool, files map[string]dlResp) (*Session, *fakeDL) {
	c := newClock()
	dl := &fakeDL{c: c, files: files}
	return New(Options{Bots: downloads{dl}, Clock: c.Now, Pool: pool}).Session(7001, Limit{}), dl
}

func TestImageFromPool(t *testing.T) {
	pool := &fakePool{images: map[string][]imaging.Image{"a": {{PNG: []byte("png-a"), Width: 4, Height: 3}}}}
	s, dl := newPoolSession(pool, map[string]dlResp{"b": {b: pngBytes(t, color.White), st: telegram.FileOK, took: time.Second}})
	ctx := context.Background()
	before, _ := s.Downloads().Take()
	r := s.Image(ctx, pick("a", material.KindSenderAvatar, false), nil)
	if len(r) != 1 || r[0].Kind != material.KindSenderAvatar || r[0].FileID != "id-a" || r[0].FileUniqueID != "a" || r[0].Key != "a" ||
		r[0].Status != StatusImageOK || r[0].Source != SourcePool || !r[0].Pooled ||
		r[0].Image == nil || string(r[0].Image.PNG) != "png-a" || r[0].Image.Width != 4 || r[0].Image.Height != 3 {
		t.Fatalf("a = %+v", r)
	}
	if left, _ := s.Downloads().Take(); left != before || len(dl.got) != 0 {
		t.Fatalf("budget %v of %v, downloads %v", left, before, dl.got)
	}
	r = s.Image(ctx, pick("b", material.KindPhoto, false), nil)
	if len(r) != 1 || r[0].Source != SourceFetched || r[0].Pooled || r[0].Status != StatusImageOK {
		t.Fatalf("b = %+v", r)
	}
	if want := []poolCall{{"a", false, true}, {"b", false, true}}; !slices.Equal(pool.got, want) {
		t.Fatalf("lookups %+v, want %+v", pool.got, want)
	}
}

func TestImageFromPoolWithoutBudget(t *testing.T) {
	pool := &fakePool{images: map[string][]imaging.Image{"a": {{PNG: []byte("png-a")}}}}
	s, dl := newPoolSession(pool, nil)
	left, _ := s.Downloads().Take()
	s.Downloads().Spend(left)
	ctx := context.Background()
	if r := s.Image(ctx, pick("a", material.KindPhoto, false), nil); len(r) != 1 || r[0].Status != StatusImageOK || !r[0].Pooled {
		t.Fatalf("a = %+v", r)
	}
	if r := s.Image(ctx, pick("b", material.KindPhoto, false), nil); len(r) != 1 || r[0].Status != StatusOverBudget || r[0].Pooled {
		t.Fatalf("b = %+v", r)
	}
	if len(dl.got) != 0 {
		t.Fatalf("downloads = %v", dl.got)
	}
}

func TestImageGIFFromPool(t *testing.T) {
	pool := &fakePool{images: map[string][]imaging.Image{
		"two": {{PNG: []byte("first")}, {PNG: []byte("last")}},
		"one": {{PNG: []byte("only")}},
	}}
	s, dl := newPoolSession(pool, nil)
	ctx := context.Background()
	r := s.Image(ctx, pick("two", material.KindGIFFirst, true), nil)
	if len(r) != 2 || r[0].Kind != material.KindGIFFirst || r[0].Key != "two-first" || string(r[0].Image.PNG) != "first" ||
		r[1].Kind != material.KindGIFLast || r[1].Key != "two-last" || string(r[1].Image.PNG) != "last" || !r[0].Pooled || !r[1].Pooled {
		t.Fatalf("two = %+v", r)
	}
	r = s.Image(ctx, pick("one", material.KindGIFFirst, true), nil)
	if len(r) != 1 || r[0].Kind != material.KindGIFFirst || r[0].Key != "one-first" || string(r[0].Image.PNG) != "only" {
		t.Fatalf("one = %+v", r)
	}
	if want := []poolCall{{"two", true, true}, {"one", true, true}}; !slices.Equal(pool.got, want) || len(dl.got) != 0 {
		t.Fatalf("lookups %+v downloads %v", pool.got, dl.got)
	}
}

func TestImagePoolOrder(t *testing.T) {
	pool := &fakePool{images: map[string][]imaging.Image{"a": {{PNG: []byte("png-a")}}, "seeded": {{PNG: []byte("pool")}}}}
	s, _ := newPoolSession(pool, map[string]dlResp{"b": {b: pngBytes(t, color.White), st: telegram.FileOK}})
	img := &imaging.Image{}
	s.Seed(Seed{Images: map[string][]ImageResult{"seeded": {{Kind: material.KindPhoto, FileUniqueID: "seeded", Image: img, Status: StatusImageOK}}}})
	ctx := context.Background()
	if r := s.Image(ctx, pick("seeded", material.KindPhoto, false), nil); len(r) != 1 || r[0].Source != SourceSample || r[0].Image != img || r[0].Pooled {
		t.Fatalf("seeded = %+v", r)
	}
	if len(pool.got) != 0 {
		t.Fatalf("lookups %+v", pool.got)
	}
	for uid, pooled := range map[string]bool{"a": true, "b": false} {
		first := s.Image(ctx, pick(uid, material.KindPhoto, false), nil)
		second := s.Image(ctx, pick(uid, material.KindPhoto, false), nil)
		if len(first) != 1 || len(second) != 1 || first[0].Pooled != pooled || second[0].Pooled != pooled || second[0].Source != SourceTask {
			t.Fatalf("%s = %+v then %+v", uid, first, second)
		}
	}
	if len(pool.got) != 2 {
		t.Fatalf("lookups %+v", pool.got)
	}
}

func TestImageMarksOversize(t *testing.T) {
	thumb := &material.Pick{File: material.File{Role: material.RoleThumbnail, FileID: "id-th", FileUniqueID: "th"}, Kind: material.KindThumbnail}
	for _, c := range []struct {
		name   string
		resp   dlResp
		frames bool
		fb     material.Fallback
		status string
		uid    string
	}{
		{"download, static", dlResp{st: telegram.FileTooLarge}, false, nil, "too_large", "x"},
		{"download, gif", dlResp{st: telegram.FileTooLarge}, true, nil, "too_large", "x"},
		{"download, gif with thumbnail", dlResp{st: telegram.FileTooLarge}, true, thumb, StatusImageOK, "th"},
		{"processing, static", dlResp{b: hugePNG(t), st: telegram.FileOK}, false, nil, "too_large", "x"},
		{"processing, gif", dlResp{b: hugeGIF(t), st: telegram.FileOK}, true, nil, "too_large", "x"},
		{"processing, gif with thumbnail", dlResp{b: hugeGIF(t), st: telegram.FileOK}, true, thumb, StatusImageOK, "th"},
	} {
		t.Run(c.name, func(t *testing.T) {
			pool := &fakePool{markErr: context.Canceled}
			s, dl := newPoolSession(pool, map[string]dlResp{"x": c.resp, "th": {b: pngBytes(t, color.White), st: telegram.FileOK}})
			r := s.Image(context.Background(), pick("x", material.KindGIFFirst, c.frames), c.fb)
			if len(r) != 1 || r[0].Status != c.status || r[0].FileUniqueID != c.uid {
				t.Fatalf("result = %+v", r)
			}
			if !slices.Equal(pool.marked, []string{"x"}) || dl.got[0] != "x" {
				t.Fatalf("marked %v downloads %v", pool.marked, dl.got)
			}
		})
	}
}

func TestImageOversizeHit(t *testing.T) {
	thumb := &material.Pick{File: material.File{Role: material.RoleThumbnail, FileID: "id-th", FileUniqueID: "th"}, Kind: material.KindThumbnail}
	ctx := context.Background()
	for _, c := range []struct {
		name      string
		frames    bool
		fb        material.Fallback
		pooled    bool
		status    string
		uid       string
		downloads []string
	}{
		{"static", false, nil, false, "too_large", "x", nil},
		{"gif", true, nil, false, "too_large", "x", nil},
		{"gif, thumbnail downloaded", true, thumb, false, StatusImageOK, "th", []string{"th"}},
		{"gif, thumbnail in the pool", true, thumb, true, StatusImageOK, "th", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			pool := &fakePool{oversize: map[string]bool{"x": true}}
			if c.pooled {
				pool.images = map[string][]imaging.Image{"th": {{PNG: []byte("th")}}}
			}
			s, dl := newPoolSession(pool, map[string]dlResp{"th": {b: pngBytes(t, color.White), st: telegram.FileOK}})
			before, _ := s.Downloads().Take()
			r := s.Image(ctx, pick("x", material.KindGIFFirst, c.frames), c.fb)
			if len(r) != 1 || r[0].Status != c.status || r[0].FileUniqueID != c.uid || r[0].Pooled != c.pooled {
				t.Fatalf("result = %+v", r)
			}
			if left, _ := s.Downloads().Take(); left != before || !slices.Equal(dl.got, c.downloads) || len(pool.marked) != 0 {
				t.Fatalf("budget %v of %v, downloads %v, marked %v", left, before, dl.got, pool.marked)
			}
		})
	}
}

func TestImageOtherFailuresNotMarked(t *testing.T) {
	for _, frames := range []bool{false, true} {
		pool := &fakePool{}
		s, _ := newPoolSession(pool, map[string]dlResp{
			"un":  {st: telegram.FileUnavailable},
			"fa":  {st: telegram.FileFailed},
			"bad": {b: []byte("not an image"), st: telegram.FileOK},
		})
		check := func(uid, want string) {
			t.Helper()
			r := s.Image(context.Background(), pick(uid, material.KindGIFFirst, frames), nil)
			if len(r) != 1 || r[0].Status != want {
				t.Errorf("%s = %+v, want %s", uid, r, want)
			}
		}
		check("un", "unavailable")
		check("fa", "failed")
		check("bad", "decode_failed")
		left, _ := s.Downloads().Take()
		s.Downloads().Spend(left)
		check("late", StatusOverBudget)
		if len(pool.marked) != 0 || len(pool.got) != 4 {
			t.Errorf("marked %v lookups %+v", pool.marked, pool.got)
		}
	}
}

func TestImageReadOnly(t *testing.T) {
	thumb := &material.Pick{File: material.File{Role: material.RoleThumbnail, FileID: "id-th", FileUniqueID: "th"}, Kind: material.KindThumbnail}
	pool := &fakePool{
		images:   map[string][]imaging.Image{"a": {{PNG: []byte("png-a")}}, "th": {{PNG: []byte("th")}}},
		oversize: map[string]bool{"known": true},
	}
	s, dl := newPoolSession(pool, map[string]dlResp{
		"dl":       {st: telegram.FileTooLarge},
		"static":   {b: hugePNG(t), st: telegram.FileOK},
		"gif":      {b: hugeGIF(t), st: telegram.FileOK},
		"gifthumb": {b: hugeGIF(t), st: telegram.FileOK},
	})
	s.ReadOnly()
	for _, c := range []struct {
		uid    string
		frames bool
		fb     material.Fallback
		status string
		from   string
		pooled bool
	}{
		{"a", false, nil, StatusImageOK, "a", true},
		{"known", false, nil, "too_large", "known", false},
		{"dl", false, nil, "too_large", "dl", false},
		{"static", false, nil, "too_large", "static", false},
		{"gif", true, nil, "too_large", "gif", false},
		{"gifthumb", true, thumb, StatusImageOK, "th", true},
	} {
		r := s.Image(context.Background(), pick(c.uid, material.KindGIFFirst, c.frames), c.fb)
		if len(r) != 1 || r[0].Status != c.status || r[0].FileUniqueID != c.from || r[0].Pooled != c.pooled {
			t.Errorf("%s = %+v", c.uid, r)
		}
	}
	want := []poolCall{{"a", false, false}, {"known", false, false}, {"dl", false, false}, {"static", false, false}, {"gif", true, false}, {"gifthumb", true, false}, {"th", false, false}}
	if !slices.Equal(pool.got, want) || len(pool.marked) != 0 {
		t.Errorf("lookups %+v, want %+v; marked %v", pool.got, want, pool.marked)
	}
	if want := []string{"dl", "static", "gif", "gifthumb"}; !slices.Equal(dl.got, want) {
		t.Errorf("downloads %v, want %v", dl.got, want)
	}
}

func TestDownloadUsesSessionBot(t *testing.T) {
	dl := &fakeDL{c: newClock(), files: map[string]dlResp{}}
	x := New(Options{Bots: downloads{dl}}).Session(testBot+1, Limit{})
	if b, st := x.download(context.Background(), material.File{FileID: "a", FileUniqueID: "a"}); b != nil || st != string(telegram.FileFailed) {
		t.Fatalf("download %v %s", b, st)
	}
}

//go:build integration

package app_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func ipWantFetched(t *testing.T, e *ipEnv, fileID string, want ipFetch) {
	t.Helper()
	if got := e.ipFetched(fileID); got != want {
		t.Fatalf("%s fetched %+v, want %+v", fileID, got, want)
	}
}

func ipWantPool(t *testing.T, e *ipEnv, images, refs int64) {
	t.Helper()
	ipWantRows(t, e, ipCount{images: images, refs: refs})
}

func ipWantStored(t *testing.T, tr records.Trace, keys ...string) {
	t.Helper()
	var got []string
	for _, it := range tr.Images {
		if it.Status != "ok" || !it.Stored || it.Key == nil {
			t.Fatalf("entry %+v", it)
		}
		got = append(got, *it.Key)
	}
	slices.Sort(got)
	slices.Sort(keys)
	if !slices.Equal(got, keys) {
		t.Fatalf("keys %v, want %v", got, keys)
	}
}

func ipGIF(fileID string) models.Message {
	return models.Message{Document: &models.Document{FileID: fileID, FileUniqueID: fileID + "-u", MimeType: "image/gif", FileName: "a.gif"}}
}

func ipHugeGIF(t *testing.T) []byte {
	t.Helper()
	g := &gif.GIF{}
	for range 1001 {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black}))
		g.Delay = append(g.Delay, 0)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func ipHugeGIFMessage() models.Message {
	m := ipGIF("huge")
	m.Document.Thumbnail = &models.PhotoSize{FileID: "th", FileUniqueID: "th-u", Width: 320, Height: 240}
	return m
}

func ipWantRows(t *testing.T, e *ipEnv, want ipCount) {
	t.Helper()
	if got := e.ipRows(t); got != want {
		t.Fatalf("rows %+v, want %+v", got, want)
	}
	if n := m55Files(t, e.ImagesDir); n != int(want.images) {
		t.Fatalf("files %d, want %d", n, want.images)
	}
}

func TestImagePoolUS1(t *testing.T) {
	t.Run("avatar", func(t *testing.T) {
		e := ipStart(t, -1006101, true)
		e.ipBlueprint(t, e.a, "stored")
		e.TG.AddFile("av", "av-u", m55PNG(t, 640, 640))
		e.TG.SetUserBio(plMemberID, "hi")
		e.TG.SetUserAvatar(plMemberID, "av", "av-u")
		m55Photo1(t, e.plEnv, "p1")
		e.TG.AddFile("p2", "p2-u", m55PNG(t, 320, 200))

		first := e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		sent1 := e.ipSent(t, first)
		ipWantStored(t, first, "av-u", "p1-u")
		ipWantFetched(t, e, "av", ipFetch{1, 1})
		ipWantFetched(t, e, "p1", ipFetch{1, 1})
		ipWantPool(t, e, 2, 2)

		second := e.ipRun(t, e.a, m55Photo("p2", 320, 200), 2)
		sent2 := e.ipSent(t, second)
		ipWantStored(t, second, "av-u", "p2-u")
		ipWantFetched(t, e, "av", ipFetch{1, 1})
		ipWantFetched(t, e, "p2", ipFetch{1, 1})
		ipWantPool(t, e, 3, 4)
		if len(sent1) != 2 || len(sent2) != 2 || !bytes.Equal(sent1["sender_avatar"], sent2["sender_avatar"]) {
			t.Fatalf("sent %d and %d images, or the avatars differ", len(sent1), len(sent2))
		}
		a1, _ := m55Entry(first, "sender_avatar")
		a2, _ := m55Entry(second, "sender_avatar")
		if *a1.Width != *a2.Width || *a1.Height != *a2.Height || *a1.Bytes != *a2.Bytes {
			t.Fatalf("avatars %+v %+v", a1, a2)
		}
		m55NoToken(t, e.plEnv, e.seen)
	})

	t.Run("photo", func(t *testing.T) {
		e := ipStart(t, -1006102, true)
		e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		sent1 := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))
		second := e.ipRun(t, e.a, m55Photo("p1", 300, 200), 2)
		ipWantStored(t, second, "p1-u")
		ipWantFetched(t, e, "p1", ipFetch{1, 1})
		ipWantPool(t, e, 1, 2)
		if sent2 := e.ipSent(t, second); len(sent1) != 1 || !maps.EqualFunc(sent1, sent2, bytes.Equal) {
			t.Fatalf("sent %d and %d images, or they differ", len(sent1), len(sent2))
		}
	})

	t.Run("gif", func(t *testing.T) {
		e := ipStart(t, -1006103, true)
		e.ipBlueprint(t, e.a, "stored")
		e.TG.AddFile("g2", "g2-u", m55GIF(t, false))
		e.TG.AddFile("g1", "g1-u", m55GIF(t, true))
		n := 0
		for _, c := range []struct {
			file         string
			keys         []string
			images, refs int64
		}{
			{"g2", []string{"g2-u-first", "g2-u-last"}, 2, 4},
			{"g1", []string{"g1-u-first"}, 3, 6},
		} {
			n++
			first := e.ipRun(t, e.a, ipGIF(c.file), n)
			sent1 := e.ipSent(t, first)
			ipWantStored(t, first, c.keys...)
			n++
			second := e.ipRun(t, e.a, ipGIF(c.file), n)
			ipWantStored(t, second, c.keys...)
			ipWantFetched(t, e, c.file, ipFetch{1, 1})
			ipWantPool(t, e, c.images, c.refs)
			if sent2 := e.ipSent(t, second); len(sent1) != len(c.keys) || !maps.EqualFunc(sent1, sent2, bytes.Equal) {
				t.Fatalf("%s: sent %d and %d images, or they differ", c.file, len(sent1), len(sent2))
			}
		}
	})

	t.Run("oversize_gif", func(t *testing.T) {
		e := ipStart(t, -1006104, true)
		e.ipBlueprint(t, e.a, "stored")
		e.TG.AddFile("huge", "huge-u", ipHugeGIF(t))
		e.TG.AddFile("th", "th-u", m55PNG(t, 320, 240))
		var sent [2]map[string][]byte
		for i := range sent {
			tr := e.ipRun(t, e.a, ipHugeGIFMessage(), i+1)
			ipWantStored(t, tr, "th-u")
			if tr.Images[0].Kind != "thumbnail" {
				t.Fatalf("run %d: entry %+v", i+1, tr.Images[0])
			}
			ipWantFetched(t, e, "huge", ipFetch{1, 1})
			ipWantFetched(t, e, "th", ipFetch{1, 1})
			ipWantRows(t, e, ipCount{images: 1, refs: int64(i + 1), marks: 1})
			sent[i] = e.ipSent(t, tr)
		}
		if len(sent[0]) != 1 || !maps.EqualFunc(sent[0], sent[1], bytes.Equal) {
			t.Fatalf("sent %d and %d images, or they differ", len(sent[0]), len(sent[1]))
		}
	})

	t.Run("oversize_file", func(t *testing.T) {
		e := ipStart(t, -1006105, true)
		e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		e.TG.SetFileMode("p1", faketg.FileTooBig)
		for n := 1; n <= 2; n++ {
			tr := e.ipRun(t, e.a, m55Photo("p1", 300, 200), n)
			if len(tr.Images) != 1 || tr.Images[0].Status != "too_large" || tr.Images[0].Stored || tr.Images[0].Key != nil {
				t.Fatalf("run %d: entries %+v", n, tr.Images)
			}
			ipWantFetched(t, e, "p1", ipFetch{1, 0})
			ipWantRows(t, e, ipCount{marks: 1})
		}
	})

	t.Run("oversize_without_storage", func(t *testing.T) {
		e := ipStart(t, -1006109, false)
		e.ipBlueprint(t, e.a, "metadata")
		e.TG.AddFile("huge", "huge-u", ipHugeGIF(t))
		e.TG.AddFile("th", "th-u", m55PNG(t, 320, 240))
		for n := 1; n <= 2; n++ {
			tr := e.ipRun(t, e.a, ipHugeGIFMessage(), n)
			if len(tr.Images) != 1 || tr.Images[0].Kind != "thumbnail" || tr.Images[0].Status != "ok" || tr.Images[0].Stored {
				t.Fatalf("run %d: entries %+v", n, tr.Images)
			}
			ipWantFetched(t, e, "huge", ipFetch{1, 1})
			ipWantFetched(t, e, "th", ipFetch{n, n})
			ipWantRows(t, e, ipCount{marks: 1})
		}
	})

	t.Run("failure_not_kept", func(t *testing.T) {
		e := ipStart(t, -1006106, true)
		e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		e.TG.SetFileMode("p1", faketg.FileServerError)
		first := e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		if it, ok := m55Entry(first, "photo"); !ok || it.Status != "failed" || it.Stored || it.Key != nil || len(e.ipSent(t, first)) != 0 {
			t.Fatalf("entries %+v", first.Images)
		}
		ipWantPool(t, e, 0, 0)
		before := e.ipFetched("p1")
		e.TG.SetFileMode("p1", faketg.FileNormal)
		second := e.ipRun(t, e.a, m55Photo("p1", 300, 200), 2)
		ipWantStored(t, second, "p1-u")
		ipWantFetched(t, e, "p1", ipFetch{before.getFile + 1, before.downloads + 1})
		ipWantPool(t, e, 1, 1)
		if len(e.ipSent(t, second)) != 1 {
			t.Fatal("image not sent")
		}
	})

	t.Run("file_removed", func(t *testing.T) {
		e := ipStart(t, -1006107, true)
		e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		sent1 := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))
		for i, age := range []time.Duration{0, 2 * time.Hour} {
			files, err := filepath.Glob(filepath.Join(e.ImagesDir, "*", "p1-u.png"))
			if err != nil || len(files) != 1 {
				t.Fatalf("files %v, %v", files, err)
			}
			if err := os.Remove(files[0]); err != nil {
				t.Fatal(err)
			}
			e.clk.offset.Store(int64(age))
			tr := e.ipRun(t, e.a, m55Photo("p1", 300, 200), i+2)
			ipWantStored(t, tr, "p1-u")
			ipWantFetched(t, e, "p1", ipFetch{i + 2, i + 2})
			ipWantPool(t, e, 1, int64(i+2))
			if sent := e.ipSent(t, tr); len(sent) != 1 || !maps.EqualFunc(sent1, sent, bytes.Equal) {
				t.Fatalf("sent %d images, or they differ", len(sent))
			}
		}
	})

	t.Run("same_file_twice_in_one_execution", func(t *testing.T) {
		e := ipStart(t, -1006108, true)
		e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		e.TG.SetUserBio(plMemberID, "hi")
		e.TG.SetUserAvatar(plMemberID, "p1", "p1-u")
		for n := 1; n <= 2; n++ {
			tr := e.ipRun(t, e.a, m55Photo("p1", 300, 200), n)
			sent := fakellm.Images(m55LastBody(e.plEnv, "jev"), fakellm.ProtocolJev)
			if len(sent) != 2 || !bytes.Equal(sent[0].PNG, sent[1].PNG) {
				t.Fatalf("run %d: sent %d images, or they differ", n, len(sent))
			}
			for _, it := range tr.Images {
				if it.Status != "ok" || !it.Stored || it.Key == nil || *it.Key != "p1-u" {
					t.Fatalf("run %d: entry %+v", n, it)
				}
			}
			ipWantFetched(t, e, "p1", ipFetch{1, 1})
			ipWantPool(t, e, 1, int64(n))
		}
	})
}

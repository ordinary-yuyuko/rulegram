//go:build integration

package app_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func (e *ipEnv) ipDry(t *testing.T, bp int64, sample map[string]any, images [][]byte) records.Trace {
	t.Helper()
	rows, since := e.ipRows(t), e.m55Mark(t)
	tr := e.m55Dry(t, e.owner, bp, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"), sample, images).ok(t, "dry run")
	e.WaitIdle(t)
	if got := e.ipRows(t); got != rows {
		t.Fatalf("rows %+v, want %+v", got, rows)
	}
	m55NoSideEffects(t, e.plEnv, since)
	if tr.ImageStorage == nil || tr.ImageStorage.Actual != records.ImageStorageStored {
		t.Fatalf("image_storage %+v", tr.ImageStorage)
	}
	for _, it := range tr.Images {
		if it.Stored {
			t.Fatalf("entry %+v", it)
		}
	}
	return tr
}

func (e *ipEnv) ipLatestRecord(t *testing.T, g ipGroup, n int) int64 {
	t.Helper()
	rs := e.WaitRecords(t, g.gid, n, plWait)
	return rs[len(rs)-1].ID
}

func ipWantDryPhoto(t *testing.T, tr records.Trace, status string) {
	t.Helper()
	if len(tr.Images) != 1 || tr.Images[0].Kind != "photo" || tr.Images[0].Status != status {
		t.Fatalf("entries %+v, want one %s photo", tr.Images, status)
	}
	if key := tr.Images[0].Key; (key != nil) != (status == "ok") || key != nil && *key != "p1-u" {
		t.Fatalf("entry %+v", tr.Images[0])
	}
}

func TestImagePoolUS5(t *testing.T) {
	t.Run("pooled", func(t *testing.T) {
		e := ipStart(t, -1006501, true)
		b := e.ipAddGroup(t, -1006502)
		e.ipStorage(t, b, true)
		bpA := e.ipBlueprint(t, e.a, "metadata")
		e.ipBlueprint(t, b, "stored")
		m55Photo1(t, e.plEnv, "p1")
		e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		png := e.ipSent(t, e.ipRun(t, b, m55Photo("p1", 300, 200), 1))["photo"]
		ipWantFetched(t, e, "p1", ipFetch{2, 2})
		ipWantPool(t, e, 1, 1)

		tr := e.ipDry(t, bpA, m55Rec(e.ipLatestRecord(t, e.a, 1)), nil)
		ipWantDryPhoto(t, tr, "ok")
		if sent := e.ipSent(t, tr); len(png) == 0 || !bytes.Equal(sent["photo"], png) {
			t.Fatalf("sent %d images, or the photos differ", len(sent))
		}
		ipWantFetched(t, e, "p1", ipFetch{2, 2})
		ipWantRefs(t, e, e.a, 0, 0)
		ipWantImage(t, e, e.a, "p1-u", nil)
		m55NoToken(t, e.plEnv, e.seen)
	})

	t.Run("not_in_pool", func(t *testing.T) {
		e := ipStart(t, -1006503, true)
		bp := e.ipBlueprint(t, e.a, "metadata")
		m55Photo1(t, e.plEnv, "p1")
		e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		rec := e.ipLatestRecord(t, e.a, 1)
		for n := 2; n <= 3; n++ {
			tr := e.ipDry(t, bp, m55Rec(rec), nil)
			ipWantDryPhoto(t, tr, "ok")
			if len(e.ipSent(t, tr)) != 1 {
				t.Fatal("image not sent")
			}
			ipWantFetched(t, e, "p1", ipFetch{n, n})
			ipWantPool(t, e, 0, 0)
		}
	})

	t.Run("uploads", func(t *testing.T) {
		e := ipStart(t, -1006504, true)
		bp := e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		tr := e.ipDry(t, bp, m55FormMsg("图", ""), [][]byte{m55PNG(t, 300, 200), m55PNG(t, 200, 300)})
		if sent := fakellm.Images(m55LastBody(e.plEnv, "jev"), fakellm.ProtocolJev); len(tr.Images) != 2 || len(sent) != 2 {
			t.Fatalf("entries %+v, sent %d", tr.Images, len(sent))
		}
		ipWantFetched(t, e, "p1", ipFetch{1, 1})
		if n := len(e.TG.Calls("getFile")); n != 1 {
			t.Fatalf("getFile called %d times, want 1", n)
		}
		ipWantPool(t, e, 1, 1)
	})

	t.Run("oversize_not_marked", func(t *testing.T) {
		e := ipStart(t, -1006505, true)
		bp := e.ipBlueprint(t, e.a, "metadata")
		m55Photo1(t, e.plEnv, "p1")
		e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		e.TG.SetFileMode("p1", faketg.FileTooBig)
		ipWantDryPhoto(t, e.ipDry(t, bp, m55Rec(e.ipLatestRecord(t, e.a, 1)), nil), "too_large")
		ipWantFetched(t, e, "p1", ipFetch{2, 1})
	})

	t.Run("lost_file_row_kept", func(t *testing.T) {
		e := ipStart(t, -1006506, true)
		bp := e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1)
		files, err := filepath.Glob(filepath.Join(e.ImagesDir, "*", "p1-u.png"))
		if err != nil || len(files) != 1 {
			t.Fatalf("files %v, %v", files, err)
		}
		if err := os.Remove(files[0]); err != nil {
			t.Fatal(err)
		}
		e.clk.offset.Store(int64(2 * time.Hour))
		ipWantDryPhoto(t, e.ipDry(t, bp, m55Rec(e.ipLatestRecord(t, e.a, 1)), nil), "ok")
		ipWantFetched(t, e, "p1", ipFetch{2, 2})
		if got, want := e.ipRows(t), (ipCount{images: 1, refs: 1}); got != want {
			t.Fatalf("rows %+v, want %+v", got, want)
		}
	})
}

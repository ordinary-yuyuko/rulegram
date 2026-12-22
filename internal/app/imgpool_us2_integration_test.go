//go:build integration

package app_test

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func ipWantImage(t *testing.T, e *ipEnv, g ipGroup, key string, want []byte) {
	t.Helper()
	code, h, b := m55GetImage(t, e.plEnv, g.owner, g.gid, key)
	if want == nil {
		if code != http.StatusNotFound || h.Get("X-Rulegram-Reason") != "image_not_found" {
			t.Fatalf("group %d image %s: %d %q, want 404", g.gid, key, code, h.Get("X-Rulegram-Reason"))
		}
		return
	}
	if code != http.StatusOK || !bytes.Equal(b, want) {
		t.Fatalf("group %d image %s: %d, %d bytes, want %d", g.gid, key, code, len(b), len(want))
	}
}

func ipWantRefs(t *testing.T, e *ipEnv, g ipGroup, strong, weak int64) {
	t.Helper()
	var s, w int64
	q := e.DB.Model(&store.ImageRef{}).Where("group_id = ?", g.gid)
	if err := q.Count(&w).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.DB.Model(&store.ImageRef{}).Where("group_id = ? AND strong", g.gid).Count(&s).Error; err != nil {
		t.Fatal(err)
	}
	if w -= s; s != strong || w != weak {
		t.Fatalf("group %d refs: %d strong %d weak, want %d and %d", g.gid, s, w, strong, weak)
	}
}

func ipDeleteRecords(t *testing.T, e *ipEnv, g ipGroup) {
	t.Helper()
	if err := e.DB.Where("group_id = ?", g.gid).Delete(&store.ExecutionRecord{}).Error; err != nil {
		t.Fatal(err)
	}
}

func ipCleanup(t *testing.T, e *ipEnv, files int) {
	t.Helper()
	if _, n, err := e.RunImageCleanup(context.Background()); err != nil || n != files {
		t.Fatalf("cleanup removed %d files, %v, want %d", n, err, files)
	}
}

func TestImagePoolUS2(t *testing.T) {
	t.Run("pooled_then_gone", func(t *testing.T) {
		e := ipStart(t, -1006201, true)
		b := e.ipAddGroup(t, -1006202)
		e.ipBlueprint(t, e.a, "stored")
		bpB := e.ipBlueprint(t, b, "metadata")
		e.ipAs(b, func() { e.debug(t, bpB, true) })
		m55Photo1(t, e.plEnv, "p1")
		png := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))["photo"]
		before, err := store.GetPoolImage(context.Background(), e.DB, "p1-u")
		if err != nil {
			t.Fatal(err)
		}
		ipWantImage(t, e, b, "p1-u", nil)

		rec := e.ipRun(t, b, m55Photo("p1", 300, 200), 1)
		ipWantStored(t, rec, "p1-u")
		if rec.ImageStorage == nil || rec.ImageStorage.Actual != records.ImageStorageMetadata {
			t.Fatalf("image_storage %+v", rec.ImageStorage)
		}
		if sent := e.ipSent(t, rec); len(png) == 0 || !bytes.Equal(sent["photo"], png) {
			t.Fatalf("sent %d images, or the photos differ", len(sent))
		}
		e.WaitIdle(t)
		e.ipAs(b, func() {
			ts := e.waitTraces(t, bpB, 1)
			ipWantStored(t, e.trace(t, bpB, ts[0].ID).Trace, "p1-u")
		})
		ipWantFetched(t, e, "p1", ipFetch{1, 1})
		ipWantRefs(t, e, e.a, 1, 0)
		ipWantRefs(t, e, b, 0, 2)
		ipWantPool(t, e, 1, 3)
		ipWantImage(t, e, b, "p1-u", png)
		after, err := store.GetPoolImage(context.Background(), e.DB, "p1-u")
		if err != nil || !after.PutAt.Equal(before.PutAt) {
			t.Fatalf("put_at %v then %v, %v", before.PutAt, after.PutAt, err)
		}

		ipDeleteRecords(t, e, e.a)
		ipCleanup(t, e, 0)
		ipWantImage(t, e, b, "p1-u", png)
		e.clk.offset.Store(int64(2 * time.Hour))
		ipCleanup(t, e, 1)
		ipWantPool(t, e, 0, 0)
		ipWantImage(t, e, b, "p1-u", nil)
		m55NoToken(t, e.plEnv, e.seen)
	})

	t.Run("holder_trace_expired", func(t *testing.T) {
		e := ipStart(t, -1006207, true)
		b := e.ipAddGroup(t, -1006208)
		bpA := e.ipBlueprint(t, e.a, "stored")
		e.debug(t, bpA, true)
		e.ipBlueprint(t, b, "metadata")
		m55Photo1(t, e.plEnv, "p1")
		png := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))["photo"]
		e.WaitIdle(t)
		e.waitTraces(t, bpA, 1)
		ipWantRefs(t, e, e.a, 2, 0)
		ipDeleteRecords(t, e, e.a)
		ipWantRefs(t, e, e.a, 1, 0)
		ipWantStored(t, e.ipRun(t, b, m55Photo("p1", 300, 200), 1), "p1-u")
		e.WaitIdle(t)
		ipWantRefs(t, e, b, 0, 1)

		e.clk.offset.Store(int64(23 * time.Hour))
		ipCleanup(t, e, 0)
		ipWantPool(t, e, 1, 2)
		ipWantImage(t, e, e.a, "p1-u", png)

		e.clk.offset.Store(int64(25 * time.Hour))
		ipWantImage(t, e, e.a, "p1-u", nil)
		ipWantImage(t, e, b, "p1-u", png)
		ipWantRefs(t, e, b, 0, 1)
		ipCleanup(t, e, 1)
		ipWantPool(t, e, 0, 0)
		ipWantImage(t, e, b, "p1-u", nil)
		rs := e.WaitRecords(t, b.gid, 1, plWait)
		e.call(t, b.owner, http.MethodGet, "/api/groups/"+gcIDs(b.gid)+"/records/"+gcIDs(rs[0].ID), nil).want(t, "getExecutionRecord", http.StatusOK)
	})

	t.Run("not_in_pool", func(t *testing.T) {
		e := ipStart(t, -1006203, true)
		b := e.ipAddGroup(t, -1006204)
		e.ipBlueprint(t, b, "metadata")
		m55Photo1(t, e.plEnv, "p1")
		for n := 1; n <= 2; n++ {
			tr := e.ipRun(t, b, m55Photo("p1", 300, 200), n)
			it, ok := m55Entry(tr, "photo")
			if !ok || it.Status != "ok" || it.Stored || it.Key == nil || *it.Key != "p1-u" || it.Width == nil || *it.Width != 300 {
				t.Fatalf("run %d: entries %+v", n, tr.Images)
			}
			if len(e.ipSent(t, tr)) != 1 {
				t.Fatalf("run %d: image not sent", n)
			}
			ipWantFetched(t, e, "p1", ipFetch{n, n})
			ipWantPool(t, e, 0, 0)
			ipWantImage(t, e, b, "p1-u", nil)
		}
	})

	t.Run("viewer_record_deleted", func(t *testing.T) {
		e := ipStart(t, -1006205, true)
		b := e.ipAddGroup(t, -1006206)
		e.ipBlueprint(t, e.a, "stored")
		e.ipBlueprint(t, b, "metadata")
		m55Photo1(t, e.plEnv, "p1")
		png := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))["photo"]
		ipWantStored(t, e.ipRun(t, b, m55Photo("p1", 300, 200), 1), "p1-u")
		ipWantRefs(t, e, b, 0, 1)
		ipDeleteRecords(t, e, b)
		e.clk.offset.Store(int64(2 * time.Hour))
		ipCleanup(t, e, 0)
		ipWantPool(t, e, 1, 1)
		ipWantImage(t, e, e.a, "p1-u", png)
		ipWantImage(t, e, b, "p1-u", nil)
	})
}

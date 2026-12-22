//go:build integration

package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/imagestore"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

type m55Clock struct{ offset atomic.Int64 }

func (c *m55Clock) now() time.Time { return time.Now().Add(time.Duration(c.offset.Load())) }

// m55StoreStart: images and image storage granted (unless store is false), the jev LLM upstream allows images.
func m55StoreStart(t *testing.T, chat int64, store bool) (*plEnv, *m55Seen, *m55Clock) {
	t.Helper()
	clk := &m55Clock{}
	e, seen := m55Start(t, chat, func(o *testutil.AppOptions) {
		o.TuneImages = func(io *imagestore.Options) { io.Clock = clk.now }
	})
	m55Grants(t, e, e.root, map[string]bool{"images": true, "image_storage": store}).want(t, "setGrantDefaults", http.StatusOK)
	m55AllowImages(t, e, e.jev)
	return e, seen, clk
}

func m55StoreRecord(storage string) map[string]any {
	r := plRecord("图")
	r["config"] = map[string]any{"image_storage": storage}
	return r
}

func (e *plEnv) m55StoredChain(src map[string]any, storage string) map[string]any {
	return plGraph(src, plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容"), m55StoreRecord(storage))
}

func m55GetImage(t *testing.T, e *plEnv, c *http.Client, groupID int64, key string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := c.Get(e.BaseURL + "/api/groups/" + gcIDs(groupID) + "/images/" + key)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if e.onResp != nil {
		e.onResp(b)
	}
	return resp.StatusCode, resp.Header, b
}

func m55Files(t *testing.T, dir string) int {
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

func m55Photo1(t *testing.T, e *plEnv, id string) {
	t.Helper()
	e.TG.AddFile(id, id+"-u", m55PNG(t, 300, 200))
}

func m55StoredPhoto(t *testing.T, tr records.Trace) records.ImageEntry {
	t.Helper()
	it, ok := m55Entry(tr, "photo")
	if !ok || it.Key == nil || it.Status != "ok" {
		t.Fatalf("images %+v", tr.Images)
	}
	return it
}

func m55NoImageBytes(t *testing.T, e *plEnv) {
	t.Helper()
	var recs []store.ExecutionRecord
	if err := e.DB.Find(&recs).Error; err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		for _, im := range fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev) {
			if strings.Contains(r.Trace, base64.StdEncoding.EncodeToString(im.PNG)[:64]) {
				t.Fatal("image base64 in trace")
			}
		}
	}
}

func (e *plEnv) m55Saved(t *testing.T, r gcResp) (turnedOff []map[string]string, warnings []m55Problem, version int) {
	t.Helper()
	var saved struct {
		Version struct {
			Version int `json:"version"`
		} `json:"version"`
		Warnings  []m55Problem        `json:"warnings"`
		TurnedOff []map[string]string `json:"turned_off"`
	}
	mustJSON(t, r.body, &saved)
	return saved.TurnedOff, saved.Warnings, saved.Version.Version
}

// m55US6 runs inside TestMS55Acceptance so that -run TestMS55Acceptance/US6 picks it up.
func m55US6(t *testing.T) {
	t.Run("US6/stored", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005601, true)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		m55Photo1(t, e, "p1")
		e.push(m55Photo("p1", 300, 200))
		tr := e.latest(t, 1).Trace
		if tr.ImageStorage == nil || *tr.ImageStorage != (records.ImageStorage{Wanted: "stored", Actual: "stored"}) {
			t.Fatalf("image_storage %+v", tr.ImageStorage)
		}
		it := m55StoredPhoto(t, tr)
		if !it.Stored {
			t.Fatalf("entry %+v", it)
		}
		sent := fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)
		if len(sent) != 1 {
			t.Fatalf("sent %d", len(sent))
		}
		code, h, b := m55GetImage(t, e, e.owner, e.gid, *it.Key)
		if code != http.StatusOK || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Cache-Control") != "private, max-age=3600" || !bytes.Equal(b, sent[0].PNG) {
			t.Fatalf("image %d %v %d bytes", code, h, len(b))
		}
		e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/images/a.b", nil).want(t, "getGroupImage bad key", http.StatusUnprocessableEntity)
		e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/images/ABC", nil).want(t, "getGroupImage short key", http.StatusNotFound)
		e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/images/"+strings.ToUpper(*it.Key), nil).want(t, "getGroupImage upper key", http.StatusNotFound)
		r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/images/"+strings.Repeat("0", 64), nil)
		r.want(t, "getGroupImage unknown", http.StatusNotFound)
		if r.reason != "image_not_found" {
			t.Fatalf("reason %q", r.reason)
		}
		m55NoImageBytes(t, e)
		m55NoToken(t, e, seen)
	})

	t.Run("US6/metadata", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005602, true)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "metadata"))
		m55Photo1(t, e, "p2")
		e.push(m55Photo("p2", 300, 200))
		tr := e.latest(t, 1).Trace
		it := m55StoredPhoto(t, tr)
		if it.Stored || it.Kind != "photo" || it.Width == nil || *it.Width != 300 || it.Height == nil || *it.Height != 200 {
			t.Fatalf("entry %+v", it)
		}
		if code, _, _ := m55GetImage(t, e, e.owner, e.gid, *it.Key); code != http.StatusNotFound {
			t.Fatalf("image %d", code)
		}
		if n := m55Files(t, e.ImagesDir); n != 0 {
			t.Fatalf("files %d", n)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/revoked", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005603, true)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		m55Photo1(t, e, "p3")
		e.push(m55Photo("p3", 300, 200))
		old := m55StoredPhoto(t, e.latest(t, 1).Trace)
		m55Grants(t, e, e.root, map[string]bool{"images": true}).want(t, "setGrantDefaults", http.StatusOK)
		m55Photo1(t, e, "p3b")
		e.push(m55Photo("p3b", 300, 200))
		tr := e.latest(t, 2).Trace
		if tr.ImageStorage == nil || *tr.ImageStorage != (records.ImageStorage{Wanted: "stored", Actual: "metadata", Downgraded: true}) {
			t.Fatalf("image_storage %+v", tr.ImageStorage)
		}
		if it := m55StoredPhoto(t, tr); it.Stored {
			t.Fatalf("entry %+v", it)
		}
		if code, _, _ := m55GetImage(t, e, e.owner, e.gid, *old.Key); code != http.StatusOK {
			t.Fatalf("old image %d", code)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/one_file", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005604, true)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		m55Photo1(t, e, "p4")
		e.push(m55Photo("p4", 300, 200))
		a := m55StoredPhoto(t, e.latest(t, 1).Trace)
		e.push(m55Photo("p4", 300, 200))
		b := m55StoredPhoto(t, e.latest(t, 2).Trace)
		if !a.Stored || !b.Stored || *a.Key != *b.Key {
			t.Fatalf("entries %+v %+v", a, b)
		}
		if n := m55Files(t, e.ImagesDir); n != 1 {
			t.Fatalf("files %d", n)
		}
		var refs int64
		e.DB.Model(&store.ImageRef{}).Where("image_key = ?", *a.Key).Count(&refs)
		if refs != 2 {
			t.Fatalf("refs %d", refs)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/other_group", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005605, true)
		gB := e.addGroup(t, -1005606, models.ChatTypeSupergroup, plainUserID)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		m55Photo1(t, e, "p5")
		e.push(m55Photo("p5", 300, 200))
		it := m55StoredPhoto(t, e.latest(t, 1).Trace)
		if code, _, _ := m55GetImage(t, e, e.plain, gB, *it.Key); code != http.StatusNotFound {
			t.Fatalf("group B %d", code)
		}
		if code, _, _ := m55GetImage(t, e, e.plain, e.gid, *it.Key); code == http.StatusOK {
			t.Fatalf("group B owner on group A %d", code)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/debug_trace_cleanup", func(t *testing.T) {
		e, seen, clk := m55StoreStart(t, -1005607, true)
		g := graph2([]any{m55Source("message", m55ImagesOn), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容"),
			msCondNode("c1", "c1", "false"), m55StoreRecord("stored")},
			[]any{edge("e1", "src", "d1"), edge("e2", "d1", "c1"),
				map[string]any{"id": "e3", "from": map[string]any{"node": "c1", "port": "yes"}, "to": map[string]any{"node": "r1", "port": "in"}}})
		id, _ := e.only(t, g)
		e.debug(t, id, true)
		m55Photo1(t, e, "p6")
		e.push(m55Photo("p6", 300, 200))
		ts := e.waitTraces(t, id, 1)
		tr := e.trace(t, id, ts[0].ID).Trace
		if tr.Recorded != nil {
			t.Fatalf("recorded %v", *tr.Recorded)
		}
		it := m55StoredPhoto(t, tr)
		if !it.Stored {
			t.Fatalf("entry %+v", it)
		}
		if code, _, _ := m55GetImage(t, e, e.owner, e.gid, *it.Key); code != http.StatusOK {
			t.Fatalf("trace image %d", code)
		}

		e.debug(t, id, false)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		e.TG.AddFile("p6k", "p6k-u", m55PNG(t, 320, 200))
		e.push(m55Photo("p6k", 320, 200))
		keptImg := m55StoredPhoto(t, e.latest(t, 1).Trace)
		if *keptImg.Key == *it.Key || m55Files(t, e.ImagesDir) != 2 {
			t.Fatalf("keys %s %s files %d", *keptImg.Key, *it.Key, m55Files(t, e.ImagesDir))
		}

		clk.offset.Store(int64(25 * time.Hour))
		if _, _, err := e.RunImageCleanup(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := m55Files(t, e.ImagesDir); n != 1 {
			t.Fatalf("files after cleanup %d", n)
		}
		if code, _, _ := m55GetImage(t, e, e.owner, e.gid, *keptImg.Key); code != http.StatusOK {
			t.Fatalf("record image %d", code)
		}
		if code, _, _ := m55GetImage(t, e, e.owner, e.gid, *it.Key); code != http.StatusNotFound {
			t.Fatalf("trace image after cleanup %d", code)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/delete_cleanup", func(t *testing.T) {
		e, seen, clk := m55StoreStart(t, -1005608, true)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		m55Photo1(t, e, "p7a")
		e.push(m55Photo("p7a", 300, 200))
		a := m55StoredPhoto(t, e.latest(t, 1).Trace)
		e.TG.AddFile("p7b", "p7b-u", m55PNG(t, 320, 200))
		e.push(m55Photo("p7b", 320, 200))
		rec := e.latest(t, 2)
		b := m55StoredPhoto(t, rec.Trace)
		if m55Files(t, e.ImagesDir) != 2 {
			t.Fatalf("files %d", m55Files(t, e.ImagesDir))
		}
		if err := e.DB.Delete(&store.ExecutionRecord{}, rec.ID).Error; err != nil {
			t.Fatal(err)
		}
		clk.offset.Store(int64(2 * time.Hour))
		if _, files, err := e.RunImageCleanup(context.Background()); err != nil || files != 1 {
			t.Fatalf("cleanup %d %v", files, err)
		}
		if code, _, _ := m55GetImage(t, e, e.owner, e.gid, *a.Key); code != http.StatusOK {
			t.Fatalf("kept image %d", code)
		}
		if _, err := os.Stat(filepath.Join(e.ImagesDir, fmt.Sprintf("%02x", sha256.Sum256([]byte(*b.Key))[0]), *b.Key+".png")); !os.IsNotExist(err) {
			t.Fatalf("deleted record's file: %v", err)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/images_off", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005609, true)
		g := e.m55StoredChain(m55Source("message", nil), "stored")
		ws := m55Check(t, e, g)
		if !m55Has(ws, "image_storage_inactive", "nodes/r1/config/image_storage", "") {
			t.Fatalf("warnings %+v", ws)
		}
		d := e.bpCreate(t, e.owner, "off")
		r := e.bpSave(t, e.owner, d.ID, 1, g)
		r.want(t, "saveBlueprintVersion", http.StatusCreated)
		if _, ws, _ := e.m55Saved(t, r); !m55Has(ws, "image_storage_inactive", "nodes/r1/config/image_storage", "") {
			t.Fatalf("save warnings %+v", ws)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US6/read_only_dir", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005610, true)
		e.only(t, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		if err := os.RemoveAll(e.ImagesDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(e.ImagesDir, nil, 0o400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(e.ImagesDir) })
		m55Photo1(t, e, "p9")
		e.push(m55Photo("p9", 300, 200))
		tr := e.latest(t, 1).Trace
		if tr.Outcome != records.OutcomeEnded || tr.Recorded == nil {
			t.Fatalf("outcome %s", tr.Outcome)
		}
		if it := m55StoredPhoto(t, tr); it.Stored {
			t.Fatalf("entry %+v", it)
		}
		if !strings.Contains(e.log.String(), "runner put image failed") {
			t.Fatal("no log line")
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US4/save_turns_off_image_storage", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1005611, false)
		d := e.bpCreate(t, e.owner, "ts")
		r := e.bpSave(t, e.owner, d.ID, 1, e.m55StoredChain(m55Source("message", m55ImagesOn), "stored"))
		r.want(t, "saveBlueprintVersion", http.StatusCreated)
		off, ws, v := e.m55Saved(t, r)
		if len(off) != 1 || off[0]["node_id"] != "r1" || off[0]["field"] != "image_storage" {
			t.Fatalf("turned_off %s", r.body)
		}
		if m55Has(ws, "not_granted", "nodes/r1/config/image_storage", "image_storage") {
			t.Fatalf("warnings %+v", ws)
		}
		r = e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(d.ID), "versions", gcIDs(int64(v))), nil)
		r.want(t, "getBlueprintVersion", http.StatusOK)
		var got struct {
			Graph struct {
				Nodes []struct {
					ID     string         `json:"id"`
					Config map[string]any `json:"config"`
				} `json:"nodes"`
			} `json:"graph"`
		}
		mustJSON(t, r.body, &got)
		found := false
		for _, n := range got.Graph.Nodes {
			if n.ID == "r1" {
				found = true
				if n.Config["image_storage"] != "metadata" {
					t.Fatalf("saved record config %v", n.Config)
				}
			}
		}
		if !found {
			b, _ := json.Marshal(got)
			t.Fatalf("no record node %s", b)
		}
		m55NoToken(t, e, seen)
	})
}

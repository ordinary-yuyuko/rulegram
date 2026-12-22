//go:build integration

package app_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type ipDenied struct {
	code                      int
	reason, contentType, body string
}

func ipGet(t *testing.T, e *ipEnv, c *http.Client, gid int64, key string) ipDenied {
	t.Helper()
	code, h, b := m55GetImage(t, e.plEnv, c, gid, key)
	return ipDenied{code, h.Get("X-Rulegram-Reason"), h.Get("Content-Type"), string(b)}
}

func TestImagePoolUS3(t *testing.T) {
	t.Run("no_permission", func(t *testing.T) {
		e := ipStart(t, -1006301, true)
		b := e.ipAddGroup(t, -1006302)
		e.ipBlueprint(t, e.a, "stored")
		m55Photo1(t, e.plEnv, "p1")
		png := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))["photo"]
		ipWantImage(t, e, e.a, "p1-u", png)

		denied := e.call(t, b.owner, http.MethodGet, "/api/groups/"+gcIDs(e.a.gid)+"/records", nil)
		denied.want(t, "listExecutionRecords of another group", http.StatusNotFound)
		pooled, absent := ipGet(t, e, b.owner, e.a.gid, "p1-u"), ipGet(t, e, b.owner, e.a.gid, "nope-u")
		if pooled != absent {
			t.Fatalf("pooled %+v, absent %+v", pooled, absent)
		}
		if pooled.code != denied.code || pooled.reason != denied.reason || pooled.body != string(denied.body) || pooled.reason == "image_not_found" {
			t.Fatalf("image %+v, records %d %q %s", pooled, denied.code, denied.reason, denied.body)
		}
	})

	t.Run("same_not_found", func(t *testing.T) {
		e := ipStart(t, -1006303, true)
		b := e.ipAddGroup(t, -1006304)
		e.ipBlueprint(t, e.a, "stored")
		bpB := e.ipBlueprint(t, b, "metadata")
		e.ipAs(b, func() { e.debug(t, bpB, true) })
		for i, id := range []string{"p1", "p2", "p3"} {
			m55Photo1(t, e.plEnv, id)
			e.ipRun(t, e.a, m55Photo(id, 300, 200), i+1)
		}
		png := e.ipSent(t, e.ipRun(t, b, m55Photo("p2", 300, 200), 1))["photo"]
		e.WaitIdle(t)
		ipDeleteRecords(t, e, b)
		e.ipRun(t, b, m55Photo("p3", 300, 200), 1)
		e.WaitIdle(t)
		ipWantRefs(t, e, b, 0, 3)
		ipWantImage(t, e, b, "p2-u", png)
		ipWantImage(t, e, b, "p3-u", png)

		e.clk.offset.Store(int64(25 * time.Hour))
		ipWantImage(t, e, b, "p3-u", png)
		var expired []store.ImageRef
		if err := e.DB.Where("group_id = ? AND image_key = ?", b.gid, "p2-u").Find(&expired).Error; err != nil || len(expired) != 1 || expired[0].ExpiresAt == nil {
			t.Fatalf("p2 refs %+v, %v", expired, err)
		}
		files, err := filepath.Glob(filepath.Join(e.ImagesDir, "*", "p3-u.png"))
		if err != nil || len(files) != 1 {
			t.Fatalf("files %v, %v", files, err)
		}
		if err := os.Remove(files[0]); err != nil {
			t.Fatal(err)
		}
		ipWantImage(t, e, e.a, "p1-u", png)
		ipWantImage(t, e, e.a, "p2-u", png)

		want := ipGet(t, e, b.owner, b.gid, "nope-u")
		if want.code != http.StatusNotFound || want.reason != "image_not_found" {
			t.Fatalf("not in the pool: %+v", want)
		}
		for _, c := range []struct{ name, key string }{{"no ref", "p1-u"}, {"ref expired", "p2-u"}, {"file gone", "p3-u"}} {
			if got := ipGet(t, e, b.owner, b.gid, c.key); got != want {
				t.Errorf("%s: %+v, want %+v", c.name, got, want)
			}
		}
	})

	t.Run("invalid_key", func(t *testing.T) {
		e := ipStart(t, -1006305, true)
		for _, key := range []string{"a.b", "a:b", strings.Repeat("a", 71)} {
			if got := ipGet(t, e, e.owner, e.gid, key); got.code != http.StatusUnprocessableEntity {
				t.Errorf("%s: %+v", key, got)
			}
		}
		if got := ipGet(t, e, e.owner, e.gid, strings.Repeat("a", 70)); got.code != http.StatusNotFound {
			t.Errorf("70 characters: %+v", got)
		}
	})

	t.Run("seen_by_own_execution", func(t *testing.T) {
		e := ipStart(t, -1006306, true)
		b := e.ipAddGroup(t, -1006307)
		e.ipBlueprint(t, e.a, "stored")
		bpB := e.ipBlueprint(t, b, "metadata")
		m55Photo1(t, e.plEnv, "p1")
		e.ipRun(t, b, m55Photo("p1", 300, 200), 1)
		png := e.ipSent(t, e.ipRun(t, e.a, m55Photo("p1", 300, 200), 1))["photo"]
		ipWantImage(t, e, e.a, "p1-u", png)
		ipWantImage(t, e, b, "p1-u", nil)

		rs := e.WaitRecords(t, b.gid, 1, plWait)
		e.ipAs(b, func() {
			tr := e.m55Dry(t, b.owner, bpB, e.m55StoredChain(m55Source("message", m55ImagesOn), "metadata"), m55Rec(rs[0].ID), nil).ok(t, "dry run")
			if sent := e.ipSent(t, tr); !bytes.Equal(sent["photo"], png) {
				t.Fatalf("dry run sent %d images, or the photos differ", len(sent))
			}
		})
		ipWantImage(t, e, b, "p1-u", nil)

		e.ipRun(t, b, m55Photo("p1", 300, 200), 2)
		ipWantImage(t, e, b, "p1-u", png)
		m55NoToken(t, e.plEnv, e.seen)
	})

	t.Run("api_definition", func(t *testing.T) {
		b, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		pathLine := regexp.MustCompile(`^  (/\S*):$`)
		methodLine := regexp.MustCompile(`^    (get|put|post|delete|options|head|patch|trace):$`)
		methods := map[string][]string{}
		path := ""
		for _, l := range strings.Split(string(b), "\n") {
			if m := pathLine.FindStringSubmatch(l); m != nil {
				path = m[1]
			} else if m := methodLine.FindStringSubmatch(l); m != nil && slices.Contains(strings.Split(path, "/"), "images") {
				methods[path] = append(methods[path], m[1])
			}
		}
		if len(methods) == 0 {
			t.Fatal("no image path found")
		}
		for p, ms := range methods {
			if !strings.Contains(p, "/{group_id}/") || !slices.Equal(ms, []string{"get"}) {
				t.Errorf("%s: %v", p, ms)
			}
		}
	})
}

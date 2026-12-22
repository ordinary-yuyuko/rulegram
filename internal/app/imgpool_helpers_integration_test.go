//go:build integration

package app_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

type ipGroup struct {
	chat, gid int64
	owner     *http.Client
}

type ipEnv struct {
	*plEnv
	seen *m55Seen
	clk  *m55Clock
	a    ipGroup
}

func ipStart(t *testing.T, chat int64, storeA bool) *ipEnv {
	t.Helper()
	pe, seen, clk := m55StoreStart(t, chat, false)
	e := &ipEnv{plEnv: pe, seen: seen, clk: clk, a: ipGroup{chat, pe.gid, pe.owner}}
	e.ipStorage(t, e.a, storeA)
	return e
}

func (e *ipEnv) ipStorage(t *testing.T, g ipGroup, on bool) {
	t.Helper()
	m55GroupGrants(t, e.plEnv, e.root, g.gid, map[string]bool{"image_storage": on}).want(t, "setGroupGrants", http.StatusOK)
}

func (e *ipEnv) ipAddGroup(t *testing.T, chat int64) ipGroup {
	t.Helper()
	return ipGroup{chat, e.addGroup(t, chat, models.ChatTypeSupergroup, plainUserID), e.plain}
}

func (e *ipEnv) ipAs(g ipGroup, f func()) {
	gid, owner := e.gid, e.owner
	e.gid, e.owner = g.gid, g.owner
	defer func() { e.gid, e.owner = gid, owner }()
	f()
}

func (e *ipEnv) ipBlueprint(t *testing.T, g ipGroup, storage string) (id int64) {
	t.Helper()
	e.ipAs(g, func() {
		e.seq++
		id = e.bpCreate(t, e.owner, "ip"+strconv.Itoa(e.seq)).ID
		e.save(t, id, 1, e.m55StoredChain(m55Source("message", m55ImagesOn), storage))
		e.setEnabled(t, id, true)
	})
	return id
}

func (e *ipEnv) ipRun(t *testing.T, g ipGroup, m models.Message, n int) records.Trace {
	t.Helper()
	if m.From == nil {
		m.From = plFrom(plMemberID, "Dee")
	}
	e.TG.PushGroupMessage(g.chat, m)
	rs := e.WaitRecords(t, g.gid, n, plWait)
	r := e.call(t, g.owner, http.MethodGet, "/api/groups/"+gcIDs(g.gid)+"/records/"+gcIDs(rs[len(rs)-1].ID), nil)
	r.want(t, "getExecutionRecord", http.StatusOK)
	var out plDetailJSON
	mustJSON(t, r.body, &out)
	return out.Trace
}

type ipFetch struct{ getFile, downloads int }

func (e *ipEnv) ipFetched(fileID string) ipFetch {
	f := ipFetch{downloads: e.TG.Downloads(fileID)}
	for _, c := range e.TG.Calls("getFile") {
		if c.Params["file_id"] == fileID {
			f.getFile++
		}
	}
	return f
}

type ipCount struct{ images, refs, marks int64 }

func (e *ipEnv) ipRows(t *testing.T) ipCount {
	t.Helper()
	var c ipCount
	for _, q := range []struct {
		model any
		n     *int64
	}{{&store.PoolImage{}, &c.images}, {&store.ImageRef{}, &c.refs}, {&store.OversizeMark{}, &c.marks}} {
		if err := e.DB.Model(q.model).Count(q.n).Error; err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func (e *ipEnv) ipSent(t *testing.T, tr records.Trace) map[string][]byte {
	t.Helper()
	pngs := map[string][]byte{}
	for _, im := range fakellm.Images(m55LastBody(e.plEnv, "jev"), fakellm.ProtocolJev) {
		pngs[im.Ref] = im.PNG
	}
	kinds := map[string]string{}
	for _, it := range tr.Images {
		kinds[it.ID] = it.Kind
	}
	out := map[string][]byte{}
	for _, st := range m55Decisions(tr) {
		if st.Decision.Images == nil {
			continue
		}
		for _, s := range st.Decision.Images.Sent {
			if len(pngs[s.Ref]) == 0 || kinds[s.Image] == "" {
				t.Fatalf("sent %+v not in the request or the trace", s)
			}
			out[kinds[s.Image]] = pngs[s.Ref]
		}
	}
	return out
}

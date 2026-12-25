//go:build integration

package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groupkv/kvtest"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type gkvClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *gkvClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *gkvClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *gkvClock) atLeast(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if at.After(c.now) {
		c.now = at
	}
}

type gkvSleeper struct {
	clk  *gkvClock
	mu   sync.Mutex
	gate chan struct{}
}

func (s *gkvSleeper) sleep(ctx context.Context, d time.Duration) error {
	at := s.clk.Now().Add(d)
	s.mu.Lock()
	g := s.gate
	s.mu.Unlock()
	if g != nil {
		select {
		case <-g:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.clk.atLeast(at)
	return ctx.Err()
}

func (s *gkvSleeper) hold() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gate == nil {
		s.gate = make(chan struct{})
	}
}

func (s *gkvSleeper) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gate != nil {
		close(s.gate)
		s.gate = nil
	}
}

type gkvWriter struct {
	id      int64
	version int
}

type gkvEnv struct {
	*plEnv
	clk     *gkvClock
	sl      *gkvSleeper
	actives map[int64][]int64
	writers map[int64]gkvWriter
}

func gkvStart(t *testing.T, chat int64) *gkvEnv {
	t.Helper()
	return gkvStartWith(t, chat, nil)
}

func gkvStartWith(t *testing.T, chat int64, tune func(o *testutil.AppOptions, clk *gkvClock)) *gkvEnv {
	t.Helper()
	clk := &gkvClock{now: time.Now().UTC()}
	sl := &gkvSleeper{clk: clk}
	pe := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneGroupKV = func(g *groupkv.Options) { g.Clock, g.Sleep = clk.Now, sl.sleep }
		if tune != nil {
			tune(o, clk)
		}
	})
	e := &gkvEnv{plEnv: pe, clk: clk, sl: sl, actives: map[int64][]int64{}, writers: map[int64]gkvWriter{}}
	t.Cleanup(sl.release)
	return e
}

func (e *gkvEnv) gkvLimits(t *testing.T, gid int64, s groupkv.GroupSettings) {
	t.Helper()
	if err := e.GroupKV.SetGroup(context.Background(), gid, s); err != nil {
		t.Fatal(err)
	}
	e.clk.Add(time.Second)
}

func gkvRate(rate, burst int) groupkv.GroupSettings {
	return groupkv.GroupSettings{Rate: &rate, Burst: &burst}
}

func gkvItems(n int) groupkv.GroupSettings { return groupkv.GroupSettings{ItemLimit: &n} }

func (e *gkvEnv) gkvTurn(t *testing.T, gid int64) (issued, served int64) {
	t.Helper()
	vs, err := e.Valkey.HMGet(context.Background(), kv.TurnKey(gid), "issued", "served").Result()
	if err != nil {
		t.Fatal(err)
	}
	n := func(v any) int64 {
		s, _ := v.(string)
		i, _ := strconv.ParseInt(s, 10, 64)
		return i
	}
	return n(vs[0]), n(vs[1])
}

func (e *gkvEnv) gkvWaitIssued(t *testing.T, gid, n int64) {
	t.Helper()
	eventually(t, "turns issued", func() bool { got, _ := e.gkvTurn(t, gid); return got >= n })
}

func (e *gkvEnv) gkvPush(chat int64, from *models.User, n int) {
	for range n {
		e.TG.PushGroupMessage(chat, models.Message{Text: "hi", From: from})
	}
}

func (e *gkvEnv) gkvDetails(t *testing.T, gid int64, owner *http.Client, rs []store.ExecutionRecord) []plDetailJSON {
	t.Helper()
	var out []plDetailJSON
	e.gkvAs(gid, owner, e.chat, func() {
		for _, r := range rs {
			out = append(out, e.detail(t, owner, r.ID))
		}
	})
	return out
}

func gkvNodeWait(id, kind, ref, command string, maxWait int) map[string]any {
	n := gkvNode(id, kind, ref, command)
	n["config"].(map[string]any)["max_wait"] = maxWait
	return n
}

func gkvPos() map[string]any { return map[string]any{"x": 0, "y": 0} }

func gkvNode(id, kind, ref, command string) map[string]any {
	return map[string]any{"id": id, "kind": kind, "ref": ref, "name": "KV" + id, "position": gkvPos(),
		"config": gkvConfig(command)}
}

func gkvConfig(line string) map[string]any {
	c := kvtest.Config(line)
	c["max_wait"] = 10
	return c
}

func gkvCond(id, expr string) map[string]any {
	return map[string]any{"id": id, "kind": "condition", "ref": id, "name": "条件" + id, "position": gkvPos(), "config": map[string]any{"expr": expr}}
}

func gkvSink() map[string]any {
	return map[string]any{"id": "r1", "kind": "record_sink", "ref": "r1", "name": "记录", "position": gkvPos(), "config": map[string]any{"image_storage": "metadata"}}
}

func gkvEdge(id, from, fromPort, to, toPort string) map[string]any {
	return map[string]any{"id": id, "from": map[string]any{"node": from, "port": fromPort}, "to": map[string]any{"node": to, "port": toPort}}
}

func gkvChain(kind, command string, sender bool) map[string]any {
	es := []any{gkvEdge("e1", "src", "out", "k", "in"), gkvEdge("e2", "k", "out", "r1", "in")}
	if sender {
		es = append(es, gkvEdge("d1", "src", "sender", "k", "src.sender"))
	}
	return map[string]any{"schema": 2, "nodes": []any{plSource(false, false, false), gkvNode("k", kind, "kvdb1", command), gkvSink()}, "edges": es}
}

func gkvBranch(kind, command, expr string) map[string]any {
	ns := []any{plSource(false, false, false), gkvNode("k", kind, "kvdb1", command), gkvCond("c", expr),
		plLabels("yes", "yes"), plLabels("no", "no"), gkvSink()}
	es := []any{
		gkvEdge("e1", "src", "out", "k", "in"), gkvEdge("e2", "k", "out", "c", "in"),
		gkvEdge("e3", "c", "yes", "yes", "in"), gkvEdge("e4", "c", "no", "no", "in"),
		gkvEdge("e5", "yes", "out", "r1", "in"), gkvEdge("e6", "no", "out", "r1", "in"),
		gkvEdge("d1", "src", "sender", "k", "src.sender"), gkvEdge("d2", "k", "result", "c", "kvdb1"),
	}
	return map[string]any{"schema": 2, "nodes": ns, "edges": es}
}

func (e *gkvEnv) gkvAlso(t *testing.T, g map[string]any) int64 {
	t.Helper()
	e.seq++
	d := e.bpCreate(t, e.owner, "gkv"+strconv.Itoa(e.seq))
	e.save(t, d.ID, 1, g)
	e.setEnabled(t, d.ID, true)
	e.active = append(e.active, d.ID)
	return d.ID
}

func gkvUser(id int64, name string) *models.User { return &models.User{ID: id, FirstName: name} }

func (e *gkvEnv) gkvRun(t *testing.T, from *models.User, added int) []plDetailJSON {
	t.Helper()
	before := e.recordCount(t)
	e.TG.PushGroupMessage(e.chat, models.Message{Text: "hi", From: from})
	rs := e.WaitRecords(t, e.gid, before+added, plWait)
	e.WaitIdle(t)
	var out []plDetailJSON
	for _, r := range rs[len(rs)-added:] {
		out = append(out, e.detail(t, e.owner, r.ID))
	}
	return out
}

func (e *gkvEnv) gkvFail(t *testing.T, id int64, from *models.User) records.Trace {
	t.Helper()
	before := len(e.traces(t, id))
	e.TG.PushGroupMessage(e.chat, models.Message{Text: "hi", From: from})
	ts := e.waitTraces(t, id, before+1)
	e.WaitIdle(t)
	return e.trace(t, id, ts[0].ID).Trace
}

func gkvStep(t *testing.T, tr records.Trace, node string) records.Step {
	t.Helper()
	for _, s := range tr.Steps {
		if s.NodeID == node {
			return s
		}
	}
	t.Fatalf("no step %s in %+v", node, tr.Steps)
	return records.Step{}
}

func (e *gkvEnv) gkvExec(t *testing.T, svc *groupkv.Service, gid int64, line string, write bool) (groupkv.Result, error) {
	t.Helper()
	cmd, args, err := kvtest.Line(line)
	if err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	return svc.Exec(context.Background(), groupkv.Request{GroupID: gid, Cmd: cmd, Args: args})
}

func (e *gkvEnv) gkvMust(t *testing.T, gid int64, line string, write bool) groupkv.Result {
	t.Helper()
	res, err := e.gkvExec(t, e.GroupKV, gid, line, write)
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return res
}

func (e *gkvEnv) gkvAs(gid int64, owner *http.Client, chat int64, f func()) {
	g, o, c, a := e.gid, e.owner, e.chat, e.active
	e.gid, e.owner, e.chat, e.active = gid, owner, chat, e.actives[gid]
	defer func() {
		e.actives[gid] = e.active
		e.gid, e.owner, e.chat, e.active = g, o, c, a
	}()
	f()
}

func (e *gkvEnv) gkvWrite(t *testing.T, line string) records.KVResult {
	t.Helper()
	g := gkvChain("kv_write", line, false)
	b, ok := e.writers[e.gid]
	if !ok {
		b.id, b.version = e.only(t, g)
		e.writers[e.gid] = b
	} else {
		e.save(t, b.id, b.version, g)
		b.version++
		e.writers[e.gid] = b
		if !slices.Equal(e.active, []int64{b.id}) {
			e.setEnabled(t, b.id, true)
			for _, old := range e.active {
				if old != b.id {
					e.setEnabled(t, old, false)
				}
			}
			e.active = []int64{b.id}
		}
	}
	d := e.gkvRun(t, gkvUser(42, "Dee"), 1)[0]
	st := gkvStep(t, d.Trace, "k")
	if st.Status != records.StatusOK || st.KV == nil || st.KV.Result == nil {
		t.Fatalf("%s: step %+v", line, st)
	}
	return *st.KV.Result
}

type gkvResp struct {
	gcResp
	retryAfter string
}

func (e *gkvEnv) gkvHTTP(t *testing.T, c *http.Client, method, path string, body any) gkvResp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.BaseURL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return gkvResp{gcResp: gcResp{code: resp.StatusCode, body: out, reason: resp.Header.Get("X-Madoumaki-Reason")}, retryAfter: resp.Header.Get("Retry-After")}
}

func gkvAPI(gid int64, rest string, q url.Values) string {
	p := "/api/groups/" + strconv.FormatInt(gid, 10) + rest
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return p
}

type gkvStatusJSON struct {
	Used     int64 `json:"used"`
	Limit    int   `json:"limit"`
	Full     bool  `json:"full"`
	Disabled bool  `json:"disabled"`
}

type gkvEntryJSON struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	Items     int64      `json:"items"`
	ExpiresAt *time.Time `json:"expires_at"`
	Value     *string    `json:"value"`
}

type gkvMemberJSON struct {
	Member string  `json:"member"`
	Value  *string `json:"value"`
}

type gkvPageJSON[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

type gkvEditJSON struct {
	Result records.KVResult `json:"result"`
	Status gkvStatusJSON    `json:"status"`
}

func (e *gkvEnv) gkvResetRate(t *testing.T, gid int64) {
	t.Helper()
	if err := e.Valkey.Del(context.Background(), kv.GroupKVWriteRateKey(gid), kv.GroupKVReadRateKey(gid)).Err(); err != nil {
		t.Fatal(err)
	}
}

func (e *gkvEnv) gkvStatus(t *testing.T, c *http.Client, gid int64) gkvStatusJSON {
	t.Helper()
	r := e.gkvHTTP(t, c, http.MethodGet, gkvAPI(gid, "/kv", nil), nil)
	r.want(t, "getGroupKV", http.StatusOK)
	var st gkvStatusJSON
	mustJSON(t, r.body, &st)
	return st
}

func (e *gkvEnv) gkvEntries(t *testing.T, c *http.Client, gid int64, q url.Values) gkvPageJSON[gkvEntryJSON] {
	t.Helper()
	r := e.gkvHTTP(t, c, http.MethodGet, gkvAPI(gid, "/kv/entries", q), nil)
	r.want(t, "listGroupKVEntries", http.StatusOK)
	var p gkvPageJSON[gkvEntryJSON]
	mustJSON(t, r.body, &p)
	return p
}

func (e *gkvEnv) gkvEntry(t *testing.T, c *http.Client, gid int64, name string) (gkvResp, gkvEntryJSON) {
	t.Helper()
	r := e.gkvHTTP(t, c, http.MethodGet, gkvAPI(gid, "/kv/entry", url.Values{"name": {name}}), nil)
	var en gkvEntryJSON
	if r.code == http.StatusOK {
		mustJSON(t, r.body, &en)
	}
	return r, en
}

func (e *gkvEnv) gkvMembers(t *testing.T, c *http.Client, gid int64, q url.Values) (gkvResp, gkvPageJSON[gkvMemberJSON]) {
	t.Helper()
	r := e.gkvHTTP(t, c, http.MethodGet, gkvAPI(gid, "/kv/members", q), nil)
	var p gkvPageJSON[gkvMemberJSON]
	if r.code == http.StatusOK {
		mustJSON(t, r.body, &p)
	}
	return r, p
}

func (e *gkvEnv) gkvEdit(t *testing.T, c *http.Client, gid int64, body map[string]any) (gkvResp, gkvEditJSON) {
	t.Helper()
	r := e.gkvHTTP(t, c, http.MethodPost, gkvAPI(gid, "/kv/edit", nil), body)
	var out gkvEditJSON
	if r.code == http.StatusOK {
		mustJSON(t, r.body, &out)
	}
	return r, out
}

func (e *gkvEnv) gkvMustEdit(t *testing.T, c *http.Client, gid int64, body map[string]any) gkvEditJSON {
	t.Helper()
	r, out := e.gkvEdit(t, c, gid, body)
	r.want(t, "editGroupKV", http.StatusOK)
	return out
}

func (e *gkvEnv) gkvClear(t *testing.T, c *http.Client, gid int64) (gkvResp, int64) {
	t.Helper()
	r := e.gkvHTTP(t, c, http.MethodPost, gkvAPI(gid, "/kv/clear", nil), map[string]any{})
	var out struct {
		DeletedItems int64 `json:"deleted_items"`
	}
	if r.code == http.StatusOK {
		mustJSON(t, r.body, &out)
	}
	return r, out.DeletedItems
}

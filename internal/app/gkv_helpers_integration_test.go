//go:build integration

package app_test

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/groupkv"
	"github.com/madousho-ai/rulegram/internal/records"
	"github.com/madousho-ai/rulegram/internal/testutil"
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

type gkvEnv struct {
	*plEnv
	clk *gkvClock
}

func gkvStart(t *testing.T, chat int64) *gkvEnv {
	t.Helper()
	clk := &gkvClock{now: time.Now().UTC()}
	pe := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneGroupKV = func(g *groupkv.Options) { g.Clock = clk.Now }
	})
	return &gkvEnv{plEnv: pe, clk: clk}
}

func gkvPos() map[string]any { return map[string]any{"x": 0, "y": 0} }

func gkvNode(id, kind, ref, command string) map[string]any {
	return map[string]any{"id": id, "kind": kind, "ref": ref, "name": "KV" + id, "position": gkvPos(),
		"config": map[string]any{"command": command, "max_wait": 10}}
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
	cmd, issues := groupkv.Parse(line, write)
	if len(issues) > 0 {
		t.Fatalf("parse %q: %+v", line, issues)
	}
	args := make([][]byte, len(cmd.Args))
	for i, a := range cmd.Args {
		args[i] = []byte(a.Text)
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
	g, o, c := e.gid, e.owner, e.chat
	e.gid, e.owner, e.chat = gid, owner, chat
	defer func() { e.gid, e.owner, e.chat = g, o, c }()
	f()
}

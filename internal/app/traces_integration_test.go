//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/httpapi"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

type trDetailJSON struct {
	Trace records.Trace    `json:"trace"`
	Graph *json.RawMessage `json:"graph"`
}

func (e *plEnv) traces(t *testing.T, id int64) []records.TraceSummary {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(id), "traces"), nil)
	r.want(t, "listBlueprintTraces", http.StatusOK)
	var out struct {
		Items []records.TraceSummary `json:"items"`
	}
	mustJSON(t, r.body, &out)
	return out.Items
}

func (e *plEnv) waitTraces(t *testing.T, id int64, n int) []records.TraceSummary {
	t.Helper()
	var ts []records.TraceSummary
	eventually(t, "temporary traces", func() bool { ts = e.traces(t, id); return len(ts) >= n })
	return ts
}

func (e *plEnv) trace(t *testing.T, id int64, traceID string) trDetailJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(id), "traces", traceID), nil)
	r.want(t, "getBlueprintTrace", http.StatusOK)
	var out trDetailJSON
	mustJSON(t, r.body, &out)
	return out
}

func (e *plEnv) debug(t *testing.T, id int64, on bool) bpDetailJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(id)), map[string]any{"debug": on})
	r.want(t, "updateBlueprint debug", http.StatusOK)
	var d bpDetailJSON
	mustJSON(t, r.body, &d)
	return d
}

func TestTraces(t *testing.T) {
	const chat = int64(-1006901)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	bp, _ := e.only(t, e.jevChain("trace", plSource(false, true, false)))
	const marker = "MARKER-9a3e5d71-trace"

	t.Run("AS1 AS8 密钥无效：没有执行记录，临时执行日志有一条，日志里没有消息内容", func(t *testing.T) {
		e.up.Script(fakellm.Step{Status: http.StatusUnauthorized, Body: `{"error":{"code":"unauthorized","message":"bad key"}}`, Delay: 30 * time.Millisecond})
		e.push(models.Message{Text: "转账 " + marker})
		ts := e.waitTraces(t, bp, 1)
		e.WaitIdle(t)
		if e.recordCount(t) != 0 {
			t.Fatal("failed run wrote an execution record")
		}
		s := ts[0]
		if s.KeptFor != records.KeptForFailed || s.Outcome != records.OutcomeFailed || s.FailedNode == nil || *s.FailedNode != "d1" || s.QueuedMS == nil || *s.QueuedMS < 0 ||
			s.Error == nil || s.Error.Category != runner.CategoryUpstream || s.Error.Reason != "invalid_key" {
			t.Fatalf("summary: %+v error %+v", s, s.Error)
		}
		d := e.trace(t, bp, s.ID)
		tr := d.Trace
		if tr.Snapshot.Message == nil || !strings.Contains(string(tr.Snapshot.Message.Text), marker) {
			t.Fatalf("snapshot: %+v", tr.Snapshot)
		}
		last := tr.Steps[len(tr.Steps)-1]
		if last.NodeID != "d1" || last.Status != records.StatusFailed || last.Decision == nil || len(last.Decision.Material) == 0 || last.Decision.KeyType != "platform" {
			t.Fatalf("failed step: %+v decision %+v", last, last.Decision)
		}
		if tr.DurationMS < 30 || last.DurationMS < 30 {
			t.Fatalf("durations %d / %d", tr.DurationMS, last.DurationMS)
		}
		if d.Graph == nil || !strings.Contains(string(*d.Graph), `"d1"`) {
			t.Fatal("trace detail without the graph")
		}
		e.waitLog(t, `"category":"upstream"`, 1)
		log := e.log.String()
		if !strings.Contains(log, `"reason":"invalid_key"`) || strings.Contains(log, marker) {
			t.Fatal("log lacks the failure category or contains the message")
		}
		e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(bp), "traces", "nope"), nil).want(t, "unknown trace", http.StatusNotFound)
		e.call(t, e.plain, http.MethodGet, bpPath(e.gid, gcIDs(bp), "traces"), nil).want(t, "unrelated user", http.StatusNotFound)
	})

	t.Run("AS2 调试模式关着时成功的执行不留", func(t *testing.T) {
		before := len(e.traces(t, bp))
		e.push(models.Message{Text: "fine"})
		e.WaitRecords(t, e.gid, 1, plWait)
		e.WaitIdle(t)
		if len(e.traces(t, bp)) != before {
			t.Fatal("successful run left a temporary trace")
		}
	})

	t.Run("AS3 调试模式开着时成功的都留", func(t *testing.T) {
		ended := e.bp(t, "message", plGraph(plSource(false, true, false), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容")))
		d := e.debug(t, bp, true)
		if d.DebugUntil == nil {
			t.Fatal("debug_until not set")
		}
		e.debug(t, ended, true)
		before := len(e.traces(t, bp))
		e.push(models.Message{Text: "debugging"})
		e.WaitRecords(t, e.gid, 2, plWait)
		ts := e.waitTraces(t, bp, before+1)
		es := e.waitTraces(t, ended, 1)
		if ts[0].KeptFor != records.KeptForDebug || ts[0].Outcome != records.OutcomeEnded || !ts[0].Recorded {
			t.Fatalf("recorded debug trace: %+v", ts[0])
		}
		if es[0].KeptFor != records.KeptForDebug || es[0].Outcome != records.OutcomeEnded {
			t.Fatalf("ended debug trace: %+v", es[0])
		}
		e.debug(t, bp, false)
		e.setEnabled(t, ended, false)
	})

	t.Run("AS6 LLM上游不可用时这一步失败，上游没收到请求", func(t *testing.T) {
		path := "/api/root/llm-upstreams/" + gcIDs(e.jev)
		e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": false}).want(t, "disable upstream", http.StatusOK)
		before, calls := len(e.traces(t, bp)), e.decisions()
		e.push(models.Message{Text: "nowhere"})
		ts := e.waitTraces(t, bp, before+1)
		e.WaitIdle(t)
		if ts[0].Error == nil || ts[0].Error.Category != runner.CategoryUnavailable || ts[0].Error.Reason != "llm_upstream_disabled" {
			t.Fatalf("unavailable: %+v", ts[0].Error)
		}
		if e.decisions() != calls {
			t.Fatal("disabled upstream received a request")
		}
		e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": true}).want(t, "enable upstream", http.StatusOK)
	})

	t.Run("翻页：每页条数、第 2 页、超出末页、总条数", func(t *testing.T) {
		page := func(q string) ([]string, int) {
			r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(bp), "traces")+"?"+q, nil)
			r.want(t, "listBlueprintTraces "+q, http.StatusOK)
			var out struct {
				Items []records.TraceSummary `json:"items"`
				Total int                    `json:"total"`
			}
			mustJSON(t, r.body, &out)
			ids := make([]string, len(out.Items))
			for i, it := range out.Items {
				ids[i] = it.ID
			}
			return ids, out.Total
		}
		all, total := page("limit=100")
		if len(all) < 3 || total != len(all) {
			t.Fatalf("all %v total %d", all, total)
		}
		first, t1 := page("limit=2")
		second, t2 := page("limit=2&page=2")
		if !slices.Equal(first, all[:2]) || !slices.Equal(second, all[2:min(4, len(all))]) || t1 != total || t2 != total {
			t.Fatalf("pages %v %v of %v (totals %d %d)", first, second, all, t1, t2)
		}
		if past, n := page("limit=2&page=99"); len(past) != 0 || n != total {
			t.Fatalf("past the end %v total %d", past, n)
		}
		for _, q := range []string{"limit=101", "limit=0", "page=0"} {
			e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(bp), "traces")+"?"+q, nil).want(t, q, http.StatusUnprocessableEntity)
		}
	})

	t.Run("失败计数和清空临时执行日志", func(t *testing.T) {
		failedCount := func() int {
			r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/failed-traces", nil)
			r.want(t, "listFailedTraces", http.StatusOK)
			var out struct {
				Items []struct {
					BlueprintID int64 `json:"blueprint_id"`
					Count       int   `json:"count"`
				} `json:"items"`
			}
			mustJSON(t, r.body, &out)
			for _, it := range out.Items {
				if it.BlueprintID == bp {
					return it.Count
				}
			}
			return 0
		}
		want := 0
		for _, s := range e.traces(t, bp) {
			if s.KeptFor == records.KeptForFailed {
				want++
			}
		}
		if want == 0 || failedCount() != want {
			t.Fatalf("failed count %d, want %d", failedCount(), want)
		}
		e.call(t, e.plain, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/failed-traces", nil).want(t, "unrelated count", http.StatusNotFound)
		e.call(t, e.plain, http.MethodDelete, bpPath(e.gid, gcIDs(bp), "traces"), nil).want(t, "unrelated clear", http.StatusNotFound)
		e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(bp), "traces"), nil).want(t, "clearBlueprintTraces", http.StatusNoContent)
		if ts := e.traces(t, bp); len(ts) != 0 {
			t.Fatalf("traces left after clearing: %d", len(ts))
		}
		if n := failedCount(); n != 0 {
			t.Fatalf("failed count after clearing: %d", n)
		}
	})
}

func TestTracesClockAndTimeout(t *testing.T) {
	const chat = int64(-1006902)
	clock := newTestClock()
	e := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneBlueprint = func(b *blueprint.Options) { b.Clock = clock.Now }
		o.TuneRunner = func(r *runner.Options) { r.Clock = clock.Now; r.TaskTimeout = 2 * time.Second; r.MaxWait = 0 }
	})
	bp, _ := e.only(t, e.jevChain("clock", plSource(false, true, false)))

	t.Run("AS4 调试模式 24 小时后自动关", func(t *testing.T) {
		d := e.debug(t, bp, true)
		until, err := time.Parse(time.RFC3339, *d.DebugUntil)
		if err != nil || until.Sub(clock.Now()) < 24*time.Hour-time.Second || until.Sub(clock.Now()) > 24*time.Hour {
			t.Fatalf("debug_until %v (now %v)", d.DebugUntil, clock.Now())
		}
		e.push(models.Message{Text: "within"})
		e.WaitRecords(t, e.gid, 1, plWait)
		e.waitTraces(t, bp, 1)
		clock.Advance(24*time.Hour + time.Second)
		e.push(models.Message{Text: "after"})
		e.WaitRecords(t, e.gid, 2, plWait)
		e.WaitIdle(t)
		if n := len(e.traces(t, bp)); n != 1 {
			t.Fatalf("%d traces after debug expired, want 1", n)
		}
	})

	t.Run("AS7 SC-011 上游不响应时按任务总超时结束", func(t *testing.T) {
		arrived := make(chan struct{}, 1)
		e.up.Script(fakellm.Step{Delay: 30 * time.Second, Arrived: arrived})
		e.push(models.Message{Text: "hang"})
		select {
		case <-arrived:
		case <-time.After(plWait):
			t.Fatal("decision request never reached the upstream")
		}
		start := time.Now()
		var ts []records.TraceSummary
		if !testutil.Poll(3*time.Second, 20*time.Millisecond, func() bool {
			ts = e.traces(t, bp)
			return len(ts) >= 2
		}) {
			t.Fatalf("run still going %v after the request reached the upstream", time.Since(start))
		}
		if ts[0].Error == nil || ts[0].Error.Category != runner.CategoryTimeout || ts[0].FailedNode == nil || *ts[0].FailedNode != "d1" {
			t.Fatalf("timeout trace: %+v error %+v", ts[0], ts[0].Error)
		}
		e.WaitIdle(t)
	})
}

func TestTracesExpiredSummary(t *testing.T) {
	const chat = int64(-1006903)
	e := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneRunner = func(r *runner.Options) {
			r.Clock = func() time.Time { return time.Now().Add(3 * time.Second) }
			r.MaxWait = time.Second
		}
	})
	bp, _ := e.only(t, e.jevChain("expired", plSource(false, true, false)))
	calls := e.decisions()
	e.push(models.Message{Text: "late"})
	ts := e.waitTraces(t, bp, 1)
	e.WaitIdle(t)
	s := ts[0]
	if s.Outcome != records.OutcomeExpired || s.KeptFor != records.KeptForExpired || s.QueuedMS == nil || *s.QueuedMS < 3000 ||
		s.FailedNode != nil || s.Error != nil || s.Recorded {
		t.Fatalf("summary: %+v", s)
	}
	if e.decisions() != calls || e.recordCount(t) != 0 {
		t.Fatal("expired task executed")
	}

	api := humachi.New(chi.NewMux(), httpapi.NewAPIConfig("test"))
	httpapi.RegisterOperations(api, httpapi.Deps{})
	sum := api.OpenAPI().Components.Schemas.Map()["BlueprintTraceSummary"]
	if sum == nil || sum.Properties["queued_ms"] == nil ||
		!slices.Contains(sum.Properties["outcome"].Enum, any("expired")) || !slices.Contains(sum.Properties["kept_for"].Enum, any("expired")) {
		t.Fatal("BlueprintTraceSummary schema lacks queued_ms or the expired values")
	}
}

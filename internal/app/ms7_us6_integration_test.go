//go:build integration

package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/runner"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

const m7us6MaxWait = 400 * time.Millisecond

func m7us6Start(t *testing.T, chat int64) *plEnv {
	t.Helper()
	return plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		prev := o.Configure
		o.Configure = func(c *config.Config) {
			if prev != nil {
				prev(c)
			}
			c.Worker.Concurrency = 1
		}
		o.TuneRunner = func(r *runner.Options) { r.MaxWait = m7us6MaxWait }
	})
}

func (e *plEnv) m7us6Expired(t *testing.T, id int64) []records.TraceSummary {
	t.Helper()
	var out []records.TraceSummary
	for _, s := range e.traces(t, id) {
		if s.Outcome == records.OutcomeExpired {
			out = append(out, s)
		}
	}
	return out
}

func (e *plEnv) m7us6Rows(t *testing.T) [3]int64 {
	t.Helper()
	return [3]int64{
		countRows(t, e.AppEnv, &store.ExecutionRecord{}, "group_id = ?", e.gid),
		countRows(t, e.AppEnv, &store.ActionLog{}, "group_id = ?", e.gid),
		countRows(t, e.AppEnv, &store.UsageRecord{}, "group_id = ?", e.gid),
	}
}

func (e *plEnv) m7us6TGCalls() int {
	n := 0
	for _, m := range m5ActionMethods {
		n += len(e.TG.Calls(m, e.chat))
	}
	return n
}

func (e *plEnv) m7us6Block(t *testing.T, hold time.Duration) {
	t.Helper()
	arrived := make(chan struct{}, 1)
	e.up.Script(fakellm.Step{Delay: hold, Arrived: arrived})
	e.push(models.Message{Text: "blocker"})
	select {
	case <-arrived:
	case <-time.After(plWait):
		t.Fatal("blocker request never reached the upstream")
	}
}

func TestMS7US6(t *testing.T) {
	e := m7us6Start(t, -1007601)

	slow := e.bp(t, "message", e.jevChain("slow", plSource(false, false, false)))
	stop := e.bp(t, "message", plGraph(plSource(false, false, false), fdStop("s1", 240)))
	after := e.bp(t, "message", plGraph(plSource(false, false, false), plRecord("after")))
	off := e.bp(t, "message", plGraph(plSource(false, false, false), plRecord("off")))
	for _, id := range []int64{slow, stop, after} {
		e.setEnabled(t, id, true)
	}
	e.setEnabled(t, off, false)
	e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(slow)), map[string]any{"on_failure": "stop"}).want(t, "on_failure", http.StatusOK)

	const marker = "MARKER-us6-late"
	t.Run("US6/AS1-AS4 SC-007 排队超过上限：每张本来会执行的蓝图各一条过期放弃，什么都不做", func(t *testing.T) {
		rows := e.m7us6Rows(t)
		e.m7us6Block(t, 3*m7us6MaxWait)
		reqs, calls := e.decisions(), e.m7us6TGCalls()
		e.push(models.Message{Text: "广告 " + marker})
		e.WaitIdle(t)
		rows[2]++
		if got := e.m7us6Rows(t); got != rows {
			t.Fatalf("rows %v → %v", rows, got)
		}
		if n := e.decisions(); n != reqs {
			t.Fatalf("%d upstream requests for the expired task", n-reqs)
		}
		if n := e.m7us6TGCalls(); n != calls {
			t.Fatalf("%d Telegram calls for the expired task", n-calls)
		}
		total := 0
		for _, id := range []int64{slow, stop, after} {
			ex := e.m7us6Expired(t, id)
			if len(ex) != 1 {
				t.Fatalf("blueprint %d has %d expired traces", id, len(ex))
			}
			total++
			s := ex[0]
			if s.KeptFor != records.KeptForExpired || s.QueuedMS == nil || *s.QueuedMS <= m7us6MaxWait.Milliseconds() || s.FailedNode != nil || s.Error != nil {
				t.Fatalf("summary %+v", s)
			}
			tr := e.trace(t, id, s.ID).Trace
			if len(tr.Steps) != 0 || tr.Snapshot.Message == nil || !strings.Contains(string(tr.Snapshot.Message.Text), marker) || tr.VersionID != 0 || tr.Version != 2 || tr.StoppedFolder {
				t.Fatalf("trace %+v", tr)
			}
		}
		if len(e.traces(t, off)) != 0 {
			t.Fatal("disabled blueprint got a trace")
		}
		if total != 3 {
			t.Fatalf("total %d", total)
		}
		e.waitLog(t, `"msg":"runner task expired"`, 1)
		if strings.Contains(e.log.String(), marker) {
			t.Fatal("log contains the message")
		}
	})

	t.Run("US6/AS5 没超过上限照常执行，执行链带排队时长", func(t *testing.T) {
		e.debug(t, slow, true)
		before := len(e.traces(t, slow))
		e.push(models.Message{Text: "on time"})
		ts := e.waitTraces(t, slow, before+1)
		e.WaitIdle(t)
		s := ts[0]
		if s.Outcome == records.OutcomeExpired || s.QueuedMS == nil || *s.QueuedMS > m7us6MaxWait.Milliseconds() {
			t.Fatalf("summary %+v", s)
		}
		tr := e.trace(t, slow, s.ID).Trace
		if tr.QueuedMS == nil || len(tr.Steps) == 0 {
			t.Fatalf("trace %+v", tr)
		}
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		e.waitLog(t, `"queued_ms"`, 2)
		e.debug(t, slow, false)
	})

	t.Run("US6/AS7 任务暂存没了：只记程序日志", func(t *testing.T) {
		before := len(e.m7us6Expired(t, after))
		e.m7us6Block(t, 3*m7us6MaxWait)
		e.push(models.Message{Text: "lost"})
		eventually(t, "two staged tasks", func() bool { return len(e.taskKeys(t)) >= 2 })
		for _, k := range e.taskKeys(t) {
			if err := e.Valkey.Del(t.Context(), k).Err(); err != nil {
				t.Fatal(err)
			}
		}
		e.WaitIdle(t)
		e.waitLog(t, "runner staging missing", 1)
		if n := len(e.m7us6Expired(t, after)); n != before {
			t.Fatalf("%d expired traces after staging was lost", n-before)
		}
	})

	t.Run("US6/AS6 N 秒后删除不看排队时间", func(t *testing.T) {
		for _, id := range []int64{slow, stop, after} {
			e.setEnabled(t, id, false)
		}
		id := e.bp(t, "message", m5Chain([]map[string]any{m5Send("sm1", "稍后删除", map[string]any{"delete_after": 2})}))
		e.setEnabled(t, id, true)
		e.debug(t, id, true)
		e.push(models.Message{Text: "hi"})
		a := m5Step(t, e.msLastTrace(t, id, 1), "sm1").Action
		if a == nil || a.Result != "ok" || a.MessageID == nil {
			t.Fatalf("send %+v", a)
		}
		e.WaitIdleScheduled(t)
		if e.TG.HasMessage(e.chat, *a.MessageID) {
			t.Fatal("delayed delete did not run")
		}
	})
}

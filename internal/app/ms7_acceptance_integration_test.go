//go:build integration

package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/runner"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

func m7Start(t *testing.T, chat int64, tune func(*testutil.AppOptions)) *plEnv {
	t.Helper()
	return plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		if tune != nil {
			tune(o)
		}
		inner := o.Configure
		o.Configure = func(c *config.Config) {
			if inner != nil {
				inner(c)
			}
			c.LLM.MaxRetries = 2
			c.LLM.RetryBackoff = 100 * time.Millisecond
		}
	})
}

func (e *plEnv) m7Trace(t *testing.T, bp int64, n int) records.Trace {
	t.Helper()
	ts := e.waitTraces(t, bp, n)
	return e.trace(t, bp, ts[0].ID).Trace
}

func m7Attempts(t *testing.T, tr records.Trace, nodeID string) []records.Attempt {
	t.Helper()
	s := m5Step(t, tr, nodeID)
	if s.Decision == nil {
		t.Fatalf("step %s has no decision", nodeID)
	}
	return s.Decision.Attempts
}

func (e *plEnv) m7UsageRows(t *testing.T) int {
	t.Helper()
	return int(countRows(t, e.AppEnv, &store.UsageRecord{}, "group_id = ?", e.gid))
}

func m7WithinTaskTimeout(t *testing.T, tr records.Trace, nodeID string, taskTimeout time.Duration) {
	t.Helper()
	if d := time.Duration(m5Step(t, tr, nodeID).DurationMS) * time.Millisecond; d > taskTimeout+500*time.Millisecond {
		t.Fatalf("decision step took %v, task timeout %v", d, taskTimeout)
	}
}

func (e *plEnv) m7NoRequests(t *testing.T, fn func()) {
	t.Helper()
	reqs, rows := len(e.up.Requests()), e.m7UsageRows(t)
	fn()
	if got := len(e.up.Requests()); got != reqs {
		t.Fatalf("upstream got %d requests", got-reqs)
	}
	if got := e.m7UsageRows(t); got != rows {
		t.Fatalf("%d usage records written", got-rows)
	}
}

func m7Outcomes(as []records.Attempt) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.Outcome
	}
	return out
}

func m7Fail(status int, header http.Header) fakellm.Step {
	return fakellm.Step{Status: status, Header: header, Body: `{"error":{"message":"scripted"}}`}
}

func m7Equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestMS7Acceptance(t *testing.T) {
	t.Run("US1", func(t *testing.T) {
		t.Run("默认任务超时", m7US1Default)
		t.Run("短任务超时", m7US1Short)
	})
}

func m7US1Default(t *testing.T) {
	const taskTimeout = 2 * time.Minute
	e := m7Start(t, -1007101, nil)
	bp := e.m5Enable(t, "", e.jevChain("retry", plSource(false, false, false)))[0]
	traces := 0
	next := func(text string) records.Trace {
		t.Helper()
		traces++
		e.push(models.Message{Text: text})
		tr := e.m7Trace(t, bp, traces)
		e.WaitIdle(t)
		return tr
	}

	t.Run("503 两次后成功", func(t *testing.T) {
		rows, recs := e.m7UsageRows(t), e.recordCount(t)
		e.up.Script(m7Fail(503, nil), m7Fail(503, nil))
		tr := next("retry ok")
		as := m7Attempts(t, tr, "d1")
		if got := m7Outcomes(as); !m7Equal(got, []string{llmclient.KindUpstreamError, llmclient.KindUpstreamError, "ok"}) {
			t.Fatalf("attempts %v", got)
		}
		for _, a := range as {
			if a.StartedAt.IsZero() || a.Requests == nil || *a.Requests != 1 || a.Stop != "" {
				t.Fatalf("attempt %+v", a)
			}
		}
		if tr.Outcome != records.OutcomeEnded || e.recordCount(t) != recs+1 || e.m7UsageRows(t) != rows+3 {
			t.Fatalf("outcome %s records %d usage %d", tr.Outcome, e.recordCount(t)-recs, e.m7UsageRows(t)-rows)
		}
		m7WithinTaskTimeout(t, tr, "d1", taskTimeout)
	})

	t.Run("一直 503 共 3 次后失败", func(t *testing.T) {
		ids := e.m5Enable(t, store.OnFailureContinue,
			plGraph(plSource(false, false, false), plRecord("before"), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱")),
			e.jevChain("after", plSource(false, false, false)))
		defer func() { bp = e.m5Enable(t, "", e.jevChain("retry", plSource(false, false, false)))[0]; traces = 0 }()
		recs, reqs := e.recordCount(t), e.decisions()
		e.up.Script(m7Fail(503, nil), m7Fail(503, nil), m7Fail(503, nil))
		e.push(models.Message{Text: "always 503"})
		tr := e.m7Trace(t, ids[0], 1)
		e.waitTraces(t, ids[1], 1)
		e.WaitIdle(t)
		s := m5Step(t, tr, "d1")
		if tr.Outcome != records.OutcomeFailed || s.Error == nil || s.Error.Category != runner.CategoryUpstream || s.Error.Reason != llmclient.KindUpstreamError {
			t.Fatalf("outcome %s error %+v", tr.Outcome, s.Error)
		}
		as := s.Decision.Attempts
		if len(as) != 3 || as[2].Stop != llmupstreams.StopRetriesExhausted {
			t.Fatalf("attempts %+v", as)
		}
		if e.decisions() != reqs+4 || e.recordCount(t) != recs+2 {
			t.Fatalf("requests %d records %d", e.decisions()-reqs, e.recordCount(t)-recs)
		}
	})

	t.Run("401 400 无法解析只试一次", func(t *testing.T) {
		for _, c := range []struct {
			step fakellm.Step
			kind string
		}{
			{m7Fail(401, nil), llmclient.KindInvalidKey},
			{m7Fail(400, nil), llmclient.KindBadRequest},
			{fakellm.Step{Status: 200, Body: "not json"}, llmclient.KindUnparseable},
		} {
			reqs, rows := e.decisions(), e.m7UsageRows(t)
			e.up.Script(c.step)
			tr := next("once " + c.kind)
			as := m7Attempts(t, tr, "d1")
			if len(as) != 1 || as[0].Outcome != c.kind || as[0].Stop != "" || e.decisions() != reqs+1 || e.m7UsageRows(t) != rows+1 {
				t.Fatalf("%s: attempts %+v requests %d", c.kind, as, e.decisions()-reqs)
			}
		}
	})

	t.Run("429 带 Retry-After 等它", func(t *testing.T) {
		e.up.Script(m7Fail(429, http.Header{"Retry-After": {"1"}}))
		tr := next("retry after")
		as := m7Attempts(t, tr, "d1")
		if len(as) != 2 || as[0].RetryAfterMS == nil || *as[0].RetryAfterMS != 1000 || as[1].Outcome != "ok" {
			t.Fatalf("attempts %+v", as)
		}
		if gap := as[1].StartedAt.Sub(as[0].StartedAt); gap < time.Second {
			t.Fatalf("second attempt %v after the first", gap)
		}
		m7WithinTaskTimeout(t, tr, "d1", taskTimeout)
	})

	t.Run("换工具调用后 503 再从结构化输出开始", func(t *testing.T) {
		oa, preset := e.platform(t, "OA", "openai-compatible", e.up.OpenAIURL(), "m-a")
		id := e.m5Enable(t, "", plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", oa, preset, "是否包含金钱"), plRecord("oa")))[0]
		defer func() { bp = e.m5Enable(t, "", e.jevChain("retry", plSource(false, false, false)))[0]; traces = 0 }()
		tools := len(e.up.ToolChoices())
		e.up.Script(m7Fail(400, nil), m7Fail(503, nil))
		e.push(models.Message{Text: "switch"})
		tr := e.m7Trace(t, id, 1)
		e.WaitIdle(t)
		as := m7Attempts(t, tr, "d1")
		if len(as) != 2 || *as[0].Requests != 2 || as[0].Outcome != llmclient.KindUpstreamError || *as[1].Requests != 1 || as[1].Outcome != "ok" {
			t.Fatalf("attempts %+v", as)
		}
		if got := len(e.up.ToolChoices()) - tools; got != 1 {
			t.Fatalf("%d tool calling requests, want 1", got)
		}
	})

	t.Run("用平台LLM上游试跑", func(t *testing.T) {
		g := e.jevChain("dry", plSource(false, false, false))
		e.up.Script(m7Fail(503, nil))
		tr := e.m55Dry(t, e.owner, bp, g, m55FormMsg("广告", ""), nil).ok(t, "dry run")
		if as := m7Attempts(t, tr, "d1"); len(as) != 2 || as[0].Outcome != llmclient.KindUpstreamError || as[1].Outcome != "ok" {
			t.Fatalf("attempts %+v", as)
		}
		var rows []store.UsageRecord
		if err := e.DB.Where("group_id = ?", e.gid).Order("id desc").Limit(2).Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Source != llmupstreams.SourceDryRun {
				t.Fatalf("usage source %q", r.Source)
			}
		}
	})

}

func m7US1Short(t *testing.T) {
	const short = 3 * time.Second
	s := m7Start(t, -1007102, func(o *testutil.AppOptions) {
		o.TuneRunner = func(r *runner.Options) { r.TaskTimeout = short }
	})
	sbp := s.m5Enable(t, "", s.jevChain("short", plSource(false, false, false)))[0]

	t.Run("Retry-After 比任务剩下的时间长", func(t *testing.T) {
		reqs := s.decisions()
		s.up.Script(m7Fail(429, http.Header{"Retry-After": {"600"}}))
		start := time.Now()
		s.push(models.Message{Text: "too long"})
		tr := s.m7Trace(t, sbp, 1)
		s.WaitIdle(t)
		if time.Since(start) > short {
			t.Fatalf("took %v", time.Since(start))
		}
		as := m7Attempts(t, tr, "d1")
		if len(as) != 1 || as[0].Stop != llmupstreams.StopWaitExceedsDeadline || s.decisions() != reqs+1 {
			t.Fatalf("attempts %+v", as)
		}
		if st := m5Step(t, tr, "d1"); st.Error == nil || st.Error.Category != runner.CategoryUpstream || st.Error.Reason != llmclient.KindRateLimited {
			t.Fatalf("error %+v", st.Error)
		}
		m7WithinTaskTimeout(t, tr, "d1", short)
	})

	t.Run("任务在两次尝试之间超时", func(t *testing.T) {
		reqs, rows := s.decisions(), s.m7UsageRows(t)
		s.up.Script(m7Fail(503, http.Header{"Retry-After": {"1"}}), fakellm.Step{Delay: 30 * time.Second})
		s.push(models.Message{Text: "timeout between"})
		tr := s.m7Trace(t, sbp, 2)
		s.WaitIdle(t)
		if st := m5Step(t, tr, "d1"); st.Error == nil || st.Error.Category != runner.CategoryTimeout {
			t.Fatalf("error %+v", st.Error)
		}
		sent := s.decisions() - reqs
		if sent != 2 {
			t.Fatalf("%d requests", sent)
		}
		eventually(t, "usage rows", func() bool { return s.m7UsageRows(t) == rows+sent })
		m7WithinTaskTimeout(t, tr, "d1", short)
	})
}

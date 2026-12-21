//go:build integration

package app_test

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/runner"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

type m7Clock struct{ off atomic.Int64 }

func (c *m7Clock) now() time.Time { return time.Now().Add(time.Duration(c.off.Load())) }

func (c *m7Clock) to(at time.Time) { c.off.Store(int64(time.Until(at))) }

func (c *m7Clock) reset() { c.off.Store(0) }

func m7US5Start(t *testing.T, chat int64, tz string) (*plEnv, *m7Clock) {
	t.Helper()
	clk := &m7Clock{}
	e := m7Start(t, chat, func(o *testutil.AppOptions) {
		o.TuneLLMUpstreams = func(l *llmupstreams.Options) { l.Clock = clk.now }
		o.Configure = func(c *config.Config) {
			if tz != "" {
				c.Quota.Timezone = tz
			}
		}
	})
	return e, clk
}

func (e *plEnv) m7Quota(t *testing.T, id int64, unit, period, limit any) {
	t.Helper()
	e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(id), map[string]any{"quota": rcQ(unit, period, limit)}).want(t, "set quota", http.StatusOK)
}

func (e *plEnv) m7GroupQuota(t *testing.T, id, gid int64, unit, period, limit any) {
	t.Helper()
	e.call(t, e.root, http.MethodPut, "/api/root/llm-upstreams/"+gcIDs(id)+"/group-quotas/"+gcIDs(gid), rcQ(unit, period, limit)).want(t, "set group quota", http.StatusOK)
}

type m7BP struct {
	id   int64
	ver  int
	seen map[string]bool
}

type m7QuotaBP struct {
	e          *plEnv
	id, preset int64
	b          *m7BP
}

func (e *plEnv) m7NewBP(t *testing.T, g map[string]any) *m7BP {
	t.Helper()
	return &m7BP{id: e.m5Enable(t, "", g)[0], ver: 2, seen: map[string]bool{}}
}

func (b *m7BP) save(t *testing.T, e *plEnv, g map[string]any) {
	t.Helper()
	e.save(t, b.id, b.ver, g)
	b.ver++
}

func (b *m7BP) next(t *testing.T, e *plEnv, n int) []records.Trace {
	t.Helper()
	var fresh []string
	eventually(t, "new temporary traces", func() bool {
		fresh = fresh[:0]
		for _, s := range e.traces(t, b.id) {
			if !b.seen[s.ID] {
				fresh = append(fresh, s.ID)
			}
		}
		return len(fresh) >= n
	})
	out := make([]records.Trace, 0, len(fresh))
	for _, id := range fresh {
		b.seen[id] = true
		out = append(out, e.trace(t, b.id, id).Trace)
	}
	return out
}

func (e *plEnv) m7QuotaBP(t *testing.T, b *m7BP, name, protocol, baseURL, model string) *m7QuotaBP {
	t.Helper()
	id, preset := e.platform(t, name, protocol, baseURL, model)
	q := &m7QuotaBP{e: e, id: id, preset: preset, b: b}
	b.save(t, e, q.graph())
	return q
}

func (e *plEnv) m7JevQuota(t *testing.T, b *m7BP, name string) *m7QuotaBP {
	t.Helper()
	return e.m7QuotaBP(t, b, name, "jev", e.up.JevURL(), "jev-latest")
}

func (q *m7QuotaBP) graph() map[string]any {
	return plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", q.id, q.preset, "是否包含金钱相关内容"), plRecord(""))
}

func (q *m7QuotaBP) run(t *testing.T, text string) records.Step {
	t.Helper()
	q.e.push(models.Message{Text: text})
	tr := q.b.next(t, q.e, 1)[0]
	q.e.WaitIdle(t)
	m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
	return m5Step(t, tr, "d1")
}

func (q *m7QuotaBP) ok(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if st := q.run(t, "ok"); st.Error != nil {
			t.Fatalf("call %d: %+v", i+1, st.Error)
		}
	}
}

func (q *m7QuotaBP) exhausted(t *testing.T, reset time.Time) records.Step {
	t.Helper()
	var st records.Step
	q.e.m7NoRequests(t, func() { st = q.run(t, "over quota") })
	if st.Error == nil || st.Error.Category != runner.CategoryQuota || st.Error.Reason != runner.ReasonQuotaExhausted {
		t.Fatalf("step error %+v, want quota/quota_exhausted", st.Error)
	}
	if st.Decision == nil || st.Decision.QuotaResetAt == nil || len(st.Decision.Attempts) != 0 {
		t.Fatalf("decision %+v", st.Decision)
	}
	if !reset.IsZero() && !st.Decision.QuotaResetAt.Equal(reset) {
		t.Fatalf("quota_reset_at %v, want %v", st.Decision.QuotaResetAt, reset)
	}
	return st
}

func (q *m7QuotaBP) okRows(t *testing.T) int64 {
	t.Helper()
	return countRows(t, q.e.AppEnv, &store.UsageRecord{}, "llm_upstream_kind = ? AND llm_upstream_id = ? AND outcome = ?", store.LLMUpstreamKindPlatform, q.id, store.OutcomeOK)
}

func m7NextMonday(now time.Time, loc *time.Location) time.Time {
	_, next := llmupstreams.PeriodBounds(now, "week", loc)
	return next
}

func (e *plEnv) m7InGroup(gid, chat int64, fn func()) {
	og, oc, oa := e.gid, e.chat, e.active
	e.gid, e.chat, e.active = gid, chat, nil
	defer func() { e.gid, e.chat, e.active = og, oc, oa }()
	fn()
}

func m7US5(t *testing.T) {
	t.Run("UTC", m7US5Main)
	t.Run("Asia/Shanghai", m7US5Shanghai)
}

func m7US5Shanghai(t *testing.T) {
	sh, _ := time.LoadLocation("Asia/Shanghai")
	e, clk := m7US5Start(t, -1007502, "Asia/Shanghai")
	b := e.m7NewBP(t, e.jevChain("", plSource(false, false, false)))
	q := e.m7JevQuota(t, b, "SH")
	e.m7Quota(t, q.id, "calls", "week", 3)
	q.ok(t, 3)
	next := m7NextMonday(clk.now(), sh)
	q.exhausted(t, next)
	if _, off := next.In(sh).Zone(); next.In(sh).Hour() != 0 || off != 8*3600 {
		t.Fatalf("reset %v is not Monday 0:00 in Shanghai", next.In(sh))
	}
	clk.to(next)
	q.ok(t, 1)
}

func m7US5Main(t *testing.T) {
	e, clk := m7US5Start(t, -1007501, "")
	b := e.m7NewBP(t, e.jevChain("", plSource(false, false, false)))

	t.Run("1-2 每群每周 3 次：第 4 次被拒，下周一 0 点恢复", func(t *testing.T) {
		defer clk.reset()
		q := e.m7JevQuota(t, b, "Q1")
		e.m7Quota(t, q.id, "calls", "week", 3)
		q.ok(t, 3)
		next := m7NextMonday(clk.now(), time.UTC)
		q.exhausted(t, next)
		clk.to(next.Add(-time.Minute))
		q.exhausted(t, next)
		clk.to(next)
		q.ok(t, 1)
	})

	t.Run("3 失败的请求、换作答方式失败的那个、通不过校验的 2xx 都不算", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q3")
		e.m7Quota(t, q.id, "calls", "week", 3)
		e.up.Script(fakellm.Step{Status: 400, Body: `{"error":"bad"}`})
		if st := q.run(t, "bad request"); st.Error == nil {
			t.Fatal("want failure")
		}
		e.up.Script(fakellm.Step{Status: 200, Body: `not json`})
		if st := q.run(t, "unparseable"); st.Error == nil {
			t.Fatal("want failure")
		}
		q.ok(t, 3)
		q.exhausted(t, time.Time{})

		o := e.m7QuotaBP(t, b, "Q3S", "openai-compatible", e.up.OpenAIURL(), "gpt-q")
		e.m7Quota(t, o.id, "calls", "week", 2)
		e.up.SetStructured(fakellm.StructuredReject400)
		defer e.up.SetStructured(fakellm.StructuredSupported)
		o.ok(t, 2)
		if n := countRows(t, e.AppEnv, &store.UsageRecord{}, "llm_upstream_id = ? AND llm_upstream_kind = ?", o.id, store.LLMUpstreamKindPlatform); n != 3 || o.okRows(t) != 2 {
			t.Fatalf("rows %d ok %d", n, o.okRows(t))
		}
		o.exhausted(t, time.Time{})
	})

	t.Run("4 按 token：没给 token 数的按 0，达到额度后被拒", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q4")
		e.m7Quota(t, q.id, "tokens", "week", 200)
		e.up.SetUsage(false, "")
		q.ok(t, 3)
		e.up.SetUsage(true, "")
		q.ok(t, 2)
		q.exhausted(t, time.Time{})
	})

	t.Run("5 例外 0 → quota_zero：群LLM上游页、编辑器、执行都不可用", func(t *testing.T) {
		for _, dflt := range []bool{true, false} {
			name := "Q5u"
			if dflt {
				name = "Q5d"
			}
			q := e.m7JevQuota(t, b, name)
			if dflt {
				e.m7Quota(t, q.id, "calls", "week", 918273)
			}
			e.m7GroupQuota(t, q.id, e.gid, nil, nil, 0)
			e.m7OwnerNoLeak(t, "918273")
			l, _ := e.gcEnv.list(t, e.owner, e.gid)
			for _, p := range l.PlatformLLMUpstreams {
				if p.ID == q.id && (p.Usable || p.UnusableReason == nil || *p.UnusableReason != llmupstreams.ReasonQuotaZero) {
					t.Fatalf("list: %+v", p)
				}
			}
			if ws := m55Check(t, e, q.graph()); !m55Has(ws, llmupstreams.ReasonQuotaZero, "nodes/d1", "") {
				t.Fatalf("check warnings %+v", ws)
			}
			var st records.Step
			e.m7NoRequests(t, func() { st = q.run(t, "zero") })
			if st.Error == nil || st.Error.Category != runner.CategoryUnavailable || st.Error.Reason != llmupstreams.ReasonQuotaZero {
				t.Fatalf("step error %+v", st.Error)
			}
		}
	})

	t.Run("5a 默认额度 0、没有例外：能选能保存，一调用就额度已用完", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q5z")
		e.m7Quota(t, q.id, "calls", "week", 0)
		l, _ := e.gcEnv.list(t, e.owner, e.gid)
		for _, p := range l.PlatformLLMUpstreams {
			if p.ID == q.id && !p.Usable {
				t.Fatalf("list: %+v", p)
			}
		}
		if ws := m55Check(t, e, q.graph()); m55Has(ws, llmupstreams.ReasonQuotaZero, "nodes/d1", "") {
			t.Fatalf("check warnings %+v", ws)
		}
		q.b.save(t, e, q.graph())
		q.exhausted(t, m7NextMonday(clk.now(), time.UTC))
	})

	t.Run("6 例外「不限」不受默认额度限制", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q6")
		e.m7Quota(t, q.id, "calls", "week", 1)
		e.m7GroupQuota(t, q.id, e.gid, nil, nil, nil)
		q.ok(t, 3)
	})

	t.Run("7 额度用完时编辑器里照常能选、能保存", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q7")
		e.m7Quota(t, q.id, "calls", "week", 1)
		q.ok(t, 1)
		q.exhausted(t, time.Time{})
		e.m7OwnerNoLeak(t)
		l, _ := e.gcEnv.list(t, e.owner, e.gid)
		for _, p := range l.PlatformLLMUpstreams {
			if p.ID == q.id && !p.Usable {
				t.Fatalf("list: %+v", p)
			}
		}
		if ws := m55Check(t, e, q.graph()); len(ws) != 0 {
			t.Fatalf("check warnings %+v", ws)
		}
		q.b.save(t, e, q.graph())
	})

	t.Run("8 群自带LLM上游不受额度影响", func(t *testing.T) {
		r := e.call(t, e.owner, http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl, "name": "own-q", "key": gcKey1})
		r.want(t, "create group LLM upstream", http.StatusCreated)
		gl := gcID(t, r.body)
		e.m7Quota(t, e.jev, "calls", "week", 0)
		defer e.m7Quota(t, e.jev, nil, nil, nil)
		b.save(t, e, plGraph(plSource(false, false, false), decisionNode("d1", "金钱", gl), plRecord("")))
		for i := 1; i <= 2; i++ {
			e.push(models.Message{Text: "own"})
			tr := b.next(t, e, 1)[0]
			e.WaitIdle(t)
			if st := m5Step(t, tr, "d1"); st.Error != nil {
				t.Fatalf("group LLM upstream call %d: %+v", i, st.Error)
			}
			m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		}
		if n := countRows(t, e.AppEnv, &store.UsageRecord{}, "llm_upstream_kind = ? AND llm_upstream_id = ?", store.LLMUpstreamKindPlatform, gl); n != 0 {
			t.Fatalf("%d platform rows with the group LLM upstream's id", n)
		}
	})

	t.Run("9 试跑计入额度，额度用完时试跑同样被拒", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q9")
		e.m7Quota(t, q.id, "calls", "week", 1)
		dry := e.m55Blueprint(t, "message")
		resp := e.m55Dry(t, e.owner, dry, q.graph(), m55FormMsg("dry", ""), nil)
		tr := resp.ok(t, "dry run")
		m7NoLeak(t, resp.body)
		if st := m5Step(t, tr, "d1"); st.Error != nil {
			t.Fatalf("dry run %+v", st.Error)
		}
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		if n := countRows(t, e.AppEnv, &store.UsageRecord{}, "llm_upstream_id = ? AND source = ?", q.id, "dry_run"); n != 1 {
			t.Fatalf("dry run rows %d", n)
		}
		q.exhausted(t, time.Time{})
		e.m7NoRequests(t, func() {
			resp = e.m55Dry(t, e.owner, dry, q.graph(), m55FormMsg("dry", ""), nil)
			tr = resp.ok(t, "dry run over quota")
		})
		m7NoLeak(t, resp.body)
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		st := m5Step(t, tr, "d1")
		if st.Error == nil || st.Error.Category != runner.CategoryQuota || st.Decision == nil || st.Decision.QuotaResetAt == nil {
			t.Fatalf("dry run step %+v", st)
		}
	})

	t.Run("10 N 个任务同时进来、已用量只差 1：成功次数 ≤ 额度 + N − 1", func(t *testing.T) {
		const limit, n = 3, 4
		q := e.m7JevQuota(t, b, "Q10")
		e.m7Quota(t, q.id, "calls", "week", limit)
		q.ok(t, limit-1)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); e.push(models.Message{Text: "burst"}) }()
		}
		wg.Wait()
		trs := b.next(t, e, n)
		e.WaitIdle(t)
		for _, tr := range trs {
			m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		}
		if ok := q.okRows(t); ok < limit || ok > limit+n-1 {
			t.Fatalf("ok rows %d", ok)
		}
	})

	t.Run("11 改默认值：没设例外的群按新的算，设了例外的群不变", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q11")
		other := e.addGroup(t, -1007511, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
		e.m7GroupQuota(t, q.id, other, "calls", "week", 1)
		e.m7Quota(t, q.id, "calls", "week", 1)
		q.ok(t, 1)
		q.exhausted(t, time.Time{})
		e.m7Quota(t, q.id, "calls", "week", 2)
		q.ok(t, 1)
		q.exhausted(t, time.Time{})
		e.m7Quota(t, q.id, "calls", "month", 3)
		q.ok(t, 1)
		e.m7Quota(t, q.id, "tokens", "week", 1000)
		q.ok(t, 1)
		e.m7Quota(t, q.id, nil, nil, nil)
		q.ok(t, 1)
		var ex store.LLMUpstreamGroupQuota
		if err := e.DB.Where("llm_upstream_id = ? AND group_id = ?", q.id, other).Take(&ex).Error; err != nil || ex.QuotaLimit == nil || *ex.QuotaLimit != 1 || *ex.QuotaUnit != "calls" {
			t.Fatalf("exception %+v %v", ex, err)
		}
		e.m7InGroup(other, -1007511, func() {
			oq := &m7QuotaBP{e: e, id: q.id, preset: q.preset}
			oq.b = e.m7NewBP(t, oq.graph())
			oq.ok(t, 1)
			oq.exhausted(t, time.Time{})
			e.setEnabled(t, oq.b.id, false)
		})
		e.m7GroupQuota(t, q.id, other, "tokens", "month", 918274)
		e.m7OwnerNoLeak(t, "918274")
	})

	t.Run("12 默认值不限、群 C 例外每周 3 次：第 4 次被拒，别的群不受影响", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q12")
		c := e.addGroup(t, -1007512, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
		e.m7GroupQuota(t, q.id, c, "calls", "week", 3)
		e.m7InGroup(c, -1007512, func() {
			cq := &m7QuotaBP{e: e, id: q.id, preset: q.preset}
			cq.b = e.m7NewBP(t, cq.graph())
			cq.ok(t, 3)
			cq.exhausted(t, time.Time{})
			e.setEnabled(t, cq.b.id, false)
		})
		q.ok(t, 4)
		e.m7GroupQuota(t, q.id, c, "calls", "week", 918276)
		e.m7OwnerNoLeak(t, "918276")
	})

	t.Run("13 默认每月若干 token、例外每周 5 次：按次数、按周算", func(t *testing.T) {
		q := e.m7JevQuota(t, b, "Q13")
		e.m7Quota(t, q.id, "tokens", "month", 918275)
		e.m7GroupQuota(t, q.id, e.gid, "calls", "week", 5)
		e.m7OwnerNoLeak(t, "918275")
		q.ok(t, 5)
		q.exhausted(t, m7NextMonday(clk.now(), time.UTC))
	})
}

//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/runner"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

func (e *plEnv) m7Limits(t *testing.T, id int64, conc, perMin any) {
	t.Helper()
	e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(id), map[string]any{"limits": rcL(conc, perMin)}).want(t, "set limits", http.StatusOK)
}

func (e *plEnv) m7Retry(t *testing.T, id int64, timeout, retries any) {
	t.Helper()
	e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(id), map[string]any{"retry": rcR(timeout, retries, nil)}).want(t, "set retry", http.StatusOK)
}

const m7JevOK = `{"model":"jev-latest","answers":{"q1":{"type":"noul","noul":0.9}}}`

func (e *plEnv) m7Traces(t *testing.T, bp int64, n int) []records.Trace {
	t.Helper()
	ts := e.waitTraces(t, bp, n)
	out := make([]records.Trace, 0, len(ts))
	for _, s := range ts {
		out = append(out, e.trace(t, bp, s.ID).Trace)
	}
	return out
}

func m7Waited(as []records.Attempt) time.Duration {
	var d time.Duration
	for _, a := range as {
		if a.WaitedMS != nil {
			d += time.Duration(*a.WaitedMS) * time.Millisecond
		}
	}
	return d
}

func (e *plEnv) m7LLMKeys(t *testing.T) []string {
	t.Helper()
	keys, err := e.Valkey.Keys(context.Background(), "rg:llm:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func m7StepError(t *testing.T, tr records.Trace, nodeID, category, reason string) records.Step {
	t.Helper()
	st := m5Step(t, tr, nodeID)
	if st.Error == nil || st.Error.Category != category || st.Error.Reason != reason {
		t.Fatalf("step %s error %+v, want %s/%s", nodeID, st.Error, category, reason)
	}
	return st
}

func m7US4(t *testing.T) {
	t.Run("默认任务超时", m7US4Default)
	t.Run("短任务超时", m7US4Short)
	t.Run("Valkey 不可用", m7US4ValkeyDown)
}

func m7US4Default(t *testing.T) {
	e := m7Start(t, -1007401, nil)

	t.Run("8 群自带LLM上游不受限流", func(t *testing.T) {
		r := e.call(t, e.owner, http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl, "name": "own", "key": gcKey1, "retry": rcR(nil, 0, nil)})
		r.want(t, "create group LLM upstream", http.StatusCreated)
		gl := gcID(t, r.body)
		bp := e.m5Enable(t, "", plGraph(plSource(false, false, false), decisionNode("d1", "金钱", gl), plRecord("g")))[0]
		e.up.Script(m7Fail(429, http.Header{"Retry-After": {"5"}}))
		e.push(models.Message{Text: "group 429"})
		tr := e.m7Trace(t, bp, 1)
		e.WaitIdle(t)
		m7StepError(t, tr, "d1", runner.CategoryUpstream, llmclient.KindRateLimited)
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		start := time.Now()
		e.push(models.Message{Text: "group again"})
		tr = e.m7Traces(t, bp, 2)[0]
		e.WaitIdle(t)
		if st := m5Step(t, tr, "d1"); st.Error != nil || m7Waited(st.Decision.Attempts) != 0 || time.Since(start) > 3*time.Second {
			t.Fatalf("second group call %+v after %v", st, time.Since(start))
		}
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		if keys := e.m7LLMKeys(t); len(keys) != 0 {
			t.Fatalf("group LLM upstream touched %v", keys)
		}
		e.setEnabled(t, bp, false)
	})

	bp := e.m5Enable(t, "", e.jevChain("limit", plSource(false, false, false)))[0]
	seen := 0
	ok := m7JevOK
	e.m7Limits(t, e.jev, 1, nil)

	t.Run("1 并发 1 时第二个请求等第一个结束", func(t *testing.T) {
		const hold = 2 * time.Second
		arrived := make(chan struct{}, 2)
		e.m7OwnerNoLeak(t)
		reqs := e.decisions()
		e.up.Script(fakellm.Step{Delay: hold, Body: ok, Arrived: arrived}, fakellm.Step{Delay: hold, Body: ok, Arrived: arrived})
		e.push(models.Message{Text: "one"})
		e.push(models.Message{Text: "two"})
		select {
		case <-arrived:
		case <-time.After(plWait):
			t.Fatal("first request never arrived")
		}
		for until := time.Now().Add(hold * 3 / 4); time.Now().Before(until); time.Sleep(100 * time.Millisecond) {
			if n := e.decisions() - reqs; n != 1 {
				t.Fatalf("%d requests in flight", n)
			}
		}
		seen += 2
		trs := e.m7Traces(t, bp, seen)
		e.WaitIdle(t)
		waited := 0
		for _, tr := range trs[:2] {
			st := m5Step(t, tr, "d1")
			if st.Error != nil || len(st.Decision.Attempts) != 1 {
				t.Fatalf("step %+v", st)
			}
			if m7Waited(st.Decision.Attempts) >= hold/2 {
				waited++
			}
			m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		}
		if waited != 1 || e.decisions()-reqs != 2 {
			t.Fatalf("waited %d requests %d", waited, e.decisions()-reqs)
		}
	})

	t.Run("6 任务执行器和试跑共用并发位", func(t *testing.T) {
		const hold = 2 * time.Second
		arrived := make(chan struct{}, 1)
		e.up.Script(fakellm.Step{Delay: hold, Body: ok, Arrived: arrived})
		e.push(models.Message{Text: "runner holds"})
		select {
		case <-arrived:
		case <-time.After(plWait):
			t.Fatal("runner request never arrived")
		}
		dry := e.m55Blueprint(t, "message")
		resp := e.m55Dry(t, e.owner, dry, e.jevChain("dry", plSource(false, false, false)), m55FormMsg("dry run", ""), nil)
		tr := resp.ok(t, "dry run")
		m7NoLeak(t, resp.body)
		st := m5Step(t, tr, "d1")
		if st.Error != nil || m7Waited(st.Decision.Attempts) < hold/2 {
			t.Fatalf("dry run step %+v waited %v", st, m7Waited(st.Decision.Attempts))
		}
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		seen++
		m7WithinTaskTimeout(t, e.m7Traces(t, bp, seen)[0], "d1", m7DefaultTaskTimeout)
		e.WaitIdle(t)
		e.m7OwnerNoLeak(t)
	})

	e.m7Limits(t, e.jev, nil, nil)
	e.m7Retry(t, e.jev, nil, 0)

	t.Run("3 429 带 Retry-After: 1 时另一个任务先等", func(t *testing.T) {
		e.up.Script(m7Fail(429, http.Header{"Retry-After": {"1"}}))
		e.push(models.Message{Text: "429"})
		seen++
		tr := e.m7Traces(t, bp, seen)[0]
		m7StepError(t, tr, "d1", runner.CategoryUpstream, llmclient.KindRateLimited)
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		if ttl := e.Valkey.PTTL(context.Background(), kv.LLMPauseKey(e.jev)).Val(); ttl <= 0 || ttl > time.Second {
			t.Fatalf("pause ttl %v", ttl)
		}
		e.push(models.Message{Text: "after 429"})
		seen++
		tr = e.m7Traces(t, bp, seen)[0]
		e.WaitIdle(t)
		st := m5Step(t, tr, "d1")
		if st.Error != nil || m7Waited(st.Decision.Attempts) < 200*time.Millisecond {
			t.Fatalf("step %+v waited %v", st, m7Waited(st.Decision.Attempts))
		}
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
	})
}

func m7US4Short(t *testing.T) {
	const short = 3 * time.Second
	e := m7Start(t, -1007402, func(o *testutil.AppOptions) {
		o.TuneRunner = func(r *runner.Options) { r.TaskTimeout = short }
	})
	bp := e.m5Enable(t, "", e.jevChain("short", plSource(false, false, false)))[0]
	seen := 0
	next := func(text string) records.Trace {
		t.Helper()
		e.push(models.Message{Text: text})
		seen++
		tr := e.m7Traces(t, bp, seen)[0]
		e.WaitIdle(t)
		m7WithinTaskTimeout(t, tr, "d1", short)
		return tr
	}

	t.Run("2 每分钟 2 时第 3 个等不到下一分钟立刻失败", func(t *testing.T) {
		e.m7Limits(t, e.jev, nil, 2)
		e.m7OwnerNoLeak(t)
		for _, text := range []string{"m1", "m2"} {
			if st := m5Step(t, next(text), "d1"); st.Error != nil {
				t.Fatalf("%s: %+v", text, st.Error)
			}
		}
		e.m7NoRequests(t, func() {
			start := time.Now()
			tr := next("m3")
			st := m7StepError(t, tr, "d1", runner.CategoryTimeout, runner.ReasonLimitWait)
			if len(st.Decision.Attempts) != 0 || time.Since(start) > short {
				t.Fatalf("attempts %+v after %v", st.Decision.Attempts, time.Since(start))
			}
		})
		e.m7Limits(t, e.jev, nil, nil)
	})

	p4, p4Preset := e.platform(t, "P4", "jev", e.up.JevURL(), "jev-latest")
	e.m7Retry(t, p4, nil, 0)
	bp4 := e.m5Enable(t, "", plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", p4, p4Preset, "是否包含金钱"), plRecord("p4")))[0]
	t.Run("4 暂停不超过任务总超时", func(t *testing.T) {
		e.up.Script(m7Fail(429, http.Header{"Retry-After": {"3600"}}))
		e.push(models.Message{Text: "long pause"})
		tr := e.m7Trace(t, bp4, 1)
		e.WaitIdle(t)
		m7StepError(t, tr, "d1", runner.CategoryUpstream, llmclient.KindRateLimited)
		m7WithinTaskTimeout(t, tr, "d1", short)
		if ttl := e.Valkey.PTTL(context.Background(), kv.LLMPauseKey(p4)).Val(); ttl <= 0 || ttl > short {
			t.Fatalf("pause ttl %v", ttl)
		}
	})
	e.setEnabled(t, bp4, false)
	e.setEnabled(t, bp, true)

	t.Run("5 并发满了等到任务超时，和上游超时分得开", func(t *testing.T) {
		e.m7Limits(t, e.jev, 1, nil)
		e.m7OwnerNoLeak(t)
		if err := e.Valkey.Set(context.Background(), kv.LLMSlotKey(e.jev, 1), "someone", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		e.m7NoRequests(t, func() {
			tr := next("full")
			st := m7StepError(t, tr, "d1", runner.CategoryTimeout, runner.ReasonLimitWait)
			if len(st.Decision.Attempts) != 0 {
				t.Fatalf("attempts %+v", st.Decision.Attempts)
			}
		})
		e.Valkey.Del(context.Background(), kv.LLMSlotKey(e.jev, 1))
		e.m7Retry(t, e.jev, 1000, 0)
		e.up.Script(fakellm.Step{Delay: 10 * time.Second})
		st := m7StepError(t, next("slow upstream"), "d1", runner.CategoryUpstream, llmclient.KindTimeoutNetwork)
		if len(st.Decision.Attempts) != 1 {
			t.Fatalf("attempts %+v", st.Decision.Attempts)
		}
	})
}

func m7US4ValkeyDown(t *testing.T) {
	e := m7Start(t, -1007403, func(o *testutil.AppOptions) { o.UseMiniredis = true })
	req := llmupstreams.InvokeRequest{
		GroupID: e.gid, LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: e.jev},
		Model: llmupstreams.ModelChoice{PresetID: e.jevPreset}, Content: json.RawMessage(invContent), Questions: invQuestions(),
		Source: llmupstreams.SourceDryRun,
	}
	if _, err := e.LLMUpstreams.Invoke(context.Background(), req); err != nil {
		t.Fatalf("with valkey: %v", err)
	}
	e.Miniredis.Close()
	reqs := e.decisions()
	_, err := e.LLMUpstreams.Invoke(context.Background(), req)
	var lw *llmupstreams.LimitWaitError
	if err == nil || errors.As(err, &lw) {
		t.Fatalf("err = %v", err)
	}
	if e.decisions() != reqs {
		t.Fatalf("%d requests sent with valkey down", e.decisions()-reqs)
	}
}

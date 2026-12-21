package llmupstreams

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/backoff"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

// ffSleep records each wait, keeps the deadline check, and moves miniredis forward instead of waiting.
type ffSleep struct {
	e     *invEnv
	mu    sync.Mutex
	waits []time.Duration
}

func (f *ffSleep) sleep(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	f.waits = append(f.waits, d)
	f.mu.Unlock()
	if d <= 0 {
		return nil
	}
	if dl, ok := ctx.Deadline(); ok && time.Now().Add(d).After(dl) {
		return backoff.ErrTooLong
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.e.mr.FastForward(d)
	return nil
}

type realSleep struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (r *realSleep) sleep(ctx context.Context, d time.Duration) error {
	r.mu.Lock()
	r.waits = append(r.waits, d)
	r.mu.Unlock()
	return backoff.Sleep(ctx, d)
}

func gateSetup(t *testing.T, retries int) (*invEnv, *ffSleep) {
	t.Helper()
	e := invSetup(t)
	fs := &ffSleep{e: e}
	e.svc.o.Defaults = Effective{MaxRetries: retries, Backoff: time.Second}
	e.svc.o.TaskTimeout = 30 * time.Second
	e.svc.o.Sleep = fs.sleep
	return e, fs
}

func (e *invEnv) limits(t *testing.T, cid int64, conc, perMin *int) {
	t.Helper()
	if _, err := e.svc.UpdateLLMUpstream(context.Background(), 1, cid, UpdateLLMUpstreamInput{Limits: &LimitSettings{MaxConcurrency: conc, PerMinute: perMin}}); err != nil {
		t.Fatal(err)
	}
}

func (e *invEnv) llmKeys() []string {
	var out []string
	for _, k := range e.mr.Keys() {
		if strings.HasPrefix(k, "rg:llm:") {
			out = append(out, k)
		}
	}
	return out
}

func slowOK(d time.Duration, arrived chan struct{}) fakellm.Step {
	return fakellm.Step{Delay: d, Arrived: arrived, Body: `{"choices":[{"message":{"content":"{\"q1\":\"yes\",\"q2\":\"o1\"}"}}]}`}
}

func TestGateQueues(t *testing.T) {
	e := invSetup(t)
	rs := &realSleep{}
	e.svc.o.Sleep = rs.sleep
	e.svc.o.Defaults.Timeout = 5 * time.Second
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, ptr(1), nil)
	arrived := make(chan struct{}, 2)
	e.fake.Script(slowOK(600*time.Millisecond, arrived), slowOK(600*time.Millisecond, arrived))

	var wg sync.WaitGroup
	res := make([]InvokeResult, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i], errs[i] = e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
		}()
	}
	<-arrived
	time.Sleep(300 * time.Millisecond)
	if n := e.decisions(); n != 1 {
		t.Fatalf("requests in flight = %d", n)
	}
	wg.Wait()
	waited := 0
	for i := range 2 {
		if errs[i] != nil || len(res[i].Attempts) != 1 {
			t.Fatalf("invoke %d: %+v %v", i, res[i], errs[i])
		}
		if res[i].Attempts[0].Waited > 200*time.Millisecond {
			waited++
		}
	}
	if waited != 1 || e.decisions() != 2 || e.mr.Exists(kv.LLMSlotKey(cid, 1)) {
		t.Fatalf("waited %d decisions %d", waited, e.decisions())
	}
}

func TestGatePerMinuteTooLong(t *testing.T) {
	e, fs := gateSetup(t, 0)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, nil, ptr(1))
	if _, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var lw *LimitWaitError
	if !errors.As(err, &lw) || lw.Why != "per_minute" || lw.Wait <= 5*time.Second {
		t.Fatalf("err = %#v", err)
	}
	if time.Since(start) > time.Second || e.decisions() != 1 || len(e.usage(t)) != 1 || len(res.Attempts) != 0 || len(fs.waits) != 1 {
		t.Fatalf("decisions %d usage %d attempts %+v waits %v", e.decisions(), len(e.usage(t)), res.Attempts, fs.waits)
	}
}

func TestGatePause(t *testing.T) {
	e, fs := gateSetup(t, 0)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"5"}}, Body: `{}`})
	if _, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid)); err == nil {
		t.Fatal("want 429")
	}
	if ttl := e.mr.TTL(kv.LLMPauseKey(cid)); ttl < 4*time.Second || ttl > 5*time.Second {
		t.Fatalf("pause ttl = %v", ttl)
	}
	if _, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid)); err != nil {
		t.Fatal(err)
	}
	if len(fs.waits) != 1 || fs.waits[0] < 4*time.Second || fs.waits[0] > 5*time.Second || e.decisions() != 2 {
		t.Fatalf("waits %v decisions %d", fs.waits, e.decisions())
	}
}

func TestGatePauseCapped(t *testing.T) {
	e, _ := gateSetup(t, 0)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"3600"}}, Body: `{}`})
	if _, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid)); err == nil {
		t.Fatal("want 429")
	}
	if ttl := e.mr.TTL(kv.LLMPauseKey(cid)); ttl != 30*time.Second {
		t.Fatalf("pause ttl = %v", ttl)
	}
}

func TestGate503NoPause(t *testing.T) {
	e, _ := gateSetup(t, 0)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Status: 503, Header: http.Header{"Retry-After": {"5"}}, Body: `{}`})
	if _, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid)); err == nil {
		t.Fatal("want 503")
	}
	if e.mr.Exists(kv.LLMPauseKey(cid)) {
		t.Fatal("503 set a pause")
	}
}

func TestGateConcurrencyUntilDeadline(t *testing.T) {
	e := invSetup(t)
	e.svc.o.Sleep = backoff.Sleep
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, ptr(1), nil)
	if err := e.mr.Set(kv.LLMSlotKey(cid, 1), "someone"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	_, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var lw *LimitWaitError
	if !errors.As(err, &lw) || lw.Why != "concurrency" || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %#v", err)
	}
	if e.decisions() != 0 {
		t.Fatalf("decisions %d", e.decisions())
	}
}

func TestGateReleasedWhenRequestEnds(t *testing.T) {
	for _, tc := range []struct {
		name   string
		step   fakellm.Step
		cancel bool
	}{
		{"ok", slowOK(0, nil), false},
		{"upstream error", fakellm.Step{Status: 400, Body: `{"error":{"message":"bad"}}`, Repeat: true}, false},
		{"request timeout", slowOK(1500*time.Millisecond, nil), false},
		{"caller canceled", slowOK(5*time.Second, make(chan struct{}, 1)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := gateSetup(t, 0)
			gid := e.group(t, -100)
			cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
			e.limits(t, cid, ptr(1), nil)
			if _, err := e.svc.UpdateLLMUpstream(context.Background(), 1, cid, UpdateLLMUpstreamInput{Retry: &RetrySettings{TimeoutMS: ptr(int64(1000))}}); err != nil {
				t.Fatal(err)
			}
			e.fake.Script(tc.step)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				go func() { <-tc.step.Arrived; cancel() }()
			}
			_, _ = e.svc.Invoke(ctx, platformReq(gid, cid, pid))
			if e.decisions() == 0 {
				t.Fatal("no request")
			}
			if e.mr.Exists(kv.LLMSlotKey(cid, 1)) {
				t.Fatal("slot not released")
			}
		})
	}
}

func TestGateGroupLLMUpstream(t *testing.T) {
	ctx := context.Background()
	e, _ := gateSetup(t, 0)
	gid := e.group(t, -100)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	req := InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID},
		Model: ModelChoice{ModelID: invModel}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	}
	e.fake.Script(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"5"}}, Body: `{}`})
	if _, err := e.svc.Invoke(ctx, req); err == nil {
		t.Fatal("want 429")
	}
	if _, err := e.svc.Invoke(ctx, req); err != nil {
		t.Fatal(err)
	}
	if keys := e.llmKeys(); len(keys) != 0 {
		t.Fatalf("keys = %v", keys)
	}
}

func TestGateNotOnTestConnection(t *testing.T) {
	e, _ := gateSetup(t, 0)
	cid, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, ptr(1), ptr(1))
	if err := e.mr.Set(kv.LLMSlotKey(cid, 1), "someone"); err != nil {
		t.Fatal(err)
	}
	e.mr.Set(kv.LLMRateKey(cid), "1")
	if err := e.svc.o.KV.GatePause(context.Background(), cid, time.Hour); err != nil {
		t.Fatal(err)
	}
	r, err := e.svc.TestLLMUpstream(context.Background(), cid)
	if err != nil || r.Result != store.OutcomeOK {
		t.Fatalf("test = %+v %v", r, err)
	}
}

func TestGateValkeyDown(t *testing.T) {
	e, _ := gateSetup(t, 0)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.mr.Close()
	_, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	var lw *LimitWaitError
	if err == nil || errors.As(err, &lw) {
		t.Fatalf("err = %#v", err)
	}
	if e.decisions() != 0 || len(e.usage(t)) != 0 {
		t.Fatalf("decisions %d", e.decisions())
	}
}

func TestGateSharedAcrossServices(t *testing.T) {
	e := invSetup(t)
	rs := &realSleep{}
	e.svc.o.Sleep = rs.sleep
	e.svc.o.Defaults.Timeout = 5 * time.Second
	other := New(e.svc.o)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, ptr(1), nil)
	arrived := make(chan struct{}, 1)
	e.fake.Script(slowOK(600*time.Millisecond, arrived))
	done := make(chan error, 1)
	go func() {
		_, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
		done <- err
	}()
	<-arrived
	res, err := other.Invoke(context.Background(), platformReq(gid, cid, pid))
	if err != nil || len(res.Attempts) != 1 || res.Attempts[0].Waited < 300*time.Millisecond {
		t.Fatalf("other = %+v %v", res, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(rs.waits) == 0 {
		t.Fatal("other did not wait")
	}
}

func TestGateRetryAttemptBlocked(t *testing.T) {
	e, _ := gateSetup(t, 2)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, nil, ptr(1))
	e.fake.Script(fail503())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var lw *LimitWaitError
	if !errors.As(err, &lw) || lw.Why != "per_minute" {
		t.Fatalf("err = %#v", err)
	}
	if len(res.Attempts) != 1 || res.Attempts[0].Outcome != llmclient.KindUpstreamError || res.Attempts[0].Stop != "" || e.decisions() != 1 || res.Requests != 1 {
		t.Fatalf("attempts %+v decisions %d", res.Attempts, e.decisions())
	}
}

func TestGateSecondRequestBlocked(t *testing.T) {
	e, _ := gateSetup(t, 2)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.limits(t, cid, nil, ptr(1))
	e.fake.Script(fakellm.Step{Status: 400, Body: `{"error":{"message":"unsupported"}}`})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var lw *LimitWaitError
	if !errors.As(err, &lw) {
		t.Fatalf("err = %#v", err)
	}
	if len(res.Attempts) != 1 || res.Attempts[0].Outcome != OutcomeLimitWait || res.Attempts[0].Requests != 1 || e.decisions() != 1 || len(e.usage(t)) != 1 {
		t.Fatalf("attempts %+v decisions %d", res.Attempts, e.decisions())
	}
}

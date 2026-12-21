package llmupstreams

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

func TestTestLLMUpstreamResults(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	e.fake.SetModels(fakellm.ProtocolOpenAI, []string{"m1", "m2"})

	cases := []struct {
		name   string
		key    string
		step   *fakellm.Step
		noList bool
		result string
		status int
		check  func(t *testing.T, r TestResult)
	}{
		{name: "ok", key: fakellm.Key, result: TestResultOK, status: 200, check: func(t *testing.T, r TestResult) {
			if len(r.Models) != 2 || r.Models[0] != "m1" {
				t.Fatalf("models %v", r.Models)
			}
		}},
		{name: "invalid_key", key: "sk-wrong-key-123456", result: llmclient.KindInvalidKey, status: 401},
		{name: "reachable", result: TestResultReachable, status: 401},
		{name: "bad_request", key: fakellm.Key, step: &fakellm.Step{Status: 400, Body: `{}`}, result: llmclient.KindBadRequest, status: 400},
		{name: "rate_limited", key: fakellm.Key, step: &fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"7"}}, Body: `{}`}, result: llmclient.KindRateLimited, status: 429, check: func(t *testing.T, r TestResult) {
			if r.RetryAfterSeconds != 7 {
				t.Fatalf("retry after %d", r.RetryAfterSeconds)
			}
		}},
		{name: "upstream_error", key: fakellm.Key, step: &fakellm.Step{Status: 502, Body: `{}`}, result: llmclient.KindUpstreamError, status: 502},
		{name: "timeout_network", key: fakellm.Key, step: &fakellm.Step{Delay: 5 * time.Second}, result: llmclient.KindTimeoutNetwork, check: func(t *testing.T, r TestResult) {
			if !r.TimedOut || r.UpstreamStatus != nil {
				t.Fatalf("timed out %v status %v", r.TimedOut, r.UpstreamStatus)
			}
		}},
		{name: "unparseable", key: fakellm.Key, step: &fakellm.Step{Status: 200, Body: `not json`}, result: llmclient.KindUnparseable, status: 200, check: func(t *testing.T, r TestResult) {
			if r.Detail == nil || *r.Detail != llmclient.ReasonNotJSON {
				t.Fatalf("detail %v", r.Detail)
			}
		}},
		{name: "no_model_list", key: fakellm.Key, noList: true, result: TestResultNoModelList, status: 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := e.llmUpstream(t, tc.key)
			if tc.step != nil {
				e.fake.Script(*tc.step)
			}
			if tc.noList {
				e.fake.SetNoModelList(fakellm.ProtocolOpenAI)
			}
			r, err := e.svc.TestLLMUpstream(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if r.Result != tc.result {
				t.Fatalf("result %q, want %q", r.Result, tc.result)
			}
			if r.DurationMs == nil {
				t.Fatal("no duration")
			}
			if tc.status != 0 && (r.UpstreamStatus == nil || *r.UpstreamStatus != tc.status) {
				t.Fatalf("status %v, want %d", r.UpstreamStatus, tc.status)
			}
			if tc.check != nil {
				tc.check(t, r)
			}
		})
	}
}

func TestTestLLMUpstreamReachableOnlyWithoutKey(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	withKey := e.llmUpstream(t, "sk-wrong-key-123456")
	r, err := e.svc.TestLLMUpstream(ctx, withKey)
	if err != nil || r.Result != llmclient.KindInvalidKey {
		t.Fatalf("with key: %+v %v", r, err)
	}
	tpl, err := e.svc.CreateTemplate(ctx, 1, TemplateInput{Name: "t", Protocol: store.ProtocolOpenAI, BaseURL: e.fake.OpenAIURL()})
	if err != nil {
		t.Fatal(err)
	}
	r, err = e.svc.TestTemplate(ctx, tpl.ID)
	if err != nil || r.Result != TestResultReachable {
		t.Fatalf("template: %+v %v", r, err)
	}
	reqs := e.fake.Requests()
	if h := reqs[len(reqs)-1].Header.Get("Authorization"); h != "" {
		t.Fatalf("template sent a key: %q", h)
	}
}

func TestTestCooldown(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	id := e.llmUpstream(t, fakellm.Key)
	if r, err := e.svc.TestLLMUpstream(ctx, id); err != nil || r.Result != TestResultOK {
		t.Fatalf("first: %+v %v", r, err)
	}
	n := len(e.fake.Requests())
	r, err := e.svc.TestLLMUpstream(ctx, id)
	if err != nil || r.Result != TestResultCooldown || r.RetryAfterSeconds != 5 || r.DurationMs != nil {
		t.Fatalf("second: %+v %v", r, err)
	}
	if len(e.fake.Requests()) != n {
		t.Fatal("request sent during cooldown")
	}

	tpl, err := e.svc.CreateTemplate(ctx, 1, TemplateInput{Name: "t", Protocol: store.ProtocolOpenAI, BaseURL: e.fake.OpenAIURL()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.TestTemplate(ctx, tpl.ID); err != nil {
		t.Fatal(err)
	}
	n = len(e.fake.Requests())
	e.mr.FastForward(2 * time.Second)
	r, err = e.svc.TestTemplate(ctx, tpl.ID)
	if err != nil || r.Result != TestResultCooldown || r.RetryAfterSeconds != 3 {
		t.Fatalf("template cooldown: %+v %v", r, err)
	}
	if len(e.fake.Requests()) != n {
		t.Fatal("request sent during cooldown")
	}
	e.mr.FastForward(4 * time.Second)
	if r, err := e.svc.TestTemplate(ctx, tpl.ID); err != nil || r.Result == TestResultCooldown {
		t.Fatalf("after cooldown: %+v %v", r, err)
	}

	e.mr.SetError("boom")
	if _, err := e.svc.TestLLMUpstream(ctx, id); err == nil {
		t.Fatal("kv error not returned")
	}
	e.mr.SetError("")
	if _, err := e.svc.TestLLMUpstream(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestTestGroupLLMUpstream(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	g1, g2 := e.group(t, -100), e.group(t, -200)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	v, err := e.svc.CreateGroupLLMUpstream(ctx, 1, g1, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "c", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.TestGroupLLMUpstream(ctx, g2, v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group: %v", err)
	}

	off, on := false, true
	if _, err := e.svc.UpdateTemplate(ctx, 1, tid, TemplateUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.TestGroupLLMUpstream(ctx, g1, v.ID); opReason(err) != ReasonTemplateDisabled {
		t.Fatalf("template disabled: %v", err)
	}
	if len(e.fake.Requests()) != 0 {
		t.Fatal("request sent with template disabled")
	}
	if _, err := e.svc.UpdateTemplate(ctx, 1, tid, TemplateUpdate{Enabled: &on}); err != nil {
		t.Fatal(err)
	}

	r, err := e.svc.TestGroupLLMUpstream(ctx, g1, v.ID)
	if err != nil || r.Result != TestResultOK {
		t.Fatalf("test: %+v %v", r, err)
	}
	reqs := e.fake.Requests()
	if len(reqs) != 1 || reqs[0].Header.Get("Authorization") != "Bearer "+fakellm.Key {
		t.Fatalf("requests: %+v", reqs)
	}
	r, err = e.svc.TestGroupLLMUpstream(ctx, g1, v.ID)
	if err != nil || r.Result != TestResultCooldown || len(e.fake.Requests()) != 1 {
		t.Fatalf("cooldown: %+v %v", r, err)
	}

	e.fake.SetKeys("someone-else-key-0000")
	e.mr.FastForward(10 * time.Second)
	r, err = e.svc.TestGroupLLMUpstream(ctx, g1, v.ID)
	if err != nil || r.Result != llmclient.KindInvalidKey {
		t.Fatalf("invalid key: %+v %v", r, err)
	}
}

func TestTestUsesEffectiveTimeout(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	e.svc.o.Defaults = Effective{Timeout: 100 * time.Millisecond, MaxRetries: 2, Backoff: time.Millisecond}
	slow := fakellm.Step{Delay: 400 * time.Millisecond}

	plain := e.llmUpstream(t, fakellm.Key)
	e.fake.Script(slow)
	if r, err := e.svc.TestLLMUpstream(ctx, plain); err != nil || r.Result != llmclient.KindTimeoutNetwork {
		t.Fatalf("defaults timeout: %+v %v", r, err)
	}

	own := e.llmUpstream(t, fakellm.Key)
	if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", own).Update("timeout_ms", 1000).Error; err != nil {
		t.Fatal(err)
	}
	e.fake.Script(slow)
	if r, err := e.svc.TestLLMUpstream(ctx, own); err != nil || r.Result == llmclient.KindTimeoutNetwork {
		t.Fatalf("own timeout: %+v %v", r, err)
	}

	gid := e.group(t, -100)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key, Retry: &RetrySettings{TimeoutMS: ptr(int64(1000))}})
	if err != nil {
		t.Fatal(err)
	}
	e.fake.Script(slow)
	if r, err := e.svc.TestGroupLLMUpstream(ctx, gid, gc.ID); err != nil || r.Result == llmclient.KindTimeoutNetwork {
		t.Fatalf("group own timeout: %+v %v", r, err)
	}

	e.svc.o.Defaults.Timeout = time.Second
	tid2 := e.template(t, "t2", e.fake.OpenAIURL())
	e.fake.Script(slow)
	if r, err := e.svc.TestTemplate(ctx, tid2); err != nil || r.Result == llmclient.KindTimeoutNetwork {
		t.Fatalf("template defaults timeout: %+v %v", r, err)
	}
}

func TestTestDoesNotRetry(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	e.svc.o.Defaults = Effective{Timeout: time.Second, MaxRetries: 5, Backoff: time.Millisecond}
	id := e.llmUpstream(t, fakellm.Key)
	n := len(e.fake.Requests())
	e.fake.Script(fakellm.Step{Status: 503, Body: `{}`}, fakellm.Step{Status: 503, Body: `{}`})
	r, err := e.svc.TestLLMUpstream(ctx, id)
	if err != nil || r.Result != llmclient.KindUpstreamError || len(e.fake.Requests())-n != 1 {
		t.Fatalf("result %+v err %v requests %d", r, err, len(e.fake.Requests())-n)
	}
}

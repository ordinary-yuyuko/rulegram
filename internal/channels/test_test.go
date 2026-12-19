package channels

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakeupstream"
	"github.com/ordinary-yuyuko/rulegram/internal/upstream"
)

func TestTestChannelResults(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakeupstream.Key)
	e.fake.SetModels(fakeupstream.ProtocolOpenAI, []string{"m1", "m2"})

	cases := []struct {
		name   string
		key    string
		step   *fakeupstream.Step
		noList bool
		result string
		status int
		check  func(t *testing.T, r TestResult)
	}{
		{name: "ok", key: fakeupstream.Key, result: TestResultOK, status: 200, check: func(t *testing.T, r TestResult) {
			if len(r.Models) != 2 || r.Models[0] != "m1" {
				t.Fatalf("models %v", r.Models)
			}
		}},
		{name: "invalid_key", key: "sk-wrong-key-123456", result: upstream.KindInvalidKey, status: 401},
		{name: "reachable", result: TestResultReachable, status: 401},
		{name: "bad_request", key: fakeupstream.Key, step: &fakeupstream.Step{Status: 400, Body: `{}`}, result: upstream.KindBadRequest, status: 400},
		{name: "rate_limited", key: fakeupstream.Key, step: &fakeupstream.Step{Status: 429, Header: http.Header{"Retry-After": {"7"}}, Body: `{}`}, result: upstream.KindRateLimited, status: 429, check: func(t *testing.T, r TestResult) {
			if r.RetryAfterSeconds != 7 {
				t.Fatalf("retry after %d", r.RetryAfterSeconds)
			}
		}},
		{name: "upstream_error", key: fakeupstream.Key, step: &fakeupstream.Step{Status: 502, Body: `{}`}, result: upstream.KindUpstreamError, status: 502},
		{name: "timeout_network", key: fakeupstream.Key, step: &fakeupstream.Step{Delay: 5 * time.Second}, result: upstream.KindTimeoutNetwork, check: func(t *testing.T, r TestResult) {
			if !r.TimedOut || r.UpstreamStatus != nil {
				t.Fatalf("timed out %v status %v", r.TimedOut, r.UpstreamStatus)
			}
		}},
		{name: "unparseable", key: fakeupstream.Key, step: &fakeupstream.Step{Status: 200, Body: `not json`}, result: upstream.KindUnparseable, status: 200, check: func(t *testing.T, r TestResult) {
			if r.Detail == nil || *r.Detail != upstream.ReasonNotJSON {
				t.Fatalf("detail %v", r.Detail)
			}
		}},
		{name: "no_model_list", key: fakeupstream.Key, noList: true, result: TestResultNoModelList, status: 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := e.channel(t, tc.key)
			if tc.step != nil {
				e.fake.Script(*tc.step)
			}
			if tc.noList {
				e.fake.SetNoModelList(fakeupstream.ProtocolOpenAI)
			}
			r, err := e.svc.TestChannel(ctx, id)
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

func TestTestChannelReachableOnlyWithoutKey(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakeupstream.Key)
	withKey := e.channel(t, "sk-wrong-key-123456")
	r, err := e.svc.TestChannel(ctx, withKey)
	if err != nil || r.Result != upstream.KindInvalidKey {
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
	e.fake.SetKeys(fakeupstream.Key)
	id := e.channel(t, fakeupstream.Key)
	if r, err := e.svc.TestChannel(ctx, id); err != nil || r.Result != TestResultOK {
		t.Fatalf("first: %+v %v", r, err)
	}
	n := len(e.fake.Requests())
	r, err := e.svc.TestChannel(ctx, id)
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
	if _, err := e.svc.TestChannel(ctx, id); err == nil {
		t.Fatal("kv error not returned")
	}
	e.mr.SetError("")
	if _, err := e.svc.TestChannel(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestTestGroupChannel(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakeupstream.Key)
	g1, g2 := e.group(t, -100), e.group(t, -200)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	v, err := e.svc.CreateGroupChannel(ctx, 1, g1, CreateGroupChannelInput{TemplateID: tid, Name: "c", Key: fakeupstream.Key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.TestGroupChannel(ctx, g2, v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group: %v", err)
	}

	off, on := false, true
	if _, err := e.svc.UpdateTemplate(ctx, 1, tid, TemplateUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.TestGroupChannel(ctx, g1, v.ID); opReason(err) != ReasonTemplateDisabled {
		t.Fatalf("template disabled: %v", err)
	}
	if len(e.fake.Requests()) != 0 {
		t.Fatal("request sent with template disabled")
	}
	if _, err := e.svc.UpdateTemplate(ctx, 1, tid, TemplateUpdate{Enabled: &on}); err != nil {
		t.Fatal(err)
	}

	r, err := e.svc.TestGroupChannel(ctx, g1, v.ID)
	if err != nil || r.Result != TestResultOK {
		t.Fatalf("test: %+v %v", r, err)
	}
	reqs := e.fake.Requests()
	if len(reqs) != 1 || reqs[0].Header.Get("Authorization") != "Bearer "+fakeupstream.Key {
		t.Fatalf("requests: %+v", reqs)
	}
	r, err = e.svc.TestGroupChannel(ctx, g1, v.ID)
	if err != nil || r.Result != TestResultCooldown || len(e.fake.Requests()) != 1 {
		t.Fatalf("cooldown: %+v %v", r, err)
	}

	e.fake.SetKeys("someone-else-key-0000")
	e.mr.FastForward(10 * time.Second)
	r, err = e.svc.TestGroupChannel(ctx, g1, v.ID)
	if err != nil || r.Result != upstream.KindInvalidKey {
		t.Fatalf("invalid key: %+v %v", r, err)
	}
}

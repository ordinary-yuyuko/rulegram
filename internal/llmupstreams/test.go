package llmupstreams

import (
	"context"
	"errors"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	TestResultOK          = "ok"
	TestResultNoModelList = "no_model_list"
	TestResultReachable   = "reachable"
	TestResultCooldown    = "cooldown"
)

type TestResult struct {
	Result            string
	DurationMs        *int64
	UpstreamStatus    *int
	Models            []string
	TimedOut          bool
	RetryAfterSeconds int
	Detail            *string
}

func ceilSeconds(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + time.Second - 1) / time.Second)
}

func (s *Service) TestLLMUpstream(ctx context.Context, id int64) (TestResult, error) {
	c, err := store.GetLLMUpstream(ctx, s.o.DB, id)
	if err != nil {
		return TestResult{}, err
	}
	t := llmclient.Target{Protocol: c.Protocol, BaseURL: c.BaseURL, Timeout: EffectiveOf(platformRetry(*c), s.o.Defaults).Timeout}
	return s.runTest(ctx, kv.LLMUpstreamTestKey('p', id), "llm_upstream", id, t, func() (string, error) {
		if len(c.KeyCiphertext) == 0 {
			return "", nil
		}
		key, err := s.o.Key.Open(secrets.LLMUpstreamOwner(id), c.KeyCiphertext)
		return string(key), err
	})
}

func (s *Service) TestTemplate(ctx context.Context, id int64) (TestResult, error) {
	tpl, err := store.GetTemplate(ctx, s.o.DB, id)
	if err != nil {
		return TestResult{}, err
	}
	t := llmclient.Target{Protocol: tpl.Protocol, BaseURL: tpl.BaseURL, Timeout: s.o.Defaults.Timeout, Proxy: s.byok(ctx, s.o.Log).proxy}
	return s.runTest(ctx, kv.LLMUpstreamTestKey('t', id), "template", id, t, func() (string, error) { return "", nil })
}

func (s *Service) TestGroupLLMUpstream(ctx context.Context, groupID, id int64) (TestResult, error) {
	gc, err := store.GetGroupLLMUpstream(ctx, s.o.DB, groupID, id)
	if err != nil {
		return TestResult{}, err
	}
	bs := s.byok(ctx, s.o.Log)
	if _, ok, reason := ResolveGroup(*gc, groupID, bs.custom); !ok {
		return TestResult{}, &OpError{Reason: reason}
	}
	protocol, baseURL := groupEndpoint(*gc)
	t := llmclient.Target{Protocol: protocol, BaseURL: baseURL, Timeout: EffectiveOf(groupRetry(*gc), s.o.Defaults).Timeout, Proxy: bs.proxy}
	return s.runTest(ctx, kv.LLMUpstreamTestKey('g', id), "group_llm_upstream", id, t, func() (string, error) {
		key, err := s.o.Key.Open(secrets.GroupLLMUpstreamOwner(id), gc.KeyCiphertext)
		return string(key), err
	})
}

func (s *Service) runTest(ctx context.Context, cooldownKey, kind string, id int64, t llmclient.Target, key func() (string, error)) (TestResult, error) {
	ok, wait, err := s.o.KV.TakeCooldown(ctx, cooldownKey, s.o.TestCooldown)
	if err != nil {
		return TestResult{}, err
	}
	if !ok {
		return TestResult{Result: TestResultCooldown, RetryAfterSeconds: max(ceilSeconds(wait), 1)}, nil
	}
	t.Key, err = key()
	if err != nil {
		return TestResult{}, err
	}
	t.Identity = s.identity(ctx, s.o.Log)
	var ml llmclient.ModelList
	if t.Key != "" && llmclient.HasKeyEndpoint(t.Protocol) {
		ml, err = s.o.Upstream.VerifyKey(ctx, t)
		var ue *llmclient.Error
		if !errors.As(err, &ue) || ue.Kind != llmclient.KindInvalidKey {
			ml, err = s.o.Upstream.ListModels(ctx, t)
		}
	} else {
		ml, err = s.o.Upstream.ListModels(ctx, t)
	}
	res := testResult(ml, err, t.Key != "")
	if res.Result == "" {
		return TestResult{}, err
	}
	status := 0
	if res.UpstreamStatus != nil {
		status = *res.UpstreamStatus
	}
	s.o.Log.InfoContext(ctx, "LLM upstream test", "kind", kind, "id", id, "result", res.Result, "duration_ms", *res.DurationMs, "status", status)
	return res, nil
}

func testResult(ml llmclient.ModelList, err error, withKey bool) TestResult {
	ms := ml.Duration.Milliseconds()
	res := TestResult{DurationMs: &ms}
	if ml.Status != 0 {
		st := ml.Status
		res.UpstreamStatus = &st
	}
	if err == nil {
		res.Result = TestResultOK
		res.Models = ml.Models
		return res
	}
	var ue *llmclient.Error
	if !errors.As(err, &ue) {
		return TestResult{}
	}
	if ue.Status != 0 {
		st := ue.Status
		res.UpstreamStatus = &st
	}
	switch {
	case ue.Kind == llmclient.KindBadRequest && ue.Status == 404:
		res.Result = TestResultNoModelList
	case ue.Kind == llmclient.KindInvalidKey && !withKey:
		res.Result = TestResultReachable
	default:
		res.Result = ue.Kind
	}
	res.TimedOut = ue.TimedOut
	res.RetryAfterSeconds = ceilSeconds(ue.RetryAfter)
	if ue.Kind == llmclient.KindUnparseable {
		d := ue.Reason
		if d == "" {
			d = ue.Snippet
		}
		if d != "" {
			res.Detail = &d
		}
	}
	return res
}

package llmupstreams

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

func countingProxy(t *testing.T) (string, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		out := r.Clone(r.Context())
		out.RequestURI = ""
		resp, err := http.DefaultTransport.RoundTrip(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

func fieldErr(err error) FieldError {
	var op *OpError
	if !errors.As(err, &op) || op.Reason != ReasonInvalidInput || len(op.Fields) != 1 {
		return FieldError{}
	}
	return op.Fields[0]
}

func setCustom(t *testing.T, svc *Service, on bool) {
	t.Helper()
	if _, err := svc.SetSettings(context.Background(), 1, SettingsUpdate{GroupCustomBaseURL: &on}); err != nil {
		t.Fatal(err)
	}
}

func setProxy(t *testing.T, svc *Service, p string) Settings {
	t.Helper()
	s, err := svc.SetSettings(context.Background(), 1, SettingsUpdate{GroupProxy: &p})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGroupLLMUpstreamCustomBaseURL(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	gid := e.group(t, -100)
	in := CreateGroupLLMUpstreamInput{Protocol: store.ProtocolOpenAI, BaseURL: e.fake.OpenAIURL() + "/", Name: "own", Key: fakellm.Key}

	if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, in); fieldErr(err) != (FieldError{Field: "base_url", Code: CodeCustomNotAllowed}) {
		t.Fatalf("switched off: %v", err)
	}
	setCustom(t, e.svc, true)
	l, err := e.svc.ListForGroup(ctx, gid)
	if err != nil || !l.CustomBaseURL {
		t.Fatalf("list flag: %+v %v", l, err)
	}

	for name, c := range map[string]struct {
		in   CreateGroupLLMUpstreamInput
		want FieldError
	}{
		"no protocol":          {CreateGroupLLMUpstreamInput{BaseURL: "https://x.example.com", Name: "a", Key: gcKey}, FieldError{Field: "protocol", Code: CodeRequired}},
		"bad protocol":         {CreateGroupLLMUpstreamInput{Protocol: "nope", BaseURL: "https://x.example.com", Name: "a", Key: gcKey}, FieldError{Field: "protocol", Code: CodeNotSupported}},
		"no base URL":          {CreateGroupLLMUpstreamInput{Protocol: store.ProtocolOpenAI, Name: "a", Key: gcKey}, FieldError{Field: "base_url", Code: CodeRequired}},
		"bad base URL":         {CreateGroupLLMUpstreamInput{Protocol: store.ProtocolOpenAI, BaseURL: "ftp://x", Name: "a", Key: gcKey}, FieldError{Field: "base_url", Code: CodeInvalidURL}},
		"template and address": {CreateGroupLLMUpstreamInput{TemplateID: 1, BaseURL: "https://x.example.com", Name: "a", Key: gcKey}, FieldError{Field: "base_url", Code: CodeNotSupported}},
	} {
		if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, c.in); fieldErr(err) != c.want {
			t.Fatalf("%s: %v", name, err)
		}
	}

	v, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, in)
	if err != nil {
		t.Fatal(err)
	}
	if v.Template != nil || v.BaseURL == nil || *v.BaseURL != e.fake.OpenAIURL() || v.Protocol != store.ProtocolOpenAI || !v.Usable {
		t.Fatalf("view %+v", v)
	}
	if r, err := e.svc.TestGroupLLMUpstream(ctx, gid, v.ID); err != nil || r.Result != TestResultOK {
		t.Fatalf("test: %+v %v", r, err)
	}

	moved := e.fake.AnthropicURL()
	if v, err = e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, v.ID, UpdateGroupLLMUpstreamInput{BaseURL: &moved}); err != nil || *v.BaseURL != moved {
		t.Fatalf("update base URL: %+v %v", v, err)
	}
	tid := e.template(t, "t", "https://a.example.com")
	fromTpl, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "tpl", Key: gcKey})
	if err != nil {
		t.Fatal(err)
	}
	if fromTpl.Template == nil || fromTpl.Template.ID != tid || fromTpl.BaseURL != nil {
		t.Fatalf("template view %+v", fromTpl)
	}
	if _, err := e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, fromTpl.ID, UpdateGroupLLMUpstreamInput{BaseURL: &moved}); fieldErr(err) != (FieldError{Field: "base_url", Code: CodeNotSupported}) {
		t.Fatalf("template base URL: %v", err)
	}

	setCustom(t, e.svc, false)
	l, err = e.svc.ListForGroup(ctx, gid)
	if err != nil || l.CustomBaseURL || len(l.GroupLLMUpstreams) != 2 {
		t.Fatalf("list after off: %+v %v", l, err)
	}
	own := l.GroupLLMUpstreams[0]
	if own.Usable || own.UnusableReason == nil || *own.UnusableReason != ReasonCustomBaseURLDisabled || !l.GroupLLMUpstreams[1].Usable {
		t.Fatalf("after off: %+v", l.GroupLLMUpstreams)
	}
	n := len(e.fake.Requests())
	if _, err := e.svc.TestGroupLLMUpstream(ctx, gid, own.ID); opReason(err) != ReasonCustomBaseURLDisabled {
		t.Fatalf("test after off: %v", err)
	}
	if len(e.fake.Requests()) != n {
		t.Fatal("request sent with custom base URLs off")
	}
	if _, err := e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, own.ID, UpdateGroupLLMUpstreamInput{BaseURL: &moved}); fieldErr(err) != (FieldError{Field: "base_url", Code: CodeCustomNotAllowed}) {
		t.Fatalf("update after off: %v", err)
	}
}

func TestGroupProxySettings(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	s, err := e.svc.GetSettings(ctx)
	if err != nil || s.GroupProxy != "" || s.GroupCustomBaseURL {
		t.Fatalf("default: %+v %v", s, err)
	}
	for _, bad := range []string{"ftp://p.example.com", "p.example.com:1080", "socks5://", "socks5://p.example.com/x", "http://p.example.com?a=1"} {
		_, err := e.svc.SetSettings(ctx, 1, SettingsUpdate{GroupProxy: &bad})
		if fieldErr(err) != (FieldError{Field: "group_proxy", Code: CodeInvalidURL}) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if s = setProxy(t, e.svc, " SOCKS5://User:secret@P.Example.com:1080/ "); s.GroupProxy != "socks5://User:xxxxx@p.example.com:1080" {
		t.Fatalf("redacted: %q", s.GroupProxy)
	}
	setProxy(t, e.svc, s.GroupProxy)
	if b, _ := store.GetGroupBYOK(ctx, e.db); b.Proxy != "socks5://User:secret@p.example.com:1080" {
		t.Fatalf("echo kept: %q", b.Proxy)
	}
	if s = setProxy(t, e.svc, "http://p2.example.com:3128"); s.GroupProxy != "http://p2.example.com:3128" {
		t.Fatalf("replaced: %q", s.GroupProxy)
	}
	if s = setProxy(t, e.svc, ""); s.GroupProxy != "" {
		t.Fatalf("cleared: %q", s.GroupProxy)
	}
}

func TestGroupProxyUsed(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	gid := e.group(t, -100)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	platform := e.llmUpstream(t, fakellm.Key)
	proxy, hits := countingProxy(t)
	setProxy(t, e.svc, proxy)

	if r, err := e.svc.TestGroupLLMUpstream(ctx, gid, gc.ID); err != nil || r.Result != TestResultOK || hits.Load() == 0 {
		t.Fatalf("group test through proxy: %+v %v hits %d", r, err, hits.Load())
	}
	before := hits.Load()
	if _, err := e.svc.TestTemplate(ctx, tid); err != nil || hits.Load() == before {
		t.Fatalf("template test through proxy: %v hits %d", err, hits.Load())
	}
	before = hits.Load()
	if _, err := e.svc.TestLLMUpstream(ctx, platform); err != nil || hits.Load() != before {
		t.Fatalf("platform test must not use the proxy: %v hits %d", err, hits.Load())
	}

	before = hits.Load()
	res, err := e.svc.Invoke(ctx, InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID},
		Model: ModelChoice{ModelID: "gpt-x"}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	})
	if err != nil || hits.Load() == before {
		t.Fatalf("invoke through proxy: %+v %v hits %d", res, err, hits.Load())
	}
}

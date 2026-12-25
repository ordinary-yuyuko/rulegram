package llmupstreams

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

func identityUpdate(p ProgramIdentity) SettingsUpdate { return SettingsUpdate{ProgramIdentity: &p} }

func TestProgramIdentitySettings(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	s, err := e.svc.GetSettings(ctx)
	if err != nil || s.ProgramIdentity != DefaultProgramIdentity() {
		t.Fatalf("default: %+v %v", s, err)
	}
	s, err = e.svc.SetSettings(ctx, 7, identityUpdate(ProgramIdentity{Enabled: false, Referer: " https://Example.com/bot ", Title: "MyBot"}))
	if err != nil || s.ProgramIdentity != (ProgramIdentity{Referer: "https://example.com/bot", Title: "MyBot"}) || s.UpdatedBy == nil || *s.UpdatedBy != 7 {
		t.Fatalf("set: %+v %v", s, err)
	}
	if s.GroupLLMUpstreamLimit != store.DefaultGroupLLMUpstreamLimit {
		t.Fatalf("limit touched: %+v", s)
	}
	s, err = e.svc.SetSettings(ctx, 7, limitUpdate(5))
	if err != nil || s.GroupLLMUpstreamLimit != 5 || s.ProgramIdentity.Title != "MyBot" {
		t.Fatalf("partial: %+v %v", s, err)
	}
	s, err = e.svc.SetSettings(ctx, 7, identityUpdate(ProgramIdentity{Enabled: true}))
	if err != nil || s.ProgramIdentity != DefaultProgramIdentity() {
		t.Fatalf("empty restores defaults: %+v %v", s, err)
	}

	long := "https://example.com/" + strings.Repeat("a", maxRefererLen)
	cases := []struct {
		p     ProgramIdentity
		field string
		code  string
	}{
		{ProgramIdentity{Referer: "ftp://example.com"}, "program_identity.referer", CodeInvalidURL},
		{ProgramIdentity{Referer: "https://u:p@example.com"}, "program_identity.referer", CodeInvalidURL},
		{ProgramIdentity{Referer: "https://example.com/?a=1"}, "program_identity.referer", CodeInvalidURL},
		{ProgramIdentity{Referer: "https://example.com/#x"}, "program_identity.referer", CodeInvalidURL},
		{ProgramIdentity{Referer: "/relative"}, "program_identity.referer", CodeInvalidURL},
		{ProgramIdentity{Referer: long}, "program_identity.referer", CodeTooLong},
		{ProgramIdentity{Title: "机器人"}, "program_identity.title", CodeInvalidTitle},
		{ProgramIdentity{Title: "a\tb"}, "program_identity.title", CodeInvalidTitle},
		{ProgramIdentity{Title: strings.Repeat("a", maxTitleLen+1)}, "program_identity.title", CodeTooLong},
	}
	for _, tc := range cases {
		_, err := e.svc.SetSettings(ctx, 7, identityUpdate(tc.p))
		var op *OpError
		if !errors.As(err, &op) || op.Reason != ReasonInvalidInput || len(op.Fields) != 1 || op.Fields[0] != (FieldError{Field: tc.field, Code: tc.code}) {
			t.Errorf("%+v: %v", tc.p, err)
		}
	}
}

func TestProgramIdentityCache(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	e.svc.o.Clock = func() time.Time { return now }
	if id := e.svc.identity(ctx, e.svc.o.Log); id == nil || id.Referer != DefaultIdentityReferer || id.Title != DefaultIdentityTitle {
		t.Fatalf("default %+v", id)
	}
	if err := store.SetProgramIdentity(ctx, e.db, store.ProgramIdentity{Enabled: false}, 1, now); err != nil {
		t.Fatal(err)
	}
	if id := e.svc.identity(ctx, e.svc.o.Log); id == nil {
		t.Fatal("other process change visible before TTL")
	}
	now = now.Add(identityTTL)
	if id := e.svc.identity(ctx, e.svc.o.Log); id != nil {
		t.Fatalf("after TTL %+v", id)
	}
	if _, err := e.svc.SetSettings(ctx, 1, identityUpdate(ProgramIdentity{Enabled: true, Title: "MyBot"})); err != nil {
		t.Fatal(err)
	}
	if id := e.svc.identity(ctx, e.svc.o.Log); id == nil || id.Title != "MyBot" {
		t.Fatalf("local set not visible %+v", id)
	}
}

func TestProgramIdentityReadFailure(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	if err := store.PutSetting(ctx, e.db, store.SettingProgramIdentity, "not json", 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenRouterLLM, e.fake.OpenRouterURL(), fakellm.Key)
	if _, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid)); err != nil {
		t.Fatal(err)
	}
	r := e.fake.Requests()[0]
	if r.Header.Get("HTTP-Referer") != DefaultIdentityReferer || r.Header.Get("X-OpenRouter-Title") != DefaultIdentityTitle || r.Header.Get("User-Agent") == "" {
		t.Fatalf("headers %v", r.Header)
	}
	if !e.logs.has("ERROR", "read program identity failed") {
		t.Fatal("no error log")
	}
}

func TestProgramIdentitySentByInvokeAndTest(t *testing.T) {
	ctx := context.Background()
	protocols := map[string]func(*fakellm.Server) string{
		store.ProtocolJev:                 (*fakellm.Server).JevURL,
		store.ProtocolOpenAI:              (*fakellm.Server).OpenAIURL,
		store.ProtocolAnthropic:           (*fakellm.Server).AnthropicURL,
		store.ProtocolOpenRouterLLM:       (*fakellm.Server).OpenRouterURL,
		store.ProtocolOpenRouterDecisions: (*fakellm.Server).OpenRouterURL,
	}
	for _, off := range []bool{false, true} {
		e := invSetup(t)
		if off {
			if _, err := e.svc.SetSettings(ctx, 1, identityUpdate(ProgramIdentity{Enabled: false})); err != nil {
				t.Fatal(err)
			}
		}
		gid := e.group(t, -100)
		for p, u := range protocols {
			cid, pid := e.platform(t, p, u(e.fake), fakellm.Key)
			if _, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid)); err != nil {
				t.Fatalf("%s invoke: %v", p, err)
			}
			if res, err := e.svc.TestLLMUpstream(ctx, cid); err != nil || res.Result != TestResultOK {
				t.Fatalf("%s test: %+v %v", p, res, err)
			}
		}
		for _, r := range e.fake.Requests() {
			_, ua := r.Header["User-Agent"]
			openrouter := strings.HasPrefix(r.Path, "/openrouter")
			ref := r.Header.Get("HTTP-Referer")
			switch {
			case off && (ua || ref != "" || r.Header.Get("X-OpenRouter-Title") != ""):
				t.Errorf("off %s %v", r.Path, r.Header)
			case !off && !ua:
				t.Errorf("on %s no UA", r.Path)
			case !off && openrouter && (ref != DefaultIdentityReferer || r.Header.Get("X-OpenRouter-Title") != DefaultIdentityTitle):
				t.Errorf("on %s %v", r.Path, r.Header)
			case !off && !openrouter && ref != "":
				t.Errorf("on %s has referer", r.Path)
			}
		}
	}
}

func TestTestOpenRouterVerifiesKey(t *testing.T) {
	ctx := context.Background()
	for _, p := range []string{store.ProtocolOpenRouterLLM, store.ProtocolOpenRouterDecisions} {
		e := invSetup(t)
		good, _ := e.platform(t, p, e.fake.OpenRouterURL(), fakellm.Key)
		bad, _ := e.platform(t, p, e.fake.OpenRouterURL(), "sk-or-wrong-key")
		if res, err := e.svc.TestLLMUpstream(ctx, good); err != nil || res.Result != TestResultOK || len(res.Models) != 1 {
			t.Fatalf("%s good: %+v %v", p, res, err)
		}

		res, err := e.svc.TestLLMUpstream(ctx, bad)
		if err != nil || res.Result != "invalid_key" || res.UpstreamStatus == nil || *res.UpstreamStatus != 401 {
			t.Fatalf("%s bad: %+v %v", p, res, err)
		}
		var paths []string
		for _, r := range e.fake.Requests() {
			paths = append(paths, r.Path)
		}
		if strings.Join(paths, ",") != "/openrouter/api/v1/key,/openrouter/api/v1/models,/openrouter/api/v1/key" {
			t.Fatalf("%s paths %v", p, paths)
		}
	}
}

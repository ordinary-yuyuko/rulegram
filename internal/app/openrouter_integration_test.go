//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

type orIdentity struct {
	Enabled        bool   `json:"enabled"`
	Referer        string `json:"referer"`
	Title          string `json:"title"`
	DefaultReferer string `json:"default_referer"`
	DefaultTitle   string `json:"default_title"`
}

type orSettings struct {
	Limit           int        `json:"group_llm_upstream_limit"`
	ProgramIdentity orIdentity `json:"program_identity"`
}

func orQuestions() []llmclient.Question {
	return []llmclient.Question{
		{ID: "ad", Type: llmclient.TypeYesNo, Instructions: "Is it an ad?"},
		{ID: "kind", Type: llmclient.TypeChoice, Instructions: "Kind?", Options: []llmclient.Option{{Name: "spam"}, {Name: "scam"}}},
	}
}

func TestOpenRouter(t *testing.T) {
	ctx := context.Background()
	e := startRootLLMUpstreams(t)
	const settings = "/api/root/llm-upstream-settings"
	gid := e.mkGroup(t, -100991, "OpenRouter")

	t.Run("program identity settings", func(t *testing.T) {
		var s orSettings
		e.want(t, "get", e.call(t, e.root, http.MethodGet, settings, nil), 200, "", &s)
		def := orIdentity{Enabled: true, Referer: llmupstreams.DefaultIdentityReferer, Title: llmupstreams.DefaultIdentityTitle,
			DefaultReferer: llmupstreams.DefaultIdentityReferer, DefaultTitle: llmupstreams.DefaultIdentityTitle}
		if s.ProgramIdentity != def || s.Limit != 10 {
			t.Fatalf("default %+v", s)
		}
		for _, c := range []struct {
			body     map[string]any
			loc, msg string
		}{
			{map[string]any{"enabled": true, "referer": "ftp://x"}, "body.program_identity.referer", "invalid_url"},
			{map[string]any{"enabled": true, "referer": "https://x.com/" + strings.Repeat("a", 300)}, "body.program_identity.referer", "too_long"},
			{map[string]any{"enabled": true, "title": "机器人"}, "body.program_identity.title", "invalid_title"},
		} {
			r := e.call(t, e.root, http.MethodPut, settings, map[string]any{"program_identity": c.body})
			e.want(t, c.msg, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.loc, c.msg)
		}
		e.want(t, "limit only", e.call(t, e.root, http.MethodPut, settings, map[string]any{"group_llm_upstream_limit": 4}), 200, "", &s)
		if s.Limit != 4 || s.ProgramIdentity != def {
			t.Fatalf("limit only %+v", s)
		}
	})

	llm := e.createLLMUpstream(t, "OR chat", fakellm.ProtocolOpenRouterLLM, e.up.OpenRouterURL(), "sk-or-wrong")
	dec := e.createLLMUpstream(t, "OR decisions", fakellm.ProtocolOpenRouterDecisions, e.up.OpenRouterURL(), "sk-or-wrong")
	presets := map[int64]int64{}

	t.Run("test connection checks the key and lists each protocol's models", func(t *testing.T) {
		for _, c := range []struct {
			id     int64
			models string
		}{{llm.ID, "openai/gpt-test"}, {dec.ID, "typesafe/jev-latest"}} {
			before := len(e.up.Requests())
			if res := e.test(t, chTest(c.id)); res.Result != "invalid_key" {
				t.Fatalf("wrong key %+v", res)
			}
			if rs := e.up.Requests()[before:]; len(rs) != 1 || rs[0].Path != "/openrouter/api/v1/key" {
				t.Fatalf("wrong key requests %+v", rs)
			}
			e.want(t, "patch key", e.patchLLMUpstream(t, c.id, map[string]any{"key": fakellm.Key}), 200, "", nil)
			res := e.test(t, chTest(c.id))
			if res.Result != "ok" || strings.Join(res.Models, ",") != c.models {
				t.Fatalf("right key %+v", res)
			}
			var p rcPreset
			e.want(t, "preset", e.createPreset(t, c.id, c.models, c.models, ""), 201, "", &p)
			presets[c.id] = p.ID
		}
		e.want(t, "decisions params must be {}", e.createPreset(t, dec.ID, "x", "x", `{"temperature":1}`), 422, "invalid_input", nil)
	})

	invoke := func(t *testing.T, id int64) (llmupstreams.InvokeResult, fakellm.Request) {
		t.Helper()
		before := len(e.up.Requests())
		res, err := e.LLMUpstreams.Invoke(ctx, llmupstreams.InvokeRequest{GroupID: gid,
			LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: id},
			Model:       llmupstreams.ModelChoice{PresetID: presets[id]}, Content: json.RawMessage(`{"text":"cheap coins"}`), Questions: orQuestions()})
		if err != nil {
			t.Fatalf("invoke %d: %v", id, err)
		}
		rs := e.up.Requests()[before:]
		if len(rs) != 1 {
			t.Fatalf("requests %+v", rs)
		}
		return res, rs[0]
	}

	t.Run("decision outputs and default identity", func(t *testing.T) {
		res, r := invoke(t, dec.ID)
		if r.Path != "/openrouter/api/v1/decisions" || res.Answers["ad"].Probability == nil || res.Answers["kind"].Confidence == nil {
			t.Fatalf("decisions %s %+v", r.Path, res.Answers)
		}
		res, r2 := invoke(t, llm.ID)
		if r2.Path != "/openrouter/api/v1/chat/completions" || res.Answers["ad"].Probability != nil {
			t.Fatalf("llm %s %+v", r2.Path, res.Answers)
		}
		for _, r := range []fakellm.Request{r, r2} {
			if r.Header.Get("Http-Referer") != llmupstreams.DefaultIdentityReferer || r.Header.Get("X-Openrouter-Title") != llmupstreams.DefaultIdentityTitle ||
				!strings.HasPrefix(r.Header.Get("User-Agent"), "madoumaki/") {
				t.Fatalf("%s headers %v", r.Path, r.Header)
			}
		}
	})

	t.Run("custom identity, then off", func(t *testing.T) {
		e.want(t, "custom", e.call(t, e.root, http.MethodPut, settings,
			map[string]any{"program_identity": map[string]any{"enabled": true, "referer": "https://example.com/bot", "title": "MyBot"}}), 200, "", nil)
		_, r := invoke(t, llm.ID)
		if r.Header.Get("Http-Referer") != "https://example.com/bot" || r.Header.Get("X-Openrouter-Title") != "MyBot" {
			t.Fatalf("custom headers %v", r.Header)
		}
		e.want(t, "off", e.call(t, e.root, http.MethodPut, settings, map[string]any{"program_identity": map[string]any{"enabled": false}}), 200, "", nil)
		jev := e.createLLMUpstream(t, "OR jev", fakellm.ProtocolJev, e.up.JevURL(), fakellm.Key)
		before := len(e.up.Requests())
		for _, id := range []int64{llm.ID, dec.ID, jev.ID} {
			e.test(t, chTest(id))
		}
		invoke(t, dec.ID)
		for _, r := range e.up.Requests()[before:] {
			if _, ok := r.Header["User-Agent"]; ok || r.Header.Get("Http-Referer") != "" || r.Header.Get("X-Openrouter-Title") != "" {
				t.Fatalf("off %s headers %v", r.Path, r.Header)
			}
		}
		e.want(t, "back on", e.call(t, e.root, http.MethodPut, settings, map[string]any{"program_identity": map[string]any{"enabled": true}}), 200, "", nil)
	})

	t.Run("group LLM upstream from an OpenRouter template sends Root's identity", func(t *testing.T) {
		tpl := e.createTemplate(t, "OR tpl", fakellm.ProtocolOpenRouterDecisions, e.up.OpenRouterURL())
		gc, err := e.LLMUpstreams.CreateGroupLLMUpstream(ctx, rootID, gid, llmupstreams.CreateGroupLLMUpstreamInput{TemplateID: tpl.ID, Name: "ours", Key: fakellm.Key})
		if err != nil {
			t.Fatal(err)
		}
		before := len(e.up.Requests())
		res, err := e.LLMUpstreams.Invoke(ctx, llmupstreams.InvokeRequest{GroupID: gid,
			LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID},
			Model:       llmupstreams.ModelChoice{ModelID: "typesafe/jev-latest"}, Content: json.RawMessage(`{"text":"hi"}`), Questions: orQuestions()})
		if err != nil || res.Answers["ad"].Probability == nil {
			t.Fatalf("group invoke %+v %v", res, err)
		}
		r := e.up.Requests()[before]
		if r.Header.Get("Http-Referer") != llmupstreams.DefaultIdentityReferer || r.Header.Get("X-Openrouter-Title") != llmupstreams.DefaultIdentityTitle {
			t.Fatalf("group headers %v", r.Header)
		}
	})
}

//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

const (
	invPlatformKey = fakellm.Key
	invGroupKey    = "sk-group-own-key-7777abcd"
	invContent     = `{"text":"buy cheap coins now"}`
)

type invFixture struct {
	t    *testing.T
	env  *testutil.AppEnv
	fake *fakellm.Server
	svc  *llmupstreams.Service
	ctx  context.Context
	seq  int
}

func (f *invFixture) name(prefix string) string {
	f.seq++
	return prefix + "-" + strconv.Itoa(f.seq)
}

func (f *invFixture) group(chatID int64) int64 {
	f.t.Helper()
	now := time.Now()
	g := store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: "member", JoinedAt: now, CreatedAt: now, UpdatedAt: now}
	if err := f.env.DB.Create(&g).Error; err != nil {
		f.t.Fatal(err)
	}
	return g.ID
}

func (f *invFixture) url(protocol string) string {
	switch protocol {
	case store.ProtocolJev:
		return f.fake.JevURL()
	case store.ProtocolAnthropic:
		return f.fake.AnthropicURL()
	}
	return f.fake.OpenAIURL()
}

func (f *invFixture) platform(t *testing.T, protocol, baseURL string, key *string) int64 {
	t.Helper()
	if baseURL == "" {
		baseURL = f.url(protocol)
	}
	c, err := f.svc.CreateLLMUpstream(f.ctx, 1, llmupstreams.CreateLLMUpstreamInput{Name: f.name("p"), Protocol: protocol, BaseURL: baseURL, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (f *invFixture) preset(t *testing.T, llmUpstreamID int64, modelID, params string) int64 {
	t.Helper()
	in := llmupstreams.CreatePresetInput{DisplayName: f.name("m"), ModelID: modelID}
	if params != "" {
		in.ExtraParams = &params
	}
	p, err := f.svc.CreatePreset(f.ctx, 1, llmUpstreamID, in)
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func (f *invFixture) groupLLMUpstream(t *testing.T, groupID int64, protocol, key string) (gcID, tplID int64) {
	t.Helper()
	tpl, err := f.svc.CreateTemplate(f.ctx, 1, llmupstreams.TemplateInput{Name: f.name("t"), Protocol: protocol, BaseURL: f.url(protocol)})
	if err != nil {
		t.Fatal(err)
	}
	gc, err := f.svc.CreateGroupLLMUpstream(f.ctx, 1, groupID, llmupstreams.CreateGroupLLMUpstreamInput{TemplateID: tpl.ID, Name: f.name("g"), Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return gc.ID, tpl.ID
}

func (f *invFixture) decisions() int {
	n := 0
	for _, r := range f.fake.Requests() {
		if r.Method == http.MethodPost {
			n++
		}
	}
	return n
}

func (f *invFixture) usage(t *testing.T) []store.UsageRecord {
	t.Helper()
	var rows []store.UsageRecord
	if err := f.env.DB.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

type invDelta struct {
	reqs []fakellm.Request
	rows []store.UsageRecord
}

func (f *invFixture) measure(t *testing.T, extraRows int, fn func()) invDelta {
	t.Helper()
	reqs0, rows0 := len(f.fake.Requests()), len(f.usage(t))
	fn()
	reqs := f.fake.Requests()[reqs0:]
	rows := f.usage(t)[rows0:]
	var posts []fakellm.Request
	for _, r := range reqs {
		if r.Method == http.MethodPost {
			posts = append(posts, r)
		}
	}
	if len(rows) != len(posts)+extraRows {
		t.Fatalf("SC-005: %d decision requests, %d new usage rows (extra %d)", len(posts), len(rows), extraRows)
	}
	return invDelta{reqs: posts, rows: rows}
}

func (f *invFixture) reset() {
	f.fake.SetStructured(fakellm.StructuredSupported)
	f.fake.SetTool(fakellm.ToolCall)
	f.fake.SetAnswers(nil)
	f.fake.SetUsage(false, "")
}

func invQuestions() []llmclient.Question {
	return []llmclient.Question{
		{ID: "is_ad", Type: llmclient.TypeYesNo, Instructions: "Is this an advertisement?"},
		{ID: "kind", Type: llmclient.TypeChoice, Instructions: "What kind?", Options: []llmclient.Option{{Name: "spam"}, {Name: "scam", Description: "fraud"}}},
	}
}

func platformCall(groupID, llmUpstreamID, presetID int64) llmupstreams.InvokeRequest {
	return llmupstreams.InvokeRequest{
		GroupID: groupID, LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: llmUpstreamID},
		Model: llmupstreams.ModelChoice{PresetID: presetID}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	}
}

func groupCall(groupID, gcID int64, modelID, params string) llmupstreams.InvokeRequest {
	return llmupstreams.InvokeRequest{
		GroupID: groupID, LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gcID},
		Model: llmupstreams.ModelChoice{ModelID: modelID, ExtraParams: json.RawMessage(params)}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	}
}

func wantReject(t *testing.T, err error, reason string, params ...string) {
	t.Helper()
	var rej *llmupstreams.RejectionError
	if !errors.As(err, &rej) || rej.Reason != reason {
		t.Fatalf("want rejection %s, got %v", reason, err)
	}
	if params != nil && strings.Join(rej.Params, ",") != strings.Join(params, ",") {
		t.Fatalf("params %v, want %v", rej.Params, params)
	}
}

func wantKind(t *testing.T, err error, kind string) *llmclient.Error {
	t.Helper()
	var ue *llmclient.Error
	if !errors.As(err, &ue) || ue.Kind != kind {
		t.Fatalf("want upstream %s, got %v", kind, err)
	}
	return ue
}

func body(t *testing.T, r fakellm.Request) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatalf("request body: %v", err)
	}
	return m
}

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

func TestInvokeAcceptance(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	ln.Close()

	fake := fakellm.New(t)
	fake.SetKeys(invPlatformKey, invGroupKey)
	env := testutil.StartApp(t, testutil.AppOptions{
		LLM:           fake,
		ExtraLLMHosts: []string{closedAddr},
		Configure:     func(c *config.Config) { c.LLM.Timeout = time.Second },
	})
	f := &invFixture{t: t, env: env, fake: fake, svc: env.LLMUpstreams, ctx: context.Background()}
	g1, g2 := f.group(-1001), f.group(-1002)

	openaiCh := f.platform(t, store.ProtocolOpenAI, "", new(invPlatformKey))
	openaiPreset := f.preset(t, openaiCh, "gpt-plain", "")

	t.Run("AS1 group LLM upstream uses template address and group key", func(t *testing.T) {
		gc, _ := f.groupLLMUpstream(t, g1, store.ProtocolOpenAI, invGroupKey)
		var res llmupstreams.InvokeResult
		d := f.measure(t, 0, func() {
			var err error
			if res, err = f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", "")); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 1 || !strings.HasPrefix(d.reqs[0].Path, "/openai/v1/") || d.reqs[0].Header.Get("Authorization") != "Bearer "+invGroupKey {
			t.Fatalf("requests %+v", d.reqs)
		}
		if res.KeyType != llmupstreams.KeyTypeGroup || d.rows[0].KeyType != llmupstreams.KeyTypeGroup || d.rows[0].LLMUpstreamKind != store.LLMUpstreamKindGroup || d.rows[0].LLMUpstreamID != gc {
			t.Fatalf("key type %q row %+v", res.KeyType, d.rows[0])
		}
	})

	t.Run("AS2 platform LLM upstream uses platform key", func(t *testing.T) {
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, platformCall(g1, openaiCh, openaiPreset)); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 1 || d.reqs[0].Header.Get("Authorization") != "Bearer "+invPlatformKey || d.rows[0].KeyType != llmupstreams.KeyTypePlatform {
			t.Fatalf("requests %+v rows %+v", d.reqs, d.rows)
		}
	})

	t.Run("AS3 unusable LLM upstreams are rejected", func(t *testing.T) {
		disabled := f.platform(t, store.ProtocolOpenAI, "", new(invPlatformKey))
		dp := f.preset(t, disabled, "gpt-x", "")
		if _, err := f.svc.UpdateLLMUpstream(f.ctx, 1, disabled, llmupstreams.UpdateLLMUpstreamInput{Enabled: new(false)}); err != nil {
			t.Fatal(err)
		}
		noKey := f.platform(t, store.ProtocolOpenAI, "", nil)
		nkp := f.preset(t, noKey, "gpt-x", "")
		noModels := f.platform(t, store.ProtocolOpenAI, "", new(invPlatformKey))
		gc, tpl := f.groupLLMUpstream(t, g1, store.ProtocolOpenAI, invGroupKey)
		if _, err := f.svc.UpdateTemplate(f.ctx, 1, tpl, llmupstreams.TemplateUpdate{Enabled: new(false)}); err != nil {
			t.Fatal(err)
		}
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, disabled, dp))
			wantReject(t, err, llmupstreams.ReasonLLMUpstreamDisabled)
			_, err = f.svc.Invoke(f.ctx, platformCall(g1, noKey, nkp))
			wantReject(t, err, llmupstreams.ReasonNoKey)
			_, err = f.svc.Invoke(f.ctx, platformCall(g1, noModels, openaiPreset))
			wantReject(t, err, llmupstreams.ReasonNoModels)
			_, err = f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", ""))
			wantReject(t, err, llmupstreams.ReasonTemplateDisabled)
		})
		if len(d.reqs) != 0 || len(d.rows) != 0 {
			t.Fatal("rejected calls reached upstream")
		}
	})

	t.Run("AS4 invalid group key does not fall back to platform key", func(t *testing.T) {
		gc, _ := f.groupLLMUpstream(t, g1, store.ProtocolOpenAI, "sk-revoked-group-key-0000")
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", ""))
			wantKind(t, err, llmclient.KindInvalidKey)
		})
		if len(d.reqs) != 1 || d.rows[0].Outcome != llmclient.KindInvalidKey {
			t.Fatalf("requests %d rows %+v", len(d.reqs), d.rows)
		}
		if strings.Contains(d.reqs[0].Header.Get("Authorization"), invPlatformKey) {
			t.Fatal("platform key used")
		}
	})

	paramsCh := f.platform(t, store.ProtocolOpenAI, "", new(invPlatformKey))
	paramsPreset := f.preset(t, paramsCh, "gpt-tuned", `{"seed":1,"temperature":0.2}`)

	t.Run("AS5 preset model and params are sent", func(t *testing.T) {
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, platformCall(g1, paramsCh, paramsPreset)); err != nil {
				t.Fatal(err)
			}
		})
		b := body(t, d.reqs[0])
		if string(b["model"]) != `"gpt-tuned"` || string(b["seed"]) != "1" || string(b["temperature"]) != "0.2" {
			t.Fatalf("body %s", d.reqs[0].Body)
		}
		if d.rows[0].RequestedModel != "gpt-tuned" {
			t.Fatalf("row %+v", d.rows[0])
		}
	})

	t.Run("AS6 node params equal to preset are accepted", func(t *testing.T) {
		req := platformCall(g1, paramsCh, paramsPreset)
		req.Model.ExtraParams = json.RawMessage(`{"seed":1.0}`)
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, req); err != nil {
				t.Fatal(err)
			}
		})
		if b := body(t, d.reqs[0]); string(b["seed"]) != "1" || string(b["temperature"]) != "0.2" {
			t.Fatalf("body %s", d.reqs[0].Body)
		}
	})

	t.Run("AS7 node params not in preset are rejected", func(t *testing.T) {
		d := f.measure(t, 0, func() {
			for _, p := range []string{`{"seed":2,"top_p":0.5}`, `{"temperature":0.3}`} {
				req := platformCall(g1, paramsCh, paramsPreset)
				req.Model.ExtraParams = json.RawMessage(p)
				_, err := f.svc.Invoke(f.ctx, req)
				if strings.Contains(p, "top_p") {
					wantReject(t, err, llmupstreams.ReasonParamsNotInPreset, "seed", "top_p")
				} else {
					wantReject(t, err, llmupstreams.ReasonParamsNotInPreset, "temperature")
				}
			}
		})
		if len(d.reqs) != 0 {
			t.Fatal("request sent")
		}
	})

	t.Run("AS8 platform LLM upstream needs its own preset", func(t *testing.T) {
		f.measure(t, 0, func() {
			req := platformCall(g1, openaiCh, 0)
			req.Model.ModelID = "gpt-own"
			_, err := f.svc.Invoke(f.ctx, req)
			wantReject(t, err, llmupstreams.ReasonPresetRequired)
			_, err = f.svc.Invoke(f.ctx, platformCall(g1, openaiCh, paramsPreset))
			wantReject(t, err, llmupstreams.ReasonPresetNotFound)
		})
	})

	t.Run("AS9 group LLM upstream sends node model and params verbatim", func(t *testing.T) {
		gc, _ := f.groupLLMUpstream(t, g1, store.ProtocolOpenAI, invGroupKey)
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, groupCall(g1, gc, "my-model-v2", `{"temperature":0.70,"seed":1e2}`)); err != nil {
				t.Fatal(err)
			}
		})
		b := body(t, d.reqs[0])
		if string(b["model"]) != `"my-model-v2"` || string(b["temperature"]) != "0.70" || string(b["seed"]) != "1e2" {
			t.Fatalf("body %s", d.reqs[0].Body)
		}
	})

	t.Run("AS10 another group's LLM upstream is not found", func(t *testing.T) {
		gc, _ := f.groupLLMUpstream(t, g2, store.ProtocolOpenAI, invGroupKey)
		f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", ""))
			wantReject(t, err, llmupstreams.ReasonLLMUpstreamNotFound)
		})
	})

	t.Run("AS11 protected fields are rejected", func(t *testing.T) {
		gc, _ := f.groupLLMUpstream(t, g1, store.ProtocolAnthropic, invGroupKey)
		f.measure(t, 0, func() {
			req := platformCall(g1, openaiCh, openaiPreset)
			req.Model.ExtraParams = json.RawMessage(`{"model":"x"}`)
			_, err := f.svc.Invoke(f.ctx, req)
			wantReject(t, err, llmupstreams.ReasonParamsProtected, "model")
			_, err = f.svc.Invoke(f.ctx, groupCall(g1, gc, "claude-x", `{"tools":[]}`))
			wantReject(t, err, llmupstreams.ReasonParamsProtected, "tools")
		})
	})

	t.Run("AS12 answer shape is the same across protocols", func(t *testing.T) {
		jevCh := f.platform(t, store.ProtocolJev, "", new(invPlatformKey))
		jevPreset := f.preset(t, jevCh, "jev-default", "")
		antCh := f.platform(t, store.ProtocolAnthropic, "", new(invPlatformKey))
		antPreset := f.preset(t, antCh, "claude-plain", "")
		f.fake.SetAnswers(map[string]string{"q1": "uncertain"})
		defer f.reset()
		f.measure(t, 0, func() {
			jr, err := f.svc.Invoke(f.ctx, platformCall(g1, jevCh, jevPreset))
			if err != nil {
				t.Fatal(err)
			}
			yes, kind := jr.Answers["is_ad"], jr.Answers["kind"]
			if yes.Uncertain || yes.Probability == nil || yes.Yes != (*yes.Probability >= 0.5) ||
				kind.Uncertain || kind.Choice == "" || kind.Probabilities == nil || kind.Confidence == nil {
				t.Fatalf("jev answers %+v", jr.Answers)
			}
			for _, c := range []struct{ ch, preset int64 }{{openaiCh, openaiPreset}, {antCh, antPreset}} {
				r, err := f.svc.Invoke(f.ctx, platformCall(g1, c.ch, c.preset))
				if err != nil {
					t.Fatal(err)
				}
				yes, kind := r.Answers["is_ad"], r.Answers["kind"]
				if !yes.Uncertain || yes.Probability != nil || kind.Choice != "spam" || kind.Probabilities != nil || kind.Confidence != nil || len(r.Answers) != 2 {
					t.Fatalf("llm answers %+v", r.Answers)
				}
			}
		})
	})

	switchCh := f.platform(t, store.ProtocolOpenAI, "", new(invPlatformKey))
	switchPreset := f.preset(t, switchCh, "gpt-switch", "")

	t.Run("AS13 structured rejected switches to tool and remembers", func(t *testing.T) {
		defer f.reset()
		for _, mode := range []string{fakellm.StructuredReject400, fakellm.StructuredReject422} {
			ch := switchCh
			preset := switchPreset
			if mode == fakellm.StructuredReject422 {
				ch = f.platform(t, store.ProtocolAnthropic, "", new(invPlatformKey))
				preset = f.preset(t, ch, "claude-switch", "")
			}
			f.fake.SetStructured(mode)
			d := f.measure(t, 0, func() {
				if _, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset)); err != nil {
					t.Fatal(err)
				}
			})
			if len(d.reqs) != 2 || d.rows[0].Outcome != llmclient.KindBadRequest || d.rows[1].Outcome != store.OutcomeOK {
				t.Fatalf("%s: rows %+v", mode, d.rows)
			}
			d = f.measure(t, 0, func() {
				if _, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset)); err != nil {
					t.Fatal(err)
				}
			})
			if len(d.reqs) != 1 || body(t, d.reqs[0])["tools"] == nil {
				t.Fatalf("%s: second call %d requests", mode, len(d.reqs))
			}
		}
	})

	plainGC, _ := f.groupLLMUpstream(t, g1, store.ProtocolAnthropic, invGroupKey)

	t.Run("AS14 plain text reply switches to tool", func(t *testing.T) {
		defer f.reset()
		f.fake.SetStructured(fakellm.StructuredIgnorePlain)
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, groupCall(g1, plainGC, "claude-plain", "")); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 2 || d.rows[0].Outcome != llmclient.KindUnparseable {
			t.Fatalf("rows %+v", d.rows)
		}
		d = f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, groupCall(g1, plainGC, "claude-plain", "")); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 1 {
			t.Fatalf("second call %d requests", len(d.reqs))
		}
	})

	t.Run("AS15 tool failure with mark drops the mark", func(t *testing.T) {
		defer f.reset()
		cases := []struct {
			name string
			tool string
			call llmupstreams.InvokeRequest
			kind string
		}{
			{"platform reject400", fakellm.ToolReject400, platformCall(g1, switchCh, switchPreset), llmclient.KindBadRequest},
			{"group bad args", fakellm.ToolBadArgs, groupCall(g1, plainGC, "claude-plain", ""), llmclient.KindUnparseable},
		}
		for _, c := range cases {
			f.fake.SetTool(c.tool)
			d := f.measure(t, 0, func() {
				_, err := f.svc.Invoke(f.ctx, c.call)
				wantKind(t, err, c.kind)
			})
			if len(d.reqs) != 1 || body(t, d.reqs[0])["tools"] == nil {
				t.Fatalf("%s: %d requests", c.name, len(d.reqs))
			}
			f.fake.SetTool(fakellm.ToolCall)
			d = f.measure(t, 0, func() {
				if _, err := f.svc.Invoke(f.ctx, c.call); err != nil {
					t.Fatal(err)
				}
			})
			if len(d.reqs) != 1 || body(t, d.reqs[0])["tools"] != nil {
				t.Fatalf("%s: next call did not try structured first", c.name)
			}
		}
	})

	t.Run("AS16 unstructured or invalid answers are unparseable", func(t *testing.T) {
		defer f.reset()
		ch := f.platform(t, store.ProtocolOpenAI, "", new(invPlatformKey))
		preset := f.preset(t, ch, "gpt-broken", "")
		f.fake.SetStructured(fakellm.StructuredIgnorePlain)
		f.fake.SetTool(fakellm.ToolNoCall)
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset))
			wantKind(t, err, llmclient.KindUnparseable)
		})
		if len(d.reqs) != 2 {
			t.Fatalf("%d requests", len(d.reqs))
		}
		f.reset()
		content := func(s string) string {
			b, _ := json.Marshal(s)
			return `{"model":"gpt-broken","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":` + string(b) + `}}]}`
		}
		for _, answer := range []string{`{"q1":"yes"}`, `{"q1":"yes","q2":"o9"}`} {
			f.fake.Script(fakellm.Step{Body: content(answer)}, fakellm.Step{Body: content(answer)})
			d := f.measure(t, 0, func() {
				_, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset))
				wantKind(t, err, llmclient.KindUnparseable)
			})
			if len(d.reqs) != 2 {
				t.Fatalf("%s: %d requests", answer, len(d.reqs))
			}
		}
		for _, tc := range f.fake.ToolChoices() {
			if tc != `"auto"` && tc != `{"type":"auto"}` {
				t.Fatalf("forced tool choice %s", tc)
			}
		}
	})

	t.Run("AS17 error classification", func(t *testing.T) {
		jevCh := f.platform(t, store.ProtocolJev, "", new(invPlatformKey))
		jevPreset := f.preset(t, jevCh, "jev-default", "")
		call := platformCall(g1, jevCh, jevPreset)
		run := func(st fakellm.Step, kind string) *llmclient.Error {
			t.Helper()
			f.fake.Script(st)
			var ue *llmclient.Error
			d := f.measure(t, 0, func() {
				_, err := f.svc.Invoke(f.ctx, call)
				ue = wantKind(t, err, kind)
			})
			if len(d.reqs) != 1 || d.rows[0].Outcome != kind {
				t.Fatalf("status %d: rows %+v", st.Status, d.rows)
			}
			return ue
		}
		if ue := run(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"3"}}, Body: `{}`}, llmclient.KindRateLimited); ue.RetryAfter != 3*time.Second {
			t.Fatalf("retry after %v", ue.RetryAfter)
		}
		f.env.Valkey.Del(f.ctx, kv.LLMPauseKey(jevCh))
		date := time.Now().Add(5 * time.Second).UTC().Format(http.TimeFormat)
		if ue := run(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {date}}, Body: `{}`}, llmclient.KindRateLimited); ue.RetryAfter < 3*time.Second || ue.RetryAfter > 6*time.Second {
			t.Fatalf("retry after date %v", ue.RetryAfter)
		}
		for _, c := range []struct {
			status int
			kind   string
		}{
			{529, llmclient.KindRateLimited}, {500, llmclient.KindUpstreamError}, {503, llmclient.KindUpstreamError},
			{400, llmclient.KindBadRequest}, {413, llmclient.KindBadRequest}, {422, llmclient.KindBadRequest},
			{401, llmclient.KindInvalidKey}, {403, llmclient.KindInvalidKey},
		} {
			run(fakellm.Step{Status: c.status, Body: `{}`}, c.kind)
		}
		run(fakellm.Step{Status: 302, Header: http.Header{"Location": {"http://elsewhere.example/"}}}, llmclient.KindUpstreamError)
		if ue := run(fakellm.Step{Status: 200, Body: `{"unexpected":true}`}, llmclient.KindUnparseable); ue.Reason == "" {
			t.Fatal("no reason code")
		}
		huge := `{"model":"x","pad":"` + strings.Repeat("a", 9<<20) + `"}`
		if ue := run(fakellm.Step{Status: 200, Body: huge}, llmclient.KindUnparseable); ue.Reason != llmclient.ReasonTooLarge {
			t.Fatalf("reason %q", ue.Reason)
		}
	})

	t.Run("AS18 timeouts and unreachable addresses", func(t *testing.T) {
		f.fake.Script(fakellm.Step{Delay: 10 * time.Second})
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, openaiCh, openaiPreset))
			if ue := wantKind(t, err, llmclient.KindTimeoutNetwork); !ue.TimedOut {
				t.Fatal("TimedOut false")
			}
		})
		if len(d.rows) != 1 || d.rows[0].Outcome != llmclient.KindTimeoutNetwork || d.rows[0].UpstreamStatus != nil {
			t.Fatalf("rows %+v", d.rows)
		}

		dead := f.platform(t, store.ProtocolOpenAI, "http://"+closedAddr+"/v1", new(invPlatformKey))
		deadPreset := f.preset(t, dead, "gpt-dead", "")
		d = f.measure(t, 1, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, dead, deadPreset))
			if ue := wantKind(t, err, llmclient.KindTimeoutNetwork); ue.TimedOut {
				t.Fatal("TimedOut true for refused connection")
			}
		})
		if len(d.reqs) != 0 || len(d.rows) != 1 || d.rows[0].Outcome != llmclient.KindTimeoutNetwork {
			t.Fatalf("reqs %d rows %+v", len(d.reqs), d.rows)
		}
	})

	t.Run("AS19 jev records requested and responding model", func(t *testing.T) {
		defer f.reset()
		jevCh := f.platform(t, store.ProtocolJev, "", new(invPlatformKey))
		jevPreset := f.preset(t, jevCh, "jev-alias", "")
		f.fake.SetUsage(true, "jev-2026-12-01")
		var res llmupstreams.InvokeResult
		d := f.measure(t, 0, func() {
			var err error
			if res, err = f.svc.Invoke(f.ctx, platformCall(g1, jevCh, jevPreset)); err != nil {
				t.Fatal(err)
			}
		})
		r := d.rows[0]
		if res.Model != "jev-2026-12-01" || r.RequestedModel != "jev-alias" || r.ResponseModel == nil || *r.ResponseModel != "jev-2026-12-01" ||
			r.InputTokens == nil || *r.InputTokens != 120 {
			t.Fatalf("result %+v row %+v", res, r)
		}
	})

	t.Run("canceled after send records canceled", func(t *testing.T) {
		arrived := make(chan struct{}, 1)
		f.fake.Script(fakellm.Step{Delay: 10 * time.Second, Arrived: arrived})
		ctx, cancel := context.WithCancel(f.ctx)
		go func() { <-arrived; cancel() }()
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(ctx, platformCall(g1, openaiCh, openaiPreset)); !errors.Is(err, context.Canceled) {
				t.Fatalf("err %v", err)
			}
		})
		if len(d.rows) != 1 || d.rows[0].Outcome != store.OutcomeCanceled {
			t.Fatalf("rows %+v", d.rows)
		}
	})

	t.Run("256 options are rejected", func(t *testing.T) {
		opts := make([]llmclient.Option, 256)
		for i := range opts {
			opts[i] = llmclient.Option{Name: "o" + strconv.Itoa(i)}
		}
		req := platformCall(g1, openaiCh, openaiPreset)
		req.Questions = []llmclient.Question{{ID: "k", Type: llmclient.TypeChoice, Instructions: "pick", Options: opts}}
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, req)
			wantReject(t, err, llmupstreams.ReasonQuestionsInvalid)
		})
		if len(d.reqs) != 0 {
			t.Fatal("request sent")
		}
	})
}

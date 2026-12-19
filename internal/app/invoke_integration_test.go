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

	"github.com/ordinary-yuyuko/rulegram/internal/channels"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakeupstream"
	"github.com/ordinary-yuyuko/rulegram/internal/upstream"
)

const (
	invPlatformKey = fakeupstream.Key
	invGroupKey    = "sk-group-own-key-7777abcd"
	invContent     = "buy cheap coins now"
)

type invFixture struct {
	t    *testing.T
	env  *testutil.AppEnv
	fake *fakeupstream.Server
	svc  *channels.Service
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
	c, err := f.svc.CreateChannel(f.ctx, 1, channels.CreateChannelInput{Name: f.name("p"), Protocol: protocol, BaseURL: baseURL, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (f *invFixture) preset(t *testing.T, channelID int64, modelID, params string) int64 {
	t.Helper()
	in := channels.CreatePresetInput{DisplayName: f.name("m"), ModelID: modelID}
	if params != "" {
		in.ExtraParams = &params
	}
	p, err := f.svc.CreatePreset(f.ctx, 1, channelID, in)
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func (f *invFixture) groupChannel(t *testing.T, groupID int64, protocol, key string) (gcID, tplID int64) {
	t.Helper()
	tpl, err := f.svc.CreateTemplate(f.ctx, 1, channels.TemplateInput{Name: f.name("t"), Protocol: protocol, BaseURL: f.url(protocol)})
	if err != nil {
		t.Fatal(err)
	}
	gc, err := f.svc.CreateGroupChannel(f.ctx, 1, groupID, channels.CreateGroupChannelInput{TemplateID: tpl.ID, Name: f.name("g"), Key: key})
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
	reqs []fakeupstream.Request
	rows []store.UsageRecord
}

func (f *invFixture) measure(t *testing.T, extraRows int, fn func()) invDelta {
	t.Helper()
	reqs0, rows0 := len(f.fake.Requests()), len(f.usage(t))
	fn()
	reqs := f.fake.Requests()[reqs0:]
	rows := f.usage(t)[rows0:]
	var posts []fakeupstream.Request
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
	f.fake.SetStructured(fakeupstream.StructuredSupported)
	f.fake.SetTool(fakeupstream.ToolCall)
	f.fake.SetAnswers(nil)
	f.fake.SetUsage(false, "")
}

func invQuestions() []upstream.Question {
	return []upstream.Question{
		{ID: "is_ad", Type: upstream.TypeYesNo, Instructions: "Is this an advertisement?"},
		{ID: "kind", Type: upstream.TypeChoice, Instructions: "What kind?", Options: []upstream.Option{{Name: "spam"}, {Name: "scam", Description: "fraud"}}},
	}
}

func platformCall(groupID, channelID, presetID int64) channels.InvokeRequest {
	return channels.InvokeRequest{
		GroupID: groupID, Channel: channels.ChannelRef{Kind: store.ChannelKindPlatform, ID: channelID},
		Model: channels.ModelChoice{PresetID: presetID}, Content: invContent, Questions: invQuestions(),
	}
}

func groupCall(groupID, gcID int64, modelID, params string) channels.InvokeRequest {
	return channels.InvokeRequest{
		GroupID: groupID, Channel: channels.ChannelRef{Kind: store.ChannelKindGroup, ID: gcID},
		Model: channels.ModelChoice{ModelID: modelID, ExtraParams: json.RawMessage(params)}, Content: invContent, Questions: invQuestions(),
	}
}

func wantReject(t *testing.T, err error, reason string, params ...string) {
	t.Helper()
	var rej *channels.Rejection
	if !errors.As(err, &rej) || rej.Reason != reason {
		t.Fatalf("want rejection %s, got %v", reason, err)
	}
	if params != nil && strings.Join(rej.Params, ",") != strings.Join(params, ",") {
		t.Fatalf("params %v, want %v", rej.Params, params)
	}
}

func wantKind(t *testing.T, err error, kind string) *upstream.Error {
	t.Helper()
	var ue *upstream.Error
	if !errors.As(err, &ue) || ue.Kind != kind {
		t.Fatalf("want upstream %s, got %v", kind, err)
	}
	return ue
}

func body(t *testing.T, r fakeupstream.Request) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatalf("request body: %v", err)
	}
	return m
}

func ptr[T any](v T) *T { return &v }

func TestInvokeAcceptance(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	ln.Close()

	fake := fakeupstream.New(t)
	fake.SetKeys(invPlatformKey, invGroupKey)
	env := testutil.StartApp(t, testutil.AppOptions{
		Upstream:           fake,
		ExtraUpstreamHosts: []string{closedAddr},
		Configure:          func(c *config.Config) { c.Upstream.Timeout = time.Second },
	})
	f := &invFixture{t: t, env: env, fake: fake, svc: env.Channels, ctx: context.Background()}
	g1, g2 := f.group(-1001), f.group(-1002)

	openaiCh := f.platform(t, store.ProtocolOpenAI, "", ptr(invPlatformKey))
	openaiPreset := f.preset(t, openaiCh, "gpt-plain", "")

	t.Run("AS1 group channel uses template address and group key", func(t *testing.T) {
		gc, _ := f.groupChannel(t, g1, store.ProtocolOpenAI, invGroupKey)
		var res channels.InvokeResult
		d := f.measure(t, 0, func() {
			var err error
			if res, err = f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", "")); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 1 || !strings.HasPrefix(d.reqs[0].Path, "/openai/v1/") || d.reqs[0].Header.Get("Authorization") != "Bearer "+invGroupKey {
			t.Fatalf("requests %+v", d.reqs)
		}
		if res.KeyType != channels.KeyTypeGroup || d.rows[0].KeyType != channels.KeyTypeGroup || d.rows[0].ChannelKind != store.ChannelKindGroup || d.rows[0].ChannelID != gc {
			t.Fatalf("key type %q row %+v", res.KeyType, d.rows[0])
		}
	})

	t.Run("AS2 platform channel uses platform key", func(t *testing.T) {
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, platformCall(g1, openaiCh, openaiPreset)); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 1 || d.reqs[0].Header.Get("Authorization") != "Bearer "+invPlatformKey || d.rows[0].KeyType != channels.KeyTypePlatform {
			t.Fatalf("requests %+v rows %+v", d.reqs, d.rows)
		}
	})

	t.Run("AS3 unusable channels are rejected", func(t *testing.T) {
		disabled := f.platform(t, store.ProtocolOpenAI, "", ptr(invPlatformKey))
		dp := f.preset(t, disabled, "gpt-x", "")
		if _, err := f.svc.UpdateChannel(f.ctx, 1, disabled, channels.UpdateChannelInput{Enabled: ptr(false)}); err != nil {
			t.Fatal(err)
		}
		noKey := f.platform(t, store.ProtocolOpenAI, "", nil)
		nkp := f.preset(t, noKey, "gpt-x", "")
		noModels := f.platform(t, store.ProtocolOpenAI, "", ptr(invPlatformKey))
		gc, tpl := f.groupChannel(t, g1, store.ProtocolOpenAI, invGroupKey)
		if _, err := f.svc.UpdateTemplate(f.ctx, 1, tpl, channels.TemplateUpdate{Enabled: ptr(false)}); err != nil {
			t.Fatal(err)
		}
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, disabled, dp))
			wantReject(t, err, channels.ReasonChannelDisabled)
			_, err = f.svc.Invoke(f.ctx, platformCall(g1, noKey, nkp))
			wantReject(t, err, channels.ReasonNoKey)
			_, err = f.svc.Invoke(f.ctx, platformCall(g1, noModels, openaiPreset))
			wantReject(t, err, channels.ReasonNoModels)
			_, err = f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", ""))
			wantReject(t, err, channels.ReasonTemplateDisabled)
		})
		if len(d.reqs) != 0 || len(d.rows) != 0 {
			t.Fatal("rejected calls reached upstream")
		}
	})

	t.Run("AS4 invalid group key does not fall back to platform key", func(t *testing.T) {
		gc, _ := f.groupChannel(t, g1, store.ProtocolOpenAI, "sk-revoked-group-key-0000")
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", ""))
			wantKind(t, err, upstream.KindInvalidKey)
		})
		if len(d.reqs) != 1 || d.rows[0].Outcome != upstream.KindInvalidKey {
			t.Fatalf("requests %d rows %+v", len(d.reqs), d.rows)
		}
		if strings.Contains(d.reqs[0].Header.Get("Authorization"), invPlatformKey) {
			t.Fatal("platform key used")
		}
	})

	paramsCh := f.platform(t, store.ProtocolOpenAI, "", ptr(invPlatformKey))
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
					wantReject(t, err, channels.ReasonParamsNotInPreset, "seed", "top_p")
				} else {
					wantReject(t, err, channels.ReasonParamsNotInPreset, "temperature")
				}
			}
		})
		if len(d.reqs) != 0 {
			t.Fatal("request sent")
		}
	})

	t.Run("AS8 platform channel needs its own preset", func(t *testing.T) {
		f.measure(t, 0, func() {
			req := platformCall(g1, openaiCh, 0)
			req.Model.ModelID = "gpt-own"
			_, err := f.svc.Invoke(f.ctx, req)
			wantReject(t, err, channels.ReasonPresetRequired)
			_, err = f.svc.Invoke(f.ctx, platformCall(g1, openaiCh, paramsPreset))
			wantReject(t, err, channels.ReasonPresetNotFound)
		})
	})

	t.Run("AS9 group channel sends node model and params verbatim", func(t *testing.T) {
		gc, _ := f.groupChannel(t, g1, store.ProtocolOpenAI, invGroupKey)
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

	t.Run("AS10 another group's channel is not found", func(t *testing.T) {
		gc, _ := f.groupChannel(t, g2, store.ProtocolOpenAI, invGroupKey)
		f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, groupCall(g1, gc, "gpt-own", ""))
			wantReject(t, err, channels.ReasonChannelNotFound)
		})
	})

	t.Run("AS11 protected fields are rejected", func(t *testing.T) {
		gc, _ := f.groupChannel(t, g1, store.ProtocolAnthropic, invGroupKey)
		f.measure(t, 0, func() {
			req := platformCall(g1, openaiCh, openaiPreset)
			req.Model.ExtraParams = json.RawMessage(`{"model":"x"}`)
			_, err := f.svc.Invoke(f.ctx, req)
			wantReject(t, err, channels.ReasonParamsProtected, "model")
			_, err = f.svc.Invoke(f.ctx, groupCall(g1, gc, "claude-x", `{"tools":[]}`))
			wantReject(t, err, channels.ReasonParamsProtected, "tools")
		})
	})

	t.Run("AS12 answer shape is the same across protocols", func(t *testing.T) {
		jevCh := f.platform(t, store.ProtocolJev, "", ptr(invPlatformKey))
		jevPreset := f.preset(t, jevCh, "jev-default", "")
		antCh := f.platform(t, store.ProtocolAnthropic, "", ptr(invPlatformKey))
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

	switchCh := f.platform(t, store.ProtocolOpenAI, "", ptr(invPlatformKey))
	switchPreset := f.preset(t, switchCh, "gpt-switch", "")

	t.Run("AS13 structured rejected switches to tool and remembers", func(t *testing.T) {
		defer f.reset()
		for _, mode := range []string{fakeupstream.StructuredReject400, fakeupstream.StructuredReject422} {
			ch := switchCh
			preset := switchPreset
			if mode == fakeupstream.StructuredReject422 {
				ch = f.platform(t, store.ProtocolAnthropic, "", ptr(invPlatformKey))
				preset = f.preset(t, ch, "claude-switch", "")
			}
			f.fake.SetStructured(mode)
			d := f.measure(t, 0, func() {
				if _, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset)); err != nil {
					t.Fatal(err)
				}
			})
			if len(d.reqs) != 2 || d.rows[0].Outcome != upstream.KindBadRequest || d.rows[1].Outcome != store.OutcomeOK {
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

	plainGC, _ := f.groupChannel(t, g1, store.ProtocolAnthropic, invGroupKey)

	t.Run("AS14 plain text reply switches to tool", func(t *testing.T) {
		defer f.reset()
		f.fake.SetStructured(fakeupstream.StructuredIgnorePlain)
		d := f.measure(t, 0, func() {
			if _, err := f.svc.Invoke(f.ctx, groupCall(g1, plainGC, "claude-plain", "")); err != nil {
				t.Fatal(err)
			}
		})
		if len(d.reqs) != 2 || d.rows[0].Outcome != upstream.KindUnparseable {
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
			call channels.InvokeRequest
			kind string
		}{
			{"platform reject400", fakeupstream.ToolReject400, platformCall(g1, switchCh, switchPreset), upstream.KindBadRequest},
			{"group bad args", fakeupstream.ToolBadArgs, groupCall(g1, plainGC, "claude-plain", ""), upstream.KindUnparseable},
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
			f.fake.SetTool(fakeupstream.ToolCall)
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
		ch := f.platform(t, store.ProtocolOpenAI, "", ptr(invPlatformKey))
		preset := f.preset(t, ch, "gpt-broken", "")
		f.fake.SetStructured(fakeupstream.StructuredIgnorePlain)
		f.fake.SetTool(fakeupstream.ToolNoCall)
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset))
			wantKind(t, err, upstream.KindUnparseable)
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
			f.fake.Script(fakeupstream.Step{Body: content(answer)}, fakeupstream.Step{Body: content(answer)})
			d := f.measure(t, 0, func() {
				_, err := f.svc.Invoke(f.ctx, platformCall(g1, ch, preset))
				wantKind(t, err, upstream.KindUnparseable)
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
		jevCh := f.platform(t, store.ProtocolJev, "", ptr(invPlatformKey))
		jevPreset := f.preset(t, jevCh, "jev-default", "")
		call := platformCall(g1, jevCh, jevPreset)
		run := func(st fakeupstream.Step, kind string) *upstream.Error {
			t.Helper()
			f.fake.Script(st)
			var ue *upstream.Error
			d := f.measure(t, 0, func() {
				_, err := f.svc.Invoke(f.ctx, call)
				ue = wantKind(t, err, kind)
			})
			if len(d.reqs) != 1 || d.rows[0].Outcome != kind {
				t.Fatalf("status %d: rows %+v", st.Status, d.rows)
			}
			return ue
		}
		if ue := run(fakeupstream.Step{Status: 429, Header: http.Header{"Retry-After": {"3"}}, Body: `{}`}, upstream.KindRateLimited); ue.RetryAfter != 3*time.Second {
			t.Fatalf("retry after %v", ue.RetryAfter)
		}
		date := time.Now().Add(5 * time.Second).UTC().Format(http.TimeFormat)
		if ue := run(fakeupstream.Step{Status: 429, Header: http.Header{"Retry-After": {date}}, Body: `{}`}, upstream.KindRateLimited); ue.RetryAfter < 3*time.Second || ue.RetryAfter > 6*time.Second {
			t.Fatalf("retry after date %v", ue.RetryAfter)
		}
		for _, c := range []struct {
			status int
			kind   string
		}{
			{529, upstream.KindRateLimited}, {500, upstream.KindUpstreamError}, {503, upstream.KindUpstreamError},
			{400, upstream.KindBadRequest}, {413, upstream.KindBadRequest}, {422, upstream.KindBadRequest},
			{401, upstream.KindInvalidKey}, {403, upstream.KindInvalidKey},
		} {
			run(fakeupstream.Step{Status: c.status, Body: `{}`}, c.kind)
		}
		run(fakeupstream.Step{Status: 302, Header: http.Header{"Location": {"http://elsewhere.example/"}}}, upstream.KindUpstreamError)
		if ue := run(fakeupstream.Step{Status: 200, Body: `{"unexpected":true}`}, upstream.KindUnparseable); ue.Reason == "" {
			t.Fatal("no reason code")
		}
		huge := `{"model":"x","pad":"` + strings.Repeat("a", 9<<20) + `"}`
		if ue := run(fakeupstream.Step{Status: 200, Body: huge}, upstream.KindUnparseable); ue.Reason != upstream.ReasonTooLarge {
			t.Fatalf("reason %q", ue.Reason)
		}
	})

	t.Run("AS18 timeouts and unreachable addresses", func(t *testing.T) {
		f.fake.Script(fakeupstream.Step{Delay: 10 * time.Second})
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, openaiCh, openaiPreset))
			if ue := wantKind(t, err, upstream.KindTimeoutNetwork); !ue.TimedOut {
				t.Fatal("TimedOut false")
			}
		})
		if len(d.rows) != 1 || d.rows[0].Outcome != upstream.KindTimeoutNetwork || d.rows[0].UpstreamStatus != nil {
			t.Fatalf("rows %+v", d.rows)
		}

		dead := f.platform(t, store.ProtocolOpenAI, "http://"+closedAddr+"/v1", ptr(invPlatformKey))
		deadPreset := f.preset(t, dead, "gpt-dead", "")
		d = f.measure(t, 1, func() {
			_, err := f.svc.Invoke(f.ctx, platformCall(g1, dead, deadPreset))
			if ue := wantKind(t, err, upstream.KindTimeoutNetwork); ue.TimedOut {
				t.Fatal("TimedOut true for refused connection")
			}
		})
		if len(d.reqs) != 0 || len(d.rows) != 1 || d.rows[0].Outcome != upstream.KindTimeoutNetwork {
			t.Fatalf("reqs %d rows %+v", len(d.reqs), d.rows)
		}
	})

	t.Run("AS19 jev records requested and responding model", func(t *testing.T) {
		defer f.reset()
		jevCh := f.platform(t, store.ProtocolJev, "", ptr(invPlatformKey))
		jevPreset := f.preset(t, jevCh, "jev-alias", "")
		f.fake.SetUsage(true, "jev-2026-12-01")
		var res channels.InvokeResult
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
		f.fake.Script(fakeupstream.Step{Delay: 10 * time.Second, Arrived: arrived})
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
		opts := make([]upstream.Option, 256)
		for i := range opts {
			opts[i] = upstream.Option{Name: "o" + strconv.Itoa(i)}
		}
		req := platformCall(g1, openaiCh, openaiPreset)
		req.Questions = []upstream.Question{{ID: "k", Type: upstream.TypeChoice, Instructions: "pick", Options: opts}}
		d := f.measure(t, 0, func() {
			_, err := f.svc.Invoke(f.ctx, req)
			wantReject(t, err, channels.ReasonQuestionsInvalid)
		})
		if len(d.reqs) != 0 {
			t.Fatal("request sent")
		}
	})
}

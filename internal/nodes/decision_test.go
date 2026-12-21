package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

func TestDecisionRunAttempts(t *testing.T) {
	at := time.Unix(1700000000, 0)
	attempts := []llmupstreams.Attempt{
		{StartedAt: at, Duration: time.Second, Outcome: llmclient.KindUpstreamError, Requests: 1},
		{StartedAt: at.Add(2 * time.Second), Duration: time.Second, Outcome: "ok", Requests: 1},
	}
	for _, tc := range []struct {
		name string
		err  error
	}{{"ok", nil}, {"failed", errors.New("boom")}} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: runSnap(), err: tc.err,
				res: llmupstreams.InvokeResult{Answers: map[string]llmclient.Answer{"spam": {Yes: true}}, Attempts: attempts}}
			res, _ := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("message"), curMsg(env))
			if d := res.Step.Decision; d == nil || !reflect.DeepEqual(d.Attempts, attempts) {
				t.Fatalf("decision = %+v", res.Step.Decision)
			}
		})
	}
}

func TestDecisionRunQuotaResetAt(t *testing.T) {
	reset := time.Unix(1700000000, 0)
	for _, tc := range []struct {
		name string
		err  error
		want *time.Time
	}{
		{"quota", fmt.Errorf("x: %w", &llmupstreams.QuotaError{ResetAt: reset}), &reset},
		{"other", errors.New("boom"), nil},
		{"ok", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: runSnap(), err: tc.err, res: llmupstreams.InvokeResult{Answers: map[string]llmclient.Answer{"spam": {Yes: true}}}}
			res, _ := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("message"), curMsg(env))
			d := res.Step.Decision
			if d == nil || !reflect.DeepEqual(d.QuotaResetAt, tc.want) {
				t.Fatalf("decision = %+v", d)
			}
		})
	}
}

func TestDecisionUpstreamHelper(t *testing.T) {
	ref, ok := DecisionUpstream(json.RawMessage(dec(grp, `{"model_id":"m"}`, blk, q1)))
	if !ok || ref != (llmupstreams.LLMUpstreamRef{Kind: UpstreamGroup, ID: 4}) {
		t.Fatalf("ref = %+v %v", ref, ok)
	}
	for _, raw := range []string{`{"blocks":["message"]}`, `[1]`, `{"llm_upstream":"x"}`, `{"llm_upstream":null}`} {
		if _, ok := DecisionUpstream(json.RawMessage(raw)); ok {
			t.Errorf("%s: ok", raw)
		}
	}
}

func TestDecisionProtocol(t *testing.T) {
	for _, p := range []string{`"jev"`, `"anything"`} {
		raw := `{"protocol":` + p + `,"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":1},"blocks":["message"],"questions":` + q1 + `}`
		c, errs := mustKind(t, KindDecision).ParseConfig(json.RawMessage(raw), nil)
		if len(errs) != 0 {
			t.Fatalf("%s: errs = %+v", p, errs)
		}
		want := &DecisionConfig{LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: UpstreamPlatform, ID: 3}, Model: llmupstreams.ModelChoice{PresetID: 1}, Blocks: []string{"message"}, Questions: c.(*DecisionConfig).Questions}
		if !reflect.DeepEqual(c, want) {
			t.Errorf("%s: config = %+v", p, c)
		}
	}

	in := json.RawMessage(" {\"blocks\": [\"message\"],\"questions\":[]}")
	out, had, err := StripDecisionProtocol(in)
	if err != nil || had || string(out) != string(in) {
		t.Fatalf("strip without key: %s %v %v", out, had, err)
	}
	with, err := WithDecisionProtocol(json.RawMessage(dec(plat, `{"preset_id":1}`, blk, q1)), "openai-compatible")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(with, &m); err != nil || string(m["protocol"]) != `"openai-compatible"` {
		t.Fatalf("with = %s %v", with, err)
	}
	if _, errs := mustKind(t, KindDecision).ParseConfig(with, nil); len(errs) != 0 {
		t.Fatalf("parse with protocol: %+v", errs)
	}
	stripped, had, err := StripDecisionProtocol(with)
	if err != nil || !had {
		t.Fatalf("strip: %v %v", had, err)
	}
	m = nil
	if err := json.Unmarshal(stripped, &m); err != nil || m["protocol"] != nil || len(m) != 4 {
		t.Fatalf("stripped = %s %v", stripped, err)
	}
}

func TestDecisionParsePartial(t *testing.T) {
	k := mustKind(t, KindDecision)
	c, errs := k.ParseConfig(json.RawMessage(`{"protocol":"jev","blocks":["message"],"questions":`+q1+`}`), nil)
	want := []FieldError{{Path: "llm_upstream", Code: CodeRequired}, {Path: "model", Code: CodeRequired}}
	if !reflect.DeepEqual(errs, want) {
		t.Fatalf("errs = %+v", errs)
	}
	dc, ok := c.(*DecisionConfig)
	if !ok || !reflect.DeepEqual(dc.Blocks, []string{"message"}) || len(dc.Questions) != 1 || dc.Questions[0].Name != "money" {
		t.Fatalf("config = %+v", c)
	}

	c, errs = k.ParseConfig(json.RawMessage(dec(`{"kind":"nope","id":1}`, `{}`, blk, q1)), nil)
	if c == nil || len(errs) != 1 || errs[0].Path != "llm_upstream/kind" {
		t.Fatalf("sub-path error: %+v %+v", c, errs)
	}

	c, errs = k.ParseConfig(json.RawMessage(`{"blocks":["message"],"questions":[]}`), nil)
	if c != nil || len(errs) != 3 {
		t.Fatalf("other errors: %+v %+v", c, errs)
	}
}

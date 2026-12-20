package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

type fakeEnv struct {
	snap      material.Snapshot
	profile   ProfileLookup
	profCalls int
	reqs      []llmupstreams.InvokeRequest
	res       llmupstreams.InvokeResult
	err       error
	stopped   bool
}

func (e *fakeEnv) Snapshot() material.Snapshot { return e.snap }
func (e *fakeEnv) SenderProfile(context.Context) ProfileLookup {
	e.profCalls++
	return e.profile
}
func (e *fakeEnv) Invoke(_ context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	e.reqs = append(e.reqs, req)
	return e.res, e.err
}
func (e *fakeEnv) Output(string) (StepOutput, bool) { return StepOutput{}, false }
func (e *fakeEnv) StopFolder()                      { e.stopped = true }
func (e *fakeEnv) TaskID() string                   { return "task-1" }
func (e *fakeEnv) GroupID() int64                   { return 42 }

func runSnap() material.Snapshot {
	return material.Snapshot{
		V:     material.SchemaVersion,
		Event: material.EventMessage,
		Chat:  material.Chat{ID: -1001, Type: "supergroup"},
		Message: &material.Message{
			ID:   7,
			From: &material.Person{ID: 9, Name: "Alice"},
			Text: "buy now",
		},
	}
}

func decisionCfg(blocks ...string) *DecisionConfig {
	return &DecisionConfig{
		LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: UpstreamGroup, ID: 3},
		Model:       llmupstreams.ModelChoice{ModelID: "m-1"},
		Blocks:      blocks,
		Questions: []Question{
			{Name: "spam", Type: llmclient.TypeYesNo, Instructions: "is it spam", Yes: "sells", No: "chat"},
			{Name: "kind", Type: llmclient.TypeChoice, Instructions: "what", Options: []Option{{Name: "ad", Description: "advert"}, {Name: "chat"}}},
		},
	}
}

func TestSourceAndRecordRun(t *testing.T) {
	env := &fakeEnv{}
	port, out, err := mustKind(t, KindEventSource).Run(context.Background(), env, &EventSourceConfig{})
	if err != nil || port != PortOut || out.Decision != nil {
		t.Fatalf("source = %q %+v %v", port, out, err)
	}
	port, out, err = mustKind(t, KindRecordSink).Run(context.Background(), env, &RecordSinkConfig{})
	if err != nil || port != "" || out.Decision != nil {
		t.Fatalf("record = %q %+v %v", port, out, err)
	}
}

func TestDecisionRunOK(t *testing.T) {
	bio := "bio text"
	in, outTok := int64(10), int64(2)
	ans := map[string]llmclient.Answer{"spam": {Yes: true}}
	env := &fakeEnv{
		snap:    runSnap(),
		profile: ProfileLookup{Data: &material.Profile{Bio: &bio}, Status: "ok"},
		res: llmupstreams.InvokeResult{Answers: ans, Model: "m-1", LLMUpstreamName: "Jev", Response: json.RawMessage(`{"r":1}`), ResponseTruncated: true, InputTokens: &in, OutputTokens: &outTok,
			Duration: time.Second, KeyType: "group", Requests: 1},
	}
	cfg := decisionCfg("message", "sender")
	port, out, err := mustKind(t, KindDecision).Run(context.Background(), env, cfg)
	if err != nil || port != PortOut {
		t.Fatalf("run = %q %v", port, err)
	}
	if env.profCalls != 1 || len(env.reqs) != 1 {
		t.Fatalf("profile calls %d, invokes %d", env.profCalls, len(env.reqs))
	}
	req := env.reqs[0]
	if req.TaskRef != "task-1" || req.GroupID != 42 || req.LLMUpstream != cfg.LLMUpstream || req.Model.ModelID != "m-1" {
		t.Fatalf("req = %+v", req)
	}
	wantQ := []llmclient.Question{
		{ID: "spam", Type: llmclient.TypeYesNo, Instructions: "is it spam", Yes: "sells", No: "chat"},
		{ID: "kind", Type: llmclient.TypeChoice, Instructions: "what", Options: []llmclient.Option{{Name: "ad", Description: "advert"}, {Name: "chat"}}},
	}
	if !reflect.DeepEqual(req.Questions, wantQ) {
		t.Fatalf("questions = %+v", req.Questions)
	}
	want, err := material.Render(env.snap, cfg.Blocks, material.Extra{SenderProfile: env.profile.Data})
	if err != nil {
		t.Fatal(err)
	}
	d := out.Decision
	if string(req.Content) != string(want) || string(d.Material) != string(want) || !strings.Contains(string(want), "bio text") {
		t.Fatalf("material = %s", d.Material)
	}
	if !reflect.DeepEqual(d.Answers, ans) || d.Model != "m-1" || d.KeyType != "group" || d.Requests != 1 ||
		*d.InputTokens != 10 || *d.OutputTokens != 2 || d.Duration != time.Second || len(d.Missing) != 0 || d.LLMUpstream != cfg.LLMUpstream || d.LLMUpstreamName != "Jev" || string(d.Response) != `{"r":1}` || !d.ResponseTruncated {
		t.Fatalf("out = %+v", d)
	}
}

func TestDecisionRunProfile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		blocks  []string
		status  string
		calls   int
		missing []Missing
	}{
		{"no sender block", []string{"message"}, "failed", 0, nil},
		{"skipped", []string{"sender"}, ProfileSkipped, 1, nil},
		{"failed", []string{"sender"}, "failed", 1, []Missing{{"sender", "failed"}}},
		{"not found", []string{"sender"}, "not_found", 1, []Missing{{"sender", "failed"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: runSnap(), profile: ProfileLookup{Status: tc.status}}
			_, out, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg(tc.blocks...))
			if err != nil {
				t.Fatal(err)
			}
			if env.profCalls != tc.calls || !reflect.DeepEqual(out.Decision.Missing, tc.missing) {
				t.Fatalf("calls %d missing %+v", env.profCalls, out.Decision.Missing)
			}
		})
	}
}

func TestDecisionRunInvokeError(t *testing.T) {
	boom := errors.New("boom")
	env := &fakeEnv{snap: runSnap(), err: boom,
		res: llmupstreams.InvokeResult{Model: "m-1", KeyType: "platform", Requests: 2, Duration: time.Millisecond,
			Answers: map[string]llmclient.Answer{"x": {}}}}
	port, out, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("message"))
	if !errors.Is(err, boom) || port != "" {
		t.Fatalf("run = %q %v", port, err)
	}
	d := out.Decision
	if d == nil || len(d.Material) == 0 || d.KeyType != "platform" || d.Requests != 2 || d.Duration != time.Millisecond || d.Answers != nil {
		t.Fatalf("out = %+v", d)
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(d.Material, &v) != nil || v["message"] == nil {
		t.Fatalf("material = %s", d.Material)
	}
}

func TestDecisionRunBadConfig(t *testing.T) {
	if _, _, err := mustKind(t, KindDecision).Run(context.Background(), &fakeEnv{}, &RecordSinkConfig{}); err == nil {
		t.Fatal("want error")
	}
}

func TestStopRun(t *testing.T) {
	env := &fakeEnv{}
	port, out, err := mustKind(t, KindStop).Run(context.Background(), env, &StopConfig{})
	if err != nil || port != PortOut || out.Decision != nil || !env.stopped {
		t.Fatalf("stop = %q %+v %v stopped=%v", port, out, err, env.stopped)
	}
}

package llmclient

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

func openrouterTargets(s *fakellm.Server) []Target {
	return []Target{
		{Protocol: ProtocolOpenRouterLLM, BaseURL: s.OpenRouterURL(), Key: fakellm.Key},
		{Protocol: ProtocolOpenRouterDecisions, BaseURL: s.OpenRouterURL(), Key: fakellm.Key},
	}
}

func TestOpenRouterURLs(t *testing.T) {
	cases := []struct{ protocol, models, decide string }{
		{ProtocolOpenRouterLLM, "https://openrouter.ai/api/v1/models", "https://openrouter.ai/api/v1/chat/completions"},
		{ProtocolOpenRouterDecisions, "https://openrouter.ai/api/v1/models?output_modalities=decisions", "https://openrouter.ai/api/v1/decisions"},
	}
	for _, c := range cases {
		rt := &captureRT{}
		cl := New(Options{Transport: rt, Timeout: time.Second})
		tg := Target{Protocol: c.protocol, BaseURL: "https://openrouter.ai/api/v1", Key: "k"}
		cl.ListModels(context.Background(), tg)
		cl.Decide(context.Background(), tg, DecisionRequest{ModelID: "m", Content: json.RawMessage(`{"text":"x"}`), Questions: testQuestions, ToolMode: true})
		if len(rt.urls) != 2 || rt.urls[0] != c.models || rt.urls[1] != c.decide {
			t.Errorf("%s: %v", c.protocol, rt.urls)
		}
	}
}

func TestOpenRouterProtocolClasses(t *testing.T) {
	if !IsDecisionProtocol(ProtocolJev) || !IsDecisionProtocol(ProtocolOpenRouterDecisions) || IsDecisionProtocol(ProtocolOpenRouterLLM) || IsDecisionProtocol(ProtocolOpenAI) {
		t.Fatal("decision protocol predicate")
	}
	if strings.Join(ProtectedFields(ProtocolOpenRouterLLM), ",") != strings.Join(ProtectedFields(ProtocolOpenAI), ",") || ProtectedFields(ProtocolOpenRouterDecisions) != nil {
		t.Fatal("protected fields")
	}
}

func TestOpenRouterListModels(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	want := map[string]string{ProtocolOpenRouterLLM: "openai/gpt-test", ProtocolOpenRouterDecisions: "typesafe/jev-latest"}
	for _, tg := range openrouterTargets(s) {
		ml, err := c.ListModels(context.Background(), tg)
		if err != nil || strings.Join(ml.Models, ",") != want[tg.Protocol] {
			t.Errorf("%s: %v %+v", tg.Protocol, err, ml)
		}
	}
}

func TestOpenRouterDecide(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	for _, tg := range openrouterTargets(s) {
		res, err := c.Decide(context.Background(), tg, decision("m"))
		if err != nil {
			t.Fatalf("%s: %v", tg.Protocol, err)
		}
		spam, kind := res.Answers["spam"], res.Answers["kind"]
		if !spam.Yes || kind.Choice != "ad" {
			t.Errorf("%s answers %+v", tg.Protocol, res.Answers)
		}
		hasProb := spam.Probability != nil && kind.Confidence != nil && kind.Probabilities != nil
		if hasProb != (tg.Protocol == ProtocolOpenRouterDecisions) {
			t.Errorf("%s probabilities %+v", tg.Protocol, res.Answers)
		}
	}
	s.SetAnswers(map[string]string{"q1": "uncertain"})
	res, err := c.Decide(context.Background(), openrouterTargets(s)[0], decision("m"))
	if err != nil || !res.Answers["spam"].Uncertain {
		t.Fatalf("llm uncertain: %v %+v", err, res.Answers)
	}
}

func TestOpenRouterDecisionsStrict(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	tg := openrouterTargets(s)[1]
	s.Script(fakellm.Step{Body: `{"model":"m","answers":{"q1":{"type":"noul","noul":0.9},"q2":{"type":"choice","choice":"ad","probabilities":{"ad":0.8,"scam":0.1,"other":0.1}}}}`})
	_, err := c.Decide(context.Background(), tg, decision("m"))
	if e := asError(t, err); e.Kind != KindUnparseable {
		t.Fatalf("missing confidence: %+v", e)
	}
	s.Script(fakellm.Step{Status: 400, Body: `{"error":{"message":"question type not supported"}}`})
	res, err := c.Decide(context.Background(), tg, decision("m"))
	if e := asError(t, err); e.Kind != KindBadRequest || len(res.Records) != 1 {
		t.Fatalf("400: %+v %+v", e, res.Records)
	}
}

func TestOpenRouterDecisionsImages(t *testing.T) {
	s := fakellm.New(t)
	req := decision("m")
	req.Images = []Image{{Ref: "img1", PNG: []byte("png")}}
	if _, err := newClient(time.Second).Decide(context.Background(), openrouterTargets(s)[1], req); err != nil {
		t.Fatal(err)
	}
	r := s.Requests()[0]
	if r.Header.Get("Typesafe-Danger-Zone-Images") != "" {
		t.Fatal("jev images header sent to openrouter")
	}
	if imgs := fakellm.Images(r.Body, ProtocolOpenRouterDecisions); len(imgs) != 1 || imgs[0].Ref != "img1" {
		t.Fatalf("assets %+v", imgs)
	}
}

func TestIdentityHeaders(t *testing.T) {
	custom := &Identity{Referer: "https://example.com/bot", Title: "MyBot"}
	cases := []struct {
		name string
		id   *Identity
	}{{"default", testIdentity}, {"custom", custom}, {"off", nil}}
	for _, cs := range cases {
		s := fakellm.New(t)
		c := newClient(5 * time.Second)
		for _, tg := range append(targets(s), openrouterTargets(s)...) {
			tg.Identity = cs.id
			if _, err := c.ListModels(context.Background(), tg); err != nil {
				t.Fatalf("%s %s: %v", cs.name, tg.Protocol, err)
			}
			if _, err := c.Decide(context.Background(), tg, decision("m")); err != nil {
				t.Fatalf("%s %s: %v", cs.name, tg.Protocol, err)
			}
		}
		for _, r := range s.Requests() {
			openrouter := strings.HasPrefix(r.Path, "/openrouter")
			_, hasUA := r.Header["User-Agent"]
			_, hasRef := r.Header["Http-Referer"]
			_, hasTitle := r.Header["X-Openrouter-Title"]
			if cs.id == nil {
				if hasUA || hasRef || hasTitle {
					t.Errorf("off %s headers %v", r.Path, r.Header)
				}
				continue
			}
			if r.Header.Get("User-Agent") != "madoumaki/test" {
				t.Errorf("%s %s UA %q", cs.name, r.Path, r.Header.Get("User-Agent"))
			}
			if !openrouter {
				if hasRef || hasTitle {
					t.Errorf("%s %s has openrouter headers", cs.name, r.Path)
				}
				continue
			}
			if r.Header.Get("Http-Referer") != cs.id.Referer || r.Header.Get("X-Openrouter-Title") != cs.id.Title {
				t.Errorf("%s %s identity %v", cs.name, r.Path, r.Header)
			}
		}
	}
}

func TestVerifyKey(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	tg := openrouterTargets(s)[1]
	if ml, err := c.VerifyKey(context.Background(), tg); err != nil || ml.Status != 200 || s.Requests()[0].Path != "/openrouter/api/v1/key" {
		t.Fatalf("ok: %+v %v", ml, err)
	}
	tg.Key = "wrong"
	_, err := c.VerifyKey(context.Background(), tg)
	if e := asError(t, err); e.Kind != KindInvalidKey {
		t.Fatalf("wrong key: %+v", e)
	}
	if _, err := c.VerifyKey(context.Background(), targets(s)[0]); !errors.Is(err, ErrUnknownProtocol) {
		t.Fatalf("jev: %v", err)
	}
}

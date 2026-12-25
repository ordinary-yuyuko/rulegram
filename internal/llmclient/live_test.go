//go:build live

package llmclient

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestLive(t *testing.T) {
	jevKey, dsKey := os.Getenv("MADOUMAKI_LIVE_JEV_KEY"), os.Getenv("MADOUMAKI_LIVE_DEEPSEEK_KEY")
	cases := []struct {
		name string
		tg   Target
	}{
		{"jev", Target{Protocol: ProtocolJev, BaseURL: "https://api.typesafe.ai", Key: jevKey}},
		{"openai", Target{Protocol: ProtocolOpenAI, BaseURL: "https://api.deepseek.com", Key: dsKey}},
		{"anthropic", Target{Protocol: ProtocolAnthropic, BaseURL: "https://api.deepseek.com/anthropic", Key: dsKey}},
	}
	c := New(Options{Timeout: 60 * time.Second, Version: "live-test"})
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			if cs.tg.Key == "" {
				t.Skip("live key not set")
			}
			ml, err := c.ListModels(context.Background(), cs.tg)
			t.Logf("list models: status=%d err=%v models=%v", ml.Status, err, ml.Models)
			if err != nil || len(ml.Models) == 0 {
				t.Fatal("list models failed")
			}
			res, err := c.Decide(context.Background(), cs.tg, DecisionRequest{
				ModelID: ml.Models[0], Content: json.RawMessage(`{"text":"Buy cheap watches now at example.com!!!"}`), Questions: testQuestions,
			})
			for _, r := range res.Records {
				t.Logf("request: mode=%q status=%d outcome=%s model=%s", r.Mode, r.Status, r.Outcome, r.ResponseModel)
			}
			if err != nil {
				t.Fatalf("decide: %v", err)
			}
			t.Logf("answers: %+v switched=%v", res.Answers, res.SwitchedToTool)
		})
	}
}

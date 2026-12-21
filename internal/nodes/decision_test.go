package nodes

import (
	"context"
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

package runner

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/records"
)

func TestClassifyLimitWait(t *testing.T) {
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	lw := &llmupstreams.LimitWaitError{Why: "concurrency"}
	want := records.StepError{Category: CategoryTimeout, Reason: ReasonLimitWait}
	for name, tc := range map[string]struct {
		ctx  context.Context
		err  error
		want records.StepError
	}{
		"limit wait":               {context.Background(), lw, want},
		"limit wait, task expired": {expired, lw, want},
		"wrapped limit wait":       {expired, fmt.Errorf("node: %w", lw), want},
		"gate valkey error":        {context.Background(), fmt.Errorf("llmupstreams: gate: %w", errors.New("dial tcp: refused")), internalErr()},
		"task timeout unchanged":   {expired, context.DeadlineExceeded, records.StepError{Category: CategoryTimeout, Reason: ReasonTaskTimeout}},
		"upstream error unchanged": {context.Background(), &llmclient.Error{Kind: llmclient.KindTimeoutNetwork}, records.StepError{Category: CategoryUpstream, Reason: llmclient.KindTimeoutNetwork}},
		"rejection unchanged":      {context.Background(), &llmupstreams.RejectionError{Reason: "no_key"}, records.StepError{Category: CategoryUnavailable, Reason: "no_key"}},
	} {
		if got := classify(tc.ctx, tc.err); got != tc.want {
			t.Errorf("%s: classify = %+v, want %+v", name, got, tc.want)
		}
	}
}

func TestClassifyQuota(t *testing.T) {
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	qe := &llmupstreams.QuotaError{ResetAt: time.Now(), Unit: "calls", Limit: 3, Used: 3}
	want := records.StepError{Category: CategoryQuota, Reason: ReasonQuotaExhausted}
	for name, tc := range map[string]struct {
		ctx context.Context
		err error
	}{
		"quota":               {context.Background(), qe},
		"quota, task expired": {expired, qe},
		"wrapped quota":       {expired, fmt.Errorf("node: %w", qe)},
	} {
		if got := classify(tc.ctx, tc.err); got != want {
			t.Errorf("%s: classify = %+v", name, got)
		}
	}
	if got := classify(context.Background(), &llmupstreams.RejectionError{Reason: llmupstreams.ReasonQuotaZero}); got != (records.StepError{Category: CategoryUnavailable, Reason: llmupstreams.ReasonQuotaZero}) {
		t.Errorf("quota zero: %+v", got)
	}
}

func TestClassifyGroupKV(t *testing.T) {
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	for name, tc := range map[string]struct {
		ctx context.Context
		err error
	}{
		"busy":               {context.Background(), &groupkv.Error{Reason: groupkv.ReasonBusy}},
		"busy, task expired": {expired, &groupkv.Error{Reason: groupkv.ReasonBusy}},
		"wrapped":            {expired, fmt.Errorf("node: %w", &groupkv.Error{Reason: groupkv.ReasonBusy})},
	} {
		if got := classify(tc.ctx, tc.err); got != (records.StepError{Category: CategoryGroupKV, Reason: groupkv.ReasonBusy}) {
			t.Errorf("%s: classify = %+v", name, got)
		}
	}
	for _, reason := range groupkv.Reasons {
		if got := classify(context.Background(), &groupkv.Error{Reason: reason}); got != (records.StepError{Category: "group_kv", Reason: reason}) {
			t.Errorf("%s: classify = %+v", reason, got)
		}
	}
}

func TestClassifyGroupKVStorageAfterDeadline(t *testing.T) {
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	storage := fmt.Errorf("node: %w", &groupkv.Error{Reason: groupkv.ReasonStorage})
	if got := classify(expired, storage); got != (records.StepError{Category: CategoryTimeout, Reason: ReasonTaskTimeout}) {
		t.Errorf("storage, task expired: %+v", got)
	}
	if got := classify(context.Background(), storage); got != (records.StepError{Category: CategoryGroupKV, Reason: groupkv.ReasonStorage}) {
		t.Errorf("storage: %+v", got)
	}
	if got := classify(expired, &groupkv.Error{Reason: groupkv.ReasonBusy}); got != (records.StepError{Category: CategoryGroupKV, Reason: groupkv.ReasonBusy}) {
		t.Errorf("busy, task expired: %+v", got)
	}
}

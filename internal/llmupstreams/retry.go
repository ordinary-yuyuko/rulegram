package llmupstreams

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
)

const (
	StopRetriesExhausted    = "retries_exhausted"
	StopWaitExceedsDeadline = "wait_exceeds_deadline"
)

const OutcomeLimitWait = "limit_wait"

type LimitWaitError struct {
	Why  string
	Wait time.Duration
}

func (e *LimitWaitError) Error() string {
	return "llmupstreams: rate limit wait exceeds deadline (" + e.Why + ")"
}

type QuotaError struct {
	ResetAt time.Time
	Unit    string
	Meter   string
	Limit   int64
	Used    int64
}

func (e *QuotaError) Error() string {
	return fmt.Sprintf("llmupstreams: quota exhausted (%d/%d %s)", e.Used, e.Limit, e.Meter)
}

type Attempt struct {
	StartedAt  time.Time
	Duration   time.Duration
	Waited     time.Duration
	Outcome    string
	Requests   int
	RetryAfter time.Duration
	Stop       string
}

func shouldRetry(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var ue *llmclient.Error
	if !errors.As(err, &ue) {
		return false
	}
	switch ue.Kind {
	case llmclient.KindRateLimited, llmclient.KindUpstreamError, llmclient.KindTimeoutNetwork:
		return true
	}
	return false
}

func attemptOutcome(err error, recs []llmclient.RequestRecord) string {
	if err == nil {
		return llmclient.OutcomeOK
	}
	if ue, ok := errors.AsType[*llmclient.Error](err); ok {
		return ue.Kind
	}
	if _, ok := errors.AsType[*LimitWaitError](err); ok {
		return OutcomeLimitWait
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return llmclient.OutcomeCanceled
	}
	if n := len(recs); n > 0 && recs[n-1].Outcome != "" {
		return recs[n-1].Outcome
	}
	return llmclient.OutcomeCanceled
}

package ops

import (
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

type LLMUpstreamRetry struct {
	TimeoutMS      *int64 `json:"timeout_ms" required:"true" nullable:"true" doc:"null uses llm.timeout"`
	MaxRetries     *int   `json:"max_retries" required:"true" nullable:"true" doc:"null uses llm.max_retries"`
	RetryBackoffMS *int64 `json:"retry_backoff_ms" required:"true" nullable:"true" doc:"null uses llm.retry_backoff"`
}

type LLMUpstreamEffective struct {
	TimeoutMS      int64 `json:"timeout_ms"`
	MaxRetries     int   `json:"max_retries"`
	RetryBackoffMS int64 `json:"retry_backoff_ms"`
}

func retryIn(r *LLMUpstreamRetry) *llmupstreams.RetrySettings {
	if r == nil {
		return nil
	}
	return &llmupstreams.RetrySettings{TimeoutMS: r.TimeoutMS, MaxRetries: r.MaxRetries, RetryBackoffMS: r.RetryBackoffMS}
}

func retryOut(r llmupstreams.RetrySettings) LLMUpstreamRetry {
	return LLMUpstreamRetry{TimeoutMS: r.TimeoutMS, MaxRetries: r.MaxRetries, RetryBackoffMS: r.RetryBackoffMS}
}

func effectiveOut(e llmupstreams.Effective) LLMUpstreamEffective {
	return LLMUpstreamEffective{TimeoutMS: e.Timeout.Milliseconds(), MaxRetries: e.MaxRetries, RetryBackoffMS: e.Backoff.Milliseconds()}
}

func warningsOut(w []string) []string {
	if w == nil {
		return []string{}
	}
	return w
}

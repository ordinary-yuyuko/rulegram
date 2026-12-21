package ops

import (
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

type LLMUpstreamLimits struct {
	MaxConcurrency *int `json:"max_concurrency" required:"true" nullable:"true" doc:"null = unlimited"`
	PerMinute      *int `json:"per_minute" required:"true" nullable:"true" doc:"null = unlimited"`
}

func limitsIn(l *LLMUpstreamLimits) *llmupstreams.LimitSettings {
	if l == nil {
		return nil
	}
	return &llmupstreams.LimitSettings{MaxConcurrency: l.MaxConcurrency, PerMinute: l.PerMinute}
}

func limitsOut(l llmupstreams.LimitSettings) LLMUpstreamLimits {
	return LLMUpstreamLimits{MaxConcurrency: l.MaxConcurrency, PerMinute: l.PerMinute}
}

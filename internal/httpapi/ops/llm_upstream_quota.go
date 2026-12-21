package ops

import (
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

type LLMUpstreamQuota struct {
	Unit         *string `json:"unit" required:"true" nullable:"true" enum:"calls,tokens"`
	Period       *string `json:"period" required:"true" nullable:"true" enum:"week,month"`
	Limit        *int64  `json:"limit" required:"true" nullable:"true" doc:"Calls unit only; null for the tokens unit"`
	InputTokens  *int64  `json:"input_tokens" required:"true" nullable:"true" doc:"Tokens unit only: limit on input tokens (not served from cache; Anthropic cache writes included); -1 = unlimited"`
	OutputTokens *int64  `json:"output_tokens" required:"true" nullable:"true" doc:"Tokens unit only: limit on output tokens; -1 = unlimited"`
	CacheTokens  *int64  `json:"cache_tokens" required:"true" nullable:"true" doc:"Tokens unit only: limit on cache-read tokens; -1 = unlimited"`
}

// huma leaves null out of an enum even when the field is nullable, and the TS generator then drops null from the
// union type; null stays valid at runtime because huma checks nullable before the enum.
func (LLMUpstreamQuota) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	for _, k := range []string{"unit", "period"} {
		if p := s.Properties[k]; p != nil && !slices.Contains(p.Enum, nil) {
			p.Enum = append(p.Enum, nil)
		}
	}
	return s
}

type LLMUpstreamGroupQuota struct {
	GroupID    int64            `json:"group_id"`
	GroupTitle string           `json:"group_title"`
	Quota      LLMUpstreamQuota `json:"quota" doc:"unit tokens: limited by input_tokens, output_tokens and cache_tokens (each -1 or at least 1); otherwise limit null = unlimited; 0 = the LLM upstream is unusable in this group (quota_zero); otherwise a number of calls with its own period"`
	UpdatedBy  RootRef          `json:"updated_by"`
	UpdatedAt  time.Time        `json:"updated_at"`
}

type ListGroupQuotasOutput struct {
	Body struct {
		Items []LLMUpstreamGroupQuota `json:"items"`
	}
}

type GroupQuotaPathInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
	GroupID       int64 `path:"group_id"`
}

type SetGroupQuotaInput struct {
	LLMUpstreamID int64 `path:"llm_upstream_id"`
	GroupID       int64 `path:"group_id"`
	Body          LLMUpstreamQuota
}

type GroupQuotaOutput struct {
	Body LLMUpstreamGroupQuota
}

func quotaIn(q *LLMUpstreamQuota) *llmupstreams.QuotaSettings {
	if q == nil {
		return nil
	}
	return &llmupstreams.QuotaSettings{Unit: q.Unit, Period: q.Period, Limit: q.Limit, InputTokens: q.InputTokens, OutputTokens: q.OutputTokens, CacheTokens: q.CacheTokens}
}

func quotaOut(q llmupstreams.QuotaSettings) LLMUpstreamQuota {
	return LLMUpstreamQuota{Unit: q.Unit, Period: q.Period, Limit: q.Limit, InputTokens: q.InputTokens, OutputTokens: q.OutputTokens, CacheTokens: q.CacheTokens}
}

func groupQuotaOut(v llmupstreams.GroupQuotaView) LLMUpstreamGroupQuota {
	return LLMUpstreamGroupQuota{GroupID: v.GroupID, GroupTitle: v.GroupTitle, Quota: quotaOut(v.Quota), UpdatedBy: rootRef(v.UpdatedBy), UpdatedAt: v.UpdatedAt}
}

type GroupLLMUpstreamQuota struct {
	LLMUpstreamID   int64                  `json:"llm_upstream_id"`
	LLMUpstreamName string                 `json:"llm_upstream_name"`
	DefaultQuota    LLMUpstreamQuota       `json:"default_quota" doc:"default quota per group of this platform LLM upstream"`
	Exception       *LLMUpstreamGroupQuota `json:"exception" required:"false" doc:"this group's exception; null when the group follows the default quota"`
}

type GroupLLMUpstreamQuotasOutput struct {
	Body struct {
		Items []GroupLLMUpstreamQuota `json:"items"`
	}
}

func groupLLMUpstreamQuotaOut(o llmupstreams.GroupQuotaOverview) GroupLLMUpstreamQuota {
	out := GroupLLMUpstreamQuota{LLMUpstreamID: o.LLMUpstreamID, LLMUpstreamName: o.LLMUpstreamName, DefaultQuota: quotaOut(o.Default)}
	if o.Exception != nil {
		ex := groupQuotaOut(*o.Exception)
		out.Exception = &ex
	}
	return out
}

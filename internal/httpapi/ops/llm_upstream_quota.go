package ops

import (
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

type LLMUpstreamQuota struct {
	Unit   *string `json:"unit" required:"true" nullable:"true" enum:"calls,tokens"`
	Period *string `json:"period" required:"true" nullable:"true" enum:"week,month"`
	Limit  *int64  `json:"limit" required:"true" nullable:"true"`
}

type LLMUpstreamGroupQuota struct {
	GroupID    int64            `json:"group_id"`
	GroupTitle string           `json:"group_title"`
	Quota      LLMUpstreamQuota `json:"quota" doc:"limit null = unlimited; 0 = the LLM upstream is unusable in this group (quota_zero); otherwise a number with its own unit and period"`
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
	return &llmupstreams.QuotaSettings{Unit: q.Unit, Period: q.Period, Limit: q.Limit}
}

func quotaOut(q llmupstreams.QuotaSettings) LLMUpstreamQuota {
	return LLMUpstreamQuota{Unit: q.Unit, Period: q.Period, Limit: q.Limit}
}

func groupQuotaOut(v llmupstreams.GroupQuotaView) LLMUpstreamGroupQuota {
	return LLMUpstreamGroupQuota{GroupID: v.GroupID, GroupTitle: v.GroupTitle, Quota: quotaOut(v.Quota), UpdatedBy: rootRef(v.UpdatedBy), UpdatedAt: v.UpdatedAt}
}

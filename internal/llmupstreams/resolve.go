package llmupstreams

import "github.com/ordinary-yuyuko/rulegram/internal/store"

const (
	ReasonLLMUpstreamDisabled = "llm_upstream_disabled"
	ReasonNoKey               = "no_key"
	ReasonNoModels            = "no_models"
	ReasonTemplateDisabled    = "template_disabled"
	ReasonQuotaZero           = "quota_zero"
)

func ResolvePlatform(c store.LLMUpstream, presetCount int, ex *store.LLMUpstreamGroupQuota) (usable bool, reason string) {
	switch {
	case !c.Enabled:
		return false, ReasonLLMUpstreamDisabled
	case len(c.KeyCiphertext) == 0:
		return false, ReasonNoKey
	case presetCount <= 0:
		return false, ReasonNoModels
	case ex != nil && ex.QuotaLimit != nil && *ex.QuotaLimit == 0:
		return false, ReasonQuotaZero
	}
	return true, ""
}

func ResolveGroup(gc store.GroupLLMUpstream, tmpl store.LLMUpstreamTemplate, groupID int64) (found, usable bool, reason string) {
	if gc.GroupID != groupID {
		return false, false, ""
	}
	if !tmpl.Enabled {
		return true, false, ReasonTemplateDisabled
	}
	return true, true, ""
}

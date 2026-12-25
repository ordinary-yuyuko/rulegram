package llmupstreams

import "github.com/madousho-ai/madoumaki/internal/store"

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

// customAllowed is Root's 允许群自填 base URL switch; turning it off stops the group LLM upstreams that have no template.
func ResolveGroup(gc store.GroupLLMUpstream, groupID int64, customAllowed bool) (found, usable bool, reason string) {
	if gc.GroupID != groupID {
		return false, false, ""
	}
	if gc.Template == nil {
		if !customAllowed {
			return true, false, ReasonCustomBaseURLDisabled
		}
		return true, true, ""
	}
	if !gc.Template.Enabled {
		return true, false, ReasonTemplateDisabled
	}
	return true, true, ""
}

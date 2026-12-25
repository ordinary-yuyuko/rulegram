package llmupstreams

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonContentEmpty        = "content_empty"
	ReasonQuestionsInvalid    = "questions_invalid"
	ReasonLLMUpstreamNotFound = "llm_upstream_not_found"
	ReasonPresetRequired      = "preset_required"
	ReasonPresetNotFound      = "preset_not_found"
	ReasonModelIDRequired     = "model_id_required"
	ReasonParamsInvalid       = "params_invalid"
	ReasonParamsProtected     = "params_protected"
	ReasonParamsNotInPreset   = "params_not_in_preset"
	ReasonImagesNotAllowed    = "images_not_allowed"
)

type LLMUpstreamRef struct {
	Kind string
	ID   int64
}

type ModelChoice struct {
	PresetID    int64
	ModelID     string
	ExtraParams json.RawMessage
}

type RejectionError struct {
	Reason string
	Params []string
}

func (r *RejectionError) Error() string {
	return "llmupstreams: rejected: " + r.Reason
}

func reject(reason string, params ...string) *RejectionError {
	return &RejectionError{Reason: reason, Params: params}
}

func Accept(kind, protocol string, m ModelChoice, preset *store.LLMUpstreamPreset, llmUpstreamID int64) (string, json.RawMessage, *RejectionError) {
	var modelID string
	switch kind {
	case store.LLMUpstreamKindPlatform:
		if m.PresetID == 0 || m.ModelID != "" {
			return "", nil, reject(ReasonPresetRequired)
		}
		if preset == nil || preset.ID != m.PresetID || preset.LLMUpstreamID != llmUpstreamID {
			return "", nil, reject(ReasonPresetNotFound)
		}
	case store.LLMUpstreamKindGroup:
		if m.PresetID != 0 {
			return "", nil, reject(ReasonModelIDRequired)
		}
		id, code := validModelID(m.ModelID)
		if code != "" {
			return "", nil, reject(ReasonModelIDRequired)
		}
		modelID = id
	default:
		return "", nil, reject(ReasonLLMUpstreamNotFound)
	}

	norm, code := llmclient.NormalizeParams(string(m.ExtraParams))
	if code != "" || (llmclient.IsDecisionProtocol(protocol) && norm != "{}") {
		return "", nil, reject(ReasonParamsInvalid)
	}
	params := json.RawMessage(norm)
	if hit := llmclient.ProtectedIn(protocol, params); len(hit) > 0 {
		return "", nil, reject(ReasonParamsProtected, hit...)
	}

	if kind == store.LLMUpstreamKindGroup {
		return modelID, params, nil
	}

	var node, have map[string]json.RawMessage
	if err := json.Unmarshal(params, &node); err != nil {
		return "", nil, reject(ReasonParamsInvalid)
	}
	presetParams := preset.ExtraParams
	if presetParams == "" {
		presetParams = "{}"
	}
	_ = json.Unmarshal([]byte(presetParams), &have)
	var bad []string
	for k, v := range node {
		pv, ok := have[k]
		if !ok || !sameValue(v, pv) {
			bad = append(bad, k)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return "", nil, reject(ReasonParamsNotInPreset, bad...)
	}
	return preset.ModelID, json.RawMessage(presetParams), nil
}

func sameValue(a, b json.RawMessage) bool {
	va, ok1 := decodeValue(a)
	vb, ok2 := decodeValue(b)
	return ok1 && ok2 && equalValue(va, vb)
}

func decodeValue(raw json.RawMessage) (any, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

func equalValue(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !equalValue(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equalValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case json.Number:
		y, ok := b.(json.Number)
		return ok && sameNumber(string(x), string(y))
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

func sameNumber(a, b string) bool {
	if a == b {
		return true
	}
	ia, errA := strconv.ParseInt(a, 10, 64)
	ib, errB := strconv.ParseInt(b, 10, 64)
	if errA == nil && errB == nil {
		return ia == ib
	}
	fa, errA := strconv.ParseFloat(a, 64)
	fb, errB := strconv.ParseFloat(b, 64)
	if errA != nil || errB != nil {
		return false
	}
	return fa == fb
}

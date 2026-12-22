package llmclient

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	ProtocolJev       = "jev"
	ProtocolOpenAI    = "openai-compatible"
	ProtocolAnthropic = "anthropic-compatible"

	ProtocolOpenRouterLLM       = "openrouter-llm"
	ProtocolOpenRouterDecisions = "openrouter-decisions"
)

func IsDecisionProtocol(p string) bool {
	return p == ProtocolJev || p == ProtocolOpenRouterDecisions
}

func isOpenRouter(p string) bool {
	return p == ProtocolOpenRouterLLM || p == ProtocolOpenRouterDecisions
}

func wireOf(p string) string {
	switch p {
	case ProtocolOpenRouterLLM:
		return ProtocolOpenAI
	case ProtocolOpenRouterDecisions:
		return ProtocolJev
	}
	return p
}

const (
	ParamsNotObject = "not_object"
	ParamsTooLarge  = "too_large"
	MaxParamsBytes  = 16 << 10
)

const (
	anthropicDefaultMaxTokens = "1024"
	outputConfigKey           = "output_config"
	outputFormatKey           = "format"
)

func ProtectedFields(protocol string) []string {
	switch wireOf(protocol) {
	case ProtocolOpenAI:
		return []string{"model", "messages", "response_format", "tools", "tool_choice", "parallel_tool_calls", "functions", "function_call", "stream", "stream_options"}
	case ProtocolAnthropic:
		return []string{"model", "messages", "system", "tools", "tool_choice", "stream", "output_format", "output_config.format"}
	default:
		return nil
	}
}

func NormalizeParams(raw string) (string, string) {
	if strings.TrimSpace(raw) == "" {
		return "{}", ""
	}
	if !utf8.ValidString(raw) {
		return "", ParamsNotObject
	}
	if !strings.HasPrefix(strings.TrimLeft(raw, " \t\r\n"), "{") || !json.Valid([]byte(raw)) {
		return "", ParamsNotObject
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(raw)); err != nil {
		return "", ParamsNotObject
	}
	if buf.Len() > MaxParamsBytes {
		return "", ParamsTooLarge
	}
	return buf.String(), ""
}

func decodeObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	t := bytes.TrimLeft(raw, " \t\r\n")
	if len(t) == 0 || t[0] != '{' {
		return nil, false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, false
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	return m, true
}

func ProtectedIn(protocol string, params json.RawMessage) []string {
	m, ok := decodeObject(params)
	if !ok {
		return nil
	}
	var hit []string
	for _, f := range ProtectedFields(protocol) {
		if f == "output_config.format" {
			if oc, ok := decodeObject(m[outputConfigKey]); ok {
				if _, has := oc[outputFormatKey]; has {
					hit = append(hit, f)
				}
			}
			continue
		}
		if _, has := m[f]; has {
			hit = append(hit, f)
		}
	}
	return hit
}

// Decode only the top level into json.RawMessage and encode with HTML escaping off, so numbers and
// string bytes in 额外请求参数 go out exactly as written; map[string]any or json.Marshal would turn big
// integers into float64 and rewrite <>& as \u003c (research R5).
func buildBody(params json.RawMessage, protocol string, generated map[string]json.RawMessage, structured bool) ([]byte, error) {
	m := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(params)) > 0 {
		if pm, ok := decodeObject(params); ok {
			m = pm
		}
	}
	var outputConfig map[string]json.RawMessage
	if protocol == ProtocolAnthropic {
		if oc, ok := decodeObject(m[outputConfigKey]); ok {
			delete(oc, outputFormatKey)
			outputConfig = oc
		}
		delete(m, outputConfigKey)
	}
	for _, f := range ProtectedFields(protocol) {
		delete(m, f)
	}
	for k, v := range generated {
		if protocol == ProtocolAnthropic && k == outputConfigKey {
			continue
		}
		m[k] = v
	}
	if protocol == ProtocolAnthropic {
		if _, ok := m["max_tokens"]; !ok {
			m["max_tokens"] = json.RawMessage(anthropicDefaultMaxTokens)
		}
		if structured {
			if outputConfig == nil {
				outputConfig = map[string]json.RawMessage{}
			}
			if gen, ok := decodeObject(generated[outputConfigKey]); ok {
				for k, v := range gen {
					outputConfig[k] = v
				}
			}
		}
		if outputConfig != nil {
			b, err := encodeNoHTML(outputConfig)
			if err != nil {
				return nil, err
			}
			m[outputConfigKey] = b
		}
	}
	return encodeNoHTML(m)
}

func encodeNoHTML(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

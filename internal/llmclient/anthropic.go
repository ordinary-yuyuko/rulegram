package llmclient

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

const anthropicDecidePath = "/v1/messages"

func anthropicBody(req DecisionRequest, structured bool) ([]byte, error) {
	text, err := contentText(req.Content)
	if err != nil {
		return nil, err
	}
	schema := answerSchema(req.Questions)
	gen := map[string]json.RawMessage{
		"model":  marshalNoHTML(req.ModelID),
		"system": marshalNoHTML(systemPrompt(req.Questions, structured)),
		"messages": marshalNoHTML([]map[string]any{{"role": "user", "content": userContent(req, text, func(img Image) map[string]any {
			return map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(img.PNG)}}
		})}}),
	}
	if structured {
		gen[outputConfigKey] = marshalNoHTML(map[string]any{
			"format": map[string]any{"type": "json_schema", "schema": schema},
		})
	} else {
		gen["tools"] = marshalNoHTML([]any{map[string]any{
			"name": toolName, "description": toolDescription, "input_schema": schema,
		}})
		gen["tool_choice"] = json.RawMessage(`{"type":"auto"}`)
	}
	return buildBody(req.Params, ProtocolAnthropic, gen, structured)
}

func anthropicParse(body []byte, qs []Question, structured bool) (decoded, string) {
	var d decoded
	if !json.Valid(body) {
		return d, ReasonNotJSON
	}
	var doc struct {
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Content    *[]struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Usage struct {
			In         *int64 `json:"input_tokens"`
			Out        *int64 `json:"output_tokens"`
			CacheWrite *int64 `json:"cache_creation_input_tokens"`
			CacheRead  *int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return d, ReasonWrongShape
	}
	d.model, d.in, d.out, d.cache = doc.Model, doc.Usage.In, doc.Usage.Out, doc.Usage.CacheRead
	// Cache writes are billed as input, so they count as input; only cache reads count as cache.
	if w := doc.Usage.CacheWrite; w != nil {
		in := *w
		if d.in != nil {
			in += *d.in
		}
		d.in = &in
	}
	if doc.Content == nil {
		return d, ReasonWrongShape
	}
	var reason string
	if structured {
		var b strings.Builder
		for _, blk := range *doc.Content {
			if blk.Type == "text" {
				b.WriteString(blk.Text)
			}
		}
		if strings.TrimSpace(b.String()) == "" {
			reason = ReasonNoOutput
		} else {
			d.answers, reason = answersFrom([]byte(b.String()), qs)
		}
	} else {
		reason = ReasonNoToolCall
		for _, blk := range *doc.Content {
			if blk.Type == "tool_use" && blk.Name == toolName {
				d.answers, reason = answersFrom(blk.Input, qs)
				break
			}
		}
	}
	if reason != "" && doc.StopReason == "max_tokens" {
		reason = ReasonTruncated
	}
	return d, reason
}

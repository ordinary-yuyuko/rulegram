package llmclient

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

const (
	openaiDecidePath = "/chat/completions"
	toolName         = "submit_answers"
	toolDescription  = "Submit one answer code for every question."
)

func openaiBody(req DecisionRequest, structured bool) ([]byte, error) {
	text, err := contentText(req.Content)
	if err != nil {
		return nil, err
	}
	schema := answerSchema(req.Questions)
	gen := map[string]json.RawMessage{
		"model": marshalNoHTML(req.ModelID),
		"messages": marshalNoHTML([]map[string]any{
			{"role": "system", "content": systemPrompt(req.Questions, structured)},
			{"role": "user", "content": userContent(req, text, func(img Image) map[string]any {
				return map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(img.PNG)}}
			})},
		}),
	}
	if structured {
		gen["response_format"] = marshalNoHTML(map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "answers", "strict": true, "schema": schema},
		})
	} else {
		gen["tools"] = marshalNoHTML([]any{map[string]any{
			"type":     "function",
			"function": map[string]any{"name": toolName, "description": toolDescription, "parameters": schema},
		}})
		gen["tool_choice"] = json.RawMessage(`"auto"`)
	}
	return buildBody(req.Params, ProtocolOpenAI, gen, structured)
}

func openaiParse(body []byte, qs []Question, structured bool) (decoded, string) {
	var d decoded
	if !json.Valid(body) {
		return d, ReasonNotJSON
	}
	var doc struct {
		Model   string `json:"model"`
		Choices *[]struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   json.RawMessage `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			In      *int64 `json:"prompt_tokens"`
			Out     *int64 `json:"completion_tokens"`
			Details *struct {
				Cached *int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return d, ReasonWrongShape
	}
	d.model, d.in, d.out = doc.Model, doc.Usage.In, doc.Usage.Out
	// prompt_tokens already includes the cached part; input counts only what was not served from the cache.
	if doc.Usage.Details != nil && doc.Usage.Details.Cached != nil {
		c := *doc.Usage.Details.Cached
		d.cache = &c
		if d.in != nil {
			in := max(*d.in-c, 0)
			d.in = &in
		}
	}
	if doc.Choices == nil || len(*doc.Choices) == 0 {
		return d, ReasonWrongShape
	}
	ch := (*doc.Choices)[0]
	var reason string
	if structured {
		var text string
		if json.Unmarshal(ch.Message.Content, &text) != nil || strings.TrimSpace(text) == "" {
			reason = ReasonNoOutput
		} else {
			d.answers, reason = answersFrom([]byte(text), qs)
		}
	} else {
		reason = ReasonNoToolCall
		for _, tc := range ch.Message.ToolCalls {
			if tc.Function.Name != toolName {
				continue
			}
			var args string
			if json.Unmarshal(tc.Function.Arguments, &args) != nil {
				reason = ReasonBadAnswers
			} else {
				d.answers, reason = answersFrom([]byte(args), qs)
			}
			break
		}
	}
	if reason != "" && ch.FinishReason == "length" {
		reason = ReasonTruncated
	}
	return d, reason
}

func answersFrom(raw []byte, qs []Question) (map[string]Answer, string) {
	obj, ok := decodeAnswerObject(raw)
	if !ok {
		return nil, ReasonBadAnswers
	}
	a, ok := parseAnswers(obj, qs)
	if !ok {
		return nil, ReasonBadAnswers
	}
	return a, ""
}

package fakellm

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func call(t *testing.T, method, url, key, body string) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, url, rd)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	data, _ := io.ReadAll(resp.Body)
	json.Unmarshal(data, &out)
	return resp.StatusCode, out
}

func TestUnauthorizedFormats(t *testing.T) {
	s := New(t)
	for _, u := range []string{s.JevURL() + "/v1/models", s.OpenAIURL() + "/models", s.AnthropicURL() + "/v1/models"} {
		status, body := call(t, "GET", u, "wrong-key", "")
		if status != 401 {
			t.Fatalf("%s: %d", u, status)
		}
		raw, _ := json.Marshal(body)
		if !bytes.Contains(raw, []byte("Bearer wrong-key")) {
			t.Fatalf("%s: no echo in %s", u, raw)
		}
	}
	_, body := call(t, "GET", s.AnthropicURL()+"/v1/models", "", "")
	if body["type"] != "error" {
		t.Fatalf("anthropic format: %v", body)
	}
}

func TestModelsAnd404(t *testing.T) {
	s := New(t)
	s.SetModels(ProtocolOpenAI, []string{"a", "b"})
	status, body := call(t, "GET", s.OpenAIURL()+"/models", Key, "")
	if status != 200 || len(body["data"].([]any)) != 2 {
		t.Fatalf("%d %v", status, body)
	}
	_, body = call(t, "GET", s.JevURL()+"/v1/models", Key, "")
	if body["models"].([]any)[0].(map[string]any)["name"] != "jev-latest" {
		t.Fatalf("%v", body)
	}
	s.SetNoModelList(ProtocolAnthropic)
	if status, _ := call(t, "GET", s.AnthropicURL()+"/v1/models", Key, ""); status != 404 {
		t.Fatalf("status %d", status)
	}
}

const schema = `{"type":"object","properties":{"q1":{"type":"string","enum":["yes","no","uncertain"]},"q2":{"type":"string","enum":["o1","o2","uncertain"]}},"required":["q1","q2"],"additionalProperties":false}`

func TestDefaultAnswersAndModes(t *testing.T) {
	s := New(t)
	structured := `{"model":"m","messages":[],"response_format":{"type":"json_schema","json_schema":{"name":"answers","strict":true,"schema":` + schema + `}}}`
	_, body := call(t, "POST", s.OpenAIURL()+"/chat/completions", Key, structured)
	content := body["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["content"].(string)
	if content != `{"q1":"yes","q2":"o1"}` {
		t.Fatalf("content %q", content)
	}
	s.SetAnswers(map[string]string{"q2": "uncertain"})
	_, body = call(t, "POST", s.OpenAIURL()+"/chat/completions", Key, structured)
	content = body["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["content"].(string)
	if content != `{"q1":"yes","q2":"uncertain"}` {
		t.Fatalf("content %q", content)
	}
	s.SetStructured(StructuredReject422)
	if status, _ := call(t, "POST", s.OpenAIURL()+"/chat/completions", Key, structured); status != 422 {
		t.Fatalf("status %d", status)
	}
	tool := `{"model":"m","messages":[],"tools":[{"name":"submit_answers","input_schema":` + schema + `}],"tool_choice":{"type":"auto"}}`
	_, body = call(t, "POST", s.AnthropicURL()+"/v1/messages", Key, tool)
	blk := body["content"].([]any)[0].(map[string]any)
	if blk["type"] != "tool_use" || blk["input"].(map[string]any)["q2"] != "uncertain" {
		t.Fatalf("%v", body)
	}
	s.SetTool(ToolNoCall)
	_, body = call(t, "POST", s.AnthropicURL()+"/v1/messages", Key, tool)
	if body["content"].([]any)[0].(map[string]any)["type"] != "text" {
		t.Fatalf("%v", body)
	}
	if got := s.ToolChoices(); len(got) != 2 || got[0] != `{"type":"auto"}` {
		t.Fatalf("tool choices %v", got)
	}
	if s.Count("/anthropic/v1/messages") != 2 {
		t.Fatal("count")
	}
}

func TestJevDefault(t *testing.T) {
	s := New(t)
	_, body := call(t, "POST", s.JevURL()+"/v1/systemone", Key,
		`{"model":"jev-latest","state":{"text":"x"},"questions":{"q1":{"type":"noul","instructions":"a"},"q2":{"type":"choice","instructions":"b","criteria":{"zeta":null,"alpha":"d"}}}}`)
	ans := body["answers"].(map[string]any)
	if ans["q2"].(map[string]any)["choice"] != "zeta" || ans["q1"].(map[string]any)["noul"] != 0.9 {
		t.Fatalf("%v", ans)
	}
}

func TestScript(t *testing.T) {
	s := New(t)
	s.Script(Step{Status: 503, Body: `{"x":1}`})
	if status, _ := call(t, "GET", s.OpenAIURL()+"/models", Key, ""); status != 503 {
		t.Fatalf("status %d", status)
	}
	if status, _ := call(t, "GET", s.OpenAIURL()+"/models", Key, ""); status != 200 {
		t.Fatalf("status %d", status)
	}
}

func TestImages(t *testing.T) {
	a, b := []byte("png-a"), []byte("png-b")
	ea, eb := base64.StdEncoding.EncodeToString(a), base64.StdEncoding.EncodeToString(b)
	bodies := map[string]string{
		ProtocolJev: `{"assets":{"img_b":{"type":"image","format":"png","data_base64":"` + eb + `"},"img_a":{"type":"image","format":"png","data_base64":"` + ea + `"}}}`,
		ProtocolOpenAI: `{"messages":[{"role":"system","content":"s"},{"role":"user","content":[{"type":"text","text":"img_a"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + ea +
			`"}},{"type":"text","text":"img_b"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + eb + `"}},{"type":"text","text":"{}"}]}]}`,
		ProtocolAnthropic: `{"messages":[{"role":"user","content":[{"type":"text","text":"img_a"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + ea +
			`"}},{"type":"text","text":"img_b"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + eb + `"}},{"type":"text","text":"{}"}]}]}`,
	}
	for p, body := range bodies {
		got := Images([]byte(body), p)
		if len(got) != 2 || got[0].Ref != "img_a" || !bytes.Equal(got[0].PNG, a) || got[1].Ref != "img_b" || !bytes.Equal(got[1].PNG, b) {
			t.Errorf("%s: %+v", p, got)
		}
	}
	if got := Images([]byte(`{"messages":[{"role":"user","content":"{}"}]}`), ProtocolOpenAI); len(got) != 0 {
		t.Errorf("string content: %+v", got)
	}
}

func TestOpenRouterRoutes(t *testing.T) {
	s := New(t)
	_, body := call(t, "GET", s.OpenRouterURL()+"/models", Key, "")
	if body["data"].([]any)[0].(map[string]any)["id"] != "openai/gpt-test" {
		t.Fatalf("chat models %v", body)
	}
	_, body = call(t, "GET", s.OpenRouterURL()+"/models?output_modalities=decisions", Key, "")
	if body["data"].([]any)[0].(map[string]any)["id"] != "typesafe/jev-latest" {
		t.Fatalf("decision models %v", body)
	}
	if status, _ := call(t, "GET", s.OpenRouterURL()+"/key", Key, ""); status != 200 {
		t.Fatalf("key %d", status)
	}
	if status, _ := call(t, "GET", s.OpenRouterURL()+"/key", "wrong", ""); status != 401 {
		t.Fatalf("bad key %d", status)
	}
	_, body = call(t, "POST", s.OpenRouterURL()+"/decisions", Key, `{"model":"m","questions":{"q1":{"type":"noul"}}}`)
	if body["answers"] == nil {
		t.Fatalf("decisions %v", body)
	}
	_, body = call(t, "POST", s.OpenRouterURL()+"/chat/completions", Key, `{"model":"m","response_format":{"json_schema":{"schema":`+schema+`}}}`)
	if body["choices"] == nil {
		t.Fatalf("chat %v", body)
	}
}

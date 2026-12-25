package fakellm

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	Key = "fake-upstream-key-0001"

	ProtocolJev       = "jev"
	ProtocolOpenAI    = "openai-compatible"
	ProtocolAnthropic = "anthropic-compatible"

	ProtocolOpenRouterLLM       = "openrouter-llm"
	ProtocolOpenRouterDecisions = "openrouter-decisions"

	StructuredSupported   = "supported"
	StructuredReject400   = "reject400"
	StructuredReject422   = "reject422"
	StructuredIgnorePlain = "ignorePlainText"

	ToolCall      = "call"
	ToolReject400 = "reject400"
	ToolReject422 = "reject422"
	ToolNoCall    = "noCall"
	ToolBadArgs   = "badArgs"
)

type Step struct {
	Status    int
	Header    http.Header
	Body      string
	Delay     time.Duration
	BodyDelay time.Duration
	Gzip      bool
	Repeat    bool
	Arrived   chan struct{}
}

type Request struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   []byte
}

type Server struct {
	*httptest.Server

	mu          sync.Mutex
	keys        map[string]bool
	models      map[string][]string
	noModels    map[string]bool
	answers     map[string]string
	structured  string
	tool        string
	steps       []Step
	withTokens  bool
	model       string
	requests    []Request
	toolChoices []string
}

func New(t testing.TB) *Server {
	s := &Server{
		keys: map[string]bool{Key: true},
		models: map[string][]string{
			ProtocolJev:       {"jev-latest"},
			ProtocolOpenAI:    {"gpt-test"},
			ProtocolAnthropic: {"claude-test"},

			ProtocolOpenRouterLLM:       {"openai/gpt-test"},
			ProtocolOpenRouterDecisions: {"typesafe/jev-latest"},
		},
		noModels:   map[string]bool{},
		answers:    map[string]string{},
		structured: StructuredSupported,
		tool:       ToolCall,
		withTokens: true,
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	if t != nil {
		t.Cleanup(s.Close)
	}
	return s
}

func (s *Server) JevURL() string        { return s.URL + "/jev" }
func (s *Server) OpenAIURL() string     { return s.URL + "/openai/v1" }
func (s *Server) AnthropicURL() string  { return s.URL + "/anthropic" }
func (s *Server) OpenRouterURL() string { return s.URL + "/openrouter/api/v1" }

func (s *Server) URLFor(protocol string) string {
	switch protocol {
	case ProtocolJev:
		return s.JevURL()
	case ProtocolOpenAI:
		return s.OpenAIURL()
	case ProtocolAnthropic:
		return s.AnthropicURL()
	}
	return s.OpenRouterURL()
}

func wire(protocol string) string {
	switch protocol {
	case ProtocolOpenRouterLLM:
		return ProtocolOpenAI
	case ProtocolOpenRouterDecisions:
		return ProtocolJev
	}
	return protocol
}

func (s *Server) Host() string {
	u, _ := url.Parse(s.URL)
	return u.Host
}

func (s *Server) lock(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *Server) SetKeys(keys ...string) {
	s.lock(func() {
		s.keys = map[string]bool{}
		for _, k := range keys {
			s.keys[k] = true
		}
	})
}

func (s *Server) SetModels(protocol string, ids []string) {
	s.lock(func() { s.models[protocol] = ids; s.noModels[protocol] = false })
}

func (s *Server) SetNoModelList(protocol string) { s.lock(func() { s.noModels[protocol] = true }) }

func (s *Server) SetAnswers(a map[string]string) {
	s.lock(func() {
		s.answers = map[string]string{}
		maps.Copy(s.answers, a)
	})
}

func (s *Server) SetStructured(mode string) { s.lock(func() { s.structured = mode }) }

func (s *Server) SetTool(mode string) { s.lock(func() { s.tool = mode }) }

func (s *Server) Script(steps ...Step) { s.lock(func() { s.steps = append(s.steps, steps...) }) }

func (s *Server) SetUsage(withTokens bool, model string) {
	s.lock(func() { s.withTokens = withTokens; s.model = model })
}

func (s *Server) Requests() []Request {
	var out []Request
	s.lock(func() { out = append(out, s.requests...) })
	return out
}

func (s *Server) Count(path string) int {
	n := 0
	s.lock(func() {
		for _, r := range s.requests {
			if r.Path == path {
				n++
			}
		}
	})
	return n
}

func (s *Server) ToolChoices() []string {
	var out []string
	s.lock(func() { out = append(out, s.toolChoices...) })
	return out
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var step *Step
	s.lock(func() {
		s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: body})
		var probe struct {
			ToolChoice json.RawMessage `json:"tool_choice"`
		}
		if json.Unmarshal(body, &probe) == nil && probe.ToolChoice != nil {
			s.toolChoices = append(s.toolChoices, string(probe.ToolChoice))
		}
		if len(s.steps) > 0 {
			st := s.steps[0]
			step = &st
			if !st.Repeat {
				s.steps = s.steps[1:]
			}
		}
	})
	if step != nil {
		s.play(w, r, *step)
		return
	}
	protocol, op := route(r.URL.Path, r.URL.Query().Get("output_modalities"))
	if protocol == "" {
		http.NotFound(w, r)
		return
	}
	auth := r.Header.Get("Authorization")
	var ok bool
	s.lock(func() { ok = strings.HasPrefix(auth, "Bearer ") && s.keys[strings.TrimPrefix(auth, "Bearer ")] })
	if !ok {
		writeJSON(w, http.StatusUnauthorized, unauthorized(protocol, auth))
		return
	}
	switch op {
	case "models":
		s.serveModels(w, protocol)
	case "key":
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"label": "fake", "usage": 0}})
	default:
		s.serveDecision(w, protocol, body)
	}
}

func (s *Server) play(w http.ResponseWriter, r *http.Request, st Step) {
	if st.Arrived != nil {
		select {
		case st.Arrived <- struct{}{}:
		default:
		}
	}
	if !wait(r, st.Delay) {
		return
	}
	for k, vs := range st.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	data := []byte(st.Body)
	if st.Gzip {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(data)
		zw.Close()
		data = buf.Bytes()
		w.Header().Set("Content-Encoding", "gzip")
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	status := st.Status
	if status == 0 {
		status = http.StatusOK
	}
	if st.BodyDelay > 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(status)
		half := len(data) / 2
		_, _ = w.Write(data[:half])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if !wait(r, st.BodyDelay) {
			return
		}
		_, _ = w.Write(data[half:])
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func wait(r *http.Request, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.Context().Done():
		return false
	}
}

func route(path, modalities string) (string, string) {
	switch path {
	case "/openrouter/api/v1/models":
		if modalities == "decisions" {
			return ProtocolOpenRouterDecisions, "models"
		}
		return ProtocolOpenRouterLLM, "models"
	case "/openrouter/api/v1/chat/completions":
		return ProtocolOpenRouterLLM, "decide"
	case "/openrouter/api/v1/decisions":
		return ProtocolOpenRouterDecisions, "decide"
	case "/openrouter/api/v1/key":
		return ProtocolOpenRouterLLM, "key"
	case "/jev/v1/models":
		return ProtocolJev, "models"
	case "/jev/v1/systemone":
		return ProtocolJev, "decide"
	case "/openai/v1/models":
		return ProtocolOpenAI, "models"
	case "/openai/v1/chat/completions":
		return ProtocolOpenAI, "decide"
	case "/anthropic/v1/models":
		return ProtocolAnthropic, "models"
	case "/anthropic/v1/messages":
		return ProtocolAnthropic, "decide"
	}
	return "", ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func unauthorized(protocol, auth string) any {
	msg := "invalid credentials: " + auth
	switch wire(protocol) {
	case ProtocolOpenAI:
		return map[string]any{"error": map[string]any{"message": msg, "type": "invalid_request_error", "code": "invalid_api_key"}}
	case ProtocolAnthropic:
		return map[string]any{"type": "error", "error": map[string]any{"type": "authentication_error", "message": msg}}
	}
	return map[string]any{"error": map[string]any{"code": "unauthorized", "message": msg}}
}

func (s *Server) serveModels(w http.ResponseWriter, protocol string) {
	var ids []string
	var missing bool
	s.lock(func() { ids, missing = append([]string{}, s.models[protocol]...), s.noModels[protocol] })
	if missing {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": "not found"}})
		return
	}
	list := make([]map[string]any, len(ids))
	for i, id := range ids {
		switch protocol {
		case ProtocolJev:
			list[i] = map[string]any{"name": id}
		case ProtocolOpenRouterLLM:
			list[i] = map[string]any{"id": id, "architecture": map[string]any{"output_modalities": []string{"text"}}}
		case ProtocolOpenRouterDecisions:
			list[i] = map[string]any{"id": id, "architecture": map[string]any{"output_modalities": []string{"decisions"}}}
		default:
			list[i] = map[string]any{"id": id}
		}
	}
	if protocol == ProtocolJev {
		writeJSON(w, http.StatusOK, map[string]any{"models": list})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": list})
}

type schemaDoc struct {
	Properties map[string]struct {
		Enum []string `json:"enum"`
	} `json:"properties"`
}

func (s *Server) pick(schema schemaDoc) map[string]string {
	out := map[string]string{}
	s.lock(func() {
		for k, p := range schema.Properties {
			if v, ok := s.answers[k]; ok {
				out[k] = v
			} else if len(p.Enum) > 0 {
				out[k] = p.Enum[0]
			}
		}
	})
	return out
}

func (s *Server) usage(protocol, requested string) (string, map[string]int) {
	var with bool
	var model string
	s.lock(func() { with, model = s.withTokens, s.model })
	if model == "" {
		model = requested
	}
	if !with {
		return model, nil
	}
	if protocol == ProtocolOpenAI {
		return model, map[string]int{"prompt_tokens": 120, "completion_tokens": 12}
	}
	return model, map[string]int{"input_tokens": 120, "output_tokens": 12}
}

func reject(w http.ResponseWriter, mode string) bool {
	switch mode {
	case StructuredReject400:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "unsupported"}})
	case StructuredReject422:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"message": "unsupported"}})
	default:
		return false
	}
	return true
}

func badArgs(a map[string]string) map[string]string {
	out := map[string]string{}
	for k := range a {
		out[k] = "bogus"
	}
	return out
}

func (s *Server) serveDecision(w http.ResponseWriter, protocol string, body []byte) {
	protocol = wire(protocol)
	if protocol == ProtocolJev {
		s.serveJev(w, body)
		return
	}
	var req struct {
		Model          string `json:"model"`
		ResponseFormat *struct {
			JSONSchema struct {
				Schema schemaDoc `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
		OutputConfig *struct {
			Format *struct {
				Schema schemaDoc `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
		Tools []struct {
			Function struct {
				Parameters schemaDoc `json:"parameters"`
			} `json:"function"`
			InputSchema schemaDoc `json:"input_schema"`
		} `json:"tools"`
	}
	if json.Unmarshal(body, &req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "bad json"}})
		return
	}
	var structuredMode, toolMode string
	s.lock(func() { structuredMode, toolMode = s.structured, s.tool })
	model, usage := s.usage(protocol, req.Model)

	var text string
	var call map[string]string
	switch {
	case req.ResponseFormat != nil || (req.OutputConfig != nil && req.OutputConfig.Format != nil):
		if reject(w, structuredMode) {
			return
		}
		if structuredMode == StructuredIgnorePlain {
			text = "I think it is fine."
			break
		}
		schema := req.ResponseFormat
		var sd schemaDoc
		if schema != nil {
			sd = schema.JSONSchema.Schema
		} else {
			sd = req.OutputConfig.Format.Schema
		}
		b, _ := json.Marshal(s.pick(sd))
		text = string(b)
	case len(req.Tools) > 0:
		if reject(w, toolMode) {
			return
		}
		sd := req.Tools[0].Function.Parameters
		if protocol == ProtocolAnthropic {
			sd = req.Tools[0].InputSchema
		}
		switch toolMode {
		case ToolNoCall:
			text = "No tool needed."
		case ToolBadArgs:
			call = badArgs(s.pick(sd))
		default:
			call = s.pick(sd)
		}
	default:
		text = "Hello."
	}

	if protocol == ProtocolOpenAI {
		msg := map[string]any{"role": "assistant", "content": nil}
		finish := "stop"
		if call != nil {
			args, _ := json.Marshal(call)
			msg["tool_calls"] = []any{map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "submit_answers", "arguments": string(args)}}}
			finish = "tool_calls"
		} else {
			msg["content"] = text
		}
		resp := map[string]any{"id": "chatcmpl-1", "object": "chat.completion", "model": model,
			"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}}}
		if usage != nil {
			resp["usage"] = usage
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	var content []any
	stop := "end_turn"
	if call != nil {
		content = []any{map[string]any{"type": "tool_use", "id": "toolu_1", "name": "submit_answers", "input": call}}
		stop = "tool_use"
	} else {
		content = []any{map[string]any{"type": "text", "text": text}}
	}
	resp := map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": model, "content": content, "stop_reason": stop}
	if usage != nil {
		resp["usage"] = usage
	}
	writeJSON(w, http.StatusOK, resp)
}

func firstKey(raw json.RawMessage) (string, []string) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return "", nil
	}
	var keys []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			break
		}
		k, ok := t.(string)
		if !ok {
			break
		}
		keys = append(keys, k)
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			break
		}
	}
	if len(keys) == 0 {
		return "", nil
	}
	return keys[0], keys
}

func (s *Server) serveJev(w http.ResponseWriter, body []byte) {
	var req struct {
		Model     string `json:"model"`
		Questions map[string]struct {
			Type     string          `json:"type"`
			Criteria json.RawMessage `json:"criteria"`
		} `json:"questions"`
	}
	if json.Unmarshal(body, &req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "bad json"}})
		return
	}
	var set map[string]string
	s.lock(func() { set = s.answers })
	answers := map[string]any{}
	for id, q := range req.Questions {
		if q.Type == "noul" {
			p := 0.9
			if v, ok := set[id]; ok {
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					p = f
				}
			}
			answers[id] = map[string]any{"type": "noul", "noul": p}
			continue
		}
		choice, keys := firstKey(q.Criteria)
		if v, ok := set[id]; ok {
			choice = v
		}
		probs := map[string]float64{}
		for _, k := range keys {
			if k == choice {
				probs[k] = 0.8
			} else {
				probs[k] = 0.2 / float64(len(keys)-1)
			}
		}
		answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": 0.9, "probabilities": probs}
	}
	model, usage := s.usage(ProtocolJev, req.Model)
	resp := map[string]any{"model": model, "answers": answers}
	if usage != nil {
		resp["usage"] = usage
	}
	writeJSON(w, http.StatusOK, resp)
}

type Image struct {
	Ref string
	PNG []byte
}

func Images(body []byte, protocol string) []Image {
	protocol = wire(protocol)
	if protocol == ProtocolJev {
		var doc struct {
			Assets map[string]struct {
				Type       string `json:"type"`
				Format     string `json:"format"`
				DataBase64 string `json:"data_base64"`
			} `json:"assets"`
		}
		if json.Unmarshal(body, &doc) != nil {
			return nil
		}
		refs := make([]string, 0, len(doc.Assets))
		for k := range doc.Assets {
			refs = append(refs, k)
		}
		sort.Strings(refs)
		var out []Image
		for _, ref := range refs {
			a := doc.Assets[ref]
			png, err := base64.StdEncoding.DecodeString(a.DataBase64)
			if err != nil || a.Type != "image" || a.Format != "png" {
				continue
			}
			out = append(out, Image{Ref: ref, PNG: png})
		}
		return out
	}
	var doc struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	var out []Image
	for _, m := range doc.Messages {
		if m.Role != "user" {
			continue
		}
		var blocks []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
			Source struct {
				Type      string `json:"type"`
				MediaType string `json:"media_type"`
				Data      string `json:"data"`
			} `json:"source"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		ref := ""
		for _, b := range blocks {
			var data string
			switch {
			case b.Type == "text":
				ref = b.Text
				continue
			case protocol == ProtocolOpenAI && b.Type == "image_url":
				const prefix = "data:image/png;base64,"
				if !strings.HasPrefix(b.ImageURL.URL, prefix) {
					continue
				}
				data = strings.TrimPrefix(b.ImageURL.URL, prefix)
			case protocol == ProtocolAnthropic && b.Type == "image" && b.Source.Type == "base64" && b.Source.MediaType == "image/png":
				data = b.Source.Data
			default:
				continue
			}
			png, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				continue
			}
			out = append(out, Image{Ref: ref, PNG: png})
			ref = ""
		}
	}
	return out
}

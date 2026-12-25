package llmclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

var testQuestions = []Question{
	{ID: "spam", Type: TypeYesNo, Instructions: "Is this spam?", Yes: "Sells things", No: "Just chat"},
	{ID: "kind", Type: TypeChoice, Instructions: "What kind?", Options: []Option{
		{Name: "ad", Description: "An advertisement"}, {Name: "scam"}, {Name: "other"},
	}},
}

func newClient(timeout time.Duration) *Client {
	return New(Options{Timeout: timeout, Version: "test"})
}

var testIdentity = &Identity{Referer: "https://github.com/madousho-ai/madoumaki", Title: "Madoumaki"}

func targets(s *fakellm.Server) []Target {
	return []Target{
		{Protocol: ProtocolJev, BaseURL: s.JevURL(), Key: fakellm.Key, Identity: testIdentity},
		{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Identity: testIdentity},
		{Protocol: ProtocolAnthropic, BaseURL: s.AnthropicURL(), Key: fakellm.Key, Identity: testIdentity},
	}
}

func decision(model string) DecisionRequest {
	return DecisionRequest{ModelID: model, Content: json.RawMessage(`{ "text": "Buy cheap <watches> & more" }`), Questions: testQuestions}
}

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	return e
}

func TestRequestHeaders(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(5 * time.Second)
	for _, tg := range targets(s) {
		if _, err := c.ListModels(context.Background(), tg); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Decide(context.Background(), tg, decision("m")); err != nil {
			t.Fatalf("%s: %v", tg.Protocol, err)
		}
	}
	for _, r := range s.Requests() {
		var names []string
		for k := range r.Header {
			names = append(names, k)
		}
		sort.Strings(names)
		want := []string{"Accept", "Accept-Encoding", "Authorization", "User-Agent"}
		if r.Method == http.MethodPost {
			want = append(want, "Content-Length", "Content-Type")
		}
		if strings.HasPrefix(r.Path, "/anthropic") {
			want = append(want, "Anthropic-Version")
		}
		sort.Strings(want)
		if strings.Join(names, ",") != strings.Join(want, ",") {
			t.Errorf("%s %s headers %v, want %v", r.Method, r.Path, names, want)
		}
		if r.Header.Get("Authorization") != "Bearer "+fakellm.Key || r.Header.Get("User-Agent") != "madoumaki/test" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("%s header values %v", r.Path, r.Header)
		}
		if strings.HasPrefix(r.Path, "/anthropic") && r.Header.Get("Anthropic-Version") != AnthropicVersion {
			t.Errorf("anthropic-version %q", r.Header.Get("Anthropic-Version"))
		}
		if r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content-type %q", r.Header.Get("Content-Type"))
		}
	}
}

func TestNoKeyNoAuthorization(t *testing.T) {
	s := fakellm.New(t)
	_, err := newClient(5*time.Second).ListModels(context.Background(), Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL()})
	if e := asError(t, err); e.Kind != KindInvalidKey || e.Status != 401 {
		t.Fatalf("%+v", e)
	}
	if _, ok := s.Requests()[0].Header["Authorization"]; ok {
		t.Fatal("Authorization sent without key")
	}
}

type captureRT struct{ urls []string }

func (c *captureRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.urls = append(c.urls, r.URL.String())
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
}

func TestURLs(t *testing.T) {
	cases := []struct {
		protocol, base, models, decide string
	}{
		{ProtocolJev, "https://api.typesafe.ai", "https://api.typesafe.ai/v1/models", "https://api.typesafe.ai/v1/systemone"},
		{ProtocolOpenAI, "https://api.openai.com/v1", "https://api.openai.com/v1/models", "https://api.openai.com/v1/chat/completions"},
		{ProtocolOpenAI, "https://api.deepseek.com", "https://api.deepseek.com/models", "https://api.deepseek.com/chat/completions"},
		{ProtocolAnthropic, "https://api.deepseek.com/anthropic", "https://api.deepseek.com/anthropic/v1/models?limit=1000", "https://api.deepseek.com/anthropic/v1/messages"},
	}
	for _, c := range cases {
		rt := &captureRT{}
		cl := New(Options{Transport: rt, Timeout: time.Second})
		tg := Target{Protocol: c.protocol, BaseURL: c.base, Key: "k"}
		cl.ListModels(context.Background(), tg)
		cl.Decide(context.Background(), tg, DecisionRequest{ModelID: "m", Content: json.RawMessage(`{"text":"x"}`), Questions: testQuestions, ToolMode: true})
		if len(rt.urls) != 2 || rt.urls[0] != c.models || rt.urls[1] != c.decide {
			t.Errorf("%s %s: %v", c.protocol, c.base, rt.urls)
		}
	}
}

func TestPlainHTTPCarriesAuthorization(t *testing.T) {
	s := fakellm.New(t)
	if !strings.HasPrefix(s.URL, "http://") {
		t.Fatal("expected http")
	}
	newClient(time.Second).ListModels(context.Background(), Target{Protocol: ProtocolJev, BaseURL: s.JevURL(), Key: fakellm.Key})
	if s.Requests()[0].Header.Get("Authorization") == "" {
		t.Fatal("no Authorization on plain http")
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer other.Close()
	s := fakellm.New(t)
	s.Script(fakellm.Step{Status: 302, Header: http.Header{"Location": {other.URL + "/models"}}})
	_, err := newClient(time.Second).ListModels(context.Background(), Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: "k"})
	if e := asError(t, err); e.Kind != KindUpstreamError || e.Status != 302 {
		t.Fatalf("%+v", e)
	}
	if hits != 0 {
		t.Fatalf("redirect target got %d requests", hits)
	}
}

func bigModels(size int) string {
	head, tail := `{"data":[],"pad":"`, `"}`
	return head + strings.Repeat("x", size-len(head)-len(tail)) + tail
}

func TestResponseSizeLimit(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(10 * time.Second)
	tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: "k"}
	s.Script(fakellm.Step{Body: bigModels(8 << 20)})
	if _, err := c.ListModels(context.Background(), tg); err != nil {
		t.Fatalf("exactly 8 MiB: %v", err)
	}
	s.Script(fakellm.Step{Body: bigModels(8<<20 + 1)})
	_, err := c.ListModels(context.Background(), tg)
	if e := asError(t, err); e.Kind != KindUnparseable || e.Reason != ReasonTooLarge {
		t.Fatalf("%+v", e)
	}
	s.Script(fakellm.Step{Body: bigModels(8<<20 + 1), Gzip: true})
	_, err = c.ListModels(context.Background(), tg)
	if e := asError(t, err); e.Kind != KindUnparseable || e.Reason != ReasonTooLarge {
		t.Fatalf("gzip: %+v", e)
	}
}

func TestDeadlines(t *testing.T) {
	s := fakellm.New(t)
	tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: "k"}
	c := newClient(100 * time.Millisecond)

	s.Script(fakellm.Step{Delay: 10 * time.Second})
	_, err := c.ListModels(context.Background(), tg)
	if e := asError(t, err); e.Kind != KindTimeoutNetwork || !e.TimedOut {
		t.Fatalf("no response: %+v", e)
	}

	s.Script(fakellm.Step{Body: `{"data":[{"id":"a"}]}`, BodyDelay: 10 * time.Second})
	_, err = c.ListModels(context.Background(), tg)
	if e := asError(t, err); e.Kind != KindTimeoutNetwork || !e.TimedOut || e.Status != 200 {
		t.Fatalf("mid-body: %+v", e)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	_, err = c.ListModels(context.Background(), Target{Protocol: ProtocolOpenAI, BaseURL: deadURL, Key: "k"})
	if e := asError(t, err); e.Kind != KindTimeoutNetwork || e.TimedOut {
		t.Fatalf("refused: %+v", e)
	}

	long := newClient(10 * time.Second)
	arrived := make(chan struct{}, 1)
	s.Script(fakellm.Step{Delay: 10 * time.Second, Arrived: arrived})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-arrived; cancel() }()
	res, err := long.Decide(ctx, tg, decision("m"))
	if !errors.Is(err, context.Canceled) || len(res.Records) != 1 || res.Records[0].Outcome != OutcomeCanceled {
		t.Fatalf("cancel: %v %+v", err, res.Records)
	}

	s.Script(fakellm.Step{Delay: 10 * time.Second})
	dctx, dcancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer dcancel()
	_, err = long.ListModels(dctx, tg)
	var ue *Error
	if !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ue) {
		t.Fatalf("caller deadline: %v", err)
	}
	if n := s.Count("/openai/v1/models"); n != 3 {
		t.Fatalf("models requests %d", n)
	}
	if n := s.Count("/openai/v1/chat/completions"); n != 1 {
		t.Fatalf("decide requests %d", n)
	}
}

func TestListModels(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	for _, tg := range targets(s) {
		s.SetModels(tg.Protocol, []string{"a", "b", "a", "", "bad\nid", " c "})
		ml, err := c.ListModels(context.Background(), tg)
		if err != nil || strings.Join(ml.Models, "|") != "a|b| c " || ml.Status != 200 {
			t.Errorf("%s: %v %+v", tg.Protocol, err, ml)
		}
		s.SetModels(tg.Protocol, nil)
		ml, err = c.ListModels(context.Background(), tg)
		if err != nil || ml.Models == nil || len(ml.Models) != 0 {
			t.Errorf("%s empty: %v %+v", tg.Protocol, err, ml)
		}
	}
	s.Script(fakellm.Step{Body: `{"object":"list"}`})
	_, err := c.ListModels(context.Background(), targets(s)[1])
	if e := asError(t, err); e.Kind != KindUnparseable || e.Reason != ReasonWrongShape {
		t.Fatalf("%+v", e)
	}
	s.SetNoModelList(ProtocolAnthropic)
	_, err = c.ListModels(context.Background(), targets(s)[2])
	if e := asError(t, err); e.Kind != KindBadRequest || e.Status != 404 {
		t.Fatalf("%+v", e)
	}
}

func TestDecideShapes(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	for _, tg := range targets(s) {
		res, err := c.Decide(context.Background(), tg, decision("m"))
		if err != nil {
			t.Fatalf("%s: %v", tg.Protocol, err)
		}
		spam, kind := res.Answers["spam"], res.Answers["kind"]
		if len(res.Answers) != 2 || !spam.Yes || spam.Uncertain || kind.Choice != "ad" || kind.Uncertain {
			t.Errorf("%s answers %+v", tg.Protocol, res.Answers)
		}
		if res.InputTokens == nil || *res.InputTokens != 120 || res.Model != "m" || len(res.Records) != 1 || res.Records[0].Outcome != OutcomeOK {
			t.Errorf("%s result %+v", tg.Protocol, res)
		}
		if tg.Protocol == ProtocolJev {
			if spam.Probability == nil || kind.Confidence == nil || kind.Probabilities["ad"] != 0.8 {
				t.Errorf("jev probabilities missing: %+v", res.Answers)
			}
		} else if spam.Probability != nil || kind.Probabilities != nil || kind.Confidence != nil {
			t.Errorf("%s has probabilities", tg.Protocol)
		}
	}
	s.SetAnswers(map[string]string{"q1": "0.5"})
	res, err := c.Decide(context.Background(), targets(s)[0], decision("m"))
	if err != nil || !res.Answers["spam"].Yes {
		t.Fatalf("noul 0.5: %v %+v", err, res.Answers)
	}
	s.SetAnswers(map[string]string{"q1": "uncertain", "q2": "o3"})
	for _, tg := range targets(s)[1:] {
		res, err := c.Decide(context.Background(), tg, decision("m"))
		if err != nil || !res.Answers["spam"].Uncertain || res.Answers["kind"].Choice != "other" {
			t.Errorf("%s: %v %+v", tg.Protocol, err, res.Answers)
		}
	}
	s.SetUsage(false, "served-model")
	res, err = c.Decide(context.Background(), targets(s)[2], decision("m"))
	if err != nil || res.InputTokens != nil || res.Model != "served-model" {
		t.Fatalf("usage: %v %+v", err, res)
	}
}

func lastBody(s *fakellm.Server) string {
	r := s.Requests()
	return string(r[len(r)-1].Body)
}

func TestValidContent(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{`{"a":1}`, true}, {` { "a" : null } `, true}, {`{}`, false}, {``, false}, {`null`, false},
		{`"x"`, false}, {`[1]`, false}, {`{"a":`, false},
	} {
		if got := ValidContent(json.RawMessage(c.in)); got != c.want {
			t.Errorf("ValidContent(%q) = %v", c.in, got)
		}
	}
}

func TestDecisionBodiesGolden(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	schema := string(answerSchema(testQuestions))
	content := `"{\"text\":\"Buy cheap <watches> & more\"}"`
	state := `{"text":"Buy cheap <watches> & more"}`
	sysS, _ := encodeNoHTML(systemPrompt(testQuestions, true))
	sysT, _ := encodeNoHTML(systemPrompt(testQuestions, false))
	cases := []struct {
		tg   Target
		tool bool
		want string
	}{
		{targets(s)[1], false, `{"messages":[{"content":` + string(sysS) + `,"role":"system"},{"content":` + content + `,"role":"user"}],"model":"m","response_format":{"json_schema":{"name":"answers","schema":` + schema + `,"strict":true},"type":"json_schema"},"temperature":0}`},
		{targets(s)[1], true, `{"messages":[{"content":` + string(sysT) + `,"role":"system"},{"content":` + content + `,"role":"user"}],"model":"m","temperature":0,"tool_choice":"auto","tools":[{"function":{"description":"Submit one answer code for every question.","name":"submit_answers","parameters":` + schema + `},"type":"function"}]}`},
		{targets(s)[2], false, `{"max_tokens":1024,"messages":[{"content":` + content + `,"role":"user"}],"model":"m","output_config":{"format":{"schema":` + schema + `,"type":"json_schema"}},"system":` + string(sysS) + `,"temperature":0}`},
		{targets(s)[2], true, `{"max_tokens":1024,"messages":[{"content":` + content + `,"role":"user"}],"model":"m","system":` + string(sysT) + `,"temperature":0,"tool_choice":{"type":"auto"},"tools":[{"description":"Submit one answer code for every question.","input_schema":` + schema + `,"name":"submit_answers"}]}`},
		{targets(s)[0], false, `{"model":"m","questions":{"q1":{"type":"noul","instructions":"Is this spam?","criteria":{"false":"Just chat","true":"Sells things"}},"q2":{"type":"choice","instructions":"What kind?","criteria":{"ad":"An advertisement","other":null,"scam":null}}},"state":` + state + `}`},
	}
	for _, cs := range cases {
		req := decision("m")
		req.ToolMode = cs.tool
		req.Params = json.RawMessage(`{"temperature":0,"model":"evil"}`)
		if _, err := c.Decide(context.Background(), cs.tg, req); err != nil {
			t.Fatal(err)
		}
		if got := lastBody(s); got != cs.want {
			t.Errorf("%s tool=%v\n got %s\nwant %s", cs.tg.Protocol, cs.tool, got, cs.want)
		}
	}
	req := decision("m")
	req.Params = json.RawMessage(`{"max_tokens":2048}`)
	c.Decide(context.Background(), targets(s)[2], req)
	if !strings.Contains(lastBody(s), `"max_tokens":2048`) {
		t.Fatal("max_tokens from params not kept")
	}
}

func TestModeSwitching(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	for _, tg := range targets(s)[1:] {
		for _, mode := range []string{fakellm.StructuredReject400, fakellm.StructuredReject422, fakellm.StructuredIgnorePlain} {
			s.SetStructured(mode)
			s.SetTool(fakellm.ToolCall)
			res, err := c.Decide(context.Background(), tg, decision("m"))
			want := KindBadRequest
			if mode == fakellm.StructuredIgnorePlain {
				want = KindUnparseable
			}
			if err != nil || !res.SwitchedToTool || res.ToolAlsoFailed || len(res.Records) != 2 ||
				res.Records[0].Outcome != want || res.Records[0].Mode != ModeStructured || res.Records[1].Mode != ModeTool || res.Records[1].Outcome != OutcomeOK {
				t.Errorf("%s %s: %v %+v", tg.Protocol, mode, err, res)
			}
		}
		s.SetStructured(fakellm.StructuredReject400)
		s.SetTool(fakellm.ToolNoCall)
		res, err := c.Decide(context.Background(), tg, decision("m"))
		if e := asError(t, err); e.Reason != ReasonNoToolCall || res.SwitchedToTool || res.ToolAlsoFailed || len(res.Records) != 2 {
			t.Errorf("%s both fail: %+v %+v", tg.Protocol, e, res)
		}
		for _, tm := range []string{fakellm.ToolReject400, fakellm.ToolReject422, fakellm.ToolBadArgs} {
			s.SetTool(tm)
			req := decision("m")
			req.ToolMode = true
			res, err := c.Decide(context.Background(), tg, req)
			if err == nil || !res.ToolAlsoFailed || res.SwitchedToTool || len(res.Records) != 1 {
				t.Errorf("%s toolmode %s: %v %+v", tg.Protocol, tm, err, res)
			}
		}
		s.SetStructured(fakellm.StructuredSupported)
		s.SetTool(fakellm.ToolCall)
		for _, st := range []fakellm.Step{{Status: 401}, {Status: 429}, {Status: 500}, {Status: 404}, {Delay: 5 * time.Second}} {
			s.Script(st)
			short := newClient(100 * time.Millisecond)
			res, err := short.Decide(context.Background(), tg, decision("m"))
			if err == nil || len(res.Records) != 1 || res.SwitchedToTool || res.ToolAlsoFailed {
				t.Errorf("%s step %+v switched: %v %+v", tg.Protocol, st, err, res)
			}
		}
	}
	for _, tc := range s.ToolChoices() {
		if tc != `"auto"` && tc != `{"type":"auto"}` {
			t.Fatalf("forced tool_choice %s", tc)
		}
	}
}

func TestRateLimitAndSnippet(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	s.Script(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"3"}}, Body: `{}`})
	_, err := c.ListModels(context.Background(), targets(s)[1])
	if e := asError(t, err); e.Kind != KindRateLimited || e.RetryAfter != 3*time.Second {
		t.Fatalf("%+v", e)
	}
	key := `sk-weird"<&>/key\value`
	s.SetKeys("other")
	for _, tg := range targets(s) {
		tg.Key = key
		_, err := c.ListModels(context.Background(), tg)
		e := asError(t, err)
		if e.Kind != KindInvalidKey || !strings.Contains(e.Snippet, redacted) || strings.Contains(e.Snippet, "sk-weird") || strings.Contains(e.Error(), "sk-weird") {
			t.Errorf("%s snippet %q", tg.Protocol, e.Snippet)
		}
	}
}

var testImages = []Image{{Ref: "img_b", PNG: []byte("\x89PNG-b")}, {Ref: "img_a", PNG: []byte("\x89PNG-a")}}

func TestDecisionBodiesGoldenImages(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	schema := string(answerSchema(testQuestions))
	content := `"{\"text\":\"Buy cheap <watches> & more\"}"`
	state := `{"text":"Buy cheap <watches> & more"}`
	sysS, _ := encodeNoHTML(systemPrompt(testQuestions, true))
	b64b, b64a := "iVBORy1i", "iVBORy1h"
	oaiUser := `{"content":[{"text":"img_b","type":"text"},{"image_url":{"url":"data:image/png;base64,` + b64b + `"},"type":"image_url"},{"text":"img_a","type":"text"},{"image_url":{"url":"data:image/png;base64,` + b64a + `"},"type":"image_url"},{"text":` + content + `,"type":"text"}],"role":"user"}`
	antUser := `{"content":[{"text":"img_b","type":"text"},{"source":{"data":"` + b64b + `","media_type":"image/png","type":"base64"},"type":"image"},{"text":"img_a","type":"text"},{"source":{"data":"` + b64a + `","media_type":"image/png","type":"base64"},"type":"image"},{"text":` + content + `,"type":"text"}],"role":"user"}`
	cases := []struct {
		tg   Target
		want string
	}{
		{targets(s)[1], `{"messages":[{"content":` + string(sysS) + `,"role":"system"},` + oaiUser + `],"model":"m","response_format":{"json_schema":{"name":"answers","schema":` + schema + `,"strict":true},"type":"json_schema"},"temperature":0}`},
		{targets(s)[2], `{"max_tokens":1024,"messages":[` + antUser + `],"model":"m","output_config":{"format":{"schema":` + schema + `,"type":"json_schema"}},"system":` + string(sysS) + `,"temperature":0}`},
		{targets(s)[0], `{"assets":{"img_a":{"data_base64":"` + b64a + `","format":"png","type":"image"},"img_b":{"data_base64":"` + b64b + `","format":"png","type":"image"}},"model":"m","questions":{"q1":{"type":"noul","instructions":"Is this spam?","criteria":{"false":"Just chat","true":"Sells things"}},"q2":{"type":"choice","instructions":"What kind?","criteria":{"ad":"An advertisement","other":null,"scam":null}}},"state":` + state + `}`},
	}
	for _, cs := range cases {
		req := decision("m")
		req.Params = json.RawMessage(`{"temperature":0}`)
		req.Images = testImages
		if _, err := c.Decide(context.Background(), cs.tg, req); err != nil {
			t.Fatal(err)
		}
		r := s.Requests()
		last := r[len(r)-1]
		if got := string(last.Body); got != cs.want {
			t.Errorf("%s\n got %s\nwant %s", cs.tg.Protocol, got, cs.want)
		}
		h := last.Header.Get("Typesafe-Danger-Zone-Images")
		if (cs.tg.Protocol == ProtocolJev) != (h == "true") {
			t.Errorf("%s images header %q", cs.tg.Protocol, h)
		}
		imgs := fakellm.Images(last.Body, cs.tg.Protocol)
		if len(imgs) != 2 {
			t.Errorf("%s fakellm.Images %+v", cs.tg.Protocol, imgs)
		}
	}
}

func TestNoImagesNoJevHeader(t *testing.T) {
	s := fakellm.New(t)
	if _, err := newClient(time.Second).Decide(context.Background(), targets(s)[0], decision("m")); err != nil {
		t.Fatal(err)
	}
	r := s.Requests()[0]
	if _, ok := r.Header["Typesafe-Danger-Zone-Images"]; ok || strings.Contains(string(r.Body), "assets") {
		t.Fatalf("header %v body %s", r.Header, r.Body)
	}
}

func TestModeSwitchKeepsImages(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	s.SetStructured(fakellm.StructuredReject400)
	for _, tg := range targets(s)[1:] {
		req := decision("m")
		req.Images = testImages
		res, err := c.Decide(context.Background(), tg, req)
		if err != nil || !res.SwitchedToTool {
			t.Fatalf("%s: %v %+v", tg.Protocol, err, res)
		}
		r := s.Requests()
		for _, rq := range r[len(r)-2:] {
			if n := len(fakellm.Images(rq.Body, tg.Protocol)); n != 2 {
				t.Errorf("%s request carries %d images", tg.Protocol, n)
			}
		}
	}
}

type countingGate struct {
	calls, releases int
	err             error
	errOn           int
	wait            time.Duration
}

func (g *countingGate) gate(ctx context.Context) (func(), error) {
	g.calls++
	if g.err != nil && (g.errOn == 0 || g.errOn == g.calls) {
		return nil, g.err
	}
	if g.wait > 0 {
		<-time.After(g.wait)
	}
	return func() { g.releases++ }, nil
}

func TestTargetTimeout(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(10 * time.Second)
	tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Timeout: 100 * time.Millisecond}
	s.Script(fakellm.Step{Delay: 5 * time.Second})
	begin := time.Now()
	_, err := c.ListModels(context.Background(), tg)
	if e := asError(t, err); e.Kind != KindTimeoutNetwork || !e.TimedOut {
		t.Fatalf("%+v", e)
	}
	if time.Since(begin) > 3*time.Second {
		t.Fatal("target timeout not used")
	}
}

func TestGateCalledAndReleased(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(100 * time.Millisecond)
	for _, st := range []*fakellm.Step{nil, {Status: 500}, {Delay: 5 * time.Second}} {
		g := &countingGate{}
		tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Gate: g.gate}
		if st != nil {
			s.Script(*st)
		}
		res, _ := c.Decide(context.Background(), tg, decision("m"))
		if g.calls != 1 || g.releases != 1 || len(res.Records) != 1 {
			t.Errorf("step %+v: calls %d releases %d records %d", st, g.calls, g.releases, len(res.Records))
		}
	}
}

func TestGateError(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	gateErr := errors.New("gate closed")
	g := &countingGate{err: gateErr}
	tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Gate: g.gate}
	res, err := c.Decide(context.Background(), tg, decision("m"))
	if !errors.Is(err, gateErr) || len(res.Records) != 0 || s.Count("/openai/v1/chat/completions") != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	_, err = c.ListModels(context.Background(), tg)
	if !errors.Is(err, gateErr) || s.Count("/openai/v1/models") != 0 {
		t.Fatalf("list: %v", err)
	}
}

func TestGateModeSwitching(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	s.SetStructured(fakellm.StructuredReject400)
	s.SetTool(fakellm.ToolCall)
	g := &countingGate{}
	tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Gate: g.gate}
	res, err := c.Decide(context.Background(), tg, decision("m"))
	if err != nil || !res.SwitchedToTool || g.calls != 2 || g.releases != 2 {
		t.Fatalf("%v %+v %+v", err, res, g)
	}
	gateErr := errors.New("gate closed")
	g = &countingGate{err: gateErr, errOn: 2}
	tg.Gate = g.gate
	res, err = c.Decide(context.Background(), tg, decision("m"))
	if !errors.Is(err, gateErr) || len(res.Records) != 1 || res.Records[0].Mode != ModeStructured || res.SwitchedToTool || res.ToolAlsoFailed {
		t.Fatalf("second gate: %v %+v", err, res)
	}
	g = &countingGate{err: gateErr}
	tg.Gate = g.gate
	_, err = c.Decide(context.Background(), tg, decision("m"))
	if !errors.Is(err, gateErr) || g.calls != 1 {
		t.Fatalf("gate error switched: %v %+v", err, g)
	}
}

func TestGateWaitNotTimed(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(10 * time.Second)
	g := &countingGate{wait: 2 * time.Second}
	tg := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Gate: g.gate, Timeout: time.Second}
	res, err := c.Decide(context.Background(), tg, decision("m"))
	if err != nil || len(res.Records) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	r := res.Records[0]
	if r.Waited < 1900*time.Millisecond || r.Waited > 3*time.Second || r.Duration >= time.Second {
		t.Fatalf("waited %v duration %v", r.Waited, r.Duration)
	}
}

func TestRetryAfterHeaders(t *testing.T) {
	s := fakellm.New(t)
	c := newClient(time.Second)
	tg := targets(s)[1]
	cases := []struct {
		status int
		h      http.Header
		want   time.Duration
	}{
		{429, http.Header{"Retry-After-Ms": {"1500"}}, 1500 * time.Millisecond},
		{429, http.Header{"Retry-After-Ms": {"1500"}, "Retry-After": {"7"}}, 1500 * time.Millisecond},
		{429, http.Header{"Retry-After-Ms": {"abc"}, "Retry-After": {"7"}}, 7 * time.Second},
		{429, http.Header{"Retry-After-Ms": {"-5"}}, 0},
		{429, http.Header{"Retry-After-Ms": {"999999999999"}}, 24 * time.Hour},
		{503, http.Header{"Retry-After": {"2"}}, 2 * time.Second},
		{503, http.Header{"Retry-After-Ms": {"250"}}, 250 * time.Millisecond},
		{400, http.Header{"Retry-After": {"2"}}, 0},
		{429, http.Header{"Retry-After": {"-1"}}, 0},
	}
	for _, cs := range cases {
		s.Script(fakellm.Step{Status: cs.status, Header: cs.h, Body: `{}`})
		_, err := c.ListModels(context.Background(), tg)
		if e := asError(t, err); e.RetryAfter != cs.want {
			t.Errorf("%d %v: %v want %v", cs.status, cs.h, e.RetryAfter, cs.want)
		}
	}
}

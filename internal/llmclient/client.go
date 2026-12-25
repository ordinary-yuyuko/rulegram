package llmclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	ModeStructured = "structured"
	ModeTool       = "tool"

	OutcomeOK       = "ok"
	OutcomeCanceled = "canceled"

	AnthropicVersion = "2026-10-21"
	DefaultTimeout   = 30 * time.Second
	maxResponseBytes = 8 << 20
)

type Options struct {
	Transport http.RoundTripper
	Timeout   time.Duration
	Version   string
	Clock     func() time.Time
}

type Client struct {
	hc      *http.Client
	timeout time.Duration
	version string
	clock   func() time.Time
	proxied proxiedClient
}

func New(o Options) *Client {
	tr := o.Transport
	if tr == nil {
		tr = http.DefaultTransport.(*http.Transport).Clone()
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Clock == nil {
		o.Clock = time.Now
	}
	return &Client{
		hc: &http.Client{
			Transport:     tr,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		timeout: o.Timeout,
		version: o.Version,
		clock:   o.Clock,
	}
}

type Target struct {
	Protocol string
	BaseURL  string
	Key      string
	Timeout  time.Duration
	Gate     Gate
	// nil turns 程序身份 off: no User-Agent for any protocol. Referer and Title only go to OpenRouter.
	Identity *Identity
	// http, https, socks5 or socks5h; nil means the Client's own transport and its environment proxy.
	Proxy *url.URL
}

type Identity struct {
	Referer string
	Title   string
}

type Gate func(ctx context.Context) (release func(), err error)

type RequestRecord struct {
	Mode              string
	Waited            time.Duration
	At                time.Time
	Duration          time.Duration
	Status            int
	ResponseModel     string
	InputTokens       *int64
	OutputTokens      *int64
	CacheTokens       *int64
	Outcome           string
	Response          json.RawMessage
	ResponseTruncated bool
}

type rawResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

type ModelList struct {
	Models   []string
	Status   int
	Duration time.Duration
}

type DecisionRequest struct {
	ModelID   string
	Params    json.RawMessage
	Content   json.RawMessage
	Questions []Question
	ToolMode  bool
	Images    []Image
}

type Image struct {
	Ref string
	PNG []byte
}

const jevImagesHeader = "TypeSafe-Danger-Zone-Images"

// Without images, content stays a plain string and there is no assets key or images header:
// otherwise the body changes even with all four material options off, breaking "materials byte-identical".
// Image bytes never go into logs or RequestRecord.
func imageHeader(req DecisionRequest, protocol string) http.Header {
	if len(req.Images) == 0 || protocol != ProtocolJev {
		return nil
	}
	return http.Header{jevImagesHeader: {"true"}}
}

func userContent(req DecisionRequest, text string, image func(Image) map[string]any) any {
	if len(req.Images) == 0 {
		return text
	}
	blocks := make([]map[string]any, 0, 2*len(req.Images)+1)
	for _, img := range req.Images {
		blocks = append(blocks, map[string]any{"type": "text", "text": img.Ref}, image(img))
	}
	return append(blocks, map[string]any{"type": "text", "text": text})
}

type DecisionResult struct {
	Answers           map[string]Answer
	Model             string
	InputTokens       *int64
	OutputTokens      *int64
	CacheTokens       *int64
	Records           []RequestRecord
	Response          json.RawMessage
	ResponseTruncated bool
	SwitchedToTool    bool
	ToolAlsoFailed    bool
}

type decoded struct {
	answers        map[string]Answer
	model          string
	in, out, cache *int64
}

func ValidContent(c json.RawMessage) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(c, &m) != nil {
		return false
	}
	return len(m) > 0
}

func contentText(c json.RawMessage) (string, error) {
	var b bytes.Buffer
	if err := json.Compact(&b, c); err != nil {
		return "", err
	}
	return b.String(), nil
}

var ErrUnknownProtocol = errors.New("upstream: unknown protocol")

func (c *Client) do(ctx context.Context, t Target, method, path string, header http.Header, body []byte) (*rawResponse, RequestRecord, bool, error) {
	// The gate comes before rec.At and the timeout: moved after them, time spent waiting for the gate
	// would count against the request's timeout and the usage record's duration.
	var waited time.Duration
	if t.Gate != nil {
		gateStart := time.Now()
		release, err := t.Gate(ctx)
		if err != nil {
			return nil, RequestRecord{}, false, err
		}
		defer release()
		waited = time.Since(gateStart)
	}
	raw, rec, err := c.send(ctx, t, method, path, header, body)
	rec.Waited = waited
	return raw, rec, true, err
}

func (c *Client) send(ctx context.Context, t Target, method, path string, header http.Header, body []byte) (*rawResponse, RequestRecord, error) {
	rec := RequestRecord{At: c.clock()}
	start := time.Now()
	finish := func(outcome string) { rec.Outcome = outcome; rec.Duration = time.Since(start) }

	// Each request gets its own deadline derived from ctx instead of http.Client.Timeout: only then can we
	// tell our deadline (timeout_network, TimedOut) from the caller's (ctx.Err() as is, recorded as
	// canceled), and the second request after switching 作答方式 still gets a full timeout. The length is
	// the target's own timeout when it sets one (each LLM上游 has its own), else the Client's.
	timeout := c.timeout
	if t.Timeout > 0 {
		timeout = t.Timeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, t.BaseURL+path, rd)
	if err != nil {
		finish(KindTimeoutNetwork)
		return nil, rec, &Error{Kind: KindTimeoutNetwork}
	}
	if t.Key != "" {
		req.Header.Set("Authorization", "Bearer "+t.Key)
	}
	req.Header.Set("Accept", "application/json")
	if t.Identity != nil {
		req.Header.Set("User-Agent", "madoumaki/"+c.version)
		if isOpenRouter(t.Protocol) {
			req.Header.Set("HTTP-Referer", t.Identity.Referer)
			req.Header.Set("X-OpenRouter-Title", t.Identity.Title)
		}
	} else {
		// An empty value, not a missing header: net/http fills a missing User-Agent with Go-http-client/1.1.
		req.Header.Set("User-Agent", "")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if t.Protocol == ProtocolAnthropic {
		req.Header.Set("anthropic-version", AnthropicVersion)
	}
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	resp, err := c.httpClient(t.Proxy).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			finish(OutcomeCanceled)
			return nil, rec, ctx.Err()
		}
		finish(KindTimeoutNetwork)
		return nil, rec, &Error{Kind: KindTimeoutNetwork, TimedOut: reqCtx.Err() != nil}
	}
	defer resp.Body.Close()
	rec.Status = resp.StatusCode
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	rec.Response, rec.ResponseTruncated = storedResponse(data, t.Key)
	if readErr != nil && ctx.Err() != nil {
		finish(OutcomeCanceled)
		return nil, rec, ctx.Err()
	}
	if kind, bad := classifyStatus(resp.StatusCode); bad {
		e := &Error{Kind: kind, Status: resp.StatusCode, Snippet: snippet(data, t.Key)}
		if kind == KindRateLimited || kind == KindUpstreamError {
			e.RetryAfter = retryAfter(resp.Header, c.clock())
		}
		finish(kind)
		return nil, rec, e
	}
	if readErr != nil {
		finish(KindTimeoutNetwork)
		return nil, rec, &Error{Kind: KindTimeoutNetwork, Status: resp.StatusCode, TimedOut: reqCtx.Err() != nil}
	}
	if len(data) > maxResponseBytes {
		finish(KindUnparseable)
		return nil, rec, &Error{Kind: KindUnparseable, Status: resp.StatusCode, Reason: ReasonTooLarge}
	}
	finish(OutcomeOK)
	return &rawResponse{Status: resp.StatusCode, Header: resp.Header, Body: data}, rec, nil
}

func modelsPath(protocol string) (string, bool) {
	switch protocol {
	case ProtocolJev:
		return "/v1/models", true
	case ProtocolOpenAI:
		return "/models", true
	case ProtocolAnthropic:
		return "/v1/models?limit=1000", true
	case ProtocolOpenRouterLLM:
		return "/models", true
	case ProtocolOpenRouterDecisions:
		return "/models?output_modalities=decisions", true
	}
	return "", false
}

func HasKeyEndpoint(protocol string) bool { return isOpenRouter(protocol) }

// OpenRouter's model list does not check the key, so a test connection would pass with a wrong one.
func (c *Client) VerifyKey(ctx context.Context, t Target) (ModelList, error) {
	if !HasKeyEndpoint(t.Protocol) {
		return ModelList{}, ErrUnknownProtocol
	}
	_, rec, _, err := c.do(ctx, t, http.MethodGet, "/key", nil, nil)
	return ModelList{Status: rec.Status, Duration: rec.Duration}, err
}

func (c *Client) ListModels(ctx context.Context, t Target) (ModelList, error) {
	path, ok := modelsPath(t.Protocol)
	if !ok {
		return ModelList{}, ErrUnknownProtocol
	}
	raw, rec, _, err := c.do(ctx, t, http.MethodGet, path, nil, nil)
	ml := ModelList{Status: rec.Status, Duration: rec.Duration}
	if err != nil {
		return ml, err
	}
	ids, reason := parseModelList(t.Protocol, raw.Body)
	if reason != "" {
		return ml, &Error{Kind: KindUnparseable, Status: raw.Status, Reason: reason}
	}
	seen := map[string]bool{}
	ml.Models = []string{}
	for _, id := range ids {
		if ValidModelID(id) && !seen[id] {
			seen[id] = true
			ml.Models = append(ml.Models, id)
		}
	}
	return ml, nil
}

func parseModelList(protocol string, body []byte) ([]string, string) {
	if !json.Valid(body) {
		return nil, ReasonNotJSON
	}
	var doc struct {
		Models *[]struct {
			Name json.RawMessage `json:"name"`
		} `json:"models"`
		Data *[]struct {
			ID json.RawMessage `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil, ReasonWrongShape
	}
	var ids []string
	add := func(raw json.RawMessage) {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			ids = append(ids, s)
		}
	}
	if protocol == ProtocolJev {
		if doc.Models == nil {
			return nil, ReasonWrongShape
		}
		for _, m := range *doc.Models {
			add(m.Name)
		}
		return ids, ""
	}
	if doc.Data == nil {
		return nil, ReasonWrongShape
	}
	for _, m := range *doc.Data {
		add(m.ID)
	}
	return ids, ""
}

func (c *Client) Decide(ctx context.Context, t Target, req DecisionRequest) (DecisionResult, error) {
	var res DecisionResult
	if err := ValidateQuestions(req.Questions); err != nil {
		return res, err
	}
	switch wireOf(t.Protocol) {
	case ProtocolJev:
		return c.finishDecision(res, c.attempt(ctx, t, req, ""))
	case ProtocolOpenAI, ProtocolAnthropic:
	default:
		return res, ErrUnknownProtocol
	}
	if req.ToolMode {
		a := c.attempt(ctx, t, req, ModeTool)
		if switchable(a.err) {
			res.ToolAlsoFailed = true
		}
		return c.finishDecision(res, a)
	}
	first := c.attempt(ctx, t, req, ModeStructured)
	if !switchable(first.err) {
		return c.finishDecision(res, first)
	}
	if first.sent {
		res.Records = append(res.Records, first.rec)
	}
	if ctx.Err() != nil {
		res.lastResponse()
		return res, ctx.Err()
	}
	second := c.attempt(ctx, t, req, ModeTool)
	if second.err == nil {
		res.SwitchedToTool = true
	}
	return c.finishDecision(res, second)
}

type attemptResult struct {
	dec  decoded
	rec  RequestRecord
	sent bool
	err  error
}

func (c *Client) finishDecision(res DecisionResult, a attemptResult) (DecisionResult, error) {
	if a.sent {
		res.Records = append(res.Records, a.rec)
	}
	res.lastResponse()
	if a.err != nil {
		return res, a.err
	}
	res.Answers = a.dec.answers
	res.Model = a.dec.model
	res.InputTokens = a.dec.in
	res.OutputTokens = a.dec.out
	res.CacheTokens = a.dec.cache
	return res, nil
}

func switchable(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Kind == KindUnparseable || (e.Kind == KindBadRequest && (e.Status == 400 || e.Status == 422))
}

func (c *Client) attempt(ctx context.Context, t Target, req DecisionRequest, mode string) attemptResult {
	var (
		path  string
		body  []byte
		err   error
		parse func([]byte) (decoded, string)
	)
	structured := mode == ModeStructured
	switch wireOf(t.Protocol) {
	case ProtocolJev:
		path = jevDecidePath
		if t.Protocol == ProtocolOpenRouterDecisions {
			path = openrouterDecidePath
		}
		body, err = jevBody(req)
		parse = func(b []byte) (decoded, string) { return jevParse(b, req.Questions) }
	case ProtocolOpenAI:
		path = openaiDecidePath
		body, err = openaiBody(req, structured)
		parse = func(b []byte) (decoded, string) { return openaiParse(b, req.Questions, structured) }
	case ProtocolAnthropic:
		path = anthropicDecidePath
		body, err = anthropicBody(req, structured)
		parse = func(b []byte) (decoded, string) { return anthropicParse(b, req.Questions, structured) }
	}
	if err != nil {
		return attemptResult{err: err}
	}
	raw, rec, sent, err := c.do(ctx, t, http.MethodPost, path, imageHeader(req, t.Protocol), body)
	rec.Mode = mode
	if err != nil {
		return attemptResult{rec: rec, sent: sent, err: err}
	}
	dec, reason := parse(raw.Body)
	rec.ResponseModel, rec.InputTokens, rec.OutputTokens, rec.CacheTokens = dec.model, dec.in, dec.out, dec.cache
	if reason != "" {
		rec.Outcome = KindUnparseable
		return attemptResult{rec: rec, sent: true, err: &Error{Kind: KindUnparseable, Status: raw.Status, Reason: reason}}
	}
	return attemptResult{dec: dec, rec: rec, sent: true}
}

func decodeAnswerObject(raw []byte) (map[string]json.RawMessage, bool) {
	return decodeObject(bytes.TrimSpace(raw))
}

func marshalNoHTML(v any) json.RawMessage {
	b, err := encodeNoHTML(v)
	if err != nil {
		panic(err)
	}
	return b
}

func (r *DecisionResult) lastResponse() {
	for i := len(r.Records) - 1; i >= 0; i-- {
		if r.Records[i].Response != nil {
			r.Response, r.ResponseTruncated = r.Records[i].Response, r.Records[i].ResponseTruncated
			return
		}
	}
}

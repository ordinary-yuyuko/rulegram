//go:build integration

package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

const rcCooldown = 300 * time.Millisecond

type rcEnv struct {
	*testutil.AppEnv

	up, other *fakellm.Server
	closed    string
	root      *http.Client
}

type rcPreset struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
	ModelID     string `json:"model_id"`
	ExtraParams string `json:"extra_params"`
}

type rcLLMUpstream struct {
	ID          int64        `json:"id"`
	Name        string       `json:"name"`
	Protocol    string       `json:"protocol"`
	BaseURL     string       `json:"base_url"`
	Enabled     bool         `json:"enabled"`
	HasKey      bool         `json:"has_key"`
	KeyLast4    *string      `json:"key_last4"`
	PresetCount int          `json:"preset_count"`
	UpdatedBy   *addedByJSON `json:"updated_by"`
	Presets     []rcPreset   `json:"presets"`
	Retry       *rcRetry     `json:"retry"`
	Effective   *rcRetry     `json:"effective"`
	Warnings    []string     `json:"warnings"`
	Limits      *rcLimits    `json:"limits"`
	Quota       *rcQuota     `json:"quota"`
}

type rcQuota struct {
	Unit   *string `json:"unit"`
	Period *string `json:"period"`
	Limit  *int64  `json:"limit"`

	InputTokens  *int64 `json:"input_tokens"`
	OutputTokens *int64 `json:"output_tokens"`
	CacheTokens  *int64 `json:"cache_tokens"`
}

func rcTok(period string, in, out, cache int64) map[string]any {
	return map[string]any{"unit": "tokens", "period": period, "limit": nil, "input_tokens": in, "output_tokens": out, "cache_tokens": cache}
}

// A positive tokens limit becomes the same limit on input and output tokens with cache unlimited.
func rcQ(unit, period, limit any) map[string]any {
	q := map[string]any{"unit": unit, "period": period, "limit": limit, "input_tokens": nil, "output_tokens": nil, "cache_tokens": nil}
	if n, ok := limit.(int); ok && unit == "tokens" && n > 0 {
		q["limit"], q["input_tokens"], q["output_tokens"], q["cache_tokens"] = nil, n, n, -1
	}
	return q
}

func (q *rcQuota) String() string {
	if q == nil {
		return "<nil>"
	}
	f := func(p *string) string {
		if p == nil {
			return "null"
		}
		return *p
	}
	l := "null"
	if q.Limit != nil {
		l = strconv.FormatInt(*q.Limit, 10)
	}
	return f(q.Unit) + "/" + f(q.Period) + "/" + l
}

type rcGroupQuota struct {
	GroupID    int64        `json:"group_id"`
	GroupTitle string       `json:"group_title"`
	Quota      *rcQuota     `json:"quota"`
	UpdatedBy  *addedByJSON `json:"updated_by"`
	UpdatedAt  time.Time    `json:"updated_at"`
}

func (e *rcEnv) mkGroup(t *testing.T, chat int64, title string) int64 {
	t.Helper()
	now := time.Now()
	g := store.Group{ChatID: chat, Title: title, Type: "supergroup", BotStatus: "member", JoinedAt: now, CreatedAt: now, UpdatedAt: now}
	if err := e.DB.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return g.ID
}

type rcLimits struct {
	MaxConcurrency *int `json:"max_concurrency"`
	PerMinute      *int `json:"per_minute"`
}

func rcL(conc, perMin any) map[string]any {
	return map[string]any{"max_concurrency": conc, "per_minute": perMin}
}

func (l *rcLimits) String() string {
	if l == nil {
		return "<nil>"
	}
	f := func(p *int) string {
		if p == nil {
			return "null"
		}
		return strconv.Itoa(*p)
	}
	return f(l.MaxConcurrency) + "/" + f(l.PerMinute)
}

type rcRetry struct {
	TimeoutMS      *int64 `json:"timeout_ms"`
	MaxRetries     *int   `json:"max_retries"`
	RetryBackoffMS *int64 `json:"retry_backoff_ms"`
}

func rcR(timeout, retries, backoff any) map[string]any {
	return map[string]any{"timeout_ms": timeout, "max_retries": retries, "retry_backoff_ms": backoff}
}

func (r *rcRetry) String() string {
	if r == nil {
		return "<nil>"
	}
	f := func(p any) string {
		switch v := p.(type) {
		case *int64:
			if v != nil {
				return strconv.FormatInt(*v, 10)
			}
		case *int:
			if v != nil {
				return strconv.Itoa(*v)
			}
		}
		return "null"
	}
	return f(r.TimeoutMS) + "/" + f(r.MaxRetries) + "/" + f(r.RetryBackoffMS)
}

type rcTemplate struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	BaseURL    string `json:"base_url"`
	Enabled    bool   `json:"enabled"`
	GroupCount int    `json:"group_count"`
}

type rcTest struct {
	Result         string   `json:"result"`
	DurationMs     *int64   `json:"duration_ms"`
	UpstreamStatus *int     `json:"upstream_status"`
	Models         []string `json:"models"`
	TimedOut       bool     `json:"timed_out"`
	RetryAfter     int      `json:"retry_after_seconds"`
}

type rcProblem struct {
	Errors []struct {
		Location string `json:"location"`
		Message  string `json:"message"`
	} `json:"errors"`
}

type rcResp struct {
	code   int
	reason string
	body   []byte
}

var llmUpstreamRejections = map[string]bool{
	"invalid_input": true, "name_taken": true, "key_will_be_cleared": true, "template_in_use": true,
	"limit_reached": true, "template_disabled": true, "in_use": true,
}

func startRootLLMUpstreams(t *testing.T) *rcEnv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	e := &rcEnv{up: fakellm.New(t), other: fakellm.New(t), closed: closed}
	e.AppEnv = testutil.StartApp(t, testutil.AppOptions{
		LLM:              e.up,
		ExtraLLMHosts:    []string{e.other.Host(), closed},
		Configure:        func(c *config.Config) { c.LLM.Timeout = time.Second },
		TuneLLMUpstreams: func(o *llmupstreams.Options) { o.TestCooldown = rcCooldown },
	})
	e.root = browserFor(t, e.AppEnv, rootID)
	return e
}

// call checks the X-Madoumaki-Reason contract on every response: only a 409/422 llmupstreams rejection carries
// it, and then its value is one of the documented codes.
func (e *rcEnv) call(t *testing.T, c *http.Client, method, path string, body any) rcResp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.BaseURL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	r := rcResp{code: resp.StatusCode, reason: resp.Header.Get("X-Madoumaki-Reason"), body: out}
	if r.reason != "" && ((r.code != 409 && r.code != 422) || !llmUpstreamRejections[r.reason]) {
		t.Errorf("%s %s: status %d with X-Madoumaki-Reason %q", method, path, r.code, r.reason)
	}
	return r
}

func (e *rcEnv) want(t *testing.T, what string, r rcResp, code int, reason string, into any) {
	t.Helper()
	if r.code != code || r.reason != reason {
		t.Fatalf("%s: status %d reason %q, want %d %q; body %s", what, r.code, r.reason, code, reason, r.body)
	}
	if into != nil {
		mustJSON(t, r.body, into)
	}
}

func (e *rcEnv) createLLMUpstream(t *testing.T, name, protocol, baseURL, key string) rcLLMUpstream {
	t.Helper()
	body := map[string]any{"name": name, "protocol": protocol, "base_url": baseURL}
	if key != "" {
		body["key"] = key
	}
	var ch rcLLMUpstream
	e.want(t, "createLLMUpstream "+name, e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", body), 201, "", &ch)
	return ch
}

func (e *rcEnv) getLLMUpstream(t *testing.T, id int64) rcLLMUpstream {
	t.Helper()
	var ch rcLLMUpstream
	e.want(t, "getLLMUpstream", e.call(t, e.root, http.MethodGet, fmt.Sprintf("/api/root/llm-upstreams/%d", id), nil), 200, "", &ch)
	return ch
}

func (e *rcEnv) patchLLMUpstream(t *testing.T, id int64, body any) rcResp {
	t.Helper()
	return e.call(t, e.root, http.MethodPatch, fmt.Sprintf("/api/root/llm-upstreams/%d", id), body)
}

func (e *rcEnv) createTemplate(t *testing.T, name, protocol, baseURL string) rcTemplate {
	t.Helper()
	var tp rcTemplate
	e.want(t, "createLLMUpstreamTemplate "+name, e.call(t, e.root, http.MethodPost, "/api/root/llm-upstream-templates",
		map[string]any{"name": name, "protocol": protocol, "base_url": baseURL}), 201, "", &tp)
	return tp
}

func (e *rcEnv) testOnce(t *testing.T, path string) rcTest {
	t.Helper()
	var res rcTest
	e.want(t, "test "+path, e.call(t, e.root, http.MethodPost, path, nil), 200, "", &res)
	return res
}

// test retries while the per-object cooldown from an earlier test of the same object is still running;
// a cooldown answer never reaches the upstream.
func (e *rcEnv) test(t *testing.T, path string) rcTest {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		res := e.testOnce(t, path)
		if res.Result != "cooldown" {
			return res
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s still in cooldown", path)
		}
		<-time.After(rcCooldown / 5)
	}
}

func chTest(id int64) string { return fmt.Sprintf("/api/root/llm-upstreams/%d/test", id) }

func (e *rcEnv) lastRequest(t *testing.T, s *fakellm.Server) fakellm.Request {
	t.Helper()
	rs := s.Requests()
	if len(rs) == 0 {
		t.Fatal("upstream got no request")
	}
	return rs[len(rs)-1]
}

func (e *rcEnv) createPreset(t *testing.T, chID int64, display, model, extra string) rcResp {
	t.Helper()
	body := map[string]any{"display_name": display, "model_id": model}
	if extra != "" {
		body["extra_params"] = extra
	}
	return e.call(t, e.root, http.MethodPost, fmt.Sprintf("/api/root/llm-upstreams/%d/presets", chID), body)
}

func wantFieldError(t *testing.T, r rcResp, location, message string) {
	t.Helper()
	var p rcProblem
	mustJSON(t, r.body, &p)
	for _, it := range p.Errors {
		if it.Location == location && it.Message == message {
			return
		}
	}
	t.Fatalf("errors %+v lack {%s %s}", p.Errors, location, message)
}

func TestRootLLMUpstreams(t *testing.T) {
	e := startRootLLMUpstreams(t)
	const wrongKey = "sk-wrong-key-000000000"

	t.Run("AS1 jev LLM上游测试连接列出模型，勾选两个建成预设", func(t *testing.T) {
		e.up.SetModels(fakellm.ProtocolJev, []string{"jev-a", "jev-b", "jev-c"})
		ch := e.createLLMUpstream(t, "Jev", fakellm.ProtocolJev, e.up.JevURL(), fakellm.Key)
		res := e.test(t, chTest(ch.ID))
		if res.Result != "ok" || res.DurationMs == nil || res.UpstreamStatus == nil || *res.UpstreamStatus != 200 ||
			strings.Join(res.Models, ",") != "jev-a,jev-b,jev-c" {
			t.Fatalf("test = %+v", res)
		}
		for _, m := range res.Models[:2] {
			e.want(t, "preset "+m, e.createPreset(t, ch.ID, m, m, ""), 201, "", nil)
		}
		got := e.getLLMUpstream(t, ch.ID)
		if len(got.Presets) != 2 || got.PresetCount != 2 || got.Presets[0].ModelID != "jev-a" || got.Presets[1].DisplayName != "jev-b" {
			t.Fatalf("LLM upstream = %+v", got)
		}
	})

	t.Run("AS2 openai/anthropic 错钥 invalid_key，对钥成功，Bearer 和 anthropic-version", func(t *testing.T) {
		for _, c := range []struct{ proto, url string }{
			{fakellm.ProtocolOpenAI, e.up.OpenAIURL()},
			{fakellm.ProtocolAnthropic, e.up.AnthropicURL()},
			{fakellm.ProtocolOpenRouterLLM, e.up.OpenRouterURL()},
			{fakellm.ProtocolOpenRouterDecisions, e.up.OpenRouterURL()},
		} {
			ch := e.createLLMUpstream(t, "AS2 "+c.proto, c.proto, c.url, wrongKey)
			if res := e.test(t, chTest(ch.ID)); res.Result != "invalid_key" {
				t.Fatalf("%s wrong key: %+v", c.proto, res)
			}
			e.want(t, "patch key", e.patchLLMUpstream(t, ch.ID, map[string]any{"key": fakellm.Key}), 200, "", nil)
			if res := e.test(t, chTest(ch.ID)); res.Result != "ok" || len(res.Models) == 0 {
				t.Fatalf("%s right key: %+v", c.proto, res)
			}
			req := e.lastRequest(t, e.up)
			if req.Header.Get("Authorization") != "Bearer "+fakellm.Key {
				t.Fatalf("%s: Authorization %q", c.proto, req.Header.Get("Authorization"))
			}
			if v := req.Header.Get("Anthropic-Version"); (c.proto == fakellm.ProtocolAnthropic) != (v != "") {
				t.Fatalf("%s: anthropic-version %q", c.proto, v)
			}
		}
	})

	t.Run("AS3 地址不通 timed_out=false，不响应 timed_out=true", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS3 closed", fakellm.ProtocolOpenAI, "http://"+e.closed+"/v1", fakellm.Key)
		res := e.test(t, chTest(ch.ID))
		if res.Result != "timeout_network" || res.TimedOut || res.UpstreamStatus != nil {
			t.Fatalf("closed port: %+v", res)
		}
		ch = e.createLLMUpstream(t, "AS3 silent", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), fakellm.Key)
		e.up.Script(fakellm.Step{Delay: 10 * time.Second})
		res = e.test(t, chTest(ch.ID))
		if res.Result != "timeout_network" || !res.TimedOut || res.UpstreamStatus != nil {
			t.Fatalf("silent upstream: %+v", res)
		}
	})

	t.Run("AS4 404 no_model_list，之后手动建预设", func(t *testing.T) {
		e.up.SetNoModelList(fakellm.ProtocolOpenAI)
		defer e.up.SetModels(fakellm.ProtocolOpenAI, []string{"gpt-test"})
		ch := e.createLLMUpstream(t, "AS4", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), fakellm.Key)
		if res := e.test(t, chTest(ch.ID)); res.Result != "no_model_list" || res.UpstreamStatus == nil || *res.UpstreamStatus != 404 {
			t.Fatalf("test = %+v", res)
		}
		e.want(t, "manual preset", e.createPreset(t, ch.ID, "Manual", "gpt-manual", ""), 201, "", nil)
	})

	t.Run("AS5 测试只用已保存的值", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS5", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "patch base_url", e.patchLLMUpstream(t, ch.ID, map[string]any{"base_url": e.up.URL + "/saved/v1"}), 200, "", nil)
		e.test(t, chTest(ch.ID))
		if p := e.lastRequest(t, e.up).Path; p != "/saved/v1/models" {
			t.Fatalf("upstream path %q", p)
		}
	})

	t.Run("AS6 无平台密钥的LLM上游和模板 reachable，不带 Authorization", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS6", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		if res := e.test(t, chTest(ch.ID)); res.Result != "reachable" {
			t.Fatalf("LLM upstream: %+v", res)
		}
		if a := e.lastRequest(t, e.up).Header.Get("Authorization"); a != "" {
			t.Fatalf("LLM upstream test sent Authorization %q", a)
		}
		tp := e.createTemplate(t, "AS6 tpl", fakellm.ProtocolAnthropic, e.up.AnthropicURL())
		if res := e.test(t, fmt.Sprintf("/api/root/llm-upstream-templates/%d/test", tp.ID)); res.Result != "reachable" {
			t.Fatalf("template: %+v", res)
		}
		if a := e.lastRequest(t, e.up).Header.Get("Authorization"); a != "" {
			t.Fatalf("template test sent Authorization %q", a)
		}
	})

	t.Run("AS7 重名 409 name_taken", func(t *testing.T) {
		e.createLLMUpstream(t, "AS7", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "dup LLM upstream", e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams",
			map[string]any{"name": "AS7", "protocol": fakellm.ProtocolJev, "base_url": e.up.JevURL()}), 409, "name_taken", nil)
		e.createTemplate(t, "AS7 tpl", fakellm.ProtocolOpenAI, e.up.OpenAIURL())
		e.want(t, "dup template", e.call(t, e.root, http.MethodPost, "/api/root/llm-upstream-templates",
			map[string]any{"name": "AS7 tpl", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL()}), 409, "name_taken", nil)
	})

	t.Run("AS8 PATCH 带 protocol 422", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS8", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "patch protocol", e.patchLLMUpstream(t, ch.ID, map[string]any{"protocol": fakellm.ProtocolAnthropic}), 422, "", nil)
		if got := e.getLLMUpstream(t, ch.ID); got.Protocol != fakellm.ProtocolOpenAI {
			t.Fatalf("protocol changed to %q", got.Protocol)
		}
	})

	t.Run("AS9 只返回 key_last4，库里无明文，覆盖后掩码变化，删除后 has_key=false", func(t *testing.T) {
		const k1, k2 = "sk-plaintext-AS9-aaaa1111", "sk-plaintext-AS9-bbbb2222"
		r := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams",
			map[string]any{"name": "AS9", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL(), "key": k1})
		var ch rcLLMUpstream
		e.want(t, "create", r, 201, "", &ch)
		if bytes.Contains(r.body, []byte(k1)) || !ch.HasKey || ch.KeyLast4 == nil || *ch.KeyLast4 != "1111" {
			t.Fatalf("create response %s", r.body)
		}
		var row store.LLMUpstream
		if err := e.DB.First(&row, ch.ID).Error; err != nil {
			t.Fatal(err)
		}
		if len(row.KeyCiphertext) == 0 || bytes.Contains(row.KeyCiphertext, []byte(k1)) || bytes.Contains(row.KeyCiphertext, []byte("aaaa1111")) {
			t.Fatalf("ciphertext holds plaintext")
		}
		var hits int64
		if err := e.DB.Model(&store.LLMUpstream{}).Where("name LIKE ? OR base_url LIKE ? OR key_last4 LIKE ?", "%aaaa%", "%aaaa%", "%aaaa%").Count(&hits).Error; err != nil || hits != 0 {
			t.Fatalf("plaintext search: %d %v", hits, err)
		}
		r = e.patchLLMUpstream(t, ch.ID, map[string]any{"key": k2})
		e.want(t, "overwrite", r, 200, "", &ch)
		if bytes.Contains(r.body, []byte(k2)) || ch.KeyLast4 == nil || *ch.KeyLast4 != "2222" {
			t.Fatalf("overwrite response %s", r.body)
		}
		e.want(t, "deleteLLMUpstreamKey", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/llm-upstreams/%d/key", ch.ID), nil), 204, "", nil)
		if got := e.getLLMUpstream(t, ch.ID); got.HasKey || got.KeyLast4 != nil {
			t.Fatalf("after delete: %+v", got)
		}
		e.want(t, "deleteLLMUpstreamKey again", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/llm-upstreams/%d/key", ch.ID), nil), 204, "", nil)
	})

	t.Run("AS10 改主机需确认并清空密钥，新主机收不到旧密钥；只改路径密钥不动", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS10", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), fakellm.Key)
		var before store.LLMUpstream
		e.DB.First(&before, ch.ID)
		e.want(t, "unconfirmed", e.patchLLMUpstream(t, ch.ID, map[string]any{"base_url": e.other.OpenAIURL(), "name": "AS10 renamed"}), 409, "key_will_be_cleared", nil)
		var after store.LLMUpstream
		e.DB.First(&after, ch.ID)
		if after.BaseURL != before.BaseURL || after.Name != before.Name || !bytes.Equal(after.KeyCiphertext, before.KeyCiphertext) || after.Rev != before.Rev {
			t.Fatalf("row changed: %+v -> %+v", before, after)
		}
		var got rcLLMUpstream
		e.want(t, "confirmed", e.patchLLMUpstream(t, ch.ID, map[string]any{"base_url": e.other.OpenAIURL(), "confirm_clear_key": true}), 200, "", &got)
		if got.HasKey || got.BaseURL != e.other.OpenAIURL() {
			t.Fatalf("after confirm: %+v", got)
		}
		e.DB.First(&after, ch.ID)
		if len(after.KeyCiphertext) != 0 || after.KeyLast4 != nil {
			t.Fatalf("key not cleared in db")
		}
		if res := e.test(t, chTest(ch.ID)); res.Result != "reachable" {
			t.Fatalf("test on new host: %+v", res)
		}
		for _, r := range e.other.Requests() {
			if a := r.Header.Get("Authorization"); a != "" {
				t.Fatalf("new host got Authorization %q", a)
			}
		}

		ch = e.createLLMUpstream(t, "AS10 path", fakellm.ProtocolOpenAI, e.up.URL+"/openai", fakellm.Key)
		e.want(t, "path only", e.patchLLMUpstream(t, ch.ID, map[string]any{"base_url": e.up.OpenAIURL()}), 200, "", &got)
		if !got.HasKey || got.BaseURL != e.up.OpenAIURL() {
			t.Fatalf("path change: %+v", got)
		}
	})

	t.Run("AS11 带参数的预设成功，受保护字段 422 并指出字段", func(t *testing.T) {
		oa := e.createLLMUpstream(t, "AS11 openai", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		an := e.createLLMUpstream(t, "AS11 anthropic", fakellm.ProtocolAnthropic, e.up.AnthropicURL(), "")
		var p rcPreset
		e.want(t, "with params", e.createPreset(t, oa.ID, "low", "gpt-test", `{"reasoning_effort": "low"}`), 201, "", &p)
		if p.ExtraParams != `{"reasoning_effort":"low"}` {
			t.Fatalf("extra_params %q", p.ExtraParams)
		}
		for i, c := range []struct {
			ch         int64
			extra, loc string
		}{
			{oa.ID, `{"model":"x"}`, "body.extra_params.model"},
			{oa.ID, `{"tools":[]}`, "body.extra_params.tools"},
			{oa.ID, `{"stream":true}`, "body.extra_params.stream"},
			{an.ID, `{"output_config":{"format":{}}}`, "body.extra_params.output_config.format"},
		} {
			r := e.createPreset(t, c.ch, fmt.Sprintf("bad %d", i), "m", c.extra)
			e.want(t, c.extra, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.loc, "protected_field")
		}
		e.want(t, "output_config.effort", e.createPreset(t, an.ID, "effort", "claude-test", `{"output_config":{"effort":"low"}}`), 201, "", nil)
	})

	t.Run("AS12 jev 预设带参数 422 not_supported", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS12", fakellm.ProtocolJev, e.up.JevURL(), "")
		r := e.createPreset(t, ch.ID, "p", "jev-latest", `{"temperature":0}`)
		e.want(t, "jev params", r, 422, "invalid_input", nil)
		wantFieldError(t, r, "body.extra_params", "not_supported")
		e.want(t, "jev plain", e.createPreset(t, ch.ID, "p", "jev-latest", ""), 201, "", nil)
	})

	t.Run("AS13 同模型 ID 两个预设成功，显示名重复 409", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS13", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "a", e.createPreset(t, ch.ID, "A", "gpt-test", `{"temperature":0}`), 201, "", nil)
		e.want(t, "b", e.createPreset(t, ch.ID, "B", "gpt-test", `{"temperature":1}`), 201, "", nil)
		e.want(t, "dup", e.createPreset(t, ch.ID, "A", "other", ""), 409, "name_taken", nil)
	})

	t.Run("AS14 停用/启用后预设和密钥都在", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS14", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), fakellm.Key)
		e.want(t, "preset", e.createPreset(t, ch.ID, "P", "gpt-test", ""), 201, "", nil)
		var got rcLLMUpstream
		e.want(t, "disable", e.patchLLMUpstream(t, ch.ID, map[string]any{"enabled": false}), 200, "", &got)
		if got.Enabled || !got.HasKey || got.PresetCount != 1 {
			t.Fatalf("disabled: %+v", got)
		}
		e.want(t, "enable", e.patchLLMUpstream(t, ch.ID, map[string]any{"enabled": true}), 200, "", &got)
		if got = e.getLLMUpstream(t, ch.ID); !got.Enabled || !got.HasKey || len(got.Presets) != 1 {
			t.Fatalf("re-enabled: %+v", got)
		}
	})

	var tpl rcTemplate
	t.Run("AS15 新建模板", func(t *testing.T) {
		tpl = e.createTemplate(t, "AS15", fakellm.ProtocolOpenAI, e.up.OpenAIURL())
		if !tpl.Enabled || tpl.GroupCount != 0 || tpl.BaseURL != e.up.OpenAIURL() {
			t.Fatalf("template = %+v", tpl)
		}
		var list struct{ Items []rcTemplate }
		e.want(t, "list", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstream-templates", nil), 200, "", &list)
		found := false
		for _, it := range list.Items {
			found = found || it.ID == tpl.ID
		}
		if !found {
			t.Fatal("template not listed")
		}
	})

	t.Run("AS16 模板不能改协议和 base_url，能改名和停用", func(t *testing.T) {
		path := fmt.Sprintf("/api/root/llm-upstream-templates/%d", tpl.ID)
		e.want(t, "patch base_url", e.call(t, e.root, http.MethodPatch, path, map[string]any{"base_url": e.other.OpenAIURL()}), 422, "", nil)
		e.want(t, "patch protocol", e.call(t, e.root, http.MethodPatch, path, map[string]any{"protocol": fakellm.ProtocolJev}), 422, "", nil)
		var got rcTemplate
		e.want(t, "rename+disable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"name": "AS16", "enabled": false}), 200, "", &got)
		if got.Name != "AS16" || got.Enabled || got.BaseURL != e.up.OpenAIURL() || got.Protocol != fakellm.ProtocolOpenAI {
			t.Fatalf("template = %+v", got)
		}
		e.want(t, "enable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": true}), 200, "", &got)
		if !got.Enabled {
			t.Fatalf("template = %+v", got)
		}
	})

	t.Run("AS17 无群在用删除 204，有群在用 409 template_in_use", func(t *testing.T) {
		free := e.createTemplate(t, "AS17 free", fakellm.ProtocolOpenAI, e.up.OpenAIURL())
		e.want(t, "delete free", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/llm-upstream-templates/%d", free.ID), nil), 204, "", nil)

		used := e.createTemplate(t, "AS17 used", fakellm.ProtocolOpenAI, e.up.OpenAIURL())
		g := store.Group{ChatID: -1004500000017, Title: "AS17", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
		if err := e.DB.Create(&g).Error; err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		gc := store.GroupLLMUpstream{GroupID: g.ID, TemplateID: &used.ID, Name: "ours", KeyCiphertext: []byte{1}, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
		if err := e.DB.Create(&gc).Error; err != nil {
			t.Fatal(err)
		}
		e.want(t, "delete used", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/llm-upstream-templates/%d", used.ID), nil), 409, "template_in_use", nil)
		var n int64
		e.DB.Model(&store.LLMUpstreamTemplate{}).Where("id = ?", used.ID).Count(&n)
		if n != 1 {
			t.Fatal("used template deleted")
		}
		var list struct{ Items []rcTemplate }
		e.want(t, "list", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstream-templates", nil), 200, "", &list)
		for _, it := range list.Items {
			if it.ID == used.ID && it.GroupCount != 1 {
				t.Fatalf("group_count = %d", it.GroupCount)
			}
		}
	})

	t.Run("AS18 停用模板", func(t *testing.T) {
		tp := e.createTemplate(t, "AS18", fakellm.ProtocolOpenAI, e.up.OpenAIURL())
		path := fmt.Sprintf("/api/root/llm-upstream-templates/%d", tp.ID)
		var got rcTemplate
		e.want(t, "disable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": false}), 200, "", &got)
		var row store.LLMUpstreamTemplate
		e.DB.First(&row, tp.ID)
		if got.Enabled || row.Enabled {
			t.Fatalf("still enabled: %+v %+v", got, row)
		}
		e.want(t, "enable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": true}), 200, "", &got)
		if !got.Enabled {
			t.Fatal("not re-enabled")
		}
	})

	t.Run("AS19 改上限后 getLLMUpstreamSettings 返回新值和 updated_by", func(t *testing.T) {
		var s struct {
			Limit     int          `json:"group_llm_upstream_limit"`
			UpdatedBy *addedByJSON `json:"updated_by"`
			UpdatedAt *time.Time   `json:"updated_at"`
		}
		e.want(t, "get default", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstream-settings", nil), 200, "", &s)
		if s.Limit != 10 || s.UpdatedBy != nil || s.UpdatedAt != nil {
			t.Fatalf("default = %+v", s)
		}
		r := e.call(t, e.root, http.MethodPut, "/api/root/llm-upstream-settings", map[string]any{"group_llm_upstream_limit": 1001})
		e.want(t, "out of range", r, 422, "invalid_input", nil)
		wantFieldError(t, r, "body.group_llm_upstream_limit", "out_of_range")
		e.want(t, "set", e.call(t, e.root, http.MethodPut, "/api/root/llm-upstream-settings", map[string]any{"group_llm_upstream_limit": 20}), 200, "", nil)
		e.want(t, "get", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstream-settings", nil), 200, "", &s)
		if s.Limit != 20 || s.UpdatedBy == nil || s.UpdatedBy.TelegramID != rootID || s.UpdatedAt == nil {
			t.Fatalf("after set = %+v", s)
		}
	})

	t.Run("AS20 冷却内第二次 cooldown，上游计数不变", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "AS20", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), fakellm.Key)
		if res := e.testOnce(t, chTest(ch.ID)); res.Result != "ok" {
			t.Fatalf("first: %+v", res)
		}
		n := e.up.Count("/openai/v1/models")
		res := e.testOnce(t, chTest(ch.ID))
		if res.Result != "cooldown" || res.RetryAfter < 1 || res.DurationMs != nil || res.UpstreamStatus != nil {
			t.Fatalf("second: %+v", res)
		}
		if got := e.up.Count("/openai/v1/models"); got != n {
			t.Fatalf("upstream count %d -> %d", n, got)
		}
		if res := e.test(t, chTest(ch.ID)); res.Result != "ok" {
			t.Fatalf("after cooldown: %+v", res)
		}
	})

	t.Run("AS21 非 Root 调全部 17 个接口 404", func(t *testing.T) {
		other := browserFor(t, e.AppEnv, otherID)
		ch := e.createLLMUpstream(t, "AS21", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "")
		var p rcPreset
		e.want(t, "preset", e.createPreset(t, ch.ID, "P", "gpt-test", ""), 201, "", &p)
		tp := e.createTemplate(t, "AS21", fakellm.ProtocolOpenAI, e.up.OpenAIURL())
		c, m, tt := fmt.Sprintf("/api/root/llm-upstreams/%d", ch.ID), fmt.Sprintf("/api/root/llm-upstreams/%d/presets/%d", ch.ID, p.ID), fmt.Sprintf("/api/root/llm-upstream-templates/%d", tp.ID)
		calls := []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/api/root/llm-upstreams", nil},
			{http.MethodPost, "/api/root/llm-upstreams", map[string]any{"name": "x", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL()}},
			{http.MethodGet, c, nil},
			{http.MethodPatch, c, map[string]any{"name": "x"}},
			{http.MethodDelete, c, nil},
			{http.MethodDelete, c + "/key", nil},
			{http.MethodPost, c + "/presets", map[string]any{"display_name": "x", "model_id": "x"}},
			{http.MethodPatch, m, map[string]any{"display_name": "x"}},
			{http.MethodDelete, m, nil},
			{http.MethodPost, c + "/test", nil},
			{http.MethodGet, "/api/root/llm-upstream-templates", nil},
			{http.MethodPost, "/api/root/llm-upstream-templates", map[string]any{"name": "x", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL()}},
			{http.MethodPatch, tt, map[string]any{"name": "x"}},
			{http.MethodDelete, tt, nil},
			{http.MethodPost, tt + "/test", nil},
			{http.MethodGet, "/api/root/llm-upstream-settings", nil},
			{http.MethodPut, "/api/root/llm-upstream-settings", map[string]any{"group_llm_upstream_limit": 5}},
		}
		before := len(e.up.Requests())
		for _, k := range calls {
			e.want(t, k.method+" "+k.path, e.call(t, other, k.method, k.path, k.body), 404, "", nil)
		}
		if len(e.up.Requests()) != before {
			t.Fatal("non-root call reached upstream")
		}
		if got := e.getLLMUpstream(t, ch.ID); got.Name != "AS21" || len(got.Presets) != 1 {
			t.Fatalf("LLM upstream changed: %+v", got)
		}
	})

	t.Run("FR-007 删除平台LLM上游：预设和密钥一起删除，用量记录保留", func(t *testing.T) {
		ch := e.createLLMUpstream(t, "Del", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), fakellm.Key)
		e.want(t, "preset", e.createPreset(t, ch.ID, "P", "gpt-del", ""), 201, "", nil)
		u := store.UsageRecord{At: time.Now().UTC(), GroupID: 1, LLMUpstreamKind: store.LLMUpstreamKindPlatform, LLMUpstreamID: ch.ID,
			RequestedModel: "gpt-del", KeyType: store.LLMUpstreamKindPlatform, Outcome: store.OutcomeOK}
		if err := e.DB.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("/api/root/llm-upstreams/%d", ch.ID)
		sent := len(e.up.Requests())

		e.want(t, "deleteLLMUpstream", e.call(t, e.root, http.MethodDelete, path, nil), 204, "", nil)
		e.want(t, "getLLMUpstream after delete", e.call(t, e.root, http.MethodGet, path, nil), 404, "", nil)
		e.want(t, "deleteLLMUpstream again", e.call(t, e.root, http.MethodDelete, path, nil), 404, "", nil)
		if n := countRows(t, e.AppEnv, &store.LLMUpstream{}, "id = ?", ch.ID); n != 0 {
			t.Fatalf("LLM upstream rows (with key ciphertext) = %d", n)
		}
		if n := countRows(t, e.AppEnv, &store.LLMUpstreamPreset{}, "llm_upstream_id = ?", ch.ID); n != 0 {
			t.Fatalf("preset rows = %d", n)
		}
		if n := countRows(t, e.AppEnv, &store.UsageRecord{}, "id = ?", u.ID); n != 1 {
			t.Fatalf("usage rows = %d", n)
		}
		if len(e.up.Requests()) != sent {
			t.Fatal("delete reached upstream")
		}
		var list struct {
			Items []rcLLMUpstream `json:"items"`
		}
		e.want(t, "listLLMUpstreams", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstreams", nil), 200, "", &list)
		for _, c := range list.Items {
			if c.ID == ch.ID {
				t.Fatalf("deleted LLM upstream still listed: %+v", c)
			}
		}
	})

	t.Run("MS7 重试那一组：整组替换、生效的值、提示、范围", func(t *testing.T) {
		var ch rcLLMUpstream
		e.want(t, "create with retry", e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", map[string]any{
			"name": "MS7R", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL(), "retry": rcR(5000, 0, nil)}), 201, "", &ch)
		if ch.Retry.String() != "5000/0/null" || ch.Effective.String() != "5000/0/1000" || ch.Warnings == nil || len(ch.Warnings) != 0 {
			t.Fatalf("created retry %s effective %s warnings %v", ch.Retry, ch.Effective, ch.Warnings)
		}
		e.want(t, "patch name only", e.patchLLMUpstream(t, ch.ID, map[string]any{"name": "MS7R2"}), 200, "", &ch)
		if ch.Retry.String() != "5000/0/null" {
			t.Fatalf("retry changed by name patch: %s", ch.Retry)
		}
		e.want(t, "patch warn", e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": rcR(60000, 2, nil)}), 200, "", &ch)
		if ch.Name != "MS7R2" || ch.Retry.String() != "60000/2/null" || len(ch.Warnings) != 1 || ch.Warnings[0] != llmupstreams.WarningRetriesExceedTaskTimeout {
			t.Fatalf("warn patch: %+v %s", ch, ch.Retry)
		}
		if got := e.getLLMUpstream(t, ch.ID); len(got.Warnings) != 1 || got.Effective.String() != "60000/2/1000" {
			t.Fatalf("get: %v %s", got.Warnings, got.Effective)
		}
		var list struct {
			Items []rcLLMUpstream `json:"items"`
		}
		e.want(t, "list", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstreams", nil), 200, "", &list)
		found := false
		for _, c := range list.Items {
			if c.Retry == nil || c.Effective == nil || c.Warnings == nil {
				t.Fatalf("list item without retry fields: %+v", c)
			}
			if c.ID == ch.ID {
				found = len(c.Warnings) == 1 && c.Retry.String() == "60000/2/null"
			}
		}
		if !found {
			t.Fatal("list lacks the warning")
		}
		e.want(t, "patch clear", e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": rcR(nil, nil, nil)}), 200, "", &ch)
		if ch.Retry.String() != "null/null/null" || ch.Effective.String() != "1000/0/1000" || len(ch.Warnings) != 0 {
			t.Fatalf("cleared: %s %s %v", ch.Retry, ch.Effective, ch.Warnings)
		}
		for _, c := range []struct {
			body     map[string]any
			location string
		}{
			{rcR(999, nil, nil), "body.retry.timeout_ms"},
			{rcR(120001, nil, nil), "body.retry.timeout_ms"},
			{rcR(nil, -1, nil), "body.retry.max_retries"},
			{rcR(nil, 6, nil), "body.retry.max_retries"},
			{rcR(nil, nil, 99), "body.retry.retry_backoff_ms"},
			{rcR(nil, nil, 30001), "body.retry.retry_backoff_ms"},
		} {
			r := e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": c.body})
			e.want(t, "out of range "+c.location, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.location, "out_of_range")
		}
		e.want(t, "upper bounds", e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": rcR(120000, 5, 30000)}), 200, "", nil)
		e.want(t, "lower bounds", e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": rcR(1000, 0, 100)}), 200, "", nil)
		r := e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": map[string]any{"timeout_ms": 5000}})
		if r.code != 422 {
			t.Fatalf("retry missing fields: %d %s", r.code, r.body)
		}
	})

	t.Run("MS7 限流那一组：整组替换、范围、只给 limits 时 retry 不动", func(t *testing.T) {
		var ch rcLLMUpstream
		e.want(t, "create with limits", e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", map[string]any{
			"name": "MS7L", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL(), "retry": rcR(5000, nil, nil), "limits": rcL(3, nil)}), 201, "", &ch)
		if ch.Limits.String() != "3/null" || ch.Retry.String() != "5000/null/null" {
			t.Fatalf("created limits %s retry %s", ch.Limits, ch.Retry)
		}
		e.want(t, "patch limits only", e.patchLLMUpstream(t, ch.ID, map[string]any{"limits": rcL(nil, 120)}), 200, "", &ch)
		if ch.Limits.String() != "null/120" || ch.Retry.String() != "5000/null/null" {
			t.Fatalf("limits patch: limits %s retry %s", ch.Limits, ch.Retry)
		}
		e.want(t, "patch retry only", e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": rcR(nil, nil, nil)}), 200, "", &ch)
		if ch.Limits.String() != "null/120" {
			t.Fatalf("retry patch changed limits: %s", ch.Limits)
		}
		if got := e.getLLMUpstream(t, ch.ID); got.Limits.String() != "null/120" {
			t.Fatalf("get limits %s", got.Limits)
		}
		var list struct {
			Items []rcLLMUpstream `json:"items"`
		}
		e.want(t, "list", e.call(t, e.root, http.MethodGet, "/api/root/llm-upstreams", nil), 200, "", &list)
		for _, c := range list.Items {
			if c.Limits == nil {
				t.Fatalf("list item without limits: %+v", c)
			}
		}
		for _, c := range []struct {
			body     map[string]any
			location string
		}{
			{rcL(0, nil), "body.limits.max_concurrency"},
			{rcL(101, nil), "body.limits.max_concurrency"},
			{rcL(nil, 0), "body.limits.per_minute"},
			{rcL(nil, 6001), "body.limits.per_minute"},
		} {
			r := e.patchLLMUpstream(t, ch.ID, map[string]any{"limits": c.body})
			e.want(t, "out of range "+c.location, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.location, "out_of_range")
		}
		r := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", map[string]any{
			"name": "MS7L2", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL(), "limits": rcL(nil, 6001)})
		e.want(t, "create out of range", r, 422, "invalid_input", nil)
		wantFieldError(t, r, "body.limits.per_minute", "out_of_range")
		e.want(t, "upper bounds", e.patchLLMUpstream(t, ch.ID, map[string]any{"limits": rcL(100, 6000)}), 200, "", nil)
		e.want(t, "lower bounds", e.patchLLMUpstream(t, ch.ID, map[string]any{"limits": rcL(1, 1)}), 200, "", &ch)
		if ch.Limits.String() != "1/1" {
			t.Fatalf("lower bounds %s", ch.Limits)
		}
		e.want(t, "clear", e.patchLLMUpstream(t, ch.ID, map[string]any{"limits": rcL(nil, nil)}), 200, "", &ch)
		if ch.Limits.String() != "null/null" {
			t.Fatalf("cleared %s", ch.Limits)
		}
		if r := e.patchLLMUpstream(t, ch.ID, map[string]any{"limits": map[string]any{"max_concurrency": 2}}); r.code != 422 {
			t.Fatalf("limits missing fields: %d %s", r.code, r.body)
		}
	})

	t.Run("MS7 额度：每群默认额度和按群例外", func(t *testing.T) {
		var ch rcLLMUpstream
		e.want(t, "create with quota", e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", map[string]any{
			"name": "MS7Q", "protocol": fakellm.ProtocolOpenAI, "base_url": e.up.OpenAIURL(), "key": fakellm.Key, "quota": rcQ("calls", "week", 0)}), 201, "", &ch)
		if ch.Quota.String() != "calls/week/0" {
			t.Fatalf("created quota %s", ch.Quota)
		}
		e.want(t, "patch retry only", e.patchLLMUpstream(t, ch.ID, map[string]any{"retry": rcR(nil, nil, nil)}), 200, "", &ch)
		if ch.Quota.String() != "calls/week/0" || ch.Limits == nil {
			t.Fatalf("retry patch changed quota: %s", ch.Quota)
		}
		e.want(t, "unlimited", e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": rcQ(nil, "week", 5)}), 200, "", &ch)
		if ch.Quota.String() != "null/null/null" {
			t.Fatalf("unlimited quota %s", ch.Quota)
		}
		if got := e.getLLMUpstream(t, ch.ID); got.Quota.String() != "null/null/null" {
			t.Fatalf("get quota %s", got.Quota)
		}
		for _, c := range []struct {
			body     map[string]any
			location string
			code     string
		}{
			{rcQ("calls", nil, 3), "body.quota.period", "required"},
			{rcQ("calls", "week", nil), "body.quota.limit", "required"},
			{rcQ("calls", "week", -1), "body.quota.limit", "out_of_range"},
			{rcQ("calls", "week", int64(1e15)+1), "body.quota.limit", "out_of_range"},
		} {
			r := e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": c.body})
			e.want(t, "quota "+c.location, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.location, c.code)
		}
		for _, c := range []struct {
			body     map[string]any
			location string
		}{{rcQ("bytes", "week", 3), "body.quota.unit"}, {rcQ("calls", "day", 3), "body.quota.period"}} {
			r := e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": c.body})
			e.want(t, "enum "+c.location, r, 422, "", nil)
			if !strings.Contains(string(r.body), `"location":"`+c.location+`"`) {
				t.Fatalf("enum %s: %s", c.location, r.body)
			}
		}
		if r := e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": map[string]any{"unit": "calls"}}); r.code != 422 {
			t.Fatalf("quota missing fields: %d %s", r.code, r.body)
		}

		gb := e.mkGroup(t, -1007501, "b 群")
		ga := e.mkGroup(t, -1007502, "a 群")
		path := func(id, gid int64) string { return fmt.Sprintf("/api/root/llm-upstreams/%d/group-quotas/%d", id, gid) }
		list := fmt.Sprintf("/api/root/llm-upstreams/%d/group-quotas", ch.ID)
		plain := browserFor(t, e.AppEnv, plainUserID)
		for _, c := range []struct {
			client *http.Client
			code   int
		}{{bare(), 401}, {plain, 404}} {
			e.want(t, "list auth", e.call(t, c.client, http.MethodGet, list, nil), c.code, "", nil)
			e.want(t, "set auth", e.call(t, c.client, http.MethodPut, path(ch.ID, ga), rcQ(nil, nil, nil)), c.code, "", nil)
			e.want(t, "delete auth", e.call(t, c.client, http.MethodDelete, path(ch.ID, ga), nil), c.code, "", nil)
		}

		var q rcGroupQuota
		e.want(t, "set number while default unlimited", e.call(t, e.root, http.MethodPut, path(ch.ID, gb), rcQ("calls", "week", 500)), 200, "", &q)
		if q.GroupID != gb || q.GroupTitle != "b 群" || q.Quota.String() != "calls/week/500" || q.UpdatedBy == nil || q.UpdatedAt.IsZero() {
			t.Fatalf("set: %+v %s", q, q.Quota)
		}
		e.want(t, "set zero", e.call(t, e.root, http.MethodPut, path(ch.ID, ga), rcQ("tokens", "month", 0)), 200, "", &q)
		if q.Quota.String() != "null/null/0" {
			t.Fatalf("zero: %s", q.Quota)
		}
		e.want(t, "set unlimited", e.call(t, e.root, http.MethodPut, path(ch.ID, ga), rcQ("tokens", "month", nil)), 200, "", &q)
		if q.Quota.String() != "null/null/null" {
			t.Fatalf("unlimited: %s", q.Quota)
		}
		var l struct {
			Items []rcGroupQuota `json:"items"`
		}
		e.want(t, "list", e.call(t, e.root, http.MethodGet, list, nil), 200, "", &l)
		if len(l.Items) != 2 || l.Items[0].GroupID != ga || l.Items[1].GroupID != gb {
			t.Fatalf("list %+v", l.Items)
		}
		for _, c := range []struct {
			body     any
			location string
			code     string
		}{
			{rcQ(nil, "week", 3), "body.unit", "required"},
			{rcQ("calls", nil, 3), "body.period", "required"},
			{rcQ("calls", "week", -1), "body.limit", "out_of_range"},
			{rcQ("calls", "week", int64(1e15)+1), "body.limit", "out_of_range"},
			{rcTok("week", 0, -1, -1), "body.input_tokens", "out_of_range"},
			{rcTok("week", -1, int64(1e15)+1, -1), "body.output_tokens", "out_of_range"},
			{rcTok("week", -1, -1, -1), "body", "all_unlimited"},
			{map[string]any{"unit": "tokens", "period": "week", "limit": nil, "input_tokens": 5, "output_tokens": nil, "cache_tokens": -1}, "body.output_tokens", "required"},
		} {
			r := e.call(t, e.root, http.MethodPut, path(ch.ID, ga), c.body)
			e.want(t, "exception "+c.location, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.location, c.code)
		}
		if r := e.call(t, e.root, http.MethodPut, path(ch.ID, ga), rcQ("bytes", "week", 3)); r.code != 422 || !strings.Contains(string(r.body), `"location":"body.unit"`) {
			t.Fatalf("enum: %d %s", r.code, r.body)
		}
		if r := e.call(t, e.root, http.MethodPut, path(ch.ID, ga), map[string]any{"limit": 3}); r.code != 422 {
			t.Fatalf("missing fields: %d %s", r.code, r.body)
		}
		e.want(t, "missing upstream", e.call(t, e.root, http.MethodPut, path(999999, ga), rcQ(nil, nil, nil)), 404, "", nil)
		e.want(t, "missing group", e.call(t, e.root, http.MethodPut, path(ch.ID, 999999), rcQ(nil, nil, nil)), 404, "", nil)
		e.want(t, "list missing upstream", e.call(t, e.root, http.MethodGet, fmt.Sprintf("/api/root/llm-upstreams/%d/group-quotas", 999999), nil), 404, "", nil)

		e.want(t, "set tokens exception", e.call(t, e.root, http.MethodPut, path(ch.ID, ga), rcTok("month", 1, -1, 1e15)), 200, "", &q)
		if q.Quota.Unit == nil || *q.Quota.Unit != "tokens" || q.Quota.Limit != nil || *q.Quota.InputTokens != 1 || *q.Quota.OutputTokens != -1 || *q.Quota.CacheTokens != 1e15 {
			t.Fatalf("tokens exception: %+v", q.Quota)
		}

		byGroup := func(gid int64) string { return fmt.Sprintf("/api/root/groups/%d/llm-upstream-quotas", gid) }
		for _, c := range []struct {
			client *http.Client
			code   int
		}{{bare(), 401}, {plain, 404}} {
			e.want(t, "by group auth", e.call(t, c.client, http.MethodGet, byGroup(ga), nil), c.code, "", nil)
		}
		e.want(t, "by group missing", e.call(t, e.root, http.MethodGet, byGroup(999999), nil), 404, "", nil)
		var bg struct {
			Items []struct {
				LLMUpstreamID   int64         `json:"llm_upstream_id"`
				LLMUpstreamName string        `json:"llm_upstream_name"`
				DefaultQuota    rcQuota       `json:"default_quota"`
				Exception       *rcGroupQuota `json:"exception"`
			} `json:"items"`
		}
		e.want(t, "by group", e.call(t, e.root, http.MethodGet, byGroup(ga), nil), 200, "", &bg)
		var mine int
		for _, it := range bg.Items {
			if it.LLMUpstreamID != ch.ID {
				if it.Exception != nil {
					t.Fatalf("by group other exception: %+v", it)
				}
				continue
			}
			mine++
			if it.LLMUpstreamName != ch.Name || it.Exception == nil || it.Exception.GroupID != ga || it.Exception.Quota.Unit == nil || *it.Exception.Quota.Unit != "tokens" {
				t.Fatalf("by group item: %+v", it)
			}
		}
		if mine != 1 {
			t.Fatalf("by group items: %+v", bg.Items)
		}
		e.want(t, "by group b", e.call(t, e.root, http.MethodGet, byGroup(gb), nil), 200, "", &bg)
		for _, it := range bg.Items {
			if it.LLMUpstreamID == ch.ID && (it.Exception == nil || it.Exception.Quota.String() != "calls/week/500") {
				t.Fatalf("by group b: %+v", it)
			}
		}
		for _, c := range []struct {
			body     any
			location string
			code     string
		}{
			{rcTok("week", -2, 0, 0), "body.quota.input_tokens", "out_of_range"},
			{rcTok("week", -1, -1, -1), "body.quota", "all_unlimited"},
		} {
			r := e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": c.body})
			e.want(t, "default "+c.location, r, 422, "invalid_input", nil)
			wantFieldError(t, r, c.location, c.code)
		}
		e.want(t, "default tokens with 0", e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": rcTok("week", 0, -1, -1)}), 200, "", &ch)

		var before []store.LLMUpstreamGroupQuota
		e.DB.Order("group_id").Find(&before)
		e.want(t, "default to tokens", e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": rcQ("tokens", "month", 1000)}), 200, "", &ch)
		e.want(t, "default to unlimited", e.patchLLMUpstream(t, ch.ID, map[string]any{"quota": rcQ(nil, nil, nil)}), 200, "", &ch)
		var after []store.LLMUpstreamGroupQuota
		e.DB.Order("group_id").Find(&after)
		if len(after) != len(before) {
			t.Fatalf("exceptions changed: %+v -> %+v", before, after)
		}
		for i := range after {
			b, a := before[i], after[i]
			if a.GroupID != b.GroupID || strconv.FormatBool(a.QuotaLimit == nil) != strconv.FormatBool(b.QuotaLimit == nil) || (a.QuotaLimit != nil && *a.QuotaLimit != *b.QuotaLimit) || !a.UpdatedAt.Equal(b.UpdatedAt) {
				t.Fatalf("exception changed: %+v -> %+v", b, a)
			}
		}
		r := e.patchLLMUpstream(t, ch.ID, map[string]any{"base_url": e.other.OpenAIURL()})
		e.want(t, "host change still 409", r, 409, "key_will_be_cleared", nil)

		e.want(t, "delete", e.call(t, e.root, http.MethodDelete, path(ch.ID, ga), nil), 204, "", nil)
		e.want(t, "delete again", e.call(t, e.root, http.MethodDelete, path(ch.ID, ga), nil), 404, "", nil)
	})
}

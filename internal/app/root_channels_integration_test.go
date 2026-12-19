//go:build integration

package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/channels"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakeupstream"
)

const rcCooldown = 300 * time.Millisecond

type rcEnv struct {
	*testutil.AppEnv
	up, other *fakeupstream.Server
	closed    string
	root      *http.Client
}

type rcPreset struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
	ModelID     string `json:"model_id"`
	ExtraParams string `json:"extra_params"`
}

type rcChannel struct {
	ID         int64        `json:"id"`
	Name       string       `json:"name"`
	Protocol   string       `json:"protocol"`
	BaseURL    string       `json:"base_url"`
	Enabled    bool         `json:"enabled"`
	HasKey     bool         `json:"has_key"`
	KeyLast4   *string      `json:"key_last4"`
	ModelCount int          `json:"model_count"`
	UpdatedBy  *addedByJSON `json:"updated_by"`
	Models     []rcPreset   `json:"models"`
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

var channelRejections = map[string]bool{
	"invalid_input": true, "name_taken": true, "key_will_be_cleared": true, "template_in_use": true,
	"limit_reached": true, "template_disabled": true, "in_use": true,
}

func startRootChannels(t *testing.T) *rcEnv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	e := &rcEnv{up: fakeupstream.New(t), other: fakeupstream.New(t), closed: closed}
	e.AppEnv = testutil.StartApp(t, testutil.AppOptions{
		Upstream:           e.up,
		ExtraUpstreamHosts: []string{e.other.Host(), closed},
		Configure:          func(c *config.Config) { c.Upstream.Timeout = time.Second },
		TuneChannels:       func(o *channels.Options) { o.TestCooldown = rcCooldown },
	})
	e.root = browserFor(t, e.AppEnv, rootID)
	return e
}

// call checks the X-Rulegram-Reason contract on every response: only a 409/422 channels rejection carries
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
	r := rcResp{code: resp.StatusCode, reason: resp.Header.Get("X-Rulegram-Reason"), body: out}
	if r.reason != "" && ((r.code != 409 && r.code != 422) || !channelRejections[r.reason]) {
		t.Errorf("%s %s: status %d with X-Rulegram-Reason %q", method, path, r.code, r.reason)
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

func (e *rcEnv) createChannel(t *testing.T, name, protocol, baseURL, key string) rcChannel {
	t.Helper()
	body := map[string]any{"name": name, "protocol": protocol, "base_url": baseURL}
	if key != "" {
		body["key"] = key
	}
	var ch rcChannel
	e.want(t, "createChannel "+name, e.call(t, e.root, http.MethodPost, "/api/root/channels", body), 201, "", &ch)
	return ch
}

func (e *rcEnv) getChannel(t *testing.T, id int64) rcChannel {
	t.Helper()
	var ch rcChannel
	e.want(t, "getChannel", e.call(t, e.root, http.MethodGet, fmt.Sprintf("/api/root/channels/%d", id), nil), 200, "", &ch)
	return ch
}

func (e *rcEnv) patchChannel(t *testing.T, id int64, body any) rcResp {
	t.Helper()
	return e.call(t, e.root, http.MethodPatch, fmt.Sprintf("/api/root/channels/%d", id), body)
}

func (e *rcEnv) createTemplate(t *testing.T, name, protocol, baseURL string) rcTemplate {
	t.Helper()
	var tp rcTemplate
	e.want(t, "createChannelTemplate "+name, e.call(t, e.root, http.MethodPost, "/api/root/channel-templates",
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

func chTest(id int64) string { return fmt.Sprintf("/api/root/channels/%d/test", id) }

func (e *rcEnv) lastRequest(t *testing.T, s *fakeupstream.Server) fakeupstream.Request {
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
	return e.call(t, e.root, http.MethodPost, fmt.Sprintf("/api/root/channels/%d/models", chID), body)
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

func TestRootChannels(t *testing.T) {
	e := startRootChannels(t)
	const wrongKey = "sk-wrong-key-000000000"

	t.Run("AS1 jev 渠道测试连接列出模型，勾选两个建成预设", func(t *testing.T) {
		e.up.SetModels(fakeupstream.ProtocolJev, []string{"jev-a", "jev-b", "jev-c"})
		ch := e.createChannel(t, "Jev", fakeupstream.ProtocolJev, e.up.JevURL(), fakeupstream.Key)
		res := e.test(t, chTest(ch.ID))
		if res.Result != "ok" || res.DurationMs == nil || res.UpstreamStatus == nil || *res.UpstreamStatus != 200 ||
			strings.Join(res.Models, ",") != "jev-a,jev-b,jev-c" {
			t.Fatalf("test = %+v", res)
		}
		for _, m := range res.Models[:2] {
			e.want(t, "preset "+m, e.createPreset(t, ch.ID, m, m, ""), 201, "", nil)
		}
		got := e.getChannel(t, ch.ID)
		if len(got.Models) != 2 || got.ModelCount != 2 || got.Models[0].ModelID != "jev-a" || got.Models[1].DisplayName != "jev-b" {
			t.Fatalf("channel = %+v", got)
		}
	})

	t.Run("AS2 openai/anthropic 错钥 invalid_key，对钥成功，Bearer 和 anthropic-version", func(t *testing.T) {
		for _, c := range []struct{ proto, url string }{
			{fakeupstream.ProtocolOpenAI, e.up.OpenAIURL()},
			{fakeupstream.ProtocolAnthropic, e.up.AnthropicURL()},
		} {
			ch := e.createChannel(t, "AS2 "+c.proto, c.proto, c.url, wrongKey)
			if res := e.test(t, chTest(ch.ID)); res.Result != "invalid_key" {
				t.Fatalf("%s wrong key: %+v", c.proto, res)
			}
			e.want(t, "patch key", e.patchChannel(t, ch.ID, map[string]any{"key": fakeupstream.Key}), 200, "", nil)
			if res := e.test(t, chTest(ch.ID)); res.Result != "ok" || len(res.Models) == 0 {
				t.Fatalf("%s right key: %+v", c.proto, res)
			}
			req := e.lastRequest(t, e.up)
			if req.Header.Get("Authorization") != "Bearer "+fakeupstream.Key {
				t.Fatalf("%s: Authorization %q", c.proto, req.Header.Get("Authorization"))
			}
			if v := req.Header.Get("anthropic-version"); (c.proto == fakeupstream.ProtocolAnthropic) != (v != "") {
				t.Fatalf("%s: anthropic-version %q", c.proto, v)
			}
		}
	})

	t.Run("AS3 地址不通 timed_out=false，不响应 timed_out=true", func(t *testing.T) {
		ch := e.createChannel(t, "AS3 closed", fakeupstream.ProtocolOpenAI, "http://"+e.closed+"/v1", fakeupstream.Key)
		res := e.test(t, chTest(ch.ID))
		if res.Result != "timeout_network" || res.TimedOut || res.UpstreamStatus != nil {
			t.Fatalf("closed port: %+v", res)
		}
		ch = e.createChannel(t, "AS3 silent", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), fakeupstream.Key)
		e.up.Script(fakeupstream.Step{Delay: 10 * time.Second})
		res = e.test(t, chTest(ch.ID))
		if res.Result != "timeout_network" || !res.TimedOut || res.UpstreamStatus != nil {
			t.Fatalf("silent upstream: %+v", res)
		}
	})

	t.Run("AS4 404 no_model_list，之后手动建预设", func(t *testing.T) {
		e.up.SetNoModelList(fakeupstream.ProtocolOpenAI)
		defer e.up.SetModels(fakeupstream.ProtocolOpenAI, []string{"gpt-test"})
		ch := e.createChannel(t, "AS4", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), fakeupstream.Key)
		if res := e.test(t, chTest(ch.ID)); res.Result != "no_model_list" || res.UpstreamStatus == nil || *res.UpstreamStatus != 404 {
			t.Fatalf("test = %+v", res)
		}
		e.want(t, "manual preset", e.createPreset(t, ch.ID, "Manual", "gpt-manual", ""), 201, "", nil)
	})

	t.Run("AS5 测试只用已保存的值", func(t *testing.T) {
		ch := e.createChannel(t, "AS5", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "patch base_url", e.patchChannel(t, ch.ID, map[string]any{"base_url": e.up.URL + "/saved/v1"}), 200, "", nil)
		e.test(t, chTest(ch.ID))
		if p := e.lastRequest(t, e.up).Path; p != "/saved/v1/models" {
			t.Fatalf("upstream path %q", p)
		}
	})

	t.Run("AS6 无平台密钥的渠道和模板 reachable，不带 Authorization", func(t *testing.T) {
		ch := e.createChannel(t, "AS6", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		if res := e.test(t, chTest(ch.ID)); res.Result != "reachable" {
			t.Fatalf("channel: %+v", res)
		}
		if a := e.lastRequest(t, e.up).Header.Get("Authorization"); a != "" {
			t.Fatalf("channel test sent Authorization %q", a)
		}
		tp := e.createTemplate(t, "AS6 tpl", fakeupstream.ProtocolAnthropic, e.up.AnthropicURL())
		if res := e.test(t, fmt.Sprintf("/api/root/channel-templates/%d/test", tp.ID)); res.Result != "reachable" {
			t.Fatalf("template: %+v", res)
		}
		if a := e.lastRequest(t, e.up).Header.Get("Authorization"); a != "" {
			t.Fatalf("template test sent Authorization %q", a)
		}
	})

	t.Run("AS7 重名 409 name_taken", func(t *testing.T) {
		e.createChannel(t, "AS7", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "dup channel", e.call(t, e.root, http.MethodPost, "/api/root/channels",
			map[string]any{"name": "AS7", "protocol": fakeupstream.ProtocolJev, "base_url": e.up.JevURL()}), 409, "name_taken", nil)
		e.createTemplate(t, "AS7 tpl", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL())
		e.want(t, "dup template", e.call(t, e.root, http.MethodPost, "/api/root/channel-templates",
			map[string]any{"name": "AS7 tpl", "protocol": fakeupstream.ProtocolOpenAI, "base_url": e.up.OpenAIURL()}), 409, "name_taken", nil)
	})

	t.Run("AS8 PATCH 带 protocol 422", func(t *testing.T) {
		ch := e.createChannel(t, "AS8", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "patch protocol", e.patchChannel(t, ch.ID, map[string]any{"protocol": fakeupstream.ProtocolAnthropic}), 422, "", nil)
		if got := e.getChannel(t, ch.ID); got.Protocol != fakeupstream.ProtocolOpenAI {
			t.Fatalf("protocol changed to %q", got.Protocol)
		}
	})

	t.Run("AS9 只返回 key_last4，库里无明文，覆盖后掩码变化，删除后 has_key=false", func(t *testing.T) {
		const k1, k2 = "sk-plaintext-AS9-aaaa1111", "sk-plaintext-AS9-bbbb2222"
		r := e.call(t, e.root, http.MethodPost, "/api/root/channels",
			map[string]any{"name": "AS9", "protocol": fakeupstream.ProtocolOpenAI, "base_url": e.up.OpenAIURL(), "key": k1})
		var ch rcChannel
		e.want(t, "create", r, 201, "", &ch)
		if bytes.Contains(r.body, []byte(k1)) || !ch.HasKey || ch.KeyLast4 == nil || *ch.KeyLast4 != "1111" {
			t.Fatalf("create response %s", r.body)
		}
		var row store.Channel
		if err := e.DB.First(&row, ch.ID).Error; err != nil {
			t.Fatal(err)
		}
		if len(row.KeyCiphertext) == 0 || bytes.Contains(row.KeyCiphertext, []byte(k1)) || bytes.Contains(row.KeyCiphertext, []byte("aaaa1111")) {
			t.Fatalf("ciphertext holds plaintext")
		}
		var hits int64
		if err := e.DB.Model(&store.Channel{}).Where("name LIKE ? OR base_url LIKE ? OR key_last4 LIKE ?", "%aaaa%", "%aaaa%", "%aaaa%").Count(&hits).Error; err != nil || hits != 0 {
			t.Fatalf("plaintext search: %d %v", hits, err)
		}
		r = e.patchChannel(t, ch.ID, map[string]any{"key": k2})
		e.want(t, "overwrite", r, 200, "", &ch)
		if bytes.Contains(r.body, []byte(k2)) || ch.KeyLast4 == nil || *ch.KeyLast4 != "2222" {
			t.Fatalf("overwrite response %s", r.body)
		}
		e.want(t, "deleteChannelKey", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/channels/%d/key", ch.ID), nil), 204, "", nil)
		if got := e.getChannel(t, ch.ID); got.HasKey || got.KeyLast4 != nil {
			t.Fatalf("after delete: %+v", got)
		}
		e.want(t, "deleteChannelKey again", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/channels/%d/key", ch.ID), nil), 204, "", nil)
	})

	t.Run("AS10 改主机需确认并清空密钥，新主机收不到旧密钥；只改路径密钥不动", func(t *testing.T) {
		ch := e.createChannel(t, "AS10", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), fakeupstream.Key)
		var before store.Channel
		e.DB.First(&before, ch.ID)
		e.want(t, "unconfirmed", e.patchChannel(t, ch.ID, map[string]any{"base_url": e.other.OpenAIURL(), "name": "AS10 renamed"}), 409, "key_will_be_cleared", nil)
		var after store.Channel
		e.DB.First(&after, ch.ID)
		if after.BaseURL != before.BaseURL || after.Name != before.Name || !bytes.Equal(after.KeyCiphertext, before.KeyCiphertext) || after.Rev != before.Rev {
			t.Fatalf("row changed: %+v -> %+v", before, after)
		}
		var got rcChannel
		e.want(t, "confirmed", e.patchChannel(t, ch.ID, map[string]any{"base_url": e.other.OpenAIURL(), "confirm_clear_key": true}), 200, "", &got)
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

		ch = e.createChannel(t, "AS10 path", fakeupstream.ProtocolOpenAI, e.up.URL+"/openai", fakeupstream.Key)
		e.want(t, "path only", e.patchChannel(t, ch.ID, map[string]any{"base_url": e.up.OpenAIURL()}), 200, "", &got)
		if !got.HasKey || got.BaseURL != e.up.OpenAIURL() {
			t.Fatalf("path change: %+v", got)
		}
	})

	t.Run("AS11 带参数的预设成功，受保护字段 422 并指出字段", func(t *testing.T) {
		oa := e.createChannel(t, "AS11 openai", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		an := e.createChannel(t, "AS11 anthropic", fakeupstream.ProtocolAnthropic, e.up.AnthropicURL(), "")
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
		ch := e.createChannel(t, "AS12", fakeupstream.ProtocolJev, e.up.JevURL(), "")
		r := e.createPreset(t, ch.ID, "p", "jev-latest", `{"temperature":0}`)
		e.want(t, "jev params", r, 422, "invalid_input", nil)
		wantFieldError(t, r, "body.extra_params", "not_supported")
		e.want(t, "jev plain", e.createPreset(t, ch.ID, "p", "jev-latest", ""), 201, "", nil)
	})

	t.Run("AS13 同模型 ID 两个预设成功，显示名重复 409", func(t *testing.T) {
		ch := e.createChannel(t, "AS13", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		e.want(t, "a", e.createPreset(t, ch.ID, "A", "gpt-test", `{"temperature":0}`), 201, "", nil)
		e.want(t, "b", e.createPreset(t, ch.ID, "B", "gpt-test", `{"temperature":1}`), 201, "", nil)
		e.want(t, "dup", e.createPreset(t, ch.ID, "A", "other", ""), 409, "name_taken", nil)
	})

	t.Run("AS14 停用/启用后预设和密钥都在", func(t *testing.T) {
		ch := e.createChannel(t, "AS14", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), fakeupstream.Key)
		e.want(t, "preset", e.createPreset(t, ch.ID, "P", "gpt-test", ""), 201, "", nil)
		var got rcChannel
		e.want(t, "disable", e.patchChannel(t, ch.ID, map[string]any{"enabled": false}), 200, "", &got)
		if got.Enabled || !got.HasKey || got.ModelCount != 1 {
			t.Fatalf("disabled: %+v", got)
		}
		e.want(t, "enable", e.patchChannel(t, ch.ID, map[string]any{"enabled": true}), 200, "", &got)
		if got = e.getChannel(t, ch.ID); !got.Enabled || !got.HasKey || len(got.Models) != 1 {
			t.Fatalf("re-enabled: %+v", got)
		}
	})

	var tpl rcTemplate
	t.Run("AS15 新建模板", func(t *testing.T) {
		tpl = e.createTemplate(t, "AS15", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL())
		if !tpl.Enabled || tpl.GroupCount != 0 || tpl.BaseURL != e.up.OpenAIURL() {
			t.Fatalf("template = %+v", tpl)
		}
		var list struct{ Items []rcTemplate }
		e.want(t, "list", e.call(t, e.root, http.MethodGet, "/api/root/channel-templates", nil), 200, "", &list)
		found := false
		for _, it := range list.Items {
			found = found || it.ID == tpl.ID
		}
		if !found {
			t.Fatal("template not listed")
		}
	})

	t.Run("AS16 模板不能改协议和 base_url，能改名和停用", func(t *testing.T) {
		path := fmt.Sprintf("/api/root/channel-templates/%d", tpl.ID)
		e.want(t, "patch base_url", e.call(t, e.root, http.MethodPatch, path, map[string]any{"base_url": e.other.OpenAIURL()}), 422, "", nil)
		e.want(t, "patch protocol", e.call(t, e.root, http.MethodPatch, path, map[string]any{"protocol": fakeupstream.ProtocolJev}), 422, "", nil)
		var got rcTemplate
		e.want(t, "rename+disable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"name": "AS16", "enabled": false}), 200, "", &got)
		if got.Name != "AS16" || got.Enabled || got.BaseURL != e.up.OpenAIURL() || got.Protocol != fakeupstream.ProtocolOpenAI {
			t.Fatalf("template = %+v", got)
		}
		e.want(t, "enable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": true}), 200, "", &got)
		if !got.Enabled {
			t.Fatalf("template = %+v", got)
		}
	})

	t.Run("AS17 无群在用删除 204，有群在用 409 template_in_use", func(t *testing.T) {
		free := e.createTemplate(t, "AS17 free", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL())
		e.want(t, "delete free", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/channel-templates/%d", free.ID), nil), 204, "", nil)

		used := e.createTemplate(t, "AS17 used", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL())
		g := store.Group{ChatID: -1004500000017, Title: "AS17", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
		if err := e.DB.Create(&g).Error; err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		gc := store.GroupChannel{GroupID: g.ID, TemplateID: used.ID, Name: "ours", KeyCiphertext: []byte{1}, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
		if err := e.DB.Create(&gc).Error; err != nil {
			t.Fatal(err)
		}
		e.want(t, "delete used", e.call(t, e.root, http.MethodDelete, fmt.Sprintf("/api/root/channel-templates/%d", used.ID), nil), 409, "template_in_use", nil)
		var n int64
		e.DB.Model(&store.ChannelTemplate{}).Where("id = ?", used.ID).Count(&n)
		if n != 1 {
			t.Fatal("used template deleted")
		}
		var list struct{ Items []rcTemplate }
		e.want(t, "list", e.call(t, e.root, http.MethodGet, "/api/root/channel-templates", nil), 200, "", &list)
		for _, it := range list.Items {
			if it.ID == used.ID && it.GroupCount != 1 {
				t.Fatalf("group_count = %d", it.GroupCount)
			}
		}
	})

	t.Run("AS18 停用模板", func(t *testing.T) {
		tp := e.createTemplate(t, "AS18", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL())
		path := fmt.Sprintf("/api/root/channel-templates/%d", tp.ID)
		var got rcTemplate
		e.want(t, "disable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": false}), 200, "", &got)
		var row store.ChannelTemplate
		e.DB.First(&row, tp.ID)
		if got.Enabled || row.Enabled {
			t.Fatalf("still enabled: %+v %+v", got, row)
		}
		e.want(t, "enable", e.call(t, e.root, http.MethodPatch, path, map[string]any{"enabled": true}), 200, "", &got)
		if !got.Enabled {
			t.Fatal("not re-enabled")
		}
	})

	t.Run("AS19 改上限后 getChannelSettings 返回新值和 updated_by", func(t *testing.T) {
		var s struct {
			Limit     int          `json:"group_channel_limit"`
			UpdatedBy *addedByJSON `json:"updated_by"`
			UpdatedAt *time.Time   `json:"updated_at"`
		}
		e.want(t, "get default", e.call(t, e.root, http.MethodGet, "/api/root/channel-settings", nil), 200, "", &s)
		if s.Limit != 10 || s.UpdatedBy != nil || s.UpdatedAt != nil {
			t.Fatalf("default = %+v", s)
		}
		r := e.call(t, e.root, http.MethodPut, "/api/root/channel-settings", map[string]any{"group_channel_limit": 1001})
		e.want(t, "out of range", r, 422, "invalid_input", nil)
		wantFieldError(t, r, "body.group_channel_limit", "out_of_range")
		e.want(t, "set", e.call(t, e.root, http.MethodPut, "/api/root/channel-settings", map[string]any{"group_channel_limit": 20}), 200, "", nil)
		e.want(t, "get", e.call(t, e.root, http.MethodGet, "/api/root/channel-settings", nil), 200, "", &s)
		if s.Limit != 20 || s.UpdatedBy == nil || s.UpdatedBy.TelegramID != rootID || s.UpdatedAt == nil {
			t.Fatalf("after set = %+v", s)
		}
	})

	t.Run("AS20 冷却内第二次 cooldown，上游计数不变", func(t *testing.T) {
		ch := e.createChannel(t, "AS20", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), fakeupstream.Key)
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

	t.Run("AS21 非 Root 调全部 16 个接口 404", func(t *testing.T) {
		other := browserFor(t, e.AppEnv, otherID)
		ch := e.createChannel(t, "AS21", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL(), "")
		var p rcPreset
		e.want(t, "preset", e.createPreset(t, ch.ID, "P", "gpt-test", ""), 201, "", &p)
		tp := e.createTemplate(t, "AS21", fakeupstream.ProtocolOpenAI, e.up.OpenAIURL())
		c, m, tt := fmt.Sprintf("/api/root/channels/%d", ch.ID), fmt.Sprintf("/api/root/channels/%d/models/%d", ch.ID, p.ID), fmt.Sprintf("/api/root/channel-templates/%d", tp.ID)
		calls := []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/api/root/channels", nil},
			{http.MethodPost, "/api/root/channels", map[string]any{"name": "x", "protocol": fakeupstream.ProtocolOpenAI, "base_url": e.up.OpenAIURL()}},
			{http.MethodGet, c, nil},
			{http.MethodPatch, c, map[string]any{"name": "x"}},
			{http.MethodDelete, c + "/key", nil},
			{http.MethodPost, c + "/models", map[string]any{"display_name": "x", "model_id": "x"}},
			{http.MethodPatch, m, map[string]any{"display_name": "x"}},
			{http.MethodDelete, m, nil},
			{http.MethodPost, c + "/test", nil},
			{http.MethodGet, "/api/root/channel-templates", nil},
			{http.MethodPost, "/api/root/channel-templates", map[string]any{"name": "x", "protocol": fakeupstream.ProtocolOpenAI, "base_url": e.up.OpenAIURL()}},
			{http.MethodPatch, tt, map[string]any{"name": "x"}},
			{http.MethodDelete, tt, nil},
			{http.MethodPost, tt + "/test", nil},
			{http.MethodGet, "/api/root/channel-settings", nil},
			{http.MethodPut, "/api/root/channel-settings", map[string]any{"group_channel_limit": 5}},
		}
		before := len(e.up.Requests())
		for _, k := range calls {
			e.want(t, k.method+" "+k.path, e.call(t, other, k.method, k.path, k.body), 404, "", nil)
		}
		if len(e.up.Requests()) != before {
			t.Fatal("non-root call reached upstream")
		}
		if got := e.getChannel(t, ch.ID); got.Name != "AS21" || len(got.Models) != 1 {
			t.Fatalf("channel changed: %+v", got)
		}
	})
}

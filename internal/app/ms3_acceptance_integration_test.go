//go:build integration

package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

type msLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *msLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *msLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type msRecorder struct {
	next http.RoundTripper
	log  *msLog
}

func (r msRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(b))
	fmt.Fprintf(r.log, "%s %s %d %v\n%s\n", req.Method, req.URL.Path, resp.StatusCode, resp.Header, b)
	return resp, nil
}

type msEnv struct {
	*testutil.AppEnv

	up    *fakellm.Server
	root  *http.Client
	owner *http.Client
}

func (e *msEnv) call(t *testing.T, c *http.Client, method, path string, body any, want int) []byte {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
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
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d; body %s", method, path, resp.StatusCode, want, out)
	}
	return out
}

func (e *msEnv) id(t *testing.T, b []byte) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	mustJSON(t, b, &v)
	return v.ID
}

func (e *msEnv) testConn(t *testing.T, path, want string) {
	t.Helper()
	var r struct {
		Result string `json:"result"`
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mustJSON(t, e.call(t, e.root, http.MethodPost, path, nil, http.StatusOK), &r)
		if r.Result != llmupstreams.TestResultCooldown || want == llmupstreams.TestResultCooldown || time.Now().After(deadline) {
			break
		}
	}
	if r.Result != want {
		t.Fatalf("%s: result %q, want %q", path, r.Result, want)
	}
}

func msDumpDB(t *testing.T, e *msEnv) string {
	t.Helper()
	tables, err := e.DB.Migrator().GetTables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) < 10 {
		t.Fatalf("only %d tables: %v", len(tables), tables)
	}
	var sb strings.Builder
	for _, tbl := range tables {
		rows, err := e.DB.Raw(`SELECT * FROM "` + tbl + `"`).Rows() //nolint:unqueryvet // dumps every column of every table on purpose
		if err != nil {
			t.Fatalf("select %s: %v", tbl, err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				t.Fatalf("scan %s: %v", tbl, err)
			}
			sb.WriteString(tbl)
			for i, v := range vals {
				sb.WriteString(" " + cols[i] + "=")
				if b, ok := v.([]byte); ok {
					sb.Write(b)
					sb.WriteString(" " + base64.StdEncoding.EncodeToString(b) + " " + hex.EncodeToString(b))
				} else {
					fmt.Fprint(&sb, v)
				}
			}
			sb.WriteByte('\n')
		}
		rows.Close()
	}
	return sb.String()
}

func TestMS3Acceptance(t *testing.T) {
	ctx := context.Background()
	const (
		pkJev       = "pk-jev-platform-key-111111"
		pkOpenAIOld = "pk-openai-first-key-222222"
		pkOpenAI    = "pk-openai-platform-key-333333"
		pkAnthropic = "pk-anthropic-platform-key-444444"
		pkBad       = "pk-revoked-platform-key-555555"
		gk1Old      = "gk-group-one-first-key-666666"
		gk1         = "gk-group-one-key-777777"
		gkBad       = "gk-group-two-revoked-key-888888"
	)
	allKeys := []string{pkJev, pkOpenAIOld, pkOpenAI, pkAnthropic, pkBad, gk1Old, gk1, gkBad}

	logs, responses := &msLog{}, &msLog{}
	up := fakellm.New(t)
	up.SetKeys(pkJev, pkOpenAI, pkAnthropic, gk1)
	env := testutil.StartApp(t, testutil.AppOptions{
		LLM:       up,
		LogWriter: logs,
		Configure: func(c *config.Config) {
			c.Log.Level = "trace"
			c.LLM.Timeout = time.Second
		},
		TuneLLMUpstreams: func(o *llmupstreams.Options) { o.TestCooldown = time.Millisecond },
	})
	newBrowser := env.NewBrowser
	env.NewBrowser = func() *http.Client {
		c := newBrowser()
		c.Transport = msRecorder{next: http.DefaultTransport, log: responses}
		return c
	}
	e := &msEnv{AppEnv: env, up: up, root: browserFor(t, env, rootID), owner: browserFor(t, env, groupOwnerID)}

	const chat = int64(-100777)
	newGroupWithAdmins(env, chat, "MS3", models.ChatTypeSupergroup, groupOwnerID)
	env.TG.AddBot(chat, groupOwnerID)
	gid := waitRegistered(t, env, chat).ID

	type platform struct {
		protocol, url, key, model string
		id, preset                int64
	}
	plats := []*platform{
		{protocol: store.ProtocolJev, url: up.JevURL(), key: pkJev, model: "jev-default"},
		{protocol: store.ProtocolOpenAI, url: up.OpenAIURL(), key: pkOpenAIOld, model: "gpt-main"},
		{protocol: store.ProtocolAnthropic, url: up.AnthropicURL(), key: pkAnthropic, model: "claude-main"},
		{protocol: store.ProtocolOpenAI, url: up.OpenAIURL(), key: pkBad, model: "gpt-bad"},
	}
	for i, p := range plats {
		b := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams",
			map[string]any{"name": fmt.Sprintf("P%d %s", i, p.protocol), "protocol": p.protocol, "base_url": p.url, "key": p.key}, http.StatusCreated)
		p.id = e.id(t, b)
		p.preset = e.id(t, e.call(t, e.root, http.MethodPost, fmt.Sprintf("/api/root/llm-upstreams/%d/presets", p.id),
			map[string]any{"display_name": p.model, "model_id": p.model}, http.StatusCreated))
	}
	e.testConn(t, fmt.Sprintf("/api/root/llm-upstreams/%d/test", plats[1].id), llmclient.KindInvalidKey)
	e.call(t, e.root, http.MethodPatch, fmt.Sprintf("/api/root/llm-upstreams/%d", plats[1].id), map[string]any{"key": pkOpenAI}, http.StatusOK)
	plats[1].key = pkOpenAI
	for _, p := range plats[:3] {
		e.testConn(t, fmt.Sprintf("/api/root/llm-upstreams/%d/test", p.id), llmupstreams.TestResultOK)
	}
	e.testConn(t, fmt.Sprintf("/api/root/llm-upstreams/%d/test", plats[3].id), llmclient.KindInvalidKey)
	e.call(t, e.root, http.MethodGet, "/api/root/llm-upstreams", nil, http.StatusOK)

	tpl := e.id(t, e.call(t, e.root, http.MethodPost, "/api/root/llm-upstream-templates",
		map[string]any{"name": "BYOK", "protocol": store.ProtocolOpenAI, "base_url": up.OpenAIURL()}, http.StatusCreated))
	e.testConn(t, fmt.Sprintf("/api/root/llm-upstream-templates/%d/test", tpl), llmupstreams.TestResultReachable)

	gcPathOf := func(rest string) string { return fmt.Sprintf("/api/groups/%d/llm-upstreams%s", gid, rest) }
	gc1 := e.id(t, e.call(t, e.owner, http.MethodPost, gcPathOf(""), map[string]any{"template_id": tpl, "name": "ours", "key": gk1Old}, http.StatusCreated))
	gc2 := e.id(t, e.call(t, e.owner, http.MethodPost, gcPathOf(""), map[string]any{"template_id": tpl, "name": "revoked", "key": gkBad}, http.StatusCreated))
	e.call(t, e.owner, http.MethodPost, gcPathOf(fmt.Sprintf("/%d/test", gc1)), nil, http.StatusOK)
	e.call(t, e.owner, http.MethodPatch, gcPathOf(fmt.Sprintf("/%d", gc1)), map[string]any{"key": gk1}, http.StatusOK)
	var gt struct {
		Result string `json:"result"`
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		mustJSON(t, e.call(t, e.owner, http.MethodPost, gcPathOf(fmt.Sprintf("/%d/test", gc1)), nil, http.StatusOK), &gt)
		if gt.Result != llmupstreams.TestResultCooldown || time.Now().After(deadline) {
			break
		}
	}
	if gt.Result != llmupstreams.TestResultOK {
		t.Fatalf("group LLM upstream test %q", gt.Result)
	}
	e.call(t, e.owner, http.MethodPost, gcPathOf(fmt.Sprintf("/%d/test", gc2)), nil, http.StatusOK)
	e.call(t, e.owner, http.MethodGet, gcPathOf(""), nil, http.StatusOK)

	questions := []llmclient.Question{
		{ID: "ad", Type: llmclient.TypeYesNo, Instructions: "Is it an ad?"},
		{ID: "kind", Type: llmclient.TypeChoice, Instructions: "Kind?", Options: []llmclient.Option{{Name: "spam"}, {Name: "scam"}}},
	}
	invoke := func(ref llmupstreams.LLMUpstreamRef, m llmupstreams.ModelChoice) error {
		_, err := env.LLMUpstreams.Invoke(ctx, llmupstreams.InvokeRequest{GroupID: gid, LLMUpstream: ref, Model: m, Content: json.RawMessage(`{"text":"cheap coins"}`), Questions: questions})
		return err
	}
	for _, p := range plats[:3] {
		if err := invoke(llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: p.id}, llmupstreams.ModelChoice{PresetID: p.preset}); err != nil {
			t.Fatalf("%s invoke: %v", p.protocol, err)
		}
	}
	if err := invoke(llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc1}, llmupstreams.ModelChoice{ModelID: "gpt-own"}); err != nil {
		t.Fatalf("group invoke: %v", err)
	}
	var ue *llmclient.Error
	if err := invoke(llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: plats[3].id}, llmupstreams.ModelChoice{PresetID: plats[3].preset}); !errors.As(err, &ue) || ue.Kind != llmclient.KindInvalidKey {
		t.Fatalf("platform 401: %v", err)
	}
	if err := invoke(llmupstreams.LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc2}, llmupstreams.ModelChoice{ModelID: "gpt-own"}); !errors.As(err, &ue) || ue.Kind != llmclient.KindInvalidKey {
		t.Fatalf("group 401: %v", err)
	}

	for _, tc := range up.ToolChoices() {
		if tc != `"auto"` && tc != `{"type":"auto"}` {
			t.Errorf("tool_choice %s", tc)
		}
	}

	var usage int64
	if err := env.DB.Model(&store.UsageRecord{}).Count(&usage).Error; err != nil || usage < 6 {
		t.Fatalf("usage rows %d %v", usage, err)
	}
	logText, respText, dbText := logs.String(), responses.String(), msDumpDB(t, e)
	if !strings.Contains(logText, `"level":"TRACE"`) || !strings.Contains(logText, `"level":"DEBUG"`) {
		t.Fatal("trace/debug logs not captured")
	}
	if !strings.Contains(respText, "/llm-upstreams") || !strings.Contains(dbText, "usage_records") {
		t.Fatal("responses or db dump empty")
	}
	for _, k := range allKeys {
		for _, form := range []string{k, base64.StdEncoding.EncodeToString([]byte(k)), hex.EncodeToString([]byte(k))} {
			for name, text := range map[string]string{"logs": logText, "responses": respText, "database": dbText} {
				if n := strings.Count(text, form); n != 0 {
					i := strings.Index(text, form)
					t.Errorf("%s: %d hits of %q, e.g. …%s…", name, n, form, text[max(0, i-200):min(len(text), i+len(form)+50)])
				}
			}
		}
	}
}

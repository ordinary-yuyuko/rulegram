package llmupstreams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/logx"
	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

const (
	invModel   = "gpt-invoke-1"
	invMark    = "CONTENT-MARK-buy-cheap-coins"
	invContent = `{"text":"` + invMark + `"}`
	invOption  = "OPTION-MARK-spam"
)

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Split(strings.TrimSpace(l.b.String()), "\n")
}

func (l *logBuf) has(level, msg string) bool {
	for _, ln := range l.lines() {
		if strings.Contains(ln, "level="+level) && strings.Contains(ln, msg) {
			return true
		}
	}
	return false
}

type invEnv struct {
	*tplEnv
	logs *logBuf
}

func invSetup(t *testing.T) *invEnv {
	t.Helper()
	e := tplSetup(t)
	e.fake.SetKeys(fakellm.Key)
	logs := &logBuf{}
	e.svc.o.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: logx.LevelTrace}))
	return &invEnv{tplEnv: e, logs: logs}
}

func (e *invEnv) platform(t *testing.T, protocol, baseURL, key string) (int64, int64) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	c := store.LLMUpstream{Name: "p" + now.Format("150405.000000000"), Protocol: protocol, BaseURL: baseURL, Enabled: true, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateLLMUpstream(ctx, e.db, &c); err != nil {
		t.Fatal(err)
	}
	c.KeyCiphertext = e.key.Seal(secrets.LLMUpstreamOwner(c.ID), []byte(key))
	if err := store.UpdateLLMUpstream(ctx, e.db, &c, "key_ciphertext"); err != nil {
		t.Fatal(err)
	}
	m := store.LLMUpstreamPreset{LLMUpstreamID: c.ID, DisplayName: "m", ModelID: invModel, ExtraParams: "{}", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateLLMUpstreamPreset(ctx, e.db, &m); err != nil {
		t.Fatal(err)
	}
	return c.ID, m.ID
}

func invQuestions() []llmclient.Question {
	return []llmclient.Question{
		{ID: "is_ad", Type: llmclient.TypeYesNo, Instructions: "Is this an ad?"},
		{ID: "kind", Type: llmclient.TypeChoice, Instructions: "Which kind?", Options: []llmclient.Option{{Name: invOption}, {Name: "other"}}},
	}
}

func platformReq(gid, cid, pid int64) InvokeRequest {
	return InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: cid},
		Model: ModelChoice{PresetID: pid}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	}
}

func (e *invEnv) usage(t *testing.T) []store.UsageRecord {
	t.Helper()
	var rows []store.UsageRecord
	if err := e.db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func (e *invEnv) decisions() int {
	n := 0
	for _, r := range e.fake.Requests() {
		if r.Method == "POST" {
			n++
		}
	}
	return n
}

func TestInvokeToolModeMark(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	req := platformReq(gid, cid, pid)
	mark := func(rev int64) string { return kv.ToolModeKey('p', cid, rev, invModel) }

	e.fake.SetStructured(fakellm.StructuredReject400)
	res, err := e.svc.Invoke(ctx, req)
	if err != nil || res.Answers["is_ad"].Yes != true || res.Answers["kind"].Choice != invOption || res.KeyType != KeyTypePlatform {
		t.Fatalf("switch: %+v %v", res, err)
	}
	rows := e.usage(t)
	if e.decisions() != 2 || len(rows) != 2 || rows[0].Outcome != llmclient.KindBadRequest || rows[1].Outcome != store.OutcomeOK {
		t.Fatalf("rows %+v", rows)
	}
	if rows[0].Source != "blueprint" || rows[1].Source != "blueprint" {
		t.Fatalf("sources %q %q", rows[0].Source, rows[1].Source)
	}
	if !e.mr.Exists(mark(0)) || !e.logs.has("INFO", "switched to tool calling") {
		t.Fatal("mark not written")
	}

	if _, err := e.svc.Invoke(ctx, req); err != nil || e.decisions() != 3 {
		t.Fatalf("with mark: %v, %d requests", err, e.decisions())
	}

	if err := store.BumpLLMUpstreamRev(ctx, e.db, cid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Invoke(ctx, req); err != nil || e.decisions() != 5 || !e.mr.Exists(mark(1)) {
		t.Fatalf("after rev bump: %v, %d requests", err, e.decisions())
	}

	e.fake.SetTool(fakellm.ToolReject422)
	_, err = e.svc.Invoke(ctx, req)
	var ue *llmclient.Error
	if !errors.As(err, &ue) || ue.Status != 422 || e.decisions() != 6 || e.mr.Exists(mark(1)) {
		t.Fatalf("tool also failed: %v, %d requests, mark %v", err, e.decisions(), e.mr.Exists(mark(1)))
	}
	if !e.logs.has("INFO", "mark removed") {
		t.Fatal("no info log for removed mark")
	}
	e.fake.SetTool(fakellm.ToolCall)
	if _, err := e.svc.Invoke(ctx, req); err != nil || e.decisions() != 8 {
		t.Fatalf("structured first again: %v, %d requests", err, e.decisions())
	}
	if n := len(e.usage(t)); n != e.decisions() {
		t.Fatalf("usage %d != requests %d", n, e.decisions())
	}
}

func TestInvokeGroupLLMUpstreamMarkRevZero(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	tid := e.template(t, "t", e.fake.AnthropicURL())
	if err := e.db.Model(&store.LLMUpstreamTemplate{}).Where("id = ?", tid).Update("protocol", store.ProtocolAnthropic).Error; err != nil {
		t.Fatal(err)
	}
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	e.fake.SetStructured(fakellm.StructuredIgnorePlain)
	res, err := e.svc.Invoke(ctx, InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID},
		Model: ModelChoice{ModelID: "claude-x"}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	})
	if err != nil || res.KeyType != KeyTypeGroup || res.Model != "claude-x" || res.Protocol != llmclient.ProtocolAnthropic {
		t.Fatalf("invoke: %+v %v", res, err)
	}
	if !e.mr.Exists(kv.ToolModeKey('g', gc.ID, 0, "claude-x")) {
		t.Fatal("group mark missing")
	}
	rows := e.usage(t)
	if len(rows) != 2 || rows[0].Outcome != llmclient.KindUnparseable || rows[0].KeyType != KeyTypeGroup || rows[0].LLMUpstreamKind != store.LLMUpstreamKindGroup {
		t.Fatalf("rows %+v", rows)
	}
}

func TestInvokeValkeyDown(t *testing.T) {
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.mr.Close()
	if _, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid)); err != nil {
		t.Fatal(err)
	}
	if !e.logs.has("WARN", "read tool mode mark failed") {
		t.Fatal("no warn")
	}
}

func TestInvokeUsageRecord(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.SetUsage(true, "gpt-actual")
	req := platformReq(gid, cid, pid)
	req.TaskRef = "task-1"
	res, err := e.svc.Invoke(ctx, req)
	if err != nil || res.Model != "gpt-actual" || res.InputTokens == nil || *res.InputTokens != 120 || *res.OutputTokens != 12 {
		t.Fatalf("invoke: %+v %v", res, err)
	}
	rows := e.usage(t)
	if len(rows) != 1 {
		t.Fatalf("rows %d", len(rows))
	}
	r := rows[0]
	if r.GroupID != gid || r.LLMUpstreamKind != store.LLMUpstreamKindPlatform || r.LLMUpstreamID != cid || r.RequestedModel != invModel ||
		r.ResponseModel == nil || *r.ResponseModel != "gpt-actual" || r.KeyType != KeyTypePlatform ||
		*r.InputTokens != 120 || *r.OutputTokens != 12 || r.Outcome != store.OutcomeOK ||
		r.UpstreamStatus == nil || *r.UpstreamStatus != 200 || r.TaskRef == nil || *r.TaskRef != "task-1" {
		t.Fatalf("row %+v", r)
	}

	for _, c := range []string{"", "  ", "{}", " { } ", `"text"`, "[]", "null", "{"} {
		bad := req
		bad.Content = json.RawMessage(c)
		res, err := e.svc.Invoke(ctx, bad)
		var rej *Rejection
		if !errors.As(err, &rej) || rej.Reason != ReasonContentEmpty || len(e.usage(t)) != 1 {
			t.Fatalf("content %q rejected: %v", c, err)
		}
		if res.Requests != 0 || res.KeyType != KeyTypePlatform {
			t.Fatalf("content %q result %+v", c, res)
		}
	}
	if rows[0].Source != "blueprint" {
		t.Fatalf("source %q", rows[0].Source)
	}

	e2 := invSetup(t)
	gid2 := e2.group(t, -100)
	cid2, pid2 := e2.platform(t, store.ProtocolOpenAI, e2.fake.OpenAIURL(), fakellm.Key)
	e2.fake.SetStructured(fakellm.StructuredReject400)
	dry := platformReq(gid2, cid2, pid2)
	dry.Source = "dry_run"
	if _, err := e2.svc.Invoke(ctx, dry); err != nil {
		t.Fatal(err)
	}
	if rs := e2.usage(t); len(rs) != 2 || rs[0].Source != "dry_run" || rs[1].Source != "dry_run" {
		t.Fatalf("dry rows %+v", rs)
	}
	if !e.logs.has("DEBUG", "invoke rejected") {
		t.Fatal("no debug log for rejection")
	}
}

func TestInvokeCanceledAfterSend(t *testing.T) {
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	arrived := make(chan struct{}, 1)
	e.fake.Script(fakellm.Step{Delay: 10 * time.Second, Arrived: arrived})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-arrived; cancel() }()
	_, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	rows := e.usage(t)
	if len(rows) != 1 || rows[0].Outcome != store.OutcomeCanceled || rows[0].UpstreamStatus != nil {
		t.Fatalf("rows %+v", rows)
	}
}

func TestInvokeCallerDeadline(t *testing.T) {
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Delay: 10 * time.Second})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
}

func TestInvokeUsageWriteFails(t *testing.T) {
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	if err := e.db.Migrator().DropTable(&store.UsageRecord{}); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	if err != nil || res.Answers["kind"].Choice != invOption {
		t.Fatalf("invoke: %+v %v", res, err)
	}
	if !e.logs.has("ERROR", "write usage records") {
		t.Fatal("no error log")
	}
}

func TestInvokeCopiedCiphertext(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	a, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	b, pb := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "sk-other-key-000000")
	ca, err := store.GetLLMUpstream(ctx, e.db, a)
	if err != nil {
		t.Fatal(err)
	}
	cb := store.LLMUpstream{ID: b, KeyCiphertext: ca.KeyCiphertext}
	if err := store.UpdateLLMUpstream(ctx, e.db, &cb, "key_ciphertext"); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Invoke(ctx, platformReq(gid, b, pb))
	var rej *Rejection
	var ue *llmclient.Error
	if err == nil || errors.As(err, &rej) || errors.As(err, &ue) {
		t.Fatalf("err %v", err)
	}
	if len(e.fake.Requests()) != 0 || len(e.usage(t)) != 0 || !e.logs.has("ERROR", "decrypt LLM upstream key failed") {
		t.Fatal("request sent or no error log")
	}
}

func TestInvokeLogsHideSecrets(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	req := platformReq(gid, cid, pid)
	if _, err := e.svc.Invoke(ctx, req); err != nil {
		t.Fatal(err)
	}
	e.fake.Script(fakellm.Step{Status: 413, Body: `{"error":"SNIPPET-MARK"}`})
	_, err := e.svc.Invoke(ctx, req)
	var ue *llmclient.Error
	if !errors.As(err, &ue) || ue.Kind != llmclient.KindBadRequest {
		t.Fatalf("err %v", err)
	}
	e.fake.SetStructured(fakellm.StructuredReject400)
	if _, err := e.svc.Invoke(ctx, req); err != nil {
		t.Fatal(err)
	}
	if !e.logs.has("WARN", "upstream error") {
		t.Fatal("no warn for upstream error")
	}
	sawSnippet := false
	for _, ln := range e.logs.lines() {
		for _, s := range []string{fakellm.Key, invMark, invOption, "Bearer", "Is this an ad?"} {
			if strings.Contains(ln, s) {
				t.Fatalf("log leaks %q: %s", s, ln)
			}
		}
		if strings.Contains(ln, "SNIPPET-MARK") {
			sawSnippet = true
			if !strings.Contains(ln, "level=DEBUG") {
				t.Fatalf("snippet outside debug: %s", ln)
			}
		}
	}
	if !sawSnippet {
		t.Fatal("snippet not logged at debug")
	}
}

func TestDeleteLLMUpstream(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	req := platformReq(gid, cid, pid)
	if _, err := e.svc.Invoke(ctx, req); err != nil {
		t.Fatal(err)
	}

	if err := e.svc.DeleteLLMUpstream(ctx, cid); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetLLMUpstream(ctx, e.db, cid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	if presets, err := store.ListLLMUpstreamPresets(ctx, e.db, cid); err != nil || len(presets) != 0 {
		t.Fatalf("presets left: %+v %v", presets, err)
	}
	if n := len(e.usage(t)); n != 1 {
		t.Fatalf("usage rows = %d", n)
	}

	sent := len(e.fake.Requests())
	_, err := e.svc.Invoke(ctx, req)
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Reason != ReasonLLMUpstreamNotFound || len(e.fake.Requests()) != sent || len(e.usage(t)) != 1 {
		t.Fatalf("invoke after delete: %v", err)
	}
	if err := e.svc.DeleteLLMUpstream(ctx, cid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestInvokeErrorResult(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	up, err := store.GetLLMUpstream(ctx, e.db, cid)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	if err != nil || res.LLMUpstreamName != up.Name {
		t.Fatalf("ok result %+v %v", res, err)
	}
	e.fake.Script(fakellm.Step{Status: 503, Body: `{"error":"down"}`})
	res, err = e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var ue *llmclient.Error
	if !errors.As(err, &ue) {
		t.Fatalf("err %v", err)
	}
	if res.Requests != 1 || res.Duration <= 0 || res.KeyType != KeyTypePlatform || res.Model != invModel || res.Answers != nil || res.LLMUpstreamName != up.Name || string(res.Response) != `{"error":"down"}` {
		t.Fatalf("result %+v", res)
	}

	req := platformReq(gid, cid, pid)
	req.Model.ExtraParams = json.RawMessage(`{"temperature":1}`)
	res, err = e.svc.Invoke(ctx, req)
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Reason != ReasonParamsNotInPreset {
		t.Fatalf("err %v", err)
	}
	if res.Requests != 0 || res.Duration != 0 || res.KeyType != KeyTypePlatform || res.Model != invModel || res.LLMUpstreamName != up.Name {
		t.Fatalf("rejected result %+v", res)
	}

	res, err = e.svc.Invoke(ctx, InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: 999999},
		Model: ModelChoice{ModelID: "m-x"}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	})
	if !errors.As(err, &rej) || rej.Reason != ReasonLLMUpstreamNotFound || res.Requests != 0 || res.KeyType != KeyTypeGroup || res.Model != "m-x" || res.LLMUpstreamName != "" {
		t.Fatalf("not found: %+v %v", res, err)
	}
}

var invImages = []llmclient.Image{{Ref: "img_1", PNG: []byte("\x89PNG-1")}}

func (e *invEnv) allowImages(t *testing.T, cid int64, allow bool) {
	t.Helper()
	if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", cid).Update("allow_images", allow).Error; err != nil {
		t.Fatal(err)
	}
}

func TestInvokeImagesNotAllowed(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	req := platformReq(gid, cid, pid)
	req.Images = invImages
	_, err := e.svc.Invoke(ctx, req)
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Reason != ReasonImagesNotAllowed || len(e.fake.Requests()) != 0 || len(e.usage(t)) != 0 {
		t.Fatalf("not allowed: %v requests=%d usage=%d", err, len(e.fake.Requests()), len(e.usage(t)))
	}
	e.allowImages(t, cid, true)
	if _, err := e.svc.Invoke(ctx, req); err != nil {
		t.Fatal(err)
	}
	r := e.fake.Requests()
	if len(r) != 1 || len(fakellm.Images(r[0].Body, fakellm.ProtocolOpenAI)) != 1 || len(e.usage(t)) != 1 {
		t.Fatalf("allowed: requests=%d usage=%d", len(r), len(e.usage(t)))
	}
}

func TestInvokeImagesUpstreamRejects(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.allowImages(t, cid, true)
	e.fake.Script(fakellm.Step{Status: 400, Body: `{"error":{"message":"images unsupported"}}`, Repeat: true})
	req := platformReq(gid, cid, pid)
	req.Images = invImages
	if _, err := e.svc.Invoke(ctx, req); err == nil {
		t.Fatal("want error")
	}
	r := e.fake.Requests()
	if len(r) == 0 {
		t.Fatal("nothing sent")
	}
	for _, rq := range r {
		if len(fakellm.Images(rq.Body, fakellm.ProtocolOpenAI)) != 1 {
			t.Fatalf("request without image: %s", rq.Body)
		}
	}
}

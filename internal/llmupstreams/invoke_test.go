package llmupstreams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/backoff"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/logx"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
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
		if r.Method == http.MethodPost {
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
	ctx := context.Background()
	gid := e.group(t, -100)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	e.mr.Close()
	if _, err := e.svc.Invoke(ctx, InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID},
		Model: ModelChoice{ModelID: invModel}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	}); err != nil {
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
		var rej *RejectionError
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
	var rej *RejectionError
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
	var rej *RejectionError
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
	if _, ok := errors.AsType[*llmclient.Error](err); !ok {
		t.Fatalf("err %v", err)
	}
	if res.Requests != 1 || res.Duration <= 0 || res.KeyType != KeyTypePlatform || res.Model != invModel || res.Answers != nil || res.LLMUpstreamName != up.Name || string(res.Response) != `{"error":"down"}` {
		t.Fatalf("result %+v", res)
	}

	req := platformReq(gid, cid, pid)
	req.Model.ExtraParams = json.RawMessage(`{"temperature":1}`)
	res, err = e.svc.Invoke(ctx, req)
	var rej *RejectionError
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
	var rej *RejectionError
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

type fakeSleep struct {
	mu    sync.Mutex
	waits []time.Duration
	hook  func()
	ff    func(time.Duration)
}

func (f *fakeSleep) sleep(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	f.waits = append(f.waits, d)
	hook := f.hook
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if d <= 0 {
		return nil
	}
	if dl, ok := ctx.Deadline(); ok && time.Now().Add(d).After(dl) {
		return backoff.ErrTooLong
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.ff != nil {
		f.ff(d)
	}
	return nil
}

func retrySetup(t *testing.T) (*invEnv, *fakeSleep) {
	t.Helper()
	e := invSetup(t)
	fs := &fakeSleep{ff: e.mr.FastForward}
	e.svc.o.Defaults = Effective{MaxRetries: 2, Backoff: time.Second}
	e.svc.o.Sleep = fs.sleep
	return e, fs
}

func fail503() fakellm.Step { return fakellm.Step{Status: 503, Body: `{"error":"down"}`} }

func outcomes(as []Attempt) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Outcome)
	}
	return out
}

func TestInvokeRetrySucceeds(t *testing.T) {
	e, fs := retrySetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fail503(), fail503())
	res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	if err != nil || res.Answers["is_ad"].Yes != true {
		t.Fatalf("invoke = %+v %v", res, err)
	}
	if got := outcomes(res.Attempts); !reflect.DeepEqual(got, []string{llmclient.KindUpstreamError, llmclient.KindUpstreamError, store.OutcomeOK}) {
		t.Fatalf("attempts = %v", got)
	}
	var sum time.Duration
	for _, a := range res.Attempts {
		if a.StartedAt.IsZero() || a.Requests != 1 || a.Stop != "" {
			t.Fatalf("attempt = %+v", a)
		}
		sum += a.Duration
	}
	if res.Requests != 3 || res.Duration != sum || len(e.usage(t)) != 3 || e.decisions() != 3 {
		t.Fatalf("requests %d duration %v/%v usage %d", res.Requests, res.Duration, sum, len(e.usage(t)))
	}
	if !reflect.DeepEqual(fs.waits, []time.Duration{time.Second, 2 * time.Second}) {
		t.Fatalf("waits = %v", fs.waits)
	}
}

func TestInvokeRetriesExhausted(t *testing.T) {
	e, _ := retrySetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	st := fail503()
	st.Repeat = true
	e.fake.Script(st)
	res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	ue := &llmclient.Error{}
	ok := errors.As(err, &ue)
	if !ok || ue.Kind != llmclient.KindUpstreamError {
		t.Fatalf("err = %#v", err)
	}
	if len(res.Attempts) != 3 || res.Attempts[2].Stop != StopRetriesExhausted || res.Attempts[0].Stop != "" || res.Requests != 3 || len(e.usage(t)) != 3 {
		t.Fatalf("res = %+v", res)
	}
}

func TestInvokeNoRetryKinds(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
		step *fakellm.Step
		kind string
	}{
		{"invalid_key", "wrong-key", nil, llmclient.KindInvalidKey},
		{"bad_request", fakellm.Key, &fakellm.Step{Status: 400, Body: `{"error":{"message":"bad"}}`, Repeat: true}, llmclient.KindBadRequest},
		{"unparseable", fakellm.Key, &fakellm.Step{Status: 200, Body: `not json`, Repeat: true}, llmclient.KindUnparseable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, fs := retrySetup(t)
			gid := e.group(t, -100)
			cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), tc.key)
			if tc.step != nil {
				e.fake.Script(*tc.step)
			}
			res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
			var ue *llmclient.Error
			if !errors.As(err, &ue) || ue.Kind != tc.kind {
				t.Fatalf("err = %v", err)
			}
			if len(res.Attempts) != 1 || res.Attempts[0].Outcome != tc.kind || res.Attempts[0].Stop != "" || len(fs.waits) != 0 {
				t.Fatalf("attempts = %+v waits %v", res.Attempts, fs.waits)
			}
			if res.Attempts[0].Requests != e.decisions() || len(e.usage(t)) != e.decisions() {
				t.Fatalf("requests %d decisions %d usage %d", res.Attempts[0].Requests, e.decisions(), len(e.usage(t)))
			}
		})
	}
}

func TestInvokeRetryAfter(t *testing.T) {
	e, fs := retrySetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"3"}}, Body: `{}`})
	res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	if err != nil || !reflect.DeepEqual(fs.waits, []time.Duration{3 * time.Second}) {
		t.Fatalf("err %v waits %v", err, fs.waits)
	}
	if len(res.Attempts) != 2 || res.Attempts[0].RetryAfter != 3*time.Second || res.Attempts[0].Outcome != llmclient.KindRateLimited {
		t.Fatalf("attempts = %+v", res.Attempts)
	}
}

func TestInvokeRetryAfterExceedsDeadline(t *testing.T) {
	e, _ := retrySetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Status: 429, Header: http.Header{"Retry-After": {"600"}}, Body: `{}`})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	if _, ok := errors.AsType[*llmclient.Error](err); !ok {
		t.Fatalf("err = %#v", err)
	}
	if len(res.Attempts) != 1 || res.Attempts[0].Stop != StopWaitExceedsDeadline || e.decisions() != 1 {
		t.Fatalf("attempts = %+v", res.Attempts)
	}
}

func TestInvokeSwitchThenRetry(t *testing.T) {
	e, _ := retrySetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fakellm.Step{Status: 400, Body: `{"error":{"message":"unsupported"}}`}, fail503())
	res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Attempts) != 2 || res.Attempts[0].Requests != 2 || res.Attempts[0].Outcome != llmclient.KindUpstreamError || res.Attempts[1].Requests != 1 {
		t.Fatalf("attempts = %+v", res.Attempts)
	}
	if e.decisions() != 3 || len(e.fake.ToolChoices()) != 1 || res.Requests != 3 || len(e.usage(t)) != 3 {
		t.Fatalf("decisions %d tool requests %d", e.decisions(), len(e.fake.ToolChoices()))
	}
}

func TestInvokeUsagePerAttempt(t *testing.T) {
	e, fs := retrySetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fail503())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fs.hook = cancel
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	if !errors.Is(err, context.Canceled) && err == nil {
		t.Fatalf("err = %v", err)
	}
	if rows := e.usage(t); len(rows) != 1 || rows[0].Outcome != llmclient.KindUpstreamError || e.decisions() != 1 || len(res.Attempts) != 1 {
		t.Fatalf("rows %+v decisions %d attempts %+v", rows, e.decisions(), res.Attempts)
	}
}

func TestInvokeZeroDefaultsNoRetry(t *testing.T) {
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.fake.Script(fail503())
	res, err := e.svc.Invoke(context.Background(), platformReq(gid, cid, pid))
	if err == nil || e.decisions() != 1 || len(res.Attempts) != 1 || res.Attempts[0].Stop != StopRetriesExhausted {
		t.Fatalf("res %+v err %v decisions %d", res, err, e.decisions())
	}
}

func TestInvokePerLLMUpstreamRetry(t *testing.T) {
	ctx := context.Background()
	e, _ := retrySetup(t)
	gid := e.group(t, -100)

	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	if _, err := e.svc.UpdateLLMUpstream(ctx, 1, cid, UpdateLLMUpstreamInput{Retry: &RetrySettings{MaxRetries: new(0)}}); err != nil {
		t.Fatal(err)
	}
	e.fake.Script(fail503())
	res, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	if err == nil || e.decisions() != 1 || len(res.Attempts) != 1 {
		t.Fatalf("no retry: res %+v err %v decisions %d", res, err, e.decisions())
	}

	e.svc.o.Defaults.Timeout = 100 * time.Millisecond
	slow, spid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	if _, err := e.svc.UpdateLLMUpstream(ctx, 1, slow, UpdateLLMUpstreamInput{Retry: &RetrySettings{TimeoutMS: new(int64(1000)), MaxRetries: new(0)}}); err != nil {
		t.Fatal(err)
	}
	e.fake.Script(fakellm.Step{Delay: 400 * time.Millisecond})
	if res, err := e.svc.Invoke(ctx, platformReq(gid, slow, spid)); err != nil {
		t.Fatalf("own timeout: res %+v err %v", res, err)
	}

	e.svc.o.Defaults.Timeout = 0
	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key, Retry: &RetrySettings{MaxRetries: new(1)}})
	if err != nil {
		t.Fatal(err)
	}
	before := e.decisions()
	e.fake.Script(fail503(), fail503())
	res, err = e.svc.Invoke(ctx, InvokeRequest{
		GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID},
		Model: ModelChoice{ModelID: invModel}, Content: json.RawMessage(invContent), Questions: invQuestions(),
	})
	if err == nil || len(res.Attempts) != 2 || e.decisions()-before != 2 {
		t.Fatalf("group: res %+v err %v decisions %d", res, err, e.decisions()-before)
	}
}

func calls(n int64) QuotaSettings {
	return QuotaSettings{Unit: new(QuotaUnitCalls), Period: new(QuotaPeriodWeek), Limit: new(n)}
}
func tokens(n int64) QuotaSettings {
	return tokensIn(QuotaPeriodWeek, n, n, QuotaNoLimit)
}
func tokensIn(period string, in, out, cache int64) QuotaSettings {
	return QuotaSettings{Unit: new(QuotaUnitTokens), Period: new(period), InputTokens: new(in), OutputTokens: new(out), CacheTokens: new(cache)}
}

func (e *invEnv) setDefaultQuota(t *testing.T, cid int64, q QuotaSettings) {
	t.Helper()
	if _, err := e.svc.UpdateLLMUpstream(context.Background(), 1, cid, UpdateLLMUpstreamInput{Quota: &q}); err != nil {
		t.Fatal(err)
	}
}

func (e *invEnv) setGroupQuota(t *testing.T, cid, gid int64, q QuotaSettings) {
	t.Helper()
	if _, err := e.svc.SetGroupQuota(context.Background(), 1, cid, gid, q); err != nil {
		t.Fatal(err)
	}
}

func quotaErr(t *testing.T, err error) *QuotaError {
	t.Helper()
	var qe *QuotaError
	if !errors.As(err, &qe) {
		t.Fatalf("want *QuotaError, got %v", err)
	}
	return qe
}

func nextMonday(now time.Time) time.Time {
	s, n := PeriodBounds(now, QuotaPeriodWeek, time.UTC)
	_ = s
	return n
}

func (e *invEnv) invokeN(t *testing.T, req InvokeRequest, n int) {
	t.Helper()
	for i := range n {
		if _, err := e.svc.Invoke(context.Background(), req); err != nil {
			t.Fatalf("invoke %d: %v", i+1, err)
		}
	}
}

func TestInvokeQuotaCalls(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	now := time.Now()
	e.svc.o.Clock = func() time.Time { return now }
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.setDefaultQuota(t, cid, calls(3))
	req := platformReq(gid, cid, pid)

	e.fake.Script(fail503())
	if _, err := e.svc.Invoke(ctx, req); err == nil {
		t.Fatal("want failure")
	}
	e.invokeN(t, req, 3)
	_, err := e.svc.Invoke(ctx, req)
	qe := quotaErr(t, err)
	if !qe.ResetAt.Equal(nextMonday(now)) || qe.Unit != QuotaUnitCalls || qe.Limit != 3 || qe.Used != 3 {
		t.Fatalf("quota error = %+v", qe)
	}
	if e.decisions() != 4 || len(e.usage(t)) != 4 {
		t.Fatalf("requests %d usage %d", e.decisions(), len(e.usage(t)))
	}

	e.svc.o.Clock = func() time.Time { return nextMonday(now) }
	e.invokeN(t, req, 1)
}

func TestInvokeQuotaTokens(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.setDefaultQuota(t, cid, tokens(200))
	req := platformReq(gid, cid, pid)
	e.fake.SetUsage(false, "")
	e.invokeN(t, req, 3)
	e.fake.SetUsage(true, "")
	e.invokeN(t, req, 2)
	_, err := e.svc.Invoke(ctx, req)
	if qe := quotaErr(t, err); qe.Unit != QuotaUnitTokens || qe.Meter != MeterInputTokens || qe.Used != 240 || qe.Limit != 200 {
		t.Fatalf("quota error = %+v", qe)
	}
}

func TestInvokeQuotaTokenKinds(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	req := platformReq(gid, cid, pid)
	e.fake.SetUsage(true, "")

	e.setDefaultQuota(t, cid, tokensIn(QuotaPeriodWeek, QuotaNoLimit, 24, QuotaNoLimit))
	e.invokeN(t, req, 2)
	_, err := e.svc.Invoke(ctx, req)
	if qe := quotaErr(t, err); qe.Meter != MeterOutputTokens || qe.Used != 24 || qe.Limit != 24 {
		t.Fatalf("output: %+v", qe)
	}

	e.setDefaultQuota(t, cid, tokensIn(QuotaPeriodWeek, QuotaNoLimit, QuotaNoLimit, 0))
	_, err = e.svc.Invoke(ctx, req)
	if qe := quotaErr(t, err); qe.Meter != MeterCacheTokens || qe.Used != 0 || qe.Limit != 0 {
		t.Fatalf("cache 0: %+v", qe)
	}

	e.setDefaultQuota(t, cid, tokensIn(QuotaPeriodWeek, 1000, QuotaNoLimit, 1))
	e.invokeN(t, req, 1)
}

func TestInvokeQuotaSettingsChange(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	ex := e.group(t, -200)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.setDefaultQuota(t, cid, calls(1))
	e.setGroupQuota(t, cid, ex, calls(2))
	req, exReq := platformReq(gid, cid, pid), platformReq(ex, cid, pid)
	e.invokeN(t, req, 1)
	e.invokeN(t, exReq, 2)
	for _, r := range []InvokeRequest{req, exReq} {
		if _, err := e.svc.Invoke(ctx, r); err == nil {
			t.Fatal("want quota error")
		}
	}
	e.setDefaultQuota(t, cid, calls(2))
	e.invokeN(t, req, 1)
	quotaErr(t, func() error { _, err := e.svc.Invoke(ctx, exReq); return err }())

	month := calls(2)
	month.Period = new(QuotaPeriodMonth)
	e.setDefaultQuota(t, cid, month)
	quotaErr(t, func() error { _, err := e.svc.Invoke(ctx, req); return err }())

	e.setDefaultQuota(t, cid, tokens(1000))
	e.invokeN(t, req, 1)
	quotaErr(t, func() error { _, err := e.svc.Invoke(ctx, exReq); return err }())

	e.setDefaultQuota(t, cid, QuotaSettings{})
	e.invokeN(t, req, 1)
	quotaErr(t, func() error { _, err := e.svc.Invoke(ctx, exReq); return err }())
}

func TestInvokeQuotaExceptions(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	now := time.Now()
	e.svc.o.Clock = func() time.Time { return now }
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)

	unl := e.group(t, -100)
	e.setDefaultQuota(t, cid, calls(1))
	e.setGroupQuota(t, cid, unl, QuotaSettings{})
	e.invokeN(t, platformReq(unl, cid, pid), 3)

	e.setDefaultQuota(t, cid, QuotaSettings{})
	c := e.group(t, -200)
	free := e.group(t, -300)
	e.setGroupQuota(t, cid, c, calls(3))
	e.invokeN(t, platformReq(c, cid, pid), 3)
	quotaErr(t, func() error { _, err := e.svc.Invoke(ctx, platformReq(c, cid, pid)); return err }())
	e.invokeN(t, platformReq(free, cid, pid), 4)

	month := tokens(1000)
	month.Period = new(QuotaPeriodMonth)
	e.setDefaultQuota(t, cid, month)
	g := e.group(t, -400)
	e.setGroupQuota(t, cid, g, calls(5))
	e.invokeN(t, platformReq(g, cid, pid), 5)
	_, err := e.svc.Invoke(ctx, platformReq(g, cid, pid))
	if qe := quotaErr(t, err); qe.Unit != QuotaUnitCalls || qe.Limit != 5 || !qe.ResetAt.Equal(nextMonday(now)) {
		t.Fatalf("quota error = %+v", qe)
	}
}

func TestInvokeQuotaRejectsFirst(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	zg := e.group(t, -200)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", cid).Update("key_ciphertext", []byte("garbage-ciphertext-xxxxxxxxxxxxxxxx")).Error; err != nil {
		t.Fatal(err)
	}
	e.setDefaultQuota(t, cid, calls(0))
	e.setGroupQuota(t, cid, zg, QuotaSettings{Limit: new(int64(0))})
	_, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	if qe := quotaErr(t, err); qe.Limit != 0 || qe.Used != 0 {
		t.Fatalf("quota error = %+v", qe)
	}
	_, err = e.svc.Invoke(ctx, platformReq(zg, cid, pid))
	var rej *RejectionError
	if !errors.As(err, &rej) || rej.Reason != ReasonQuotaZero {
		t.Fatalf("zero: %v", err)
	}
	if e.decisions() != 0 || len(e.usage(t)) != 0 {
		t.Fatalf("requests %d usage %d", e.decisions(), len(e.usage(t)))
	}
}

func TestInvokeQuotaUsageQueryFails(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.setDefaultQuota(t, cid, calls(3))
	if err := e.db.Migrator().RenameTable("usage_records", "usage_records_gone"); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var qe *QuotaError
	var rej *RejectionError
	if err == nil || errors.As(err, &qe) || errors.As(err, &rej) || e.decisions() != 0 {
		t.Fatalf("err = %v, requests %d", err, e.decisions())
	}
}

func TestInvokeQuotaGroupLLMUpstream(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	e.setDefaultQuota(t, cid, calls(1))
	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	if gc.ID != cid {
		if err := e.db.Exec("UPDATE group_llm_upstreams SET id = ? WHERE id = ?", cid, gc.ID).Error; err != nil {
			t.Fatal(err)
		}
	}
	greq := InvokeRequest{GroupID: gid, LLMUpstream: LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: cid}, Model: ModelChoice{ModelID: invModel}, Content: json.RawMessage(invContent), Questions: invQuestions()}
	e.invokeN(t, greq, 3)
	e.invokeN(t, platformReq(gid, cid, pid), 1)
}

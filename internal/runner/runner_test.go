package runner_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/intake"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/profiles"
	"github.com/ordinary-yuyuko/rulegram/internal/queue"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/runner"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

type logEntry struct {
	msg   string
	level slog.Level
	attrs map[string]any
}

type logSink struct {
	mu      sync.Mutex
	entries []logEntry
	attrs   []slog.Attr
	root    *logSink
}

func (s *logSink) Enabled(context.Context, slog.Level) bool { return true }
func (s *logSink) WithGroup(string) slog.Handler            { return s }
func (s *logSink) WithAttrs(a []slog.Attr) slog.Handler {
	root := s.root
	if root == nil {
		root = s
	}
	return &logSink{root: root, attrs: append(append([]slog.Attr(nil), s.attrs...), a...)}
}
func (s *logSink) Handle(_ context.Context, r slog.Record) error {
	root := s.root
	if root == nil {
		root = s
	}
	e := logEntry{msg: r.Message, level: r.Level, attrs: map[string]any{}}
	for _, a := range s.attrs {
		e.attrs[a.Key] = a.Value.Any()
	}
	r.Attrs(func(a slog.Attr) bool { e.attrs[a.Key] = a.Value.Any(); return true })
	root.mu.Lock()
	root.entries = append(root.entries, e)
	root.mu.Unlock()
	return nil
}

func (s *logSink) executed() []logEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []logEntry
	for _, e := range s.entries {
		if e.msg == "runner blueprint executed" {
			out = append(out, e)
		}
	}
	return out
}

func (s *logSink) has(msg string) *logEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].msg == msg {
			return &s.entries[i]
		}
	}
	return nil
}

type serving struct{}

func (serving) IsServing(context.Context, *store.Group) (bool, error) { return true, nil }

type recordSink struct {
	mu     sync.Mutex
	traces []records.Trace
	err    error
}

func (r *recordSink) WriteRecord(ctx context.Context, t records.Trace) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	r.traces = append(r.traces, t)
	return nil
}

type profileStub struct {
	calls int
}

func (p *profileStub) Get(_ context.Context, _ profiles.Kind, _ string) profiles.Result {
	p.calls++
	return profiles.Result{Data: json.RawMessage(`{"bio":"hi"}`), Status: profiles.StatusOK, FetchedAt: time.Now()}
}

type invoker func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error)

func (f invoker) Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return f(ctx, req)
}

func yes(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return llmupstreams.InvokeResult{Answers: map[string]llmclient.Answer{"spam": {Yes: true}}, Model: "m-1", Requests: 1}, nil
}

type harness struct {
	db     *gorm.DB
	mr     *miniredis.Miniredis
	kv     *kv.Store
	group  *store.Group
	folder *store.BlueprintFolder
	recs   *recordSink
	profs  *profileStub
	log    *logSink
	invoke invoker
	n      int
	tune   func(*runner.Options)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	h := &harness{db: db, mr: mr, kv: kv.NewStore(rc), recs: &recordSink{}, profs: &profileStub{}, log: &logSink{}, invoke: yes}
	h.group = &store.Group{ChatID: -1001, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := db.Create(h.group).Error; err != nil {
		t.Fatal(err)
	}
	h.folder = h.addFolder(t, "f", true)
	return h
}

func (h *harness) addFolder(t *testing.T, name string, enabled bool) *store.BlueprintFolder {
	t.Helper()
	h.n++
	f := &store.BlueprintFolder{GroupID: h.group.ID, Name: name, Position: h.n, Enabled: true, CreatedBy: 1}
	if err := h.db.Create(f).Error; err != nil {
		t.Fatal(err)
	}
	if !enabled {
		if err := h.db.Model(f).Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
	}
	return f
}

type bp struct {
	folder    *store.BlueprintFolder
	src       nodes.EventSourceConfig
	disabled  bool
	noVersion bool
	nodes     []blueprint.GraphNode
	edges     [][2]string
}

func srcCfg() nodes.EventSourceConfig {
	return nodes.EventSourceConfig{Event: nodes.EventMessage, SenderProfile: true}
}

func srcNode(c nodes.EventSourceConfig) blueprint.GraphNode {
	raw, _ := json.Marshal(c)
	return blueprint.GraphNode{ID: "src", Kind: nodes.KindEventSource, Name: "消息源", Config: raw}
}

func decisionNode(id string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: nodes.KindDecision, Name: "D" + id, Config: json.RawMessage(
		`{"llm_upstream":{"kind":"group","id":3},"model":{"model_id":"m-1"},"blocks":["message","sender"],` +
			`"questions":[{"name":"spam","type":"yes_no","instructions":"is it spam"}]}`)}
}

func recordNode(id, label string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: nodes.KindRecordSink, Name: "记录", Config: json.RawMessage(fmt.Sprintf(`{"label":%q}`, label))}
}

func (h *harness) add(t *testing.T, b bp) int64 {
	t.Helper()
	if b.folder == nil {
		b.folder = h.folder
	}
	if b.src.Event == "" {
		b.src = srcCfg()
	}
	h.n++
	raw, _ := json.Marshal(b.src)
	row := &store.Blueprint{GroupID: h.group.ID, FolderID: b.folder.ID, Position: h.n, Name: fmt.Sprintf("b%d", h.n),
		Event: b.src.Event, Enabled: true, OnFailure: "continue", CurrentVersion: 1, SourceConfig: string(raw), CreatedBy: 1}
	if err := h.db.Omit("Group", "Folder").Create(row).Error; err != nil {
		t.Fatal(err)
	}
	if b.disabled {
		if err := h.db.Model(row).Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
	}
	if b.noVersion {
		return row.ID
	}
	g := blueprint.Graph{Schema: blueprint.GraphSchemaVersion, Nodes: append([]blueprint.GraphNode{srcNode(b.src)}, b.nodes...)}
	for i, e := range b.edges {
		g.Edges = append(g.Edges, blueprint.Edge{ID: fmt.Sprint("e", i), From: blueprint.PortRef{Node: e[0], Port: nodes.PortOut}, To: blueprint.PortRef{Node: e[1], Port: nodes.PortIn}})
	}
	gj, _ := json.Marshal(g)
	v := &store.BlueprintVersion{BlueprintID: row.ID, GroupID: h.group.ID, Version: 1, Graph: string(gj), SavedBy: 1, SavedAt: time.Now()}
	if err := h.db.Omit("Group").Create(v).Error; err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func (h *harness) stage(t *testing.T, taskID string, facts nodes.MessageFacts, editDate int) {
	t.Helper()
	st := intake.Staged{
		Snapshot: material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: h.group.ChatID, Type: "supergroup"},
			Message: &material.Message{ID: 7, Text: "buy now", EditDate: editDate, From: &material.Person{ID: 9, Name: "Alice"}}},
		Facts:      nodes.Facts{Message: &facts},
		AcceptedAt: time.Now().UTC(),
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.kv.SetJSON(context.Background(), kv.TaskKey(taskID), raw, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) run(t *testing.T, taskID string) {
	t.Helper()
	o := runner.Options{DB: h.db, KV: h.kv, Groups: serving{}, Records: h.recs, Profiles: h.profs, LLMUpstreams: h.invoke, Log: slog.New(h.log)}
	if h.tune != nil {
		h.tune(&o)
	}
	r := runner.New(o)
	m := queue.NewMemory(r.Handle)
	if err := m.Enqueue(context.Background(), queue.Task{ID: taskID, Payload: queue.EventPayload{TaskID: taskID, GroupID: h.group.ID, Trigger: "auto"}}); err != nil {
		t.Fatal(err)
	}
	m.Wait()
}

func (h *harness) outcomes() map[int64]logEntry {
	out := map[int64]logEntry{}
	for _, e := range h.log.executed() {
		out[e.attrs["blueprint_id"].(int64)] = e
	}
	return out
}

func recordFlow(h *harness, t *testing.T, label string, extra ...func(*bp)) int64 {
	b := bp{src: srcCfg(), nodes: []blueprint.GraphNode{decisionNode("d"), recordNode("r", label)}, edges: [][2]string{{"src", "d"}, {"d", "r"}}}
	for _, f := range extra {
		f(&b)
	}
	return h.add(t, b)
}

func TestOrderAndSkips(t *testing.T) {
	h := newHarness(t)
	second := h.addFolder(t, "g", true)
	off := h.addFolder(t, "off", false)
	a := recordFlow(h, t, "a")
	recordFlow(h, t, "disabled", func(b *bp) { b.disabled = true })
	recordFlow(h, t, "join", func(b *bp) { b.src = nodes.EventSourceConfig{Event: nodes.EventMemberJoin} })
	recordFlow(h, t, "excluded", func(b *bp) { b.src.Exclude.Bots = true })
	recordFlow(h, t, "edits", func(b *bp) { b.src.Edits = false })
	recordFlow(h, t, "folder off", func(b *bp) { b.folder = off })
	c := recordFlow(h, t, "c", func(b *bp) { b.folder = second })
	if err := h.db.Model(&store.BlueprintFolder{}).Where("id = ?", h.folder.ID).Update("position", 99).Error; err != nil {
		t.Fatal(err)
	}
	h.stage(t, "t1", nodes.MessageFacts{SenderIsBot: true}, 0)
	h.run(t, "t1")
	var labels []string
	for _, tr := range h.recs.traces {
		labels = append(labels, *tr.Record.Label)
	}
	if strings.Join(labels, ",") != "c,a,edits" {
		t.Fatalf("labels = %v", labels)
	}
	tr := h.recs.traces[0]
	if tr.ID != fmt.Sprintf("t1-%d", c) || tr.Outcome != records.OutcomeRecorded || len(tr.Steps) != 3 || tr.Version != 1 || tr.VersionID == 0 || !tr.Facts.SenderIsBot {
		t.Fatalf("trace = %+v", tr)
	}
	if d := tr.Steps[1].Decision; d == nil || d.Answers["spam"].Yes == nil || !*d.Answers["spam"].Yes {
		t.Fatalf("decision = %+v", tr.Steps[1])
	}
	if _, ok := h.outcomes()[a]; !ok {
		t.Fatal("a not logged")
	}
}

func TestEditedSkipsWithoutEdits(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "no")
	recordFlow(h, t, "yes", func(b *bp) { b.src.Edits = true })
	h.stage(t, "t1", nodes.MessageFacts{}, 1700000000)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 || *h.recs.traces[0].Record.Label != "yes" || !h.recs.traces[0].Edited || h.recs.traces[0].EditDate == nil {
		t.Fatalf("traces = %+v", h.recs.traces)
	}
}

func TestOutcomes(t *testing.T) {
	h := newHarness(t)
	rec := recordFlow(h, t, "r")
	ended := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		if len(h.log.executed()) == 2 {
			return llmupstreams.InvokeResult{}, &llmupstreams.Rejection{Reason: "no_key"}
		}
		return yes(ctx, req)
	}
	failed := recordFlow(h, t, "f")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	o := h.outcomes()
	if o[rec].attrs["outcome"] != records.OutcomeRecorded || o[ended].attrs["outcome"] != records.OutcomeEnded || o[failed].attrs["outcome"] != records.OutcomeFailed {
		t.Fatalf("outcomes = %+v", o)
	}
	f := o[failed].attrs
	if f["category"] != runner.CategoryUnavailable || f["reason"] != "no_key" || f["node_id"] != "d" || f["task_id"] != "t1" || f["version"] != int64(1) {
		t.Fatalf("failed log = %+v", f)
	}
	if _, ok := o[rec].attrs["category"]; ok {
		t.Fatal("category on success")
	}
}

func TestFailureCategories(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		category string
		reason   string
	}{
		{"unavailable", &llmupstreams.Rejection{Reason: "params_protected"}, runner.CategoryUnavailable, "params_protected"},
		{"upstream", fmt.Errorf("wrap: %w", &llmclient.Error{Kind: llmclient.KindRateLimited}), runner.CategoryUpstream, llmclient.KindRateLimited},
		{"internal", errors.New("boom"), runner.CategoryInternal, runner.ReasonInternal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			id := recordFlow(h, t, "x")
			h.invoke = func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
				return llmupstreams.InvokeResult{Requests: 1}, c.err
			}
			h.stage(t, "t1", nodes.MessageFacts{}, 0)
			h.run(t, "t1")
			a := h.outcomes()[id].attrs
			if a["category"] != c.category || a["reason"] != c.reason {
				t.Fatalf("attrs = %+v", a)
			}
		})
	}
	t.Run("timeout", func(t *testing.T) {
		h := newHarness(t)
		id := recordFlow(h, t, "x")
		h.tune = func(o *runner.Options) { o.TaskTimeout = 50 * time.Millisecond }
		h.invoke = func(ctx context.Context, _ llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
			<-ctx.Done()
			return llmupstreams.InvokeResult{}, ctx.Err()
		}
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		a := h.outcomes()[id].attrs
		if a["category"] != runner.CategoryTimeout || a["reason"] != runner.ReasonTaskTimeout {
			t.Fatalf("attrs = %+v", a)
		}
	})
}

func TestStepLimit(t *testing.T) {
	h := newHarness(t)
	id := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}, {"d", "d"}}})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	a := h.outcomes()[id].attrs
	if a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryInternal || a["node_id"] != "d" {
		t.Fatalf("attrs = %+v", a)
	}
}

func TestPanic(t *testing.T) {
	h := newHarness(t)
	id := recordFlow(h, t, "x")
	h.invoke = func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		panic("kaboom")
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	a := h.outcomes()[id].attrs
	if a["category"] != runner.CategoryInternal || a["node_id"] != "d" {
		t.Fatalf("attrs = %+v", a)
	}
	p := h.log.has("runner node panicked")
	if p == nil || !strings.Contains(p.attrs["stack"].(string), "goroutine") {
		t.Fatal("stack not logged")
	}
}

func TestStagingDeleted(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "x")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if h.mr.Exists(kv.TaskKey("t1")) {
		t.Fatal("staging key left behind")
	}
}

func TestStagingMissing(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "x")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.mr.FastForward(2 * time.Hour)
	h.run(t, "t1")
	w := h.log.has("runner staging missing")
	if w == nil || w.level != slog.LevelWarn || w.attrs["reason"] != runner.ReasonStagingMissing {
		t.Fatalf("warn = %+v", w)
	}
	if len(h.log.executed()) != 0 {
		t.Fatal("executed blueprints")
	}
}

func TestVersionUnreadable(t *testing.T) {
	h := newHarness(t)
	id := recordFlow(h, t, "x", func(b *bp) { b.noVersion = true })
	ok := recordFlow(h, t, "y")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	o := h.outcomes()
	if a := o[id].attrs; a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryInternal || a["node_id"] != "" {
		t.Fatalf("attrs = %+v", a)
	}
	if o[ok].attrs["outcome"] != records.OutcomeRecorded {
		t.Fatal("next blueprint not executed")
	}
}

func TestProfileOncePerExecution(t *testing.T) {
	h := newHarness(t)
	h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d1"), decisionNode("d2"), recordNode("r", "x")}, edges: [][2]string{{"src", "d1"}, {"d1", "d2"}, {"d2", "r"}}})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if h.profs.calls != 1 || len(h.recs.traces) != 1 {
		t.Fatalf("calls = %d", h.profs.calls)
	}
	tr := h.recs.traces[0]
	if len(tr.Profiles) != 1 || tr.Profiles[0].Target != "9" || tr.Profiles[0].Status != "ok" || tr.Profiles[0].Source != records.SourceFetched {
		t.Fatalf("profiles = %+v", tr.Profiles)
	}
	if !bytes.Contains(tr.Steps[2].Decision.Material, []byte("hi")) {
		t.Fatalf("material = %s", tr.Steps[2].Decision.Material)
	}
}

func TestProfileSkipped(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "x", func(b *bp) { b.src.SenderProfile = false })
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	tr := h.recs.traces[0]
	if h.profs.calls != 0 || len(tr.Profiles) != 0 || len(tr.Steps[1].Decision.Missing) != 0 {
		t.Fatalf("trace = %+v", tr)
	}
}

func TestWriteRecordFailure(t *testing.T) {
	h := newHarness(t)
	id := recordFlow(h, t, "x")
	h.recs.err = errors.New("db down")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	a := h.outcomes()[id].attrs
	if a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryInternal || a["node_id"] != "r" {
		t.Fatalf("attrs = %+v", a)
	}
}

func TestTimeoutOnSecondBlueprint(t *testing.T) {
	h := newHarness(t)
	first := recordFlow(h, t, "first")
	second := recordFlow(h, t, "second")
	third := recordFlow(h, t, "third")
	h.tune = func(o *runner.Options) { o.TaskTimeout = 100 * time.Millisecond }
	calls := 0
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		calls++
		if calls == 1 {
			return yes(ctx, req)
		}
		<-ctx.Done()
		return llmupstreams.InvokeResult{}, ctx.Err()
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	o := h.outcomes()
	if len(h.recs.traces) != 1 || h.recs.traces[0].BlueprintID != first {
		t.Fatalf("records = %+v", h.recs.traces)
	}
	if a := o[second].attrs; a["category"] != runner.CategoryTimeout || a["node_id"] != "d" {
		t.Fatalf("second = %+v", a)
	}
	if _, ok := o[third]; ok || calls != 2 {
		t.Fatal("third executed")
	}
	if h.mr.Exists(kv.TaskKey("t1")) {
		t.Fatal("staging key left behind after timeout")
	}
}

func TestNoContentInLogs(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "x")
	h.invoke = func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, errors.New("boom")
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	for _, e := range h.log.entries {
		if strings.Contains(fmt.Sprint(e.attrs), "buy now") || strings.Contains(e.msg, "buy now") {
			t.Fatalf("content in log: %+v", e)
		}
	}
}

func TestUpstreamNameAndNullLabel(t *testing.T) {
	h := newHarness(t)
	null := blueprint.GraphNode{ID: "r", Kind: nodes.KindRecordSink, Name: "记录", Config: json.RawMessage(`{"label":null}`)}
	h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d"), null}, edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		res, err := yes(ctx, req)
		res.LLMUpstreamName = "Jev"
		return res, err
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 {
		t.Fatalf("traces = %d", len(h.recs.traces))
	}
	tr := h.recs.traces[0]
	if tr.Record == nil || tr.Record.Label != nil || tr.Record.NodeID != "r" {
		t.Fatalf("record = %+v", tr.Record)
	}
	if u := tr.Steps[1].Decision.LLMUpstream; u == nil || u.Name != "Jev" || u.Kind != "group" || u.ID != 3 {
		t.Fatalf("llm_upstream = %+v", u)
	}
}

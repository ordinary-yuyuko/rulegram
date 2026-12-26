package runner_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groupkv/kvtest"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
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

const runnerBot = int64(7001)

type serving struct{}

const runnerOwner = int64(4242)

func (serving) Resolve(_ context.Context, _, botID, epoch int64) (int64, error) {
	if botID != runnerBot || epoch != 0 {
		return 0, errors.New("not current")
	}
	return runnerOwner, nil
}

type recordSink struct {
	mu     sync.Mutex
	traces []records.Trace
	err    error
	logs   []records.Trace
	logErr error
}

func (r *recordSink) WriteTrace(ctx context.Context, t records.Trace, keptFor string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logErr != nil {
		return r.logErr
	}
	t.KeptFor = keptFor
	r.logs = append(r.logs, t)
	return nil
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
	mu    sync.Mutex
	calls int
}

func (p *profileStub) GetUserProfile(_ context.Context, _ int64) (telegram.Profile, string, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	return telegram.Profile{Type: "private", Bio: "hi"}, telegram.ProfileOK, nil
}

type grantsStub struct {
	calls int
	set   grants.Set
	err   error
}

func (g *grantsStub) For(context.Context, *store.Group) (grants.Set, error) {
	g.calls++
	return g.set, g.err
}

type invoker func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error)

func (f invoker) Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return f(ctx, req)
}

func (f invoker) AcceptsImages(context.Context, int64, llmupstreams.LLMUpstreamRef) (bool, error) {
	return false, nil
}

func yes(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return llmupstreams.InvokeResult{Answers: map[string]llmclient.Answer{"spam": {Yes: true}}, Model: "m-1", Requests: 1}, nil
}

type harness struct {
	noBot  bool
	db     *gorm.DB
	mr     *miniredis.Miniredis
	kv     *kv.Store
	group  *store.Group
	folder *store.BlueprintFolder
	recs   *recordSink
	profs  *profileStub
	grants *grantsStub
	log    *logSink
	invoke invoker
	n      int
	tune   func(*runner.Options)
	pool   enrich.Pool
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	h := &harness{db: db, mr: mr, kv: kv.NewStore(rc), recs: &recordSink{}, profs: &profileStub{}, grants: &grantsStub{}, log: &logSink{}, invoke: yes}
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
	onFailure string
	debug     *time.Time
	nodes     []blueprint.GraphNode
	edges     [][2]string
	links     []blueprint.Edge
	noData    bool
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

const labeledRecord = "labeled_record"

func recordNode(id, label string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: labeledRecord, Name: label}
}

func labelsNode(id string, labels ...string) blueprint.GraphNode {
	raw, _ := json.Marshal(map[string]any{"labels": labels})
	return blueprint.GraphNode{ID: id, Kind: nodes.KindAddLabels, Name: "标签" + id, Config: raw}
}

func sinkNode(id string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: nodes.KindRecordSink, Name: "记录" + id, Config: json.RawMessage(`{"image_storage":"metadata"}`)}
}

func expandRecords(g *blueprint.Graph) {
	var out []blueprint.GraphNode
	for _, n := range g.Nodes {
		if n.Kind != labeledRecord {
			out = append(out, n)
			continue
		}
		out = append(out, labelsNode(n.ID+"L", n.Name), sinkNode(n.ID))
		for i := range g.Edges {
			if g.Edges[i].To.Node == n.ID {
				g.Edges[i].To.Node = n.ID + "L"
			}
		}
		g.Edges = append(g.Edges, blueprint.Edge{ID: "x-" + n.ID, From: blueprint.PortRef{Node: n.ID + "L", Port: nodes.PortOut}, To: blueprint.PortRef{Node: n.ID, Port: nodes.PortIn}})
	}
	g.Nodes = out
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
	if b.onFailure == "" {
		b.onFailure = store.OnFailureContinue
	}
	row := &store.Blueprint{GroupID: h.group.ID, FolderID: b.folder.ID, Position: h.n, Name: fmt.Sprintf("b%d", h.n),
		Event: b.src.Event, Enabled: true, OnFailure: b.onFailure, DebugUntil: b.debug, CurrentVersion: 1, SourceConfig: string(raw), CreatedBy: 1}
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
	g.Edges = append(g.Edges, b.links...)
	expandRecords(&g)
	seq := map[string]int{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Ref != "" {
			continue
		}
		if n.Kind == nodes.KindEventSource {
			n.Ref = "src"
			continue
		}
		k, _ := nodes.Get(n.Kind)
		seq[n.Kind]++
		n.Ref = fmt.Sprint(k.RefPrefix(), seq[n.Kind])
	}
	eventVar := nodes.VarMessage
	if b.src.Event == nodes.EventMemberJoin {
		eventVar = nodes.VarMemberJoin
	}
	for _, n := range g.Nodes {
		if n.Kind == nodes.KindDecision && !b.noData {
			g.Edges = append(g.Edges, blueprint.Edge{ID: "data-" + n.ID, From: blueprint.PortRef{Node: "src", Port: eventVar}, To: blueprint.PortRef{Node: n.ID, Port: nodes.PortEvent}})
		}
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
	h.handle(t, h.runner(), taskID)
}

func (h *harness) runner() *runner.Runner {
	profs := profiles.New(profiles.Options{DB: h.db, KV: h.kv, Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{runnerBot, h.profs}}}})
	o := runner.Options{DB: h.db, KV: h.kv, Bots: serving{}, Records: h.recs, Enrich: enrich.New(enrich.Options{Profiles: profs}),
		Grants: h.grants, LLMUpstreams: h.invoke, Log: slog.New(h.log)}
	if h.tune != nil {
		h.tune(&o)
	}
	return runner.New(o)
}

func (h *harness) handle(t *testing.T, r *runner.Runner, taskID string) {
	t.Helper()
	bot := runnerBot
	if h.noBot {
		bot = 0
	}
	payload, err := json.Marshal(queue.EventPayload{TaskID: taskID, GroupID: h.group.ID, Trigger: "auto", BotID: bot})
	if err != nil {
		t.Fatal(err)
	}
	r.Handle(context.Background(), queue.Task{ID: taskID, Type: queue.TaskTypeEvent, Payload: payload})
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
		labels = append(labels, tr.Labels[len(tr.Labels)-1])
	}
	if strings.Join(labels, ",") != "c,a,edits" {
		t.Fatalf("labels = %v", labels)
	}
	tr := h.recs.traces[0]
	if tr.ID != fmt.Sprintf("t1-%d", c) || tr.Outcome != records.OutcomeEnded || len(tr.Steps) != 4 || tr.Version != 1 || tr.VersionID == 0 || tr.Facts.SenderIsBot == nil || !*tr.Facts.SenderIsBot || tr.Facts.MemberIsBot != nil {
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
	if len(h.recs.traces) != 1 || h.recs.traces[0].Labels[0] != "yes" || !h.recs.traces[0].Edited || h.recs.traces[0].EditDate == nil {
		t.Fatalf("traces = %+v", h.recs.traces)
	}
}

func TestOutcomes(t *testing.T) {
	h := newHarness(t)
	rec := recordFlow(h, t, "r")
	ended := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		if len(h.log.executed()) == 2 {
			return llmupstreams.InvokeResult{}, &llmupstreams.RejectionError{Reason: "no_key"}
		}
		return yes(ctx, req)
	}
	failed := recordFlow(h, t, "f")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	o := h.outcomes()
	if o[rec].attrs["outcome"] != records.OutcomeEnded || o[ended].attrs["outcome"] != records.OutcomeEnded || o[failed].attrs["outcome"] != records.OutcomeFailed {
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
		{"unavailable", &llmupstreams.RejectionError{Reason: "params_protected"}, runner.CategoryUnavailable, "params_protected"},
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
	if o[ok].attrs["outcome"] != records.OutcomeEnded {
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

func TestProfileOncePerTask(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "a")
	recordFlow(h, t, "b")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if h.profs.calls != 1 || len(h.recs.traces) != 2 {
		t.Fatalf("getChat calls %d traces %d", h.profs.calls, len(h.recs.traces))
	}
	want := []string{records.SourceFetched, records.SourceTask}
	for i, tr := range h.recs.traces {
		if len(tr.Profiles) != 1 || tr.Profiles[0].Target != "9" || tr.Profiles[0].Status != "ok" || tr.Profiles[0].Source != want[i] {
			t.Fatalf("trace %d profiles %+v", i, tr.Profiles)
		}
		if !bytes.Contains(tr.Steps[1].Decision.Material, []byte("hi")) {
			t.Fatalf("trace %d material %s", i, tr.Steps[1].Decision.Material)
		}
	}
}

func TestGrantsOncePerTask(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "a")
	recordFlow(h, t, "b")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if h.grants.calls != 1 || len(h.recs.traces) != 2 {
		t.Fatalf("grants calls %d traces %d", h.grants.calls, len(h.recs.traces))
	}
}

func TestGrantsFailureLogged(t *testing.T) {
	h := newHarness(t)
	h.grants.err = errors.New("db down")
	h.grants.set = grants.Set{References: true, PublicPages: true, Images: true, PersonalChannel: true}
	recordFlow(h, t, "a", func(b *bp) {
		b.src.References, b.src.PublicPages, b.src.Images, b.src.PersonalChannel = true, true, true, true
	})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	e := h.log.has("runner read grants failed")
	if e == nil || e.level != slog.LevelError || len(h.recs.traces) != 1 {
		t.Fatalf("log %+v traces %d", e, len(h.recs.traces))
	}
	ng := records.EnrichmentNotGranted
	if got := h.recs.traces[0].Enrichment; got == nil || *got != (records.Enrichment{References: ng, PublicPages: ng, Images: ng, PersonalChannel: ng}) {
		t.Fatalf("enrichment %+v", got)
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
	if a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryInternal || a["reason"] != runner.ReasonRecordWrite {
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

func TestUpstreamNameAndNoLabels(t *testing.T) {
	h := newHarness(t)
	null := sinkNode("r")
	h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d"), null}, edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		res, err := yes(ctx, req)
		res.LLMUpstreamName = "Jev"
		res.Response = json.RawMessage(`{"answers":{}}`)
		return res, err
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 {
		t.Fatalf("traces = %d", len(h.recs.traces))
	}
	tr := h.recs.traces[0]
	if tr.Recorded == nil || *tr.Recorded != "r" || len(tr.Labels) != 0 || tr.Steps[2].Port == nil || *tr.Steps[2].Port != nodes.PortOut {
		t.Fatalf("recorded = %v labels %v", tr.Recorded, tr.Labels)
	}
	if u := tr.Steps[1].Decision.LLMUpstream; u == nil || u.Name != "Jev" || u.Kind != "group" || u.ID != 3 {
		t.Fatalf("llm_upstream = %+v", u)
	}
	if d := tr.Steps[1].Decision; string(d.Response) != `{"answers":{}}` || d.ResponseTruncated {
		t.Fatalf("response = %s", d.Response)
	}
}

func stopNode(id string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: nodes.KindStop, Name: "终结", Config: json.RawMessage(`{}`)}
}

func stopFlow(h *harness, t *testing.T, label string, extra ...func(*bp)) int64 {
	b := bp{nodes: []blueprint.GraphNode{stopNode("s"), recordNode("r", label)}, edges: [][2]string{{"src", "s"}, {"s", "r"}}}
	for _, f := range extra {
		f(&b)
	}
	return h.add(t, b)
}

func (h *harness) labels() string {
	var out []string
	for _, tr := range h.recs.traces {
		out = append(out, tr.Labels[len(tr.Labels)-1])
	}
	return strings.Join(out, ",")
}

func TestStopNodeStopsFolder(t *testing.T) {
	h := newHarness(t)
	other := h.addFolder(t, "other", true)
	s := stopFlow(h, t, "stop")
	skipped := recordFlow(h, t, "after")
	recordFlow(h, t, "next folder", func(b *bp) { b.folder = other })
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if got := h.labels(); got != "stop,next folder" {
		t.Fatalf("labels = %q", got)
	}
	tr := h.recs.traces[0]
	if tr.BlueprintID != s || !tr.StoppedFolder || len(tr.Steps) != 4 || tr.Steps[1].Kind != nodes.KindStop {
		t.Fatalf("trace = %+v", tr)
	}
	if h.recs.traces[1].StoppedFolder {
		t.Fatal("next folder stopped")
	}
	if _, ok := h.outcomes()[skipped]; ok {
		t.Fatal("skipped blueprint logged")
	}
	if len(h.recs.logs) != 0 {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

func TestStopThenFail(t *testing.T) {
	h := newHarness(t)
	id := h.add(t, bp{nodes: []blueprint.GraphNode{stopNode("s"), decisionNode("d"), recordNode("r", "x")}, edges: [][2]string{{"src", "s"}, {"s", "d"}, {"d", "r"}}})
	after := recordFlow(h, t, "after")
	h.invoke = func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, &llmupstreams.RejectionError{Reason: "no_key"}
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	o := h.outcomes()
	if o[id].attrs["outcome"] != records.OutcomeFailed {
		t.Fatalf("outcome = %+v", o[id])
	}
	if _, ok := o[after]; ok {
		t.Fatal("after executed")
	}
	if len(h.recs.logs) != 1 || !h.recs.logs[0].StoppedFolder || h.recs.logs[0].KeptFor != records.KeptForFailed {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

func TestOnFailure(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		stopped bool
		want    string
	}{{store.OnFailureContinue, false, "after"}, {store.OnFailureStop, true, ""}} {
		t.Run(tc.mode, func(t *testing.T) {
			h := newHarness(t)
			h.add(t, bp{onFailure: tc.mode, nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
			recordFlow(h, t, "after")
			first := true
			h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
				if first {
					first = false
					return llmupstreams.InvokeResult{}, &llmupstreams.RejectionError{Reason: "no_key"}
				}
				return yes(ctx, req)
			}
			h.stage(t, "t1", nodes.MessageFacts{}, 0)
			h.run(t, "t1")
			if got := h.labels(); got != tc.want {
				t.Fatalf("labels = %q", got)
			}
			if len(h.recs.logs) != 1 || h.recs.logs[0].StoppedFolder != tc.stopped {
				t.Fatalf("logs = %+v", h.recs.logs)
			}
		})
	}
}

func TestMultipleStopNodes(t *testing.T) {
	h := newHarness(t)
	h.add(t, bp{nodes: []blueprint.GraphNode{stopNode("s1"), stopNode("s2"), recordNode("r", "x")}, edges: [][2]string{{"src", "s1"}, {"s1", "s2"}, {"s2", "r"}}})
	recordFlow(h, t, "after")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if got := h.labels(); got != "x" || !h.recs.traces[0].StoppedFolder {
		t.Fatalf("labels = %q traces = %+v", got, h.recs.traces)
	}
}

func TestDisabledFolderResumes(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "on")
	recordFlow(h, t, "off", func(b *bp) { b.disabled = true })
	if err := h.db.Model(h.folder).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.log.executed()) != 0 || len(h.recs.traces) != 0 {
		t.Fatal("disabled folder executed")
	}
	if err := h.db.Model(h.folder).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	h.stage(t, "t2", nodes.MessageFacts{}, 0)
	h.run(t, "t2")
	if got := h.labels(); got != "on" {
		t.Fatalf("labels = %q", got)
	}
}

func TestDebugTraces(t *testing.T) {
	h := newHarness(t)
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Second)
	dbg := recordFlow(h, t, "dbg", func(b *bp) { b.debug = &future })
	recordFlow(h, t, "expired", func(b *bp) { b.debug = &past })
	recordFlow(h, t, "plain")
	h.tune = func(o *runner.Options) { o.Clock = func() time.Time { return now } }
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 || h.recs.logs[0].BlueprintID != dbg || h.recs.logs[0].KeptFor != records.KeptForDebug || h.recs.logs[0].Outcome != records.OutcomeEnded {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

func TestFailedTraceKeptForFailedEvenInDebug(t *testing.T) {
	h := newHarness(t)
	future := time.Now().Add(time.Hour)
	h.add(t, bp{debug: &future, nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	h.invoke = func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, &llmupstreams.RejectionError{Reason: "no_key"}
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 || h.recs.logs[0].KeptFor != records.KeptForFailed {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

func TestWriteRecordFailureWritesTrace(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "x")
	h.recs.err = errors.New("db down")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 || h.recs.logs[0].KeptFor != records.KeptForFailed || h.recs.logs[0].Recorded == nil || h.recs.logs[0].Error == nil || h.recs.logs[0].Error.Reason != runner.ReasonRecordWrite {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

func TestWriteTraceFailureOnlyLogs(t *testing.T) {
	h := newHarness(t)
	h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	recordFlow(h, t, "after")
	first := true
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		if first {
			first = false
			return llmupstreams.InvokeResult{}, &llmupstreams.RejectionError{Reason: "no_key"}
		}
		return yes(ctx, req)
	}
	h.recs.logErr = errors.New("valkey down")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if h.log.has("runner write trace failed") == nil || h.labels() != "after" {
		t.Fatalf("labels = %q", h.labels())
	}
}

func TestTimeoutWritesTrace(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "x")
	h.tune = func(o *runner.Options) { o.TaskTimeout = 50 * time.Millisecond }
	h.invoke = func(ctx context.Context, _ llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		<-ctx.Done()
		return llmupstreams.InvokeResult{}, ctx.Err()
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 || h.recs.logs[0].Steps[1].Error.Category != runner.CategoryTimeout {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

func TestRecordThenStop(t *testing.T) {
	h := newHarness(t)
	id := h.add(t, bp{nodes: []blueprint.GraphNode{recordNode("r", "x"), stopNode("s")}, edges: [][2]string{{"src", "r"}, {"r", "s"}}})
	recordFlow(h, t, "after")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if got := h.labels(); got != "x" {
		t.Fatalf("labels = %q", got)
	}
	tr := h.recs.traces[0]
	if tr.BlueprintID != id || tr.Outcome != records.OutcomeEnded || !tr.StoppedFolder || len(tr.Steps) != 4 || tr.Steps[3].Kind != nodes.KindStop {
		t.Fatalf("trace = %+v", tr)
	}
}

func TestNilInput(t *testing.T) {
	h := newHarness(t)
	id := h.add(t, bp{noData: true, nodes: []blueprint.GraphNode{decisionNode("d"), recordNode("r", "x")}, edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	a := h.outcomes()[id].attrs
	if a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryNilInput || a["reason"] != nodes.PortEvent || a["node_id"] != "d" {
		t.Fatalf("attrs = %+v", a)
	}
	if len(h.recs.traces) != 0 || h.log.has("runner node failed") != nil {
		t.Fatalf("traces = %+v", h.recs.traces)
	}
}

func condNode(id, expr string) blueprint.GraphNode {
	raw, _ := json.Marshal(map[string]string{"expr": expr})
	return blueprint.GraphNode{ID: id, Kind: nodes.KindCondition, Name: "条件", Config: raw}
}

func link(id, from, fp, to, tp string) blueprint.Edge {
	return blueprint.Edge{ID: id, From: blueprint.PortRef{Node: from, Port: fp}, To: blueprint.PortRef{Node: to, Port: tp}}
}

func jevProb(p float64) invoker {
	return func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{Protocol: llmclient.ProtocolJev, Answers: map[string]llmclient.Answer{"spam": {Yes: p >= 0.5, Probability: &p}}, Model: "m-1", Requests: 1}, nil
	}
}

func condFlow(h *harness, t *testing.T, expr string, extra ...func(*bp)) int64 {
	b := bp{
		nodes: []blueprint.GraphNode{decisionNode("d"), condNode("c", expr), recordNode("r", "疑似"), stopNode("s")},
		edges: [][2]string{{"src", "d"}, {"d", "c"}, {"r", "s"}},
		links: []blueprint.Edge{link("y", "c", nodes.PortYes, "r", nodes.PortIn), link("dd", "d", nodes.PortResult, "c", "d1")},
	}
	for _, f := range extra {
		f(&b)
	}
	return h.add(t, b)
}

func stepPath(tr records.Trace) string {
	var parts []string
	for _, s := range tr.Steps {
		p := s.NodeID
		if s.Port != nil && s.Kind == nodes.KindCondition {
			p += "(" + *s.Port + ")"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ",")
}

func TestConditionNode(t *testing.T) {
	t.Run("low prob ends without record", func(t *testing.T) {
		h := newHarness(t)
		h.invoke = jevProb(0.2)
		condFlow(h, t, "d1.spam.prob >= 0.5")
		after := recordFlow(h, t, "after")
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		if len(h.recs.traces) != 1 || h.recs.traces[0].Labels[0] != "after" {
			t.Fatalf("traces = %+v", h.recs.traces)
		}
		if h.outcomes()[after].attrs["outcome"] != records.OutcomeEnded {
			t.Fatal("later blueprint did not run")
		}
	})
	t.Run("high prob records and stops", func(t *testing.T) {
		h := newHarness(t)
		h.invoke = jevProb(0.8)
		condFlow(h, t, "d1.spam.prob >= 0.5")
		after := recordFlow(h, t, "after")
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		if len(h.recs.traces) != 1 {
			t.Fatalf("traces = %+v", h.recs.traces)
		}
		tr := h.recs.traces[0]
		if stepPath(tr) != "src,d,c(yes),rL,r,s" || tr.Outcome != records.OutcomeEnded || tr.Labels[0] != "疑似" || !tr.StoppedFolder {
			t.Fatalf("trace = %s %+v", stepPath(tr), tr)
		}
		c := tr.Steps[2].Condition
		if c == nil || c.Expr != "d1.spam.prob >= 0.5" || c.Result == nil || !*c.Result || len(c.Reads) != 1 || c.Reads[0].Path != "d1.spam.prob" || c.Reads[0].Value != 0.8 || c.Error != nil {
			t.Fatalf("condition = %+v", c)
		}
		if _, ok := h.outcomes()[after]; ok {
			t.Fatal("later blueprint ran after stop")
		}
	})
	t.Run("no branch with second decision", func(t *testing.T) {
		for _, tc := range []struct {
			p     float64
			calls int
			path  string
		}{{0.8, 1, "src,d,c(yes),rL,r,s"}, {0.2, 2, "src,d,c(no),d2"}} {
			h := newHarness(t)
			calls := 0
			h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
				calls++
				return jevProb(tc.p)(ctx, req)
			}
			id := condFlow(h, t, "d1.spam.prob >= 0.5", func(b *bp) {
				b.nodes = append(b.nodes, decisionNode("d2"))
				b.links = append(b.links, link("n", "c", nodes.PortNo, "d2", nodes.PortIn))
				b.debug = new(time.Now().Add(time.Hour))
			})
			h.stage(t, "t1", nodes.MessageFacts{}, 0)
			h.run(t, "t1")
			var got string
			for _, tr := range append(h.recs.traces, h.recs.logs...) {
				if tr.BlueprintID == id {
					got = stepPath(tr)
					break
				}
			}
			if calls != tc.calls || got != tc.path {
				t.Fatalf("p %v: calls %d path %q", tc.p, calls, got)
			}
		}
	})
	t.Run("true and false", func(t *testing.T) {
		for _, tc := range []struct {
			expr    string
			records int
		}{{"true", 1}, {"false", 0}} {
			h := newHarness(t)
			h.add(t, bp{
				nodes: []blueprint.GraphNode{condNode("c", tc.expr), recordNode("r", "x")},
				edges: [][2]string{{"src", "c"}},
				links: []blueprint.Edge{link("y", "c", nodes.PortYes, "r", nodes.PortIn)},
			})
			h.stage(t, "t1", nodes.MessageFacts{}, 0)
			h.run(t, "t1")
			if len(h.recs.traces) != tc.records {
				t.Fatalf("%s: traces %+v", tc.expr, h.recs.traces)
			}
		}
	})
	t.Run("expression failure", func(t *testing.T) {
		h := newHarness(t)
		h.invoke = func(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
			p := 0.9
			return llmupstreams.InvokeResult{Protocol: llmclient.ProtocolOpenAI, Answers: map[string]llmclient.Answer{"spam": {Yes: true, Probability: &p}}, Requests: 1}, nil
		}
		id := condFlow(h, t, "d1.spam.prob >= 0.5")
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		a := h.outcomes()[id].attrs
		if a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryExpression || a["reason"] != "expr_unknown_field" || a["node_id"] != "c" {
			t.Fatalf("attrs = %+v", a)
		}
		if len(h.recs.logs) != 1 {
			t.Fatalf("logs = %+v", h.recs.logs)
		}
		st := h.recs.logs[0].Steps[2]
		if st.Port != nil || st.Error == nil || st.Condition == nil || st.Condition.Result != nil || st.Condition.Error == nil ||
			st.Condition.Error.Code != "expr_unknown_field" || st.Condition.Error.Param != "prob" || st.Condition.Error.From != 8 || st.Condition.Expr != "d1.spam.prob >= 0.5" {
			t.Fatalf("step = %+v cond %+v", st, st.Condition)
		}
		if e := h.log.has("runner node failed"); e != nil {
			t.Fatalf("error log %+v", e)
		}
	})
}

func rejectAll(context.Context, llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return llmupstreams.InvokeResult{}, &llmupstreams.RejectionError{Reason: "no_key"}
}

func TestRecordsLockedCases(t *testing.T) {
	merge := func(expr string) bp {
		return bp{
			nodes: []blueprint.GraphNode{condNode("c", expr), recordNode("r", "汇合")},
			edges: [][2]string{{"src", "c"}},
			links: []blueprint.Edge{link("y", "c", nodes.PortYes, "r", nodes.PortIn), link("n", "c", nodes.PortNo, "r", nodes.PortIn)},
		}
	}
	chain := bp{
		nodes: []blueprint.GraphNode{recordNode("r0", "疑似"), decisionNode("d"), labelsNode("l1", "已确认")},
		edges: [][2]string{{"src", "r0"}, {"r0", "d"}, {"d", "l1"}},
	}
	cases := []struct {
		name     string
		b        bp
		invoke   invoker
		writeErr error
		check    func(t *testing.T, h *harness)
	}{
		{name: "merge yes", b: merge("true"), check: func(t *testing.T, h *harness) {
			if len(h.recs.traces) != 1 || stepPath(h.recs.traces[0]) != "src,c(yes),rL,r" || h.recs.traces[0].Recorded == nil {
				t.Fatalf("traces %+v", h.recs.traces)
			}
		}},
		{name: "merge no", b: merge("false"), check: func(t *testing.T, h *harness) {
			if len(h.recs.traces) != 1 || stepPath(h.recs.traces[0]) != "src,c(no),rL,r" || h.recs.traces[0].Recorded == nil {
				t.Fatalf("traces %+v", h.recs.traces)
			}
		}},
		{name: "record decision record", b: chain, check: func(t *testing.T, h *harness) {
			if len(h.recs.traces) != 1 {
				t.Fatalf("traces %+v", h.recs.traces)
			}
			tr := h.recs.traces[0]
			if tr.Recorded == nil || *tr.Recorded != "r0" || !reflect.DeepEqual(tr.Labels, []string{"疑似", "已确认"}) {
				t.Fatalf("recorded %v labels %v", tr.Recorded, tr.Labels)
			}
			if s := records.BuildSummary(h.recs.traces[0], material.Chat{}); s.Failed != nil {
				t.Fatalf("summary failed %+v", s.Failed)
			}
		}},
		{name: "fail after record", b: chain, invoke: rejectAll, check: func(t *testing.T, h *harness) {
			if len(h.recs.traces) != 1 || h.recs.traces[0].Outcome != records.OutcomeFailed || h.recs.traces[0].Recorded == nil {
				t.Fatalf("traces %+v", h.recs.traces)
			}
			if len(h.recs.logs) != 1 || h.recs.logs[0].KeptFor != records.KeptForFailed {
				t.Fatalf("logs %+v", h.recs.logs)
			}
			f := records.BuildSummary(h.recs.traces[0], material.Chat{}).Failed
			if f == nil || f.Node != "Dd" || f.Category != runner.CategoryUnavailable || f.Reason != "no_key" {
				t.Fatalf("summary failed %+v", f)
			}
		}},
		{name: "fail before any record", b: bp{
			nodes: []blueprint.GraphNode{decisionNode("d"), recordNode("r", "x")},
			edges: [][2]string{{"src", "d"}, {"d", "r"}},
		}, invoke: rejectAll, check: func(t *testing.T, h *harness) {
			if len(h.recs.traces) != 0 || len(h.recs.logs) != 1 || h.recs.logs[0].Outcome != records.OutcomeFailed || h.recs.logs[0].Error != nil {
				t.Fatalf("traces %+v logs %+v", h.recs.traces, h.recs.logs)
			}
		}},
		{name: "record write fails", b: chain, writeErr: errors.New("db down"), check: func(t *testing.T, h *harness) {
			if len(h.recs.traces) != 0 || len(h.recs.logs) != 1 {
				t.Fatalf("traces %+v logs %+v", h.recs.traces, h.recs.logs)
			}
			l := h.recs.logs[0]
			if l.Outcome != records.OutcomeFailed || l.KeptFor != records.KeptForFailed || l.Error == nil ||
				*l.Error != (records.StepError{Category: runner.CategoryInternal, Reason: runner.ReasonRecordWrite}) || l.Recorded == nil || !reflect.DeepEqual(l.Labels, []string{"疑似", "已确认"}) {
				t.Fatalf("log %+v", l)
			}
			for _, st := range l.Steps {
				if st.Status != records.StatusOK || st.Error != nil {
					t.Fatalf("step changed %+v", st)
				}
			}
			if e := h.log.has("runner write record failed"); e == nil || e.level != slog.LevelError {
				t.Fatalf("error log %+v", e)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.invoke != nil {
				h.invoke = tc.invoke
			}
			h.recs.err = tc.writeErr
			h.add(t, tc.b)
			h.stage(t, "t1", nodes.MessageFacts{}, 0)
			h.run(t, "t1")
			tc.check(t, h)
		})
	}
}

func (h *harness) stageSnap(t *testing.T, taskID string, snap material.Snapshot, facts nodes.Facts) {
	t.Helper()
	snap.V, snap.Chat = material.SchemaVersion, material.Chat{ID: h.group.ChatID, Type: "supergroup"}
	raw, err := json.Marshal(intake.Staged{Snapshot: snap, Facts: facts, AcceptedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.kv.SetJSON(context.Background(), kv.TaskKey(taskID), raw, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func msgSnap(m *material.Message) material.Snapshot {
	return material.Snapshot{Event: material.EventMessage, Message: m}
}

func replyDecision(h *harness, t *testing.T, extra ...func(*bp)) int64 {
	b := bp{
		noData: true,
		debug:  new(time.Now().Add(time.Hour)),
		nodes:  []blueprint.GraphNode{decisionNode("d"), recordNode("r", "回复")},
		edges:  [][2]string{{"src", "d"}, {"d", "r"}},
		links:  []blueprint.Edge{link("ev", "src", nodes.VarReplyMessage, "d", nodes.PortEvent)},
	}
	for _, f := range extra {
		f(&b)
	}
	return h.add(t, b)
}

func TestReplyMessageDecision(t *testing.T) {
	alice := &material.Person{ID: 9, Name: "Alice"}
	bob := &material.Person{ID: 11, Name: "Bob"}
	t.Run("not a reply", func(t *testing.T) {
		h := newHarness(t)
		calls := 0
		h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
			calls++
			return yes(ctx, req)
		}
		id := replyDecision(h, t)
		h.stageSnap(t, "t1", msgSnap(&material.Message{ID: 7, From: alice, Text: "hi"}), nodes.Facts{Message: &nodes.MessageFacts{}})
		h.run(t, "t1")
		a := h.outcomes()[id].attrs
		if a["outcome"] != records.OutcomeFailed || a["category"] != runner.CategoryNilInput || a["reason"] != nodes.PortEvent || calls != 0 {
			t.Fatalf("attrs %+v calls %d", a, calls)
		}
	})
	t.Run("reply", func(t *testing.T) {
		h := newHarness(t)
		var content string
		h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
			content = string(req.Content)
			return yes(ctx, req)
		}
		replyDecision(h, t)
		h.stageSnap(t, "t1", msgSnap(&material.Message{ID: 7, From: alice, Text: "看这条", Reply: &material.Message{ID: 3, From: bob, Text: "转账给我"}}), nodes.Facts{Message: &nodes.MessageFacts{}})
		h.run(t, "t1")
		if len(h.recs.traces) != 1 {
			t.Fatalf("traces %+v", h.recs.traces)
		}
		tr := h.recs.traces[0]
		if !strings.Contains(content, "转账给我") || strings.Contains(content, "看这条") {
			t.Fatalf("content %s", content)
		}
		if len(tr.Profiles) != 1 || tr.Profiles[0].Target != "11" {
			t.Fatalf("profiles %+v", tr.Profiles)
		}
	})
	t.Run("two decisions same sender", func(t *testing.T) {
		h := newHarness(t)
		h.add(t, bp{
			noData: true,
			nodes:  []blueprint.GraphNode{decisionNode("d1"), decisionNode("d2"), recordNode("r", "x")},
			edges:  [][2]string{{"src", "d1"}, {"d1", "d2"}, {"d2", "r"}},
			links: []blueprint.Edge{link("e1", "src", nodes.VarMessage, "d1", nodes.PortEvent),
				link("e2", "src", nodes.VarReplyMessage, "d2", nodes.PortEvent)},
		})
		h.stageSnap(t, "t1", msgSnap(&material.Message{ID: 7, From: alice, Text: "我自己", Reply: &material.Message{ID: 3, From: alice, Text: "之前"}}), nodes.Facts{Message: &nodes.MessageFacts{}})
		h.run(t, "t1")
		if len(h.recs.traces) != 1 || len(h.recs.traces[0].Profiles) != 1 || h.profs.calls != 1 {
			t.Fatalf("traces %+v calls %d", h.recs.traces, h.profs.calls)
		}
	})
}

func TestSourceParticipants(t *testing.T) {
	branch := func(h *harness, t *testing.T, v string, src nodes.EventSourceConfig) int64 {
		return h.add(t, bp{
			links: []blueprint.Edge{link("v", "src", v, "c", "src."+v)},
			src:   src,
			debug: new(time.Now().Add(time.Hour)),
			nodes: []blueprint.GraphNode{condNode("c", "src."+v+" != nil")},
			edges: [][2]string{{"src", "c"}},
		})
	}
	port := func(h *harness, id int64) string {
		for _, tr := range h.recs.logs {
			if tr.BlueprintID == id && len(tr.Steps) == 2 && tr.Steps[1].Port != nil {
				return *tr.Steps[1].Port
			}
		}
		return ""
	}
	alice := material.Person{ID: 9, Name: "Alice"}
	bob := material.Person{ID: 11, Name: "Bob"}
	for _, tc := range []struct {
		name string
		snap material.Snapshot
		want string
	}{
		{"anonymous admin", msgSnap(&material.Message{ID: 1, From: &material.Person{ID: 1087968824}, SenderChat: &material.Chat{ID: -1001, Type: "supergroup"}}), "no"},
		{"channel identity", msgSnap(&material.Message{ID: 1, From: &material.Person{ID: 136817688}, SenderChat: &material.Chat{ID: -1009, Type: "channel"}}), "yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			id := branch(h, t, nodes.VarSender, srcCfg())
			h.stageSnap(t, "t1", tc.snap, nodes.Facts{Message: &nodes.MessageFacts{}})
			h.run(t, "t1")
			if got := port(h, id); got != tc.want {
				t.Fatalf("port %q, want %q", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name string
		join material.Join
		want string
	}{
		{"added", material.Join{Member: alice, Actor: bob}, "yes"},
		{"invite link", material.Join{Member: alice, Actor: alice, InviteLink: &material.InviteLink{Creator: bob}}, "no"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			id := branch(h, t, nodes.VarInviter, nodes.EventSourceConfig{Event: nodes.EventMemberJoin})
			h.stageSnap(t, "t1", material.Snapshot{Event: material.EventMemberJoin, Join: &tc.join}, nodes.Facts{Join: &nodes.JoinFacts{}})
			h.run(t, "t1")
			if got := port(h, id); got != tc.want {
				t.Fatalf("port %q, want %q", got, tc.want)
			}
		})
	}
}

func labelStep(tr records.Trace, id string) *records.StepLabels {
	for _, s := range tr.Steps {
		if s.NodeID == id {
			return s.Labels
		}
	}
	return nil
}

func TestLabels(t *testing.T) {
	twelve := make([]string, 12)
	for i := range twelve {
		twelve[i] = fmt.Sprint("t", i)
	}
	cases := []struct {
		name  string
		b     bp
		check func(t *testing.T, tr records.Trace)
	}{
		{name: "two nodes", b: bp{
			nodes: []blueprint.GraphNode{labelsNode("l1", "ad"), labelsNode("l2", "link"), sinkNode("r")},
			edges: [][2]string{{"src", "l1"}, {"l1", "l2"}, {"l2", "r"}},
		}, check: func(t *testing.T, tr records.Trace) {
			if !reflect.DeepEqual(tr.Labels, []string{"ad", "link"}) {
				t.Fatalf("labels %v", tr.Labels)
			}
			if l := labelStep(tr, "l2"); l == nil || !reflect.DeepEqual(l.Added, []string{"link"}) || len(l.Dropped) != 0 {
				t.Fatalf("step %+v", l)
			}
		}},
		{name: "same label twice", b: bp{
			nodes: []blueprint.GraphNode{labelsNode("l1", "ad"), labelsNode("l2", "ad", "x"), sinkNode("r")},
			edges: [][2]string{{"src", "l1"}, {"l1", "l2"}, {"l2", "r"}},
		}, check: func(t *testing.T, tr records.Trace) {
			if !reflect.DeepEqual(tr.Labels, []string{"ad", "x"}) {
				t.Fatalf("labels %v", tr.Labels)
			}
			if l := labelStep(tr, "l2"); l == nil || !reflect.DeepEqual(l.Added, []string{"x"}) || len(l.Dropped) != 0 {
				t.Fatalf("step %+v", l)
			}
		}},
		{name: "twelve", b: bp{
			nodes: []blueprint.GraphNode{labelsNode("l1", twelve[:6]...), labelsNode("l2", append([]string{"t0"}, twelve[6:]...)...), sinkNode("r")},
			edges: [][2]string{{"src", "l1"}, {"l1", "l2"}, {"l2", "r"}},
		}, check: func(t *testing.T, tr records.Trace) {
			if !reflect.DeepEqual(tr.Labels, twelve[:10]) {
				t.Fatalf("labels %v", tr.Labels)
			}
			l := labelStep(tr, "l2")
			if l == nil || !reflect.DeepEqual(l.Added, twelve[6:10]) || !reflect.DeepEqual(l.Dropped, twelve[10:]) {
				t.Fatalf("step %+v", l)
			}
		}},
		{name: "case differs", b: bp{
			nodes: []blueprint.GraphNode{labelsNode("l1", "Ab"), labelsNode("l2", "ab"), sinkNode("r")},
			edges: [][2]string{{"src", "l1"}, {"l1", "l2"}, {"l2", "r"}},
		}, check: func(t *testing.T, tr records.Trace) {
			if !reflect.DeepEqual(tr.Labels, []string{"Ab", "ab"}) {
				t.Fatalf("labels %v", tr.Labels)
			}
		}},
		{name: "after record", b: bp{
			nodes: []blueprint.GraphNode{labelsNode("l1", "ad"), sinkNode("r"), labelsNode("l2", "link")},
			edges: [][2]string{{"src", "l1"}, {"l1", "r"}, {"r", "l2"}},
		}, check: func(t *testing.T, tr records.Trace) {
			if !reflect.DeepEqual(tr.Labels, []string{"ad", "link"}) || tr.Recorded == nil || *tr.Recorded != "r" {
				t.Fatalf("labels %v recorded %v", tr.Labels, tr.Recorded)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.add(t, tc.b)
			h.stage(t, "t1", nodes.MessageFacts{}, 0)
			h.run(t, "t1")
			if len(h.recs.traces) != 1 {
				t.Fatalf("traces %+v", h.recs.traces)
			}
			tc.check(t, h.recs.traces[0])
		})
	}
}

func TestRecordedAndRecordURL(t *testing.T) {
	t.Run("reached", func(t *testing.T) {
		h := newHarness(t)
		h.add(t, bp{nodes: []blueprint.GraphNode{sinkNode("rec")}, edges: [][2]string{{"src", "rec"}}})
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		if len(h.recs.traces) != 1 || h.recs.traces[0].Recorded == nil || *h.recs.traces[0].Recorded != "rec" {
			t.Fatalf("traces %+v", h.recs.traces)
		}
	})
	t.Run("not reached", func(t *testing.T) {
		h := newHarness(t)
		h.add(t, bp{
			debug: new(time.Now().Add(time.Hour)),
			nodes: []blueprint.GraphNode{labelsNode("l1", "ad"), condNode("c", "false"), sinkNode("r")},
			edges: [][2]string{{"src", "l1"}, {"l1", "c"}},
			links: []blueprint.Edge{link("y", "c", nodes.PortYes, "r", nodes.PortIn)},
		})
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		if len(h.recs.traces) != 0 || len(h.recs.logs) != 1 {
			t.Fatalf("traces %+v logs %+v", h.recs.traces, h.recs.logs)
		}
		if l := h.recs.logs[0]; l.Recorded != nil || !reflect.DeepEqual(l.Labels, []string{"ad"}) {
			t.Fatalf("log recorded %v labels %v", l.Recorded, l.Labels)
		}
	})
}

type imagesTG struct{ png []byte }

func (f *imagesTG) GetUserProfile(_ context.Context, id int64) (telegram.Profile, string, error) {
	return telegram.Profile{ID: id, Type: "private"}, telegram.ProfileOK, nil
}

func (f *imagesTG) DownloadFile(_ context.Context, file material.File, _ int64) ([]byte, telegram.FileStatus, error) {
	if file.FileUniqueID == "gone" {
		return nil, telegram.FileUnavailable, nil
	}
	return f.png, telegram.FileOK, nil
}

type imagesLLM struct{ invoker }

func (imagesLLM) AcceptsImages(context.Context, int64, llmupstreams.LLMUpstreamRef) (bool, error) {
	return true, nil
}

type putCall struct {
	key    string
	img    imaging.Image
	paired bool
}

type putSink struct {
	mu   sync.Mutex
	put  []putCall
	err  error
	ctxs []time.Duration
}

func (p *putSink) Put(ctx context.Context, key string, img imaging.Image, paired bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d, ok := ctx.Deadline(); ok {
		p.ctxs = append(p.ctxs, time.Until(d))
	}
	if p.err != nil {
		return p.err
	}
	p.put = append(p.put, putCall{key, img, paired})
	return nil
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for i := range m.Pix {
		m.Pix[i] = 120
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (h *harness) imageFlow(t *testing.T, storage string, debug *time.Time) {
	t.Helper()
	src := srcCfg()
	src.Images = true
	sink := blueprint.GraphNode{ID: "r", Kind: nodes.KindRecordSink, Name: "记录", Config: json.RawMessage(`{"image_storage":"` + storage + `"}`)}
	nds := []blueprint.GraphNode{decisionNode("d")}
	edges := [][2]string{{"src", "d"}}
	if storage != "" {
		nds = append(nds, sink)
		edges = append(edges, [2]string{"d", "r"})
	}
	h.add(t, bp{src: src, nodes: nds, edges: edges, debug: debug})
}

func (h *harness) runImages(t *testing.T, puts *putSink) {
	t.Helper()
	pngb := testPNG(t)
	tg := &imagesTG{png: pngb}
	h.tune = func(o *runner.Options) {
		profs := profiles.New(profiles.Options{DB: h.db, KV: h.kv, Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{runnerBot, tg}}}})
		o.Enrich = enrich.New(enrich.Options{Profiles: profs, Bots: onlyBot[enrich.Downloader]{runnerBot, tg}, Pool: h.pool})
		o.LLMUpstreams = imagesLLM{h.invoke}
		if puts != nil {
			o.Images = puts
		}
	}
	st := intake.Staged{
		Snapshot: material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: h.group.ChatID, Type: "supergroup"},
			Message: &material.Message{ID: 7, Text: "buy now", From: &material.Person{ID: 9, Name: "Alice"}, Media: []material.Media{
				{Type: "photo", Files: []material.File{{Role: material.RoleOriginal, FileID: "Fup", FileUniqueID: "up", Width: 40, Height: 30}}},
				{Type: "photo", Files: []material.File{{Role: material.RoleOriginal, FileID: "Fgone", FileUniqueID: "gone", Width: 40, Height: 30}}},
			}}},
		Facts:      nodes.Facts{Message: &nodes.MessageFacts{}},
		AcceptedAt: time.Now().UTC(),
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.kv.SetJSON(context.Background(), kv.TaskKey("t1"), raw, time.Hour); err != nil {
		t.Fatal(err)
	}
	h.run(t, "t1")
}

func TestImageStorageTiers(t *testing.T) {
	for _, c := range []struct {
		name, storage string
		granted       bool
		want          records.ImageStorage
	}{
		{"no record node", "", true, records.ImageStorage{Wanted: "metadata", Actual: "metadata"}},
		{"metadata", "metadata", true, records.ImageStorage{Wanted: "metadata", Actual: "metadata"}},
		{"stored granted", "stored", true, records.ImageStorage{Wanted: "stored", Actual: "stored"}},
		{"stored not granted", "stored", false, records.ImageStorage{Wanted: "stored", Actual: "metadata", Downgraded: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.grants.set = grants.Set{Images: true, ImageStorage: c.granted}
			now := time.Now().Add(time.Hour)
			h.imageFlow(t, c.storage, &now)
			puts := &putSink{}
			h.runImages(t, puts)
			if len(h.recs.logs) != 1 {
				t.Fatalf("logs %+v", h.recs.logs)
			}
			tr := h.recs.logs[0]
			if tr.ImageStorage == nil || *tr.ImageStorage != c.want {
				t.Fatalf("image_storage %+v", tr.ImageStorage)
			}
			if len(tr.Images) != 2 {
				t.Fatalf("entries %+v", tr.Images)
			}
			stored := c.want.Actual == "stored"
			for _, it := range tr.Images {
				if want := stored && it.Status == "ok"; it.Stored != want {
					t.Errorf("entry %+v stored %v", it, it.Stored)
				}
			}
			if want := map[bool]int{true: 1, false: 0}[stored]; len(puts.put) != want {
				t.Fatalf("puts %d", len(puts.put))
			}
			if stored {
				ok := tr.Images[0]
				if ok.Status != "ok" {
					ok = tr.Images[1]
				}
				if ok.Key == nil || *ok.Key != "up" || puts.put[0].key != *ok.Key || puts.put[0].paired || len(puts.put[0].img.PNG) == 0 || puts.ctxs[0] <= 5*time.Second || puts.ctxs[0] > 10*time.Second {
					t.Fatalf("put %+v %v", puts.put[0].key, puts.ctxs)
				}
				if c.storage != "" && (len(h.recs.traces) != 1 || !h.recs.traces[0].Images[0].Stored && !h.recs.traces[0].Images[1].Stored) {
					t.Fatalf("record %+v", h.recs.traces)
				}
			}
			b, _ := json.Marshal(tr)
			if strings.Contains(string(b), base64.StdEncoding.EncodeToString(testPNG(t))[:40]) {
				t.Fatalf("base64 in trace")
			}
		})
	}
}

type poolStub map[string]imaging.Image

func (p poolStub) Lookup(_ context.Context, uid string, _, _ bool) ([]imaging.Image, bool) {
	if img, ok := p[uid]; ok {
		return []imaging.Image{img}, false
	}
	return nil, false
}

func (poolStub) MarkOversize(context.Context, string) error { return nil }

func TestStoreImagesBySource(t *testing.T) {
	pool := poolStub{"up": {PNG: []byte("pooled"), Width: 4, Height: 3}}
	down := errors.New("read-only file system")
	for _, c := range []struct {
		name    string
		storage string
		pool    poolStub
		puts    *putSink
		stored  bool
		n       int
	}{
		{"kept, downloaded", "stored", nil, &putSink{}, true, 1},
		{"kept, pooled", "stored", pool, &putSink{}, true, 1},
		{"kept, pooled, put fails", "stored", pool, &putSink{err: down}, false, 0},
		{"kept, downloaded, no image store", "stored", nil, nil, false, 0},
		{"kept, pooled, no image store", "stored", pool, nil, false, 0},
		{"not kept, pooled", "metadata", pool, &putSink{}, true, 0},
		{"not kept, pooled, no image store", "metadata", pool, nil, true, 0},
		{"not kept, downloaded", "metadata", nil, &putSink{}, false, 0},
		{"not kept, downloaded, no image store", "metadata", nil, nil, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.grants.set = grants.Set{Images: true, ImageStorage: true}
			h.pool = c.pool
			h.imageFlow(t, c.storage, nil)
			h.runImages(t, c.puts)
			if len(h.recs.traces) != 1 || h.recs.traces[0].Outcome != records.OutcomeEnded {
				t.Fatalf("traces %+v", h.recs.traces)
			}
			for _, it := range h.recs.traces[0].Images {
				if want := c.stored && it.FileUniqueID == "up"; it.Stored != want {
					t.Errorf("entry %+v, want stored %v", it, want)
				}
			}
			if c.puts == nil {
				return
			}
			tried := c.n
			if c.puts.err != nil {
				tried = 1
			}
			if len(c.puts.put) != c.n || len(c.puts.ctxs) != tried {
				t.Errorf("puts %d tried %d, want %d and %d", len(c.puts.put), len(c.puts.ctxs), c.n, tried)
			}
			if failed := h.log.has("runner put image failed") != nil; failed != (c.puts.err != nil) {
				t.Errorf("put failure logged = %v", failed)
			}
		})
	}
}

func TestImageStoragePutFails(t *testing.T) {
	h := newHarness(t)
	h.grants.set = grants.Set{Images: true, ImageStorage: true}
	h.imageFlow(t, "stored", nil)
	h.runImages(t, &putSink{err: errors.New("read-only file system")})
	if len(h.recs.traces) != 1 || h.recs.traces[0].Outcome != records.OutcomeEnded || len(h.recs.logs) != 0 {
		t.Fatalf("traces %+v logs %+v", h.recs.traces, h.recs.logs)
	}
	for _, it := range h.recs.traces[0].Images {
		if it.Stored {
			t.Fatalf("entry %+v", it)
		}
	}
	if e := h.log.has("runner put image failed"); e == nil || e.level != slog.LevelError {
		t.Fatalf("no log")
	}
}

func TestDecisionAttempts(t *testing.T) {
	at := time.Date(2026, 12, 21, 1, 2, 3, 0, time.UTC)
	h := newHarness(t)
	recordFlow(h, t, "r")
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		res, err := yes(ctx, req)
		res.Requests = 3
		res.Attempts = []llmupstreams.Attempt{
			{StartedAt: at, Duration: 1500 * time.Millisecond, Waited: 200 * time.Millisecond, Outcome: llmclient.KindUpstreamError, Requests: 1, RetryAfter: 3 * time.Second},
			{StartedAt: at.Add(5 * time.Second), Duration: 10 * time.Millisecond, Outcome: llmclient.KindUpstreamError, Requests: 1},
			{StartedAt: at.Add(8 * time.Second), Duration: 20 * time.Millisecond, Outcome: "ok", Requests: 1},
		}
		return res, err
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 {
		t.Fatalf("traces = %d", len(h.recs.traces))
	}
	tr := h.recs.traces[0]
	if tr.Outcome != records.OutcomeEnded || tr.Recorded == nil || *tr.Recorded != "r" {
		t.Fatalf("trace = %+v", tr)
	}
	i64 := func(v int64) *int64 { return &v }
	one := 1
	want := []records.Attempt{
		{StartedAt: at, DurationMS: 1500, WaitedMS: i64(200), Outcome: llmclient.KindUpstreamError, Requests: &one, RetryAfterMS: i64(3000)},
		{StartedAt: at.Add(5 * time.Second), DurationMS: 10, Outcome: llmclient.KindUpstreamError, Requests: &one},
		{StartedAt: at.Add(8 * time.Second), DurationMS: 20, Outcome: "ok", Requests: &one},
	}
	if got := tr.Steps[1].Decision.Attempts; !reflect.DeepEqual(got, want) {
		t.Fatalf("attempts = %+v", got)
	}
	raw, err := json.Marshal(tr.Steps[1].Decision.Attempts[1])
	if err != nil || strings.Contains(string(raw), "waited_ms") || strings.Contains(string(raw), "retry_after_ms") || strings.Contains(string(raw), "stop") {
		t.Fatalf("json = %s %v", raw, err)
	}
}

func TestDecisionRetriesExhausted(t *testing.T) {
	h := newHarness(t)
	first := h.add(t, bp{onFailure: store.OnFailureContinue, nodes: []blueprint.GraphNode{recordNode("r0", "before"), decisionNode("d")},
		edges: [][2]string{{"src", "r0"}, {"r0", "d"}}})
	recordFlow(h, t, "after")
	calls := 0
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		calls++
		if calls > 1 {
			return yes(ctx, req)
		}
		var as []llmupstreams.Attempt
		for range 3 {
			as = append(as, llmupstreams.Attempt{StartedAt: time.Now(), Outcome: llmclient.KindUpstreamError, Requests: 1})
		}
		as[2].Stop = llmupstreams.StopRetriesExhausted
		return llmupstreams.InvokeResult{Requests: 3, Attempts: as}, &llmclient.Error{Kind: llmclient.KindUpstreamError, Status: 503}
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if got := h.labels(); got != "before,after" {
		t.Fatalf("labels = %q", got)
	}
	tr := h.recs.traces[0]
	if tr.BlueprintID != first || tr.Outcome != records.OutcomeFailed {
		t.Fatalf("trace = %+v", tr)
	}
	step := tr.Steps[len(tr.Steps)-1]
	if step.Error == nil || step.Error.Category != runner.CategoryUpstream || step.Error.Reason != llmclient.KindUpstreamError {
		t.Fatalf("step error = %+v", step.Error)
	}
	as := step.Decision.Attempts
	if len(as) != 3 || as[2].Stop != llmupstreams.StopRetriesExhausted || as[0].Stop != "" {
		t.Fatalf("attempts = %+v", as)
	}
}

func TestDecisionLimitWait(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "r")
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, fmt.Errorf("decide: %w", &llmupstreams.LimitWaitError{Why: "concurrency"})
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 {
		t.Fatalf("logs = %d", len(h.recs.logs))
	}
	tr := h.recs.logs[0]
	step := tr.Steps[len(tr.Steps)-1]
	if tr.Outcome != records.OutcomeFailed || step.Error == nil || step.Error.Category != runner.CategoryTimeout || step.Error.Reason != runner.ReasonLimitWait {
		t.Fatalf("trace %+v step %+v", tr, step.Error)
	}
	if step.Decision == nil || step.Decision.Attempts != nil {
		t.Fatalf("decision = %+v", step.Decision)
	}
}

func TestDecisionQuotaExhausted(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "r")
	reset := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, fmt.Errorf("decide: %w", &llmupstreams.QuotaError{ResetAt: reset, Unit: "calls", Limit: 3, Used: 3})
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 {
		t.Fatalf("logs = %d", len(h.recs.logs))
	}
	tr := h.recs.logs[0]
	step := tr.Steps[len(tr.Steps)-1]
	if tr.Outcome != records.OutcomeFailed || step.Error == nil || step.Error.Category != runner.CategoryQuota || step.Error.Reason != runner.ReasonQuotaExhausted {
		t.Fatalf("trace %+v step %+v", tr, step.Error)
	}
	if step.Decision == nil || step.Decision.Attempts != nil || step.Decision.QuotaResetAt == nil || !step.Decision.QuotaResetAt.Equal(reset) {
		t.Fatalf("decision = %+v", step.Decision)
	}
}

type quotaMarks struct {
	mu    sync.Mutex
	marks []records.QuotaFailure
	err   error
}

func (q *quotaMarks) MarkQuotaFailure(_ context.Context, f records.QuotaFailure) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.marks = append(q.marks, f)
	return q.err
}

func TestDecisionQuotaExhaustedMarks(t *testing.T) {
	h := newHarness(t)
	id := recordFlow(h, t, "r")
	reset := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{LLMUpstreamName: "平台 GPT"}, fmt.Errorf("decide: %w", &llmupstreams.QuotaError{ResetAt: reset, Unit: "calls", Limit: 3, Used: 3})
	}
	qm := &quotaMarks{}
	h.tune = func(o *runner.Options) { o.QuotaMarks = qm }
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(qm.marks) != 1 {
		t.Fatalf("marks = %+v", qm.marks)
	}
	m := qm.marks[0]
	step := h.recs.logs[0].Steps[len(h.recs.logs[0].Steps)-1]
	if m.BlueprintID != id || m.NodeID != "d" || m.NodeName != step.Name || m.LLMUpstreamID != step.Decision.LLMUpstream.ID ||
		m.LLMUpstreamName != "平台 GPT" || !m.ResetAt.Equal(reset) || m.At.IsZero() {
		t.Fatalf("mark = %+v", m)
	}
}

func TestDecisionQuotaMarkFailureOnlyLogs(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "r")
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, &llmupstreams.QuotaError{ResetAt: time.Now().Add(time.Hour)}
	}
	qm := &quotaMarks{err: errors.New("valkey down")}
	h.tune = func(o *runner.Options) { o.QuotaMarks = qm }
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 || h.recs.logs[0].Steps[len(h.recs.logs[0].Steps)-1].Error.Category != runner.CategoryQuota {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
	if h.log.has("runner mark quota failure failed") == nil {
		t.Fatal("no log")
	}
}

func TestDecisionOtherErrorNoMark(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "r")
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, &llmupstreams.LimitWaitError{Why: "concurrency"}
	}
	qm := &quotaMarks{}
	h.tune = func(o *runner.Options) { o.QuotaMarks = qm }
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(qm.marks) != 0 {
		t.Fatalf("marks = %+v", qm.marks)
	}
}

func TestHandleWaitsForExecution(t *testing.T) {
	h := newHarness(t)
	id := recordFlow(h, t, "x")
	entered, release := make(chan struct{}), make(chan struct{})
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		close(entered)
		<-release
		return yes(ctx, req)
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	r := h.runner()
	returned := make(chan struct{})
	go func() { h.handle(t, r, "t1"); close(returned) }()
	<-entered
	select {
	case <-returned:
		t.Fatal("Handle returned before the execution ended")
	default:
	}
	if r.Active() != 1 {
		t.Fatalf("active %d", r.Active())
	}
	close(release)
	<-returned
	if r.Active() != 0 || len(h.recs.traces) != 1 || h.recs.traces[0].BlueprintID != id {
		t.Fatalf("active %d traces %+v", r.Active(), h.recs.traces)
	}
	if h.mr.Exists(kv.TaskKey("t1")) {
		t.Fatal("staging not deleted")
	}
}

func kvWriteNode(id, command string) blueprint.GraphNode {
	c := kvtest.Config(command)
	c["max_wait"] = 10
	raw, _ := json.Marshal(c)
	return blueprint.GraphNode{ID: id, Kind: nodes.KindKVWrite, Ref: "kvdb1", Name: "写" + id, Config: raw}
}

func TestKVStepCopied(t *testing.T) {
	h := newHarness(t)
	now := time.Now().UTC()
	svc := groupkv.New(groupkv.Options{DB: h.db, KV: h.kv, Clock: func() time.Time { return now }})
	h.tune = func(o *runner.Options) { o.GroupKV = svc }
	h.add(t, bp{nodes: []blueprint.GraphNode{kvWriteNode("k", "INCR warn:{{ src.sender.id }}"), sinkNode("r")},
		edges: [][2]string{{"src", "k"}, {"k", "r"}},
		links: []blueprint.Edge{{ID: "l1", From: blueprint.PortRef{Node: "src", Port: nodes.VarSender}, To: blueprint.PortRef{Node: "k", Port: "src.sender"}}}})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 {
		t.Fatalf("traces %+v logs %+v", h.recs.traces, h.recs.logs)
	}
	st := h.recs.traces[0].Steps[1]
	if st.KV == nil || st.KV.Op != "incr" || !st.KV.Write || !reflect.DeepEqual(st.KV.Args, map[string]string{"key": "warn:9", "amount": "1"}) || st.KV.Result == nil ||
		st.KV.Result.Value != int64(1) || st.KV.Result.Full || st.KV.DryRun || st.KV.WaitedMS != 0 {
		t.Fatalf("kv step %+v / %+v", st.KV, st.KV.Result)
	}

	if err := h.db.Model(&store.Group{}).Where("id = ?", h.group.ID).Update("kv_disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	h.stage(t, "t2", nodes.MessageFacts{}, 0)
	h.run(t, "t2")
	if len(h.recs.logs) != 1 {
		t.Fatalf("logs %+v", h.recs.logs)
	}
	steps := h.recs.logs[0].Steps
	st = steps[len(steps)-1]
	if st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: runner.CategoryGroupKV, Reason: groupkv.ReasonDisabled}) ||
		st.KV == nil || st.KV.Op != "incr" || !reflect.DeepEqual(st.KV.Args, map[string]string{"key": "warn:9", "amount": "1"}) || st.KV.Result != nil {
		t.Fatalf("failed step %+v kv %+v", st, st.KV)
	}
}

func TestKVBusyMarked(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	svc := groupkv.New(groupkv.Options{DB: h.db, KV: h.kv, Clock: func() time.Time { return now }})
	h.tune = func(o *runner.Options) { o.GroupKV = svc; o.Clock = func() time.Time { return now } }
	r, b := 1, 1
	if err := svc.SetGroup(ctx, h.group.ID, groupkv.GroupSettings{Rate: &r, Burst: &b}); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if _, err := h.kv.TakeTurn(ctx, h.group.ID, now, 1, 1, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	id := h.add(t, bp{nodes: []blueprint.GraphNode{kvWriteNode("k", "INCR warn:{{ src.sender.id }}"), sinkNode("r")},
		edges: [][2]string{{"src", "k"}, {"k", "r"}},
		links: []blueprint.Edge{{ID: "l1", From: blueprint.PortRef{Node: "src", Port: nodes.VarSender}, To: blueprint.PortRef{Node: "k", Port: "src.sender"}}}})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.logs) != 1 {
		t.Fatalf("logs %+v traces %+v", h.recs.logs, h.recs.traces)
	}
	steps := h.recs.logs[0].Steps
	st := steps[len(steps)-1]
	if st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: runner.CategoryGroupKV, Reason: groupkv.ReasonBusy}) ||
		st.KV == nil || !reflect.DeepEqual(st.KV.Args, map[string]string{"key": "warn:9", "amount": "1"}) || st.KV.Result != nil {
		t.Fatalf("failed step %+v kv %+v", st, st.KV)
	}
	fs, err := svc.BusyFailures(ctx, h.group.ID)
	if err != nil || len(fs) != 1 || fs[0].BlueprintID != id || fs[0].NodeID != "k" || fs[0].NodeName != "写k" || !fs[0].At.Equal(now) {
		t.Fatalf("busy failures %+v %v", fs, err)
	}
	if n, err := svc.BusyCounts(ctx, []int64{h.group.ID}); err != nil || n[h.group.ID] != 1 {
		t.Fatalf("busy counts %v %v", n, err)
	}
}

type countingActions struct {
	mu   sync.Mutex
	reqs []actions.Request
}

func (c *countingActions) Do(_ context.Context, req actions.Request) actions.Result {
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	c.mu.Unlock()
	return actions.Result{Result: actions.ResultOK}
}

func sendMsgNode(id string) blueprint.GraphNode {
	return blueprint.GraphNode{ID: id, Kind: nodes.KindSendMessage, Name: "提醒" + id,
		Config: json.RawMessage(`{"text":"hi","mention_admins":false,"mentions":[],"delete_after":0}`)}
}

func heldFlow(h *harness, t *testing.T, pending string) int64 {
	t.Helper()
	id := h.add(t, bp{nodes: []blueprint.GraphNode{sendMsgNode("m"), labelsNode("l", "after"), sinkNode("r")},
		edges: [][2]string{{"src", "m"}, {"m", "l"}, {"l", "r"}}})
	if err := h.db.Model(&store.BlueprintVersion{}).Where("blueprint_id = ?", id).Update("pending_send_nodes", pending).Error; err != nil {
		t.Fatal(err)
	}
	return id
}

func TestHeldSendNodeSkipped(t *testing.T) {
	for _, held := range []bool{true, false} {
		h := newHarness(t)
		fa := &countingActions{}
		h.tune = func(o *runner.Options) { o.Actions = fa }
		pending := `[]`
		if held {
			pending = `["m"]`
		}
		heldFlow(h, t, pending)
		h.stage(t, "t1", nodes.MessageFacts{}, 0)
		h.run(t, "t1")
		if len(h.recs.traces) != 1 {
			t.Fatalf("held %v: traces %d", held, len(h.recs.traces))
		}
		tr := h.recs.traces[0]
		if got := stepPath(tr); got != "src,m,l,r" {
			t.Fatalf("held %v: path %s", held, got)
		}
		if tr.Outcome == records.OutcomeFailed {
			t.Fatalf("held %v: outcome %s", held, tr.Outcome)
		}
		step := tr.Steps[1]
		if !held {
			if len(fa.reqs) != 1 || step.Held != "" || step.Action == nil {
				t.Fatalf("not held: reqs %d step %+v", len(fa.reqs), step)
			}
			continue
		}
		if len(fa.reqs) != 0 {
			t.Fatalf("actions called %d times", len(fa.reqs))
		}
		if step.Status != records.StatusOK || step.Port == nil || *step.Port != nodes.PortOut || step.Held != records.HeldOwnerEnable ||
			step.Action != nil || step.Error != nil {
			t.Fatalf("held step %+v", step)
		}
		if l := labelStep(tr, "l"); l == nil || !slices.Contains(l.Added, "after") {
			t.Fatalf("labels after held step %+v", l)
		}
	}
}

func TestDryRunHeld(t *testing.T) {
	h := newDry(t)
	id := heldFlow(h.harness, t, `[]`)
	b, g := h.graph(t, id)
	profs := profiles.New(profiles.Options{DB: h.db, KV: h.kv, Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{runnerBot, h.profs}}}})
	o := runner.Options{DB: h.db, KV: h.kv, Bots: serving{}, Records: h.recs, Enrich: enrich.New(enrich.Options{Profiles: profs}),
		Grants: h.grants, LLMUpstreams: h.invoke, Actions: doPanics{}, Plan: h.plan, Images: h.puts, Log: slog.New(h.log)}
	tr := runner.New(o).DryRun(context.Background(), runner.DryRunInput{Group: h.group, BotID: runnerBot, Blueprint: b, Graph: g,
		Snapshot: dryMsg(), Pending: []string{"m"}})
	if got := stepPath(tr); got != "src,m,l,r" {
		t.Fatalf("path %s", got)
	}
	if s := tr.Steps[1]; s.Held != records.HeldOwnerEnable || s.Action != nil || s.Status != records.StatusOK {
		t.Fatalf("held step %+v", s)
	}
	if len(h.plan.reqs) != 0 {
		t.Fatalf("planned %d actions", len(h.plan.reqs))
	}
}

type changedActions struct{ n int }

func (a *changedActions) Do(context.Context, actions.Request) actions.Result {
	a.n++
	return actions.Result{Result: actions.ResultFailed, Reason: "service_bot_changed"}
}

func TestTraceCarriesBot(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "a")
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 {
		t.Fatalf("traces %d", len(h.recs.traces))
	}
	b := h.recs.traces[0].Bot
	if b == nil || b.ID != runnerBot || b.OwnerTgID == nil || *b.OwnerTgID != runnerOwner {
		t.Fatalf("bot %+v", b)
	}
}

func TestExpiredTraceCarriesBot(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "a")
	h.expiring(time.Second)
	h.stageAt(t, "t1", expNow.Add(-time.Minute))
	h.run(t, "t1")
	if len(h.recs.logs) != 1 || h.recs.logs[0].Bot == nil || h.recs.logs[0].Bot.ID != runnerBot {
		t.Fatalf("logs %+v", h.recs.logs)
	}
}

func TestServiceBotChangedStopsTask(t *testing.T) {
	h := newHarness(t)
	fa := &changedActions{}
	h.tune = func(o *runner.Options) { o.Actions = fa }
	first := h.add(t, bp{nodes: []blueprint.GraphNode{sendMsgNode("m"), sinkNode("r")}, edges: [][2]string{{"src", "m"}, {"m", "r"}}})
	recordFlow(h, t, "later")
	if err := h.db.Model(&store.Blueprint{}).Where("id = ?", first).Update("on_failure", store.OnFailureContinue).Error; err != nil {
		t.Fatal(err)
	}
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if fa.n != 1 || len(h.recs.traces) != 0 || len(h.recs.logs) != 1 {
		t.Fatalf("actions %d traces %d logs %d", fa.n, len(h.recs.traces), len(h.recs.logs))
	}
	tr := h.recs.logs[0]
	s := tr.Steps[len(tr.Steps)-1]
	if tr.BlueprintID != first || tr.Outcome != records.OutcomeFailed || s.Error == nil || s.Error.Category != runner.CategoryServiceBotChanged {
		t.Fatalf("trace %+v step %+v", tr, s)
	}
}

type onlyBot[T any] struct {
	bot int64
	c   T
}

func (b onlyBot[T]) ForBot(_ context.Context, botID int64) (T, error) {
	if botID != b.bot {
		var zero T
		return zero, errors.New("no client")
	}
	return b.c, nil
}

func (g *grantsStub) BudgetFor(context.Context, *store.Group) (grants.Budget, error) {
	return grants.Budget{}, nil
}

func TestRunAtIsStartedAt(t *testing.T) {
	h := newHarness(t)
	now := time.Date(2026, 12, 25, 8, 30, 15, 0, time.UTC)
	h.tune = func(o *runner.Options) { o.Clock = func() time.Time { return now } }
	h.add(t, bp{
		nodes: []blueprint.GraphNode{condNode("c", fmt.Sprintf("run.at == %d", now.Unix())), recordNode("r", "at")},
		edges: [][2]string{{"src", "c"}},
		links: []blueprint.Edge{link("y", "c", nodes.PortYes, "r", nodes.PortIn)},
	})
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.run(t, "t1")
	if len(h.recs.traces) != 1 || stepPath(h.recs.traces[0]) != "src,c(yes),rL,r" {
		t.Fatalf("traces = %+v", h.recs.traces)
	}
}

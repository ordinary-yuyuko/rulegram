package runner_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type planStub struct {
	mu   sync.Mutex
	reqs []actions.Request
}

func (p *planStub) Plan(_ context.Context, req actions.Request) actions.Result {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	p.mu.Unlock()
	return actions.Result{Result: actions.ResultDryRun}
}

type doPanics struct{}

func (doPanics) Do(context.Context, actions.Request) actions.Result {
	panic("Do called in a dry run")
}

type dryHarness struct {
	*harness

	plan    *planStub
	puts    *putSink
	sources []string
}

func newDry(t *testing.T) *dryHarness {
	return &dryHarness{harness: newHarness(t), plan: &planStub{}, puts: &putSink{}}
}

func (h *dryHarness) graph(t *testing.T, id int64) (*store.Blueprint, *blueprint.Graph) {
	t.Helper()
	b, err := store.GetBlueprint(context.Background(), h.db, h.group.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	v, err := store.GetVersion(context.Background(), h.db, h.group.ID, id, b.CurrentVersion)
	if err != nil {
		t.Fatal(err)
	}
	g, err := blueprint.DecodeGraph(v.Graph)
	if err != nil {
		t.Fatal(err)
	}
	return b, &g
}

func (h *dryHarness) dry(ctx context.Context, t *testing.T, id int64, snap material.Snapshot, seed enrich.Seed) records.Trace {
	t.Helper()
	b, g := h.graph(t, id)
	profs := profiles.New(profiles.Options{DB: h.db, KV: h.kv, Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{runnerBot, h.profs}}}})
	inv := h.invoke
	llm := invoker(func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		h.sources = append(h.sources, req.Source)
		return inv(ctx, req)
	})
	o := runner.Options{DB: h.db, KV: h.kv, Bots: serving{}, Records: h.recs, Enrich: enrich.New(enrich.Options{Profiles: profs}),
		Grants: h.grants, LLMUpstreams: llm, Actions: doPanics{}, Plan: h.plan, Images: h.puts, Log: slog.New(h.log)}
	if h.tune != nil {
		h.tune(&o)
	}
	return runner.New(o).DryRun(ctx, runner.DryRunInput{Group: h.group, BotID: runnerBot, Blueprint: b, Graph: g, Snapshot: snap, Seed: seed})
}

func dryMsg() material.Snapshot {
	return material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: -1001, Type: "supergroup"},
		Message: &material.Message{ID: 7, Text: material.OptString("buy now"), From: &material.Person{ID: 9, Name: "Alice"}}}
}

func (h *dryHarness) noSideEffects(t *testing.T) {
	t.Helper()
	if len(h.recs.traces) != 0 || len(h.recs.logs) != 0 || len(h.puts.put) != 0 {
		t.Fatalf("records %d traces %d puts %d", len(h.recs.traces), len(h.recs.logs), len(h.puts.put))
	}
}

func TestDryRunTriggerAndIgnoresSwitches(t *testing.T) {
	h := newDry(t)
	off := h.addFolder(t, "off", false)
	src := srcCfg()
	src.Exclude.Admins = true
	id := h.add(t, bp{folder: off, disabled: true, src: src, nodes: []blueprint.GraphNode{decisionNode("d"), sinkNode("r")}, edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	snap := dryMsg()
	tr := h.dry(context.Background(), t, id, snap, enrich.Seed{})
	if tr.Trigger != records.TriggerDryRun || !strings.HasPrefix(tr.TaskID, "dry-") {
		t.Fatalf("trigger %q task %q", tr.Trigger, tr.TaskID)
	}
	if got := stepPath(tr); got != "src,d,r" {
		t.Fatalf("path %s", got)
	}
	if !reflect.DeepEqual(h.sources, []string{llmupstreams.SourceDryRun}) {
		t.Fatalf("sources %v", h.sources)
	}
	if tr.Recorded == nil || *tr.Recorded != "r" {
		t.Fatalf("recorded %v", tr.Recorded)
	}
	h.noSideEffects(t)
	if h.log.has("runner blueprint executed") != nil {
		t.Fatal("finish ran")
	}
}

func TestDryRunSourceFromGraph(t *testing.T) {
	h := newDry(t)
	id := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	b, g := h.graph(t, id)
	for i := range g.Nodes {
		if g.Nodes[i].Kind == nodes.KindEventSource {
			c := srcCfg()
			c.SenderProfile = false
			g.Nodes[i].Config, _ = json.Marshal(c)
		}
	}
	o := runner.Options{DB: h.db, KV: h.kv, Grants: h.grants, LLMUpstreams: h.invoke, Plan: h.plan, Log: slog.New(h.log),
		Enrich: enrich.New(enrich.Options{Profiles: profiles.New(profiles.Options{DB: h.db, KV: h.kv, Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{runnerBot, h.profs}}}})})}
	tr := runner.New(o).DryRun(context.Background(), runner.DryRunInput{Group: h.group, BotID: runnerBot, Blueprint: b, Graph: g, Snapshot: dryMsg()})
	if h.profs.calls != 0 || len(tr.Profiles) != 0 {
		t.Fatalf("profile calls %d profiles %+v", h.profs.calls, tr.Profiles)
	}
}

func TestDryRunActsThroughPlan(t *testing.T) {
	h := newDry(t)
	id := h.add(t, bp{
		nodes: []blueprint.GraphNode{
			{ID: "del", Kind: nodes.KindDeleteMessage, Name: "删", Config: json.RawMessage(`{}`)},
			{ID: "dm", Kind: nodes.KindDMAdmins, Name: "私聊", Config: json.RawMessage(`{"to":"admins","selected":[],"text":"看看"}`)},
		},
		edges: [][2]string{{"src", "del"}, {"del", "dm"}},
		links: []blueprint.Edge{
			link("m1", "src", nodes.VarMessage, "del", nodes.PortMessage),
			link("m2", "src", nodes.VarMessage, "dm", nodes.PortAbout),
		},
	})
	tr := h.dry(context.Background(), t, id, dryMsg(), enrich.Seed{})
	if len(h.plan.reqs) != 2 {
		t.Fatalf("plan calls %d, steps %+v", len(h.plan.reqs), tr.Steps)
	}
	if dm := h.plan.reqs[1].DM; dm == nil || !dm.AboutDeleted || dm.AboutURL != "" {
		t.Fatalf("dm %+v", dm)
	}
	if a := tr.Steps[1].Action; a == nil || a.Result != actions.ResultDryRun {
		t.Fatalf("action step %+v", tr.Steps[1])
	}
	h.noSideEffects(t)
}

func TestDryRunStopAndRecordSteps(t *testing.T) {
	h := newDry(t)
	h.grants.set = grants.Set{}
	id := h.add(t, bp{
		nodes: []blueprint.GraphNode{labelsNode("l1", "ad"),
			{ID: "r", Kind: nodes.KindRecordSink, Name: "记录", Config: json.RawMessage(`{"image_storage":"stored"}`)},
			labelsNode("l2", "late"), stopNode("s")},
		edges: [][2]string{{"src", "l1"}, {"l1", "r"}, {"r", "l2"}, {"l2", "s"}},
	})
	tr := h.dry(context.Background(), t, id, dryMsg(), enrich.Seed{})
	var rec, stop *records.Step
	for i := range tr.Steps {
		switch tr.Steps[i].NodeID {
		case "r":
			rec = &tr.Steps[i]
		case "s":
			stop = &tr.Steps[i]
		}
	}
	want := &records.StepRecord{WouldRecord: true, Labels: []string{"ad"}, ImageStorage: records.ImageStorageMetadata, Downgraded: true}
	if rec == nil || !reflect.DeepEqual(rec.Record, want) {
		t.Fatalf("record step %+v", rec)
	}
	if stop == nil || stop.Stop != records.StopWouldStop {
		t.Fatalf("stop step %+v", stop)
	}
	if !reflect.DeepEqual(tr.Labels, []string{"ad", "late"}) || tr.StoppedFolder {
		t.Fatalf("labels %v stopped %v", tr.Labels, tr.StoppedFolder)
	}
	if tr.DurationMS < 0 {
		t.Fatal("duration")
	}
	h.noSideEffects(t)
}

func TestDryRunNotGranted(t *testing.T) {
	h := newDry(t)
	src := srcCfg()
	src.References = true
	id := h.add(t, bp{src: src, nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	snap := dryMsg()
	snap.Message.Text = material.OptString("看 @somechannel")
	tr := h.dry(context.Background(), t, id, snap, enrich.Seed{})
	if tr.Enrichment == nil || tr.Enrichment.References != records.EnrichmentNotGranted {
		t.Fatalf("enrichment %+v", tr.Enrichment)
	}
	for _, p := range tr.Profiles {
		if p.Kind != string(profiles.KindSender) {
			t.Fatalf("looked up %+v", p)
		}
	}
}

func TestDryRunTimeout(t *testing.T) {
	h := newDry(t)
	h.invoke = func(ctx context.Context, _ llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		<-ctx.Done()
		return llmupstreams.InvokeResult{}, ctx.Err()
	}
	id := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d"), sinkNode("r")}, edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	tr := h.dry(ctx, t, id, dryMsg(), enrich.Seed{})
	last := tr.Steps[len(tr.Steps)-1]
	if last.NodeID != "d" || last.Status != records.StatusFailed || tr.Outcome != records.OutcomeFailed {
		t.Fatalf("steps %+v", tr.Steps)
	}
	h.noSideEffects(t)
}

func TestDryRunQuotaExhausted(t *testing.T) {
	h := newDry(t)
	reset := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	h.invoke = func(ctx context.Context, _ llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		return llmupstreams.InvokeResult{}, &llmupstreams.QuotaError{ResetAt: reset}
	}
	qm := &quotaMarks{}
	h.tune = func(o *runner.Options) { o.QuotaMarks = qm }
	id := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d"), sinkNode("r")}, edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	tr := h.dry(context.Background(), t, id, dryMsg(), enrich.Seed{})
	if len(qm.marks) != 0 {
		t.Fatalf("marks = %+v", qm.marks)
	}
	last := tr.Steps[len(tr.Steps)-1]
	if last.NodeID != "d" || last.Error == nil || last.Error.Category != runner.CategoryQuota || last.Decision == nil ||
		last.Decision.QuotaResetAt == nil || !last.Decision.QuotaResetAt.Equal(reset) {
		t.Fatalf("step %+v", last)
	}
	h.noSideEffects(t)
}

type recordingPool struct {
	poolStub

	repairs []bool
	marked  []string
}

func (p *recordingPool) Lookup(ctx context.Context, uid string, frames, repair bool) ([]imaging.Image, bool) {
	p.repairs = append(p.repairs, repair)
	return p.poolStub.Lookup(ctx, uid, frames, repair)
}

func (p *recordingPool) MarkOversize(_ context.Context, uid string) error {
	p.marked = append(p.marked, uid)
	return nil
}

type bigTG struct{ imagesTG }

func (f *bigTG) DownloadFile(ctx context.Context, file material.File, limit int64) ([]byte, telegram.FileStatus, error) {
	if file.FileUniqueID == "big" {
		return nil, telegram.FileTooLarge, nil
	}
	return f.imagesTG.DownloadFile(ctx, file, limit)
}

func TestDryRunImagesReadOnly(t *testing.T) {
	h := newDry(t)
	h.grants.set = grants.Set{Images: true, ImageStorage: true}
	pool := &recordingPool{poolStub: poolStub{"pooled": {PNG: []byte("pooled"), Width: 4, Height: 3}}}
	tg := &bigTG{imagesTG{png: testPNG(t)}}
	h.tune = func(o *runner.Options) {
		profs := profiles.New(profiles.Options{DB: h.db, KV: h.kv, Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{runnerBot, tg}}}})
		o.Enrich = enrich.New(enrich.Options{Profiles: profs, Bots: onlyBot[enrich.Downloader]{runnerBot, tg}, Pool: pool})
		o.LLMUpstreams = imagesLLM{h.invoke}
	}
	src := srcCfg()
	src.Images = true
	id := h.add(t, bp{src: src, nodes: []blueprint.GraphNode{decisionNode("d"),
		{ID: "r", Kind: nodes.KindRecordSink, Name: "记录", Config: json.RawMessage(`{"image_storage":"stored"}`)}},
		edges: [][2]string{{"src", "d"}, {"d", "r"}}})
	snap := dryMsg()
	for _, uid := range []string{"pooled", "fetched", "big"} {
		snap.Message.Media = append(snap.Message.Media, material.Media{Type: "photo", Files: []material.File{{Role: material.RoleOriginal, FileID: "F" + uid, FileUniqueID: uid, Width: 40, Height: 30}}})
	}
	tr := h.dry(context.Background(), t, id, snap, enrich.Seed{})
	status := map[string]string{}
	for _, it := range tr.Images {
		status[it.FileUniqueID] = it.Status
		if it.Stored || (it.Key != nil) != (it.Status == enrich.StatusImageOK) || it.Key != nil && *it.Key != it.FileUniqueID {
			t.Errorf("entry %+v", it)
		}
	}
	if want := map[string]string{"pooled": "ok", "fetched": "ok", "big": "too_large"}; !reflect.DeepEqual(status, want) {
		t.Errorf("statuses %v, want %v", status, want)
	}
	if !reflect.DeepEqual(pool.repairs, []bool{false, false, false}) || len(pool.marked) != 0 {
		t.Errorf("repair %v marked %v", pool.repairs, pool.marked)
	}
	h.noSideEffects(t)
}

func TestDryRunRunAt(t *testing.T) {
	h := newDry(t)
	now := time.Date(2026, 12, 25, 8, 30, 15, 0, time.UTC)
	h.tune = func(o *runner.Options) { o.Clock = func() time.Time { return now } }
	id := h.add(t, bp{
		nodes: []blueprint.GraphNode{condNode("c", "run.at == 1700000000"), sinkNode("r")},
		edges: [][2]string{{"src", "c"}},
		links: []blueprint.Edge{link("y", "c", nodes.PortYes, "r", nodes.PortIn)},
	})
	if got := stepPath(h.dry(context.Background(), t, id, dryMsg(), enrich.Seed{})); got != "src,c(no)" {
		t.Fatalf("default path %s", got)
	}
	b, g := h.graph(t, id)
	tr := runner.New(runner.Options{DB: h.db, KV: h.kv, Grants: h.grants, LLMUpstreams: h.invoke, Plan: h.plan, Log: slog.New(h.log), Clock: func() time.Time { return now }}).
		DryRun(context.Background(), runner.DryRunInput{Group: h.group, BotID: runnerBot, Blueprint: b, Graph: g, Snapshot: dryMsg(), RunAt: 1700000000})
	if got := stepPath(tr); got != "src,c(yes),r" || !tr.StartedAt.Equal(now) {
		t.Fatalf("override path %s started %v", got, tr.StartedAt)
	}
}

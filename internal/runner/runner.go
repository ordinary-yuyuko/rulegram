package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/intake"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/profiles"
	"github.com/ordinary-yuyuko/rulegram/internal/queue"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type Groups interface {
	IsServing(ctx context.Context, g *store.Group) (bool, error)
}

type Records interface {
	WriteRecord(ctx context.Context, t records.Trace) error
	WriteTrace(ctx context.Context, t records.Trace, keptFor string) error
}

type Profiles interface {
	Get(ctx context.Context, kind profiles.Kind, target string) profiles.Result
}

type LLMUpstreams interface {
	Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error)
}

type CandidatesFunc func(ctx context.Context, groupID int64, event string) ([]blueprint.Candidate, error)

type Options struct {
	DB             *gorm.DB
	KV             *kv.Store
	Groups         Groups
	Blueprints     CandidatesFunc
	Records        Records
	Profiles       Profiles
	LLMUpstreams   LLMUpstreams
	Clock          func() time.Time
	TaskTimeout    time.Duration
	CleanupTimeout time.Duration
	Log            *slog.Logger
}

type Runner struct {
	o Options
}

func New(o Options) *Runner {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.TaskTimeout == 0 {
		o.TaskTimeout = 2 * time.Minute
	}
	if o.CleanupTimeout == 0 {
		o.CleanupTimeout = 5 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Blueprints == nil {
		db := o.DB
		o.Blueprints = func(ctx context.Context, groupID int64, event string) ([]blueprint.Candidate, error) {
			return blueprint.Candidates(ctx, db, groupID, event)
		}
	}
	return &Runner{o: o}
}

func (r *Runner) Handle(ctx context.Context, t queue.Task) {
	ctx, cancel := context.WithTimeout(ctx, r.o.TaskTimeout)
	defer cancel()
	taskID := t.Payload.TaskID
	if taskID == "" {
		taskID = t.ID
	}
	log := r.o.Log.With("task_id", taskID, "group_id", t.Payload.GroupID)
	defer r.cleanup(taskID, log)

	raw, found, err := r.o.KV.GetBytes(ctx, kv.TaskKey(taskID))
	if err != nil {
		log.Warn("runner read staging failed", "err", err)
		return
	}
	if !found {
		log.Warn("runner staging missing", "reason", ReasonStagingMissing)
		return
	}
	var st intake.Staged
	if err := json.Unmarshal(raw, &st); err != nil {
		log.Warn("runner bad staging", "err", err)
		return
	}

	g, err := store.GetGroup(ctx, r.o.DB, t.Payload.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		log.Warn("runner read group failed", "err", err)
		return
	}
	serving, err := r.o.Groups.IsServing(ctx, g)
	if err != nil {
		log.Warn("runner read serving failed", "err", err)
		return
	}
	if !serving {
		return
	}

	cands, err := r.o.Blueprints(ctx, g.ID, st.Snapshot.Event)
	if err != nil {
		log.Warn("runner read blueprints failed", "err", err)
		return
	}
	edited := st.Snapshot.Message != nil && st.Snapshot.Message.EditDate != 0
	trigger := t.Payload.Trigger
	if trigger == "" {
		trigger = records.TriggerAuto
	}
	stopped := map[int64]bool{}
	for _, c := range cands {
		if ctx.Err() != nil {
			break
		}
		if blueprint.Excluded(c.SourceConfig, st.Facts, edited) {
			continue
		}
		b, err := store.GetBlueprint(ctx, r.o.DB, g.ID, c.BlueprintID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err == nil && (!b.Enabled || stopped[b.FolderID]) {
			continue
		}
		if b == nil {
			b = &store.Blueprint{ID: c.BlueprintID, GroupID: g.ID}
		}
		tr := r.newTrace(taskID, trigger, g.ID, b, &st, edited)
		debugOn := b.DebugUntil != nil && b.DebugUntil.After(r.o.Clock())
		if err != nil {
			log.Error("runner read blueprint failed", "blueprint_id", c.BlueprintID, "err", err)
			r.failNoVersion(&tr)
		} else {
			r.execute(ctx, &tr, b, &st, c.SourceConfig, log)
		}
		r.finish(&tr, b, debugOn, log)
		if err == nil && tr.StoppedFolder {
			stopped[b.FolderID] = true
		}
	}
}

func (r *Runner) cleanup(taskID string, log *slog.Logger) {
	// The task's context has usually expired by now (that is often why we are here), and using it would make the delete fail outright.
	ctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
	defer cancel()
	if err := r.o.KV.Del(ctx, kv.TaskKey(taskID)); err != nil {
		log.Warn("runner delete staging failed", "err", err)
	}
}

func (r *Runner) newTrace(taskID, trigger string, groupID int64, b *store.Blueprint, st *intake.Staged, edited bool) records.Trace {
	tr := records.Trace{
		V:             records.TraceVersion,
		ID:            fmt.Sprintf("%s-%d", taskID, b.ID),
		TaskID:        taskID,
		GroupID:       groupID,
		BlueprintID:   b.ID,
		BlueprintName: b.Name,
		Event:         st.Snapshot.Event,
		Trigger:       trigger,
		Edited:        edited,
		StartedAt:     r.now(),
		Snapshot:      st.Snapshot,
		Profiles:      []records.ProfileUse{},
		Steps:         []records.Step{},
	}
	if edited {
		d := time.Unix(int64(st.Snapshot.Message.EditDate), 0).UTC()
		tr.EditDate = &d
	}
	if f := st.Facts.Message; f != nil {
		tr.Facts = records.Facts{SenderIsAdmin: &f.SenderIsAdmin, SenderIsBot: &f.SenderIsBot, AutomaticForward: &f.AutomaticForward}
	}
	if f := st.Facts.Join; f != nil {
		tr.Facts = records.Facts{MemberIsBot: &f.MemberIsBot, AddedByAdmin: &f.AddedByAdmin}
	}
	return tr
}

func (r *Runner) now() time.Time { return r.o.Clock().UTC() }

func (r *Runner) failNoVersion(tr *records.Trace) {
	e := internalErr()
	tr.Steps = append(tr.Steps, records.Step{StartedAt: r.now(), Status: records.StatusFailed, Error: &e})
	tr.Outcome = records.OutcomeFailed
}

func (r *Runner) execute(ctx context.Context, tr *records.Trace, b *store.Blueprint, st *intake.Staged, src nodes.EventSourceConfig, log *slog.Logger) {
	v, err := store.GetVersion(ctx, r.o.DB, b.GroupID, b.ID, b.CurrentVersion)
	if err != nil {
		log.Error("runner read version failed", "blueprint_id", b.ID, "version", b.CurrentVersion, "err", err)
		r.failNoVersion(tr)
		return
	}
	tr.VersionID, tr.Version = v.ID, v.Version
	var g blueprint.Graph
	if err := json.Unmarshal([]byte(v.Graph), &g); err != nil {
		log.Error("runner bad graph", "blueprint_id", b.ID, "version", v.Version, "err", err)
		r.failNoVersion(tr)
		return
	}
	byID := make(map[string]*blueprint.GraphNode, len(g.Nodes))
	var node *blueprint.GraphNode
	for i := range g.Nodes {
		n := &g.Nodes[i]
		byID[n.ID] = n
		if n.Kind == nodes.KindEventSource && node == nil {
			node = n
		}
	}
	if node == nil {
		log.Error("runner graph has no source", "blueprint_id", b.ID, "version", v.Version)
		r.failNoVersion(tr)
		return
	}
	next := make(map[blueprint.PortRef]string, len(g.Edges))
	for _, e := range g.Edges {
		next[e.From] = e.To.Node
	}
	ev := &env{r: r, snap: st.Snapshot, src: src, taskID: tr.TaskID, groupID: tr.GroupID, outputs: map[string]nodes.StepOutput{}}
	defer func() {
		tr.Profiles = append(tr.Profiles, ev.profiles...)
		tr.StoppedFolder = tr.StoppedFolder || ev.stopped
	}()

	for steps := 1; ; steps++ {
		step := records.Step{NodeID: node.ID, Kind: node.Kind, Name: node.Name, StartedAt: r.now()}
		if steps > len(g.Nodes) {
			log.Error("runner step limit exceeded", "blueprint_id", b.ID, "node_id", node.ID)
			r.fail(tr, step, internalErr())
			return
		}
		port, out, cfg, err := r.run(ctx, ev, node, src, log)
		step.DurationMS = r.now().Sub(step.StartedAt).Milliseconds()
		ev.outputs[node.ID] = out
		if out.Decision != nil {
			step.Decision = decisionStep(out.Decision, err == nil)
		}
		if err != nil {
			e := classify(ctx, err)
			if e.Category == CategoryInternal && !errors.Is(err, errPanic) {
				log.Error("runner node failed", "blueprint_id", b.ID, "node_id", node.ID, "err", err)
			}
			r.fail(tr, step, e)
			return
		}
		step.Status = records.StatusOK
		if port != "" {
			p := port
			step.Port = &p
		}
		tr.Steps = append(tr.Steps, step)
		if node.Kind == nodes.KindRecordSink {
			tr.Outcome = records.OutcomeRecorded
			hit := records.RecordHit{NodeID: node.ID}
			if rc, ok := cfg.(*nodes.RecordSinkConfig); ok {
				hit.Label = rc.Label
			}
			tr.Record = &hit
			return
		}
		to, ok := next[blueprint.PortRef{Node: node.ID, Port: port}]
		if !ok || byID[to] == nil {
			tr.Outcome = records.OutcomeEnded
			return
		}
		node = byID[to]
	}
}

func (r *Runner) fail(tr *records.Trace, step records.Step, e records.StepError) {
	step.Status = records.StatusFailed
	step.Error = &e
	tr.Steps = append(tr.Steps, step)
	tr.Outcome = records.OutcomeFailed
}

func (r *Runner) run(ctx context.Context, ev *env, n *blueprint.GraphNode, src nodes.EventSourceConfig, log *slog.Logger) (port string, out nodes.StepOutput, cfg nodes.Config, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Error("runner node panicked", "node_id", n.ID, "kind", n.Kind, "stack", string(debug.Stack()))
			port, err = "", errPanic
		}
	}()
	kind, ok := nodes.Get(n.Kind)
	if !ok {
		return "", nodes.StepOutput{}, nil, fmt.Errorf("unknown node kind %q", n.Kind)
	}
	if n.Kind == nodes.KindEventSource {
		cfg = &src
	} else {
		var errs []nodes.FieldError
		cfg, errs = kind.ParseConfig(n.Config, &src)
		if len(errs) > 0 {
			return "", nodes.StepOutput{}, nil, fmt.Errorf("bad config: %v", errs)
		}
	}
	port, out, err = kind.Run(ctx, ev, cfg)
	return port, out, cfg, err
}

func (r *Runner) finish(tr *records.Trace, b *store.Blueprint, debugOn bool, log *slog.Logger) {
	tr.DurationMS = r.now().Sub(tr.StartedAt).Milliseconds()
	if tr.Outcome == records.OutcomeRecorded && r.o.Records != nil {
		ctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
		err := r.o.Records.WriteRecord(ctx, *tr)
		cancel()
		if err != nil {
			log.Error("runner write record failed", "blueprint_id", tr.BlueprintID, "err", err)
			e := internalErr()
			last := &tr.Steps[len(tr.Steps)-1]
			last.Status, last.Error, last.Port = records.StatusFailed, &e, nil
			tr.Outcome, tr.Record = records.OutcomeFailed, nil
		}
	}
	if tr.Outcome == records.OutcomeFailed && b.OnFailure == store.OnFailureStop {
		tr.StoppedFolder = true
	}
	if (tr.Outcome == records.OutcomeFailed || debugOn) && r.o.Records != nil {
		kept := records.KeptForDebug
		if tr.Outcome == records.OutcomeFailed {
			kept = records.KeptForFailed
		}
		ctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
		err := r.o.Records.WriteTrace(ctx, *tr, kept)
		cancel()
		if err != nil {
			log.Error("runner write trace failed", "blueprint_id", tr.BlueprintID, "err", err)
		}
	}
	attrs := []any{"blueprint_id", tr.BlueprintID, "version", tr.Version, "outcome", tr.Outcome, "duration_ms", tr.DurationMS}
	if tr.Outcome == records.OutcomeFailed && len(tr.Steps) > 0 {
		last := tr.Steps[len(tr.Steps)-1]
		if last.Error != nil {
			attrs = append(attrs, "category", last.Error.Category, "reason", last.Error.Reason, "node_id", last.NodeID)
		}
	}
	log.Info("runner blueprint executed", attrs...)
}

func decisionStep(d *nodes.DecisionOutput, ok bool) *records.DecisionStep {
	ds := &records.DecisionStep{
		LLMUpstream:       &records.LLMUpstreamRef{Kind: d.LLMUpstream.Kind, ID: d.LLMUpstream.ID, Name: d.LLMUpstreamName},
		Model:             d.Model,
		KeyType:           d.KeyType,
		Requests:          d.Requests,
		InputTokens:       d.InputTokens,
		OutputTokens:      d.OutputTokens,
		Material:          d.Material,
		Response:          d.Response,
		ResponseTruncated: d.ResponseTruncated,
		Missing:           []records.Missing{},
	}
	for _, m := range d.Missing {
		ds.Missing = append(ds.Missing, records.Missing{Kind: m.Kind, Status: m.Status})
	}
	if ok && d.Answers != nil {
		ds.Answers = make(map[string]records.Answer, len(d.Answers))
		for q, a := range d.Answers {
			ds.Answers[q] = answer(a)
		}
	}
	return ds
}

func answer(a llmclient.Answer) records.Answer {
	out := records.Answer{Uncertain: a.Uncertain, Choice: a.Choice, Probability: a.Probability, Probabilities: a.Probabilities, Confidence: a.Confidence}
	if !a.Uncertain && a.Choice == "" {
		y := a.Yes
		out.Yes = &y
	}
	return out
}

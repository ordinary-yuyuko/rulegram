package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Bots interface {
	Resolve(ctx context.Context, groupID, botID, epoch int64) (ownerTgID int64, err error)
}

type Records interface {
	WriteRecord(ctx context.Context, t records.Trace) error
	WriteTrace(ctx context.Context, t records.Trace, keptFor string) error
}

type QuotaMarks interface {
	MarkQuotaFailure(ctx context.Context, f records.QuotaFailure) error
}

type Grants interface {
	For(ctx context.Context, g *store.Group) (grants.Set, error)
	BudgetFor(ctx context.Context, g *store.Group) (grants.Budget, error)
}

type LLMUpstreams interface {
	Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error)
	AcceptsImages(ctx context.Context, groupID int64, ref llmupstreams.LLMUpstreamRef) (bool, error)
}

type Actions interface {
	Do(ctx context.Context, req actions.Request) actions.Result
}

type Planner interface {
	Plan(ctx context.Context, req actions.Request) actions.Result
}

type Images interface {
	Put(ctx context.Context, key string, img imaging.Image, paired bool) error
}

type CandidatesFunc func(ctx context.Context, groupID int64, event string) ([]blueprint.Candidate, error)

type Options struct {
	DB             *gorm.DB
	KV             *kv.Store
	Bots           Bots
	Blueprints     CandidatesFunc
	Records        Records
	QuotaMarks     QuotaMarks
	Enrich         *enrich.Service
	Grants         Grants
	LLMUpstreams   LLMUpstreams
	Actions        Actions
	Plan           Planner
	Images         Images
	PublicURL      string
	Clock          func() time.Time
	TaskTimeout    time.Duration
	CleanupTimeout time.Duration
	PutTimeout     time.Duration
	MaxWait        time.Duration
	Slots          int
	SlotWait       time.Duration
	KVWaitPerGroup int
	KVWaitTotal    int
	GroupKV        *groupkv.Service
	Log            *slog.Logger
	ImageRef       func() string
}

type Runner struct {
	o     Options
	slots *slots
	root  context.Context
	stop  context.CancelFunc
	wg    sync.WaitGroup

	mu         sync.Mutex
	active     int
	waitGroups map[int64]int
	waitTotal  int
}

func New(o Options) *Runner {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.ImageRef == nil {
		o.ImageRef = newImageRef
	}
	if o.TaskTimeout == 0 {
		o.TaskTimeout = 2 * time.Minute
	}
	if o.CleanupTimeout == 0 {
		o.CleanupTimeout = 5 * time.Second
	}
	if o.PutTimeout == 0 {
		o.PutTimeout = 10 * time.Second
	}
	if o.Slots <= 0 {
		o.Slots = 1
	}
	if o.SlotWait == 0 {
		o.SlotWait = 30 * time.Second
	}
	if o.KVWaitPerGroup == 0 {
		o.KVWaitPerGroup = 600
	}
	if o.KVWaitTotal == 0 {
		o.KVWaitTotal = 1000
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Enrich == nil {
		o.Enrich = enrich.New(enrich.Options{})
	}
	if o.Blueprints == nil {
		db := o.DB
		o.Blueprints = func(ctx context.Context, groupID int64, event string) ([]blueprint.Candidate, error) {
			return blueprint.Candidates(ctx, db, groupID, event)
		}
	}
	root, stop := context.WithCancel(context.Background())
	return &Runner{o: o, slots: newSlots(o.Slots), root: root, stop: stop, waitGroups: map[int64]int{}}
}

func (r *Runner) Active() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}

func (r *Runner) start(ctx context.Context, body func(context.Context, *execution)) bool {
	wctx, cancel := context.WithTimeout(ctx, r.o.SlotWait)
	err := r.slots.acquire(wctx, false)
	cancel()
	if err != nil {
		return false
	}
	x := &execution{held: true, parked: make(chan struct{}), done: make(chan struct{})}
	r.mu.Lock()
	r.active++
	r.mu.Unlock()
	r.wg.Add(1)
	go r.exec(x, body)
	select {
	case <-x.done:
	case <-x.parked:
	}
	return true
}

func (r *Runner) exec(x *execution, body func(context.Context, *execution)) {
	// Not derived from asynq's ctx: Handle returns as soon as the execution first parks, and asynq cancels that ctx right after.
	ctx, cancel := context.WithTimeout(r.root, r.o.TaskTimeout)
	defer func() {
		cancel()
		if p := recover(); p != nil {
			r.o.Log.Error("runner execution panicked", "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
		}
		if x.held {
			r.slots.release()
		}
		r.mu.Lock()
		r.active--
		r.mu.Unlock()
		r.wg.Done()
		close(x.done)
	}()
	body(ctx, x)
}

// Drain waits for every execution to end. Those still running at the deadline can only be dropped, not put back: asynq recorded their tasks
// as done when Handle returned and will not hand them out again.
func (r *Runner) Drain(deadline time.Time) bool {
	if r.Active() == 0 {
		return true
	}
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	t := time.NewTimer(time.Until(deadline))
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
	}
	n := r.Active()
	r.stop()
	c := time.NewTimer(r.o.CleanupTimeout)
	defer c.Stop()
	select {
	case <-done:
	case <-c.C:
	}
	r.o.Log.Warn("runner dropped executions at shutdown", "count", n, "still_running", r.Active())
	return false
}

func (r *Runner) Handle(ctx context.Context, t queue.Task) {
	var p queue.EventPayload
	if err := json.Unmarshal(t.Payload, &p); err != nil {
		r.o.Log.WarnContext(ctx, "runner bad payload", "task_id", t.ID, "err", err)
		return
	}
	taskID := p.TaskID
	if taskID == "" {
		taskID = t.ID
	}
	log := r.o.Log.With("task_id", taskID, "group_id", p.GroupID)
	if r.start(ctx, func(ctx context.Context, x *execution) {
		defer r.cleanup(taskID, log)
		r.process(ctx, x, taskID, p, log)
	}) {
		return
	}
	defer r.cleanup(taskID, log)
	r.process(ctx, nil, taskID, p, log)
}

func (r *Runner) process(ctx context.Context, x *execution, taskID string, p queue.EventPayload, log *slog.Logger) {
	if p.BotID == 0 {
		log.DebugContext(ctx, "runner drop task without bot")
		return
	}
	raw, found, err := r.o.KV.GetBytes(ctx, kv.TaskKey(taskID))
	if err != nil {
		log.WarnContext(ctx, "runner read staging failed", "err", err)
		return
	}
	if !found {
		log.WarnContext(ctx, "runner staging missing", "reason", ReasonStagingMissing)
		return
	}
	var st intake.Staged
	if err := json.Unmarshal(raw, &st); err != nil {
		log.WarnContext(ctx, "runner bad staging", "err", err)
		return
	}

	g, err := store.GetGroup(ctx, r.o.DB, p.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		log.WarnContext(ctx, "runner read group failed", "err", err)
		return
	}
	owner, err := r.o.Bots.Resolve(ctx, g.ID, p.BotID, p.Epoch)
	if err != nil {
		log.DebugContext(ctx, "runner drop task", "reason", err)
		return
	}
	bot := &records.TraceBot{ID: p.BotID}
	if owner != 0 {
		bot.OwnerTgID = &owner
	}

	cands, err := r.o.Blueprints(ctx, g.ID, st.Snapshot.Event)
	if err != nil {
		log.WarnContext(ctx, "runner read blueprints failed", "err", err)
		return
	}
	edited := st.Snapshot.Message != nil && st.Snapshot.Message.EditDate != 0
	trigger := p.Trigger
	if trigger == "" {
		trigger = records.TriggerAuto
	}
	if queued := r.o.Clock().Sub(st.AcceptedAt); x == nil || (r.o.MaxWait > 0 && queued > r.o.MaxWait) {
		r.expire(ctx, taskID, trigger, g.ID, bot, cands, &st, edited, queued, log)
		return
	}
	stopped := map[int64]bool{}
	task := newTaskState()
	task.exec = x
	task.botID, task.epoch, task.ownerTgID = p.BotID, p.Epoch, owner
	r.prepareTask(ctx, task, g, p.BotID, log)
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
		tr.Bot = bot
		debugOn := b.DebugUntil != nil && b.DebugUntil.After(r.o.Clock())
		var ev *env
		if err != nil {
			log.ErrorContext(ctx, "runner read blueprint failed", "blueprint_id", c.BlueprintID, "err", err)
			r.failNoVersion(&tr)
		} else {
			ev = r.execute(ctx, &tr, g, task, b, &st, c.SourceConfig, log)
		}
		r.finish(&tr, b, debugOn, ev, log)
		if err == nil && tr.StoppedFolder {
			stopped[b.FolderID] = true
		}
		if task.botChanged {
			break
		}
	}
}

func (r *Runner) expire(ctx context.Context, taskID, trigger string, groupID int64, bot *records.TraceBot, cands []blueprint.Candidate, st *intake.Staged, edited bool, queued time.Duration, log *slog.Logger) {
	n := 0
	for _, c := range cands {
		if blueprint.Excluded(c.SourceConfig, st.Facts, edited) {
			continue
		}
		b, err := store.GetBlueprint(ctx, r.o.DB, groupID, c.BlueprintID)
		if err != nil || !b.Enabled {
			continue
		}
		// Whether an earlier blueprint in the folder would have stopped it is only known by executing that one, so every blueprint that would have run gets its own entry.
		tr := r.newTrace(taskID, trigger, groupID, b, st, edited)
		tr.Bot = bot
		tr.Outcome = records.OutcomeExpired
		tr.Version = b.CurrentVersion
		n++
		if r.o.Records == nil {
			continue
		}
		wctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
		err = r.o.Records.WriteTrace(wctx, tr, records.KeptForExpired)
		cancel()
		if err != nil {
			log.ErrorContext(ctx, "runner write trace failed", "blueprint_id", tr.BlueprintID, "err", err)
		}
	}
	log.InfoContext(ctx, "runner task expired", "queued_ms", queued.Milliseconds(), "count", n)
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
	if !st.AcceptedAt.IsZero() {
		q := tr.StartedAt.Sub(st.AcceptedAt).Milliseconds()
		tr.QueuedMS = &q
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

func (r *Runner) execute(ctx context.Context, tr *records.Trace, grp *store.Group, task *taskState, b *store.Blueprint, st *intake.Staged, src nodes.EventSourceConfig, log *slog.Logger) *env {
	v, err := store.GetVersion(ctx, r.o.DB, b.GroupID, b.ID, b.CurrentVersion)
	if err != nil {
		log.ErrorContext(ctx, "runner read version failed", "blueprint_id", b.ID, "version", b.CurrentVersion, "err", err)
		r.failNoVersion(tr)
		return nil
	}
	tr.VersionID, tr.Version = v.ID, v.Version
	g, err := blueprint.DecodeGraph(v.Graph)
	if err != nil {
		log.ErrorContext(ctx, "runner bad graph", "blueprint_id", b.ID, "version", v.Version, "err", err)
		r.failNoVersion(tr)
		return nil
	}
	pending, err := blueprint.DecodePending(v.PendingSendNodes)
	if err != nil {
		log.ErrorContext(ctx, "runner bad pending send nodes", "blueprint_id", b.ID, "version", v.Version, "err", err)
		r.failNoVersion(tr)
		return nil
	}
	ev := &env{r: r, snap: st.Snapshot, src: src, taskID: tr.TaskID, groupID: tr.GroupID, group: grp, task: task, tr: tr, runAt: tr.StartedAt.Unix()}
	ev.startEnrichment()
	ev.startImageStorage(&g)
	r.walk(ctx, &g, pending, src, ev, tr, log)
	return ev
}

func (r *Runner) walk(ctx context.Context, g *blueprint.Graph, pending []string, src nodes.EventSourceConfig, ev *env, tr *records.Trace, log *slog.Logger) {
	var node *blueprint.GraphNode
	byID := make(map[string]*blueprint.GraphNode, len(g.Nodes))
	for i := range g.Nodes {
		n := &g.Nodes[i]
		byID[n.ID] = n
		if n.Kind == nodes.KindEventSource && node == nil {
			node = n
		}
	}
	defer func() {
		tr.Profiles = append(tr.Profiles, ev.profiles...)
		tr.StoppedFolder = tr.StoppedFolder || ev.stopped
	}()
	if node == nil {
		log.ErrorContext(ctx, "runner graph has no source", "blueprint_id", tr.BlueprintID, "version", tr.Version)
		r.failNoVersion(tr)
		return
	}
	source := &nodes.Source{Ref: node.Ref, Config: &src}
	next := make(map[blueprint.PortRef]string, len(g.Edges))
	feeds := make(map[blueprint.PortRef]blueprint.PortRef, len(g.Edges))
	for _, e := range g.Edges {
		next[e.From] = e.To.Node
		feeds[e.To] = e.From
	}
	vals := map[blueprint.PortRef]nodes.Value{}
	ran := map[string]bool{}

	for steps := 1; ; steps++ {
		step := records.Step{NodeID: node.ID, Kind: node.Kind, Name: node.Name, StartedAt: r.now()}
		if steps > len(g.Nodes) {
			log.ErrorContext(ctx, "runner step limit exceeded", "blueprint_id", tr.BlueprintID, "node_id", node.ID)
			r.fail(tr, step, internalErr())
			return
		}
		if slices.Contains(pending, node.ID) {
			ran[node.ID] = true
			port := nodes.PortOut
			step.Status, step.Port, step.Held = records.StatusOK, &port, records.HeldOwnerEnable
			tr.Steps = append(tr.Steps, step)
			to, ok := next[blueprint.PortRef{Node: node.ID, Port: port}]
			if !ok || byID[to] == nil {
				tr.Outcome = records.OutcomeEnded
				return
			}
			node = byID[to]
			continue
		}
		ev.node = node
		res, _, err := r.run(ctx, ev, node, source, func(p nodes.Port) nodes.Value {
			from, ok := feeds[blueprint.PortRef{Node: node.ID, Port: p.Name}]
			if !ok || !ran[from.Node] {
				return nil
			}
			return vals[from]
		}, log)
		step.DurationMS = r.now().Sub(step.StartedAt).Milliseconds()
		ran[node.ID] = true
		for name, val := range res.Vars {
			vals[blueprint.PortRef{Node: node.ID, Port: name}] = val
		}
		recordStepOutput(&step, res, err == nil, tr)
		if err != nil {
			r.failNode(ctx, ev, node, tr, step, err, log)
			return
		}
		step.Status = records.StatusOK
		if res.Port != "" {
			p := res.Port
			step.Port = &p
		}
		tr.Steps = append(tr.Steps, step)
		if node.Kind == nodes.KindRecordSink {
			id := node.ID
			tr.Recorded = &id
		}
		if ev.dry {
			dryStep(tr, node, &tr.Steps[len(tr.Steps)-1])
		}
		to, ok := next[blueprint.PortRef{Node: node.ID, Port: res.Port}]
		if !ok || byID[to] == nil {
			tr.Outcome = records.OutcomeEnded
			return
		}
		node = byID[to]
	}
}

func recordStepOutput(step *records.Step, res nodes.Result, ok bool, tr *records.Trace) {
	if res.Step.Decision != nil {
		step.Decision = decisionStep(res.Step.Decision, ok)
		step.Decision.Images = decisionImages(res.Step.Images)
	}
	if c := res.Step.Condition; c != nil {
		step.Condition = conditionStep(c)
	}
	if a := res.Step.Action; a != nil {
		step.Action = actionStep(a)
	}
	if res.Step.Labels != nil {
		step.Labels = mergeLabels(tr, res.Step.Labels)
	}
	if k := res.Step.KV; k != nil {
		step.KV = kvStep(k)
	}
}

func (r *Runner) failNode(ctx context.Context, ev *env, node *blueprint.GraphNode, tr *records.Trace, step records.Step, err error, log *slog.Logger) {
	e := classify(ctx, err)
	if e.Category == CategoryInternal && !errors.Is(err, errPanic) {
		log.ErrorContext(ctx, "runner node failed", "blueprint_id", tr.BlueprintID, "node_id", node.ID, "err", err)
	}
	if e.Category == CategoryQuota && !ev.dry {
		r.markQuota(tr, &step, err, log)
	}
	if e.Category == CategoryGroupKV && e.Reason == groupkv.ReasonBusy && !ev.dry {
		r.markBusy(tr, ev.group.ID, &step, log)
	}
	if e.Category == CategoryServiceBotChanged {
		ev.task.botChanged = true
	}
	r.fail(tr, step, e)
}

func mergeLabels(tr *records.Trace, labels []string) *records.StepLabels {
	out := &records.StepLabels{Added: []string{}, Dropped: []string{}}
	for _, l := range labels {
		switch {
		case slices.Contains(tr.Labels, l):
		case len(tr.Labels) >= nodes.MaxLabelsPerRecord:
			out.Dropped = append(out.Dropped, l)
		default:
			tr.Labels = append(tr.Labels, l)
			out.Added = append(out.Added, l)
		}
	}
	return out
}

func (r *Runner) markQuota(tr *records.Trace, step *records.Step, err error, log *slog.Logger) {
	var qe *llmupstreams.QuotaError
	if r.o.QuotaMarks == nil || !errors.As(err, &qe) {
		return
	}
	f := records.QuotaFailure{BlueprintID: tr.BlueprintID, At: r.now(), NodeID: step.NodeID, NodeName: step.Name, ResetAt: qe.ResetAt}
	if d := step.Decision; d != nil && d.LLMUpstream != nil {
		f.LLMUpstreamID, f.LLMUpstreamName = d.LLMUpstream.ID, d.LLMUpstream.Name
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
	defer cancel()
	if err := r.o.QuotaMarks.MarkQuotaFailure(ctx, f); err != nil {
		log.Error("runner mark quota failure failed", "blueprint_id", tr.BlueprintID, "err", err)
	}
}

func (r *Runner) markBusy(tr *records.Trace, groupID int64, step *records.Step, log *slog.Logger) {
	if r.o.GroupKV == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
	defer cancel()
	if err := r.o.GroupKV.MarkBusy(ctx, tr.BlueprintID, groupID, step.NodeID, step.Name, r.now()); err != nil {
		log.Error("runner mark group kv busy failed", "blueprint_id", tr.BlueprintID, "err", err)
	}
}

func (r *Runner) fail(tr *records.Trace, step records.Step, e records.StepError) {
	step.Status = records.StatusFailed
	step.Error = &e
	tr.Steps = append(tr.Steps, step)
	tr.Outcome = records.OutcomeFailed
}

func (r *Runner) run(ctx context.Context, ev *env, n *blueprint.GraphNode, source *nodes.Source, input func(nodes.Port) nodes.Value, log *slog.Logger) (res nodes.Result, cfg nodes.Config, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.ErrorContext(ctx, "runner node panicked", "node_id", n.ID, "kind", n.Kind, "stack", string(debug.Stack()))
			res, err = nodes.Result{Step: res.Step}, errPanic
		}
	}()
	kind, ok := nodes.Get(n.Kind)
	if !ok {
		return nodes.Result{}, nil, fmt.Errorf("unknown node kind %q", n.Kind)
	}
	if n.Kind == nodes.KindEventSource {
		cfg = source.Config
	} else {
		var errs []nodes.FieldError
		cfg, errs = kind.ParseConfig(n.Config, source)
		if len(errs) > 0 {
			return nodes.Result{}, nil, fmt.Errorf("bad config: %v", errs)
		}
	}
	in := map[string]nodes.Value{}
	for _, p := range kind.Ports(cfg) {
		if p.Kind != nodes.PortDataIn {
			continue
		}
		v := input(p)
		if v == nil && p.Required && !kind.AcceptsNil() {
			return nodes.Result{}, cfg, &nilInputError{port: p.Name}
		}
		in[p.Name] = v
	}
	res, err = kind.Run(ctx, ev, cfg, in)
	return res, cfg, err
}

func (r *Runner) finish(tr *records.Trace, b *store.Blueprint, debugOn bool, ev *env, log *slog.Logger) {
	tr.DurationMS = r.now().Sub(tr.StartedAt).Milliseconds()
	if tr.Recorded != nil || tr.Outcome == records.OutcomeFailed || debugOn {
		r.storeImages(tr, ev, log)
	}
	if tr.Recorded != nil && r.o.Records != nil {
		ctx, cancel := context.WithTimeout(context.Background(), r.o.CleanupTimeout)
		err := r.o.Records.WriteRecord(ctx, *tr)
		cancel()
		if err != nil {
			log.Error("runner write record failed", "blueprint_id", tr.BlueprintID, "err", err)
			tr.Outcome = records.OutcomeFailed
			tr.Error = &records.StepError{Category: CategoryInternal, Reason: ReasonRecordWrite}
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
	if tr.QueuedMS != nil {
		attrs = append(attrs, "queued_ms", *tr.QueuedMS)
	}
	if tr.Outcome == records.OutcomeFailed && tr.Error != nil {
		attrs = append(attrs, "category", tr.Error.Category, "reason", tr.Error.Reason)
	} else if tr.Outcome == records.OutcomeFailed && len(tr.Steps) > 0 {
		last := tr.Steps[len(tr.Steps)-1]
		if last.Error != nil {
			attrs = append(attrs, "category", last.Error.Category, "reason", last.Error.Reason, "node_id", last.NodeID)
		}
	}
	log.Info("runner blueprint executed", attrs...)
}

func (r *Runner) storeImages(tr *records.Trace, ev *env, log *slog.Logger) {
	if ev == nil {
		return
	}
	kept := tr.KeptImages()
	hasLast := map[string]bool{}
	for _, it := range tr.Images {
		if it.Kind == material.KindGIFLast && it.Status == enrich.StatusImageOK {
			hasLast[it.FileUniqueID] = true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.o.PutTimeout)
	defer cancel()
	done := map[string]bool{}
	for i := range tr.Images {
		it := &tr.Images[i]
		img := ev.pngs[it.ID]
		if it.Status != enrich.StatusImageOK || it.Key == nil || img == nil {
			continue
		}
		if !kept[it.ID] {
			// No Put here: it would refresh put_at and so keep the image longer on behalf of a group that does not store images.
			it.Stored = ev.pooled[it.ID]
			continue
		}
		if r.o.Images == nil {
			continue
		}
		ok, tried := done[*it.Key]
		if !tried {
			// Images taken from the pool too: without a fresh put_at, cleanup could delete one before its ref is written.
			err := r.o.Images.Put(ctx, *it.Key, *img, it.Kind == material.KindGIFFirst && hasLast[it.FileUniqueID])
			if err != nil {
				log.Error("runner put image failed", "blueprint_id", tr.BlueprintID, "image", it.ID, "err", err)
			}
			ok = err == nil
			done[*it.Key] = ok
		}
		it.Stored = ok
	}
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
		QuotaResetAt:      d.QuotaResetAt,
	}
	for _, m := range d.Missing {
		ds.Missing = append(ds.Missing, records.Missing{Kind: m.Kind, Status: m.Status})
	}
	for _, a := range d.Attempts {
		n := a.Requests
		ds.Attempts = append(ds.Attempts, records.Attempt{
			StartedAt:    a.StartedAt,
			DurationMS:   a.Duration.Milliseconds(),
			WaitedMS:     optMS(a.Waited),
			Outcome:      a.Outcome,
			Requests:     &n,
			RetryAfterMS: optMS(a.RetryAfter),
			Stop:         a.Stop,
		})
	}
	if ok && d.Answers != nil {
		ds.Answers = make(map[string]records.Answer, len(d.Answers))
		for q, a := range d.Answers {
			ds.Answers[q] = answer(a)
		}
	}
	return ds
}

func optMS(d time.Duration) *int64 {
	if d <= 0 {
		return nil
	}
	ms := d.Milliseconds()
	return &ms
}

func decisionImages(im *nodes.ImagesOutput) *records.DecisionImages {
	if im == nil {
		return nil
	}
	out := &records.DecisionImages{Sent: make([]records.SentImage, len(im.Sent)), Reason: im.Reason}
	for i, s := range im.Sent {
		out.Sent[i] = records.SentImage{Ref: s.Ref, Image: s.Image}
	}
	return out
}

func conditionStep(c *nodes.ConditionOutput) *records.ConditionStep {
	cs := &records.ConditionStep{Expr: c.Expr, Result: c.Result, Reads: make([]records.Read, len(c.Reads))}
	for i, r := range c.Reads {
		cs.Reads[i] = records.Read{Path: r.Path, Nil: r.Nil, NilAt: r.NilAt, Value: r.Value}
	}
	if e := c.Error; e != nil {
		cs.Error = &records.ExprIssue{Code: e.Code, From: e.From, To: e.To, Param: e.Param, Detail: e.Detail}
	}
	return cs
}

func kvStep(k *nodes.KVTrace) *records.KVStep {
	ks := &records.KVStep{Op: k.Op, Args: maps.Clone(k.Args), Write: k.Write, DryRun: k.DryRun, WaitedMS: k.Waited.Milliseconds()}
	if r := k.Result; r != nil {
		f := r.Fields
		out := &records.KVResult{Value: f["value"], Number: f["number"], Bool: f["bool"], Full: r.Full}
		if v, ok := f["exists"].(bool); ok {
			out.Exists = &v
		}
		if v, ok := f["ok"].(bool); ok {
			out.OK = &v
		}
		ks.Result = out
	}
	if e := k.Error; e != nil {
		ks.Error = &records.ExprIssue{Code: e.Code, From: e.From, To: e.To, Param: e.Param, Detail: e.Detail, Field: k.ErrorField}
	}
	return ks
}

func answer(a llmclient.Answer) records.Answer {
	out := records.Answer{Uncertain: a.Uncertain, Choice: a.Choice, Probability: a.Probability, Probabilities: a.Probabilities, Confidence: a.Confidence}
	if !a.Uncertain && a.Choice == "" {
		y := a.Yes
		out.Yes = &y
	}
	return out
}

func actionStep(a *nodes.ActionTrace) *records.ActionStep {
	as := &records.ActionStep{
		Action: a.Action, Result: a.Result, Reason: a.Reason, Raw: a.Raw, Effective: a.Effective,
		MessageID: a.MessageID, Seconds: a.Seconds, Text: a.Text, Truncated: a.Truncated,
		ReplyTo: a.ReplyTo, DeleteAfter: a.DeleteAfter,
	}
	if t := a.Target; t != nil {
		as.Target = &records.ActionTarget{ID: t.ID, Name: t.Name, Channel: t.IsChannel}
	}
	if a.Reads != nil {
		as.Reads = make([]records.Read, len(a.Reads))
		for i, r := range a.Reads {
			as.Reads[i] = records.Read{Path: r.Path, Nil: r.Nil, NilAt: r.NilAt, Value: r.Value}
		}
	}
	if e := a.Error; e != nil {
		as.Error = &records.ExprIssue{Code: e.Code, From: e.From, To: e.To, Param: e.Param, Detail: e.Detail}
	}
	for _, m := range a.Mentions {
		as.Mentions = append(as.Mentions, records.ActionMention{ID: m.TgID, Name: m.Name, Username: m.Username, Channel: m.IsChannel, Source: m.Source})
	}
	for _, rc := range a.Recipients {
		as.Recipients = append(as.Recipients, records.ActionRecipient{ID: rc.TgID, Name: rc.Name, Result: rc.Result, Reason: rc.Reason, Merged: rc.Merged, Text: rc.Text,
			Attempts: actionAttempts(rc.Attempts)})
	}
	as.Attempts = actionAttempts(a.Attempts)
	return as
}

func actionAttempts(in []actions.Attempt) []records.Attempt {
	if len(in) == 0 {
		return nil
	}
	out := make([]records.Attempt, len(in))
	for i, a := range in {
		out[i] = records.Attempt{StartedAt: a.StartedAt, DurationMS: a.Duration.Milliseconds(), Outcome: a.Outcome, Stop: a.Stop}
		if a.RetryAfter > 0 {
			ms := a.RetryAfter.Milliseconds()
			out[i].RetryAfterMS = &ms
		}
	}
	return out
}

func (r *Runner) prepareTask(ctx context.Context, task *taskState, g *store.Group, botID int64, log *slog.Logger) {
	var lim enrich.Limit
	if r.o.Grants != nil {
		if set, err := r.o.Grants.For(ctx, g); err != nil {
			log.ErrorContext(ctx, "runner read grants failed", "err", err)
		} else {
			task.grants = set
		}
		if b, err := r.o.Grants.BudgetFor(ctx, g); err != nil {
			log.ErrorContext(ctx, "runner read lookup budget failed", "err", err)
		} else {
			lim = enrich.Limit{Lookups: b.Lookups, Window: b.Duration()}
		}
	}
	task.session = r.o.Enrich.Session(botID, lim)
}

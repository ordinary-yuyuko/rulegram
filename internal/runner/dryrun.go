package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type DryRunInput struct {
	Group     *store.Group
	BotID     int64
	Blueprint *store.Blueprint
	Graph     *blueprint.Graph
	Pending   []string
	Snapshot  material.Snapshot
	Seed      enrich.Seed
	RunAt     int64
}

func (r *Runner) DryRun(ctx context.Context, in DryRunInput) records.Trace {
	var b [8]byte
	_, _ = rand.Read(b[:])
	taskID := "dry-" + hex.EncodeToString(b[:])
	log := r.o.Log.With("task_id", taskID, "group_id", in.Group.ID)
	st := &intake.Staged{Snapshot: in.Snapshot}
	edited := in.Snapshot.Message != nil && in.Snapshot.Message.EditDate != 0
	tr := r.newTrace(taskID, records.TriggerDryRun, in.Group.ID, in.Blueprint, st, edited)
	tr.Version = in.Blueprint.CurrentVersion

	task := newTaskState()
	task.botID = in.BotID
	r.prepareTask(ctx, task, in.Group, in.BotID, log)
	task.session.Seed(in.Seed)
	task.session.ReadOnly()
	src := graphSource(in.Graph)
	ev := &env{r: r, snap: in.Snapshot, src: src, taskID: taskID, groupID: in.Group.ID, group: in.Group, task: task, tr: &tr, dry: true, runAt: in.RunAt}
	if ev.runAt == 0 {
		ev.runAt = tr.StartedAt.Unix()
	}
	ev.startEnrichment()
	ev.startImageStorage(in.Graph)
	r.walk(ctx, in.Graph, in.Pending, src, ev, &tr, log)
	tr.DurationMS = r.now().Sub(tr.StartedAt).Milliseconds()
	return tr
}

func graphSource(g *blueprint.Graph) nodes.EventSourceConfig {
	k, _ := nodes.Get(nodes.KindEventSource)
	for _, n := range g.Nodes {
		if n.Kind != nodes.KindEventSource {
			continue
		}
		if c, errs := k.ParseConfig(n.Config, nil); len(errs) == 0 {
			if sc, ok := c.(*nodes.EventSourceConfig); ok {
				return *sc
			}
		}
		break
	}
	return nodes.EventSourceConfig{}
}

func dryStep(tr *records.Trace, node *blueprint.GraphNode, step *records.Step) {
	switch node.Kind {
	case nodes.KindStop:
		step.Stop = records.StopWouldStop
	case nodes.KindRecordSink:
		rec := &records.StepRecord{WouldRecord: true, Labels: slices.Clone(tr.Labels), ImageStorage: records.ImageStorageMetadata}
		if rec.Labels == nil {
			rec.Labels = []string{}
		}
		if is := tr.ImageStorage; is != nil {
			rec.ImageStorage, rec.Downgraded = is.Actual, is.Downgraded
		}
		step.Record = rec
	}
}

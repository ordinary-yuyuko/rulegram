package runner_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/madousho-ai/rulegram/internal/blueprint"
	"github.com/madousho-ai/rulegram/internal/enrich"
	"github.com/madousho-ai/rulegram/internal/groups"
	"github.com/madousho-ai/rulegram/internal/intake"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/llmupstreams"
	"github.com/madousho-ai/rulegram/internal/material"
	"github.com/madousho-ai/rulegram/internal/nodes"
	"github.com/madousho-ai/rulegram/internal/records"
	"github.com/madousho-ai/rulegram/internal/runner"
	"github.com/madousho-ai/rulegram/internal/store"
)

var expNow = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

func (h *harness) stageAt(t *testing.T, taskID string, accepted time.Time) {
	t.Helper()
	st := intake.Staged{
		Snapshot: material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: h.group.ChatID, Type: "supergroup"},
			Message: &material.Message{ID: 7, Text: "buy now", From: &material.Person{ID: 9, Name: "Alice"}}},
		Facts:      nodes.Facts{Message: &nodes.MessageFacts{SenderIsBot: true}},
		AcceptedAt: accepted,
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.kv.SetJSON(context.Background(), kv.TaskKey(taskID), raw, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) expiring(maxWait time.Duration) *int {
	calls := 0
	inner := h.invoke
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		calls++
		return inner(ctx, req)
	}
	h.tune = func(o *runner.Options) {
		o.Clock = func() time.Time { return expNow }
		o.MaxWait = maxWait
	}
	return &calls
}

func TestQueuedMS(t *testing.T) {
	h := newHarness(t)
	future := expNow.Add(time.Hour)
	recordFlow(h, t, "a", func(b *bp) { b.debug = &future })
	calls := h.expiring(0)
	h.stageAt(t, "t1", expNow.Add(-3*time.Second))
	h.run(t, "t1")
	if *calls != 1 || len(h.recs.traces) != 1 {
		t.Fatalf("calls %d traces %d", *calls, len(h.recs.traces))
	}
	tr := h.recs.traces[0]
	if tr.QueuedMS == nil || *tr.QueuedMS != 3000 || tr.Outcome != records.OutcomeEnded {
		t.Fatalf("trace = %+v", tr)
	}
	if len(h.recs.logs) != 1 || h.recs.logs[0].QueuedMS == nil || *h.recs.logs[0].QueuedMS != 3000 {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
	if e := h.log.has("runner blueprint executed"); e == nil || e.attrs["queued_ms"] != int64(3000) {
		t.Fatalf("log = %+v", e)
	}
}

func TestQueuedUnderMaxWait(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "a")
	calls := h.expiring(5 * time.Second)
	h.stageAt(t, "t1", expNow.Add(-5*time.Second))
	h.run(t, "t1")
	if *calls != 1 || len(h.recs.traces) != 1 || len(h.recs.logs) != 0 {
		t.Fatalf("calls %d traces %d logs %d", *calls, len(h.recs.traces), len(h.recs.logs))
	}
}

func TestExpired(t *testing.T) {
	h := newHarness(t)
	a := recordFlow(h, t, "a")
	recordFlow(h, t, "excluded", func(b *bp) { b.src.Exclude.Bots = true })
	recordFlow(h, t, "off", func(b *bp) { b.disabled = true })
	c := h.add(t, bp{onFailure: store.OnFailureStop, nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	calls := h.expiring(time.Second)
	h.stageAt(t, "t1", expNow.Add(-1500*time.Millisecond))
	h.run(t, "t1")
	if *calls != 0 || len(h.recs.traces) != 0 || len(h.log.executed()) != 0 {
		t.Fatalf("calls %d traces %d executed %d", *calls, len(h.recs.traces), len(h.log.executed()))
	}
	if len(h.recs.logs) != 2 {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
	for i, id := range []int64{a, c} {
		tr := h.recs.logs[i]
		if tr.BlueprintID != id || tr.Outcome != records.OutcomeExpired || tr.KeptFor != records.KeptForExpired || tr.QueuedMS == nil || *tr.QueuedMS != 1500 ||
			len(tr.Steps) != 0 || tr.Steps == nil || tr.Version != 1 || tr.VersionID != 0 || tr.Error != nil || tr.DurationMS != 0 ||
			tr.Snapshot.Message == nil || tr.Snapshot.Message.Text != "buy now" || tr.Trigger != records.TriggerAuto {
			t.Fatalf("log %d = %+v", i, tr)
		}
	}
	e := h.log.has("runner task expired")
	if e == nil || e.attrs["queued_ms"] != int64(1500) || e.attrs["count"] != int64(2) || e.attrs["task_id"] != "t1" || e.attrs["group_id"] != h.group.ID {
		t.Fatalf("log = %+v", e)
	}
	if h.mr.Exists(kv.TaskKey("t1")) {
		t.Fatal("staging key left behind")
	}
}

func TestExpiredIgnoresStopAndDebug(t *testing.T) {
	h := newHarness(t)
	s := stopFlow(h, t, "stop")
	after := recordFlow(h, t, "after")
	h.expiring(time.Second)
	h.stageAt(t, "t1", expNow.Add(-2*time.Second))
	h.run(t, "t1")
	if len(h.recs.logs) != 2 || h.recs.logs[0].BlueprintID != s || h.recs.logs[1].BlueprintID != after || h.recs.logs[0].StoppedFolder {
		t.Fatalf("logs = %+v", h.recs.logs)
	}
}

type notServing struct{}

func (notServing) ServiceState(context.Context, *store.Group) (groups.ServiceState, error) {
	return groups.ServiceState{Why: "main_bot_absent"}, nil
}

type otherBot struct{}

func (otherBot) ServiceState(context.Context, *store.Group) (groups.ServiceState, error) {
	return groups.ServiceState{Admitted: true, BotID: runnerBot + 1, Serving: true}, nil
}

func TestExpiredSkipsGroupAndStaging(t *testing.T) {
	t.Run("not serving", func(t *testing.T) {
		h := newHarness(t)
		recordFlow(h, t, "a")
		h.expiring(time.Second)
		tune := h.tune
		h.tune = func(o *runner.Options) { tune(o); o.Groups = notServing{} }
		h.stageAt(t, "t1", expNow.Add(-time.Minute))
		h.run(t, "t1")
		if len(h.recs.logs) != 0 || h.log.has("runner task expired") != nil {
			t.Fatalf("logs = %+v", h.recs.logs)
		}
	})
	t.Run("other bot", func(t *testing.T) {
		h := newHarness(t)
		recordFlow(h, t, "a")
		h.expiring(time.Second)
		tune := h.tune
		h.tune = func(o *runner.Options) { tune(o); o.Groups = otherBot{} }
		h.stageAt(t, "t1", expNow.Add(-time.Minute))
		h.run(t, "t1")
		if len(h.recs.logs) != 0 || h.log.has("runner task expired") != nil {
			t.Fatalf("logs = %+v", h.recs.logs)
		}
	})
	t.Run("no bot", func(t *testing.T) {
		h := newHarness(t)
		recordFlow(h, t, "a")
		h.expiring(time.Second)
		h.stageAt(t, "t1", expNow.Add(-time.Minute))
		h.noBot = true
		h.run(t, "t1")
		if len(h.recs.logs) != 0 || h.log.has("runner task expired") != nil {
			t.Fatalf("logs = %+v", h.recs.logs)
		}
		if h.mr.Exists(kv.TaskKey("t1")) {
			t.Fatal("staging kept")
		}
	})
	t.Run("group missing", func(t *testing.T) {
		h := newHarness(t)
		recordFlow(h, t, "a")
		h.expiring(time.Second)
		h.stageAt(t, "t1", expNow.Add(-time.Minute))
		h.group = &store.Group{ID: h.group.ID + 1000, ChatID: h.group.ChatID}
		h.run(t, "t1")
		if len(h.recs.logs) != 0 || h.log.has("runner task expired") != nil {
			t.Fatalf("logs = %+v", h.recs.logs)
		}
	})
	t.Run("staging missing", func(t *testing.T) {
		h := newHarness(t)
		recordFlow(h, t, "a")
		h.expiring(time.Second)
		h.run(t, "t1")
		if len(h.recs.logs) != 0 || h.log.has("runner staging missing") == nil || h.log.has("runner task expired") != nil {
			t.Fatalf("logs = %+v", h.recs.logs)
		}
	})
}

func TestDryRunNoQueuedMS(t *testing.T) {
	h := newDry(t)
	id := h.add(t, bp{nodes: []blueprint.GraphNode{decisionNode("d")}, edges: [][2]string{{"src", "d"}}})
	h.tune = func(o *runner.Options) { o.MaxWait = time.Nanosecond }
	tr := h.dry(t, context.Background(), id, dryMsg(), enrich.Seed{})
	if tr.QueuedMS != nil || tr.Outcome != records.OutcomeEnded {
		t.Fatalf("trace = %+v", tr)
	}
}

func blockFirst(h *harness) (entered, release chan struct{}, deadlines chan time.Time) {
	entered, release, deadlines = make(chan struct{}), make(chan struct{}), make(chan time.Time, 4)
	var once sync.Once
	inner := h.invoke
	h.invoke = func(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
		first := false
		once.Do(func() { first = true })
		if first {
			close(entered)
			<-release
		} else if d, ok := ctx.Deadline(); ok {
			deadlines <- d
		}
		return inner(ctx, req)
	}
	return entered, release, deadlines
}

func TestTaskTimeoutStartsAtSlot(t *testing.T) {
	h := newHarness(t)
	recordFlow(h, t, "a")
	entered, release, deadlines := blockFirst(h)
	h.tune = func(o *runner.Options) { o.Slots, o.SlotWait, o.TaskTimeout = 1, time.Hour, time.Minute }
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.stage(t, "t2", nodes.MessageFacts{}, 0)
	r := h.runner()
	first := make(chan struct{})
	go func() { h.handle(t, r, "t1"); close(first) }()
	<-entered
	second := make(chan struct{})
	go func() { h.handle(t, r, "t2"); close(second) }()
	released := time.Now()
	close(release)
	<-first
	<-second
	d := <-deadlines
	if d.Before(released.Add(time.Minute)) {
		t.Fatalf("deadline %v is before release %v + task timeout", d, released)
	}
}

func TestSlotWaitExpires(t *testing.T) {
	h := newHarness(t)
	id := recordFlow(h, t, "a")
	entered, release, _ := blockFirst(h)
	h.tune = func(o *runner.Options) { o.Slots, o.SlotWait = 1, time.Millisecond }
	h.stage(t, "t1", nodes.MessageFacts{}, 0)
	h.stage(t, "t2", nodes.MessageFacts{}, 0)
	r := h.runner()
	first := make(chan struct{})
	go func() { h.handle(t, r, "t1"); close(first) }()
	<-entered
	h.handle(t, r, "t2")
	h.recs.mu.Lock()
	logs := append([]records.Trace(nil), h.recs.logs...)
	h.recs.mu.Unlock()
	if len(logs) != 1 || logs[0].TaskID != "t2" || logs[0].BlueprintID != id || logs[0].Outcome != records.OutcomeExpired || logs[0].KeptFor != records.KeptForExpired {
		t.Fatalf("logs %+v", logs)
	}
	if h.mr.Exists(kv.TaskKey("t2")) {
		t.Fatal("staging of the expired task not deleted")
	}
	close(release)
	<-first
	if len(h.recs.traces) != 1 || h.recs.traces[0].TaskID != "t1" {
		t.Fatalf("traces %+v", h.recs.traces)
	}
}

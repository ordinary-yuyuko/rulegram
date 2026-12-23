package queue

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

func newRedis(t *testing.T) *redis.Client {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func serve(t *testing.T, rdb *redis.Client, concurrency int, handlers map[string]Handler) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	srv := NewServer(rdb, Options{Concurrency: concurrency, TaskTimeout: time.Second})
	go func() { done <- srv.Serve(ctx, handlers) }()
	var stopped bool
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(stop)
	return stop
}

func eventTask(id string, groupID int64) Task {
	b, _ := json.Marshal(EventPayload{TaskID: id, GroupID: groupID, Trigger: "auto", BotID: 7, Epoch: 1})
	return Task{ID: id, Type: TaskTypeEvent, Payload: b}
}

func deleteTask(groupID int64, msgID int, delay time.Duration) Task {
	b, _ := json.Marshal(DeletePayload{GroupID: groupID, BotID: 7, Epoch: 1, MessageID: msgID, Action: "delete_sent_message"})
	return Task{ID: DeleteTaskID(groupID, 7, msgID), Type: TaskTypeDelete, Payload: b, Delay: delay}
}

func TestAsynqEnqueueAndServe(t *testing.T) {
	rdb := newRedis(t)
	ctx := context.Background()
	q := NewClient(rdb, time.Minute, 0)
	want := eventTask("t1", 42)
	if err := q.Enqueue(ctx, want); err != nil {
		t.Fatal(err)
	}

	raw, err := rdb.HGet(ctx, "asynq:{default}:t:t1", "msg").Result()
	if err != nil {
		t.Fatal(err)
	}
	if raw == "" {
		t.Fatal("empty task message")
	}

	got := make(chan Task, 1)
	stop := serve(t, rdb, 1, map[string]Handler{TaskTypeEvent: func(_ context.Context, t Task) { got <- t }})

	select {
	case tk := <-got:
		var p EventPayload
		if err := json.Unmarshal(tk.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if tk.ID != "t1" || tk.Type != TaskTypeEvent || p != (EventPayload{TaskID: "t1", GroupID: 42, Trigger: "auto", BotID: 7, Epoch: 1}) {
			t.Fatalf("got %+v %+v", tk, p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("task not processed")
	}
	stop()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("connection closed after shutdown: %v", err)
	}
}

func TestDelayedDeleteSurvivesRestart(t *testing.T) {
	rdb := newRedis(t)
	ctx := context.Background()
	first := make(chan Task, 1)
	stop := serve(t, rdb, 1, map[string]Handler{TaskTypeDelete: func(_ context.Context, t Task) { first <- t }})
	if err := NewClient(rdb, time.Minute, 0).Enqueue(ctx, deleteTask(1, 9, time.Second)); err != nil {
		t.Fatal(err)
	}
	stop()
	if _, err := rdb.HGet(ctx, "asynq:{delete}:t:del-1-7-9", "msg").Result(); err != nil {
		t.Fatalf("delete task not in delete queue: %v", err)
	}

	got := make(chan Task, 1)
	serve(t, rdb, 1, map[string]Handler{TaskTypeDelete: func(_ context.Context, t Task) { got <- t }})
	select {
	case tk := <-got:
		var p DeletePayload
		if err := json.Unmarshal(tk.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if tk.ID != "del-1-7-9" || p.GroupID != 1 || p.MessageID != 9 || p.BotID != 7 || p.Epoch != 1 {
			t.Fatalf("got %+v %+v", tk, p)
		}
	case <-first:
		t.Fatal("processed by the stopped server")
	case <-time.After(10 * time.Second):
		t.Fatal("delayed task not processed after restart")
	}
}

func TestEnqueueSameIDOnce(t *testing.T) {
	rdb := newRedis(t)
	ctx := context.Background()
	q := NewClient(rdb, time.Minute, 0)
	for i := 0; i < 2; i++ {
		if err := q.Enqueue(ctx, deleteTask(1, 5, 0)); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}
	info, err := asynq.NewInspectorFromRedisClient(rdb).GetQueueInfo(QueueDelete)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size != 1 {
		t.Fatalf("delete queue size = %d, want 1", info.Size)
	}
}

func TestDefaultNotBehindDeletes(t *testing.T) {
	rdb := newRedis(t)
	ctx := context.Background()
	q := NewClient(rdb, time.Minute, 0)
	for i := 0; i < 100; i++ {
		if err := q.Enqueue(ctx, deleteTask(1, i, 0)); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.Enqueue(ctx, eventTask("ev", 1)); err != nil {
		t.Fatal(err)
	}
	var deleted atomic.Int32
	seen := make(chan int32, 1)
	serve(t, rdb, 1, map[string]Handler{
		TaskTypeDelete: func(context.Context, Task) { deleted.Add(1) },
		TaskTypeEvent:  func(context.Context, Task) { seen <- deleted.Load() },
	})
	select {
	case n := <-seen:
		if n >= 100 {
			t.Fatalf("event task waited for all %d delete tasks", n)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("event task not processed")
	}
}

func TestPayloadFields(t *testing.T) {
	b, err := json.Marshal(EventPayload{TaskID: "x", GroupID: 1, Trigger: "auto", BotID: 7, Epoch: 2})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 5 {
		t.Fatalf("payload has %d fields: %s", len(m), b)
	}
	for _, k := range []string{"task_id", "group_id", "trigger", "bot_id", "epoch"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing %s", k)
		}
	}

	b, err = json.Marshal(DeletePayload{GroupID: 1, BotID: 7, Epoch: 2, MessageID: 3, Action: "delete_sent_message"})
	if err != nil {
		t.Fatal(err)
	}
	m = nil
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["bot_id"] != float64(7) || m["epoch"] != float64(2) {
		t.Fatalf("delete payload %s", b)
	}
}

func TestOldPayloadsDecodeWithoutBot(t *testing.T) {
	var e EventPayload
	if err := json.Unmarshal([]byte(`{"task_id":"x","group_id":1,"trigger":"auto"}`), &e); err != nil || e.BotID != 0 || e.Epoch != 0 || e.TaskID != "x" {
		t.Fatalf("event %+v %v", e, err)
	}
	var d DeletePayload
	if err := json.Unmarshal([]byte(`{"group_id":1,"message_id":9,"action":"delete_sent_message"}`), &d); err != nil || d.BotID != 0 || d.MessageID != 9 {
		t.Fatalf("delete %+v %v", d, err)
	}
	if got := DeleteTaskID(5, 7001, 42); got != "del-5-7001-42" {
		t.Fatalf("DeleteTaskID = %q", got)
	}
}

func TestAsynqTimeouts(t *testing.T) {
	rdb := newRedis(t)
	ctx := context.Background()
	q := NewClient(rdb, 2*time.Minute, 30*time.Second)
	if err := q.Enqueue(ctx, eventTask("e1", 1)); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, deleteTask(1, 9, time.Second)); err != nil {
		t.Fatal(err)
	}
	in := asynq.NewInspectorFromRedisClient(rdb)
	ev, err := in.GetTaskInfo(QueueDefault, "e1")
	if err != nil {
		t.Fatal(err)
	}
	if ev.Timeout != 150*time.Second {
		t.Fatalf("event timeout %v", ev.Timeout)
	}
	del, err := in.GetTaskInfo(QueueDelete, DeleteTaskID(1, 7, 9))
	if err != nil {
		t.Fatal(err)
	}
	if del.Timeout != deleteTimeout {
		t.Fatalf("delete timeout %v", del.Timeout)
	}
	if got := (Options{TaskTimeout: 2 * time.Minute, SlotWait: 30 * time.Second}).ShutdownTimeout(); got != 160*time.Second {
		t.Fatalf("shutdown timeout %v", got)
	}
}

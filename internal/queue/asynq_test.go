package queue

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestMemoryRunsHandler(t *testing.T) {
	got := make(chan Task, 1)
	m := NewMemory(func(_ context.Context, t Task) { got <- t })
	if err := m.Enqueue(context.Background(), Task{ID: "a", Payload: EventPayload{TaskID: "a", GroupID: 1, Trigger: "auto"}}); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if (<-got).ID != "a" {
		t.Fatal("wrong task")
	}
}

func TestAsynqEnqueueAndServe(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	q := NewClient(rdb, time.Minute)
	want := Task{ID: "t1", Payload: EventPayload{TaskID: "t1", GroupID: 42, Trigger: "auto"}}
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
	srvCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	srv := NewServer(rdb, Options{Concurrency: 1, TaskTimeout: time.Second})
	go func() { done <- srv.Serve(srvCtx, func(_ context.Context, t Task) { got <- t }) }()

	select {
	case tk := <-got:
		if tk != want {
			t.Fatalf("got %+v, want %+v", tk, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("task not processed")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("connection closed after shutdown: %v", err)
	}
}

func TestPayloadFields(t *testing.T) {
	b, err := json.Marshal(EventPayload{TaskID: "x", GroupID: 1, Trigger: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 3 {
		t.Fatalf("payload has %d fields: %s", len(m), b)
	}
	for _, k := range []string{"task_id", "group_id", "trigger"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing %s", k)
		}
	}
}

//go:build integration

package runner

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	ikv "github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/queue"
)

func slotsValkey(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("RULEGRAM_TEST_VALKEY_URL")
	if url == "miniredis" {
		url = "redis://" + miniredis.RunT(t).Addr()
	} else if url == "" {
		// Not 15: go test runs packages in parallel and internal/app flushes 15 for every test.
		url = "redis://127.0.0.1:6379/14"
	}
	rdb, err := ikv.New(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	if err := rdb.FlushDB(context.Background()).Err(); err != nil {
		t.Fatalf("flush valkey at %s: %v", url, err)
	}
	return rdb
}

type slotsWorld struct {
	rdb   *redis.Client
	store *ikv.Store
	r     *Runner
	q     queue.Queue
	mu    sync.Mutex
	runs  map[string]int
}

func newSlotsWorld(t *testing.T, n int) *slotsWorld {
	rdb := slotsValkey(t)
	r, _ := slotRunner(n, func(o *Options) { o.KV = ikv.NewStore(rdb) })
	return &slotsWorld{rdb: rdb, store: ikv.NewStore(rdb), r: r, q: queue.NewClient(rdb, time.Minute, time.Second), runs: map[string]int{}}
}

func (w *slotsWorld) serve(t *testing.T, n int, body func(ctx context.Context, x *execution, id string)) (stop func()) {
	t.Helper()
	srv := queue.NewServer(w.rdb, queue.Options{Concurrency: n, TaskTimeout: time.Minute, SlotWait: time.Second, TaskCheckInterval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx, map[string]queue.Handler{queue.TaskTypeEvent: func(ctx context.Context, tk queue.Task) {
			w.mu.Lock()
			w.runs[tk.ID]++
			w.mu.Unlock()
			w.r.start(ctx, func(ctx context.Context, x *execution) {
				defer w.r.cleanup(tk.ID, w.r.o.Log)
				body(ctx, x, tk.ID)
			})
		}})
	}()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func (w *slotsWorld) enqueue(t *testing.T, id string) {
	t.Helper()
	if err := w.store.SetJSON(context.Background(), ikv.TaskKey(id), json.RawMessage(`{}`), time.Hour); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(queue.EventPayload{TaskID: id, GroupID: 1, Trigger: "auto"})
	if err := w.q.Enqueue(context.Background(), queue.Task{ID: id, Type: queue.TaskTypeEvent, Payload: b}); err != nil {
		t.Fatal(err)
	}
}

func (w *slotsWorld) queued(t *testing.T) int64 {
	t.Helper()
	var n int64
	for _, k := range []string{"pending", "active"} {
		c, err := w.rdb.LLen(context.Background(), "asynq:{default}:"+k).Result()
		if err != nil {
			t.Fatal(err)
		}
		n += c
	}
	return n
}

func (w *slotsWorld) staged(t *testing.T, id string) bool {
	t.Helper()
	_, found, err := w.store.GetBytes(context.Background(), ikv.TaskKey(id))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (w *slotsWorld) ran(id string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.runs[id]
}

func TestSlotsParkedLeavesAsynq(t *testing.T) {
	w := newSlotsWorld(t, 1)
	parked, release := make(chan struct{}), make(chan struct{})
	w.serve(t, 1, func(ctx context.Context, x *execution, id string) {
		_ = w.r.park(ctx, x, func(context.Context) error { close(parked); <-release; return nil })
	})
	w.enqueue(t, "a")
	<-parked
	eventually(t, "asynq done with a", func() bool { return w.queued(t) == 0 })
	if !w.staged(t, "a") {
		t.Fatal("staging deleted while a is parked")
	}
	if w.r.Active() != 1 {
		t.Fatalf("active %d", w.r.Active())
	}
	close(release)
	eventually(t, "a done", func() bool { return w.r.Active() == 0 })
	if w.staged(t, "a") {
		t.Fatal("staging kept after a ended")
	}
}

func TestSlotsShutdownFinishesParked(t *testing.T) {
	w := newSlotsWorld(t, 3)
	release := make(chan struct{})
	var parked, finished atomic.Int32
	body := func(ctx context.Context, x *execution, id string) {
		if id == "z" {
			return
		}
		err := w.r.park(ctx, x, func(context.Context) error { parked.Add(1); <-release; return nil })
		if err == nil {
			finished.Add(1)
		}
	}
	stop := w.serve(t, 3, body)
	for _, id := range []string{"a", "b", "c"} {
		w.enqueue(t, id)
	}
	eventually(t, "three parked", func() bool { return parked.Load() == 3 })
	stop()
	close(release)
	if !w.r.Drain(time.Now().Add(time.Minute)) {
		t.Fatal("Drain gave up")
	}
	if finished.Load() != 3 || w.r.Active() != 0 {
		t.Fatalf("finished %d active %d", finished.Load(), w.r.Active())
	}
	if n := w.queued(t); n != 0 {
		t.Fatalf("asynq has %d tasks", n)
	}

	w.r, _ = slotRunner(3, func(o *Options) { o.KV = w.store })
	w.serve(t, 3, body)
	w.enqueue(t, "z")
	eventually(t, "z handled", func() bool { return w.ran("z") == 1 && w.queued(t) == 0 && w.r.Active() == 0 })
	for _, id := range []string{"a", "b", "c"} {
		if n := w.ran(id); n != 1 {
			t.Fatalf("%s ran %d times", id, n)
		}
	}
}

func TestSlotsShutdownDropsLate(t *testing.T) {
	w := newSlotsWorld(t, 2)
	var parked atomic.Int32
	var drained atomic.Bool
	var after atomic.Int32
	stop := w.serve(t, 2, func(ctx context.Context, x *execution, id string) {
		err := w.r.park(ctx, x, func(ctx context.Context) error { parked.Add(1); <-ctx.Done(); return ctx.Err() })
		if err == nil {
			t.Errorf("%s: park returned nil after cancel", id)
		}
		if drained.Load() {
			after.Add(1)
		}
	})
	w.enqueue(t, "a")
	w.enqueue(t, "b")
	eventually(t, "two parked", func() bool { return parked.Load() == 2 })
	stop()
	if w.r.Drain(time.Now()) {
		t.Fatal("Drain reported everything finished in time")
	}
	drained.Store(true)
	if w.r.Active() != 0 || after.Load() != 0 {
		t.Fatalf("active %d touched after Drain %d", w.r.Active(), after.Load())
	}
	if n := w.queued(t); n != 0 {
		t.Fatalf("asynq has %d tasks", n)
	}
	if w.ran("a") != 1 || w.ran("b") != 1 {
		t.Fatal("re-run")
	}
}

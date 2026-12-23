package bot

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDispatchOrderPerKey(t *testing.T) {
	d := newDispatcher()
	ctx := context.Background()
	var mu sync.Mutex
	var got []int
	for i := 0; i < 200; i++ {
		d.Submit(ctx, -1, func(context.Context) {
			mu.Lock()
			got = append(got, i)
			mu.Unlock()
		})
	}
	d.Wait()
	for i, v := range got {
		if v != i {
			t.Fatalf("out of order at %d: %v", i, got[:i+1])
		}
	}
	if len(got) != 200 {
		t.Fatalf("ran %d jobs", len(got))
	}
}

func TestDispatchKeysIndependent(t *testing.T) {
	d := newDispatcher()
	ctx := context.Background()
	release := make(chan struct{})
	d.Submit(ctx, -1, func(context.Context) { <-release })
	done := make(chan struct{})
	d.Submit(ctx, 42, func(context.Context) { close(done) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("key 42 blocked behind key -1")
	}
	close(release)
	d.Wait()
}

func TestDispatchFullQueueBlocks(t *testing.T) {
	d := newDispatcher()
	ctx := context.Background()
	release := make(chan struct{})
	started := make(chan struct{})
	d.Submit(ctx, -1, func(context.Context) { close(started); <-release })
	<-started
	for i := 0; i < queueSize; i++ {
		d.Submit(ctx, -1, func(context.Context) {})
	}
	var submitted atomic.Bool
	go func() {
		d.Submit(ctx, -1, func(context.Context) {})
		submitted.Store(true)
	}()
	time.Sleep(50 * time.Millisecond)
	if submitted.Load() {
		t.Fatal("Submit did not block on a full queue")
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for !submitted.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !submitted.Load() {
		t.Fatal("blocked Submit never returned")
	}
	d.Wait()
}

func TestDispatchCancelled(t *testing.T) {
	d := newDispatcher()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ran := false
	d.Submit(ctx, 1, func(context.Context) { ran = true })
	d.Wait()
	if ran {
		t.Fatal("job ran after cancellation")
	}
}

func TestDispatchersPerBotIndependent(t *testing.T) {
	a, b := newDispatcher(), newDispatcher()
	ctx := context.Background()
	release := make(chan struct{})
	a.Submit(ctx, -1, func(context.Context) { <-release })
	ran := false
	b.Submit(ctx, -1, func(context.Context) { ran = true })
	done := make(chan struct{})
	go func() { b.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stopping one dispatcher waited for another")
	}
	if !ran {
		t.Fatal("job did not run")
	}
	close(release)
	a.Wait()
}

package bot

import (
	"context"
	"sync"
)

const queueSize = 64

type queue struct {
	ch      chan func()
	pending int
}

// dispatcher keeps updates for the same key (a group or a private chat) in arrival order while
// letting different keys run concurrently, so a slow group never holds up someone's login.
type dispatcher struct {
	mu     sync.Mutex
	queues map[int64]*queue
	wg     sync.WaitGroup
}

func newDispatcher() *dispatcher {
	return &dispatcher{queues: map[int64]*queue{}}
}

// Submit blocks while the key's queue is full; that back-pressure reaches the polling loop on purpose.
// ctx is the poller's work context, which outlives the polling one, so a stopped poll still finishes
// what it queued; jobs see it cancelled only when the drain wait runs out.
func (d *dispatcher) Submit(ctx context.Context, key int64, fn func(context.Context)) {
	if ctx.Err() != nil {
		return
	}
	d.mu.Lock()
	q, ok := d.queues[key]
	if !ok {
		q = &queue{ch: make(chan func(), queueSize)}
		d.queues[key] = q
		d.wg.Add(1)
		go d.run(key, q)
	}
	// Counted before the send so run cannot retire the queue while this job is still on its way.
	q.pending++
	d.mu.Unlock()
	q.ch <- func() { fn(ctx) }
}

func (d *dispatcher) run(key int64, q *queue) {
	defer d.wg.Done()
	for job := range q.ch {
		job()
		d.mu.Lock()
		q.pending--
		if q.pending == 0 {
			delete(d.queues, key)
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
	}
}

func (d *dispatcher) Wait() { d.wg.Wait() }

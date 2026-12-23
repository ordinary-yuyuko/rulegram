package runner

import (
	"context"
	"sync"
)

type slots struct {
	mu      sync.Mutex
	free    int
	woken   int
	normal  int
	changed chan struct{}
}

func newSlots(n int) *slots {
	return &slots{free: n, changed: make(chan struct{})}
}

func (s *slots) broadcastLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Woken executions must win over new tasks: asynq keeps handing in new tasks, and without this they would take every slot that frees up
// while a parked execution (already at the front of its group's queue) waits until it times out.
func (s *slots) acquire(ctx context.Context, woken bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wait(woken, 1)
	defer s.wait(woken, -1)
	for s.free == 0 || (!woken && s.woken > 0) {
		ch := s.changed
		s.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			s.mu.Lock()
			return ctx.Err()
		}
		s.mu.Lock()
	}
	s.free--
	return nil
}

func (s *slots) wait(woken bool, d int) {
	if !woken {
		s.normal += d
		return
	}
	s.woken += d
	if s.woken == 0 {
		s.broadcastLocked()
	}
}

func (s *slots) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.free++
	s.broadcastLocked()
}

type execution struct {
	held   bool
	once   sync.Once
	parked chan struct{}
	done   chan struct{}
}

func (r *Runner) admit(groupID int64) (leave func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waitGroups[groupID] >= r.o.KVWaitPerGroup || r.waitTotal >= r.o.KVWaitTotal {
		return nil, false
	}
	r.waitGroups[groupID]++
	r.waitTotal++
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.waitTotal--
			if r.waitGroups[groupID]--; r.waitGroups[groupID] == 0 {
				delete(r.waitGroups, groupID)
			}
		})
	}, true
}

func (r *Runner) park(ctx context.Context, x *execution, wait func(context.Context) error) error {
	r.slots.release()
	x.held = false
	x.once.Do(func() { close(x.parked) })
	werr := wait(ctx)
	if err := r.slots.acquire(ctx, true); err != nil {
		if werr != nil {
			return werr
		}
		return err
	}
	x.held = true
	return werr
}

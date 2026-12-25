package bot

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

const (
	acquireRetry   = 5 * time.Second
	reconcileEvery = 5 * time.Second
	extendEvery    = 15 * time.Second
	selfStop       = 35 * time.Second
	occupiedRetry  = 5 * time.Minute
	manualRetry    = time.Minute
)

type PollSpec struct {
	BotID         int64
	Rev           int64
	Main          bool
	Token         string
	OccupiedSince *time.Time
	RetryNow      bool
}

type stopper interface{ Stop() }

type finisher interface{ Done() <-chan struct{} }

type managerOptions struct {
	Lease         Lease
	Wanted        func(ctx context.Context) ([]PollSpec, error)
	Start         func(ctx context.Context, spec PollSpec) (stopper, error)
	Now           func() time.Time
	After         func(time.Duration) <-chan time.Time
	Log           *slog.Logger
	Changed       <-chan struct{}
	OccupiedRetry time.Duration
}

type running struct {
	spec PollSpec
	p    stopper
}

type manager struct {
	o       managerOptions
	running map[int64]running
	lastTry map[int64]time.Time
	holding atomic.Bool
}

func newManager(o managerOptions) *manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.After == nil {
		o.After = time.After
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.OccupiedRetry == 0 {
		o.OccupiedRetry = occupiedRetry
	}
	return &manager{o: o, running: map[int64]running{}, lastTry: map[int64]time.Time{}}
}

func (m *manager) Holding() bool { return m.holding.Load() }

func mainOnly(botID int64) func(context.Context) ([]PollSpec, error) {
	return func(context.Context) ([]PollSpec, error) {
		return []PollSpec{{BotID: botID, Main: true}}, nil
	}
}

func (m *manager) Run(ctx context.Context) error {
	holding := false
	var lastOK, lastExtend time.Time
	defer func() {
		m.holding.Store(false)
		m.stopAll()
		if holding {
			if err := m.o.Lease.Release(context.WithoutCancel(ctx)); err != nil {
				m.o.Log.WarnContext(ctx, "release bot lease failed", "err", err)
			}
		}
	}()
	for {
		now := m.o.Now()
		wait := acquireRetry
		if !holding {
			ok, err := m.o.Lease.Acquire(ctx)
			if err != nil && ctx.Err() == nil {
				m.o.Log.WarnContext(ctx, "acquire bot lease failed", "err", err)
			}
			if ok {
				holding, lastOK, lastExtend = true, now, now
				m.o.Log.InfoContext(ctx, "bot lease acquired")
			}
		} else if now.Sub(lastExtend) >= extendEvery {
			lastExtend = now
			ok, err := m.o.Lease.Extend(ctx)
			switch {
			case err != nil:
				if ctx.Err() == nil {
					m.o.Log.WarnContext(ctx, "extend bot lease failed", "err", err)
				}
			case !ok:
				m.o.Log.WarnContext(ctx, "bot lease taken over")
				holding = false
				m.stopAll()
			default:
				lastOK = now
			}
		}
		if holding && now.Sub(lastOK) >= selfStop {
			m.o.Log.WarnContext(ctx, "bot lease not extended in time, stopping polls")
			holding = false
			m.stopAll()
		}
		m.holding.Store(holding)
		if holding {
			wait = reconcileEvery
			if err := m.reconcile(ctx); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-m.o.After(wait):
		case <-m.o.Changed:
		}
	}
}

func (m *manager) reconcile(ctx context.Context) error {
	specs, err := m.o.Wanted(ctx)
	if err != nil {
		m.o.Log.WarnContext(ctx, "read wanted bots failed", "err", err)
		return nil
	}
	want := map[int64]PollSpec{}
	for _, s := range specs {
		want[s.BotID] = s
	}
	now := m.o.Now()
	for id, r := range m.running {
		finished := false
		if f, ok := r.p.(finisher); ok {
			select {
			case <-f.Done():
				finished = true
			default:
			}
		}
		if s, ok := want[id]; finished || !ok || s.Rev != r.spec.Rev {
			r.p.Stop()
			delete(m.running, id)
		}
	}
	for id := range m.lastTry {
		if s, ok := want[id]; !ok || s.OccupiedSince == nil {
			delete(m.lastTry, id)
		}
	}
	for id, s := range want {
		if _, ok := m.running[id]; ok || ctx.Err() != nil {
			continue
		}
		if s.OccupiedSince != nil && !m.retryDue(id, s, now) {
			continue
		}
		p, err := m.o.Start(ctx, s)
		if err != nil {
			if s.Main {
				return err
			}
			m.o.Log.WarnContext(ctx, "start bot polling failed", "bot_id", id, "err", err)
			continue
		}
		if s.OccupiedSince != nil {
			m.lastTry[id] = now
		}
		m.running[id] = running{spec: s, p: p}
	}
	return nil
}

func (m *manager) retryDue(id int64, s PollSpec, now time.Time) bool {
	last, tried := m.lastTry[id]
	if s.RetryNow && (!tried || now.Sub(last) >= manualRetry) {
		return true
	}
	since := *s.OccupiedSince
	if tried && last.After(since) {
		since = last
	}
	return now.Sub(since) >= m.o.OccupiedRetry
}

func (m *manager) stopAll() {
	for id, r := range m.running {
		r.p.Stop()
		delete(m.running, id)
	}
}

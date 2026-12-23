package bot

import (
	"context"
	"log/slog"
	"time"
)

const (
	acquireRetry   = 5 * time.Second
	reconcileEvery = 5 * time.Second
	extendEvery    = 15 * time.Second
	selfStop       = 35 * time.Second
)

type PollSpec struct {
	BotID int64
	Rev   int64
	Main  bool
}

type stopper interface{ Stop() }

type managerOptions struct {
	Lease  Lease
	Wanted func(ctx context.Context) ([]PollSpec, error)
	Start  func(ctx context.Context, spec PollSpec) (stopper, error)
	Now    func() time.Time
	After  func(time.Duration) <-chan time.Time
	Log    *slog.Logger
}

type running struct {
	spec PollSpec
	p    stopper
}

type manager struct {
	o       managerOptions
	running map[int64]running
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
	return &manager{o: o, running: map[int64]running{}}
}

func mainOnly(botID int64) func(context.Context) ([]PollSpec, error) {
	return func(context.Context) ([]PollSpec, error) {
		return []PollSpec{{BotID: botID, Main: true}}, nil
	}
}

func (m *manager) Run(ctx context.Context) error {
	holding := false
	var lastOK, lastExtend time.Time
	defer func() {
		m.stopAll()
		if holding {
			if err := m.o.Lease.Release(context.WithoutCancel(ctx)); err != nil {
				m.o.Log.Warn("release bot lease failed", "err", err)
			}
		}
	}()
	for {
		now := m.o.Now()
		wait := acquireRetry
		if !holding {
			ok, err := m.o.Lease.Acquire(ctx)
			if err != nil && ctx.Err() == nil {
				m.o.Log.Warn("acquire bot lease failed", "err", err)
			}
			if ok {
				holding, lastOK, lastExtend = true, now, now
				m.o.Log.Info("bot lease acquired")
			}
		} else if now.Sub(lastExtend) >= extendEvery {
			lastExtend = now
			ok, err := m.o.Lease.Extend(ctx)
			switch {
			case err != nil:
				if ctx.Err() == nil {
					m.o.Log.Warn("extend bot lease failed", "err", err)
				}
			case !ok:
				m.o.Log.Warn("bot lease taken over")
				holding = false
				m.stopAll()
			default:
				lastOK = now
			}
		}
		if holding && now.Sub(lastOK) >= selfStop {
			m.o.Log.Warn("bot lease not extended in time, stopping polls")
			holding = false
			m.stopAll()
		}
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
		}
	}
}

func (m *manager) reconcile(ctx context.Context) error {
	specs, err := m.o.Wanted(ctx)
	if err != nil {
		m.o.Log.Warn("read wanted bots failed", "err", err)
		return nil
	}
	want := map[int64]PollSpec{}
	for _, s := range specs {
		want[s.BotID] = s
	}
	for id, r := range m.running {
		if s, ok := want[id]; !ok || s.Rev != r.spec.Rev {
			r.p.Stop()
			delete(m.running, id)
		}
	}
	for id, s := range want {
		if _, ok := m.running[id]; ok || ctx.Err() != nil {
			continue
		}
		p, err := m.o.Start(ctx, s)
		if err != nil {
			if s.Main {
				return err
			}
			m.o.Log.Warn("start bot polling failed", "bot_id", id, "err", err)
			continue
		}
		m.running[id] = running{spec: s, p: p}
	}
	return nil
}

func (m *manager) stopAll() {
	for id, r := range m.running {
		r.p.Stop()
		delete(m.running, id)
	}
}

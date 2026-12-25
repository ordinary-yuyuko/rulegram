package bot

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

const testWait = 5 * time.Second

type fakeLease struct {
	mu        sync.Mutex
	acquire   bool
	extendOK  bool
	extendErr error
	events    []string
	onRelease func()
}

func (l *fakeLease) Acquire(context.Context) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, "acquire")
	return l.acquire, nil
}

func (l *fakeLease) Extend(context.Context) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, "extend")
	return l.extendOK, l.extendErr
}

func (l *fakeLease) Release(context.Context) error {
	l.mu.Lock()
	f := l.onRelease
	l.events = append(l.events, "release")
	l.mu.Unlock()
	if f != nil {
		f()
	}
	return nil
}

func (l *fakeLease) set(fn func(l *fakeLease)) {
	l.mu.Lock()
	fn(l)
	l.mu.Unlock()
}

type fakeWait struct {
	d  time.Duration
	ch chan time.Time
}

type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	waits chan fakeWait
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), waits: make(chan fakeWait, 100)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.waits <- fakeWait{d: d, ch: ch}
	return ch
}

func (c *fakeClock) step(t *testing.T) time.Duration {
	t.Helper()
	select {
	case w := <-c.waits:
		c.mu.Lock()
		c.now = c.now.Add(w.d)
		now := c.now
		c.mu.Unlock()
		w.ch <- now
		return w.d
	case <-time.After(testWait):
		t.Fatal("manager never waited")
		return 0
	}
}

func (c *fakeClock) settle(t *testing.T) {
	t.Helper()
	select {
	case w := <-c.waits:
		c.waits <- w
	case <-time.After(testWait):
		t.Fatal("manager never waited")
	}
}

type pollCounter struct {
	mu       sync.Mutex
	inflight int
}

func (c *pollCounter) RoundTrip(req *http.Request) (*http.Response, error) {
	poll := strings.HasSuffix(req.URL.Path, "/getUpdates")
	if poll {
		c.mu.Lock()
		c.inflight++
		c.mu.Unlock()
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if !poll {
		return res, err
	}
	if err != nil {
		c.done()
		return nil, err
	}
	res.Body = &countedBody{ReadCloser: res.Body, c: c}
	return res, nil
}

func (c *pollCounter) done() {
	c.mu.Lock()
	c.inflight--
	c.mu.Unlock()
}

func (c *pollCounter) n() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inflight
}

type countedBody struct {
	io.ReadCloser
	c    *pollCounter
	once sync.Once
}

func (b *countedBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.c.done)
	return err
}

type mgrEnv struct {
	polls *pollCounter
	tg    *faketg.Server
	lease *fakeLease
	clk   *fakeClock
	done  chan error
	stop  context.CancelFunc
}

func startManager(t *testing.T, lease *fakeLease, tune ...func(*faketg.Server)) *mgrEnv {
	t.Helper()
	e := &mgrEnv{polls: &pollCounter{}, tg: faketg.New(t), lease: lease, clk: newFakeClock(), done: make(chan error, 1)}
	for _, f := range tune {
		f(e.tg)
	}
	h := &handler{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cfg := Config{Token: faketg.Token, BotID: faketg.BotID, Endpoint: e.tg.URL(), HTTPClient: &http.Client{Transport: e.polls}}
	m := newManager(managerOptions{
		Lease:  lease,
		Wanted: mainOnly(faketg.BotID),
		Start:  h.mainStarter(cfg, realWait),
		Now:    e.clk.Now,
		After:  e.clk.After,
		Log:    h.log,
	})
	ctx, cancel := context.WithCancel(context.Background())
	e.stop = cancel
	go func() { e.done <- m.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-e.done:
		case <-time.After(testWait):
			t.Error("manager did not stop")
		}
	})
	return e
}

func (e *mgrEnv) waitPolls(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for e.tg.ActivePolls(faketg.Token) != n {
		if time.Now().After(deadline) {
			t.Fatalf("active polls = %d, want %d", e.tg.ActivePolls(faketg.Token), n)
		}
		e.tg.WaitFor("getUpdates", 1<<30, 50*time.Millisecond)
	}
}

func TestManagerNoLeaseNoPolling(t *testing.T) {
	e := startManager(t, &fakeLease{})
	for range 4 {
		if d := e.clk.step(t); d != acquireRetry {
			t.Fatalf("retry wait = %v", d)
		}
	}
	e.clk.settle(t)
	for _, m := range []string{"getUpdates", "deleteWebhook", "setMyCommands"} {
		if n := len(e.tg.Calls(m)); n != 0 {
			t.Fatalf("%s called %d times without the lease", m, n)
		}
	}
}

func TestManagerStartsOnAcquire(t *testing.T) {
	e := startManager(t, &fakeLease{acquire: true, extendOK: true})
	e.waitPolls(t, 1)
	if n := len(e.tg.Calls("deleteWebhook")); n != 1 {
		t.Fatalf("deleteWebhook = %d", n)
	}
	if n := len(e.tg.Calls("setMyCommands")); n != 2 {
		t.Fatalf("setMyCommands = %d", n)
	}
	for range 6 {
		e.clk.step(t)
	}
	e.clk.settle(t)
	if n := len(e.tg.Calls("deleteWebhook")); n != 1 {
		t.Fatalf("deleteWebhook repeated while holding: %d", n)
	}
	if e.tg.MaxActivePolls(faketg.Token) != 1 {
		t.Fatalf("max polls = %d", e.tg.MaxActivePolls(faketg.Token))
	}
}

func TestManagerStopsAfterThirtyFiveSecondsWithoutExtend(t *testing.T) {
	lease := &fakeLease{acquire: true, extendErr: errors.New("valkey down")}
	e := startManager(t, lease)
	e.waitPolls(t, 1)
	lease.set(func(l *fakeLease) { l.acquire = false })
	var elapsed time.Duration
	for elapsed < selfStop-reconcileEvery {
		elapsed += e.clk.step(t)
	}
	e.clk.settle(t)
	if n := e.tg.ActivePolls(faketg.Token); n != 1 {
		t.Fatalf("stopped early at %v: polls = %d", elapsed, n)
	}
	elapsed += e.clk.step(t)
	e.clk.settle(t)
	if elapsed != selfStop {
		t.Fatalf("elapsed %v", elapsed)
	}
	e.waitPolls(t, 0)

	lease.set(func(l *fakeLease) { l.acquire, l.extendErr, l.extendOK = true, nil, true })
	e.clk.step(t)
	e.waitPolls(t, 1)
	if n := len(e.tg.Calls("deleteWebhook")); n != 2 {
		t.Fatalf("deleteWebhook after reacquire = %d", n)
	}
}

func TestManagerStopsWhenExtendRefused(t *testing.T) {
	lease := &fakeLease{acquire: true, extendOK: true}
	e := startManager(t, lease)
	e.waitPolls(t, 1)
	lease.set(func(l *fakeLease) { l.extendOK, l.acquire = false, false })
	var elapsed time.Duration
	for elapsed < extendEvery {
		elapsed += e.clk.step(t)
	}
	e.clk.settle(t)
	e.waitPolls(t, 0)
}

func TestManagerExitStopsPollsBeforeRelease(t *testing.T) {
	lease := &fakeLease{acquire: true, extendOK: true}
	e := startManager(t, lease)
	e.waitPolls(t, 1)
	polls := -1
	lease.set(func(l *fakeLease) { l.onRelease = func() { polls = e.polls.n() } })
	e.stop()
	select {
	case err := <-e.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(testWait):
		t.Fatal("manager did not stop")
	}
	e.done <- nil
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if last := lease.events[len(lease.events)-1]; last != "release" {
		t.Fatalf("events %v", lease.events)
	}
	if polls != 0 {
		t.Fatalf("%d polls still running at release", polls)
	}
}

func TestManagerDeleteWebhookFailureEndsRun(t *testing.T) {
	lease := &fakeLease{acquire: true, extendOK: true}
	e := startManager(t, lease, func(tg *faketg.Server) { tg.FailNext("deleteWebhook", 0, 1, 500, 0) })
	select {
	case err := <-e.done:
		if err == nil {
			t.Fatal("run ended without error")
		}
	case <-time.After(testWait):
		t.Fatal("run did not end")
	}
	e.done <- nil
	if n := len(e.tg.Calls("getUpdates")); n != 0 {
		t.Fatalf("polled %d times", n)
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if last := lease.events[len(lease.events)-1]; last != "release" {
		t.Fatalf("events %v", lease.events)
	}
}

type fakePoll struct {
	spec PollSpec
	done chan struct{}
	once sync.Once
	stop atomic.Bool
}

func (p *fakePoll) Stop()                 { p.once.Do(func() { close(p.done) }); p.stop.Store(true) }
func (p *fakePoll) Done() <-chan struct{} { return p.done }
func (p *fakePoll) finish()               { p.once.Do(func() { close(p.done) }) }

type fakeFleet struct {
	mu     sync.Mutex
	want   []PollSpec
	starts []*fakePoll
}

func (f *fakeFleet) set(w ...PollSpec) {
	f.mu.Lock()
	f.want = w
	f.mu.Unlock()
}

func (f *fakeFleet) wanted(context.Context) ([]PollSpec, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]PollSpec(nil), f.want...), nil
}

func (f *fakeFleet) start(_ context.Context, s PollSpec) (stopper, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &fakePoll{spec: s, done: make(chan struct{})}
	f.starts = append(f.starts, p)
	return p, nil
}

func (f *fakeFleet) started(id int64) []*fakePoll {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*fakePoll
	for _, p := range f.starts {
		if p.spec.BotID == id {
			out = append(out, p)
		}
	}
	return out
}

type fleetEnv struct {
	f       *fakeFleet
	clk     *fakeClock
	changed chan struct{}
	m       *manager
}

func startFleet(t *testing.T, want ...PollSpec) *fleetEnv {
	t.Helper()
	e := &fleetEnv{f: &fakeFleet{}, clk: newFakeClock(), changed: make(chan struct{}, 1)}
	e.f.set(want...)
	e.m = newManager(managerOptions{Lease: &fakeLease{acquire: true, extendOK: true}, Wanted: e.f.wanted, Start: e.f.start,
		Now: e.clk.Now, After: e.clk.After, Changed: e.changed})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.m.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	e.clk.settle(t)
	return e
}

func TestManagerUserBotRevRestartAndRemoval(t *testing.T) {
	e := startFleet(t, PollSpec{BotID: 1, Main: true}, PollSpec{BotID: 7001, Rev: 1})
	if !e.m.Holding() || len(e.f.started(7001)) != 1 {
		t.Fatalf("initial starts %d", len(e.f.started(7001)))
	}
	e.f.set(PollSpec{BotID: 1, Main: true}, PollSpec{BotID: 7001, Rev: 2})
	e.clk.step(t)
	e.clk.settle(t)
	ps := e.f.started(7001)
	if len(ps) != 2 || !ps[0].stop.Load() || ps[1].spec.Rev != 2 {
		t.Fatalf("rev restart: %d", len(ps))
	}
	e.f.set(PollSpec{BotID: 1, Main: true})
	e.changed <- struct{}{}
	select {
	case <-ps[1].done:
	case <-time.After(testWait):
		t.Fatal("removed bot still polling")
	}
	if len(e.f.started(1)) != 1 {
		t.Fatal("main bot restarted")
	}
}

func TestManagerRestartsFinishedPoller(t *testing.T) {
	e := startFleet(t, PollSpec{BotID: 7001, Rev: 1})
	e.f.started(7001)[0].finish()
	e.clk.step(t)
	e.clk.settle(t)
	if n := len(e.f.started(7001)); n != 2 {
		t.Fatalf("starts %d", n)
	}
}

func TestManagerOccupiedRetry(t *testing.T) {
	clk := newFakeClock()
	since := clk.Now()
	e := &fleetEnv{f: &fakeFleet{}, clk: clk, changed: make(chan struct{}, 1)}
	e.f.set(PollSpec{BotID: 7001, Rev: 1, OccupiedSince: &since})
	e.m = newManager(managerOptions{Lease: &fakeLease{acquire: true, extendOK: true}, Wanted: e.f.wanted, Start: e.f.start,
		Now: clk.Now, After: clk.After, Changed: e.changed})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.m.Run(ctx) }()
	defer func() { cancel(); <-done }()
	clk.settle(t)
	var elapsed time.Duration
	for elapsed < occupiedRetry-reconcileEvery {
		elapsed += clk.step(t)
	}
	clk.settle(t)
	if n := len(e.f.started(7001)); n != 0 {
		t.Fatalf("retried early at %v", elapsed)
	}
	clk.step(t)
	clk.settle(t)
	ps := e.f.started(7001)
	if len(ps) != 1 {
		t.Fatalf("not retried after 5 min: %d", len(ps))
	}
	ps[0].finish()
	clk.step(t)
	clk.settle(t)
	if n := len(e.f.started(7001)); n != 1 {
		t.Fatalf("retried again right away: %d", n)
	}

	e.f.set(PollSpec{BotID: 7001, Rev: 1, OccupiedSince: &since, RetryNow: true})
	for elapsed = 0; elapsed < manualRetry-2*reconcileEvery; {
		elapsed += clk.step(t)
	}
	clk.settle(t)
	if n := len(e.f.started(7001)); n != 1 {
		t.Fatalf("manual retry inside a minute: %d", n)
	}
	clk.step(t)
	clk.settle(t)
	if n := len(e.f.started(7001)); n != 2 {
		t.Fatalf("manual retry: %d", n)
	}
}

package runner

import (
	"context"
	"errors"
	"log/slog"
	"runtime"
	"sync"
	"testing"
	"time"
)

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

type msgLog struct {
	mu   sync.Mutex
	msgs []string
}

func (l *msgLog) Enabled(context.Context, slog.Level) bool { return true }
func (l *msgLog) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *msgLog) WithGroup(string) slog.Handler            { return l }
func (l *msgLog) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.msgs = append(l.msgs, r.Message)
	return nil
}

func (l *msgLog) has(msg string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range l.msgs {
		if m == msg {
			return true
		}
	}
	return false
}

func (s *slots) snapshot() (free, woken, normal int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.free, s.woken, s.normal
}

func slotRunner(n int, tune ...func(*Options)) (*Runner, *msgLog) {
	l := &msgLog{}
	o := Options{Slots: n, SlotWait: time.Hour, Log: slog.New(l)}
	for _, f := range tune {
		f(&o)
	}
	return New(o), l
}

func TestSlotsWokenFirst(t *testing.T) {
	s := newSlots(1)
	ctx := context.Background()
	if err := s.acquire(ctx, false); err != nil {
		t.Fatal(err)
	}
	normal := make(chan error, 1)
	go func() { normal <- s.acquire(ctx, false) }()
	eventually(t, "normal waiting", func() bool { _, _, n := s.snapshot(); return n == 1 })
	woken := make(chan error, 1)
	go func() { woken <- s.acquire(ctx, true) }()
	eventually(t, "woken waiting", func() bool { _, w, _ := s.snapshot(); return w == 1 })

	s.release()
	if err := <-woken; err != nil {
		t.Fatal(err)
	}
	select {
	case <-normal:
		t.Fatal("normal acquired while the slot went to the woken one")
	default:
	}
	s.release()
	if err := <-normal; err != nil {
		t.Fatal(err)
	}
	s.release()
	if free, w, n := s.snapshot(); free != 1 || w != 0 || n != 0 {
		t.Fatalf("free %d woken %d normal %d", free, w, n)
	}
}

func TestSlotsNormalWaitsForWokenEvenWithFreeSlot(t *testing.T) {
	s := newSlots(2)
	ctx := context.Background()
	for range 2 {
		if err := s.acquire(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	woken := make(chan error, 1)
	go func() { woken <- s.acquire(ctx, true) }()
	eventually(t, "woken waiting", func() bool { _, w, _ := s.snapshot(); return w == 1 })
	s.release()
	if err := <-woken; err != nil {
		t.Fatal(err)
	}
	s.release()
	if err := s.acquire(ctx, false); err != nil {
		t.Fatal(err)
	}
}

func TestSlotsCancel(t *testing.T) {
	s := newSlots(1)
	if err := s.acquire(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	for _, woken := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		got := make(chan error, 1)
		go func() { got <- s.acquire(ctx, woken) }()
		eventually(t, "waiting", func() bool { _, w, n := s.snapshot(); return w+n == 1 })
		cancel()
		if err := <-got; !errors.Is(err, context.Canceled) {
			t.Fatalf("woken=%v: err %v", woken, err)
		}
		if free, w, n := s.snapshot(); free != 0 || w != 0 || n != 0 {
			t.Fatalf("woken=%v: free %d woken %d normal %d", woken, free, w, n)
		}
	}
}

func TestSlotsParkOrder(t *testing.T) {
	r, _ := slotRunner(1)
	ctx := context.Background()
	var mu sync.Mutex
	var order []string
	finished := func(name string) {
		mu.Lock()
		order = append(order, name)
		mu.Unlock()
	}
	aWait, bGo := make(chan struct{}), make(chan struct{})
	cStarted := make(chan struct{})

	if !r.start(ctx, func(ctx context.Context, x *execution) {
		if err := r.park(ctx, x, func(context.Context) error { <-aWait; return nil }); err != nil {
			t.Error(err)
		}
		finished("a")
	}) {
		t.Fatal("a not started")
	}
	bDone := make(chan bool, 1)
	go func() {
		bDone <- r.start(ctx, func(context.Context, *execution) { <-bGo; finished("b") })
	}()
	eventually(t, "b running", func() bool { f, _, _ := r.slots.snapshot(); return f == 0 })
	cDone := make(chan bool, 1)
	go func() {
		cDone <- r.start(ctx, func(context.Context, *execution) { close(cStarted); finished("c") })
	}()
	eventually(t, "c waiting", func() bool { _, _, n := r.slots.snapshot(); return n == 1 })
	close(aWait)
	eventually(t, "a waiting", func() bool { _, w, _ := r.slots.snapshot(); return w == 1 })
	select {
	case <-cStarted:
		t.Fatal("c started while b was running")
	default:
	}
	close(bGo)
	if !<-bDone || !<-cDone {
		t.Fatal("not started")
	}
	eventually(t, "all done", func() bool { return r.Active() == 0 })
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 3 || order[0] != "b" || order[1] != "a" || order[2] != "c" {
		t.Fatalf("order %v", order)
	}
	if f, w, n := r.slots.snapshot(); f != 1 || w != 0 || n != 0 {
		t.Fatalf("free %d woken %d normal %d", f, w, n)
	}
}

func TestSlotsAdmit(t *testing.T) {
	r, _ := slotRunner(1, func(o *Options) { o.KVWaitPerGroup, o.KVWaitTotal = 2, 3 })
	l1, ok1 := r.admit(1)
	l2, ok2 := r.admit(1)
	if !ok1 || !ok2 {
		t.Fatal("first two not admitted")
	}
	if _, ok := r.admit(1); ok {
		t.Fatal("third in group admitted")
	}
	l3, ok3 := r.admit(2)
	if !ok3 {
		t.Fatal("other group not admitted")
	}
	if _, ok := r.admit(3); ok {
		t.Fatal("over total admitted")
	}
	l1()
	l1()
	l1()
	if _, ok := r.admit(1); !ok {
		t.Fatal("not admitted after leave")
	}
	if _, ok := r.admit(3); ok {
		t.Fatal("leave counted more than once")
	}
	l2()
	l3()
}

func (r *Runner) waiting() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.waitTotal + len(r.waitGroups)
}

func TestSlotsAdmitReleasedAfterTimeoutAndPanic(t *testing.T) {
	r, l := slotRunner(1, func(o *Options) { o.KVWaitPerGroup, o.KVWaitTotal = 2, 3 })
	ctx, cancel := context.WithCancel(context.Background())
	parked := r.start(ctx, func(_ context.Context, x *execution) {
		leave, ok := r.admit(1)
		if !ok {
			t.Error("not admitted")
			return
		}
		defer leave()
		if err := r.park(ctx, x, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }); !errors.Is(err, context.Canceled) {
			t.Errorf("park err %v", err)
		}
	})
	if !parked {
		t.Fatal("not started")
	}
	cancel()
	eventually(t, "timed out one done", func() bool { return r.Active() == 0 })

	if !r.start(context.Background(), func(_ context.Context, x *execution) {
		leave, _ := r.admit(1)
		defer leave()
		_ = r.park(context.Background(), x, func(context.Context) error { panic("boom") })
	}) {
		t.Fatal("not started")
	}
	eventually(t, "panicked one done", func() bool { return r.Active() == 0 })
	if n := r.waiting(); n != 0 {
		t.Fatalf("waiting %d", n)
	}
	if f, w, n := r.slots.snapshot(); f != 1 || w != 0 || n != 0 {
		t.Fatalf("free %d woken %d normal %d", f, w, n)
	}
	if !l.has("runner execution panicked") {
		t.Fatal("panic not logged")
	}
}

func TestSlotsWokenUntilDeadline(t *testing.T) {
	r, _ := slotRunner(1)
	holder := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	aGo := make(chan struct{})
	if !r.start(context.Background(), func(_ context.Context, x *execution) {
		got <- r.park(ctx, x, func(context.Context) error { <-aGo; return nil })
	}) {
		t.Fatal("not started")
	}
	held := make(chan bool, 1)
	go func() { held <- r.start(context.Background(), func(context.Context, *execution) { <-holder }) }()
	eventually(t, "holder running", func() bool { f, _, _ := r.slots.snapshot(); return f == 0 })
	close(aGo)
	eventually(t, "woken waiting with slot held", func() bool { _, w, _ := r.slots.snapshot(); return w == 1 })
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Fatalf("park err %v", err)
	}
	close(holder)
	<-held
	eventually(t, "done", func() bool { return r.Active() == 0 })
	if f, w, n := r.slots.snapshot(); f != 1 || w != 0 || n != 0 {
		t.Fatalf("free %d woken %d normal %d", f, w, n)
	}
}

func TestSlotsPanicOutsideNode(t *testing.T) {
	r, l := slotRunner(1)
	if !r.start(context.Background(), func(context.Context, *execution) { panic("boom") }) {
		t.Fatal("not started")
	}
	eventually(t, "done", func() bool { return r.Active() == 0 })
	if f, _, _ := r.slots.snapshot(); f != 1 {
		t.Fatalf("free %d", f)
	}
	if !l.has("runner execution panicked") {
		t.Fatal("panic not logged")
	}
}

func TestSlotsParkReacquiresAfterWaitError(t *testing.T) {
	r, _ := slotRunner(1)
	boom := errors.New("boom")
	back, finish := make(chan bool, 1), make(chan struct{})
	if !r.start(context.Background(), func(ctx context.Context, x *execution) {
		err := r.park(ctx, x, func(context.Context) error { return boom })
		if !errors.Is(err, boom) {
			t.Errorf("park err %v", err)
		}
		back <- x.held
		<-finish
	}) {
		t.Fatal("not started")
	}
	if held := <-back; !held {
		t.Error("slot not held after a failed wait")
	}
	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := r.slots.acquire(short, false); err == nil {
		t.Error("another execution got the only slot")
		r.slots.release()
	}
	close(finish)
	eventually(t, "done", func() bool { return r.Active() == 0 })
	if f, _, _ := r.slots.snapshot(); f != 1 {
		t.Fatalf("free %d", f)
	}
}

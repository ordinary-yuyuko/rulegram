package runner

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/groupkv"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/nodes"
	"github.com/madousho-ai/rulegram/internal/records"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
)

type kvFix struct {
	db      *gorm.DB
	mr      *miniredis.Miniredis
	kv      *kv.Store
	svc     *groupkv.Service
	r       *Runner
	g       *store.Group
	x       *execution
	mu      sync.Mutex
	now     time.Time
	sleeps  []time.Duration
	onSleep func(ctx context.Context, n int) error
}

func (f *kvFix) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *kvFix) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func (f *kvFix) sleep(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	f.sleeps = append(f.sleeps, d)
	n := len(f.sleeps)
	f.now = f.now.Add(d)
	f.mu.Unlock()
	if f.onSleep != nil {
		if err := f.onSleep(ctx, n); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func newKVFix(t *testing.T, tune func(*Options)) *kvFix {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	f := &kvFix{db: db, mr: mr, kv: kv.NewStore(rc), now: time.Unix(1_800_000_000, 0).UTC()}
	f.svc = groupkv.New(groupkv.Options{DB: db, KV: f.kv, Clock: f.clock, Sleep: f.sleep})
	o := Options{DB: db, KV: f.kv, GroupKV: f.svc, Clock: f.clock}
	if tune != nil {
		tune(&o)
	}
	f.r = New(o)
	f.g = &store.Group{ChatID: -1001, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := store.CreateGroup(context.Background(), db, f.g); err != nil {
		t.Fatal(err)
	}
	if err := f.r.slots.acquire(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	f.x = &execution{held: true, parked: make(chan struct{}), done: make(chan struct{})}
	return f
}

func (f *kvFix) limits(t *testing.T, s groupkv.GroupSettings) {
	t.Helper()
	if err := f.svc.SetGroup(context.Background(), f.g.ID, s); err != nil {
		t.Fatal(err)
	}
	f.advance(time.Second)
}

func rate(r, b int) groupkv.GroupSettings { return groupkv.GroupSettings{Rate: &r, Burst: &b} }

func (f *kvFix) fill(t *testing.T, n int) {
	t.Helper()
	for range n {
		if _, err := f.kv.TakeTurn(context.Background(), f.g.ID, f.clock(), 1, 1, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *kvFix) env() *env {
	task := newTaskState()
	task.exec = f.x
	return envFor(f.r, f.g, task, &records.Trace{ID: "t1-1", TaskID: "t1", BlueprintID: 1})
}

func (f *kvFix) waiting() (int, int) {
	f.r.mu.Lock()
	defer f.r.mu.Unlock()
	return f.r.waitTotal, f.r.waitGroups[f.g.ID]
}

func (f *kvFix) wantIdle(t *testing.T) {
	t.Helper()
	if total, group := f.waiting(); total != 0 || group != 0 {
		t.Fatalf("waiting total %d group %d", total, group)
	}
}

func kvReq(t *testing.T, line string, write bool, maxWait time.Duration) nodes.KVRequest {
	t.Helper()
	cmd, issues := groupkv.Parse(line, write)
	if len(issues) > 0 {
		t.Fatalf("parse %q: %+v", line, issues)
	}
	args := make([][]byte, len(cmd.Args))
	for i, a := range cmd.Args {
		args[i] = []byte(a.Text)
	}
	return nodes.KVRequest{Cmd: cmd, Args: args, MaxWait: maxWait}
}

func wantKVReason(t *testing.T, err error, reason string) {
	t.Helper()
	var ge *groupkv.Error
	if !errors.As(err, &ge) || ge.Reason != reason {
		t.Fatalf("want %s, got %v", reason, err)
	}
}

func (f *kvFix) get(t *testing.T, name string) any {
	t.Helper()
	res := f.getRes(t, name)
	if res.Fields["exists"] != true {
		return nil
	}
	return res.Fields["value"]
}

func (f *kvFix) getRes(t *testing.T, name string) groupkv.Result {
	t.Helper()
	res, err := f.svc.Exec(context.Background(), groupkv.Request{GroupID: f.g.ID, Cmd: kvReq(t, "GET "+name, false, 0).Cmd, Args: [][]byte{[]byte(name)}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestKVBusyAtTake(t *testing.T) {
	f := newKVFix(t, nil)
	f.limits(t, rate(1, 1))
	f.fill(t, 5)
	start := time.Now()
	_, err := f.env().KV(context.Background(), kvReq(t, "INCR warn:42", true, 2*time.Second))
	wantKVReason(t, err, groupkv.ReasonBusy)
	if d := time.Since(start); d >= time.Second {
		t.Fatalf("took %v", d)
	}
	if len(f.sleeps) != 0 || !f.x.held {
		t.Fatalf("sleeps %v held %v", f.sleeps, f.x.held)
	}
	f.wantIdle(t)
	if v := f.get(t, "warn:42"); v != nil {
		t.Fatalf("value %v", v)
	}
}

func TestKVBusyTaskRemaining(t *testing.T) {
	f := newKVFix(t, nil)
	f.limits(t, rate(1, 1))
	f.fill(t, 10)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := f.env().KV(ctx, kvReq(t, "INCR warn:42", true, 60*time.Second))
	wantKVReason(t, err, groupkv.ReasonBusy)
	if len(f.sleeps) != 0 {
		t.Fatalf("sleeps %v", f.sleeps)
	}
	f.wantIdle(t)
}

func TestKVBusyAtTaskDeadline(t *testing.T) {
	f := newKVFix(t, nil)
	f.limits(t, rate(10, 1))
	f.fill(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	f.onSleep = func(ctx context.Context, n int) error {
		if n == 1 {
			if err := f.svc.SetGroup(context.Background(), f.g.ID, rate(1, 1)); err != nil {
				return err
			}
			<-ctx.Done()
		}
		return nil
	}
	_, err := f.env().KV(ctx, kvReq(t, "INCR warn:42", true, 60*time.Second))
	if got := classify(ctx, err); got != (records.StepError{Category: CategoryGroupKV, Reason: groupkv.ReasonBusy}) {
		t.Fatalf("classified %+v from %v", got, err)
	}
	f.wantIdle(t)
	if v := f.get(t, "warn:42"); v != nil {
		t.Fatalf("value %v", v)
	}
}

func TestKVUnlimitedAndDisabled(t *testing.T) {
	ctx := context.Background()
	f := newKVFix(t, func(o *Options) { o.KVWaitPerGroup = 1 })
	f.limits(t, rate(groupkv.Unlimited, groupkv.Unlimited))
	leave, ok := f.r.admit(f.g.ID)
	if !ok {
		t.Fatal("admit")
	}
	out, err := f.env().KV(ctx, kvReq(t, "INCR warn:42", true, time.Second))
	if err != nil || out.Result.Fields["value"] != int64(1) || out.Waited != 0 {
		t.Fatalf("unlimited %+v %v", out, err)
	}
	if f.mr.Exists(kv.TurnKey(f.g.ID)) {
		t.Fatal("took a turn")
	}
	if total, _ := f.waiting(); total != 1 {
		t.Fatalf("waiting %d", total)
	}
	leave()

	s := rate(1, 1)
	s.Disabled = true
	f.limits(t, s)
	_, err = f.env().KV(ctx, kvReq(t, "INCR warn:42", true, time.Second))
	wantKVReason(t, err, groupkv.ReasonDisabled)
	if f.mr.Exists(kv.TurnKey(f.g.ID)) {
		t.Fatal("took a turn")
	}
	f.wantIdle(t)
}

func TestKVStorageAtTake(t *testing.T) {
	ctx := context.Background()
	f := newKVFix(t, nil)
	f.limits(t, rate(1, 1))
	if _, err := f.env().KV(ctx, kvReq(t, "SET k 1", true, time.Second)); err != nil {
		t.Fatal(err)
	}
	f.advance(time.Second)
	f.mr.SetError("boom")
	_, err := f.env().KV(ctx, kvReq(t, "SET k 2", true, time.Second))
	wantKVReason(t, err, groupkv.ReasonStorage)
	f.mr.SetError("")
	if v := f.get(t, "k"); v != "1" {
		t.Fatalf("value %v", v)
	}
	f.wantIdle(t)
}

func TestKVAdmitFull(t *testing.T) {
	f := newKVFix(t, func(o *Options) { o.KVWaitPerGroup = 1 })
	f.limits(t, rate(1, 1))
	leave, ok := f.r.admit(f.g.ID)
	if !ok {
		t.Fatal("admit")
	}
	_, err := f.env().KV(context.Background(), kvReq(t, "INCR warn:42", true, time.Second))
	wantKVReason(t, err, groupkv.ReasonBusy)
	if f.mr.Exists(kv.TurnKey(f.g.ID)) {
		t.Fatal("took a turn")
	}
	leave()
	f.wantIdle(t)
}

func TestKVParkLeavesBeforeSlot(t *testing.T) {
	f := newKVFix(t, nil)
	f.limits(t, rate(1, 1))
	f.fill(t, 1)
	var during, after int
	var wg sync.WaitGroup
	f.onSleep = func(ctx context.Context, n int) error {
		if n != 2 {
			if total, _ := f.waiting(); total != 1 || f.x.held {
				t.Errorf("sleep %d: waiting %d held %v", n, total, f.x.held)
			}
			return nil
		}
		if err := f.r.slots.acquire(ctx, false); err != nil {
			return err
		}
		during, _ = f.waiting()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				f.r.slots.mu.Lock()
				w := f.r.slots.woken
				f.r.slots.mu.Unlock()
				if w > 0 {
					break
				}
				runtime.Gosched()
			}
			after, _ = f.waiting()
			f.r.slots.release()
		}()
		return nil
	}
	out, err := f.env().KV(context.Background(), kvReq(t, "INCR warn:42", true, 10*time.Second))
	wg.Wait()
	if err != nil || out.Result.Fields["value"] != int64(1) || out.Waited != time.Second {
		t.Fatalf("out %+v %v", out, err)
	}
	if during != 1 || after != 0 || !f.x.held {
		t.Fatalf("during %d after %d held %v", during, after, f.x.held)
	}
	select {
	case <-f.x.parked:
	default:
		t.Fatal("not parked")
	}
	f.wantIdle(t)
}

func TestKVLeaveOnPanic(t *testing.T) {
	f := newKVFix(t, nil)
	f.limits(t, rate(1, 1))
	f.fill(t, 1)
	f.onSleep = func(context.Context, int) error { panic("boom") }
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		_, _ = f.env().KV(context.Background(), kvReq(t, "INCR warn:42", true, 10*time.Second))
	}()
	f.wantIdle(t)
}

func TestKVDryRunOverlay(t *testing.T) {
	f := newKVFix(t, func(o *Options) { o.KVWaitPerGroup, o.KVWaitTotal = 0, 0 })
	f.limits(t, rate(1, 1))
	ctx := context.Background()
	e := f.env()
	e.dry = true
	out, err := e.KV(ctx, kvReq(t, "SET k 1", true, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !out.DryRun || out.Waited != 0 {
		t.Fatalf("set outcome %+v", out)
	}
	out, err = e.KV(ctx, kvReq(t, "GET k", false, 0))
	if err != nil {
		t.Fatal(err)
	}
	if out.DryRun || out.Result.Fields["value"] != "1" {
		t.Fatalf("get outcome %+v", out)
	}
	f.wantIdle(t)
	for _, k := range f.mr.Keys() {
		if strings.HasPrefix(k, "rg:gkv:turn:") {
			t.Fatalf("turn key %s", k)
		}
	}
	if v := f.get(t, "k"); v != nil {
		t.Fatalf("db k = %v", v)
	}
	if len(f.sleeps) != 0 {
		t.Fatalf("sleeps %v", f.sleeps)
	}
}

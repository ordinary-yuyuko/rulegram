package groupkv

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

type lineFix struct {
	s       *Service
	db      *gorm.DB
	mr      *miniredis.Miniredis
	now     time.Time
	sleeps  []time.Duration
	onSleep func(n int)
	gid     int64
}

func newLineFix(t *testing.T) *lineFix {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	f := &lineFix{db: db, mr: mr, now: time.Unix(1_800_000_000, 0).UTC()}
	f.s = New(Options{DB: db, KV: kv.NewStore(rc), Clock: func() time.Time { return f.now }, Sleep: f.sleep})
	f.gid = newGroupRow(t, db, -1001)
	return f
}

func (f *lineFix) sleep(ctx context.Context, d time.Duration) error {
	f.sleeps = append(f.sleeps, d)
	f.now = f.now.Add(d)
	if f.onSleep != nil {
		f.onSleep(len(f.sleeps))
	}
	return ctx.Err()
}

func (f *lineFix) limits(t *testing.T, rate, burst int) {
	t.Helper()
	if err := f.s.SetGroup(context.Background(), f.gid, GroupSettings{Rate: new(rate), Burst: new(burst)}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Second)
}

func (f *lineFix) take(ctx context.Context, t *testing.T, maxWait time.Duration) Ticket {
	t.Helper()
	tk, err := f.s.Take(ctx, f.gid, maxWait)
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	return tk
}

func wantReason(t *testing.T, err error, reason string) {
	t.Helper()
	var ge *Error
	if !errors.As(err, &ge) || ge.Reason != reason {
		t.Fatalf("want %s, got %v", reason, err)
	}
}

func TestTakeMaxWait(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	f.limits(t, 1, 1)
	if tk := f.take(ctx, t, 10*time.Second); tk.Free || tk.Wait != 0 {
		t.Fatalf("first %+v", tk)
	}
	if tk := f.take(ctx, t, 10*time.Second); tk.Free || tk.Wait != time.Second {
		t.Fatalf("second %+v", tk)
	}
	_, err := f.s.Take(ctx, f.gid, 1500*time.Millisecond)
	wantReason(t, err, ReasonBusy)
	short, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	_, err = f.s.Take(short, f.gid, 60*time.Second)
	wantReason(t, err, ReasonBusy)
	if tk := f.take(ctx, t, 2*time.Second); tk.Wait != 2*time.Second {
		t.Fatalf("third %+v", tk)
	}
}

func TestTakeFree(t *testing.T) {
	f := newLineFix(t)
	f.limits(t, Unlimited, Unlimited)
	tk := f.take(context.Background(), t, time.Second)
	if !tk.Free || tk.Wait != 0 {
		t.Fatalf("ticket %+v", tk)
	}
	if f.mr.Exists(kv.TurnKey(f.gid)) {
		t.Fatal("touched valkey")
	}
}

func TestTakeStorage(t *testing.T) {
	f := newLineFix(t)
	f.limits(t, 1, 1)
	f.mr.SetError("boom")
	_, err := f.s.Take(context.Background(), f.gid, time.Second)
	wantReason(t, err, ReasonStorage)
}

func TestAwaitSleeps(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	f.limits(t, 1, 1)
	f.take(ctx, t, 10*time.Second)
	tk := f.take(ctx, t, 10*time.Second)
	if err := f.s.Await(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.sleeps, []time.Duration{500 * time.Millisecond, 500 * time.Millisecond}) {
		t.Fatalf("sleeps %v", f.sleeps)
	}

	f.limits(t, 10, 1)
	f.sleeps = nil
	f.take(ctx, t, 10*time.Second)
	tk = f.take(ctx, t, 10*time.Second)
	if err := f.s.Await(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.sleeps, []time.Duration{100 * time.Millisecond}) {
		t.Fatalf("sleeps %v", f.sleeps)
	}
}

func TestAwaitLost(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	f.limits(t, 1, 1)
	f.take(ctx, t, 10*time.Second)
	tk := f.take(ctx, t, 10*time.Second)
	f.mr.Del(kv.TurnKey(f.gid))
	wantReason(t, f.s.Await(ctx, tk), ReasonBusy)
}

func TestAwaitDeadline(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	f.limits(t, 2, 1)
	f.take(ctx, t, 10*time.Second)
	f.take(ctx, t, 10*time.Second)
	tk := f.take(ctx, t, time.Second)
	if tk.Wait != time.Second {
		t.Fatalf("ticket %+v", tk)
	}
	if err := f.s.SetGroup(ctx, f.gid, GroupSettings{Rate: new(1), Burst: new(1)}); err != nil {
		t.Fatal(err)
	}
	wantReason(t, f.s.Await(ctx, tk), ReasonBusy)
	if !reflect.DeepEqual(f.sleeps, []time.Duration{500 * time.Millisecond, 500 * time.Millisecond}) {
		t.Fatalf("sleeps %v", f.sleeps)
	}

	f = newLineFix(t)
	f.limits(t, 1, 1)
	f.take(ctx, t, 10*time.Second)
	tk = f.take(ctx, t, 10*time.Second)
	done, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	wantReason(t, f.s.Await(done, tk), ReasonBusy)
}

func TestAwaitSettingsChange(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		set    GroupSettings
		reason string
	}{
		{"unlimited", GroupSettings{Rate: new(Unlimited), Burst: new(Unlimited)}, ""},
		{"disabled", GroupSettings{Rate: new(1), Burst: new(1), Disabled: true}, ReasonDisabled},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newLineFix(t)
			f.limits(t, 1, 1)
			f.take(ctx, t, 30*time.Second)
			f.take(ctx, t, 30*time.Second)
			tk := f.take(ctx, t, 30*time.Second)
			if err := f.s.SetGroup(ctx, f.gid, c.set); err != nil {
				t.Fatal(err)
			}
			err := f.s.Await(ctx, tk)
			if c.reason == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				wantReason(t, err, c.reason)
			}
			if len(f.sleeps) != 1 {
				t.Fatalf("sleeps %v", f.sleeps)
			}
		})
	}
}

func TestAwaitRaisedRate(t *testing.T) {
	ctx := context.Background()
	f := newLineFix(t)
	f.limits(t, 1, 1)
	f.take(ctx, t, 10*time.Second)
	f.take(ctx, t, 10*time.Second)
	tk := f.take(ctx, t, 10*time.Second)
	if tk.Wait != 2*time.Second {
		t.Fatalf("ticket %+v", tk)
	}
	if err := f.s.SetGroup(ctx, f.gid, GroupSettings{Rate: new(10), Burst: new(1)}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Await(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.sleeps, []time.Duration{500 * time.Millisecond, 100 * time.Millisecond}) {
		t.Fatalf("sleeps %v", f.sleeps)
	}
}

package kv_test

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
)

const gateID = int64(7)

func mustAcquire(t *testing.T, s *kv.Store, l kv.GateLimits, token string) kv.GateResult {
	t.Helper()
	r, err := s.GateAcquire(context.Background(), gateID, l, token)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestGateConcurrency(t *testing.T) {
	s, _ := newStore(t)
	l := kv.GateLimits{MaxConcurrency: 2, SlotTTL: 10 * time.Second}
	a := mustAcquire(t, s, l, "a")
	b := mustAcquire(t, s, l, "b")
	if !a.OK || !b.OK || a.Slot == b.Slot || a.Slot == "" || b.Slot == "" {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
	c := mustAcquire(t, s, l, "c")
	if c.OK || c.Why != "concurrency" || c.Wait != 0 || c.Slot != "" {
		t.Fatalf("c=%+v", c)
	}
	if err := s.GateRelease(context.Background(), a.Slot, "a"); err != nil {
		t.Fatal(err)
	}
	c = mustAcquire(t, s, l, "c")
	if !c.OK || c.Slot != a.Slot {
		t.Fatalf("after release c=%+v", c)
	}
}

func TestGateSlotExpires(t *testing.T) {
	s, mr := newStore(t)
	l := kv.GateLimits{MaxConcurrency: 1, SlotTTL: 10 * time.Second}
	if r := mustAcquire(t, s, l, "a"); !r.OK {
		t.Fatalf("a=%+v", r)
	}
	if r := mustAcquire(t, s, l, "b"); r.OK {
		t.Fatalf("b before expiry=%+v", r)
	}
	mr.FastForward(11 * time.Second)
	if r := mustAcquire(t, s, l, "b"); !r.OK {
		t.Fatalf("b after expiry=%+v", r)
	}
}

func TestGateReleaseChecksToken(t *testing.T) {
	s, mr := newStore(t)
	l := kv.GateLimits{MaxConcurrency: 1, SlotTTL: 10 * time.Second}
	a := mustAcquire(t, s, l, "a")
	mr.FastForward(11 * time.Second)
	b := mustAcquire(t, s, l, "b")
	if !b.OK || b.Slot != a.Slot {
		t.Fatalf("b=%+v", b)
	}
	if err := s.GateRelease(context.Background(), a.Slot, "a"); err != nil {
		t.Fatal(err)
	}
	if v, err := mr.Get(b.Slot); err != nil || v != "b" {
		t.Fatalf("b's slot gone: %q %v", v, err)
	}
}

func TestGatePerMinute(t *testing.T) {
	s, mr := newStore(t)
	l := kv.GateLimits{PerMinute: 2}
	for i := 0; i < 2; i++ {
		if r := mustAcquire(t, s, l, "t"); !r.OK || r.Slot != "" {
			t.Fatalf("req %d=%+v", i, r)
		}
	}
	mr.FastForward(20 * time.Second)
	for i := 0; i < 3; i++ {
		r := mustAcquire(t, s, l, "t")
		if r.OK || r.Why != "per_minute" || r.Wait != 40*time.Second {
			t.Fatalf("rejected %d=%+v", i, r)
		}
	}
	if v, _ := mr.Get(kv.LLMRateKey(gateID)); v != "2" {
		t.Fatalf("count=%q", v)
	}
	mr.FastForward(40 * time.Second)
	for i := 0; i < 2; i++ {
		if r := mustAcquire(t, s, l, "t"); !r.OK {
			t.Fatalf("next window %d=%+v", i, r)
		}
	}
	if r := mustAcquire(t, s, l, "t"); r.OK {
		t.Fatalf("third in next window=%+v", r)
	}
}

func TestGatePerMinuteReleasesSlot(t *testing.T) {
	s, mr := newStore(t)
	l := kv.GateLimits{MaxConcurrency: 1, PerMinute: 1, SlotTTL: 10 * time.Second}
	a := mustAcquire(t, s, l, "a")
	if !a.OK {
		t.Fatalf("a=%+v", a)
	}
	if err := s.GateRelease(context.Background(), a.Slot, "a"); err != nil {
		t.Fatal(err)
	}
	b := mustAcquire(t, s, l, "b")
	if b.OK || b.Why != "per_minute" {
		t.Fatalf("b=%+v", b)
	}
	if mr.Exists(kv.LLMSlotKey(gateID, 1)) {
		t.Fatal("slot held while waiting for next minute")
	}
}

func TestGatePause(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	if err := s.GatePause(ctx, gateID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	r := mustAcquire(t, s, kv.GateLimits{}, "t")
	if r.OK || r.Why != "pause" || r.Wait <= 4*time.Second || r.Wait > 5*time.Second {
		t.Fatalf("r=%+v", r)
	}
	mr.FastForward(5 * time.Second)
	if r := mustAcquire(t, s, kv.GateLimits{}, "t"); !r.OK {
		t.Fatalf("after pause=%+v", r)
	}
}

func TestGatePauseNeverShortens(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	key := kv.LLMPauseKey(gateID)
	_ = s.GatePause(ctx, gateID, 10*time.Second)
	_ = s.GatePause(ctx, gateID, 3*time.Second)
	if ttl := mr.TTL(key); ttl != 10*time.Second {
		t.Fatalf("10 then 3: ttl=%v", ttl)
	}
	mr.FastForward(10 * time.Second)
	_ = s.GatePause(ctx, gateID, 3*time.Second)
	_ = s.GatePause(ctx, gateID, 10*time.Second)
	if ttl := mr.TTL(key); ttl != 10*time.Second {
		t.Fatalf("3 then 10: ttl=%v", ttl)
	}
}

func TestGatePauseFirst(t *testing.T) {
	s, mr := newStore(t)
	_ = s.GatePause(context.Background(), gateID, 5*time.Second)
	l := kv.GateLimits{MaxConcurrency: 1, PerMinute: 1, SlotTTL: 10 * time.Second}
	if r := mustAcquire(t, s, l, "t"); r.OK || r.Why != "pause" {
		t.Fatalf("r=%+v", r)
	}
	if mr.Exists(kv.LLMSlotKey(gateID, 1)) || mr.Exists(kv.LLMRateKey(gateID)) {
		t.Fatal("pause did not stop before slot/count")
	}
}

func TestGateNoLimits(t *testing.T) {
	s, mr := newStore(t)
	for i := 0; i < 10; i++ {
		if r := mustAcquire(t, s, kv.GateLimits{SlotTTL: 10 * time.Second}, "t"); !r.OK || r.Slot != "" {
			t.Fatalf("r=%+v", r)
		}
	}
	if keys := mr.Keys(); len(keys) != 0 {
		t.Fatalf("keys created: %v", keys)
	}
	_ = s.GatePause(context.Background(), gateID, 5*time.Second)
	if r := mustAcquire(t, s, kv.GateLimits{}, "t"); r.OK || r.Why != "pause" {
		t.Fatalf("pause ignored: %+v", r)
	}
}

func TestGateSharedAcrossStores(t *testing.T) {
	s1, mr := newStore(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	s2 := kv.NewStore(c)
	l := kv.GateLimits{MaxConcurrency: 1, SlotTTL: 10 * time.Second}
	a := mustAcquire(t, s1, l, "a")
	if r := mustAcquire(t, s2, l, "b"); !a.OK || r.OK || r.Why != "concurrency" {
		t.Fatalf("a=%+v b=%+v", a, r)
	}
	_ = s1.GateRelease(context.Background(), a.Slot, "a")
	if r := mustAcquire(t, s2, l, "b"); !r.OK {
		t.Fatalf("b after release=%+v", r)
	}
}

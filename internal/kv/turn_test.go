package kv_test

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/madousho-ai/madoumaki/internal/kv"
)

var turnT0 = time.UnixMilli(1_800_000_000_000)

func TestTurnKey(t *testing.T) {
	if got := kv.TurnKey(42); got != "mdm:gkv:turn:42" {
		t.Fatalf("key = %q", got)
	}
}

func TestTurnBurstThenRate(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	for i := 1; i <= 30; i++ {
		r, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute)
		if err != nil || r.Status != kv.TurnOK || r.N != int64(i) || r.Wait != 0 {
			t.Fatalf("take %d: %+v %v", i, r, err)
		}
	}
	var waiting []int64
	for i := 31; i <= 33; i++ {
		r, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute)
		if err != nil || r.Status != kv.TurnOK || r.N != int64(i) {
			t.Fatalf("take %d: %+v %v", i, r, err)
		}
		if want := time.Duration(i-30) * 100 * time.Millisecond; r.Wait != want {
			t.Fatalf("take %d wait %v, want %v", i, r.Wait, want)
		}
		waiting = append(waiting, r.N)
	}
	for step, n := range waiting {
		now := turnT0.Add(time.Duration(step+1) * 100 * time.Millisecond)
		for _, m := range waiting[step:] {
			r, err := s.CheckTurn(ctx, 1, m, now, 10, 30)
			if err != nil {
				t.Fatal(err)
			}
			if m == n && r.Status != kv.TurnOK {
				t.Fatalf("step %d: %d not released: %+v", step, m, r)
			}
			if m > n && (r.Status != kv.TurnWait || r.Wait != time.Duration(m-n)*100*time.Millisecond) {
				t.Fatalf("step %d: %d: %+v", step, m, r)
			}
		}
	}
	if ttl := mr.TTL(kv.TurnKey(1)); ttl != 10*time.Minute {
		t.Fatalf("ttl %v", ttl)
	}
}

func TestTurnConcurrentOrder(t *testing.T) {
	mr := miniredis.RunT(t)
	ctx := context.Background()
	stores := make([]*kv.Store, 2)
	for i := range stores {
		c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		t.Cleanup(func() { _ = c.Close() })
		stores[i] = kv.NewStore(c)
	}
	var mu sync.Mutex
	var got []int64
	var wg sync.WaitGroup
	for w := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				r, err := stores[w].TakeTurn(ctx, 1, turnT0, 10, 30, time.Hour)
				if err != nil || r.Status != kv.TurnOK {
					t.Errorf("take: %+v %v", r, err)
					return
				}
				mu.Lock()
				got = append(got, r.N)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	if len(got) != 200 {
		t.Fatalf("got %d numbers", len(got))
	}
	for i, n := range got {
		if n != int64(i+1) {
			t.Fatalf("numbers %v", got)
		}
	}
	served := int64(0)
	for step := 1; served < 200; step++ {
		now := turnT0.Add(time.Duration(step) * 100 * time.Millisecond)
		var released []int64
		for n := int64(200); n > served; n-- {
			r, err := stores[step%2].CheckTurn(ctx, 1, n, now, 10, 30)
			if err != nil {
				t.Fatal(err)
			}
			if r.Status == kv.TurnOK {
				released = append(released, n)
			}
		}
		for _, n := range released {
			if n > served+int64(len(released)) {
				t.Fatalf("step %d: released out of order %v after %d", step, released, served)
			}
		}
		served += int64(len(released))
		if step > 1000 {
			t.Fatal("never drained")
		}
	}
}

func TestTurnBusy(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	for range 30 {
		if _, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	for i := 31; i <= 40; i++ {
		r, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Second)
		if err != nil || r.Status != kv.TurnOK {
			t.Fatalf("take %d: %+v %v", i, r, err)
		}
	}
	r, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Second)
	if err != nil || r.Status != kv.TurnBusy {
		t.Fatalf("41st: %+v %v", r, err)
	}
	if got := mr.HGet(kv.TurnKey(1), "issued"); got != "40" {
		t.Fatalf("issued %q", got)
	}
	r, err = s.TakeTurn(ctx, 2, turnT0, 10, 30, time.Second)
	if err != nil || r.Status != kv.TurnOK || r.N != 1 || r.Wait != 0 {
		t.Fatalf("other group: %+v %v", r, err)
	}
}

func TestTurnHigherRateOnCheck(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	for range 30 {
		if _, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	var last kv.TurnResult
	for range 10 {
		r, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		last = r
	}
	if last.Wait != time.Second {
		t.Fatalf("wait %v", last.Wait)
	}
	r, err := s.CheckTurn(ctx, 1, last.N, turnT0, 100, 30)
	if err != nil || r.Status != kv.TurnWait || r.Wait != 100*time.Millisecond {
		t.Fatalf("check: %+v %v", r, err)
	}
	r, err = s.CheckTurn(ctx, 1, last.N, turnT0.Add(100*time.Millisecond), 100, 30)
	if err != nil || r.Status != kv.TurnOK {
		t.Fatalf("after: %+v %v", r, err)
	}
}

func TestTurnLost(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	for range 31 {
		if _, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	mr.Del(kv.TurnKey(1))
	r, err := s.CheckTurn(ctx, 1, 31, turnT0, 10, 30)
	if err != nil || r.Status != kv.TurnLost {
		t.Fatalf("check: %+v %v", r, err)
	}
}

func TestTurnClockBackwards(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	for range 30 {
		if _, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CheckTurn(ctx, 1, 30, turnT0.Add(500*time.Millisecond), 10, 30); err != nil {
		t.Fatal(err)
	}
	tok := mr.HGet(kv.TurnKey(1), "tok")
	r, err := s.TakeTurn(ctx, 1, turnT0, 10, 30, time.Minute)
	if err != nil || r.Status != kv.TurnOK || r.Wait != 0 {
		t.Fatalf("take: %+v %v", r, err)
	}
	if got := mr.HGet(kv.TurnKey(1), "last"); got != strconv.FormatInt(turnT0.Add(500*time.Millisecond).UnixMilli(), 10) {
		t.Fatalf("last %q", got)
	}
	if tok != "5000" {
		t.Fatalf("tok before %q", tok)
	}
	if got := mr.HGet(kv.TurnKey(1), "tok"); got != "4000" {
		t.Fatalf("tok after %q", got)
	}
	if ttl := mr.TTL(kv.TurnKey(1)); ttl != 10*time.Minute {
		t.Fatalf("ttl %v", ttl)
	}
}

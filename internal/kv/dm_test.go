package kv_test

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
)

func TestReserveDM(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	if kv.DMSlotKey(3, 5001) != "rg:dm:3:5001" || kv.DMCountKey(3, 5001) != "rg:dm:n:3:5001" {
		t.Fatalf("keys %q %q", kv.DMSlotKey(3, 5001), kv.DMCountKey(3, 5001))
	}
	ok, n, err := s.ReserveDM(ctx, 3, 5001, time.Minute)
	if err != nil || !ok || n != 0 {
		t.Fatalf("first: ok=%v n=%d err=%v", ok, n, err)
	}
	for i := 0; i < 2; i++ {
		if ok, _, err := s.ReserveDM(ctx, 3, 5001, time.Minute); err != nil || ok {
			t.Fatalf("within window %d: ok=%v err=%v", i, ok, err)
		}
	}
	if v, _ := mr.Get(kv.DMCountKey(3, 5001)); v != "2" {
		t.Fatalf("count %q", v)
	}
	if ttl := mr.TTL(kv.DMCountKey(3, 5001)); ttl != 24*time.Hour {
		t.Fatalf("count ttl %v", ttl)
	}
	if ttl := mr.TTL(kv.DMSlotKey(3, 5001)); ttl != time.Minute {
		t.Fatalf("slot ttl %v", ttl)
	}
	if ok, _, _ := s.ReserveDM(ctx, 3, 5002, time.Minute); !ok {
		t.Fatal("other user limited")
	}
	mr.FastForward(61 * time.Second)
	ok, n, err = s.ReserveDM(ctx, 3, 5001, time.Minute)
	if err != nil || !ok || n != 2 {
		t.Fatalf("after window: ok=%v n=%d err=%v", ok, n, err)
	}
	if mr.Exists(kv.DMCountKey(3, 5001)) {
		t.Fatal("count key kept")
	}
}

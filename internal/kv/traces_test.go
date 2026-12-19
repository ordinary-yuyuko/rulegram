package kv_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestTraces(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	now := time.Now()
	for i := range 3 {
		if err := s.PutTrace(ctx, 1, fmt.Sprintf("t%d-1", i), []byte(fmt.Sprint(i)), now.Add(time.Duration(i)*time.Millisecond), time.Hour, 2); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.RecentTraces(ctx, 1, 50)
	if err != nil || len(got) != 2 || string(got[0]) != "2" || string(got[1]) != "1" {
		t.Fatalf("recent: %q %v", got, err)
	}
	if _, ok, _ := s.TraceInSet(ctx, 1, "t0-1"); ok {
		t.Fatal("evicted trace readable")
	}
	if _, ok, _ := s.TraceInSet(ctx, 2, "t2-1"); ok {
		t.Fatal("other blueprint readable")
	}
	if b, ok, err := s.TraceInSet(ctx, 1, "t2-1"); !ok || err != nil || string(b) != "2" {
		t.Fatalf("get: %q %v %v", b, ok, err)
	}
	mr.FastForward(2 * time.Hour)
	if got, _ := s.RecentTraces(ctx, 1, 50); len(got) != 0 {
		t.Fatalf("after ttl: %q", got)
	}
}

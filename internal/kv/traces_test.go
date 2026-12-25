package kv_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
)

func TestTraces(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	now := time.Now()
	for i := range 3 {
		if err := s.PutTrace(ctx, 1, fmt.Sprintf("t%d-1", i), []byte(strconv.Itoa(i)), now.Add(time.Duration(i)*time.Millisecond), time.Hour, 2); err != nil {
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

func TestDropTraces(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	now := time.Now()
	for i := range 3 {
		if err := s.PutTrace(ctx, 7, fmt.Sprintf("d%d-1", i), []byte("x"), now, time.Hour, 50); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutTrace(ctx, 8, "other-1", []byte("x"), now, time.Hour, 50); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetNX(ctx, kv.QuotaFailKey(7), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJSON(ctx, kv.GroupKVBusyMarkKey(7), []byte("{}"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJSON(ctx, kv.GroupKVBusyMarkKey(8), []byte("{}"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.DropTraces(ctx, 7); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{kv.TraceKey("d0-1"), kv.TraceKey("d1-1"), kv.TraceKey("d2-1"), kv.BlueprintTracesKey(7), kv.QuotaFailKey(7), kv.GroupKVBusyMarkKey(7)} {
		if mr.Exists(k) {
			t.Fatalf("%s left", k)
		}
	}
	if !mr.Exists(kv.TraceKey("other-1")) || !mr.Exists(kv.BlueprintTracesKey(8)) || !mr.Exists(kv.GroupKVBusyMarkKey(8)) {
		t.Fatal("other blueprint's traces dropped")
	}
	if err := s.DropTraces(ctx, 7); err != nil {
		t.Fatalf("second call: %v", err)
	}
}

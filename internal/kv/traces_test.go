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
		if err := s.PutTrace(ctx, 1, fmt.Sprintf("t%d-1", i), []byte(strconv.Itoa(i)), now.Add(time.Duration(i)*time.Millisecond), time.Hour, 2, false); err != nil {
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
		if err := s.PutTrace(ctx, 7, fmt.Sprintf("d%d-1", i), []byte("x"), now, time.Hour, 50, i == 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutTrace(ctx, 8, "other-1", []byte("x"), now, time.Hour, 50, false); err != nil {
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
	for _, k := range []string{kv.TraceKey("d0-1"), kv.TraceKey("d1-1"), kv.TraceKey("d2-1"), kv.BlueprintTracesKey(7), kv.BlueprintFailedTracesKey(7), kv.QuotaFailKey(7), kv.GroupKVBusyMarkKey(7)} {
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

func TestFailedTraceCounts(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	now := time.Now()
	put := func(bp int64, id string, at time.Time, failed bool) {
		t.Helper()
		if err := s.PutTrace(ctx, bp, id, []byte("x"), at, time.Hour, 3, failed); err != nil {
			t.Fatal(err)
		}
	}
	put(1, "f0-1", now, true)
	put(1, "d0-1", now.Add(time.Millisecond), false)
	put(1, "f1-1", now.Add(2*time.Millisecond), true)
	put(2, "d0-2", now, false)
	got, err := s.FailedTraceCounts(ctx, []int64{1, 2, 3}, now, time.Hour)
	if err != nil || got[1] != 2 || len(got) != 1 {
		t.Fatalf("counts: %v %v", got, err)
	}
	put(1, "d1-1", now.Add(3*time.Millisecond), false)
	if got, _ := s.FailedTraceCounts(ctx, []int64{1}, now, time.Hour); got[1] != 1 {
		t.Fatalf("after cap evicts the oldest failure: %v", got)
	}
	mr.FastForward(2 * time.Hour)
	if got, _ := s.FailedTraceCounts(ctx, []int64{1}, now.Add(2*time.Hour), time.Hour); len(got) != 0 {
		t.Fatalf("after ttl: %v", got)
	}
}

func TestClearTraces(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	now := time.Now()
	if err := s.PutTrace(ctx, 7, "c0-1", []byte("x"), now, time.Hour, 50, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetNX(ctx, kv.QuotaFailKey(7), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearTraces(ctx, 7); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{kv.TraceKey("c0-1"), kv.BlueprintTracesKey(7), kv.BlueprintFailedTracesKey(7)} {
		if mr.Exists(k) {
			t.Fatalf("%s left", k)
		}
	}
	if !mr.Exists(kv.QuotaFailKey(7)) {
		t.Fatal("quota mark dropped")
	}
}

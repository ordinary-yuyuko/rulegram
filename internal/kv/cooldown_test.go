package kv_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
)

func TestTakeCooldown(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	key := kv.GroupProbeKey(-100)
	if key != "mdm:grp:probe:-100" {
		t.Fatalf("key = %q", key)
	}
	ok, _, err := s.TakeCooldown(ctx, key, time.Minute)
	if err != nil || !ok {
		t.Fatalf("first take: ok=%v err=%v", ok, err)
	}
	mr.FastForward(20 * time.Second)
	ok, wait, err := s.TakeCooldown(ctx, key, time.Minute)
	if err != nil || ok || wait != 40*time.Second {
		t.Fatalf("second take: ok=%v wait=%v err=%v", ok, wait, err)
	}
	mr.FastForward(41 * time.Second)
	if ok, _, err := s.TakeCooldown(ctx, key, time.Minute); err != nil || !ok {
		t.Fatalf("after expiry: ok=%v err=%v", ok, err)
	}
}

func TestBackoff(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	key := kv.GroupBackoffKey(-200)
	if d, err := s.Remaining(ctx, key); err != nil || d != 0 {
		t.Fatalf("missing key: d=%v err=%v", d, err)
	}
	if err := s.SetBackoff(ctx, key, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBackoff(ctx, key, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.Remaining(ctx, key); d != 30*time.Second {
		t.Fatalf("backoff not overwritten: %v", d)
	}
	mr.FastForward(31 * time.Second)
	if d, _ := s.Remaining(ctx, key); d != 0 {
		t.Fatalf("after expiry: %v", d)
	}
	if kv.GroupManualKey(7) != "mdm:grp:manual:7" || kv.GroupBackoffKey(-1) != "mdm:grp:backoff:-1" {
		t.Fatal("key names")
	}
}

func TestTake(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	key := kv.GroupNoticeKey(-1)
	if ok, err := s.Take(ctx, key); err != nil || ok {
		t.Fatalf("Take unset = %v, %v", ok, err)
	}
	if err := s.SetBackoff(ctx, key, time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Take(ctx, key); err != nil || !ok {
		t.Fatalf("Take set = %v, %v", ok, err)
	}
	if ok, _ := s.Take(ctx, key); ok {
		t.Fatal("second Take succeeded")
	}
}

func TestLLMUpstreamKeys(t *testing.T) {
	if k := kv.LLMUpstreamTestKey('p', 3); k != "mdm:llm:test:p:3" {
		t.Fatalf("test key = %q", k)
	}
	if k := kv.LLMUpstreamTestKey('t', 4); k != "mdm:llm:test:t:4" {
		t.Fatalf("test key = %q", k)
	}
	if k := kv.LLMUpstreamTestKey('g', 5); k != "mdm:llm:test:g:5" {
		t.Fatalf("test key = %q", k)
	}
	if k := kv.ToolModeKey('p', 3, 7, "gpt-4o"); k != "mdm:llm:toolmode:p:3:7:gpt-4o" {
		t.Fatalf("toolmode key = %q", k)
	}
	if k := kv.ToolModeKey('g', 5, 0, "ns:model:v1"); k != "mdm:llm:toolmode:g:5:0:ns:model:v1" {
		t.Fatalf("toolmode key = %q", k)
	}
}

func TestExistsSetTTLDel(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	key := kv.ToolModeKey('p', 1, 2, "m")
	if ok, err := s.Exists(ctx, key); err != nil || ok {
		t.Fatalf("Exists unset = %v, %v", ok, err)
	}
	if err := s.SetTTL(ctx, key, time.Hour); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Exists(ctx, key); err != nil || !ok {
		t.Fatalf("Exists set = %v, %v", ok, err)
	}
	mr.FastForward(time.Hour + time.Second)
	if ok, err := s.Exists(ctx, key); err != nil || ok {
		t.Fatalf("Exists expired = %v, %v", ok, err)
	}
	if err := s.SetTTL(ctx, key, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.Del(ctx, key); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Exists(ctx, key); err != nil || ok {
		t.Fatalf("Exists deleted = %v, %v", ok, err)
	}
	if err := s.Del(ctx, key); err != nil {
		t.Fatalf("Del missing: %v", err)
	}
}

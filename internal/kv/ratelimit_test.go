package kv_test

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/kv"
)

func TestAllow(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	for i := 1; i <= 5; i++ {
		ok, _, err := s.Allow(ctx, "203.0.113.7", 5, time.Minute)
		if err != nil || !ok {
			t.Fatalf("request %d: ok=%v err=%v", i, ok, err)
		}
	}
	mr.FastForward(20 * time.Second)
	ok, retry, err := s.Allow(ctx, "203.0.113.7", 5, time.Minute)
	if err != nil || ok {
		t.Fatalf("6th: ok=%v err=%v", ok, err)
	}
	if retry != 40*time.Second {
		t.Fatalf("retry after %v", retry)
	}
	if ok, _, _ := s.Allow(ctx, "203.0.113.8", 5, time.Minute); !ok {
		t.Fatal("other ip limited")
	}
	mr.FastForward(41 * time.Second)
	if ok, _, err := s.Allow(ctx, "203.0.113.7", 5, time.Minute); err != nil || !ok {
		t.Fatalf("after window: ok=%v err=%v", ok, err)
	}
}

func TestAllowIPv6Slash64(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	a := clientinfo.Bucket(netip.MustParseAddr("2001:db8:1:2::1"))
	b := clientinfo.Bucket(netip.MustParseAddr("2001:db8:1:2:ffff::9"))
	c := clientinfo.Bucket(netip.MustParseAddr("2001:db8:1:3::1"))
	for i := 0; i < 5; i++ {
		bucket := a
		if i%2 == 1 {
			bucket = b
		}
		if ok, _, _ := s.Allow(ctx, bucket, 5, time.Minute); !ok {
			t.Fatalf("request %d limited", i)
		}
	}
	if ok, _, _ := s.Allow(ctx, b, 5, time.Minute); ok {
		t.Fatal("same /64 not shared")
	}
	if ok, _, _ := s.Allow(ctx, c, 5, time.Minute); !ok {
		t.Fatal("other /64 limited")
	}
}

func TestAllowKey(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	if kv.SendRateKey(42) != "mdm:rl:send:42" || kv.LoginRateKey("x") != "mdm:rl:login:x" {
		t.Fatalf("keys %q %q", kv.SendRateKey(42), kv.LoginRateKey("x"))
	}
	for i := 1; i <= 2; i++ {
		if ok, _, err := s.AllowKey(ctx, kv.SendRateKey(42), 2, time.Minute); err != nil || !ok {
			t.Fatalf("request %d: ok=%v err=%v", i, ok, err)
		}
	}
	mr.FastForward(15 * time.Second)
	ok, retry, err := s.AllowKey(ctx, kv.SendRateKey(42), 2, time.Minute)
	if err != nil || ok || retry != 45*time.Second {
		t.Fatalf("3rd: ok=%v retry=%v err=%v", ok, retry, err)
	}
	if ok, _, _ := s.AllowKey(ctx, kv.SendRateKey(43), 2, time.Minute); !ok {
		t.Fatal("other group limited")
	}
	if ok, _, _ := s.Allow(ctx, "42", 2, time.Minute); !ok {
		t.Fatal("login bucket shares send key")
	}
	if !mr.Exists("mdm:rl:login:42") || !mr.Exists("mdm:rl:send:42") {
		t.Fatalf("keys: %v", mr.Keys())
	}
}

func TestDryRateKey(t *testing.T) {
	if k := kv.DryRateKey(42); k != "mdm:rl:dry:42" {
		t.Fatalf("key %q", k)
	}
	ctx := context.Background()
	s, mr := newStore(t)
	for i := 1; i <= 3; i++ {
		if ok, _, err := s.AllowKey(ctx, kv.DryRateKey(42), 3, time.Minute); err != nil || !ok {
			t.Fatalf("request %d: ok=%v err=%v", i, ok, err)
		}
	}
	mr.FastForward(15 * time.Second)
	ok, retry, err := s.AllowKey(ctx, kv.DryRateKey(42), 3, time.Minute)
	if err != nil || ok || retry != 45*time.Second {
		t.Fatalf("4th: ok=%v retry=%v err=%v", ok, retry, err)
	}
	if ok, _, _ := s.AllowKey(ctx, kv.DryRateKey(43), 3, time.Minute); !ok {
		t.Fatal("other group limited")
	}
	if ok, _, _ := s.AllowKey(ctx, kv.SendRateKey(42), 3, time.Minute); !ok {
		t.Fatal("send key shares dry key")
	}
}

func TestGroupKVRateLimit(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	if kv.GroupKVWriteRateKey(5) != "mdm:rl:gkv:w:5" || kv.GroupKVReadRateKey(5) != "mdm:rl:gkv:r:5" {
		t.Fatal("keys")
	}
	for i := 1; i <= 30; i++ {
		if ok, _, err := s.AllowKey(ctx, kv.GroupKVWriteRateKey(5), 30, time.Minute); err != nil || !ok {
			t.Fatalf("write %d: %v %v", i, ok, err)
		}
	}
	mr.FastForward(15 * time.Second)
	ok, retry, err := s.AllowKey(ctx, kv.GroupKVWriteRateKey(5), 30, time.Minute)
	if err != nil || ok || retry != 45*time.Second {
		t.Fatalf("31st write: %v %v %v", ok, retry, err)
	}
	for i := 1; i <= 120; i++ {
		if ok, _, err := s.AllowKey(ctx, kv.GroupKVReadRateKey(5), 120, time.Minute); err != nil || !ok {
			t.Fatalf("read %d: %v %v", i, ok, err)
		}
	}
	ok, retry, err = s.AllowKey(ctx, kv.GroupKVReadRateKey(5), 120, time.Minute)
	if err != nil || ok || retry != time.Minute {
		t.Fatalf("121st read: %v %v %v", ok, retry, err)
	}
}

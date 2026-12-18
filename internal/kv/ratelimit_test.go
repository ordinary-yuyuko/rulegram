package kv_test

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/clientinfo"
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

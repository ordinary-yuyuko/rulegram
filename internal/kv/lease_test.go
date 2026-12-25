package kv_test

import (
	"context"
	"testing"
	"time"
)

const leaseKey = "mdm:bots:leader"

func TestLeaseAcquireExtendRelease(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	ok, err := s.SetNXValue(ctx, leaseKey, "a", 45*time.Second)
	if err != nil || !ok {
		t.Fatalf("first acquire = %v %v", ok, err)
	}
	if ok, _ := s.SetNXValue(ctx, leaseKey, "b", 45*time.Second); ok {
		t.Fatal("second holder acquired")
	}
	if v, _ := mr.Get(leaseKey); v != "a" {
		t.Fatalf("value = %q", v)
	}
	mr.FastForward(30 * time.Second)
	if ok, err := s.ExtendIfOwner(ctx, leaseKey, "a", 45*time.Second); err != nil || !ok {
		t.Fatalf("extend = %v %v", ok, err)
	}
	if ttl := mr.TTL(leaseKey); ttl != 45*time.Second {
		t.Errorf("ttl after extend = %v", ttl)
	}
	if ok, _ := s.ExtendIfOwner(ctx, leaseKey, "b", 45*time.Second); ok {
		t.Error("non-owner extended")
	}
	if ok, _ := s.ReleaseIfOwner(ctx, leaseKey, "b"); ok {
		t.Error("non-owner released")
	}
	if ok, err := s.ReleaseIfOwner(ctx, leaseKey, "a"); err != nil || !ok {
		t.Fatalf("release = %v %v", ok, err)
	}
	if mr.Exists(leaseKey) {
		t.Error("key still there")
	}
	if ok, _ := s.ReleaseIfOwner(ctx, leaseKey, "a"); ok {
		t.Error("released twice")
	}
}

func TestLeaseTakenOverByOther(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	_, _ = s.SetNXValue(ctx, leaseKey, "a", 45*time.Second)
	mr.FastForward(46 * time.Second)
	if ok, _ := s.ExtendIfOwner(ctx, leaseKey, "a", 45*time.Second); ok {
		t.Fatal("expired lease extended back to life")
	}
	if mr.Exists(leaseKey) {
		t.Fatal("extend recreated the key")
	}
	if ok, _ := s.SetNXValue(ctx, leaseKey, "b", 45*time.Second); !ok {
		t.Fatal("b could not take the expired lease")
	}
	if ok, _ := s.ExtendIfOwner(ctx, leaseKey, "a", 45*time.Second); ok {
		t.Error("old holder extended b's lease")
	}
	if ok, _ := s.ReleaseIfOwner(ctx, leaseKey, "a"); ok {
		t.Error("old holder released b's lease")
	}
	if v, _ := mr.Get(leaseKey); v != "b" {
		t.Errorf("value = %q", v)
	}
}

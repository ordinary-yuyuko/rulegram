package kv_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
)

func TestBotsChangedPubSub(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if kv.BotsChangedChannel != "mdm:bots:changed" {
		t.Fatalf("channel = %q", kv.BotsChangedChannel)
	}
	sub, err := s.Subscribe(ctx, kv.BotsChangedChannel)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, kv.BotsChangedChannel); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sub.C:
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}
	if err := sub.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := <-sub.C; ok {
		t.Fatal("channel open after Close")
	}
}

func TestUserBotKeys(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	if k := kv.BotRegRateKey(42); k != "mdm:rl:botreg:42" {
		t.Fatalf("reg rate key = %q", k)
	}
	if k := kv.UserBotDMKey(7001, 42); k != "mdm:ubot:dm:7001:42" {
		t.Fatalf("dm key = %q", k)
	}
	if k := kv.BotLastKey(7001); k != "mdm:bots:last:7001" {
		t.Fatalf("last key = %q", k)
	}

	for i, want := range []bool{true, true, false} {
		ok, _, err := s.AllowKey(ctx, kv.BotRegRateKey(42), 2, time.Minute)
		if err != nil || ok != want {
			t.Fatalf("attempt %d: ok=%v err=%v", i, ok, err)
		}
	}

	at := time.Date(2026, 12, 23, 10, 0, 0, 123000000, time.UTC)
	if err := s.SetBotLast(ctx, 7001, at); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL(kv.BotLastKey(7001)); ttl != 30*24*time.Hour {
		t.Fatalf("last ttl = %v", ttl)
	}
	got, err := s.BotLast(ctx, []int64{7001, 7002})
	if err != nil || len(got) != 1 || !got[7001].Equal(at) {
		t.Fatalf("last = %v, %v", got, err)
	}
	if got, err := s.BotLast(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty last = %v, %v", got, err)
	}
}

func TestGetStringAndRetryKey(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	if kv.UserBotRetryKey(7001) != "mdm:ubot:retry:7001" || kv.BotLeaderKey != "mdm:bots:leader" {
		t.Fatal("keys")
	}
	if _, ok, err := s.GetString(ctx, kv.BotLeaderKey); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	_ = mr.Set(kv.BotLeaderKey, "v")
	if v, ok, err := s.GetString(ctx, kv.BotLeaderKey); !ok || err != nil || v != "v" {
		t.Fatalf("get: %q %v %v", v, ok, err)
	}
}

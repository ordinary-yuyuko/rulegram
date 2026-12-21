package kv_test

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
)

func TestPipelineKeys(t *testing.T) {
	cases := []struct{ got, want string }{
		{kv.TaskKey("t1"), "rg:task:t1"},
		{kv.SeenMsgKey(5, 42, 0), "rg:seen:msg:5:42:0"},
		{kv.SeenMsgKey(5, 42, 1700000000), "rg:seen:msg:5:42:1700000000"},
		{kv.SeenJoinKey(5, 777, 1700000000), "rg:seen:join:5:777:1700000000"},
		{kv.SeenJoinRequestKey(5, 201, 1797650000), "rg:seen:jr:5:201:1797650000"},
		{kv.TraceKey("t1-9"), "rg:trace:t1-9"},
		{kv.BlueprintTracesKey(9), "rg:bp:traces:9"},
		{kv.ProfileGenKey("sender"), "rg:prof:gen:sender"},
		{kv.ProfileKey(3, "sender", "123"), "rg:prof:3:sender:123"},
		{kv.QuotaFailKey(9), "rg:bp:quota:9"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("key = %q, want %q", c.got, c.want)
		}
	}
}

func TestSetNX(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	key := kv.SeenMsgKey(1, 2, 0)
	if ok, err := s.SetNX(ctx, key, time.Hour); err != nil || !ok {
		t.Fatalf("first: ok=%v err=%v", ok, err)
	}
	if ok, err := s.SetNX(ctx, key, time.Hour); err != nil || ok {
		t.Fatalf("second: ok=%v err=%v", ok, err)
	}
	mr.FastForward(time.Hour + time.Second)
	if ok, err := s.SetNX(ctx, key, time.Hour); err != nil || !ok {
		t.Fatalf("after expiry: ok=%v err=%v", ok, err)
	}
}

func TestSetJSONGetBytes(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	key := kv.TaskKey("t1")
	if b, ok, err := s.GetBytes(ctx, key); err != nil || ok || b != nil {
		t.Fatalf("missing: b=%q ok=%v err=%v", b, ok, err)
	}
	if err := s.SetJSON(ctx, key, []byte(`{"a":1}`), time.Minute); err != nil {
		t.Fatal(err)
	}
	b, ok, err := s.GetBytes(ctx, key)
	if err != nil || !ok || string(b) != `{"a":1}` {
		t.Fatalf("get: b=%q ok=%v err=%v", b, ok, err)
	}
	mr.FastForward(time.Minute + time.Second)
	if _, ok, err := s.GetBytes(ctx, key); err != nil || ok {
		t.Fatalf("after expiry: ok=%v err=%v", ok, err)
	}
}

func TestGetMany(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if err := s.SetJSON(ctx, "a", []byte("1"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJSON(ctx, "c", []byte("3"), time.Minute); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetMany(ctx, []string{"a", "b", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || string(got[0]) != "1" || got[1] != nil || string(got[2]) != "3" {
		t.Fatalf("got %q", got)
	}
	if got, err := s.GetMany(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty: %q %v", got, err)
	}
}

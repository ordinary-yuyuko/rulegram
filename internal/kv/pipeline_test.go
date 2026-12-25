package kv_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
)

func TestPipelineKeys(t *testing.T) {
	cases := []struct{ got, want string }{
		{kv.TaskKey("t1"), "mdm:task:t1"},
		{kv.SeenMsgKey(5, 7001, 42, 0), "mdm:seen:msg:5:7001:42:0"},
		{kv.SeenMsgKey(5, 7001, 42, 1700000000), "mdm:seen:msg:5:7001:42:1700000000"},
		{kv.SeenJoinKey(5, 777, 1700000000), "mdm:seen:join:5:777:1700000000"},
		{kv.SeenJoinRequestKey(5, 201, 1797650000), "mdm:seen:jr:5:201:1797650000"},
		{kv.TraceKey("t1-9"), "mdm:trace:t1-9"},
		{kv.BlueprintTracesKey(9), "mdm:bp:traces:9"},
		{kv.ProfileGenKey("sender"), "mdm:prof:gen:sender"},
		{kv.ProfileKey(3, "sender", 7001, "123"), "mdm:prof:3:sender:7001:123"},
		{kv.ProfileKey(3, "personal_channel", 7001, "123"), "mdm:prof:3:personal_channel:7001:123"},
		{kv.ProfileKey(3, "reference", 0, "@name"), "mdm:prof:3:reference:@name"},
		{kv.ProfileKey(3, "public_page", 0, "https://t.me/x"), "mdm:prof:3:public_page:https://t.me/x"},
		{kv.QuotaFailKey(9), "mdm:bp:quota:9"},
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
	key := kv.SeenMsgKey(1, 7, 2, 0)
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

func TestGroupKVBusyKeys(t *testing.T) {
	if got := kv.GroupKVBusyMarkKey(9); got != "mdm:bp:kvbusy:9" {
		t.Errorf("mark key %q", got)
	}
	if got := kv.GroupKVBusyKey(5, time.Unix(3600*500000+1799, 0)); got != "mdm:gkv:busy:5:500000" {
		t.Errorf("count key %q", got)
	}
}

func TestGroupKVBusyCounts(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	now := time.Unix(3600*500000+1200, 0)
	for range 3 {
		if err := s.AddGroupKVBusy(ctx, 1, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddGroupKVBusy(ctx, 1, now.Add(-23*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := s.AddGroupKVBusy(ctx, 1, now.Add(-25*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddGroupKVBusy(ctx, 2, now); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL(kv.GroupKVBusyKey(1, now)); ttl != 25*time.Hour {
		t.Fatalf("ttl %v", ttl)
	}
	got, err := s.GroupKVBusyCounts(ctx, []int64{1, 2, 3}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got[1] != 4 || got[2] != 1 || got[3] != 0 {
		t.Fatalf("counts %v", got)
	}
	empty, err := s.GroupKVBusyCounts(ctx, nil, now)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty: %v %v", empty, err)
	}
}

func TestGroupKVBusyMark(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	for _, body := range []string{`{"node_id":"a"}`, `{"node_id":"b"}`} {
		if err := s.SetJSON(ctx, kv.GroupKVBusyMarkKey(7), []byte(body), 24*time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	b, ok, err := s.GetBytes(ctx, kv.GroupKVBusyMarkKey(7))
	if err != nil || !ok || string(b) != `{"node_id":"b"}` {
		t.Fatalf("read: %q %v %v", b, ok, err)
	}
	mr.FastForward(24 * time.Hour)
	if _, ok, err := s.GetBytes(ctx, kv.GroupKVBusyMarkKey(7)); ok || err != nil {
		t.Fatalf("after 24h: %v %v", ok, err)
	}
}

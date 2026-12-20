package records_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func traceSvc(t *testing.T) (*records.Service, *miniredis.Miniredis, *time.Time) {
	t.Helper()
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	now := time.Now()
	return records.New(records.Options{KV: kv.NewStore(c), Clock: func() time.Time { return now }}), mr, &now
}

func failedTrace(id string, bp int64) records.Trace {
	tr := msgTrace(material.Chat{ID: -1, Type: "group"}, "x")
	tr.ID, tr.BlueprintID, tr.Outcome = id, bp, records.OutcomeFailed
	return tr
}

func TestTracesCapAndRead(t *testing.T) {
	s, _, now := traceSvc(t)
	ctx := context.Background()
	for i := range 51 {
		*now = now.Add(time.Millisecond)
		if err := s.WriteTrace(ctx, failedTrace(fmt.Sprintf("t%d-7", i), 7), records.KeptForFailed); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListTraces(ctx, 7)
	if err != nil || len(list) != 50 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	if list[0].ID != "t50-7" || list[49].ID != "t1-7" {
		t.Fatalf("order: %s %s", list[0].ID, list[49].ID)
	}
	l := list[0]
	if l.KeptFor != records.KeptForFailed || l.Outcome != records.OutcomeFailed || l.FailedNode == nil || *l.FailedNode != "k2" || l.Error.Reason != "timeout" || !l.Recorded {
		t.Fatalf("summary: %+v", l)
	}
	if _, err := s.GetTrace(ctx, 7, "t0-7"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("evicted: %v", err)
	}
	got, err := s.GetTrace(ctx, 7, "t50-7")
	if err != nil || got.KeptFor != records.KeptForFailed || len(got.Steps) != 5 {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetTrace(ctx, 8, "t50-7"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other blueprint: %v", err)
	}
}

func TestTracesEmptyRecords(t *testing.T) {
	s, _, _ := traceSvc(t)
	ctx := context.Background()
	tr := failedTrace("e-3", 3)
	tr.Records = nil
	if err := s.WriteTrace(ctx, tr, records.KeptForDebug); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListTraces(ctx, 3)
	if err != nil || len(list) != 1 || list[0].Recorded {
		t.Fatalf("list: %+v %v", list, err)
	}
	got, err := s.GetTrace(ctx, 3, "e-3")
	if err != nil || got.Records == nil || len(got.Records) != 0 {
		t.Fatalf("get: %+v %v", got, err)
	}
}

func TestTracesExpire(t *testing.T) {
	s, mr, _ := traceSvc(t)
	ctx := context.Background()
	if err := s.WriteTrace(ctx, failedTrace("a-1", 1), records.KeptForDebug); err != nil {
		t.Fatal(err)
	}
	mr.FastForward(24 * time.Hour)
	if list, err := s.ListTraces(ctx, 1); err != nil || len(list) != 0 {
		t.Fatalf("list: %v %v", list, err)
	}
	if _, err := s.GetTrace(ctx, 1, "a-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
}

func TestTracesWriteFailure(t *testing.T) {
	s, mr, _ := traceSvc(t)
	mr.Close()
	if err := s.WriteTrace(context.Background(), failedTrace("a-1", 1), records.KeptForFailed); err == nil {
		t.Fatal("want error")
	}
}

func TestFactsKeysPerEvent(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		f    records.Facts
		want string
	}{
		{records.Facts{SenderIsAdmin: &no, SenderIsBot: &yes, AutomaticForward: &no}, `{"sender_is_admin":false,"sender_is_bot":true,"automatic_forward":false}`},
		{records.Facts{MemberIsBot: &no, AddedByAdmin: &yes}, `{"member_is_bot":false,"added_by_admin":true}`},
	} {
		b, err := json.Marshal(c.f)
		if err != nil || string(b) != c.want {
			t.Fatalf("facts = %s, %v; want %s", b, err, c.want)
		}
	}
}

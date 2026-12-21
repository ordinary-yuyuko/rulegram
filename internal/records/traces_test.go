package records_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	list, _, err := s.ListTraces(ctx, 7, "", 0, 50)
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
	if page, total, err := s.ListTraces(ctx, 7, "", 48, 10); err != nil || total != 50 || len(page) != 2 || page[0].ID != "t2-7" || page[1].ID != "t1-7" {
		t.Fatalf("page: %d %+v %v", total, page, err)
	}
	if page, total, err := s.ListTraces(ctx, 7, "", 50, 10); err != nil || total != 50 || page == nil || len(page) != 0 {
		t.Fatalf("past the end: %d %+v %v", total, page, err)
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

func TestTracesNotRecorded(t *testing.T) {
	s, _, _ := traceSvc(t)
	ctx := context.Background()
	tr := failedTrace("e-3", 3)
	tr.Recorded = nil
	if err := s.WriteTrace(ctx, tr, records.KeptForDebug); err != nil {
		t.Fatal(err)
	}
	list, _, err := s.ListTraces(ctx, 3, "", 0, 50)
	if err != nil || len(list) != 1 || list[0].Recorded || list[0].Event != material.EventMessage {
		t.Fatalf("list: %+v %v", list, err)
	}
	got, err := s.GetTrace(ctx, 3, "e-3")
	if err != nil || got.Recorded != nil || len(got.Labels) != 2 {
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
	if list, _, err := s.ListTraces(ctx, 1, "", 0, 50); err != nil || len(list) != 0 {
		t.Fatalf("list: %v %v", list, err)
	}
	if _, err := s.GetTrace(ctx, 1, "a-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
}

func TestTracesTotalSkipsExpired(t *testing.T) {
	s, mr, now := traceSvc(t)
	ctx := context.Background()
	if err := s.WriteTrace(ctx, failedTrace("a-1", 1), records.KeptForDebug); err != nil {
		t.Fatal(err)
	}
	mr.FastForward(23 * time.Hour)
	*now = now.Add(23 * time.Hour)
	if err := s.WriteTrace(ctx, failedTrace("b-1", 1), records.KeptForDebug); err != nil {
		t.Fatal(err)
	}
	mr.FastForward(2 * time.Hour)
	list, total, err := s.ListTraces(ctx, 1, "", 0, 50)
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != "b-1" {
		t.Fatalf("list: %d %+v %v", total, list, err)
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

func TestTracesV2Skipped(t *testing.T) {
	_, mr, _ := traceSvc(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	st := kv.NewStore(c)
	now := time.Now()
	s := records.New(records.Options{KV: st, Clock: func() time.Time { return now }})
	ctx := context.Background()
	stored := `{"v":2,"id":"old-9","blueprint_id":9,"started_at":"2026-12-01T00:00:00Z","outcome":"ended","records":[{"node_id":"r","label":"ad"}],"kept_for":"debug","steps":[]}`
	if err := st.PutTrace(ctx, 9, "old-9", []byte(stored), now, time.Hour, 50); err != nil {
		t.Fatal(err)
	}
	list, _, err := s.ListTraces(ctx, 9, "", 0, 50)
	if err != nil || len(list) != 0 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err := s.GetTrace(ctx, 9, "old-9"); err == nil {
		t.Fatal("v2 trace decoded")
	}
}

func TestTracesTopLevelError(t *testing.T) {
	s, _, now := traceSvc(t)
	ctx := context.Background()
	rw := &records.StepError{Category: "internal", Reason: "record_write"}
	top := failedTrace("w-4", 4)
	top.Steps = append(top.Steps[:2], top.Steps[3:]...)
	top.Error = rw
	both := failedTrace("b-4", 4)
	both.Error = rw
	for _, tr := range []records.Trace{top, both} {
		*now = now.Add(time.Millisecond)
		if err := s.WriteTrace(ctx, tr, records.KeptForFailed); err != nil {
			t.Fatal(err)
		}
	}
	list, _, err := s.ListTraces(ctx, 4, "", 0, 50)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if l := list[1]; l.ID != "w-4" || l.FailedNode != nil || l.Error == nil || *l.Error != *rw || !l.Recorded {
		t.Fatalf("top level: %+v", l)
	}
	if l := list[0]; l.FailedNode == nil || *l.FailedNode != "k2" || l.Error.Reason != "timeout" {
		t.Fatalf("step wins: %+v", l)
	}
}

func TestTracesFilterByEvent(t *testing.T) {
	s, _, now := traceSvc(t)
	ctx := context.Background()
	for i := range 6 {
		*now = now.Add(time.Millisecond)
		tr := failedTrace(fmt.Sprintf("t%d", i), 2)
		if i%3 == 0 {
			tr.Event = "member_join"
		}
		if err := s.WriteTrace(ctx, tr, records.KeptForFailed); err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := s.ListTraces(ctx, 2, "member_join", 0, 1)
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != "t3" {
		t.Fatalf("first page: %d %+v %v", total, page, err)
	}
	page, total, err = s.ListTraces(ctx, 2, "member_join", 1, 1)
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != "t0" {
		t.Fatalf("second page: %d %+v %v", total, page, err)
	}
	if page, total, err := s.ListTraces(ctx, 2, "message", 0, 50); err != nil || total != 4 || len(page) != 4 || page[0].Event != "message" {
		t.Fatalf("message: %d %+v %v", total, page, err)
	}
	if _, total, err := s.ListTraces(ctx, 2, "", 0, 50); err != nil || total != 6 {
		t.Fatalf("all: %d %v", total, err)
	}
}

func TestTracesExpiredAndQueued(t *testing.T) {
	s, _, now := traceSvc(t)
	ctx := context.Background()
	ex := msgTrace(material.Chat{ID: -1, Type: "group"}, "x")
	ex.ID, ex.BlueprintID, ex.Outcome, ex.Steps, ex.Recorded = "e-9", 9, records.OutcomeExpired, []records.Step{}, nil
	ex.QueuedMS = ptr(int64(90000))
	plain := failedTrace("p-9", 9)
	*now = now.Add(time.Millisecond)
	if err := s.WriteTrace(ctx, plain, records.KeptForFailed); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Millisecond)
	if err := s.WriteTrace(ctx, ex, records.KeptForExpired); err != nil {
		t.Fatal(err)
	}
	list, _, err := s.ListTraces(ctx, 9, "", 0, 50)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if l := list[0]; l.ID != "e-9" || l.Outcome != "expired" || l.KeptFor != "expired" || l.QueuedMS == nil || *l.QueuedMS != 90000 || l.FailedNode != nil || l.Error != nil {
		t.Fatalf("expired: %+v", l)
	}
	if list[1].QueuedMS != nil {
		t.Fatalf("plain: %+v", list[1])
	}
	got, err := s.GetTrace(ctx, 9, "e-9")
	if err != nil || got.Outcome != "expired" || got.KeptFor != "expired" || *got.QueuedMS != 90000 || len(got.Steps) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	b, _ := json.Marshal(list[1])
	if strings.Contains(string(b), "queued_ms") {
		t.Fatalf("%s", b)
	}
}

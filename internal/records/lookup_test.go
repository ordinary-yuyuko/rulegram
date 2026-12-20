package records_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func TestSplitTraceID(t *testing.T) {
	for _, c := range []struct {
		in   string
		task string
		bp   int64
		ok   bool
	}{
		{"t1-5", "t1", 5, true},
		{"msg-100-42-7", "msg-100-42", 7, true},
		{"abc", "", 0, false},
		{"-5", "", 0, false},
		{"t1-x", "", 0, false},
		{"t1-", "", 0, false},
	} {
		task, bp, ok := records.SplitTraceID(c.in)
		if task != c.task || bp != c.bp || ok != c.ok {
			t.Errorf("%q: %q %d %v", c.in, task, bp, ok)
		}
	}
}

func TestFindByTrace(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	var gs [2]store.Group
	for i := range gs {
		gs[i] = store.Group{ChatID: -1001234567890 - int64(i), Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
		if err := db.Create(&gs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	g := gs[0]
	v := store.BlueprintVersion{BlueprintID: 5, GroupID: g.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	svc := records.New(records.Options{DB: db})
	tr := msgTrace(material.Chat{ID: g.ChatID, Type: "supergroup"}, "hello")
	tr.GroupID, tr.BlueprintID, tr.BlueprintName, tr.VersionID, tr.Version = g.ID, 5, "bp", v.ID, 1
	for i := 0; i < 2; i++ {
		if err := svc.WriteRecord(ctx, tr); err != nil {
			t.Fatal(err)
		}
	}
	items, _, err := svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("list %+v %v", items, err)
	}
	if id, err := svc.FindByTrace(ctx, g.ID, "t1-5"); err != nil || id != items[0].ID {
		t.Fatalf("found %d %v, want %d", id, err, items[0].ID)
	}
	for _, c := range []struct {
		group int64
		trace string
	}{{g.ID, "t1-6"}, {g.ID, "t2-5"}, {g.ID, "abc"}, {gs[1].ID, "t1-5"}} {
		if _, err := svc.FindByTrace(ctx, c.group, c.trace); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%d %q: %v", c.group, c.trace, err)
		}
	}
}

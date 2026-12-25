package actions_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestList(t *testing.T) {
	ctx := context.Background()
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	v := store.BlueprintVersion{BlueprintID: 7, GroupID: e.g.ID, Version: 3, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := e.db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	rec := store.ExecutionRecord{CreatedAt: time.Now().UTC(), GroupID: e.g.ID, BlueprintID: 7, BlueprintName: "bp", VersionID: v.ID,
		Event: "message", Trigger: "auto", TaskID: "task-1", Summary: "{}", Trace: "{}"}
	if err := store.InsertRecord(ctx, e.db, &rec); err != nil {
		t.Fatal(err)
	}
	user := &actions.Target{ID: 201, Name: "张三"}
	e.svc.Do(ctx, actions.Request{Action: actions.ActionMute, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Target: user, Seconds: 0})
	other := bpSource
	other.BlueprintID = 8
	e.svc.Do(ctx, actions.Request{Action: actions.ActionDeleteMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: other, MessageID: 55})
	noTask := bpSource
	noTask.TaskID = "task-2"
	e.svc.Do(ctx, actions.Request{Action: actions.ActionKick, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: noTask, Target: user})
	e.svc.Do(ctx, actions.Request{Action: actions.ActionDeleteServiceMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch,
		Source: actions.Source{Kind: store.ActionSourceGroupSetting, ServiceKind: "join"}, MessageID: 9})

	if err := e.db.Where("id = ?", 7).Delete(&store.Blueprint{}).Error; err != nil {
		t.Fatal(err)
	}

	var n atomic.Int32
	count := func(db *gorm.DB) {
		if strings.Contains(db.Statement.SQL.String(), "execution_records") {
			n.Add(1)
		}
	}
	if err := e.db.Callback().Query().After("gorm:query").Register("count_records", count); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Callback().Row().After("gorm:row").Register("count_records_row", count); err != nil {
		t.Fatal(err)
	}
	items, total, err := e.svc.List(ctx, e.g.ID, actions.LogFilter{}, 0, 50)
	if err != nil || total != 4 || len(items) != 4 {
		t.Fatalf("%d %+v %v", total, items, err)
	}
	if n.Load() != 1 {
		t.Fatalf("execution_records queries = %d", n.Load())
	}
	gsRow, kick, del, mute := items[0], items[1], items[2], items[3]
	if mute.RecordID == nil || *mute.RecordID != rec.ID || *mute.BlueprintName != "bp" || *mute.Version != 3 ||
		mute.Seconds == nil || *mute.Seconds != 0 || mute.Target == nil || mute.Target.ID != 201 || mute.Target.Name != "张三" {
		t.Fatalf("mute: %+v", mute)
	}
	if del.RecordID != nil || del.Target != nil || del.MessageID == nil || *del.MessageID != 55 || del.Seconds != nil {
		t.Fatalf("delete: %+v", del)
	}
	if kick.RecordID != nil {
		t.Fatalf("kick: %+v", kick)
	}
	if gsRow.Source != store.ActionSourceGroupSetting || gsRow.ServiceKind == nil || *gsRow.ServiceKind != "join" || gsRow.BlueprintID != nil || gsRow.RecordID != nil {
		t.Fatalf("group setting: %+v", gsRow)
	}

	n.Store(0)
	items, total, _ = e.svc.List(ctx, e.g.ID, actions.LogFilter{Action: actions.ActionKick}, 0, 50)
	if total != 1 || len(items) != 1 || n.Load() != 1 {
		t.Fatalf("filtered %d %d queries %d", total, len(items), n.Load())
	}
}

func TestPermissionFailures(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := now
	e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.Clock = func() time.Time { return clock } })
	e.tg.err = badRequest("Bad Request: message can't be deleted")
	req := actions.Request{Action: actions.ActionDeleteMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, MessageID: 1}
	clock = now.Add(-25 * time.Hour)
	e.svc.Do(ctx, req)
	clock = now.Add(-2 * time.Hour)
	e.svc.Do(ctx, req)
	renamed := req
	renamed.Source.BlueprintName = "广告"
	clock = now.Add(-time.Hour)
	e.svc.Do(ctx, renamed)
	clock = now
	fs, err := e.svc.PermissionFailures(ctx, e.g.ID)
	if err != nil || len(fs) != 1 {
		t.Fatalf("%+v %v", fs, err)
	}
	if f := fs[0]; f.Count != 2 || *f.BlueprintName != "广告" || !f.LastAt.Equal(now.Add(-time.Hour)) || f.Reason == "" {
		t.Fatalf("%+v", f)
	}
	clock = now.Add(48 * time.Hour)
	if fs, err := e.svc.PermissionFailures(ctx, e.g.ID); err != nil || fs == nil || len(fs) != 0 {
		t.Fatalf("%+v %v", fs, err)
	}
}

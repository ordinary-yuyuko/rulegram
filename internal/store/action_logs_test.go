package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func TestInsertActionLog(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	g := store.Group{ChatID: -100, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	bpID, ver, msg, tg := int64(7), 3, int64(55), int64(201)
	want := store.ActionLog{
		CreatedAt: now, GroupID: g.ID, Source: store.ActionSourceBlueprint,
		BlueprintID: &bpID, BlueprintName: ptr("bp"), Version: &ver, NodeID: ptr("n1"), NodeName: ptr("mute"),
		TaskID: ptr("task-1"), Action: "mute", TargetTgID: &tg, TargetName: ptr("张三"), TgMessageID: &msg,
		Result: store.ActionResultFailed, Reason: ptr("no_right"), Permission: true, Detail: `{"seconds":60}`,
	}
	in := want
	if err := store.InsertActionLog(ctx, db, &in); err != nil {
		t.Fatal(err)
	}
	var got store.ActionLog
	if err := db.First(&got, in.ID).Error; err != nil {
		t.Fatal(err)
	}
	want.ID = in.ID
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("created_at %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	got.CreatedAt, want.CreatedAt = now, now
	if *got.BlueprintID != *want.BlueprintID || *got.BlueprintName != *want.BlueprintName || *got.Version != *want.Version ||
		*got.NodeID != *want.NodeID || *got.NodeName != *want.NodeName || *got.TaskID != *want.TaskID ||
		got.Action != want.Action || *got.TargetTgID != *want.TargetTgID || *got.TargetName != *want.TargetName ||
		*got.TgMessageID != *want.TgMessageID || got.Result != want.Result || *got.Reason != *want.Reason ||
		got.Permission != want.Permission || got.Detail != want.Detail || got.Source != want.Source || got.GroupID != want.GroupID {
		t.Fatalf("got %+v", got)
	}

	min := store.ActionLog{GroupID: g.ID, Source: store.ActionSourceGroupSetting, Action: "delete_service_message", Result: store.ActionResultOK}
	if err := store.InsertActionLog(ctx, db, &min); err != nil {
		t.Fatal(err)
	}
	var got2 store.ActionLog
	if err := db.First(&got2, min.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got2.Detail != "{}" || got2.BlueprintID != nil || got2.Reason != nil || got2.CreatedAt.IsZero() {
		t.Fatalf("got %+v", got2)
	}

	if err := db.Delete(&g).Error; err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&store.ActionLog{}).Count(&n)
	if n != 0 {
		t.Fatalf("action_logs after group delete = %d", n)
	}
}

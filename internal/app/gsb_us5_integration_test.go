//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/actions"
	"github.com/madousho-ai/rulegram/internal/intake"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/material"
	"github.com/madousho-ai/rulegram/internal/queue"
)

func TestGSBUS5TasksWithoutBotDropped(t *testing.T) {
	const chat = int64(-1005501)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))

	e.push(models.Message{ID: 99001, Text: "hello"})
	e.WaitRecords(t, e.gid, 1, waitTimeout)
	gsbSettle(t, e.AppEnv)

	ctx := context.Background()
	st := intake.Staged{
		Snapshot: material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: chat, Type: "supergroup"},
			Message: &material.Message{ID: 99002, Date: int(time.Now().Unix()), Text: "old task", From: &material.Person{ID: plMemberID, Name: "Dee"}}},
		AcceptedAt: time.Now().UTC(),
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	const taskID = "gsbus5oldtask00000000000000000001"
	if err := kv.NewStore(e.Valkey).SetJSON(ctx, kv.TaskKey(taskID), raw, time.Hour); err != nil {
		t.Fatal(err)
	}
	q := queue.NewClient(e.Valkey, time.Minute, 0)
	ev, _ := json.Marshal(map[string]any{"task_id": taskID, "group_id": e.gid, "trigger": "auto"})
	if err := q.Enqueue(ctx, queue.Task{ID: taskID, Type: queue.TaskTypeEvent, Payload: ev}); err != nil {
		t.Fatal(err)
	}
	del, _ := json.Marshal(map[string]any{"group_id": e.gid, "message_id": 99001, "action": actions.ActionDeleteSentMessage})
	if err := q.Enqueue(ctx, queue.Task{ID: "del-old-99001", Type: queue.TaskTypeDelete, Payload: del}); err != nil {
		t.Fatal(err)
	}
	gsbSettle(t, e.AppEnv)

	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 1 {
		t.Fatalf("records = %d, want only the live one", len(rs))
	}
	if calls := e.TG.Calls("deleteMessage"); len(calls) != 0 {
		t.Fatalf("deleteMessage calls %+v", calls)
	}
	if ls := gsbActionLogs(t, e.AppEnv, chat); len(ls) != 0 {
		t.Fatalf("action logs %+v", ls)
	}
	if n, err := e.Valkey.Exists(ctx, kv.TaskKey(taskID)).Result(); err != nil || n != 0 {
		t.Fatalf("staging of the dropped task kept: %d %v", n, err)
	}
}

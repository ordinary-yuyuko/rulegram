//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/actions"
	"github.com/madousho-ai/rulegram/internal/bot"
	"github.com/madousho-ai/rulegram/internal/botmsg"
	"github.com/madousho-ai/rulegram/internal/intake"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/material"
	"github.com/madousho-ai/rulegram/internal/queue"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil"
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

func (e *ubE2E) servedBy(t *testing.T, reg, chat, botID int64) (*http.Client, *store.Group, string) {
	t.Helper()
	regc := browserFor(t, e.AppEnv, reg)
	g := gsbJoin(t, e.AppEnv, chat, reg)
	tok := e.register(t, reg, botID)
	e.join(tok, chat, reg)
	eventually(t, "grant", func() bool {
		gr, err := store.GetUserBotGrant(context.Background(), e.DB, botID, g.ID)
		return err == nil && gr.Allowed
	})
	e.bind(t, g.ID, botID)
	e.waitServing(t, regc, g.ID, true, "")
	return regc, g, tok
}

func TestGSBUS5TokenReplaced(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const reg, chat = int64(2801), int64(-1002801)
	regc, g, old := e.servedBy(t, reg, chat, 7801)
	rev := e.bot(t, 7801).TokenRev

	tok := e.newBot(7801, "new")
	if r := e.forward(t, reg, tok); r != ubText(botmsg.KindRegTokenReplaced, map[string]string{"username": ubName(7801)}) {
		t.Fatalf("replace: %q", r)
	}
	e.TG.WaitForToken(tok, "getUpdates", 1, waitTimeout)
	eventually(t, "old token stopped", func() bool { return e.TG.ActivePolls(old) == 0 })
	if b := e.bot(t, 7801); b.TokenRev != rev+1 {
		t.Fatalf("token_rev %d, want %d", b.TokenRev, rev+1)
	}
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindUser || row.ServiceBotID == nil || *row.ServiceBotID != 7801 {
		t.Fatalf("binding lost: %+v", row)
	}
	if gr := e.grant(t, 7801, g.ID); !gr.Allowed {
		t.Fatal("grant lost")
	}
	n := len(e.TG.CallsFor(old, "getUpdates"))
	gsbSettle(t, e.AppEnv)
	if m := len(e.TG.CallsFor(old, "getUpdates")); m != n || e.TG.MaxActivePolls(tok) != 1 {
		t.Fatalf("old token polls %d → %d, new max %d", n, m, e.TG.MaxActivePolls(tok))
	}
	e.waitServing(t, regc, g.ID, true, "")
}

func TestGSBUS5TokenRevoked(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const reg, chat = int64(2901), int64(-1002901)
	regc, g, tok := e.servedBy(t, reg, chat, 7901)
	dms := len(e.TG.Sent(reg))

	e.TG.FailToken(tok, "getUpdates", 1, http.StatusUnauthorized)
	e.TG.PushPrivateTo(tok, 3999, "", "wake the long poll")
	eventually(t, "token invalid", func() bool { return e.bot(t, 7901).TokenState == store.UserBotTokenInvalid })
	eventually(t, "polling stopped", func() bool { return e.TG.ActivePolls(tok) == 0 })
	n := len(e.TG.CallsFor(tok, "getUpdates"))
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindUser || row.ServiceBotID == nil || *row.ServiceBotID != 7901 {
		t.Fatalf("binding changed: %+v", row)
	}
	e.waitServing(t, regc, g.ID, false, "token_invalid")
	e.replyAfter(t, reg, dms)
	gsbSettle(t, e.AppEnv)
	if m := len(e.TG.CallsFor(tok, "getUpdates")); m != n {
		t.Fatalf("retried after 401: %d → %d", n, m)
	}

	fresh := e.newBot(7901, "again")
	if r := e.forward(t, reg, fresh); r != ubText(botmsg.KindRegTokenReplaced, map[string]string{"username": ubName(7901)}) {
		t.Fatalf("re-register: %q", r)
	}
	e.TG.WaitForToken(fresh, "getUpdates", 1, waitTimeout)
	e.waitServing(t, regc, g.ID, true, "")
}

func TestGSBUS5Occupied(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{TuneBot: func(c *bot.Config) {
		c.OccupiedAfter, c.ConflictQuiet, c.OccupiedRetry = 2*time.Second, 6*time.Second, 2*time.Second
	}})
	const reg, chat = int64(3001), int64(-1003001)
	regc, g, tok := e.servedBy(t, reg, chat, 8001)

	e.TG.FailToken(tok, "getUpdates", 1<<20, http.StatusConflict)
	e.TG.PushPrivateTo(tok, 3999, "", "wake the long poll")
	eventually(t, "occupied", func() bool { return e.bot(t, 8001).OccupiedSince != nil })
	eventually(t, "polling stopped", func() bool { return e.TG.ActivePolls(tok) == 0 })
	e.waitServing(t, regc, g.ID, false, "occupied")
	if c := e.TG.CallsFor(tok, "deleteWebhook"); len(c) != 0 {
		t.Fatalf("deleteWebhook on an occupied bot: %d", len(c))
	}
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindUser {
		t.Fatalf("binding changed: %+v", row)
	}

	e.TG.ClearFailsFor(tok)
	deadline := time.Now().Add(30 * time.Second)
	for e.bot(t, 8001).OccupiedSince != nil {
		if time.Now().After(deadline) {
			t.Fatal("occupied not cleared by a retry")
		}
		time.Sleep(100 * time.Millisecond)
	}
	e.waitServing(t, regc, g.ID, true, "")
	if e.TG.ActivePolls(tok) != 1 {
		t.Fatal("not polling after recovery")
	}
}

func TestGSBUS5PrivateMessageToUserBot(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const reg, stranger = int64(3101), int64(3102)
	browserFor(t, e.AppEnv, reg)
	tok := e.register(t, reg, 8101)

	e.TG.PushPrivateTo(tok, stranger, "zh", "/start")
	eventually(t, "fixed reply", func() bool { return len(e.TG.SentBy(tok, stranger)) == 1 })
	if s := e.TG.SentBy(tok, stranger)[0].Text; s != botmsg.Text("zh", botmsg.KindUserBotAbout, nil) {
		t.Fatalf("reply %q", s)
	}
	e.TG.PushPrivateTo(tok, stranger, "zh", "hello again")
	e.TG.WaitForToken(tok, "getUpdates", len(e.TG.CallsFor(tok, "getUpdates"))+1, waitTimeout)
	gsbSettle(t, e.AppEnv)
	if n := len(e.TG.SentBy(tok, stranger)); n != 1 {
		t.Fatalf("second message within 10 minutes answered: %d replies", n)
	}
	if n := len(e.TG.Sent(stranger)); n != 0 {
		t.Fatalf("main bot answered: %d", n)
	}
}

//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/bot"
	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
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

func gsbEnqueueEvent(t *testing.T, e *plEnv, taskID string, msgID int, botID, epoch int64) {
	t.Helper()
	ctx := context.Background()
	st := intake.Staged{
		Snapshot: material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: e.chat, Type: "supergroup"},
			Message: &material.Message{ID: msgID, Date: int(time.Now().Unix()), Text: "queued", From: &material.Person{ID: plMemberID, Name: "Dee"}}},
		AcceptedAt: time.Now().UTC(),
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.NewStore(e.Valkey).SetJSON(ctx, kv.TaskKey(taskID), raw, time.Hour); err != nil {
		t.Fatal(err)
	}
	p, _ := json.Marshal(queue.EventPayload{TaskID: taskID, GroupID: e.gid, Trigger: "auto", BotID: botID, Epoch: epoch})
	if err := queue.NewClient(e.Valkey, time.Minute, 0).Enqueue(ctx, queue.Task{ID: taskID, Type: queue.TaskTypeEvent, Payload: p}); err != nil {
		t.Fatal(err)
	}
}

func gsbEnqueueDelete(t *testing.T, e *plEnv, msgID int, botID, epoch int64) {
	t.Helper()
	p, _ := json.Marshal(queue.DeletePayload{GroupID: e.gid, BotID: botID, Epoch: epoch, MessageID: msgID, Action: actions.ActionDeleteSentMessage,
		Blueprint: &queue.DeleteSource{ID: 1, Name: "bp", Version: 1, NodeID: "m1", NodeName: "send", TaskID: "t"}})
	task := queue.Task{ID: queue.DeleteTaskID(e.gid, botID, msgID) + "-" + strconv.FormatInt(epoch, 10), Type: queue.TaskTypeDelete, Payload: p}
	if err := queue.NewClient(e.Valkey, time.Minute, 0).Enqueue(context.Background(), task); err != nil {
		t.Fatal(err)
	}
}

func gsbAddUserBot(t *testing.T, e *plEnv, ub *ubE2E, reg, botID int64) string {
	t.Helper()
	tok := ub.register(t, reg, botID)
	gsbJoinBot(t, e, ub, tok, botID, e.chat, e.gid, groupOwnerID)
	return tok
}

func TestGSBUS5BasicGroupMessageIDsPerBot(t *testing.T) {
	const chat, x, y = int64(-1003801), int64(7801), int64(7802)
	e, ub := gsbPipeline(t, chat, nil)
	gsbServe(t, e, ub, groupOwnerID, x)
	gsbAddUserBot(t, e, ub, groupOwnerID, y)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))

	e.push(models.Message{ID: 5, Text: "seen by X"})
	e.WaitRecords(t, e.gid, 1, plWait)
	gsbSelectUser(t, e, e.owner, e.gid, y).want(t, "switch to Y", http.StatusOK)
	e.push(models.Message{ID: 5, Text: "Y's own message 5"})
	rs := e.WaitRecords(t, e.gid, 2, plWait)
	if rs[1].BotID == nil || *rs[1].BotID != y {
		t.Fatalf("second record bot %v", rs[1].BotID)
	}
}

func TestGSBUS5JoinHandledOnceAcrossSwitch(t *testing.T) {
	const chat, x, y = int64(-1003802), int64(7811), int64(7812)
	e, ub := gsbPipeline(t, chat, nil)
	gsbServe(t, e, ub, groupOwnerID, x)
	yTok := gsbAddUserBot(t, e, ub, groupOwnerID, y)
	e.create(t, e.joinChain("join", false))

	e.TG.FailToken(yTok, "getUpdates", 1<<20, http.StatusBadGateway)
	e.TG.JoinMember(chat, 38099, faketg.JoinOptions{})
	e.WaitRecords(t, e.gid, 1, plWait)
	gsbSelectUser(t, e, e.owner, e.gid, y).want(t, "switch to Y", http.StatusOK)
	n := len(e.TG.CallsFor(yTok, "getUpdates"))
	e.TG.ClearFailsFor(yTok)
	e.TG.WaitForToken(yTok, "getUpdates", n+2, waitTimeout)
	e.WaitIdle(t)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 1 {
		t.Fatalf("join handled %d times", len(rs))
	}
}

func TestGSBUS5QueuedTasksDroppedAfterSwitch(t *testing.T) {
	const chat, x, y = int64(-1003803), int64(7821), int64(7822)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	gsbAddUserBot(t, e, ub, groupOwnerID, y)
	e.only(t, m5Simple(m5Action("del1", "delete_message", "del1", nil), "message", "message", plRecord("")))
	first := gsbEpoch(t, e, e.gid)

	gsbSelectUser(t, e, e.owner, e.gid, y).want(t, "switch to Y", http.StatusOK)
	gsbEnqueueEvent(t, e, "gsbus5queuedx000000000000000001", 38001, x, first)
	gsbSettle(t, e.AppEnv)
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "switch back to X", http.StatusOK)
	gsbEnqueueEvent(t, e, "gsbus5queuedx000000000000000002", 38002, x, first)
	gsbSettle(t, e.AppEnv)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 0 {
		t.Fatalf("stale tasks ran: %d records", len(rs))
	}
	if n := gsbMainCalls(e, "deleteMessage", chat) + gsbCalls(e, xTok, "deleteMessage", chat); n != 0 {
		t.Fatalf("stale tasks deleted %d messages", n)
	}

	gsbEnqueueEvent(t, e, "gsbus5queuedx000000000000000003", 38003, x, gsbEpoch(t, e, e.gid))
	e.WaitRecords(t, e.gid, 1, plWait)
}

func TestGSBUS5DelayedDeleteDroppedAfterSwitch(t *testing.T) {
	const chat, x, y = int64(-1003804), int64(7831), int64(7832)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	gsbAddUserBot(t, e, ub, groupOwnerID, y)
	e.only(t, m5Chain([]map[string]any{gsbSend("m1", "bye soon"), plRecord("")}))
	e.push(models.Message{ID: 38101, Text: "hi"})
	e.WaitRecords(t, e.gid, 1, plWait)
	sent := e.TG.SentBy(xTok, chat)
	if len(sent) != 1 {
		t.Fatalf("X sent %d", len(sent))
	}
	epoch := gsbEpoch(t, e, e.gid)

	gsbSelectUser(t, e, e.owner, e.gid, y).want(t, "switch to Y", http.StatusOK)
	gsbEnqueueDelete(t, e, sent[0].ID, x, epoch)
	gsbSettle(t, e.AppEnv)
	if n := gsbCalls(e, xTok, "deleteMessage", chat) + gsbMainCalls(e, "deleteMessage", chat); n != 0 {
		t.Fatalf("delete after the switch: %d calls", n)
	}
	if !e.TG.HasMessage(chat, sent[0].ID) {
		t.Fatal("message deleted")
	}
}

func TestGSBUS5GrantOffDuringDecision(t *testing.T) {
	const chat, x = int64(-1003805), int64(7841)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	g := plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容"),
		m5Action("del1", "delete_message", "del1", nil), plRecord(""))
	g["edges"] = append(g["edges"].([]any), msLink("dl", "src", "message", "del1", "message"))
	ids := e.m5Enable(t, "continue", g, plGraph(plSource(false, false, false), plRecord("later")))

	arrived := make(chan struct{}, 1)
	e.up.Script(fakellm.Step{Delay: 5 * time.Second, Body: m7JevOK, Arrived: arrived})
	e.push(models.Message{ID: 38201, Text: "money"})
	select {
	case <-arrived:
	case <-time.After(plWait):
		t.Fatal("decision never started")
	}
	ub.setGrant(t, e.owner, x, e.gid, false).want(t, "setMyBotGrant off", http.StatusNoContent)
	tr := e.msLastTrace(t, ids[0], 1)
	e.WaitIdle(t)
	if n := gsbCalls(e, xTok, "deleteMessage", chat) + gsbMainCalls(e, "deleteMessage", chat); n != 0 {
		t.Fatalf("deleted after the grant went off: %d", n)
	}
	s := m5Step(t, tr, "del1")
	if s.Status != records.StatusFailed || s.Error == nil || s.Error.Category != "service_bot_changed" {
		t.Fatalf("delete step %+v", s)
	}
	if n := e.traceCount(t, ids[1]); n != 0 {
		t.Fatalf("later blueprint ran %d times", n)
	}
	if ls := gsbActionLogs(t, e.AppEnv, chat); len(ls) != 0 {
		t.Fatalf("action logs %+v", ls)
	}
}

func TestGSBUS5UnauthorizedInAction(t *testing.T) {
	const chat, x = int64(-1003806), int64(7851)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	bp, _ := e.only(t, m5Simple(m5Action("del1", "delete_message", "del1", nil), "message", "message", plRecord("")))
	e.TG.FailToken(xTok, "deleteMessage", 1<<20, http.StatusUnauthorized)

	e.push(models.Message{ID: 38301, Text: "x"})
	tr := e.msLastTrace(t, bp, 1)
	e.WaitIdle(t)
	s := m5Step(t, tr, "del1")
	if s.Action == nil || s.Action.Reason != "token_invalid" {
		t.Fatalf("delete step %+v", s)
	}
	if n := gsbCalls(e, xTok, "deleteMessage", chat); n != 1 {
		t.Fatalf("deleteMessage tried %d times", n)
	}
	eventually(t, "X marked invalid", func() bool { return ub.bot(t, x).TokenState == store.UserBotTokenInvalid })
	if gsbMainCalls(e, "deleteMessage", chat) != 0 {
		t.Fatal("main bot stepped in")
	}
}

func TestGSBUS5DMNotStartedWithServiceBot(t *testing.T) {
	const chat, x = int64(-1003807), int64(7861)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	e.TG.SetDMStateFor(xTok, groupAdminID, faketg.DMNotStarted)
	dm := m5DM("dm1", "admins", nil, "有人发广告")
	e.only(t, m5Chain([]map[string]any{dm, plRecord("")}))
	before := len(e.TG.Sent(groupAdminID))

	e.push(models.Message{ID: 38401, Text: "x"})
	e.latest(t, 1)
	e.WaitIdle(t)
	if n := len(e.TG.Sent(groupAdminID)); n != before {
		t.Fatalf("main bot sent the DM: %d → %d", before, n)
	}
	var found bool
	for _, l := range gsbActionLogs(t, e.AppEnv, chat) {
		if l.TargetTgID != nil && *l.TargetTgID == groupAdminID {
			found = true
			if l.Result != actions.ResultUndelivered || l.BotID == nil || *l.BotID != x {
				t.Fatalf("dm log %+v", l)
			}
		}
	}
	if !found {
		t.Fatal("no dm log for the admin")
	}
}

func TestGSBUS5AutoUnbindNotifies(t *testing.T) {
	const chat, reg, x = int64(-1003808), int64(3808), int64(7871)
	e, ub := gsbPipeline(t, chat, nil)
	regc := browserFor(t, e.AppEnv, reg)
	tok := ub.register(t, reg, x)
	gsbJoinBot(t, e, ub, tok, x, chat, e.gid, groupOwnerID)
	ub.setGrant(t, regc, x, e.gid, true).want(t, "lend", http.StatusNoContent)
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "select", http.StatusOK)
	toReg, toOwner := len(e.TG.Sent(reg)), len(e.TG.Sent(groupOwnerID))

	e.call(t, e.root, http.MethodPut, "/api/root/bots/"+strconv.FormatInt(x, 10)+"/disabled", map[string]any{"disabled": true}).want(t, "disable", http.StatusOK)
	eventually(t, "registrant and owner told", func() bool {
		return len(e.TG.Sent(reg)) > toReg && len(e.TG.Sent(groupOwnerID)) > toOwner
	})
	if g := gsbGroup(t, e, e.owner, e.gid); g.Serving || gsbStr(g.NotServingReason) != "unbound" {
		t.Fatalf("after disable %+v", g)
	}
}

func TestGSBUS5MainBotAbsentNotServing(t *testing.T) {
	const chat, x = int64(-1003809), int64(7881)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	e.TG.KickBot(chat, groupOwnerID)
	waitBotStatus(t, e.AppEnv, chat, store.BotStatusLeft)

	e.push(models.Message{ID: 38501, Text: "x"})
	e.TG.WaitForToken(xTok, "getUpdates", len(e.TG.CallsFor(xTok, "getUpdates"))+1, waitTimeout)
	e.WaitIdle(t)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 0 {
		t.Fatalf("records %d without the main bot", len(rs))
	}
}

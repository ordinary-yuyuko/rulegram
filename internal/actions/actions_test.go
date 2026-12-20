package actions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/queue"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

type fakeTG struct {
	mu    sync.Mutex
	calls []string
	err   error
	block bool
	until time.Time
}

func (f *fakeTG) rec(ctx context.Context, name string) error {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.err
}

func (f *fakeTG) DeleteMessage(ctx context.Context, _ int64, _ int) error {
	return f.rec(ctx, "deleteMessage")
}
func (f *fakeTG) RemoveMember(ctx context.Context, _, _ int64) error {
	return f.rec(ctx, "unbanChatMember")
}
func (f *fakeTG) BanMember(ctx context.Context, _, _ int64) error { return f.rec(ctx, "banChatMember") }
func (f *fakeTG) BanSenderChat(ctx context.Context, _, _ int64) error {
	return f.rec(ctx, "banChatSenderChat")
}
func (f *fakeTG) MuteMember(ctx context.Context, _, _ int64, until time.Time) error {
	f.until = until
	return f.rec(ctx, "restrictChatMember")
}
func (f *fakeTG) SendText(ctx context.Context, _ int64, _ telegram.OutMessage) (int, error) {
	return 0, f.rec(ctx, "sendMessage")
}
func (f *fakeTG) ApproveJoinRequest(ctx context.Context, _, _ int64) error {
	return f.rec(ctx, "approveChatJoinRequest")
}
func (f *fakeTG) DeclineJoinRequest(ctx context.Context, _, _ int64) error {
	return f.rec(ctx, "declineChatJoinRequest")
}

type fakeGroups struct{ serving bool }

func (g fakeGroups) IsServing(context.Context, *store.Group) (bool, error) { return g.serving, nil }

func badRequest(desc string) error { return fmt.Errorf("%w, %s", bot.ErrorBadRequest, desc) }

type env struct {
	db  *gorm.DB
	tg  *fakeTG
	svc *actions.Service
	g   store.Group
	log *bytes.Buffer
}

func setup(t *testing.T, groupType string, serving bool, tune func(*actions.Options)) *env {
	t.Helper()
	db := testdb.Open(t)
	g := store.Group{ChatID: -100, Title: "g", Type: groupType, BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	e := &env{db: db, tg: &fakeTG{}, g: g, log: &bytes.Buffer{}}
	o := actions.Options{DB: db, TG: e.tg, Groups: fakeGroups{serving}, Log: slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	if tune != nil {
		tune(&o)
	}
	e.svc = actions.New(o)
	return e
}

func (e *env) info() actions.GroupInfo {
	return actions.GroupInfo{ID: e.g.ID, ChatID: e.g.ChatID, Type: e.g.Type, Title: e.g.Title, MuteChannelAsBan: e.g.MuteChannelAsBan}
}

func (e *env) logs(t *testing.T) []store.ActionLog {
	t.Helper()
	var ls []store.ActionLog
	if err := e.db.Order("id").Find(&ls).Error; err != nil {
		t.Fatal(err)
	}
	return ls
}

var bpSource = actions.Source{Kind: store.ActionSourceBlueprint, BlueprintID: 7, BlueprintName: "bp", Version: 3, NodeID: "n1", NodeName: "node", TaskID: "task-1"}

func TestDo(t *testing.T) {
	ctx := context.Background()
	user := &actions.Target{ID: 201, Name: "张三"}
	channel := &actions.Target{ID: -1009, Name: "频道", IsChannel: true}
	cases := []struct {
		name       string
		group      string
		asBan      bool
		err        error
		block      bool
		req        actions.Request
		result     string
		reason     string
		permission bool
		effective  string
		calls      int
	}{
		{"delete gone", actions.GroupTypeSupergroup, false, badRequest("Bad Request: message to delete not found"), false,
			actions.Request{Action: actions.ActionDeleteMessage, MessageID: 55}, actions.ResultOK, "", false, "", 1},
		{"delete no right", actions.GroupTypeSupergroup, false, badRequest("Bad Request: message can't be deleted"), false,
			actions.Request{Action: actions.ActionDeleteMessage, MessageID: 55}, actions.ResultFailed, telegram.ReasonNoDeleteRight, true, "", 1},
		{"kick owner", actions.GroupTypeSupergroup, false, badRequest("Bad Request: can't remove chat owner"), false,
			actions.Request{Action: actions.ActionKick, Target: user}, actions.ResultFailed, telegram.ReasonTargetIsAdmin, false, "", 1},
		{"mute channel off", actions.GroupTypeSupergroup, false, nil, false,
			actions.Request{Action: actions.ActionMute, Target: channel, Seconds: 60}, actions.ResultFailed, actions.ReasonTargetUnsupported, false, "", 0},
		{"mute channel on", actions.GroupTypeSupergroup, true, nil, false,
			actions.Request{Action: actions.ActionMute, Target: channel, Seconds: 60}, actions.ResultOK, "", false, actions.ActionBan, 1},
		{"mute basic group", actions.GroupTypeGroup, false, nil, false,
			actions.Request{Action: actions.ActionMute, Target: user}, actions.ResultFailed, telegram.ReasonChatUnsupported, false, "", 0},
		{"429", actions.GroupTypeSupergroup, false, &bot.TooManyRequestsError{Message: "Too Many Requests", RetryAfter: 3}, false,
			actions.Request{Action: actions.ActionBan, Target: user}, actions.ResultFailed, telegram.ReasonTelegramRateLimited, false, "", 1},
		{"timeout", actions.GroupTypeSupergroup, false, nil, true,
			actions.Request{Action: actions.ActionBan, Target: user}, actions.ResultFailed, telegram.ReasonTelegramUnavailable, false, "", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t, c.group, true, func(o *actions.Options) { o.CallTimeout = 50 * time.Millisecond })
			e.tg.err, e.tg.block = c.err, c.block
			req := c.req
			req.Group = e.info()
			req.Group.MuteChannelAsBan = c.asBan
			req.Source = bpSource
			res := e.svc.Do(ctx, req)
			if res.Result != c.result || res.Reason != c.reason || res.Effective != c.effective {
				t.Fatalf("result %+v", res)
			}
			if len(e.tg.calls) != c.calls {
				t.Fatalf("calls %v, want %d", e.tg.calls, c.calls)
			}
			ls := e.logs(t)
			if len(ls) != 1 {
				t.Fatalf("%d action logs", len(ls))
			}
			l := ls[0]
			if l.Result != c.result || l.Permission != c.permission || l.Action != req.Action || l.GroupID != e.g.ID {
				t.Fatalf("log %+v", l)
			}
			if (l.Reason == nil) != (c.reason == "") || (l.Reason != nil && *l.Reason != c.reason) {
				t.Fatalf("log reason %v", l.Reason)
			}
			if l.Source != store.ActionSourceBlueprint || *l.BlueprintID != 7 || *l.BlueprintName != "bp" || *l.Version != 3 ||
				*l.NodeID != "n1" || *l.NodeName != "node" || *l.TaskID != "task-1" {
				t.Fatalf("log source %+v", l)
			}
			if req.Target != nil {
				if l.TargetTgID == nil || *l.TargetTgID != req.Target.ID || *l.TargetName != req.Target.Name {
					t.Fatalf("log target %+v", l)
				}
			} else if l.TargetTgID != nil || l.TgMessageID == nil || *l.TgMessageID != int64(req.MessageID) {
				t.Fatalf("log message %+v", l)
			}
			var d map[string]any
			if err := json.Unmarshal([]byte(l.Detail), &d); err != nil {
				t.Fatal(err)
			}
			if c.effective != "" && d["effective"] != c.effective {
				t.Fatalf("detail %s", l.Detail)
			}
			if req.Action == actions.ActionMute && d["seconds"] != float64(req.Seconds) {
				t.Fatalf("detail %s", l.Detail)
			}
		})
	}
}

func TestDoMuteUntil(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.Clock = func() time.Time { return now } })
	e.svc.Do(context.Background(), actions.Request{Action: actions.ActionMute, Group: e.info(), Source: bpSource, Target: &actions.Target{ID: 1}, Seconds: 30})
	if !e.tg.until.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("until %v", e.tg.until)
	}
}

func TestDoLogWriteFailure(t *testing.T) {
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	sqlDB, _ := e.db.DB()
	_ = sqlDB.Close()
	res := e.svc.Do(context.Background(), actions.Request{Action: actions.ActionBan, Group: e.info(), Source: bpSource, Target: &actions.Target{ID: 1}})
	if res.Result != actions.ResultOK || res.Reason != "" {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(e.log.String(), "write action log failed") {
		t.Fatalf("log %q", e.log.String())
	}
}

func deleteTask(t *testing.T, p queue.DeletePayload) queue.Task {
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return queue.Task{ID: queue.DeleteTaskID(p.GroupID, p.MessageID), Type: queue.TaskTypeDelete, Payload: b}
}

func TestHandleDelete(t *testing.T) {
	ctx := context.Background()
	t.Run("not serving", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, false, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, MessageID: 9, Action: actions.ActionDeleteServiceMessage, ServiceKind: "join"}))
		if len(e.tg.calls) != 0 || len(e.logs(t)) != 0 {
			t.Fatalf("calls %v logs %d", e.tg.calls, len(e.logs(t)))
		}
	})
	t.Run("missing group", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID + 100, MessageID: 9, Action: actions.ActionDeleteServiceMessage}))
		if len(e.tg.calls) != 0 || len(e.logs(t)) != 0 {
			t.Fatalf("calls %v", e.tg.calls)
		}
	})
	t.Run("group setting", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, MessageID: 9, Action: actions.ActionDeleteServiceMessage, ServiceKind: "join"}))
		ls := e.logs(t)
		if len(e.tg.calls) != 1 || len(ls) != 1 {
			t.Fatalf("calls %v logs %d", e.tg.calls, len(ls))
		}
		l := ls[0]
		if l.Source != store.ActionSourceGroupSetting || l.BlueprintID != nil || l.Action != actions.ActionDeleteServiceMessage ||
			*l.TgMessageID != 9 || l.Detail != `{"service_kind":"join"}` || l.Result != actions.ResultOK {
			t.Fatalf("log %+v", l)
		}
	})
	t.Run("blueprint", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, MessageID: 10, Action: actions.ActionDeleteSentMessage,
			Blueprint: &queue.DeleteSource{ID: 7, Name: "bp", Version: 3, NodeID: "n1", NodeName: "node", TaskID: "task-1"}}))
		ls := e.logs(t)
		if len(ls) != 1 {
			t.Fatalf("logs %d", len(ls))
		}
		l := ls[0]
		if l.Source != store.ActionSourceBlueprint || *l.BlueprintID != 7 || *l.TaskID != "task-1" || l.Action != actions.ActionDeleteSentMessage {
			t.Fatalf("log %+v", l)
		}
	})
}

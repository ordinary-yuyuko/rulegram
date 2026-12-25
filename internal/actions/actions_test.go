package actions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-telegram/bot"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/backoff"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

type fakeTG struct {
	mu        sync.Mutex
	calls     []string
	err       error
	block     bool
	until     time.Time
	sent      []telegram.OutMessage
	chats     []int64
	errTo     map[int64]error
	rateN     int
	rateAfter int
	rateTo    map[int64]int
}

func (f *fakeTG) tooMany() error {
	return &bot.TooManyRequestsError{Message: "Too Many Requests", RetryAfter: f.rateAfter}
}

type fakeQueue struct {
	err   error
	tasks []queue.Task
}

func (q *fakeQueue) Enqueue(_ context.Context, t queue.Task) error {
	if q.err != nil {
		return q.err
	}
	q.tasks = append(q.tasks, t)
	return nil
}

func (f *fakeTG) rec(ctx context.Context, name string) error {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	if f.rateN > 0 {
		f.rateN--
		f.mu.Unlock()
		return f.tooMany()
	}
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
func (f *fakeTG) SendText(ctx context.Context, chat int64, m telegram.OutMessage) (int, error) {
	f.mu.Lock()
	f.sent = append(f.sent, m)
	f.chats = append(f.chats, chat)
	err := f.errTo[chat]
	if f.rateTo[chat] > 0 {
		f.rateTo[chat]--
		err = f.tooMany()
	}
	f.mu.Unlock()
	if err != nil {
		_ = f.rec(ctx, "sendMessage")
		return 0, err
	}
	if err := f.rec(ctx, "sendMessage"); err != nil {
		return 0, err
	}
	return 4410, nil
}
func (f *fakeTG) ApproveJoinRequest(ctx context.Context, _, _ int64) error {
	return f.rec(ctx, "approveChatJoinRequest")
}
func (f *fakeTG) DeclineJoinRequest(ctx context.Context, _, _ int64) error {
	return f.rec(ctx, "declineChatJoinRequest")
}

const (
	actBot   = int64(7001)
	actEpoch = int64(2)
)

const actOwner = int64(42)

var errNotCurrent = errors.New("service bot changed")

type fakeBots struct {
	mu      sync.Mutex
	tg      *fakeTG
	serving bool
	failAt  int
	refs    []actions.Ref
}

func (b *fakeBots) Resolve(_ context.Context, groupID int64, ref actions.Ref) (actions.Telegram, int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refs = append(b.refs, ref)
	if !b.serving || ref.BotID != actBot || ref.Epoch != actEpoch || b.failAt > 0 && len(b.refs) >= b.failAt {
		return nil, 0, errNotCurrent
	}
	return b.tg, actOwner, nil
}

func (b *fakeBots) resolves() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.refs)
}

func badRequest(desc string) error { return fmt.Errorf("%w, %s", bot.ErrorBadRequest, desc) }

type env struct {
	db   *gorm.DB
	tg   *fakeTG
	bots *fakeBots
	svc  *actions.Service
	g    store.Group
	log  *bytes.Buffer
	q    *fakeQueue

	mu     sync.Mutex
	sleeps []time.Duration
}

func (e *env) sleep(ctx context.Context, d time.Duration) error {
	e.mu.Lock()
	e.sleeps = append(e.sleeps, d)
	e.mu.Unlock()
	if dl, ok := ctx.Deadline(); ok && time.Now().Add(d).After(dl) {
		return backoff.ErrTooLong
	}
	return ctx.Err()
}

func setup(t *testing.T, groupType string, serving bool, tune func(*actions.Options)) *env {
	t.Helper()
	db := testdb.Open(t)
	g := store.Group{ChatID: -100, Title: "g", Type: groupType, BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	e := &env{db: db, tg: &fakeTG{}, g: g, log: &bytes.Buffer{}, q: &fakeQueue{}}
	e.bots = &fakeBots{tg: e.tg, serving: serving}
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	o := actions.Options{DB: db, KV: kv.NewStore(rc), Queue: e.q, Bots: e.bots, Log: slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug})), Sleep: e.sleep}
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
			actions.Request{Action: actions.ActionBan, Target: user}, actions.ResultFailed, telegram.ReasonTelegramRateLimited, false, "", 3},
		{"timeout", actions.GroupTypeSupergroup, false, nil, true,
			actions.Request{Action: actions.ActionBan, Target: user}, actions.ResultFailed, telegram.ReasonTelegramUnavailable, false, "", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t, c.group, true, func(o *actions.Options) { o.CallTimeout = 50 * time.Millisecond })
			e.tg.err, e.tg.block = c.err, c.block
			req := c.req
			req.BotID, req.Epoch = actBot, actEpoch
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
			if len(res.Attempts) != c.calls {
				t.Fatalf("attempts %+v, want %d", res.Attempts, c.calls)
			}
			if c.name == "429" && res.Attempts[2].Stop != actions.StopRetriesExhausted {
				t.Fatalf("attempts %+v", res.Attempts)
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
	e.svc.Do(context.Background(), actions.Request{Action: actions.ActionMute, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Target: &actions.Target{ID: 1}, Seconds: 30})
	if !e.tg.until.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("until %v", e.tg.until)
	}
}

func TestDoLogWriteFailure(t *testing.T) {
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	sqlDB, _ := e.db.DB()
	_ = sqlDB.Close()
	res := e.svc.Do(context.Background(), actions.Request{Action: actions.ActionBan, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Target: &actions.Target{ID: 1}})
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
	return queue.Task{ID: queue.DeleteTaskID(p.GroupID, p.BotID, p.MessageID), Type: queue.TaskTypeDelete, Payload: b}
}

func TestHandleDelete(t *testing.T) {
	ctx := context.Background()
	t.Run("not serving", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, false, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, BotID: actBot, Epoch: actEpoch, MessageID: 9, Action: actions.ActionDeleteServiceMessage, ServiceKind: "join"}))
		if len(e.tg.calls) != 0 || len(e.logs(t)) != 0 {
			t.Fatalf("calls %v logs %d", e.tg.calls, len(e.logs(t)))
		}
	})
	for name, p := range map[string]func(e *env) queue.DeletePayload{
		"no bot": func(e *env) queue.DeletePayload {
			return queue.DeletePayload{GroupID: e.g.ID, MessageID: 9, Action: actions.ActionDeleteServiceMessage}
		},
		"other bot": func(e *env) queue.DeletePayload {
			return queue.DeletePayload{GroupID: e.g.ID, BotID: actBot + 1, Epoch: actEpoch, MessageID: 9, Action: actions.ActionDeleteServiceMessage}
		},
		"other epoch": func(e *env) queue.DeletePayload {
			return queue.DeletePayload{GroupID: e.g.ID, BotID: actBot, Epoch: actEpoch + 1, MessageID: 9, Action: actions.ActionDeleteServiceMessage}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t, actions.GroupTypeSupergroup, true, nil)
			e.svc.HandleDelete(ctx, deleteTask(t, p(e)))
			if len(e.tg.calls) != 0 || len(e.logs(t)) != 0 {
				t.Fatalf("calls %v logs %d", e.tg.calls, len(e.logs(t)))
			}
		})
	}
	t.Run("missing group", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID + 100, BotID: actBot, Epoch: actEpoch, MessageID: 9, Action: actions.ActionDeleteServiceMessage}))
		if len(e.tg.calls) != 0 || len(e.logs(t)) != 0 {
			t.Fatalf("calls %v", e.tg.calls)
		}
	})
	t.Run("group setting", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, BotID: actBot, Epoch: actEpoch, MessageID: 9, Action: actions.ActionDeleteServiceMessage, ServiceKind: "join"}))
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
		e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, BotID: actBot, Epoch: actEpoch, MessageID: 10, Action: actions.ActionDeleteSentMessage,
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

func sendReq(e *env, m actions.Message) actions.Request {
	return actions.Request{Action: actions.ActionSendMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Message: &m}
}

func setSendLimit(t *testing.T, db *gorm.DB, n int) {
	t.Helper()
	if err := store.PutSetting(context.Background(), db, actions.SettingSendPerMinute, fmt.Sprint(n), 1, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestDoSendMessage(t *testing.T) {
	ctx := context.Background()
	t.Run("empty content", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "  "}))
		if res.Result != actions.ResultFailed || res.Reason != actions.ReasonEmptyContent || len(e.tg.calls) != 0 || len(e.logs(t)) != 1 {
			t.Fatalf("result %+v calls %v", res, e.tg.calls)
		}
	})
	t.Run("rate limited", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.SendWindow = time.Hour })
		for i := 0; i < 5; i++ {
			if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"})); res.Result != actions.ResultOK || res.SentMessageID != 4410 {
				t.Fatalf("send %d: %+v", i, res)
			}
		}
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"}))
		if res.Result != actions.ResultRateLimited || res.Reason != actions.ReasonRateLimited || len(e.tg.calls) != 5 {
			t.Fatalf("6th %+v calls %d", res, len(e.tg.calls))
		}
		ls := e.logs(t)
		if len(ls) != 6 || ls[5].Result != actions.ResultRateLimited || ls[5].TgMessageID != nil || *ls[4].TgMessageID != 4410 {
			t.Fatalf("logs %+v", ls)
		}
	})
	t.Run("root limit change", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.SendWindow = time.Hour })
		if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"})); res.Result != actions.ResultOK {
			t.Fatalf("first %+v", res)
		}
		setSendLimit(t, e.db, 1)
		if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"})); res.Result != actions.ResultRateLimited {
			t.Fatalf("second %+v", res)
		}
	})
	t.Run("delete after", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Mentions: []actions.Mention{{TgID: 1, Name: "张三"}}, Text: "SECRET-BODY", ReplyTo: 77, DeleteAfter: 60}))
		if res.Result != actions.ResultOK || len(e.q.tasks) != 1 {
			t.Fatalf("result %+v tasks %d", res, len(e.q.tasks))
		}
		m := e.tg.sent[0]
		if m.Text != "张三 SECRET-BODY" || m.ReplyTo != 77 || len(m.Entities) != 1 {
			t.Fatalf("sent %+v", m)
		}
		tk := e.q.tasks[0]
		if tk.ID != fmt.Sprintf("del-%d-%d-4410", e.g.ID, actBot) || tk.Type != queue.TaskTypeDelete || tk.Delay != 60*time.Second {
			t.Fatalf("task %+v", tk)
		}
		if strings.Contains(string(tk.Payload), "SECRET") || strings.Contains(string(tk.Payload), "张三") {
			t.Fatalf("payload has text: %s", tk.Payload)
		}
		var p queue.DeletePayload
		if err := json.Unmarshal(tk.Payload, &p); err != nil || p.Action != actions.ActionDeleteSentMessage || p.MessageID != 4410 ||
			p.BotID != actBot || p.Epoch != actEpoch || p.Blueprint == nil || p.Blueprint.TaskID != "task-1" {
			t.Fatalf("payload %s", tk.Payload)
		}
		l := e.logs(t)[0]
		if *l.TgMessageID != 4410 || l.Detail != `{"delete_after":60}` || strings.Contains(l.Detail, "SECRET") {
			t.Fatalf("log %+v", l)
		}
	})
	t.Run("enqueue failure", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.q.err = fmt.Errorf("valkey down")
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi", DeleteAfter: 60}))
		if res.Result != actions.ResultOK || strings.Count(e.log.String(), "schedule delete of sent message failed") != 1 {
			t.Fatalf("result %+v log %q", res, e.log.String())
		}
	})
	t.Run("no send right", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.err = badRequest("Bad Request: not enough rights to send text messages to the chat")
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi", DeleteAfter: 60}))
		l := e.logs(t)[0]
		if res.Result != actions.ResultFailed || res.Reason != telegram.ReasonNoSendRight || !l.Permission || len(e.q.tasks) != 0 {
			t.Fatalf("result %+v log %+v", res, l)
		}
	})
	t.Run("truncated", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: strings.Repeat("x", 5000)}))
		if res.Result != actions.ResultOK || !res.Truncated {
			t.Fatalf("result %+v", res)
		}
	})
}

func forbidden(desc string) error { return fmt.Errorf("%w, %s", bot.ErrorForbidden, desc) }

func dmReq(e *env, dm actions.DM) actions.Request {
	return actions.Request{Action: actions.ActionDMAdmins, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, DM: &dm}
}

func TestDoDM(t *testing.T) {
	ctx := context.Background()
	three := []actions.Recipient{{TgID: 1, Name: "A"}, {TgID: 2, Name: "B"}, {TgID: 3, Name: "C", Language: "en"}}
	t.Run("one not started", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.DefaultLocale = "zh-hans" })
		e.tg.errTo = map[int64]error{2: forbidden("Forbidden: bot can't initiate conversation with a user")}
		res := e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: three, Text: "SECRET-BODY"}))
		if res.Result != actions.ResultOK || len(res.Recipients) != 3 || res.Recipients[1].Result != actions.ResultUndelivered ||
			res.Recipients[1].Reason != telegram.ReasonNotStarted || res.Recipients[0].Result != actions.ResultOK {
			t.Fatalf("result %+v", res)
		}
		if !reflect.DeepEqual(e.tg.chats, []int64{1, 2, 3}) || !strings.HasPrefix(e.tg.sent[0].Text, "来自群") || !strings.HasPrefix(e.tg.sent[2].Text, "From blueprint") {
			t.Fatalf("chats %v sent %+v", e.tg.chats, e.tg.sent)
		}
		ls := e.logs(t)
		if len(ls) != 3 || *ls[1].TargetTgID != 2 || *ls[1].TargetName != "B" || ls[1].Result != actions.ResultUndelivered || ls[0].Action != actions.ActionDMAdmins {
			t.Fatalf("logs %+v", ls)
		}
		for _, l := range ls {
			if strings.Contains(l.Detail, "SECRET") {
				t.Fatalf("log has text %+v", l)
			}
		}
	})
	t.Run("all failed", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.errTo = map[int64]error{1: badRequest("Bad Request: weird one"), 2: badRequest("Bad Request: weird two")}
		res := e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: three[:2], Text: "x"}))
		if res.Result != actions.ResultFailed || res.Reason != telegram.ReasonOther || !strings.Contains(res.Raw, "weird one") || len(e.logs(t)) != 2 {
			t.Fatalf("result %+v", res)
		}
	})
	t.Run("no recipient", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		res := e.svc.Do(ctx, dmReq(e, actions.DM{Text: "x"}))
		ls := e.logs(t)
		if res.Result != actions.ResultFailed || res.Reason != actions.ReasonNoRecipient || len(e.tg.calls) != 0 || len(ls) != 1 || ls[0].TargetTgID != nil {
			t.Fatalf("result %+v logs %+v", res, ls)
		}
	})
	t.Run("rate limited and merged", func(t *testing.T) {
		mr := miniredis.RunT(t)
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) {
			rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			t.Cleanup(func() { _ = rc.Close() })
			o.KV = kv.NewStore(rc)
			o.DMWindow = time.Second
			o.DefaultLocale = "en"
		})
		one := three[:1]
		var got []string
		for i := 0; i < 3; i++ {
			got = append(got, e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: one, Text: "x"})).Recipients[0].Result)
		}
		mr.FastForward(2 * time.Second)
		res := e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: one, Text: "x"}))
		got = append(got, res.Recipients[0].Result)
		want := []string{actions.ResultOK, actions.ResultRateLimited, actions.ResultRateLimited, actions.ResultOK}
		if !reflect.DeepEqual(got, want) || res.Recipients[0].Merged != 2 || len(e.tg.sent) != 2 || !strings.HasSuffix(e.tg.sent[1].Text, "\n2 more") {
			t.Fatalf("results %v %+v sent %+v", got, res, e.tg.sent)
		}
		ls := e.logs(t)
		if len(ls) != 4 || ls[1].Reason == nil || *ls[1].Reason != actions.ReasonRateLimited || ls[3].Detail != `{"merged":2}` {
			t.Fatalf("logs %+v", ls)
		}
	})
}

func TestDoResolveFails(t *testing.T) {
	ctx := context.Background()
	for name, req := range map[string]func(e *env) actions.Request{
		"ban":  func(e *env) actions.Request { return banReq(e) },
		"send": func(e *env) actions.Request { return sendReq(e, actions.Message{Text: "hi", DeleteAfter: 60}) },
		"delete": func(e *env) actions.Request {
			return actions.Request{Action: actions.ActionDeleteMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, MessageID: 5}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t, actions.GroupTypeSupergroup, true, nil)
			e.bots.failAt = 1
			res := e.svc.Do(ctx, req(e))
			if res.Result != actions.ResultFailed || res.Reason != "service_bot_changed" {
				t.Fatalf("result %+v", res)
			}
			if len(e.tg.calls) != 0 || len(e.logs(t)) != 0 || len(e.q.tasks) != 0 {
				t.Fatalf("calls %v logs %d tasks %d", e.tg.calls, len(e.logs(t)), len(e.q.tasks))
			}
			if e.bots.resolves() != 1 || e.bots.refs[0] != (actions.Ref{BotID: actBot, Epoch: actEpoch}) {
				t.Fatalf("resolves %+v", e.bots.refs)
			}
		})
	}
}

func TestRetry429ResolvesEachRound(t *testing.T) {
	ctx := context.Background()
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	e.tg.rateN, e.tg.rateAfter = 1, 3
	e.bots.failAt = 2
	res := e.svc.Do(ctx, banReq(e))
	if res.Result != actions.ResultFailed || res.Reason != "service_bot_changed" {
		t.Fatalf("result %+v", res)
	}
	if len(e.tg.calls) != 1 || !reflect.DeepEqual(e.sleeps, []time.Duration{3 * time.Second}) || e.bots.resolves() != 2 {
		t.Fatalf("calls %v sleeps %v resolves %d", e.tg.calls, e.sleeps, e.bots.resolves())
	}
	if ls := e.logs(t); len(ls) != 0 {
		t.Fatalf("logs %+v", ls)
	}

	e = setup(t, actions.GroupTypeSupergroup, true, nil)
	e.tg.rateN, e.tg.rateAfter = 1, 3
	if res := e.svc.Do(ctx, banReq(e)); res.Result != actions.ResultOK || e.bots.resolves() != 2 {
		t.Fatalf("result %+v resolves %d", res, e.bots.resolves())
	}
}

func TestDoDMResolvesPerRecipient(t *testing.T) {
	ctx := context.Background()
	three := []actions.Recipient{{TgID: 1, Name: "A"}, {TgID: 2, Name: "B"}, {TgID: 3, Name: "C"}}
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	e.bots.failAt = 3
	res := e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: three, Text: "x"}))
	if !reflect.DeepEqual(e.tg.chats, []int64{1, 2}) || e.bots.resolves() != 3 {
		t.Fatalf("chats %v resolves %d", e.tg.chats, e.bots.resolves())
	}
	if len(res.Recipients) != 3 || res.Recipients[2].Result != actions.ResultFailed || res.Recipients[2].Reason != "service_bot_changed" ||
		res.Recipients[0].Result != actions.ResultOK {
		t.Fatalf("result %+v", res)
	}
	if ls := e.logs(t); len(ls) != 2 || *ls[0].TargetTgID != 1 || *ls[1].TargetTgID != 2 {
		t.Fatalf("logs %+v", ls)
	}
}

func TestLogCarriesBot(t *testing.T) {
	ctx := context.Background()
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	req := banReq(e)
	req.OwnerTgID = actOwner
	e.svc.Do(ctx, req)
	main := banReq(e)
	main.OwnerTgID = 0
	e.svc.Do(ctx, main)
	ls := e.logs(t)
	if len(ls) != 2 || ls[0].BotID == nil || *ls[0].BotID != actBot || ls[0].BotOwnerTgID == nil || *ls[0].BotOwnerTgID != actOwner {
		t.Fatalf("user bot log %+v", ls)
	}
	if ls[1].BotID == nil || *ls[1].BotID != actBot || ls[1].BotOwnerTgID != nil {
		t.Fatalf("owner-less log %+v", ls[1])
	}

	e = setup(t, actions.GroupTypeSupergroup, true, nil)
	e.svc.HandleDelete(ctx, deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, BotID: actBot, Epoch: actEpoch, MessageID: 9, Action: actions.ActionDeleteServiceMessage, ServiceKind: "join"}))
	if ls := e.logs(t); len(ls) != 1 || ls[0].BotID == nil || *ls[0].BotID != actBot || ls[0].BotOwnerTgID == nil || *ls[0].BotOwnerTgID != actOwner {
		t.Fatalf("delete log %+v", ls)
	}
}

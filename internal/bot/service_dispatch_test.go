package bot_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

type fakeQueue struct {
	mu    sync.Mutex
	tasks []queue.Task
	err   error
}

func (f *fakeQueue) Enqueue(_ context.Context, t queue.Task) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tasks = append(f.tasks, t)
	return f.err
}

func (f *fakeQueue) taken() []queue.Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.tasks)
}

const svcChat = int64(-1007101)

func serviceEnv(t *testing.T, kinds []string, log *slog.Logger, q *fakeQueue) (*env, *fakeIntake, *store.Group) {
	t.Helper()
	in := &fakeIntake{}
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	e := newEnvQueue(t, nil, log, in, true, q)
	e.tg.NewGroup(svcChat, "G", models.ChatTypeSupergroup)
	e.tg.AddMemberSilently(svcChat, 40, models.ChatMemberTypeAdministrator)
	e.tg.AddMemberSilently(svcChat, 41, models.ChatMemberTypeMember)
	e.tg.AddBotSilently(svcChat, 40)
	e.tg.SetBotAdminSilently(svcChat, true)
	raw, _ := json.Marshal(kinds)
	granted := true
	g := &store.Group{ChatID: svcChat, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now(), DeleteServiceMessages: string(raw),
		ServiceBotKind: store.ServiceBotKindInstance, InstanceBotGrant: &granted}
	if err := e.db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	return e, in, g
}

func waitText(t *testing.T, in *fakeIntake, text string) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		_, snaps := in.taken()
		for _, s := range snaps {
			if s.Message != nil && string(s.Message.Text) == text {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %q never reached intake", text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestServiceMessagesEnqueueDelete(t *testing.T) {
	for _, kind := range groups.ServiceKinds {
		for _, on := range []bool{true, false} {
			name := kind + "/off"
			if on {
				name = kind + "/on"
			}
			t.Run(name, func(t *testing.T) {
				var kinds []string
				if on {
					kinds = []string{kind}
				} else {
					for _, k := range groups.ServiceKinds {
						if k != kind {
							kinds = append(kinds, k)
						}
					}
				}
				q := &fakeQueue{}
				e, in, g := serviceEnv(t, kinds, nil, q)
				mid := e.tg.PushServiceMessage(svcChat, kind, 41)
				e.tg.PushGroupText(svcChat, 41, "after")
				e.tg.PushGroupEdit(svcChat, models.Message{ID: mid, From: &models.User{ID: 41}, NewChatMembers: []models.User{{ID: 41}}}, 100)
				e.tg.PushGroupText(svcChat, 41, "done")
				waitText(t, in, "done")

				tasks := q.taken()
				if !on {
					if len(tasks) != 0 {
						t.Fatalf("enqueued %+v", tasks)
					}
					return
				}
				if len(tasks) != 1 {
					t.Fatalf("tasks = %+v", tasks)
				}
				tk := tasks[0]
				var p queue.DeletePayload
				if err := json.Unmarshal(tk.Payload, &p); err != nil {
					t.Fatal(err)
				}
				if tk.ID != queue.DeleteTaskID(g.ID, faketg.BotID, mid) || tk.Type != queue.TaskTypeDelete || tk.Delay != 0 ||
					p.GroupID != g.ID || p.BotID != faketg.BotID || p.Epoch != 0 || p.MessageID != mid || p.Action != "delete_service_message" || p.ServiceKind != kind || p.Blueprint != nil {
					t.Fatalf("task %+v payload %+v", tk, p)
				}
				_, snaps := in.taken()
				for _, s := range snaps {
					if s.Message != nil && s.Message.ID == mid {
						t.Fatalf("service message reached intake: %+v", s)
					}
				}
			})
		}
	}
}

func TestServiceMessageNotServing(t *testing.T) {
	q := &fakeQueue{}
	e, _, _ := serviceEnv(t, groups.ServiceKinds, nil, q)
	if err := e.db.Transaction(func(tx *gorm.DB) error {
		return store.SetAccessMode(context.Background(), tx, store.AccessModeAllowlist, 7, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	e.tg.PushServiceMessage(svcChat, faketg.ServiceJoin, 41)
	e.tg.WaitFor("leaveChat", 1, wait)
	if tasks := q.taken(); len(tasks) != 0 {
		t.Fatalf("enqueued %+v", tasks)
	}
}

func TestNewChatTitleStillUpdatesGroup(t *testing.T) {
	for _, on := range []bool{false, true} {
		q := &fakeQueue{}
		var kinds []string
		if on {
			kinds = []string{groups.ServiceChatInfo}
		}
		e, in, g := serviceEnv(t, kinds, nil, q)
		e.tg.Rename(svcChat, "Renamed")
		e.tg.PushGroupText(svcChat, 41, "done")
		waitText(t, in, "done")
		var row store.Group
		if err := e.db.First(&row, g.ID).Error; err != nil {
			t.Fatal(err)
		}
		if row.Title != "Renamed" {
			t.Fatalf("on=%v title = %q", on, row.Title)
		}
		if n := len(q.taken()); (n == 1) != on || n > 1 {
			t.Fatalf("on=%v tasks = %d", on, n)
		}
	}
}

func TestServiceDeleteEnqueueFailureOnlyLogs(t *testing.T) {
	buf := &syncBuf{}
	q := &fakeQueue{err: errors.New("valkey down")}
	e, in, _ := serviceEnv(t, []string{groups.ServiceLeave}, slog.New(slog.NewTextHandler(buf, nil)), q)
	e.tg.PushServiceMessage(svcChat, faketg.ServiceLeave, 41)
	e.tg.PushGroupText(svcChat, 41, "done")
	waitText(t, in, "done")
	if len(q.taken()) != 1 || !strings.Contains(buf.String(), "valkey down") {
		t.Fatalf("tasks %d log %s", len(q.taken()), buf.String())
	}
	if calls := e.tg.Calls("deleteMessage"); len(calls) != 0 {
		t.Fatalf("deleteMessage called: %+v", calls)
	}
}

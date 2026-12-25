package intake_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

const chatID = -1001

type logSink struct {
	mu      sync.Mutex
	reasons []string
	steps   []string
}

func (s *logSink) Enabled(context.Context, slog.Level) bool { return true }
func (s *logSink) WithAttrs([]slog.Attr) slog.Handler       { return s }
func (s *logSink) WithGroup(string) slog.Handler            { return s }
func (s *logSink) Handle(_ context.Context, r slog.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "reason":
			s.reasons = append(s.reasons, a.Value.String())
		case "step":
			s.steps = append(s.steps, a.Value.String())
		}
		return true
	})
	return nil
}

const srcBot = int64(7001)

type servingStub struct{ off bool }

func (s *servingStub) ServiceState(context.Context, *store.Group) (groups.ServiceState, error) {
	if s.off {
		return groups.ServiceState{Admitted: true, Why: "main_bot_absent"}, nil
	}
	return groups.ServiceState{Admitted: true, BotID: srcBot, Epoch: 3, Serving: true}, nil
}

type recQueue struct {
	err   error
	tasks []queue.Task
}

func (q *recQueue) Enqueue(_ context.Context, t queue.Task) error {
	if q.err != nil {
		return q.err
	}
	q.tasks = append(q.tasks, t)
	return nil
}

type failStage struct{ on bool }

func (f *failStage) DialHook(next redis.DialHook) redis.DialHook { return next }
func (f *failStage) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (f *failStage) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if f.on && cmd.Name() == "set" && !slices.ContainsFunc(cmd.Args(), func(a any) bool { s, _ := a.(string); return s == "nx" || s == "NX" }) {
			cmd.SetErr(errors.New("boom"))
			return cmd.Err()
		}
		return next(ctx, cmd)
	}
}

type harness struct {
	svc     *intake.Service
	db      *gorm.DB
	mr      *miniredis.Miniredis
	q       *recQueue
	log     *logSink
	serving *servingStub
	stage   *failStage
	group   *store.Group
	folder  *store.BlueprintFolder
	lookups int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	h := &harness{db: db, mr: mr, q: &recQueue{}, log: &logSink{}, serving: &servingStub{}, stage: &failStage{}}
	rc.AddHook(h.stage)
	h.group = &store.Group{ChatID: chatID, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := db.Create(h.group).Error; err != nil {
		t.Fatal(err)
	}
	h.folder = &store.BlueprintFolder{GroupID: h.group.ID, Name: "f", Enabled: true, CreatedBy: 1}
	if err := db.Create(h.folder).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&store.GroupAdmin{GroupID: h.group.ID, TelegramID: 7, AdminType: store.AdminTypeAdmin, DisplayName: "A"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().After("gorm:query").Register("count_admins", func(tx *gorm.DB) {
		if tx.Statement.Table == "group_admins" {
			h.lookups++
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.svc = intake.New(intake.Options{DB: db, KV: kv.NewStore(rc), Queue: h.q, Groups: h.serving, Log: slog.New(h.log)})
	return h
}

var bpN int

func (h *harness) blueprint(t *testing.T, src nodes.EventSourceConfig) {
	t.Helper()
	raw, _ := json.Marshal(src)
	bpN++
	b := &store.Blueprint{GroupID: h.group.ID, FolderID: h.folder.ID, Position: bpN, Name: "b" + string(rune('a'+bpN)), Event: src.Event, Enabled: true, CurrentVersion: 1, SourceConfig: string(raw), CreatedBy: 1}
	if err := h.db.Create(b).Error; err != nil {
		t.Fatal(err)
	}
}

func (h *harness) accept(t *testing.T, m *material.Message) {
	t.Helper()
	if err := h.svc.Accept(context.Background(), intake.Source{BotID: srcBot}, chatID, material.Snapshot{V: 1, Event: material.EventMessage, Chat: material.Chat{ID: chatID, Type: "supergroup"}, Message: m}); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) lastReason() string {
	if len(h.log.reasons) == 0 {
		return ""
	}
	return h.log.reasons[len(h.log.reasons)-1]
}

func (h *harness) staged(t *testing.T) intake.Staged {
	t.Helper()
	if len(h.q.tasks) != 1 {
		t.Fatalf("tasks = %+v", h.q.tasks)
	}
	tk := h.q.tasks[0]
	var p queue.EventPayload
	if err := json.Unmarshal(tk.Payload, &p); err != nil {
		t.Fatal(err)
	}
	if len(tk.ID) != 32 || tk.Type != queue.TaskTypeEvent || p.TaskID != tk.ID || p.GroupID != h.group.ID || p.Trigger != "auto" || p.BotID != srcBot || p.Epoch != 3 {
		t.Fatalf("task = %+v", tk)
	}
	raw, err := h.mr.Get(kv.TaskKey(tk.ID))
	if err != nil {
		t.Fatal(err)
	}
	if ttl := h.mr.TTL(kv.TaskKey(tk.ID)); ttl != time.Hour {
		t.Fatalf("staging ttl = %v", ttl)
	}
	var s intake.Staged
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func user(id int64, bot bool) *material.Person {
	return &material.Person{ID: id, Name: "u", IsBot: bot}
}

func msg(id int, from *material.Person) *material.Message {
	return &material.Message{ID: id, Date: 1, From: from, Text: "hi"}
}

func noExclude() nodes.EventSourceConfig {
	return nodes.EventSourceConfig{Event: nodes.EventMessage}
}

func TestAccepts(t *testing.T) {
	h := newHarness(t)
	h.blueprint(t, nodes.DefaultSourceConfig(nodes.EventMessage))
	h.accept(t, msg(10, user(1, false)))
	s := h.staged(t)
	if s.Snapshot.Message == nil || s.Snapshot.Message.ID != 10 || s.Facts.Message == nil || *s.Facts.Message != (nodes.MessageFacts{}) || s.AcceptedAt.IsZero() {
		t.Fatalf("staged = %+v", s)
	}
	if ttl := h.mr.TTL(kv.SeenMsgKey(h.group.ID, srcBot, 10, 0)); ttl != 24*time.Hour {
		t.Fatalf("dedup ttl = %v", ttl)
	}
}

func TestDropReasons(t *testing.T) {
	t.Run("not_serving unregistered", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, noExclude())
		if err := h.svc.Accept(context.Background(), intake.Source{BotID: srcBot}, -999, material.Snapshot{Event: material.EventMessage, Message: msg(1, user(1, false))}); err != nil {
			t.Fatal(err)
		}
		if h.lastReason() != intake.ReasonNotServing || len(h.q.tasks) != 0 {
			t.Fatalf("reason = %q", h.lastReason())
		}
	})
	t.Run("not_serving", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, noExclude())
		h.serving.off = true
		h.accept(t, msg(1, user(1, false)))
		if h.lastReason() != intake.ReasonNotServing || len(h.q.tasks) != 0 {
			t.Fatalf("reason = %q", h.lastReason())
		}
	})
	t.Run("not_serving other bot", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, noExclude())
		m := msg(1, user(1, false))
		snap := material.Snapshot{V: 1, Event: material.EventMessage, Chat: material.Chat{ID: chatID, Type: "supergroup"}, Message: m}
		if err := h.svc.Accept(context.Background(), intake.Source{BotID: srcBot + 1}, chatID, snap); err != nil {
			t.Fatal(err)
		}
		if h.lastReason() != intake.ReasonNotServing || len(h.q.tasks) != 0 {
			t.Fatalf("reason = %q", h.lastReason())
		}
		if keys := h.mr.Keys(); len(keys) != 0 {
			t.Fatalf("keys written before the bot check: %v", keys)
		}
	})
	t.Run("no_blueprint", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, nodes.DefaultSourceConfig(nodes.EventMemberJoin))
		h.accept(t, msg(1, user(1, false)))
		if h.lastReason() != intake.ReasonNoBlueprint {
			t.Fatalf("reason = %q", h.lastReason())
		}
	})
	t.Run("excluded", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, nodes.DefaultSourceConfig(nodes.EventMessage))
		h.accept(t, msg(1, user(9, true)))
		if h.lastReason() != intake.ReasonExcluded || len(h.q.tasks) != 0 {
			t.Fatalf("reason = %q", h.lastReason())
		}
	})
	t.Run("duplicate", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, noExclude())
		h.accept(t, msg(1, user(1, false)))
		h.accept(t, msg(1, user(1, false)))
		if h.lastReason() != intake.ReasonDuplicate || len(h.q.tasks) != 1 {
			t.Fatalf("reason = %q, tasks = %d", h.lastReason(), len(h.q.tasks))
		}
	})
	t.Run("stage_failed", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, noExclude())
		h.stage.on = true
		h.accept(t, msg(1, user(1, false)))
		if !slices.Equal(h.log.steps, []string{intake.ReasonStageFailed}) || len(h.q.tasks) != 0 {
			t.Fatalf("steps = %v", h.log.steps)
		}
		if h.mr.Exists(kv.SeenMsgKey(h.group.ID, srcBot, 1, 0)) {
			t.Fatal("dedup key kept")
		}
	})
	t.Run("enqueue_failed", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, noExclude())
		h.q.err = errors.New("down")
		h.accept(t, msg(1, user(1, false)))
		if !slices.Equal(h.log.steps, []string{intake.ReasonEnqueueFailed}) {
			t.Fatalf("steps = %v", h.log.steps)
		}
		if h.mr.Exists(kv.SeenMsgKey(h.group.ID, srcBot, 1, 0)) {
			t.Fatal("dedup key kept")
		}
		h.q.err = nil
		h.accept(t, msg(1, user(1, false)))
		if len(h.q.tasks) != 1 {
			t.Fatal("redelivery not accepted")
		}
	})
}

func TestExcludeSwitches(t *testing.T) {
	admin := msg(1, user(7, false))
	bot := msg(2, user(8, true))
	fwd := msg(3, user(777000, false))
	fwd.SenderChat = &material.Chat{ID: -500, Type: "channel"}
	fwd.IsAutomaticForward = true
	cases := []struct {
		name string
		ex   nodes.Exclude
		m    *material.Message
		want bool
	}{
		{"admins on", nodes.Exclude{Admins: true}, admin, false},
		{"admins off", nodes.Exclude{}, admin, true},
		{"bots on", nodes.Exclude{Bots: true}, bot, false},
		{"bots off", nodes.Exclude{}, bot, true},
		{"forwards on", nodes.Exclude{ChannelForwards: true}, fwd, false},
		{"forwards off", nodes.Exclude{}, fwd, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			src := noExclude()
			src.Exclude = c.ex
			h.blueprint(t, src)
			h.accept(t, c.m)
			if got := len(h.q.tasks) == 1; got != c.want {
				t.Fatalf("accepted = %v, reason = %q", got, h.lastReason())
			}
		})
	}
}

func TestSenderFacts(t *testing.T) {
	anon := msg(1, &material.Person{ID: 1087968824, Name: "Group", IsBot: true})
	anon.SenderChat = &material.Chat{ID: chatID, Type: "supergroup"}
	linked := msg(2, &material.Person{ID: 136817688, Name: "Channel", IsBot: true})
	linked.SenderChat = &material.Chat{ID: -500, Type: "channel"}

	t.Run("anonymous admin is admin", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, nodes.EventSourceConfig{Event: nodes.EventMessage, Exclude: nodes.Exclude{Admins: true}})
		h.accept(t, anon)
		if h.lastReason() != intake.ReasonExcluded {
			t.Fatalf("reason = %q", h.lastReason())
		}
	})
	t.Run("anonymous admin is not a bot", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, nodes.EventSourceConfig{Event: nodes.EventMessage, Exclude: nodes.Exclude{Bots: true}})
		h.accept(t, anon)
		if f := h.staged(t).Facts.Message; !f.SenderIsAdmin || f.SenderIsBot {
			t.Fatalf("facts = %+v", f)
		}
	})
	t.Run("linked channel is not admin", func(t *testing.T) {
		h := newHarness(t)
		h.blueprint(t, nodes.EventSourceConfig{Event: nodes.EventMessage, Exclude: nodes.Exclude{Admins: true, Bots: true}})
		h.accept(t, linked)
		if f := h.staged(t).Facts.Message; f.SenderIsAdmin || f.SenderIsBot {
			t.Fatalf("facts = %+v", f)
		}
	})
}

func TestEdits(t *testing.T) {
	edited := msg(5, user(1, false))
	edited.EditDate = 99

	h := newHarness(t)
	h.blueprint(t, noExclude())
	h.accept(t, edited)
	if h.lastReason() != intake.ReasonExcluded {
		t.Fatalf("reason = %q", h.lastReason())
	}

	h = newHarness(t)
	src := noExclude()
	src.Edits = true
	h.blueprint(t, src)
	h.accept(t, edited)
	h.staged(t)
	if !h.mr.Exists(kv.SeenMsgKey(h.group.ID, srcBot, 5, 99)) {
		t.Fatal("dedup key missing edit date")
	}
}

func TestAdminFactWithoutExclusion(t *testing.T) {
	h := newHarness(t)
	h.blueprint(t, noExclude())
	h.accept(t, msg(1, user(7, false)))
	if h.lookups != 1 || !h.staged(t).Facts.Message.SenderIsAdmin {
		t.Fatalf("lookups = %d", h.lookups)
	}
}

func (h *harness) join(t *testing.T, j material.Join) {
	t.Helper()
	if err := h.svc.Accept(context.Background(), intake.Source{BotID: srcBot}, chatID, material.Snapshot{V: 1, Event: material.EventMemberJoin, Chat: material.Chat{ID: chatID, Type: "supergroup"}, Join: &j}); err != nil {
		t.Fatal(err)
	}
}

func joinOf(member, actor int64, bot bool) material.Join {
	return material.Join{Date: 100, Member: material.Person{ID: member, Name: "m", IsBot: bot}, Actor: material.Person{ID: actor, Name: "a"}}
}

func TestJoinFacts(t *testing.T) {
	viaRequest := joinOf(20, 7, false)
	viaRequest.ViaJoinRequest = true
	viaLink := joinOf(20, 7, false)
	viaLink.InviteLink = &material.InviteLink{Creator: material.Person{ID: 7}}
	cases := []struct {
		name string
		j    material.Join
		want nodes.JoinFacts
	}{
		{"self", joinOf(20, 20, false), nodes.JoinFacts{}},
		{"added by admin", joinOf(20, 7, false), nodes.JoinFacts{AddedByAdmin: true}},
		{"added by member", joinOf(20, 30, false), nodes.JoinFacts{}},
		{"approved request", viaRequest, nodes.JoinFacts{}},
		{"invite link", viaLink, nodes.JoinFacts{}},
		{"bot", joinOf(21, 30, true), nodes.JoinFacts{MemberIsBot: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.blueprint(t, nodes.EventSourceConfig{Event: nodes.EventMemberJoin, Exclude: nodes.Exclude{AddedByAdmins: true}})
			src := nodes.EventSourceConfig{Event: nodes.EventMemberJoin}
			h.blueprint(t, src)
			h.join(t, c.j)
			s := h.staged(t)
			if s.Snapshot.Join == nil || s.Facts.Join == nil || *s.Facts.Join != c.want || s.Facts.Message != nil {
				t.Fatalf("staged = %+v facts = %+v", s, s.Facts.Join)
			}
		})
	}
}

func TestJoinExcludeAndDedup(t *testing.T) {
	h := newHarness(t)
	h.blueprint(t, nodes.DefaultSourceConfig(nodes.EventMemberJoin))
	h.join(t, joinOf(20, 7, false))
	if h.lastReason() != intake.ReasonExcluded || h.lookups != 1 {
		t.Fatalf("reason = %q lookups = %d", h.lastReason(), h.lookups)
	}
	h.join(t, joinOf(21, 30, true))
	if h.lastReason() != intake.ReasonExcluded {
		t.Fatalf("reason = %q", h.lastReason())
	}

	h = newHarness(t)
	h.blueprint(t, nodes.EventSourceConfig{Event: nodes.EventMemberJoin})
	h.join(t, joinOf(20, 20, false))
	h.join(t, joinOf(20, 20, false))
	if h.lastReason() != intake.ReasonDuplicate || len(h.q.tasks) != 1 || h.lookups != 0 {
		t.Fatalf("reason = %q tasks = %d lookups = %d", h.lastReason(), len(h.q.tasks), h.lookups)
	}
	if ttl := h.mr.TTL(kv.SeenJoinKey(h.group.ID, 20, 100)); ttl != 24*time.Hour {
		t.Fatalf("dedup ttl = %v", ttl)
	}
	again := joinOf(20, 20, false)
	again.Date = 200
	h.join(t, again)
	if len(h.q.tasks) != 2 {
		t.Fatal("rejoin not accepted")
	}

	h = newHarness(t)
	h.blueprint(t, noExclude())
	h.join(t, joinOf(20, 20, false))
	if h.lastReason() != intake.ReasonNoBlueprint {
		t.Fatalf("reason = %q", h.lastReason())
	}
}

func (h *harness) joinRequest(t *testing.T, applicant, date int64) {
	t.Helper()
	snap := material.Snapshot{V: 1, Event: material.EventJoinRequest, Chat: material.Chat{ID: chatID, Type: "supergroup"},
		JoinRequest: &material.JoinRequest{Date: int(date), Applicant: material.Person{ID: applicant, Name: "u"}}}
	if err := h.svc.Accept(context.Background(), intake.Source{BotID: srcBot}, chatID, snap); err != nil {
		t.Fatal(err)
	}
}

func TestJoinRequestAcceptAndDedup(t *testing.T) {
	h := newHarness(t)
	h.blueprint(t, nodes.DefaultSourceConfig(nodes.EventMemberJoin))
	h.joinRequest(t, 201, 100)
	if h.lastReason() != intake.ReasonNoBlueprint || len(h.q.tasks) != 0 {
		t.Fatalf("reason = %q tasks = %d", h.lastReason(), len(h.q.tasks))
	}

	h = newHarness(t)
	h.blueprint(t, nodes.EventSourceConfig{Event: nodes.EventJoinRequest})
	h.joinRequest(t, 201, 100)
	h.joinRequest(t, 201, 100)
	if h.lastReason() != intake.ReasonDuplicate || h.lookups != 0 {
		t.Fatalf("reason = %q lookups = %d", h.lastReason(), h.lookups)
	}
	s := h.staged(t)
	if s.Snapshot.JoinRequest == nil || s.Snapshot.JoinRequest.Applicant.ID != 201 || s.Facts.Message != nil || s.Facts.Join != nil {
		t.Fatalf("staged = %+v", s)
	}
	if ttl := h.mr.TTL(kv.SeenJoinRequestKey(h.group.ID, 201, 100)); ttl != 24*time.Hour {
		t.Fatalf("dedup ttl = %v", ttl)
	}
	h.joinRequest(t, 201, 200)
	if len(h.q.tasks) != 2 {
		t.Fatal("new request not accepted")
	}
}

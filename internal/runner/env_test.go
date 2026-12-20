package runner

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/condexpr"
	"github.com/ordinary-yuyuko/rulegram/internal/grants"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

type fakeActions struct {
	reqs []actions.Request
	res  func(actions.Request) actions.Result
}

func (f *fakeActions) Do(_ context.Context, req actions.Request) actions.Result {
	f.reqs = append(f.reqs, req)
	return f.res(req)
}

func okUnless(failed int) func(actions.Request) actions.Result {
	return func(req actions.Request) actions.Result {
		if req.MessageID == failed {
			return actions.Result{Result: actions.ResultFailed, Reason: "no_delete_right"}
		}
		return actions.Result{Result: actions.ResultOK}
	}
}

func envFor(r *Runner, g *store.Group, task *taskState, tr *records.Trace) *env {
	return &env{r: r, group: g, task: task, tr: tr, taskID: tr.TaskID, groupID: g.ID}
}

func testGroup() *store.Group {
	return &store.Group{ID: 3, ChatID: -1001, Title: "G", Type: "supergroup", MuteChannelAsBan: true}
}

func TestTaskStateShared(t *testing.T) {
	fa := &fakeActions{res: okUnless(8)}
	r := New(Options{Actions: fa})
	g, task := testGroup(), newTaskState()
	first := envFor(r, g, task, &records.Trace{ID: "t1-5", TaskID: "t1", BlueprintID: 5})
	second := envFor(r, g, task, &records.Trace{ID: "t1-6", TaskID: "t1", BlueprintID: 6})
	ctx := context.Background()
	first.Act(ctx, actions.Request{Action: actions.ActionDeleteMessage, MessageID: 7})
	first.Act(ctx, actions.Request{Action: actions.ActionDeleteMessage, MessageID: 8})
	first.Act(ctx, actions.Request{Action: actions.ActionKick, MessageID: 9, Target: &actions.Target{ID: 1}})
	if !second.Deleted(7) || second.Deleted(8) || second.Deleted(9) {
		t.Fatalf("deleted %v", task.deleted)
	}
	other := envFor(r, g, newTaskState(), &records.Trace{ID: "t2-5", TaskID: "t2", BlueprintID: 5})
	if other.Deleted(7) {
		t.Fatal("task state leaked into another task")
	}
}

func TestActFillsRequest(t *testing.T) {
	fa := &fakeActions{res: okUnless(0)}
	r := New(Options{Actions: fa})
	e := envFor(r, testGroup(), newTaskState(), &records.Trace{ID: "t1-5", TaskID: "t1", BlueprintID: 5, BlueprintName: "bp", Version: 4})
	e.node = &blueprint.GraphNode{ID: "a1", Name: "踢"}
	e.Act(context.Background(), actions.Request{Action: actions.ActionBan, Target: &actions.Target{ID: 9, Name: "Alice"}})
	want := actions.Request{
		Action: actions.ActionBan, Target: &actions.Target{ID: 9, Name: "Alice"},
		Group:  actions.GroupInfo{ID: 3, ChatID: -1001, Type: "supergroup", Title: "G", MuteChannelAsBan: true},
		Source: actions.Source{Kind: store.ActionSourceBlueprint, BlueprintID: 5, BlueprintName: "bp", Version: 4, NodeID: "a1", NodeName: "踢", TaskID: "t1"},
	}
	if len(fa.reqs) != 1 || !reflect.DeepEqual(fa.reqs[0], want) {
		t.Fatalf("%+v", fa.reqs)
	}
	if gi := e.Group(); gi != (nodes.GroupInfo{ID: 3, ChatID: -1001, Type: "supergroup", Title: "G"}) {
		t.Fatalf("%+v", gi)
	}
}

func TestActionErrorCategory(t *testing.T) {
	err := fmt.Errorf("wrap: %w", &nodes.ActionError{Reason: "no_restrict_right", Raw: "x"})
	if got := classify(context.Background(), err); got != (records.StepError{Category: CategoryAction, Reason: "no_restrict_right"}) {
		t.Fatalf("%+v", got)
	}
	r := New(Options{Log: slog.New(slog.DiscardHandler)})
	tr := &records.Trace{}
	r.fail(tr, records.Step{NodeID: "a1"}, classify(context.Background(), err))
	r.finish(tr, &store.Blueprint{OnFailure: store.OnFailureStop}, false, r.o.Log)
	if !tr.StoppedFolder || tr.Outcome != records.OutcomeFailed {
		t.Fatalf("%+v", tr)
	}
}

func TestAdminsReadOnce(t *testing.T) {
	db := testdb.Open(t)
	g := &store.Group{ChatID: -1001, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	uname, lang := "alice", "en"
	if err := db.Create(&store.User{TelegramID: 9, LanguageCode: &lang, FirstLoginAt: time.Now(), LastLoginAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceGroupAdmins(context.Background(), db, g.ID, []store.GroupAdmin{
		{TelegramID: 9, AdminType: "creator", DisplayName: "Alice", Username: &uname},
		{TelegramID: 11, AdminType: "admin", DisplayName: "Bob"},
	}); err != nil {
		t.Fatal(err)
	}
	queries := 0
	count := func(*gorm.DB) { queries++ }
	if err := db.Callback().Query().After("gorm:query").Register("count_queries", count); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Row().After("gorm:row").Register("count_rows", count); err != nil {
		t.Fatal(err)
	}
	r := New(Options{DB: db})
	e := envFor(r, g, newTaskState(), &records.Trace{})
	want := []nodes.Admin{
		{TgID: 9, Name: "Alice", Username: "alice", Type: "creator", Language: "en"},
		{TgID: 11, Name: "Bob", Type: "admin"},
	}
	for range 3 {
		got, err := e.Admins(context.Background())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if queries != 1 {
		t.Fatalf("queries %d", queries)
	}
	if _, err := envFor(r, g, newTaskState(), &records.Trace{}).Admins(context.Background()); err != nil || queries != 2 {
		t.Fatalf("second execution: queries %d %v", queries, err)
	}
}

func TestRecordURL(t *testing.T) {
	r := New(Options{PublicURL: "https://rg.example.com/"})
	tr := &records.Trace{ID: "t1-5", TaskID: "t1", BlueprintID: 5}
	e := envFor(r, testGroup(), newTaskState(), tr)
	if got := e.RecordURL(); got != "" {
		t.Fatalf("%q", got)
	}
	tr.Records = append(tr.Records, records.RecordHit{NodeID: "r"})
	if got := e.RecordURL(); got != "https://rg.example.com/groups/3/records/by-trace/t1-5" {
		t.Fatalf("%q", got)
	}
}

func TestActionStepConversion(t *testing.T) {
	mid := 4410
	got := actionStep(&nodes.ActionTrace{Action: actions.ActionKick, Result: actions.ResultFailed, Reason: "no_restrict_right",
		Target: &actions.Target{ID: -1007, Name: "News", IsChannel: true}, MessageID: &mid,
		Recipients: []actions.RecipientResult{{Recipient: actions.Recipient{TgID: 9, Name: "A"}, Result: actions.ResultOK, Merged: 2}}})
	want := &records.ActionStep{Action: actions.ActionKick, Result: actions.ResultFailed, Reason: "no_restrict_right",
		Target: &records.ActionTarget{ID: -1007, Name: "News", Channel: true}, MessageID: &mid,
		Recipients: []records.ActionRecipient{{ID: 9, Name: "A", Result: actions.ResultOK, Merged: 2}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if s := actionStep(&nodes.ActionTrace{Action: actions.ActionSendMessage}); s.Result != "" {
		t.Fatal("render failure must leave result empty")
	}
	after, reply := 60, 77
	got = actionStep(&nodes.ActionTrace{Action: actions.ActionSendMessage, Result: actions.ResultOK, MessageID: &mid,
		Text: "hi", Truncated: true, ReplyTo: &reply, DeleteAfter: &after,
		Reads:    []condexpr.Read{{Path: "src.reply_sender.name", Nil: true, NilAt: "src.reply_sender"}},
		Error:    &condexpr.Issue{Code: "expr_runtime", From: 2, To: 5},
		Mentions: []actions.Mention{{TgID: 201, Name: "Ann"}, {TgID: -1007, Name: "News", IsChannel: true}, {Username: "someone"}}})
	want = &records.ActionStep{Action: actions.ActionSendMessage, Result: actions.ResultOK, MessageID: &mid,
		Text: "hi", Truncated: true, ReplyTo: &reply, DeleteAfter: &after,
		Reads:    []records.Read{{Path: "src.reply_sender.name", Nil: true, NilAt: "src.reply_sender"}},
		Error:    &records.ExprIssue{Code: "expr_runtime", From: 2, To: 5},
		Mentions: []records.ActionMention{{ID: 201, Name: "Ann"}, {ID: -1007, Name: "News", Channel: true}, {Username: "someone"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestEnrichmentStates(t *testing.T) {
	items := []struct {
		item grants.Item
		on   func(*nodes.EventSourceConfig)
		ok   func(*grants.Set)
		got  func(records.Enrichment) string
	}{
		{grants.References, func(c *nodes.EventSourceConfig) { c.References = true }, func(s *grants.Set) { s.References = true }, func(e records.Enrichment) string { return e.References }},
		{grants.PublicPages, func(c *nodes.EventSourceConfig) { c.PublicPages = true }, func(s *grants.Set) { s.PublicPages = true }, func(e records.Enrichment) string { return e.PublicPages }},
		{grants.Images, func(c *nodes.EventSourceConfig) { c.Images = true }, func(s *grants.Set) { s.Images = true }, func(e records.Enrichment) string { return e.Images }},
		{grants.PersonalChannel, func(c *nodes.EventSourceConfig) { c.PersonalChannel = true }, func(s *grants.Set) { s.PersonalChannel = true }, func(e records.Enrichment) string { return e.PersonalChannel }},
	}
	combos := []struct {
		switchOn, granted bool
		want              string
	}{
		{false, false, records.EnrichmentOff},
		{false, true, records.EnrichmentOff},
		{true, false, records.EnrichmentNotGranted},
		{true, true, records.EnrichmentOn},
	}
	for _, it := range items {
		for _, c := range combos {
			t.Run(fmt.Sprintf("%s/%v/%v", it.item, c.switchOn, c.granted), func(t *testing.T) {
				src := nodes.EventSourceConfig{Event: nodes.EventMessage}
				var set grants.Set
				if c.switchOn {
					it.on(&src)
				}
				if c.granted {
					it.ok(&set)
				}
				task := newTaskState()
				task.grants = set
				tr := &records.Trace{}
				e := envFor(New(Options{}), testGroup(), task, tr)
				e.src = src
				e.startEnrichment()
				if tr.Enrichment == nil || it.got(*tr.Enrichment) != c.want {
					t.Fatalf("%+v", tr.Enrichment)
				}
				if e.on(it.item) != (c.want == records.EnrichmentOn) {
					t.Fatal("on disagrees with trace")
				}
				for _, other := range items {
					if other.item != it.item && other.got(*tr.Enrichment) != records.EnrichmentOff {
						t.Fatalf("%s: %+v", other.item, tr.Enrichment)
					}
				}
			})
		}
	}
}

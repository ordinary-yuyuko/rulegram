package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/actions"
	"github.com/madousho-ai/rulegram/internal/blueprint"
	"github.com/madousho-ai/rulegram/internal/condexpr"
	"github.com/madousho-ai/rulegram/internal/enrich"
	"github.com/madousho-ai/rulegram/internal/grants"
	"github.com/madousho-ai/rulegram/internal/groupkv"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/llmupstreams"
	"github.com/madousho-ai/rulegram/internal/material"
	"github.com/madousho-ai/rulegram/internal/nodes"
	"github.com/madousho-ai/rulegram/internal/profiles"
	"github.com/madousho-ai/rulegram/internal/records"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/telegram"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
	"github.com/madousho-ai/rulegram/internal/tmepage"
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
	r.finish(tr, &store.Blueprint{OnFailure: store.OnFailureStop}, false, nil, r.o.Log)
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
	sink := "r"
	tr.Recorded = &sink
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
		Mentions: []actions.Mention{{TgID: 201, Name: "Ann", Source: actions.MentionEvent}, {TgID: -1007, Name: "News", IsChannel: true, Source: actions.MentionAdmins}, {Username: "someone", Source: actions.MentionFixed}}})
	want = &records.ActionStep{Action: actions.ActionSendMessage, Result: actions.ResultOK, MessageID: &mid,
		Text: "hi", Truncated: true, ReplyTo: &reply, DeleteAfter: &after,
		Reads:    []records.Read{{Path: "src.reply_sender.name", Nil: true, NilAt: "src.reply_sender"}},
		Error:    &records.ExprIssue{Code: "expr_runtime", From: 2, To: 5},
		Mentions: []records.ActionMention{{ID: 201, Name: "Ann", Source: "event"}, {ID: -1007, Name: "News", Channel: true, Source: "admins"}, {Username: "someone", Source: "fixed"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestActionStepAttempts(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	a := []actions.Attempt{
		{StartedAt: at, Duration: 12 * time.Millisecond, Outcome: "telegram_rate_limited", RetryAfter: 1500 * time.Millisecond},
		{StartedAt: at.Add(time.Second), Duration: 3 * time.Millisecond, Outcome: "telegram_rate_limited", Stop: actions.StopRetriesExhausted},
	}
	ra := int64(1500)
	want := []records.Attempt{
		{StartedAt: at, DurationMS: 12, Outcome: "telegram_rate_limited", RetryAfterMS: &ra},
		{StartedAt: at.Add(time.Second), DurationMS: 3, Outcome: "telegram_rate_limited", Stop: actions.StopRetriesExhausted},
	}
	got := actionStep(&nodes.ActionTrace{Action: actions.ActionBan, Result: actions.ResultFailed, Attempts: a})
	if !reflect.DeepEqual(got.Attempts, want) {
		t.Fatalf("step %+v", got.Attempts)
	}
	got = actionStep(&nodes.ActionTrace{Action: actions.ActionDMAdmins, Result: actions.ResultOK,
		Recipients: []actions.RecipientResult{{Recipient: actions.Recipient{TgID: 1}, Result: actions.ResultOK, Attempts: a[:1]}, {Recipient: actions.Recipient{TgID: 2}, Result: actions.ResultOK}}})
	if got.Attempts != nil || !reflect.DeepEqual(got.Recipients[0].Attempts, want[:1]) || got.Recipients[1].Attempts != nil {
		t.Fatalf("dm %+v", got)
	}
	for _, x := range append(got.Recipients[0].Attempts, want...) {
		if x.Requests != nil || x.WaitedMS != nil {
			t.Fatalf("requests/waited must stay empty %+v", x)
		}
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

type refTG struct {
	lookups []string
	refs    map[string]telegram.Reference
	bios    map[int64]string
	failed  map[string]bool
}

func (f *refTG) GetUserProfile(_ context.Context, id int64) (telegram.Profile, string, error) {
	bio, ok := f.bios[id]
	if !ok {
		return telegram.Profile{}, telegram.ProfileNotFound, nil
	}
	return telegram.Profile{ID: id, Type: "private", Bio: bio}, telegram.ProfileOK, nil
}

func (f *refTG) LookupUsername(_ context.Context, name string) (telegram.Reference, string, error) {
	f.lookups = append(f.lookups, name)
	if f.failed[name] {
		return telegram.Reference{}, telegram.ProfileFailed, nil
	}
	r, ok := f.refs[name]
	if !ok {
		return telegram.Reference{}, telegram.ProfileNotFound, nil
	}
	return r, telegram.ProfileOK, nil
}

func (f *refTG) DownloadFile(context.Context, material.File, int64) ([]byte, telegram.FileStatus, error) {
	return nil, telegram.FileStatus(""), nil
}

type refPages struct {
	calls []string
	pages map[string]tmepage.Page
}

func (f *refPages) Fetch(_ context.Context, url string) (tmepage.Page, tmepage.Status) {
	f.calls = append(f.calls, url)
	p, ok := f.pages[url]
	if !ok {
		return tmepage.Page{}, tmepage.StatusNotFound
	}
	return p, tmepage.StatusOK
}

type refFixture struct {
	r     *Runner
	tg    *refTG
	pages *refPages
}

func newRefFixture(t *testing.T, budget enrich.Budget) *refFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	tg := &refTG{refs: map[string]telegram.Reference{
		"ch_a": {ID: -100, Username: "ch_a", Name: "Chan A", Bio: "contact @ch_b", Kind: telegram.ReferenceChannel},
		"ch_b": {ID: -101, Username: "ch_b", Name: "Chan B", Bio: "more @ch_c", Kind: telegram.ReferenceChannel},
		"ch_c": {ID: -102, Username: "ch_c", Name: "Chan C", Kind: telegram.ReferenceChannel},
	}, bios: map[int64]string{9: "see @ch_b", 5: "join @ch_a"}, failed: map[string]bool{"broken": true}}
	pg := &refPages{pages: map[string]tmepage.Page{}}
	ps := profiles.New(profiles.Options{DB: testdb.Open(t), KV: kv.NewStore(rc), Fetchers: map[profiles.Kind]profiles.Fetcher{
		profiles.KindSender:     profiles.SenderFetcher{TG: tg},
		profiles.KindReference:  profiles.ReferenceFetcher{TG: tg},
		profiles.KindPublicPage: profiles.PublicPageFetcher{Pages: pg},
	}})
	r := New(Options{Enrich: enrich.New(enrich.Options{Profiles: ps, Telegram: tg, Pages: pg, Budget: budget})})
	return &refFixture{r: r, tg: tg, pages: pg}
}

func (f *refFixture) task(set grants.Set) *taskState {
	ts := newTaskState()
	ts.session = f.r.o.Enrich.Session()
	ts.grants = set
	return ts
}

func (f *refFixture) env(task *taskState, src nodes.EventSourceConfig, id int64) (*env, *records.Trace) {
	tr := &records.Trace{ID: fmt.Sprintf("t1-%d", id), TaskID: "t1", BlueprintID: id}
	e := envFor(f.r, testGroup(), task, tr)
	e.src = src
	e.startEnrichment()
	return e, tr
}

func refSnap(text string) material.Snapshot {
	return material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: -1001, Type: "supergroup"},
		Message: &material.Message{ID: 7, From: &material.Person{ID: 9, Name: "Alice"}, Text: material.OptString(text)}}
}

func allGrants() grants.Set {
	return grants.Set{References: true, PublicPages: true, Images: true, PersonalChannel: true}
}

func TestEnrichReferencesOnOff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		on, ok  bool
		wantRef bool
	}{
		{"on", true, true, true},
		{"off", false, true, false},
		{"not_granted", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefFixture(t, enrich.Budget{})
			set := allGrants()
			set.References = tc.ok
			e, tr := f.env(f.task(set), nodes.EventSourceConfig{Event: nodes.EventMessage, References: tc.on}, 5)
			got := e.Enrich(context.Background(), refSnap("hi @ch_a"), []string{"message"}, llmupstreams.LLMUpstreamRef{})
			if tc.wantRef {
				p := got.Extra.References["username:ch_a"]
				if p == nil || p.Name != "Chan A" || len(p.Links) != 1 || p.Links[0].Text != "@ch_b" {
					t.Fatalf("refs %+v", got.Extra.References)
				}
				mat, _ := material.Render(refSnap("hi @ch_a"), []string{"message"}, got.Extra)
				if !strings.Contains(string(mat), `"profile"`) {
					t.Fatalf("material %s", mat)
				}
				if len(tr.Profiles) != 0 || len(e.profiles) < 2 || e.profiles[0].Kind != string(profiles.KindReference) || e.profiles[0].Target != "ch_a" {
					t.Fatalf("profiles %+v", e.profiles)
				}
				return
			}
			if got.Extra.References != nil || got.Extra.BioLinks != nil || len(f.tg.lookups) != 0 || len(e.profiles) != 0 {
				t.Fatalf("got %+v lookups %v profiles %+v", got.Extra, f.tg.lookups, e.profiles)
			}
			mat, _ := material.Render(refSnap("hi @ch_a"), []string{"message"}, got.Extra)
			if strings.Contains(string(mat), `"profile"`) {
				t.Fatalf("material %s", mat)
			}
		})
	}
}

func TestEnrichTwoBlueprintsDiffer(t *testing.T) {
	f := newRefFixture(t, enrich.Budget{})
	task := f.task(allGrants())
	a, _ := f.env(task, nodes.EventSourceConfig{Event: nodes.EventMessage, References: true}, 5)
	b, _ := f.env(task, nodes.EventSourceConfig{Event: nodes.EventMessage}, 6)
	c, _ := f.env(task, nodes.EventSourceConfig{Event: nodes.EventMessage, References: true}, 7)
	ctx := context.Background()
	snap := refSnap("hi @ch_a")
	if got := a.Enrich(ctx, snap, []string{"message"}, llmupstreams.LLMUpstreamRef{}); got.Extra.References["username:ch_a"] == nil {
		t.Fatal("A has no profile")
	}
	if got := b.Enrich(ctx, snap, []string{"message"}, llmupstreams.LLMUpstreamRef{}); got.Extra.References != nil || len(b.profiles) != 0 {
		t.Fatalf("B %+v %+v", got.Extra, b.profiles)
	}
	n := len(f.tg.lookups)
	if got := c.Enrich(ctx, snap, []string{"message"}, llmupstreams.LLMUpstreamRef{}); got.Extra.References["username:ch_a"] == nil {
		t.Fatal("C has no profile")
	}
	if len(f.tg.lookups) != n || len(c.profiles) == 0 || c.profiles[0].Source != records.SourceTask {
		t.Fatalf("lookups %v profiles %+v", f.tg.lookups, c.profiles)
	}
}

func TestEnrichBioTargets(t *testing.T) {
	for _, bioOn := range []bool{true, false} {
		t.Run(fmt.Sprint(bioOn), func(t *testing.T) {
			f := newRefFixture(t, enrich.Budget{})
			e, _ := f.env(f.task(allGrants()), nodes.EventSourceConfig{Event: nodes.EventMessage, References: true, SenderProfile: bioOn}, 5)
			got := e.Enrich(context.Background(), refSnap("plain"), []string{"message", "sender"}, llmupstreams.LLMUpstreamRef{})
			links := got.Extra.BioLinks["sender"]
			if bioOn {
				if len(links) != 1 || links[0].Text != "@ch_b" || links[0].Profile == nil || links[0].Profile.Name != "Chan B" {
					t.Fatalf("links %+v", got.Extra.BioLinks)
				}
				mat, _ := material.Render(refSnap("plain"), []string{"message", "sender"}, got.Extra)
				if !strings.Contains(string(mat), `"links":[{"text":"@ch_b"`) {
					t.Fatalf("material %s", mat)
				}
				return
			}
			if len(links) != 0 || len(f.tg.lookups) != 0 {
				t.Fatalf("links %+v lookups %v", got.Extra.BioLinks, f.tg.lookups)
			}
		})
	}
}

func TestEnrichPublicPagesNeedReferences(t *testing.T) {
	f := newRefFixture(t, enrich.Budget{})
	e, _ := f.env(f.task(allGrants()), nodes.EventSourceConfig{Event: nodes.EventMessage, PublicPages: true}, 5)
	got := e.Enrich(context.Background(), refSnap("join t.me/+AbCdEf"), []string{"message"}, llmupstreams.LLMUpstreamRef{})
	if got.Extra.References != nil || len(f.pages.calls) != 0 || len(f.tg.lookups) != 0 {
		t.Fatalf("%+v pages %v", got.Extra, f.pages.calls)
	}
}

func TestEnrichTraceKindsAndWarnings(t *testing.T) {
	f := newRefFixture(t, enrich.Budget{Lookups: 2, Window: 10 * time.Second, PerLookup: 5 * time.Second, Images: 10 * time.Second})
	f.pages.pages["https://t.me/+AbCdEf"] = tmepage.Page{Title: "Inv", Description: "invite page", Kind: "group"}
	e, _ := f.env(f.task(allGrants()), nodes.EventSourceConfig{Event: nodes.EventMessage, References: true, PublicPages: true}, 5)
	snap := refSnap("t.me/+AbCdEf @broken @ch_c @nobody")
	got := e.Enrich(context.Background(), snap, []string{"message"}, llmupstreams.LLMUpstreamRef{})
	byKey := map[string]records.ProfileUse{}
	for _, u := range e.profiles {
		byKey[u.Kind+"|"+u.Target] = u
	}
	if u := byKey["reference|invite:AbCdEf"]; u.Status != records.StatusUnsupported || u.Source != "" {
		t.Fatalf("invite %+v (%+v)", u, e.profiles)
	}
	if u := byKey["public_page|https://t.me/+AbCdEf"]; u.Status != records.StatusOK || u.Source != records.SourceFetched {
		t.Fatalf("page %+v (%+v)", u, e.profiles)
	}
	if u := byKey["reference|broken"]; u.Status != records.StatusFailed {
		t.Fatalf("broken %+v (%+v)", u, e.profiles)
	}
	if u := byKey["reference|nobody"]; u.Status != records.StatusOverBudget || u.Source != "" {
		t.Fatalf("over budget %+v (%+v)", u, e.profiles)
	}
	if got.Extra.References["username:nobody"] != nil || got.Extra.References["invite:AbCdEf"] == nil {
		t.Fatalf("refs %+v", got.Extra.References)
	}
}

func TestEnrichMemberBio(t *testing.T) {
	f := newRefFixture(t, enrich.Budget{})
	e, _ := f.env(f.task(allGrants()), nodes.EventSourceConfig{Event: nodes.EventMemberJoin, References: true, SenderProfile: true}, 5)
	snap := material.Snapshot{V: material.SchemaVersion, Event: material.EventMemberJoin, Chat: material.Chat{ID: -1001},
		Join: &material.Join{Member: material.Person{ID: 5}, Actor: material.Person{ID: 5}}}
	got := e.Enrich(context.Background(), snap, []string{"member"}, llmupstreams.LLMUpstreamRef{})
	if l := got.Extra.BioLinks["member"]; len(l) != 1 || l[0].Profile == nil || l[0].Profile.Name != "Chan A" {
		t.Fatalf("join %+v", got.Extra.BioLinks)
	}
	jr := material.Snapshot{V: material.SchemaVersion, Event: material.EventJoinRequest, Chat: material.Chat{ID: -1001},
		JoinRequest: &material.JoinRequest{Applicant: material.Person{ID: 201}, Bio: "dm @ch_c"}}
	e2, _ := f.env(f.task(allGrants()), nodes.EventSourceConfig{Event: nodes.EventJoinRequest, References: true, SenderProfile: true}, 6)
	got = e2.Enrich(context.Background(), jr, []string{"member", "join_request"}, llmupstreams.LLMUpstreamRef{})
	mat, _ := material.Render(jr, []string{"member", "join_request"}, got.Extra)
	if l := got.Extra.BioLinks["member"]; len(l) != 1 || l[0].Profile == nil || !strings.Contains(string(mat), `"links"`) {
		t.Fatalf("join request %+v %s", got.Extra.BioLinks, mat)
	}
}

func TestEnvKV(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	g := &store.Group{ChatID: -1001, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := store.CreateGroup(ctx, db, g); err != nil {
		t.Fatal(err)
	}
	r := New(Options{DB: db, GroupKV: groupkv.New(groupkv.Options{DB: db})})
	e := envFor(r, g, newTaskState(), &records.Trace{ID: "t1-1", TaskID: "t1", BlueprintID: 1})
	cmd, _ := groupkv.Parse("INCR warn:42", true)
	req := nodes.KVRequest{Cmd: cmd, Args: [][]byte{[]byte("warn:42")}, MaxWait: 10 * time.Second}
	for want := int64(1); want <= 2; want++ {
		out, err := e.KV(ctx, req)
		if err != nil || out.Result.Fields["value"] != want || out.Waited != 0 || out.DryRun {
			t.Fatalf("INCR %d: %+v %v", want, out, err)
		}
	}
	if err := db.Model(&store.Group{}).Where("id = ?", g.ID).Update("kv_disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	_, err := e.KV(ctx, req)
	var ge *groupkv.Error
	if !errors.As(err, &ge) || ge.Reason != groupkv.ReasonDisabled {
		t.Fatalf("disabled: %v", err)
	}
}

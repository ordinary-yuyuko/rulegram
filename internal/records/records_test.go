package records_test

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

func msgTrace(chat material.Chat, text string) records.Trace {
	return records.Trace{
		V: records.TraceVersion, ID: "t1-5", TaskID: "t1", Event: material.EventMessage, Trigger: records.TriggerAuto,
		Outcome:  records.OutcomeEnded,
		Recorded: new("r1"),
		Labels:   []string{"first", "ad"},
		Snapshot: material.Snapshot{V: 1, Event: material.EventMessage, Chat: chat, Message: &material.Message{ID: 42, Text: material.OptString(text), From: &material.Person{ID: 111, Name: "Alice", Username: new("alice")}}},
		Profiles: []records.ProfileUse{},
		Steps: []records.Step{
			{NodeID: "src", Kind: "event_source", Name: "消息源", Status: records.StatusOK, Port: new("out")},
			{NodeID: "k", Kind: "decision", Name: "金钱", Status: records.StatusOK, Port: new("out"), Decision: &records.DecisionStep{
				Model: "m", Requests: 1, Material: json.RawMessage(`{}`), Missing: []records.Missing{},
				Answers: map[string]records.Answer{"money": {Yes: new(true), Probability: new(0.93)}, "kind": {Choice: "spam"}, "x": {Uncertain: true}, "y": {Yes: new(false)}},
			}},
			{NodeID: "k2", Kind: "decision", Name: "失败", Status: records.StatusFailed, Error: &records.StepError{Category: "upstream", Reason: "timeout"}, Decision: &records.DecisionStep{}},
			{NodeID: "c1", Kind: "condition", Name: "条件", Status: records.StatusOK, Port: new("yes"), Condition: &records.ConditionStep{Expr: "k.money.prob >= 0.5", Result: new(true), Reads: []records.Read{{Path: "k.money.prob", Value: 0.93}}}},
			{NodeID: "r1", Kind: "record_sink", Name: "记录", Status: records.StatusOK, Port: new("out")},
		},
	}
}

func TestBuildSummary(t *testing.T) {
	super := material.Chat{ID: -1001234567890, Type: "supergroup"}
	s := records.BuildSummary(msgTrace(super, "看看 这个"), super)
	if s.Excerpt != "看看 这个" || s.Subject == nil || s.Subject.Name != "Alice" || *s.Subject.Username != "alice" {
		t.Fatalf("summary: %+v", s)
	}
	if s.Link == nil || *s.Link != "https://t.me/c/1234567890/42" {
		t.Fatalf("link: %v", s.Link)
	}
	want := map[string]string{"money": "yes", "kind": "spam", "x": "uncertain", "y": "no"}
	if len(s.Answers) != 4 {
		t.Fatalf("answers: %+v", s.Answers)
	}
	for _, a := range s.Answers {
		if a.Node != "金钱" || want[a.Question] != a.Answer {
			t.Fatalf("answer: %+v", a)
		}
	}

	if s.Failed == nil || *s.Failed != (records.FailedSummary{Node: "失败", Category: "upstream", Reason: "timeout"}) {
		t.Fatalf("failed: %+v", s.Failed)
	}
	ok := msgTrace(super, "hi")
	ok.Steps = append(ok.Steps[:2], ok.Steps[3:]...)
	if s := records.BuildSummary(ok, super); s.Failed != nil {
		t.Fatalf("not failed: %+v", s.Failed)
	}

	pubName := "pubgroup"
	pub := material.Chat{ID: -1001234567890, Type: "supergroup", Username: &pubName}
	if s := records.BuildSummary(msgTrace(pub, "hi"), pub); s.Link == nil || *s.Link != "https://t.me/pubgroup/42" {
		t.Fatalf("public link: %v", s.Link)
	}

	basic := material.Chat{ID: -555, Type: "group"}
	if s := records.BuildSummary(msgTrace(basic, "hi"), basic); s.Link != nil {
		t.Fatalf("group link: %v", *s.Link)
	}

	long := strings.Repeat("字", 150)
	if s := records.BuildSummary(msgTrace(super, long), super); s.Excerpt != strings.Repeat("字", 100) {
		t.Fatalf("excerpt runes: %d", len([]rune(s.Excerpt)))
	}

	tr := msgTrace(super, "")
	tr.Snapshot.Message.Media = []material.Media{{Type: "photo"}}
	if s := records.BuildSummary(tr, super); s.Excerpt != "[photo]" {
		t.Fatalf("media excerpt: %q", s.Excerpt)
	}
	tr.Snapshot.Message.Caption = "cap"
	if s := records.BuildSummary(tr, super); s.Excerpt != "cap" {
		t.Fatalf("caption excerpt: %q", s.Excerpt)
	}

	join := records.Trace{Event: material.EventMemberJoin, Snapshot: material.Snapshot{Event: material.EventMemberJoin, Chat: super,
		Join: &material.Join{Member: material.Person{ID: 9, Name: "Bob"}}}}
	if s := records.BuildSummary(join, super); s.Excerpt != "Bob" || s.Subject.Name != "Bob" || s.Link != nil {
		t.Fatalf("join: %+v", s)
	}

	jr := records.Trace{Event: material.EventJoinRequest, Snapshot: material.Snapshot{Event: material.EventJoinRequest, Chat: super,
		JoinRequest: &material.JoinRequest{Applicant: material.Person{ID: 201, Name: "张三", Username: new("zs")}, Bio: "代发"}}}
	if s := records.BuildSummary(jr, super); s.Excerpt != "张三" || s.Subject == nil || s.Subject.Name != "张三" || *s.Subject.Username != "zs" || s.Link != nil {
		t.Fatalf("join request: %+v", s)
	}
}

func TestBuildSummaryCap(t *testing.T) {
	super := material.Chat{ID: -1001, Type: "supergroup"}
	tr := msgTrace(super, strings.Repeat("长", 100))
	answers := map[string]records.Answer{}
	for i := range 60 {
		answers["question_"+strings.Repeat("q", 10)+string(rune('A'+i))] = records.Answer{Yes: new(true), Probability: new(0.5)}
	}
	tr.Steps[1].Decision.Answers = answers
	s := records.BuildSummary(tr, super)
	b, _ := json.Marshal(s)
	if len(b) > records.SummaryMaxBytes {
		t.Fatalf("summary %d bytes", len(b))
	}
	if s.Failed == nil || s.Failed.Reason != "timeout" {
		t.Fatalf("failed dropped by cap: %+v", s.Failed)
	}
	if s.Excerpt != "" || len(s.Answers) == 0 || len(s.Answers) >= 60 {
		t.Fatalf("excerpt %q, answers %d", s.Excerpt, len(s.Answers))
	}
	if !strings.HasSuffix(s.Answers[0].Question, "A") {
		t.Fatalf("dropped from the front: %+v", s.Answers[0])
	}

	tr = msgTrace(super, strings.Repeat("长", 100))
	for i := range 19 {
		answers := tr.Steps[1].Decision.Answers
		answers[strings.Repeat("p", 20)+string(rune('a'+i))] = records.Answer{Yes: new(true), Probability: new(0.5)}
	}
	s = records.BuildSummary(tr, super)
	b, _ = json.Marshal(s)
	if len(b) > records.SummaryMaxBytes || len(s.Answers) != 23 || s.Excerpt == "" || s.Failed == nil || len([]rune(s.Excerpt)) >= 100 {
		t.Fatalf("excerpt first: %d bytes, %d answers, %d runes", len(b), len(s.Answers), len([]rune(s.Excerpt)))
	}
}

func TestWriteRecord(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := store.Group{ChatID: -1001234567890, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	v := store.BlueprintVersion{BlueprintID: 5, GroupID: g.ID, Version: 3, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc := records.New(records.Options{DB: db, Clock: func() time.Time { return now }})

	chat := material.Chat{ID: g.ChatID, Type: "supergroup"}
	tr := msgTrace(chat, "hello")
	tr.GroupID, tr.BlueprintID, tr.BlueprintName, tr.VersionID, tr.Version = g.ID, 5, "bp", v.ID, 3
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	items, _, err := svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 1 || items[0].Version != 3 || !reflect.DeepEqual(items[0].Labels, []string{"first", "ad"}) || !items[0].CreatedAt.Equal(now) {
		t.Fatalf("list: %+v %v", items, err)
	}
	var sum records.Summary
	if err := json.Unmarshal([]byte(items[0].Summary), &sum); err != nil || sum.Excerpt != "hello" || sum.Link == nil {
		t.Fatalf("summary: %+v %v", sum, err)
	}
	r, got, err := svc.GetRecord(ctx, g.ID, items[0].ID)
	if err != nil || got.ID != "t1-5" || got.V != 3 || len(got.Steps) != 5 || got.Recorded == nil || *got.Recorded != "r1" || !reflect.DeepEqual(got.Labels, []string{"first", "ad"}) || got.Steps[3].Condition == nil || got.Steps[3].Condition.Reads[0].Value != 0.93 || *r.TgMessageID != 42 || *r.SubjectTgID != 111 || r.Trigger != "auto" {
		t.Fatalf("get: %+v %+v %v", r, got, err)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(r.Trace), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"v", "id", "task_id", "group_id", "blueprint_id", "blueprint_name", "version_id", "version", "event", "trigger", "edited", "edit_date", "started_at", "duration_ms", "outcome", "stopped_folder", "recorded", "labels", "snapshot", "facts", "profiles", "steps"} {
		if _, ok := raw[k]; !ok {
			t.Fatalf("trace missing %q", k)
		}
	}
	for _, k := range []string{"kept_for", "record", "records", "error"} {
		if _, ok := raw[k]; ok {
			t.Fatalf("record trace has %q", k)
		}
	}

	var rows []store.ExecutionRecordLabel
	if err := db.Order("position").Find(&rows, "record_id = ?", items[0].ID).Error; err != nil || len(rows) != 2 ||
		rows[0].Label != "first" || rows[0].Position != 0 || rows[1].Label != "ad" || rows[1].Position != 1 || rows[0].GroupID != g.ID {
		t.Fatalf("label rows: %+v %v", rows, err)
	}

	tr.ID, tr.Labels = "t2-5", nil
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	items, _, err = svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 2 || len(items[0].Labels) != 0 || items[0].Labels == nil || len(items[1].Labels) != 2 {
		t.Fatalf("no labels: %+v %v", items, err)
	}
	items, _, err = svc.ListRecords(ctx, g.ID, store.RecordFilter{Labels: []string{"ad", "other"}}, 0, 10)
	if err != nil || len(items) != 1 || items[0].ID == 0 || !reflect.DeepEqual(items[0].Labels, []string{"first", "ad"}) {
		t.Fatalf("filter: %+v %v", items, err)
	}

	jr := records.Trace{V: records.TraceVersion, Outcome: records.OutcomeEnded, ID: "t3-5", TaskID: "t3", GroupID: g.ID, BlueprintID: 5, BlueprintName: "bp", VersionID: v.ID, Version: 3, Event: material.EventJoinRequest, Trigger: "auto",
		Snapshot: material.Snapshot{V: 1, Event: material.EventJoinRequest, Chat: chat, JoinRequest: &material.JoinRequest{Applicant: material.Person{ID: 201, Name: "张三"}}}}
	if err := svc.WriteRecord(ctx, jr); err != nil {
		t.Fatal(err)
	}
	items, _, err = svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 3 {
		t.Fatalf("join request list: %+v %v", items, err)
	}
	r, _, err = svc.GetRecord(ctx, g.ID, items[0].ID)
	if err != nil || r.TgMessageID != nil || r.SubjectTgID == nil || *r.SubjectTgID != 201 || r.Event != material.EventJoinRequest {
		t.Fatalf("join request record: %+v %v", r, err)
	}
}

func TestOldDecisionStepWithoutResponse(t *testing.T) {
	var st records.Step
	if err := json.Unmarshal([]byte(`{"node_id":"d","kind":"decision","status":"ok","decision":{"model":"m","answers":null}}`), &st); err != nil || st.Decision == nil || st.Decision.Response != nil || st.Decision.ResponseTruncated {
		t.Fatalf("%+v %v", st, err)
	}
	b, _ := json.Marshal(st.Decision)
	if !strings.Contains(string(b), `"response":null,"response_truncated":false`) {
		t.Fatalf("%s", b)
	}
}

func TestTraceV2JSON(t *testing.T) {
	b, err := json.Marshal(records.Step{NodeID: "c", Kind: "condition", Status: records.StatusFailed,
		Error: &records.StepError{Category: "expression", Reason: "expr_other"},
		Condition: &records.ConditionStep{Expr: "d2.ad.answer == \"yes\"", Reads: []records.Read{{Path: "d2.ad.answer", Nil: true}, {Path: "d1", Value: nil}, {Path: "n", Value: 0.0}},
			Error: &records.ExprIssue{Code: "expr_other", From: 3, To: 5, Detail: "cannot fetch ad from <nil>"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `"condition":{"expr":"d2.ad.answer == \"yes\"","result":null,"reads":[{"path":"d2.ad.answer","nil":true},{"path":"d1","nil":false},{"path":"n","nil":false,"value":0}],"error":{"code":"expr_other","from":3,"to":5,"param":"","detail":"cannot fetch ad from \u003cnil\u003e"}}`
	if !strings.Contains(string(b), want) {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(records.Trace{Error: &records.StepError{Category: "internal", Reason: "record_write"}})
	if !strings.Contains(string(b), `"error":{"category":"internal","reason":"record_write"}`) {
		t.Fatalf("%s", b)
	}
}

func TestDecodeTraceVersions(t *testing.T) {
	for _, b := range []string{`{"v":1,"record":null}`, `{"v":2,"outcome":"ended","records":[]}`, `{"v":4}`} {
		if _, err := records.DecodeTrace([]byte(b)); err == nil {
			t.Fatalf("%s: want error", b)
		}
	}
	got, err := records.DecodeTrace([]byte(`{"v":3,"outcome":"ended","recorded":null}`))
	if err != nil || got.V != 3 || got.Labels == nil || got.Recorded != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTraceV3RoundTrip(t *testing.T) {
	in := msgTrace(material.Chat{ID: -1001, Type: "supergroup"}, "hello")
	in.Steps = append(in.Steps, records.Step{NodeID: "l1", Kind: "add_labels", Name: "标签", Status: records.StatusOK, Port: new("out"),
		Labels: &records.StepLabels{Added: []string{"ad"}, Dropped: []string{"x"}}})
	in.ImageStorage = &records.ImageStorage{Wanted: "stored", Actual: "metadata", Downgraded: true}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"recorded":"r1","labels":["first","ad"]`) || !strings.Contains(string(b), `"labels":{"added":["ad"],"dropped":["x"]}`) ||
		!strings.Contains(string(b), `"image_storage":{"wanted":"stored","actual":"metadata","downgraded":true}`) || strings.Contains(string(b), `"records"`) {
		t.Fatalf("%s", b)
	}
	out, err := records.DecodeTrace(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := json.Marshal(out)
	if string(b) != string(b2) {
		t.Fatalf("round trip\n%s\n%s", b, b2)
	}
	dec, err := records.DecodeTrace([]byte(`{"v":3}`))
	if err != nil {
		t.Fatal(err)
	}
	empty, _ := json.Marshal(dec)
	if !strings.Contains(string(empty), `"recorded":null,"labels":[]`) {
		t.Fatalf("%s", empty)
	}
}

func TestActionStep(t *testing.T) {
	var old records.Trace
	if err := json.Unmarshal([]byte(`{"v":3,"steps":[{"node_id":"r","kind":"record_sink","name":"记录","status":"ok","port":null}]}`), &old); err != nil || len(old.Steps) != 1 || old.Steps[0].Action != nil {
		t.Fatalf("%+v %v", old, err)
	}
	b, _ := json.Marshal(old.Steps[0])
	if strings.Contains(string(b), `"action"`) {
		t.Fatalf("%s", b)
	}

	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := store.Group{ChatID: -1001234567890, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	v := store.BlueprintVersion{BlueprintID: 5, GroupID: g.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	svc := records.New(records.Options{DB: db})
	tr := msgTrace(material.Chat{ID: g.ChatID, Type: "supergroup"}, "hello")
	tr.GroupID, tr.BlueprintID, tr.VersionID, tr.Version = g.ID, 5, v.ID, 1
	act := &records.ActionStep{
		Action: "send_message", Result: "ok", MessageID: new(4410), Text: "张三 的消息已删除",
		Reads:    []records.Read{{Path: "src.sender.name", Value: "张三"}, {Path: "src.reply_sender.name", Nil: true, NilAt: "src.reply_sender"}},
		Mentions: []records.ActionMention{{ID: 201, Name: "张三"}}, DeleteAfter: new(60),
	}
	kick := &records.ActionStep{Action: "kick", Result: "failed", Reason: "no_restrict_right", Raw: "not enough rights",
		Target: &records.ActionTarget{ID: 9, Name: "Alice"}}
	tr.Steps = append(tr.Steps,
		records.Step{NodeID: "a1", Kind: "send_message", Name: "提醒", Status: records.StatusOK, Port: new("out"), Action: act},
		records.Step{NodeID: "a2", Kind: "kick", Name: "踢", Status: records.StatusFailed, Error: &records.StepError{Category: "action", Reason: "no_restrict_right"}, Action: kick})
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	items, _, err := svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %+v %v", items, err)
	}
	_, got, err := svc.GetRecord(ctx, g.ID, items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	n := len(got.Steps)
	if n < 2 || !reflect.DeepEqual(got.Steps[n-2].Action, act) || !reflect.DeepEqual(got.Steps[n-1].Action, kick) || got.Steps[n-1].Error.Category != "action" {
		t.Fatalf("%+v %+v", got.Steps[n-2].Action, got.Steps[n-1].Action)
	}
}

func TestTraceEnrichmentJSON(t *testing.T) {
	in := records.Trace{V: records.TraceVersion, Enrichment: &records.Enrichment{References: records.EnrichmentOn, PublicPages: records.EnrichmentOff,
		Images: records.EnrichmentOn, PersonalChannel: records.EnrichmentNotGranted}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"enrichment":{"references":"on","public_pages":"off","images":"on","personal_channel":"not_granted"}`) {
		t.Fatalf("%s", b)
	}
	out, err := records.DecodeTrace(b)
	if err != nil || out.Enrichment == nil || *out.Enrichment != *in.Enrichment {
		t.Fatalf("%+v %v", out.Enrichment, err)
	}
	b, _ = json.Marshal(records.Trace{V: records.TraceVersion})
	if strings.Contains(string(b), "enrichment") {
		t.Fatalf("%s", b)
	}
	old, err := records.DecodeTrace([]byte(`{"v":3,"outcome":"ended"}`))
	if err != nil || old.Enrichment != nil {
		t.Fatalf("%+v %v", old.Enrichment, err)
	}
}

func storedEntry(id, key string, stored bool) records.ImageEntry {
	return records.ImageEntry{ID: id, Kind: "photo", Owner: records.ImageOwnerMessage, FileID: "F" + id, FileUniqueID: "U" + id, Key: new(key), Status: "ok", Stored: stored}
}

func TestDecodeTraceImageHash(t *testing.T) {
	tr, err := records.DecodeTrace([]byte(`{"v":3,"outcome":"ended","images":[{"id":"i1","kind":"photo","owner":"message","file_id":"F","file_unique_id":"U","width":4,"height":3,"bytes":9,"hash":"` +
		strings.Repeat("a", 64) + `","status":"ok","stored":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Images) != 1 || tr.Images[0].Key != nil || !tr.Images[0].Stored || tr.Images[0].FileUniqueID != "U" {
		t.Fatalf("images %+v", tr.Images)
	}
}

func sentSteps(ids ...string) []records.Step {
	im := &records.DecisionImages{}
	for _, id := range ids {
		im.Sent = append(im.Sent, records.SentImage{Ref: "img_" + id, Image: id})
	}
	return []records.Step{{Kind: "event_source"}, {Kind: "decision", Decision: &records.DecisionStep{}}, {Kind: "decision", Decision: &records.DecisionStep{Images: im}}}
}

func TestKeptImages(t *testing.T) {
	for _, c := range []struct {
		name string
		is   *records.ImageStorage
		want map[string]bool
	}{
		{"none", nil, nil},
		{"metadata", &records.ImageStorage{Wanted: records.ImageStorageStored, Actual: records.ImageStorageMetadata, Downgraded: true}, nil},
		{"stored", &records.ImageStorage{Wanted: records.ImageStorageStored, Actual: records.ImageStorageStored}, map[string]bool{"i1": true, "i3": true}},
	} {
		tr := records.Trace{ImageStorage: c.is, Images: []records.ImageEntry{storedEntry("i1", "a", false), storedEntry("i2", "b", true), storedEntry("i3", "c", false)},
			Steps: append(sentSteps("i1"), sentSteps("i3", "i1")...)}
		if got := tr.KeptImages(); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func refsFixture(t *testing.T) (*records.Service, *gorm.DB, store.Group, store.BlueprintVersion, time.Time) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	g := store.Group{ChatID: -1001234567890, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	v := store.BlueprintVersion{BlueprintID: 5, GroupID: g.ID, Version: 3, Graph: "{}", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	svc := records.New(records.Options{DB: db, KV: kv.NewStore(c), Clock: func() time.Time { return now }})
	return svc, db, g, v, now
}

func TestImageRefStrength(t *testing.T) {
	ctx := context.Background()
	svc, db, g, v, now := refsFixture(t)
	noKey := storedEntry("i7", "", true)
	noKey.Key = nil
	tr := msgTrace(material.Chat{ID: g.ChatID, Type: "supergroup"}, "hello")
	tr.GroupID, tr.BlueprintID, tr.VersionID, tr.Version = g.ID, 5, v.ID, 3
	tr.Images = []records.ImageEntry{
		storedEntry("i1", "kept", true), storedEntry("i2", "weak", true),
		storedEntry("i3", "weakfirst", true), storedEntry("i4", "weakfirst", true),
		storedEntry("i5", "strongfirst", true), storedEntry("i6", "strongfirst", true),
		noKey, storedEntry("i8", "unstored", false),
	}
	tr.Steps = sentSteps("i1", "i4", "i5", "i7", "i8")
	mixed := map[string]bool{"kept": true, "weak": false, "weakfirst": true, "strongfirst": true}
	allWeak := map[string]bool{"kept": false, "weak": false, "weakfirst": false, "strongfirst": false}
	for _, c := range []struct {
		actual string
		want   map[string]bool
	}{{records.ImageStorageStored, mixed}, {records.ImageStorageMetadata, allWeak}} {
		tr.ImageStorage = &records.ImageStorage{Wanted: c.actual, Actual: c.actual}
		for _, path := range []string{"record", "trace"} {
			db.Exec("DELETE FROM pool_image_refs")
			var err error
			if path == "record" {
				err = svc.WriteRecord(ctx, tr)
			} else {
				err = svc.WriteTrace(ctx, tr, records.KeptForDebug)
			}
			if err != nil {
				t.Fatal(err)
			}
			var refs []store.ImageRef
			if err := db.Find(&refs).Error; err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, r := range refs {
				got[r.Key] = r.Strong
				if path == "record" && (r.RecordID == nil || r.ExpiresAt != nil) ||
					path == "trace" && (r.RecordID != nil || r.ExpiresAt == nil || !r.ExpiresAt.Equal(now.Add(24*time.Hour))) {
					t.Errorf("%s: ref %+v", path, r)
				}
			}
			if len(refs) != len(c.want) || !maps.Equal(got, c.want) {
				t.Errorf("%s %s: refs %v, want %v", c.actual, path, got, c.want)
			}
		}
	}
}

func TestImageRefs(t *testing.T) {
	ctx := context.Background()
	svc, db, g, v, now := refsFixture(t)

	a, b := "AQADa", "AQADb"
	tr := msgTrace(material.Chat{ID: g.ChatID, Type: "supergroup"}, "hello")
	tr.GroupID, tr.BlueprintID, tr.VersionID, tr.Version = g.ID, 5, v.ID, 3
	tr.ImageStorage = &records.ImageStorage{Wanted: "stored", Actual: "stored"}
	tr.Images = []records.ImageEntry{storedEntry("i1", a, true), storedEntry("i2", a, true), storedEntry("i3", b, false)}
	tr.Steps = sentSteps("i1", "i2", "i3")
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	var refs []store.ImageRef
	if err := db.Find(&refs).Error; err != nil || len(refs) != 1 || refs[0].Key != a || !refs[0].Strong || refs[0].GroupID != g.ID || refs[0].RecordID == nil || refs[0].ExpiresAt != nil {
		t.Fatalf("record refs: %+v %v", refs, err)
	}
	_, got, err := svc.GetRecord(ctx, g.ID, *refs[0].RecordID)
	if err != nil || got.ImageStorage == nil || *got.ImageStorage != (records.ImageStorage{Wanted: "stored", Actual: "stored"}) || len(got.Images) != 3 {
		t.Fatalf("trace: %+v %v", got, err)
	}

	db.Exec("DELETE FROM pool_image_refs")
	tr.ID, tr.Outcome = "t9-5", records.OutcomeFailed
	tr.Images[2].Stored = true
	if err := svc.WriteTrace(ctx, tr, records.KeptForFailed); err != nil {
		t.Fatal(err)
	}
	refs = nil
	if err := db.Order("image_key").Find(&refs).Error; err != nil || len(refs) != 2 || refs[0].Key != a || refs[1].Key != b || !refs[0].Strong || !refs[1].Strong || refs[0].RecordID != nil ||
		refs[0].ExpiresAt == nil || !refs[0].ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("trace refs: %+v %v", refs, err)
	}

	db.Exec("DELETE FROM pool_image_refs")
	tr.Images = []records.ImageEntry{storedEntry("i1", a, false)}
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteTrace(ctx, tr, records.KeptForFailed); err != nil {
		t.Fatal(err)
	}
	var n int64
	if db.Model(&store.ImageRef{}).Count(&n); n != 0 {
		t.Fatalf("metadata refs %d", n)
	}
}

func TestTraceAttemptsJSON(t *testing.T) {
	in := msgTrace(material.Chat{ID: -1001, Type: "supergroup"}, "hello")
	in.Steps = append(in.Steps, records.Step{NodeID: "a1", Kind: "dm_admins", Name: "私聊", Status: records.StatusOK, Port: new("out"),
		Action: &records.ActionStep{Action: "dm_admins", Result: "ok", Recipients: []records.ActionRecipient{{ID: 1, Name: "a", Result: "ok"}}}})
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"attempts"`, `"queued_ms"`, `"quota_reset_at"`} {
		if strings.Contains(string(b), k) {
			t.Fatalf("%s present: %s", k, b)
		}
	}
	out, err := records.DecodeTrace(b)
	if err != nil {
		t.Fatal(err)
	}
	if b2, _ := json.Marshal(out); string(b2) != string(b) {
		t.Fatalf("round trip\n%s\n%s", b, b2)
	}

	at := time.Date(2026, 12, 21, 1, 2, 3, 0, time.UTC)
	reset := at.Add(time.Hour)
	in.QueuedMS = new(int64(1500))
	in.Steps[1].Decision.Attempts = []records.Attempt{
		{StartedAt: at, DurationMS: 12, Outcome: "upstream_error", Requests: new(1)},
		{StartedAt: at, DurationMS: 30, WaitedMS: new(int64(5)), Outcome: "rate_limited", Requests: new(2), RetryAfterMS: new(int64(1000)), Stop: "retries_exhausted"},
	}
	in.Steps[2].Decision.QuotaResetAt = &reset
	in.Steps[len(in.Steps)-1].Action.Attempts = []records.Attempt{{StartedAt: at, DurationMS: 3, Outcome: "ok"}}
	in.Steps[len(in.Steps)-1].Action.Recipients[0].Attempts = []records.Attempt{{StartedAt: at, DurationMS: 4, Outcome: "telegram_rate_limited"}}
	b, err = json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"queued_ms":1500`, `"quota_reset_at":"2026-12-21T02:02:03Z"`,
		`{"started_at":"2026-12-21T01:02:03Z","duration_ms":12,"outcome":"upstream_error","requests":1}`,
		`"waited_ms":5,"outcome":"rate_limited","requests":2,"retry_after_ms":1000,"stop":"retries_exhausted"`,
		`"attempts":[{"started_at":"2026-12-21T01:02:03Z","duration_ms":3,"outcome":"ok"}]`,
		`"attempts":[{"started_at":"2026-12-21T01:02:03Z","duration_ms":4,"outcome":"telegram_rate_limited"}]`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("missing %s: %s", k, b)
		}
	}
	out, err = records.DecodeTrace(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Steps[1].Decision.Attempts, in.Steps[1].Decision.Attempts) || *out.QueuedMS != 1500 || !out.Steps[2].Decision.QuotaResetAt.Equal(reset) {
		t.Fatalf("%+v", out)
	}
	if b2, _ := json.Marshal(out); string(b2) != string(b) {
		t.Fatalf("round trip\n%s\n%s", b, b2)
	}
}

func TestKVStepRoundTrip(t *testing.T) {
	in := msgTrace(material.Chat{ID: -1001, Type: "supergroup"}, "hello")
	exists, ok := true, false
	in.Steps = append(in.Steps,
		records.Step{NodeID: "k1", Kind: "kv_write", Name: "写", Status: records.StatusOK, Port: new("out"),
			KV: &records.KVStep{Op: "incr", Args: map[string]string{"key": "warn:user:42"}, Write: true, WaitedMS: 120, Result: &records.KVResult{Value: int64(3)}}},
		records.Step{NodeID: "k2", Kind: "kv_read", Name: "读", Status: records.StatusOK, Port: new("out"),
			KV: &records.KVStep{Op: "get", Args: map[string]string{"key": "warn:user:42"}, Result: &records.KVResult{Exists: &exists, Value: "3", Number: int64(3)}}},
		records.Step{NodeID: "k3", Kind: "kv_write", Name: "设", Status: records.StatusOK, Port: new("out"),
			KV: &records.KVStep{Op: "set", Args: map[string]string{"key": "cd:42", "value": "1", "expires_in": "600"}, Write: true, DryRun: true, Result: &records.KVResult{OK: &ok, Full: true}}},
		records.Step{NodeID: "k4", Kind: "kv_write", Name: "坏", Status: records.StatusFailed,
			Error: &records.StepError{Category: "group_kv", Reason: "kv_wrong_type"},
			KV:    &records.KVStep{Op: "set", Args: map[string]string{"key": "k"}, Write: true, Error: &records.ExprIssue{Code: "expr_other", From: 6, To: 20, Field: "value"}}},
	)
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"kv":{"op":"incr","args":{"key":"warn:user:42"},"write":true,"waited_ms":120,"result":{"value":3,"full":false}}`,
		`"result":{"exists":true,"value":"3","number":3,"full":false}`,
		`"dry_run":true,"waited_ms":0,"result":{"ok":false,"full":true}`,
		`"kv":{"op":"set","args":{"key":"k"},"write":true,"waited_ms":0,"error":{"code":"expr_other"`,
		`"detail":"","field":"value"}`,
		`"v":3`,
	} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %s in %s", want, b)
		}
	}
	out, err := records.DecodeTrace(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := json.Marshal(out)
	if string(b) != string(b2) {
		t.Fatalf("round trip\n%s\n%s", b, b2)
	}
}

func TestStepHeld(t *testing.T) {
	old, err := records.DecodeTrace([]byte(`{"v":3,"outcome":"ended","steps":[{"node_id":"m","kind":"send_message","name":"提醒","status":"ok","port":"out"}]}`))
	if err != nil || len(old.Steps) != 1 || old.Steps[0].Held != "" {
		t.Fatalf("old trace %+v %v", old, err)
	}
	b, _ := json.Marshal(old.Steps[0])
	if strings.Contains(string(b), "held") {
		t.Fatalf("empty held marshalled: %s", b)
	}
	in := records.Trace{V: records.TraceVersion, Steps: []records.Step{{NodeID: "m", Kind: "send_message", Status: records.StatusOK, Port: new("out"), Held: records.HeldOwnerEnable}}}
	b, err = json.Marshal(in)
	if err != nil || !strings.Contains(string(b), `"held":"owner_enable"`) {
		t.Fatalf("%s %v", b, err)
	}
	out, err := records.DecodeTrace(b)
	if err != nil || out.Steps[0].Held != records.HeldOwnerEnable {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestTraceBotOptional(t *testing.T) {
	old, err := records.DecodeTrace([]byte(`{"v":3,"outcome":"ended","recorded":null,"steps":[{"node_id":"m1","kind":"send_message","status":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(old)
	if strings.Contains(string(b), `"bot"`) || strings.Contains(string(b), `"held"`) {
		t.Fatalf("old trace gained fields: %s", b)
	}
	for _, c := range []struct{ in, want string }{
		{`{"v":3,"bot":{"id":7001,"owner_tg_id":42}}`, `"bot":{"id":7001,"owner_tg_id":42}`},
		{`{"v":3,"bot":{"id":123456}}`, `"bot":{"id":123456}`},
	} {
		tr, err := records.DecodeTrace([]byte(c.in))
		if err != nil || tr.V != 3 {
			t.Fatalf("%s: %+v %v", c.in, tr, err)
		}
		b, _ := json.Marshal(tr)
		if !strings.Contains(string(b), c.want) {
			t.Fatalf("%s re-encoded as %s", c.in, b)
		}
	}
}

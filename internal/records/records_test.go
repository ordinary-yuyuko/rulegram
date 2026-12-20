package records_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func ptr[T any](v T) *T { return &v }

func msgTrace(chat material.Chat, text string) records.Trace {
	return records.Trace{
		V: records.TraceVersion, ID: "t1-5", TaskID: "t1", Event: material.EventMessage, Trigger: records.TriggerAuto,
		Outcome:  records.OutcomeEnded,
		Records:  []records.RecordHit{{NodeID: "r0", Label: ptr("first")}, {NodeID: "r1", Label: ptr("ad")}},
		Snapshot: material.Snapshot{V: 1, Event: material.EventMessage, Chat: chat, Message: &material.Message{ID: 42, Text: material.OptString(text), From: &material.Person{ID: 111, Name: "Alice", Username: ptr("alice")}}},
		Profiles: []records.ProfileUse{},
		Steps: []records.Step{
			{NodeID: "src", Kind: "event_source", Name: "消息源", Status: records.StatusOK, Port: ptr("out")},
			{NodeID: "k", Kind: "decision", Name: "金钱", Status: records.StatusOK, Port: ptr("out"), Decision: &records.DecisionStep{
				Model: "m", Requests: 1, Material: json.RawMessage(`{}`), Missing: []records.Missing{},
				Answers: map[string]records.Answer{"money": {Yes: ptr(true), Probability: ptr(0.93)}, "kind": {Choice: "spam"}, "x": {Uncertain: true}, "y": {Yes: ptr(false)}},
			}},
			{NodeID: "k2", Kind: "decision", Name: "失败", Status: records.StatusFailed, Error: &records.StepError{Category: "upstream", Reason: "timeout"}, Decision: &records.DecisionStep{}},
			{NodeID: "c1", Kind: "condition", Name: "条件", Status: records.StatusOK, Port: ptr("yes"), Condition: &records.ConditionStep{Expr: "k.money.prob >= 0.5", Result: ptr(true), Reads: []records.Read{{Path: "k.money.prob", Value: 0.93}}}},
			{NodeID: "r1", Kind: "record_sink", Name: "记录", Status: records.StatusOK, Port: ptr("out")},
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
		JoinRequest: &material.JoinRequest{Applicant: material.Person{ID: 201, Name: "张三", Username: ptr("zs")}, Bio: "代发"}}}
	if s := records.BuildSummary(jr, super); s.Excerpt != "张三" || s.Subject == nil || s.Subject.Name != "张三" || *s.Subject.Username != "zs" || s.Link != nil {
		t.Fatalf("join request: %+v", s)
	}
}

func TestBuildSummaryCap(t *testing.T) {
	super := material.Chat{ID: -1001, Type: "supergroup"}
	tr := msgTrace(super, strings.Repeat("长", 100))
	answers := map[string]records.Answer{}
	for i := range 60 {
		answers["question_"+strings.Repeat("q", 10)+string(rune('A'+i))] = records.Answer{Yes: ptr(true), Probability: ptr(0.5)}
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
		answers[strings.Repeat("p", 20)+string(rune('a'+i))] = records.Answer{Yes: ptr(true), Probability: ptr(0.5)}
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
	if err != nil || len(items) != 1 || items[0].Version != 3 || items[0].Label == nil || *items[0].Label != "ad" || !items[0].CreatedAt.Equal(now) {
		t.Fatalf("list: %+v %v", items, err)
	}
	var sum records.Summary
	if err := json.Unmarshal([]byte(items[0].Summary), &sum); err != nil || sum.Excerpt != "hello" || sum.Link == nil {
		t.Fatalf("summary: %+v %v", sum, err)
	}
	r, got, err := svc.GetRecord(ctx, g.ID, items[0].ID)
	if err != nil || got.ID != "t1-5" || got.V != 2 || len(got.Steps) != 5 || len(got.Records) != 2 || got.Steps[3].Condition == nil || got.Steps[3].Condition.Reads[0].Value != 0.93 || *r.TgMessageID != 42 || *r.SubjectTgID != 111 || r.Trigger != "auto" {
		t.Fatalf("get: %+v %+v %v", r, got, err)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(r.Trace), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"v", "id", "task_id", "group_id", "blueprint_id", "blueprint_name", "version_id", "version", "event", "trigger", "edited", "edit_date", "started_at", "duration_ms", "outcome", "stopped_folder", "records", "snapshot", "facts", "profiles", "steps"} {
		if _, ok := raw[k]; !ok {
			t.Fatalf("trace missing %q", k)
		}
	}
	for _, k := range []string{"kept_for", "record", "error"} {
		if _, ok := raw[k]; ok {
			t.Fatalf("record trace has %q", k)
		}
	}

	tr.ID, tr.Records = "t2-5", []records.RecordHit{{NodeID: "r0", Label: ptr("first")}, {NodeID: "r1"}}
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	items, _, err = svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 2 || items[0].Label != nil {
		t.Fatalf("null label: %+v %v", items, err)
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

func v1TraceText(outcome, record string) string {
	return `{"v":1,"id":"old","task_id":"k","group_id":1,"blueprint_id":5,"blueprint_name":"bp","version_id":1,"version":1,"event":"message","trigger":"auto","edited":false,"edit_date":null,"started_at":"2026-12-01T00:00:00Z","duration_ms":3,"outcome":"` + outcome + `","stopped_folder":false,"record":` + record + `,"snapshot":{},"facts":{},"profiles":[],"steps":[{"node_id":"r","kind":"record_sink","name":"记录","started_at":"2026-12-01T00:00:00Z","duration_ms":0,"status":"ok","port":null}]}`
}

func TestGetRecordV1Trace(t *testing.T) {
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
	if err := svc.WriteRecord(ctx, tr); err != nil {
		t.Fatal(err)
	}
	items, _, err := svc.ListRecords(ctx, g.ID, store.RecordFilter{}, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %+v %v", items, err)
	}
	id := items[0].ID
	cases := []struct {
		outcome, record, want string
		records               []records.RecordHit
	}{
		{"recorded", `{"node_id":"r","label":"ad"}`, records.OutcomeEnded, []records.RecordHit{{NodeID: "r", Label: ptr("ad")}}},
		{"recorded", `{"node_id":"r","label":null}`, records.OutcomeEnded, []records.RecordHit{{NodeID: "r"}}},
		{"ended", `null`, records.OutcomeEnded, []records.RecordHit{}},
		{"failed", `null`, records.OutcomeFailed, []records.RecordHit{}},
	}
	for _, c := range cases {
		stored := v1TraceText(c.outcome, c.record)
		oldSummary := `{"excerpt":"hello","subject":null,"answers":[],"link":null}`
		if err := db.Model(&store.ExecutionRecord{}).Where("id = ?", id).Updates(map[string]any{"trace": stored, "summary": oldSummary}).Error; err != nil {
			t.Fatal(err)
		}
		r, got, err := svc.GetRecord(ctx, g.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.V != 2 || got.Outcome != c.want || !reflect.DeepEqual(got.Records, c.records) || len(got.Steps) != 1 || got.Steps[0].Port != nil {
			t.Fatalf("%s %s: %+v", c.outcome, c.record, got)
		}
		if r.Trace != stored {
			t.Fatalf("stored bytes changed: %s", r.Trace)
		}
		var sum records.Summary
		if err := json.Unmarshal([]byte(r.Summary), &sum); err != nil || sum.Excerpt != "hello" {
			t.Fatalf("summary: %+v %v", sum, err)
		}
	}
}

func TestDecodeTraceRejectsUnknownVersion(t *testing.T) {
	if _, err := records.DecodeTrace([]byte(`{"v":3}`)); err == nil {
		t.Fatal("want error")
	}
	got, err := records.DecodeTrace([]byte(`{"v":2,"outcome":"ended","records":[]}`))
	if err != nil || got.V != 2 || got.Records == nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestActionStep(t *testing.T) {
	var old records.Trace
	if err := json.Unmarshal([]byte(v1TraceText("ended", "null")), &old); err != nil || len(old.Steps) != 1 || old.Steps[0].Action != nil {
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
		Action: "send_message", Result: "ok", MessageID: ptr(4410), Text: "张三 的消息已删除",
		Reads:    []records.Read{{Path: "src.sender.name", Value: "张三"}, {Path: "src.reply_sender.name", Nil: true, NilAt: "src.reply_sender"}},
		Mentions: []records.ActionMention{{ID: 201, Name: "张三"}}, DeleteAfter: ptr(60),
	}
	kick := &records.ActionStep{Action: "kick", Result: "failed", Reason: "no_restrict_right", Raw: "not enough rights",
		Target: &records.ActionTarget{ID: 9, Name: "Alice"}}
	tr.Steps = append(tr.Steps,
		records.Step{NodeID: "a1", Kind: "send_message", Name: "提醒", Status: records.StatusOK, Port: ptr("out"), Action: act},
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
	old, err := records.DecodeTrace([]byte(`{"v":2,"outcome":"ended","records":[]}`))
	if err != nil || old.Enrichment != nil {
		t.Fatalf("%+v %v", old.Enrichment, err)
	}
}

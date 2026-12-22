package exportpack

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

func saveVersion(t *testing.T, db *gorm.DB, groupID int64, version int, questions []nodes.Question) store.BlueprintVersion {
	t.Helper()
	cfg, _ := json.Marshal(map[string]any{"llm_upstream": map[string]any{"kind": "platform", "id": 1}, "blocks": []string{"message"}, "questions": questions})
	g := blueprint.Graph{Schema: blueprint.GraphSchemaVersion, Nodes: []blueprint.GraphNode{
		{ID: "src_node", Kind: nodes.KindEventSource, Ref: "src", Config: json.RawMessage(`{"event":"message"}`)},
		{ID: "dec", Kind: nodes.KindDecision, Ref: "d1", Config: cfg},
		{ID: "cond", Kind: nodes.KindCondition, Ref: "c1", Config: json.RawMessage(`{}`)},
	}, Edges: []blueprint.Edge{}}
	b, _ := json.Marshal(g)
	v := store.BlueprintVersion{BlueprintID: 7, GroupID: groupID, Version: version, Graph: string(b), SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	return v
}

func questionsDB(t *testing.T) (*gorm.DB, store.Group) {
	t.Helper()
	db := testdb.Open(t)
	g := store.Group{ChatID: -100123, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return db, g
}

func decisionTrace(groupID, versionID int64, nodeIDs ...string) records.Trace {
	tr := records.Trace{V: records.TraceVersion, GroupID: groupID, VersionID: versionID, Event: "message", Labels: []string{}}
	for _, id := range nodeIDs {
		tr.Steps = append(tr.Steps, records.Step{NodeID: id, Kind: nodes.KindDecision, Status: records.StatusOK, Decision: &records.DecisionStep{}})
	}
	return tr
}

func lineQuestions(t *testing.T, l *liner, groupID, versionID int64, nodeIDs ...string) []any {
	t.Helper()
	rec := store.ExecutionRecord{ID: 1, GroupID: groupID, VersionID: versionID, Event: "message"}
	ln, err := l.line(context.Background(), rec, decisionTrace(groupID, versionID, nodeIDs...))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ln)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	var out []any
	for _, s := range m["trace"].(map[string]any)["steps"].([]any) {
		d := s.(map[string]any)["decision"].(map[string]any)
		q, ok := d["questions"]
		if !ok {
			t.Fatal("questions key missing")
		}
		out = append(out, q)
	}
	return out
}

func TestQuestionsFromVersion(t *testing.T) {
	db, g := questionsDB(t)
	v1 := saveVersion(t, db, g.ID, 1, []nodes.Question{{Name: "ad", Type: "yes_no", Instructions: "old instr", Yes: "y1", No: "n1"}})
	v2 := saveVersion(t, db, g.ID, 2, []nodes.Question{
		{Name: "kind", Type: "choice", Instructions: "new instr", Options: []nodes.Option{{Name: "spam", Description: "junk"}}},
		{Name: "ad", Type: "yes_no", Instructions: "second", Yes: "y2", No: "n2"},
	})
	l := newLiner(db)

	got := lineQuestions(t, l, g.ID, v1.ID, "dec")[0]
	want := []any{map[string]any{"id": "ad", "type": "yes_no", "instructions": "old instr", "yes": "y1", "no": "n1", "options": []any{}}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("v1 questions = %v", got)
	}
	got = lineQuestions(t, l, g.ID, v2.ID, "dec")[0]
	want = []any{
		map[string]any{"id": "kind", "type": "choice", "instructions": "new instr", "yes": "", "no": "", "options": []any{map[string]any{"name": "spam", "description": "junk"}}},
		map[string]any{"id": "ad", "type": "yes_no", "instructions": "second", "yes": "y2", "no": "n2", "options": []any{}},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("v2 questions = %v", got)
	}

	for _, q := range lineQuestions(t, l, g.ID, v2.ID, "missing", "cond", "src_node") {
		if q != nil {
			t.Errorf("non-decision node gave questions %v", q)
		}
	}
	if q := lineQuestions(t, l, g.ID, v2.ID+1000, "dec")[0]; q != nil {
		t.Errorf("missing version gave %v", q)
	}
	if q := lineQuestions(t, newLiner(db), g.ID+1, v1.ID, "dec")[0]; q != nil {
		t.Errorf("other group's version gave %v", q)
	}

	bad := store.BlueprintVersion{BlueprintID: 7, GroupID: g.ID, Version: 3, Graph: "not json", SavedBy: 1, SavedAt: time.Now().UTC()}
	if err := db.Omit("Group").Create(&bad).Error; err != nil {
		t.Fatal(err)
	}
	if q := lineQuestions(t, l, g.ID, bad.ID, "dec")[0]; q != nil {
		t.Errorf("undecodable graph gave %v", q)
	}
}

func TestQuestionsCacheEvicts(t *testing.T) {
	db, g := questionsDB(t)
	v1 := saveVersion(t, db, g.ID, 1, []nodes.Question{{Name: "a", Type: "yes_no", Instructions: "one"}})
	v2 := saveVersion(t, db, g.ID, 2, []nodes.Question{{Name: "b", Type: "yes_no", Instructions: "two"}})
	l := newLiner(db)
	instr := func(versionID int64) any {
		q := lineQuestions(t, l, g.ID, versionID, "dec")[0]
		if q == nil {
			return nil
		}
		return q.([]any)[0].(map[string]any)["instructions"]
	}
	if instr(v1.ID) != "one" {
		t.Fatal("v1 wrong before filling cache")
	}
	for i := range graphCacheSize + 6 {
		if q := instr(v2.ID + 100 + int64(i)); q != nil {
			t.Fatalf("missing version %d gave %v", i, q)
		}
	}
	if n := l.graphs.len(); n != graphCacheSize {
		t.Fatalf("cache holds %d", n)
	}
	if instr(v2.ID) != "two" || instr(v1.ID) != "one" || instr(v2.ID) != "two" {
		t.Fatal("wrong questions after eviction")
	}
}

func TestOneVersionLookupPerRecord(t *testing.T) {
	fx := newFixture(t)
	calls := 0
	get := fakeVersions(map[int64]blueprint.Graph{fx.Record.VersionID: fx.Graph})
	l := newLinerWith(func(ctx context.Context, groupID, id int64) (*store.BlueprintVersion, error) {
		calls++
		return get(ctx, groupID, id)
	})
	if _, err := l.line(context.Background(), fx.Record, fx.Trace); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("%d version lookups for one record", calls)
	}
}

func TestQuestionsDBError(t *testing.T) {
	db, g := questionsDB(t)
	v := saveVersion(t, db, g.ID, 1, []nodes.Question{{Name: "a", Type: "yes_no"}})
	l := newLiner(db)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()
	rec := store.ExecutionRecord{ID: 1, GroupID: g.ID, VersionID: v.ID, Event: "message"}
	if _, err := l.line(context.Background(), rec, decisionTrace(g.ID, v.ID, "dec")); err == nil {
		t.Fatal("database error was swallowed")
	}
}

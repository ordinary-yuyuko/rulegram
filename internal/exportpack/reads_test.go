package exportpack

import (
	"encoding/json"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/records"
)

func readsGraph() *blueprint.Graph {
	return &blueprint.Graph{Schema: blueprint.GraphSchemaVersion, Nodes: []blueprint.GraphNode{
		{ID: "n1", Kind: nodes.KindEventSource, Ref: "src", Config: json.RawMessage(`{"event":"message"}`)},
		{ID: "n2", Kind: nodes.KindDecision, Ref: "d1", Config: json.RawMessage(`{}`)},
		{ID: "n3", Kind: nodes.KindCondition, Ref: "c1", Config: json.RawMessage(`{}`)},
		{ID: "n4", Kind: nodes.KindEventSource, Ref: "bad", Config: json.RawMessage(`"nope"`)},
		{ID: "n5", Kind: nodes.KindKVRead, Ref: "kvdb1", Config: json.RawMessage(`{}`)},
		{ID: "n6", Kind: nodes.KindKVWrite, Ref: "kvdb2", Config: json.RawMessage(`{}`)},
	}}
}

func TestReadFieldClassCoversFieldTable(t *testing.T) {
	for typ, fs := range nodes.FieldTable {
		for _, f := range fs {
			if _, ok := readFieldClass[typ][f.Name]; !ok {
				t.Errorf("%s.%s has no class", typ, f.Name)
			}
		}
	}
	for typ, fs := range readFieldClass {
		for name := range fs {
			found := false
			for _, f := range nodes.FieldTable[typ] {
				found = found || f.Name == name
			}
			if !found {
				t.Errorf("%s.%s is classified but not in nodes.FieldTable", typ, name)
			}
		}
	}
}

func TestClassifyRead(t *testing.T) {
	g := readsGraph()
	for path, want := range map[string]string{
		"src.message.text":                  classText,
		"src.message.id":                    classMessageID,
		"src.message.link":                  classMessageLink,
		"src.message.links":                 classLinks,
		"src.message.mentions":              classContacts,
		"src.message.has_media":             classKeep,
		"src.message.date":                  classKeep,
		"run.at":                            classKeep,
		"src.sender.id":                     classUserIDs,
		"src.sender.name":                   classNames,
		"src.reply_sender.username":         classNames,
		"src.sender.bio":                    classProfiles,
		"src.sender.personal_channel":       classProfiles,
		"src.sender.personal_channel.title": classProfiles,
		"d1.q.yes":                          classDecision,
		"d1.q":                              classDecision,
		"d1":                                classDecision,
		"kvdb1.value":                       classKV,
		"kvdb1.number":                      classKV,
		"kvdb2.value":                       classKV,
		"src.message.nope":                  "",
		"src.message.text.extra":            "",
		"src.message":                       "",
		"src":                               "",
		"src.applicant.id":                  "",
		"c1.x":                              "",
		"nobody.message.text":               "",
		"bad.message.text":                  "",
		"":                                  "",
	} {
		got, ok := classifyRead(g, path)
		if want == "" {
			if ok {
				t.Errorf("%q classified as %q", path, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("%q = %q, %v; want %q", path, got, ok, want)
		}
	}
	if _, ok := classifyRead(nil, "src.message.text"); ok {
		t.Error("classified without a graph")
	}

	join := &blueprint.Graph{Nodes: []blueprint.GraphNode{{ID: "s", Kind: nodes.KindEventSource, Ref: "src", Config: json.RawMessage(`{"event":"member_join"}`)}}}
	for path, want := range map[string]string{"src.member_join.invite_link_name": classInviteLinkName, "src.inviter.id": classUserIDs, "src.member_join.method": classKeep} {
		if got, ok := classifyRead(join, path); !ok || got != want {
			t.Errorf("join %q = %q, %v; want %q", path, got, ok, want)
		}
	}
	req := &blueprint.Graph{Nodes: []blueprint.GraphNode{{ID: "s", Kind: nodes.KindEventSource, Ref: "src", Config: json.RawMessage(`{"event":"join_request"}`)}}}
	if got, ok := classifyRead(req, "src.join_request.bio"); !ok || got != classProfiles {
		t.Errorf("join_request bio = %q, %v", got, ok)
	}
}

func readsOf(t *testing.T, m map[string]any, step int) []any {
	t.Helper()
	return m["trace"].(map[string]any)["steps"].([]any)[step].(map[string]any)["condition"].(map[string]any)["reads"].([]any)
}

func TestLineReads(t *testing.T) {
	fx := newFixture(t)
	fx.Trace.Steps[1].Condition.Reads = []records.Read{
		{Path: "src.message.text", Value: "msg_text"},
		{Path: "src.sender.id", Value: 4242.0},
		{Path: "d1.q.yes", Value: true},
		{Path: "d1.q.choice", Value: "spam"},
		{Path: "src.message.made_up", Value: "made_up_value"},
		{Path: "src.message.text", Nil: true, NilAt: "src.message"},
	}
	_, m := buildLine(t, fx)
	reads := readsOf(t, m, 1)
	want := []any{"msg_text", 4242.0, true, "spam", nil, nil}
	for i, w := range want {
		r := reads[i].(map[string]any)
		v, ok := r["value"]
		if w == nil {
			if ok {
				t.Errorf("read %d has value %v", i, v)
			}
		} else if v != w {
			t.Errorf("read %d value = %v, want %v", i, v, w)
		}
		if r["path"] != fx.Trace.Steps[1].Condition.Reads[i].Path {
			t.Errorf("read %d path = %v", i, r["path"])
		}
	}
	if r := reads[5].(map[string]any); r["nil"] != true || r["nil_at"] != "src.message" {
		t.Errorf("nil read = %v", r)
	}

	fx.Graph.Nodes = fx.Graph.Nodes[1:]
	_, m = buildLine(t, fx)
	if r := readsOf(t, m, 1)[0].(map[string]any); r["value"] != nil {
		t.Errorf("source path without its node kept value %v", r["value"])
	}

	fx.Record.VersionID = 99999
	_, m = buildLine(t, fx)
	for i, r := range readsOf(t, m, 1) {
		if _, ok := r.(map[string]any)["value"]; ok {
			t.Errorf("read %d kept value without a graph", i)
		}
	}
}

package exportpack

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

func buildLine(t *testing.T, fx fixture) (string, map[string]any) {
	t.Helper()
	l := newLinerWith(fakeVersions(map[int64]blueprint.Graph{fx.Trace.VersionID: fx.Graph}))
	ln, err := l.line(context.Background(), fx.Record, fx.Trace)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ln)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return string(b), m
}

func appears(doc string, m mark) bool {
	if !m.Num {
		return strings.Contains(doc, m.Value)
	}
	return regexp.MustCompile(`(^|[^0-9])` + regexp.QuoteMeta(m.Value) + `([^0-9]|$)`).MatchString(doc)
}

func alwaysDropped(m mark) bool {
	for _, k := range m.Keys {
		if fieldTable[k] == hDrop {
			return true
		}
	}
	prefix := "steps[7]."
	if rest, ok := strings.CutPrefix(m.Path, prefix); ok {
		return !slices.Contains([]string{"node_id", "kind", "name", "status"}, rest)
	}
	return false
}

func keysOf(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestLineLeak(t *testing.T) {
	fx := newFixture(t)
	doc, _ := buildLine(t, fx)
	var dropped, kept int
	for _, m := range fx.Marks {
		switch got, drop := appears(doc, m), alwaysDropped(m); {
		case drop && got:
			t.Errorf("%s (%s) leaked", m.Path, m.Value)
		case !drop && !got:
			t.Errorf("%s (%s) missing", m.Path, m.Value)
		case drop:
			dropped++
		default:
			kept++
		}
	}
	if dropped == 0 || kept == 0 {
		t.Fatalf("fixture too thin: dropped %d kept %d", dropped, kept)
	}
}

func TestLineKeys(t *testing.T) {
	fx := newFixture(t)
	_, m := buildLine(t, fx)
	want := []string{"blueprint", "created_at", "edited", "event", "id", "images", "labels", "trace"}
	if got := keysOf(m); !slices.Equal(got, want) {
		t.Fatalf("keys %v, want %v", got, want)
	}
	if imgs, ok := m["images"].([]any); !ok || len(imgs) != 0 {
		t.Fatalf("images = %#v", m["images"])
	}
	bp := m["blueprint"].(map[string]any)
	if bp["name"] != fx.Trace.BlueprintName || bp["version"] != float64(fx.Trace.Version) || bp["id"] != float64(fx.Record.BlueprintID) {
		t.Fatalf("blueprint = %v", bp)
	}
	if l := m["labels"].([]any); len(l) != 1 || l[0] != fx.Trace.Labels[0] {
		t.Fatalf("labels = %v", l)
	}
	tr := m["trace"].(map[string]any)
	for _, k := range []string{"v", "kept_for"} {
		if _, ok := tr[k]; ok {
			t.Errorf("trace has %q", k)
		}
	}
	for _, im := range tr["images"].([]any) {
		e := im.(map[string]any)
		if _, ok := e["stored"]; ok {
			t.Error("image entry has stored")
		}
		if f, ok := e["file"]; !ok || f != nil {
			t.Errorf("image entry file = %v", f)
		}
	}
	steps := tr["steps"].([]any)
	if got := keysOf(steps[unknownStep].(map[string]any)); !slices.Equal(got, []string{"kind", "name", "node_id", "status"}) {
		t.Fatalf("unknown step keys %v", got)
	}

	fx.Trace.Labels = nil
	_, m = buildLine(t, fx)
	if l, ok := m["labels"].([]any); !ok || len(l) != 0 {
		t.Fatalf("empty labels = %#v", m["labels"])
	}
}

func TestLineMentions(t *testing.T) {
	fx := newFixture(t)
	fx.Trace.Steps[5].Action.Mentions = []records.ActionMention{
		{ID: 1, Name: "from_event", Source: "event"},
		{ID: 2, Name: "from_admins", Source: "admins"},
		{ID: 3, Name: "from_fixed", Source: "fixed"},
		{ID: 4, Name: "no_source"},
	}
	doc, m := buildLine(t, fx)
	act := m["trace"].(map[string]any)["steps"].([]any)[5].(map[string]any)["action"].(map[string]any)
	ms := act["mentions"].([]any)
	if len(ms) != 1 || ms[0].(map[string]any)["name"] != "from_event" {
		t.Fatalf("mentions = %v", ms)
	}
	if _, ok := ms[0].(map[string]any)["source"]; ok {
		t.Fatal("mention has source")
	}
	for _, s := range []string{"from_admins", "from_fixed", "no_source"} {
		if strings.Contains(doc, s) {
			t.Errorf("%s leaked", s)
		}
	}
}

func TestLineDMAdmins(t *testing.T) {
	fx := newFixture(t)
	a := fx.Trace.Steps[6].Action
	a.Recipients = []records.ActionRecipient{{ID: 777001, Name: "admin_name", Result: "undelivered", Reason: "blocked", Text: "per_admin_text"}}
	a.Text = "step_text"
	a.Result = "ok"
	doc, m := buildLine(t, fx)
	for _, s := range []string{"777001", "admin_name", "per_admin_text", "undelivered", "blocked"} {
		if strings.Contains(doc, s) {
			t.Errorf("%s leaked", s)
		}
	}
	act := m["trace"].(map[string]any)["steps"].([]any)[6].(map[string]any)["action"].(map[string]any)
	if _, ok := act["recipients"]; ok {
		t.Fatal("recipients present")
	}
	if act["text"] != "step_text" || act["result"] != "ok" {
		t.Fatalf("action = %v", act)
	}
}

func TestReasonCode(t *testing.T) {
	for in, want := range map[string]string{
		"upstream.timeout":             "upstream.timeout",
		"rate-limit_2":                 "rate-limit_2",
		"":                             "",
		"dial tcp: connection refused": "other",
		"Upstream.Timeout":             "other",
		strings.Repeat("a", 64):        strings.Repeat("a", 64),
		strings.Repeat("a", 65):        "other",
		"超时":                           "other",
	} {
		if got := reasonCode(in); got != want {
			t.Errorf("reasonCode(%q) = %q, want %q", in, got, want)
		}
	}

	fx := newFixture(t)
	fx.Trace.Steps[1].Error.Reason = "upstream.timeout"
	fx.Trace.Steps[2].Error.Reason = "dial tcp 10.0.0.1: connection reset"
	fx.Trace.Steps[0].Decision.Attempts[0].Outcome = "bad outcome"
	fx.Trace.Steps[4].Action.Reason = "Some Raw Error"
	_, m := buildLine(t, fx)
	steps := m["trace"].(map[string]any)["steps"].([]any)
	step := func(i int) map[string]any { return steps[i].(map[string]any) }
	if r := step(1)["error"].(map[string]any)["reason"]; r != "upstream.timeout" {
		t.Errorf("kept reason = %v", r)
	}
	if r := step(2)["error"].(map[string]any)["reason"]; r != "other" {
		t.Errorf("raw reason = %v", r)
	}
	if r := step(0)["decision"].(map[string]any)["attempts"].([]any)[0].(map[string]any)["outcome"]; r != "other" {
		t.Errorf("attempt outcome = %v", r)
	}
	if r := step(4)["action"].(map[string]any)["reason"]; r != "other" {
		t.Errorf("action reason = %v", r)
	}
}

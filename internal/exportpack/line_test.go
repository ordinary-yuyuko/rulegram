package exportpack

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/records"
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
	prefix := fmt.Sprintf("steps[%d].", unknownStep)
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

func kvTrace() records.Trace {
	tr := messageTrace(material.Person{ID: 4242, Name: "Bob"}, "hello")
	tr.VersionID = 5
	exists := true
	tr.Steps = []records.Step{
		{NodeID: "w", Kind: "kv_write", Name: "写", Status: "ok", KV: &records.KVStep{Op: "set", Args: map[string]string{"key": "note:4242", "value": "Bob said hi", "expires_in": "600"}, Write: true, WaitedMS: 7,
			Result: &records.KVResult{OK: &exists, Full: false}}},
		{NodeID: "g", Kind: "kv_read", Name: "读", Status: "ok", KV: &records.KVStep{Op: "get", Args: map[string]string{"key": "note:4242"},
			Result: &records.KVResult{Exists: &exists, Value: "Bob said hi", Number: 4242.0, Bool: true}}},
		{NodeID: "n", Kind: "kv_write", Name: "数", Status: "ok", KV: &records.KVStep{Op: "incr", Args: map[string]string{"key": "warn:4242", "amount": "1"}, Write: true, DryRun: true,
			Result: &records.KVResult{Value: 4242.0}}},
		{NodeID: "c", Kind: "condition", Name: "条件", Status: "ok", Condition: &records.ConditionStep{Expr: "kvdb2.value != \"\"", Reads: []records.Read{
			{Path: "kvdb2.value", Value: "Bob said hi"}, {Path: "kvdb2.number", Value: 4242.0}, {Path: "kvdb2.exists", Value: true}}}},
		{NodeID: "x", Kind: "kv_write", Name: "坏", Status: "failed", Error: &records.StepError{Category: "group_kv", Reason: "kv_wrong_type"},
			KV: &records.KVStep{Op: "set", Args: map[string]string{}, Write: true, Error: &records.ExprIssue{Code: "expr_other", From: 6, To: 20, Detail: "secret detail", Field: "value"}}},
	}
	return tr
}

func kvGraph() blueprint.Graph {
	return blueprint.Graph{Schema: blueprint.GraphSchemaVersion, Nodes: []blueprint.GraphNode{
		{ID: "s", Kind: "event_source", Ref: "src", Config: json.RawMessage(`{"event":"message"}`)},
		{ID: "g", Kind: "kv_read", Ref: "kvdb2", Config: json.RawMessage(`{"op":"get","key":"note:{{ src.sender.id }}","max_wait":10}`)},
	}}
}

func TestLineKV(t *testing.T) {
	for _, redact := range []bool{false, true} {
		l := newLinerWith(fakeVersions(map[int64]blueprint.Graph{5: kvGraph()}))
		l.group = groupInfo{ChatID: -1001234567, Title: "Current Group", Username: new("curgroup")}
		if redact {
			opts := []string{"user_ids", "names"}
			l.redaction = &opts
		}
		m := lineMap(t, l, kvTrace())
		steps := m["trace"].(map[string]any)["steps"].([]any)
		kv := func(i int) map[string]any { return steps[i].(map[string]any)["kv"].(map[string]any) }
		args := kv(0)["args"].(map[string]any)
		read := kv(1)["result"].(map[string]any)
		cond := steps[3].(map[string]any)["condition"].(map[string]any)["reads"].([]any)
		texts := []any{args["key"], args["value"], read["value"], cond[0].(map[string]any)["value"]}
		for i, v := range texts {
			s, _ := v.(string)
			leaked := strings.Contains(s, "4242") || strings.Contains(s, "Bob")
			if redact == leaked || s == "" {
				t.Errorf("redact %v: text %d = %q", redact, i, s)
			}
		}
		if args["expires_in"] != "600" || kv(0)["op"] != "set" || kv(0)["write"] != true || kv(0)["waited_ms"] != 7.0 {
			t.Errorf("write step %v", kv(0))
		}
		if got := keysOf(read); !slices.Equal(got, []string{"exists", "full", "value"}) {
			t.Errorf("read result keys %v", got)
		}
		if kv(2)["result"].(map[string]any)["value"] != 4242.0 || kv(2)["dry_run"] != true {
			t.Errorf("number result %v", kv(2))
		}
		if cond[1].(map[string]any)["value"] != 4242.0 || cond[2].(map[string]any)["value"] != true {
			t.Errorf("condition reads %v", cond)
		}
		if e := kv(4)["error"].(map[string]any); e["code"] != "expr_other" || e["from"] != 6.0 || e["detail"] != nil || e["field"] != "value" {
			t.Errorf("kv error %v", e)
		}
	}
}

func TestLineStepHeld(t *testing.T) {
	fx := newFixture(t)
	i := slices.Index(fixtureKinds, "send_message")
	fx.Trace.Steps[i].Held = records.HeldOwnerEnable
	_, m := buildLine(t, fx)
	steps := m["trace"].(map[string]any)["steps"].([]any)
	if got := steps[i].(map[string]any)["held"]; got != records.HeldOwnerEnable {
		t.Fatalf("held = %v", got)
	}
	fx.Trace.Steps[i].Held = ""
	_, m = buildLine(t, fx)
	steps = m["trace"].(map[string]any)["steps"].([]any)
	if _, ok := steps[i].(map[string]any)["held"]; ok {
		t.Fatal("empty held exported")
	}
	if _, ok := steps[unknownStep].(map[string]any)["held"]; ok {
		t.Fatal("unknown step exported held")
	}
}

func withTraceBot(t *testing.T, tr records.Trace, bot map[string]any) records.Trace {
	t.Helper()
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["bot"] = bot
	if b, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	var out records.Trace
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLineTraceBot(t *testing.T) {
	fx := newFixture(t)
	fx.Trace = withTraceBot(t, fx.Trace, map[string]any{"id": 7001, "owner_tg_id": 424242})
	_, m := buildLine(t, fx)
	bot, ok := m["trace"].(map[string]any)["bot"].(map[string]any)
	if !ok || bot["id"] != 7001.0 || bot["owner_tg_id"] != 424242.0 {
		t.Fatalf("trace.bot = %v", m["trace"].(map[string]any)["bot"])
	}

	doc := buildRedacted(t, fx, []string{optUserIDs})
	var red map[string]any
	if err := json.Unmarshal([]byte(doc), &red); err != nil {
		t.Fatal(err)
	}
	bot, ok = red["trace"].(map[string]any)["bot"].(map[string]any)
	if !ok || bot["id"] != 7001.0 {
		t.Fatalf("redacted trace.bot = %v", red["trace"].(map[string]any)["bot"])
	}
	if _, has := bot["owner_tg_id"]; has || strings.Contains(doc, "424242") {
		t.Fatalf("owner_tg_id exported with user IDs removed: %v", bot)
	}

	fx = newFixture(t)
	fx.Trace.Bot = nil
	_, m = buildLine(t, fx)
	if _, has := m["trace"].(map[string]any)["bot"]; has {
		t.Fatal("trace without bot exported one")
	}
}

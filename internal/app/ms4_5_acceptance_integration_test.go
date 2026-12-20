//go:build integration

package app_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

func msCondNode(id, ref, expr string) map[string]any {
	return map[string]any{"id": id, "kind": "condition", "ref": ref, "name": "条件" + ref, "position": map[string]any{"x": 480, "y": 0},
		"config": map[string]any{"expr": expr}}
}

func msDecision(id, ref string, upID, presetID int64, questions ...map[string]any) map[string]any {
	qs := make([]any, len(questions))
	for i, q := range questions {
		qs[i] = q
	}
	return map[string]any{"id": id, "kind": "decision", "ref": ref, "name": "决策" + ref, "position": map[string]any{"x": 240, "y": 0},
		"config": map[string]any{
			"llm_upstream": map[string]any{"kind": "platform", "id": upID},
			"model":        map[string]any{"preset_id": presetID},
			"blocks":       []string{"message"},
			"questions":    qs,
		}}
}

func msYesNo(name string) map[string]any {
	return map[string]any{"name": name, "type": "yes_no", "instructions": "是否 " + name, "options": []any{}}
}

func msChoice(name string, opts ...string) map[string]any {
	os := make([]any, len(opts))
	for i, o := range opts {
		os[i] = map[string]any{"name": o, "description": o}
	}
	return map[string]any{"name": name, "type": "choice", "instructions": "哪一类", "options": os}
}

func msRecord(id, label string) map[string]any {
	return map[string]any{"id": id, "kind": "record_sink", "ref": id, "name": "记录" + id, "position": map[string]any{"x": 720, "y": 0},
		"config": map[string]any{"label": label}}
}

func msStop(id string) map[string]any {
	return map[string]any{"id": id, "kind": "stop", "ref": id, "name": "终结" + id, "position": map[string]any{"x": 960, "y": 0}, "config": map[string]any{}}
}

func msLink(id, from, fromPort, to, toPort string) map[string]any {
	return map[string]any{"id": id, "from": map[string]any{"node": from, "port": fromPort}, "to": map[string]any{"node": to, "port": toPort}}
}

func msBranch(dec map[string]any, expr string, extraNodes []any, extraEdges []any) map[string]any {
	ref := dec["ref"].(string)
	ns := append([]any{plSource(false, false, false), dec, msCondNode("c1", "c1", expr), msRecord("r1", "疑似"), msStop("s1")}, extraNodes...)
	es := append([]any{
		edge("x1", "src", dec["id"].(string)),
		edge("x2", dec["id"].(string), "c1"),
		msLink("x3", "c1", "yes", "r1", "in"),
		edge("x4", "r1", "s1"),
		msLink("x5", dec["id"].(string), "result", "c1", ref),
	}, extraEdges...)
	return graph2(ns, es)
}

type msCheckJSON struct {
	Errors     []bpWarningJSON `json:"errors"`
	Warnings   []bpWarningJSON `json:"warnings"`
	Conditions map[string]struct {
		Inputs []struct {
			Port string `json:"port"`
			Node string `json:"node"`
			Var  string `json:"var"`
			Type string `json:"type"`
		} `json:"inputs"`
	} `json:"conditions"`
	Scope map[string]any `json:"scope"`
}

func (e *plEnv) msCheck(t *testing.T, g map[string]any) msCheckJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPost, "/api/groups/"+gcIDs(e.gid)+"/blueprint-check", map[string]any{"graph": g})
	r.want(t, "checkBlueprintGraph", http.StatusOK)
	var out msCheckJSON
	mustJSON(t, r.body, &out)
	return out
}

func (e *plEnv) msEnableOnly(t *testing.T, gs ...map[string]any) []int64 {
	t.Helper()
	for _, old := range e.active {
		e.setEnabled(t, old, false)
	}
	e.active = nil
	for _, g := range gs {
		e.seq++
		d := e.bpCreate(t, e.owner, "ms45-"+gcIDs(int64(e.seq)))
		e.bpSave(t, e.owner, d.ID, 1, g).want(t, "saveBlueprintVersion", http.StatusCreated)
		e.setEnabled(t, d.ID, true)
		e.active = append(e.active, d.ID)
	}
	return e.active
}

func (e *plEnv) msRequests(path string) int {
	n := 0
	for _, r := range e.up.Requests() {
		if r.Method == http.MethodPost && strings.Contains(r.Path, path) {
			n++
		}
	}
	return n
}

func msPath(tr records.Trace) string {
	var parts []string
	for _, s := range tr.Steps {
		p := s.NodeID
		if s.Kind == "condition" && s.Port != nil {
			p += "(" + *s.Port + ")"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ",")
}

func (e *plEnv) msLastTrace(t *testing.T, id int64, n int) records.Trace {
	t.Helper()
	ts := e.waitTraces(t, id, n)
	return e.trace(t, id, ts[0].ID).Trace
}

func TestMS45Acceptance(t *testing.T) {
	const chat = int64(-1008945)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	oa, oaPreset := e.platform(t, "OA", "openai-compatible", e.up.OpenAIURL(), "gpt-test")
	push := func(text string) { e.push(models.Message{Text: text}) }

	t.Run("US1/1-2 money branch", func(t *testing.T) {
		g := msBranch(msDecision("k3f9a2", "d1", e.jev, e.jevPreset, msYesNo("money")), "d1.money.prob >= 0.5", nil, nil)
		ck := e.msCheck(t, g)
		if len(ck.Errors) != 0 || len(ck.Conditions["c1"].Inputs) != 1 || ck.Conditions["c1"].Inputs[0].Port != "d1" ||
			ck.Conditions["c1"].Inputs[0].Node != "k3f9a2" || ck.Conditions["c1"].Inputs[0].Var != "result" || ck.Scope["d1"] == nil {
			t.Fatalf("check: %+v", ck)
		}
		ids := e.msEnableOnly(t, g, e.jevChain("后面", plSource(false, false, false)))
		branch, after := ids[0], ids[1]
		e.debug(t, branch, true)

		e.up.SetAnswers(map[string]string{"q1": "0.2"})
		before := e.recordCount(t)
		push("今天天气不错")
		rs := e.WaitRecords(t, e.gid, before+1, plWait)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != before+1 {
			t.Fatalf("records = %d, want %d", n, before+1)
		}
		last := e.detail(t, e.owner, rs[len(rs)-1].ID)
		if last.BlueprintID != after || last.Label == nil || *last.Label != "后面" {
			t.Fatalf("later blueprint record: %+v", last.plRecordJSON)
		}
		tr := e.msLastTrace(t, branch, 1)
		if msPath(tr) != "src,k3f9a2,c1(no)" || tr.Outcome != "ended" || len(tr.Records) != 0 {
			t.Fatalf("low trace %s %s %+v", msPath(tr), tr.Outcome, tr.Records)
		}

		e.up.SetAnswers(map[string]string{"q1": "0.8"})
		before = e.recordCount(t)
		push("转账 500 给我")
		rs = e.WaitRecords(t, e.gid, before+1, plWait)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != before+1 {
			t.Fatalf("records = %d, want %d (later blueprint ran?)", n, before+1)
		}
		dt := e.detail(t, e.owner, rs[len(rs)-1].ID)
		tr = dt.Trace
		if dt.BlueprintID != branch || dt.Label == nil || *dt.Label != "疑似" || msPath(tr) != "src,k3f9a2,c1(yes),r1,s1" ||
			!slices.Equal(stepKinds(tr), []string{"event_source", "decision", "condition", "record_sink", "stop"}) {
			t.Fatalf("high record %+v path %s", dt.plRecordJSON, msPath(tr))
		}
		c := tr.Steps[2].Condition
		if c == nil || c.Expr != "d1.money.prob >= 0.5" || c.Result == nil || !*c.Result || len(c.Reads) != 1 ||
			c.Reads[0].Path != "d1.money.prob" || c.Reads[0].Value != 0.8 || c.Error != nil {
			t.Fatalf("condition step %+v", c)
		}
	})

	t.Run("US1/3 choice in and confidence", func(t *testing.T) {
		g := msBranch(msDecision("k1", "d1", e.jev, e.jevPreset, msChoice("kind", "chat", "ad", "scam")),
			`d1.kind.answer in ["ad", "scam"] and d1.kind.confidence >= 0.8`, nil, nil)
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check: %+v", ck.Errors)
		}
		id := e.msEnableOnly(t, g)[0]
		e.debug(t, id, true)
		for i, tc := range []struct {
			answer string
			port   string
		}{{"scam", "yes"}, {"chat", "no"}} {
			e.up.SetAnswers(map[string]string{"q1": tc.answer})
			push("消息 " + tc.answer)
			tr := e.msLastTrace(t, id, i+1)
			c := tr.Steps[2].Condition
			if tr.Steps[2].Port == nil || *tr.Steps[2].Port != tc.port || c == nil || len(c.Reads) != 2 || c.Reads[0].Value != tc.answer || c.Reads[1].Value != 0.9 {
				t.Fatalf("%s: path %s cond %+v", tc.answer, msPath(tr), c)
			}
		}
	})

	t.Run("US1/4 no branch to llm decision", func(t *testing.T) {
		d2 := msDecision("k2", "d2", oa, oaPreset, msYesNo("ad"))
		g := msBranch(msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("other"), msYesNo("money")), "d1.money.prob >= 0.5",
			[]any{d2}, []any{msLink("x6", "c1", "no", "k2", "in")})
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check: %+v", ck.Errors)
		}
		id := e.msEnableOnly(t, g)[0]
		e.debug(t, id, true)
		for i, tc := range []struct {
			prob  string
			calls int
			path  string
		}{{"0.8", 0, "src,k1,c1(yes),r1,s1"}, {"0.2", 1, "src,k1,c1(no),k2"}} {
			e.up.SetAnswers(map[string]string{"q2": tc.prob})
			before := e.msRequests("/openai")
			push("消息 " + tc.prob)
			tr := e.msLastTrace(t, id, i+1)
			e.WaitIdle(t)
			if got := e.msRequests("/openai") - before; got != tc.calls || msPath(tr) != tc.path {
				t.Fatalf("prob %s: llm calls %d path %s", tc.prob, got, msPath(tr))
			}
		}
	})

	t.Run("US1/5 true and false", func(t *testing.T) {
		for _, tc := range []struct {
			expr string
			port string
		}{{"true", "yes"}, {"false", "no"}} {
			g := graph2([]any{plSource(false, false, false), msCondNode("c1", "c1", tc.expr), msRecord("r1", "常量")},
				[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "r1", "in")})
			ck := e.msCheck(t, g)
			if len(ck.Errors) != 0 || len(ck.Conditions["c1"].Inputs) != 0 {
				t.Fatalf("%s check: %+v", tc.expr, ck)
			}
			id := e.msEnableOnly(t, g)[0]
			e.debug(t, id, true)
			push("常量 " + tc.expr)
			tr := e.msLastTrace(t, id, 1)
			if tr.Steps[1].Port == nil || *tr.Steps[1].Port != tc.port || (tc.port == "yes") != (len(tr.Records) == 1) {
				t.Fatalf("%s: path %s records %+v", tc.expr, msPath(tr), tr.Records)
			}
		}
	})

	t.Run("US1/6 count", func(t *testing.T) {
		g := msBranch(msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("a"), msYesNo("b"), msYesNo("c")),
			`count([d1.a.answer == "yes", d1.b.answer == "yes", d1.c.answer == "yes"], #) >= 2`, nil, nil)
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check: %+v", ck.Errors)
		}
		id := e.msEnableOnly(t, g)[0]
		e.debug(t, id, true)
		for i, tc := range []struct {
			answers map[string]string
			port    string
		}{
			{map[string]string{"q1": "0.9", "q2": "0.9", "q3": "0.1"}, "yes"},
			{map[string]string{"q1": "0.9", "q2": "0.1", "q3": "0.1"}, "no"},
		} {
			e.up.SetAnswers(tc.answers)
			push("count")
			tr := e.msLastTrace(t, id, i+1)
			if tr.Steps[2].Port == nil || *tr.Steps[2].Port != tc.port {
				t.Fatalf("%v: path %s", tc.answers, msPath(tr))
			}
		}
	})

	t.Run("US1/7 llm uncertain", func(t *testing.T) {
		g := msBranch(msDecision("k2", "d2", oa, oaPreset, msYesNo("ad")), `d2.ad.answer == "uncertain"`, nil, nil)
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check: %+v", ck.Errors)
		}
		e.msEnableOnly(t, g)
		e.up.SetAnswers(map[string]string{"q1": "uncertain"})
		before := e.recordCount(t)
		push("不好说")
		rs := e.WaitRecords(t, e.gid, before+1, plWait)
		tr := e.detail(t, e.owner, rs[len(rs)-1].ID).Trace
		if msPath(tr) != "src,k2,c1(yes),r1,s1" || tr.Steps[2].Condition.Reads[0].Value != "uncertain" {
			t.Fatalf("path %s cond %+v", msPath(tr), tr.Steps[2].Condition)
		}
	})
}

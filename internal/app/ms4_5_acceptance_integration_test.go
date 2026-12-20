//go:build integration

package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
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

func msSchema1(nodes ...map[string]any) string {
	ns := make([]any, len(nodes))
	es := []any{}
	for i, n := range nodes {
		c := map[string]any{}
		for k, v := range n {
			if k != "ref" {
				c[k] = v
			}
		}
		ns[i] = c
		if i > 0 {
			es = append(es, edge("e"+string(rune('0'+i)), nodes[i-1]["id"].(string), n["id"].(string)))
		}
	}
	b, _ := json.Marshal(map[string]any{"schema": 1, "nodes": ns, "edges": es})
	return string(b)
}

func (e *plEnv) msInsertV1(t *testing.T, event string, src map[string]any, doc string) int64 {
	t.Helper()
	e.seq++
	r := e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "ms45v1-" + gcIDs(int64(e.seq)), "event": event})
	r.want(t, "createBlueprint", http.StatusCreated)
	id := gcID(t, r.body)
	ctx := t.Context()
	v1, err := store.GetVersion(ctx, e.DB, e.gid, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(src["config"])
	now := time.Now().UTC()
	if err := store.InsertVersion(ctx, e.DB, &store.BlueprintVersion{BlueprintID: id, GroupID: e.gid, Version: 2, Graph: doc, SavedBy: v1.SavedBy, SavedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkReplaced(ctx, e.DB, e.gid, id, 1, now); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateBlueprintFields(ctx, e.DB, e.gid, id, map[string]any{"current_version": 2, "source_config": string(cfg), "updated_at": now}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *plEnv) msOnly(t *testing.T, id int64) {
	t.Helper()
	for _, old := range e.active {
		e.setEnabled(t, old, false)
	}
	e.setEnabled(t, id, true)
	e.active = []int64{id}
}

func (e *plEnv) msRawGraph(t *testing.T, id int64) json.RawMessage {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(id)), nil)
	r.want(t, "getBlueprint", http.StatusOK)
	var d struct {
		Graph json.RawMessage `json:"graph"`
	}
	mustJSON(t, r.body, &d)
	return d.Graph
}

type msGraphJSON struct {
	Nodes []struct {
		ID  string `json:"id"`
		Ref string `json:"ref"`
	} `json:"nodes"`
	Edges []struct {
		ID   string            `json:"id"`
		From map[string]string `json:"from"`
		To   map[string]string `json:"to"`
	} `json:"edges"`
}

func msEdges(g msGraphJSON) string {
	var parts []string
	for _, x := range g.Edges {
		parts = append(parts, x.ID+":"+x.From["node"]+"."+x.From["port"]+">"+x.To["node"]+"."+x.To["port"])
	}
	return strings.Join(parts, ",")
}

type msIssue struct {
	Location string
	Code     string
	From     *int
	To       *int
	Param    string
	Detail   string
}

func (i msIssue) String() string {
	s := i.Location + " " + i.Code
	if i.From != nil && i.To != nil {
		s += fmt.Sprintf(" [%d,%d)", *i.From, *i.To)
	}
	if i.Param != "" {
		s += " param=" + i.Param
	}
	if i.Detail != "" {
		s += " detail=" + i.Detail
	}
	return s
}

func msIssues(is []msIssue) []string {
	out := make([]string, len(is))
	for i, x := range is {
		out[i] = x.String()
	}
	return out
}

func (e *plEnv) msCheckIssues(t *testing.T, g map[string]any) []string {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPost, "/api/groups/"+gcIDs(e.gid)+"/blueprint-check", map[string]any{"graph": g})
	r.want(t, "checkBlueprintGraph", http.StatusOK)
	var out struct {
		Errors []struct {
			Location string `json:"location"`
			Code     string `json:"code"`
			From     *int   `json:"from"`
			To       *int   `json:"to"`
			Param    string `json:"param"`
			Detail   string `json:"detail"`
		} `json:"errors"`
	}
	mustJSON(t, r.body, &out)
	is := make([]msIssue, len(out.Errors))
	for i, x := range out.Errors {
		is[i] = msIssue{x.Location, x.Code, x.From, x.To, x.Param, x.Detail}
	}
	return msIssues(is)
}

func (e *plEnv) msSaveIssues(t *testing.T, id int64, g map[string]any) []string {
	t.Helper()
	r := e.bpSave(t, e.owner, id, 1, g)
	r.wantReason(t, "save", http.StatusUnprocessableEntity, "graph_invalid")
	var out struct {
		Errors []struct {
			Location string `json:"location"`
			Message  string `json:"message"`
			Value    *struct {
				From   *int   `json:"from"`
				To     *int   `json:"to"`
				Param  string `json:"param"`
				Detail string `json:"detail"`
			} `json:"value"`
		} `json:"errors"`
	}
	mustJSON(t, r.body, &out)
	is := make([]msIssue, len(out.Errors))
	for i, x := range out.Errors {
		is[i] = msIssue{Location: x.Location, Code: x.Message}
		if x.Value != nil {
			is[i].From, is[i].To, is[i].Param, is[i].Detail = x.Value.From, x.Value.To, x.Value.Param, x.Value.Detail
		}
	}
	return msIssues(is)
}

func msWithout(g map[string]any, edgeID string) map[string]any {
	var es []any
	for _, x := range g["edges"].([]any) {
		if x.(map[string]any)["id"] != edgeID {
			es = append(es, x)
		}
	}
	g["edges"] = es
	return g
}

func (e *plEnv) msEnableJoin(t *testing.T, g map[string]any) int64 {
	t.Helper()
	for _, old := range e.active {
		e.setEnabled(t, old, false)
	}
	e.seq++
	r := e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "ms45j-" + gcIDs(int64(e.seq)), "event": "member_join"})
	r.want(t, "createBlueprint", http.StatusCreated)
	id := gcID(t, r.body)
	e.bpSave(t, e.owner, id, 1, g).want(t, "saveBlueprintVersion", http.StatusCreated)
	e.setEnabled(t, id, true)
	e.active = []int64{id}
	return id
}

func msVarBranch(src map[string]any, v string) map[string]any {
	return graph2([]any{src, msCondNode("c1", "c1", "src."+v+" != nil"), msRecord("r1", v)},
		[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "r1", "in"), msLink("x3", "src", v, "c1", "src."+v)})
}

func TestMS45Acceptance(t *testing.T) {
	const chat = int64(-1008945)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	oa, oaPreset := e.platform(t, "OA", "openai-compatible", e.up.OpenAIURL(), "gpt-test")
	push := func(text string) { e.push(models.Message{Text: text}) }
	if err := e.DB.Model(&store.Group{}).Where("id = ?", e.gid).Update("blueprint_limit", 50).Error; err != nil {
		t.Fatal(err)
	}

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

	t.Run("US2/6-12 save and check agree", func(t *testing.T) {
		d := e.bpCreate(t, e.owner, "ms45-us2")
		e.setEnabled(t, d.ID, false)
		jevMoney := func() map[string]any { return msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money")) }
		jevAd := func() map[string]any { return msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("ad")) }
		oaAd := func() map[string]any { return msDecision("k2", "d2", oa, oaPreset, msYesNo("ad")) }
		long := strings.Repeat("d1.money.prob >= 0.5 or ", 42) + "true"
		joinSrc := mjSource(true)
		joinSrc["id"], joinSrc["ref"] = "src", "src"
		cases := []struct {
			name string
			g    map[string]any
			want []string
		}{
			{"6 edges", map[string]any{"schema": 2, "nodes": []any{plSource(false, false, false), jevMoney(),
				msDecision("k9", "d9", e.jev, e.jevPreset, msYesNo("x")), msCondNode("c1", "c1", "d1.money.prob > 0.5"), msRecord("r1", "疑似"), msStop("s1")},
				"edges": []any{
					edge("x1", "src", "k1"),
					msLink("x2", "src", "sender", "k1", "event"),
					edge("x3", "k1", "c1"),
					msLink("x4", "k1", "result", "c1", "d1"),
					msLink("x5", "c1", "yes", "r1", "in"),
					msLink("x6", "c1", "yes", "s1", "in"),
					msLink("x7", "r1", "out", "k9", "event"),
					msLink("x8", "src", "message", "k9", "event"),
					msLink("x9", "src", "reply_message", "k9", "event"),
					msLink("x10", "k1", "result", "k9", "in"),
				}}, []string{
				"edges/x2 edge_type_mismatch param=event,participant",
				"edges/x6 output_taken",
				"edges/x7 edge_kind_mismatch",
				"edges/x9 input_taken",
				"edges/x10 edge_kind_mismatch",
			}},
			{"6 cycle unreachable unconnected", graph2([]any{plSource(false, false, false), jevMoney(), msRecord("r1", "疑似"), msStop("s1"), msStop("s2"), msStop("s3")},
				[]any{edge("x1", "src", "k1"), edge("x2", "k1", "r1"), edge("x3", "s2", "s3"), edge("x4", "s3", "s2")}), []string{
				"nodes/s2 cycle",
				"nodes/s3 cycle",
				"nodes/s1 unreachable",
				"nodes/s2 unreachable",
				"nodes/s3 unreachable",
				"nodes/s1/ports/in input_unconnected",
			}},
			{"7 syntax", msBranch(jevMoney(), "d1.money.prob >=", nil, nil), []string{"nodes/c1/config/expr expr_syntax [15,16)"}},
			{"7 unknown question", msBranch(jevMoney(), "d1.mony.prob >= 0.5", nil, nil), []string{"nodes/c1/config/expr expr_unknown_field [3,7) param=mony"}},
			{"7 unknown ref", msWithout(msBranch(jevMoney(), "d3.money.prob >= 0.5", nil, nil), "x5"), []string{"nodes/c1/config/expr expr_unknown_name [0,2) param=d3"}},
			{"7 prob on llm protocol", msBranch(oaAd(), "d2.ad.prob >= 0.5", nil, nil), []string{"nodes/c1/config/expr expr_unknown_field [6,10) param=prob"}},
			{"8 yse", msBranch(jevAd(), `d1.ad.answer == "yse"`, nil, nil), []string{"nodes/c1/config/expr expr_value_not_allowed [16,21) param=yse detail=yes,no"}},
			{"8 jev uncertain", msBranch(jevAd(), `d1.ad.answer == "uncertain"`, nil, nil), []string{"nodes/c1/config/expr expr_value_not_allowed [16,27) param=uncertain detail=yes,no"}},
			{"9 only nil", msWithout(msBranch(jevAd(), `src.sender == "x"`, nil, []any{msLink("x6", "src", "sender", "c1", "src.sender")}), "x5"),
				[]string{"nodes/c1/config/expr expr_only_nil [0,10) param=src.sender"}},
			{"9 optional chain", msBranch(oaAd(), `d2?.ad?.answer == "yes"`, nil, nil), []string{"nodes/c1/config/expr expr_optional_chain [0,14)"}},
			{"9 time functions", msWithout(msBranch(jevAd(), `now() > date("2026-01-01")`, nil, nil), "x5"), []string{"nodes/c1/config/expr expr_unknown_name [0,3) param=now"}},
			{"9 too long", msBranch(jevMoney(), long, nil, nil), []string{fmt.Sprintf("nodes/c1/config/expr expr_too_long [0,%d)", len(long))}},
			{"10 no data line", msWithout(msBranch(jevMoney(), "d1.money.prob >= 0.5", nil, nil), "x5"), []string{"nodes/c1/ports/d1 input_unconnected"}},
			{"12 event changed", graph2([]any{joinSrc, msCondNode("c1", "c1", "src.reply_sender != nil"), msRecord("r1", "入群")},
				[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "r1", "in"), msLink("x3", "src", "reply_sender", "c1", "src.reply_sender")}), []string{
				"edges/x3 edge_endpoint_invalid",
				"nodes/c1/config/expr expr_unknown_field [4,16) param=reply_sender",
			}},
		}
		for _, tc := range cases {
			check := e.msCheckIssues(t, tc.g)
			save := e.msSaveIssues(t, d.ID, tc.g)
			if !slices.Equal(check, save) {
				t.Errorf("%s: check %q, save %q", tc.name, check, save)
			}
			if !slices.Equal(save, tc.want) {
				t.Errorf("%s: save %q, want %q", tc.name, save, tc.want)
			}
		}

		ok := msBranch(jevMoney(), "d1.money.prob >= 0.5", nil, nil)
		if check := e.msCheckIssues(t, ok); len(check) != 0 {
			t.Fatalf("valid check %q", check)
		}
		e.bpSave(t, e.owner, d.ID, 1, ok).want(t, "save valid", http.StatusCreated)
		msg := graph2([]any{plSource(false, false, false), msCondNode("c1", "c1", "src.reply_sender != nil"), msRecord("r1", "回复")},
			[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "r1", "in"), msLink("x3", "src", "reply_sender", "c1", "src.reply_sender")})
		if check := e.msCheckIssues(t, msg); len(check) != 0 {
			t.Fatalf("message source check %q", check)
		}
		e.bpSave(t, e.owner, d.ID, 2, msg).want(t, "save message source", http.StatusCreated)
	})

	t.Run("US4/1 merge", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money")),
			msCondNode("c1", "c1", "d1.money.prob >= 0.5"), msCondNode("c2", "c2", "d1.money.prob < 0.3"), msRecord("r1", "汇合")},
			[]any{edge("x1", "src", "k1"), edge("x2", "k1", "c1"), msLink("x3", "c1", "yes", "r1", "in"), msLink("x4", "c1", "no", "c2", "in"),
				msLink("x5", "c2", "yes", "r1", "in"), msLink("x6", "k1", "result", "c1", "d1"), msLink("x7", "k1", "result", "c2", "d1")})
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check: %+v", ck.Errors)
		}
		id := e.msEnableOnly(t, g)[0]
		for _, tc := range []struct{ prob, path string }{{"0.8", "src,k1,c1(yes),r1"}, {"0.2", "src,k1,c1(no),c2(yes),r1"}} {
			e.up.SetAnswers(map[string]string{"q1": tc.prob})
			before := e.recordCount(t)
			push("汇合 " + tc.prob)
			got := e.latest(t, before+1)
			e.WaitIdle(t)
			if n := e.recordCount(t); n != before+1 || got.BlueprintID != id || got.Label == nil || *got.Label != "汇合" || msPath(got.Trace) != tc.path {
				t.Fatalf("prob %s: records %d, %+v path %s", tc.prob, n-before, got.plRecordJSON, msPath(got.Trace))
			}
		}
	})

	t.Run("US4/2 chained records", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), msRecord("r0", "疑似"), msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money")), msRecord("r1", "已确认")},
			[]any{edge("x1", "src", "r0"), edge("x2", "r0", "k1"), edge("x3", "k1", "r1")})
		e.msEnableOnly(t, g)
		before := e.recordCount(t)
		push("串联")
		got := e.latest(t, before+1)
		e.WaitIdle(t)
		rs := got.Trace.Records
		if n := e.recordCount(t); n != before+1 || got.Label == nil || *got.Label != "已确认" || len(rs) != 2 ||
			rs[0].NodeID != "r0" || *rs[0].Label != "疑似" || rs[1].NodeID != "r1" || *rs[1].Label != "已确认" || got.Summary.Failed != nil {
			t.Fatalf("records %d, %+v trace records %+v", n-before, got.plRecordJSON, rs)
		}
	})

	t.Run("US4/3 last record without label", func(t *testing.T) {
		last := msRecord("r1", "")
		last["config"] = map[string]any{"label": nil}
		g := graph2([]any{plSource(false, false, false), msRecord("r0", "疑似"), last}, []any{edge("x1", "src", "r0"), edge("x2", "r0", "r1")})
		e.msEnableOnly(t, g)
		before := e.recordCount(t)
		push("无标签")
		got := e.latest(t, before+1)
		e.WaitIdle(t)
		if got.Label != nil || len(got.Trace.Records) != 2 || *got.Trace.Records[0].Label != "疑似" || got.Trace.Records[1].Label != nil {
			t.Fatalf("%+v records %+v", got.plRecordJSON, got.Trace.Records)
		}
		for _, it := range e.list(t, e.owner, url.Values{"label": {"疑似"}}).Items {
			if it.ID == got.ID {
				t.Fatal("label filter matched an earlier record node's label")
			}
		}
	})

	t.Run("US4/4 failure after record", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), msRecord("r0", "疑似"), msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money"))},
			[]any{edge("x1", "src", "r0"), edge("x2", "r0", "k1")})
		id := e.msEnableOnly(t, g)[0]
		e.up.Script(fakellm.Step{Status: http.StatusUnauthorized, Body: `{"error":{"code":"unauthorized","message":"bad key"}}`})
		before := e.recordCount(t)
		push("记录后失败")
		got := e.latest(t, before+1)
		ts := e.waitTraces(t, id, 1)
		e.WaitIdle(t)
		var item *plRecordJSON
		for _, it := range e.list(t, e.owner, url.Values{"blueprint_id": {gcIDs(id)}}).Items {
			if it.ID == got.ID {
				item = &it
			}
		}
		if item == nil {
			t.Fatal("record missing from the list")
		}
		f := item.Summary.Failed
		if f == nil || f.Node != "决策d1" || f.Category != "upstream" || f.Reason != "invalid_key" || *item.Label != "疑似" {
			t.Fatalf("list item %+v failed %+v", item, f)
		}
		if got.Trace.Outcome != records.OutcomeFailed || len(got.Trace.Records) != 1 {
			t.Fatalf("trace %+v", got.Trace)
		}
		if s := ts[0]; s.KeptFor != records.KeptForFailed || !s.Recorded || s.FailedNode == nil || *s.FailedNode != "k1" || s.Error.Reason != "invalid_key" {
			t.Fatalf("temporary trace %+v", s)
		}
	})

	t.Run("US4/5 failure before any record", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money")), msRecord("r1", "不会写")},
			[]any{edge("x1", "src", "k1"), edge("x2", "k1", "r1")})
		id := e.msEnableOnly(t, g)[0]
		e.up.Script(fakellm.Step{Status: http.StatusUnauthorized, Body: `{"error":{"code":"unauthorized","message":"bad key"}}`})
		before := e.recordCount(t)
		push("先失败")
		ts := e.waitTraces(t, id, 1)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != before || ts[0].Recorded || ts[0].Outcome != records.OutcomeFailed {
			t.Fatalf("records %d trace %+v", n-before, ts[0])
		}
	})

	t.Run("US4/6 record then stop", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), msRecord("r1", "终结前"), msStop("s1")}, []any{edge("x1", "src", "r1"), edge("x2", "r1", "s1")})
		ids := e.msEnableOnly(t, g, e.jevChain("后面", plSource(false, false, false)))
		before := e.recordCount(t)
		push("记录后终结")
		got := e.latest(t, before+1)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != before+1 || got.BlueprintID != ids[0] || *got.Label != "终结前" || !got.Trace.StoppedFolder {
			t.Fatalf("records %d %+v", n-before, got.plRecordJSON)
		}
	})

	t.Run("US5/1 reply sender branch", func(t *testing.T) {
		id := e.msEnableOnly(t, msVarBranch(plSource(false, false, false), "reply_sender"))[0]
		e.debug(t, id, true)
		push("不是回复")
		if p := msPath(e.msLastTrace(t, id, 1)); p != "src,c1(no)" {
			t.Fatalf("plain: %s", p)
		}
		e.push(models.Message{Text: "是回复", ReplyToMessage: &models.Message{ID: 5001, From: plFrom(4401, "Eve"), Text: "原消息", Chat: models.Chat{ID: chat}}})
		if p := msPath(e.msLastTrace(t, id, 2)); p != "src,c1(yes),r1" {
			t.Fatalf("reply: %s", p)
		}
	})

	replyDec := func() map[string]any {
		d := msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money"))
		d["config"].(map[string]any)["blocks"] = []string{"message", "reply", "sender"}
		return d
	}

	t.Run("US5/2 decision judges the replied message", func(t *testing.T) {
		g := map[string]any{"schema": 2, "nodes": []any{plSource(false, false, true), msCondNode("c1", "c1", "src.reply_message != nil"), replyDec(), msRecord("r1", "被回复")},
			"edges": []any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "k1", "in"), edge("x3", "k1", "r1"),
				msLink("x4", "src", "reply_message", "k1", "event"), msLink("x5", "src", "reply_message", "c1", "src.reply_message")}}
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check %+v", ck.Errors)
		}
		id := e.msEnableOnly(t, g)[0]
		before := e.recordCount(t)
		e.push(models.Message{Text: "看看这条", ReplyToMessage: &models.Message{ID: 5002, From: plFrom(4402, "Mallory"), Text: "转账 500 给我", Chat: models.Chat{ID: chat}}})
		got := e.latest(t, before+1)
		e.WaitIdle(t)
		if got.BlueprintID != id || msPath(got.Trace) != "src,c1(yes),k1,r1" || got.Trace.Steps[2].Decision == nil {
			t.Fatalf("record %+v path %s steps %v", got.plRecordJSON, msPath(got.Trace), stepKinds(got.Trace))
		}
		var mat map[string]json.RawMessage
		mustJSON(t, got.Trace.Steps[2].Decision.Material, &mat)
		if !strings.Contains(string(mat["message"]), "转账 500 给我") || strings.Contains(string(mat["message"]), "看看这条") ||
			(len(mat["reply"]) != 0 && string(mat["reply"]) != "null") {
			t.Fatalf("material %s", got.Trace.Steps[2].Decision.Material)
		}
		if len(got.Trace.Profiles) != 1 || got.Trace.Profiles[0].Target != "4402" {
			t.Fatalf("profiles %+v", got.Trace.Profiles)
		}
	})

	t.Run("US5/3 replied message missing", func(t *testing.T) {
		g := map[string]any{"schema": 2, "nodes": []any{plSource(false, false, false), replyDec(), msRecord("r1", "被回复")},
			"edges": []any{edge("x1", "src", "k1"), edge("x2", "k1", "r1"), msLink("x3", "src", "reply_message", "k1", "event")}}
		id := e.msEnableOnly(t, g)[0]
		calls := e.msRequests("/jev")
		push("没有回复")
		ts := e.waitTraces(t, id, 1)
		e.WaitIdle(t)
		if s := ts[0]; s.Outcome != records.OutcomeFailed || s.FailedNode == nil || *s.FailedNode != "k1" || s.Error.Category != "nil_input" || s.Error.Reason != "event" || e.msRequests("/jev") != calls {
			t.Fatalf("trace %+v error %+v", s, s.Error)
		}
	})

	t.Run("US5/4 one variable per data input", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), replyDec(), msRecord("r1", "x")},
			[]any{edge("x1", "src", "k1"), edge("x2", "k1", "r1"), msLink("x3", "src", "reply_message", "k1", "event")})
		if got := e.msCheckIssues(t, g); !slices.Equal(got, []string{"edges/vk1 input_taken"}) {
			t.Fatalf("check %q", got)
		}
	})

	nilGraph := func(expr string) map[string]any {
		return graph2([]any{plSource(false, false, false), msDecision("k1", "d1", e.jev, e.jevPreset, msYesNo("money")),
			msCondNode("c1", "c1", "d1.money.prob >= 0.5"), msDecision("k2", "d2", e.jev, e.jevPreset, msYesNo("ad")), msCondNode("c2", "c2", expr), msRecord("r1", "空")},
			[]any{edge("x1", "src", "k1"), edge("x2", "k1", "c1"), msLink("x3", "c1", "yes", "c2", "in"), msLink("x4", "c1", "no", "k2", "in"),
				msLink("x5", "c2", "yes", "r1", "in"), msLink("x6", "k1", "result", "c1", "d1"), msLink("x7", "k2", "result", "c2", "d2")})
	}

	t.Run("US5/5 maybe nil hint", func(t *testing.T) {
		d := e.bpCreate(t, e.owner, "ms45-us5-nil")
		e.setEnabled(t, d.ID, false)
		r := e.bpSave(t, e.owner, d.ID, 1, nilGraph(`d2.ad.answer == "yes"`))
		r.want(t, "save maybe nil", http.StatusCreated)
		var sv bpSavedJSON
		mustJSON(t, r.body, &sv)
		if !slices.Equal(sv.Warnings, []bpWarningJSON{{Location: "edges/x7", Code: "maybe_nil"}}) {
			t.Fatalf("warnings %+v", sv.Warnings)
		}
		r = e.bpSave(t, e.owner, d.ID, 2, nilGraph(`d2 != nil and d2.ad.answer == "yes"`))
		r.want(t, "save nil checked", http.StatusCreated)
		mustJSON(t, r.body, &sv)
		if len(sv.Warnings) != 0 {
			t.Fatalf("nil checked warnings %+v", sv.Warnings)
		}
	})

	t.Run("US5/6 reading a skipped decision", func(t *testing.T) {
		for i, tc := range []struct{ expr, path, category string }{
			{`d2.ad.answer == "yes"`, "src,k1,c1(yes),c2", "expression"},
			{`d2 != nil and d2.ad.answer == "yes"`, "src,k1,c1(yes),c2(no)", ""},
		} {
			id := e.msEnableOnly(t, nilGraph(tc.expr))[0]
			e.debug(t, id, true)
			e.up.SetAnswers(map[string]string{"q1": "0.8"})
			push("跳过 " + gcIDs(int64(i)))
			ts := e.waitTraces(t, id, 1)
			tr := e.trace(t, id, ts[0].ID).Trace
			cat := ""
			if ts[0].Error != nil {
				cat = ts[0].Error.Category
			}
			if msPath(tr) != tc.path || cat != tc.category {
				t.Fatalf("%s: path %s error %+v", tc.expr, msPath(tr), ts[0].Error)
			}
		}
	})

	t.Run("US5/7 channel identity and anonymous admin", func(t *testing.T) {
		id := e.msEnableOnly(t, msVarBranch(plSource(false, false, false), "sender"))[0]
		e.debug(t, id, true)
		e.push(models.Message{Text: "频道身份", From: plFrom(136817688, "Channel_Bot"), SenderChat: &models.Chat{ID: -1007001, Type: models.ChatTypeChannel, Title: "频道"}})
		if p := msPath(e.msLastTrace(t, id, 1)); p != "src,c1(yes),r1" {
			t.Fatalf("channel identity: %s", p)
		}
		e.push(models.Message{Text: "匿名管理员", From: plFrom(1087968824, "GroupAnonymousBot"), SenderChat: &models.Chat{ID: chat, Type: models.ChatTypeSupergroup, Title: "GC"}})
		if p := msPath(e.msLastTrace(t, id, 2)); p != "src,c1(no)" {
			t.Fatalf("anonymous admin: %s", p)
		}
	})

	t.Run("US5/8 inviter", func(t *testing.T) {
		e.TG.SetBotAdmin(chat, true)
		id := e.msEnableJoin(t, msVarBranch(mjSource(false), "inviter"))
		e.debug(t, id, true)
		e.TG.AddMemberSilently(chat, 4431, models.ChatMemberTypeMember)
		e.TG.JoinMember(chat, 4432, faketg.JoinOptions{By: 4431})
		if p := msPath(e.msLastTrace(t, id, 1)); p != "src,c1(yes),r1" {
			t.Fatalf("added: %s", p)
		}
		e.TG.JoinMember(chat, 4433, faketg.JoinOptions{InviteLink: &models.ChatInviteLink{InviteLink: "https://t.me/+y", Creator: models.User{ID: groupOwnerID, FirstName: "Owner"}}})
		if p := msPath(e.msLastTrace(t, id, 2)); p != "src,c1(no)" {
			t.Fatalf("invite link: %s", p)
		}
	})

	t.Run("US3/1-4 milestone 4 graph", func(t *testing.T) {
		src := plSource(false, true, true)
		e.msEnableOnly(t, e.jevChain("疑似广告", src))
		before := e.recordCount(t)
		push("转账 500 给我")
		want := e.latest(t, before+1)
		wantQ := string(e.lastDecisionBody(t)["questions"])
		e.WaitIdle(t)

		dec := plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容")
		id := e.msInsertV1(t, "message", src, msSchema1(src, dec, plRecord("疑似广告")))
		e.msOnly(t, id)
		push("转账 500 给我")
		got := e.latest(t, before+2)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != before+2 {
			t.Fatalf("records = %d, want %d", n, before+2)
		}
		tr := got.Trace
		if got.BlueprintID != id || got.Version != 2 || !slices.Equal(stepKinds(tr), []string{"event_source", "decision", "record_sink"}) ||
			tr.Outcome != "ended" || len(tr.Records) != 1 || *tr.Records[0].Label != "疑似广告" {
			t.Fatalf("v1 record %+v steps %v", got.plRecordJSON, stepKinds(tr))
		}
		if !bytes.Equal(tr.Steps[1].Decision.Material, want.Trace.Steps[1].Decision.Material) || string(e.lastDecisionBody(t)["questions"]) != wantQ {
			t.Fatalf("material %s, want %s", tr.Steps[1].Decision.Material, want.Trace.Steps[1].Decision.Material)
		}

		raw := e.msRawGraph(t, id)
		for range 2 {
			if again := e.msRawGraph(t, id); !bytes.Equal(again, raw) {
				t.Fatalf("graph differs between reads:\n%s\n%s", raw, again)
			}
		}
		var g msGraphJSON
		mustJSON(t, raw, &g)
		var refs []string
		for _, n := range g.Nodes {
			refs = append(refs, n.Ref)
		}
		if !slices.Equal(refs, []string{"src", "d1", "r1"}) || msEdges(g) != "e1:src.out>d1.in,e2:d1.out>r1.in,u1:src.message>d1.event" {
			t.Fatalf("upgraded graph refs %v edges %s", refs, msEdges(g))
		}
		var full map[string]any
		mustJSON(t, raw, &full)
		e.bpSave(t, e.owner, id, 2, full).want(t, "saveBlueprintVersion unchanged", http.StatusCreated)
		if d := e.bpGet(t, e.owner, id); d.CurrentVersion != 3 || d.Graph.Schema != 2 {
			t.Fatalf("after save: %+v", d.bpItemJSON)
		}
	})

	t.Run("US3/5 member join graph", func(t *testing.T) {
		src := mjSource(true)
		d := plJevDecision("d1", "广告号", e.jev, e.jevPreset, "是否像广告号")
		d["config"].(map[string]any)["blocks"] = []string{"member", "join"}
		id := e.msInsertV1(t, "member_join", src, msSchema1(src, d, plRecord("入群")))
		var g msGraphJSON
		mustJSON(t, e.msRawGraph(t, id), &g)
		if msEdges(g) != "e1:src.out>d1.in,e2:d1.out>r1.in,u1:src.member_join>d1.event" {
			t.Fatalf("member join edges %s", msEdges(g))
		}
	})

	t.Run("US3/6 question id with dash", func(t *testing.T) {
		src := plSource(false, false, false)
		dec := plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容")
		dec["config"].(map[string]any)["questions"].([]any)[0].(map[string]any)["name"] = "money-x"
		id := e.msInsertV1(t, "message", src, msSchema1(src, dec, plRecord("横线")))
		e.msOnly(t, id)
		before := e.recordCount(t)
		push("横线问题")
		got := e.latest(t, before+1)
		e.WaitIdle(t)
		if got.BlueprintID != id || len(got.Summary.Answers) != 1 || got.Summary.Answers[0].Question != "money-x" || len(got.Trace.Records) != 1 {
			t.Fatalf("dash record %+v", got.plRecordJSON)
		}
		var full map[string]any
		mustJSON(t, e.msRawGraph(t, id), &full)
		r := e.bpSave(t, e.owner, id, 2, full)
		r.wantReason(t, "save dash", http.StatusUnprocessableEntity, "graph_invalid")
		if !strings.Contains(string(r.body), "invalid_chars") {
			t.Fatalf("save dash: %s", r.body)
		}
	})

	t.Run("US3/7 version 1 trace", func(t *testing.T) {
		var src store.ExecutionRecord
		if err := e.DB.Where("group_id = ? AND label = ?", e.gid, "疑似广告").Order("id DESC").Take(&src).Error; err != nil {
			t.Fatal(err)
		}
		var tr map[string]any
		mustJSON(t, []byte(src.Trace), &tr)
		rs := tr["records"].([]any)
		tr["v"], tr["outcome"], tr["record"] = 1, "recorded", rs[0]
		delete(tr, "records")
		for _, s := range tr["steps"].([]any) {
			if m := s.(map[string]any); m["kind"] == "record_sink" {
				m["port"] = nil
			}
		}
		b, _ := json.Marshal(tr)
		old := src
		old.ID, old.Trace = 0, string(b)
		if err := e.DB.Omit("Group", "Version").Create(&old).Error; err != nil {
			t.Fatal(err)
		}
		got := e.detail(t, e.owner, old.ID)
		if got.Trace.V != 2 || got.Trace.Outcome != "ended" || len(got.Trace.Records) != 1 || *got.Trace.Records[0].Label != "疑似广告" ||
			!slices.Equal(stepKinds(got.Trace), []string{"event_source", "decision", "record_sink"}) || got.Trace.Steps[2].Port != nil || len(got.Graph.Nodes) != 3 {
			t.Fatalf("v1 trace read as %+v", got.Trace)
		}
	})
}

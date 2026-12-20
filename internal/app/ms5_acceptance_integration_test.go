//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

var m5ActionMethods = []string{"deleteMessage", "unbanChatMember", "banChatMember", "banChatSenderChat", "restrictChatMember",
	"sendMessage", "approveChatJoinRequest", "declineChatJoinRequest"}

func m5Action(id, kind, ref string, cfg map[string]any) map[string]any {
	if cfg == nil {
		cfg = map[string]any{}
	}
	return map[string]any{"id": id, "kind": kind, "ref": ref, "name": kind + "-" + id, "position": map[string]any{"x": 600, "y": 0}, "config": cfg}
}

func m5Mute(id, ref string, seconds int) map[string]any {
	return m5Action(id, "mute", ref, map[string]any{"seconds": seconds})
}

type m5Mark struct {
	calls   map[string]int
	logID   int64
	llmReqs int
}

func (e *plEnv) m5Mark(t *testing.T) m5Mark {
	t.Helper()
	m := m5Mark{calls: map[string]int{}, llmReqs: e.msRequests("")}
	for _, meth := range m5ActionMethods {
		m.calls[meth] = len(e.TG.Calls(meth, e.chat))
	}
	var last store.ActionLog
	if err := e.DB.Where("group_id = ?", e.gid).Order("id desc").Limit(1).Find(&last).Error; err != nil {
		t.Fatal(err)
	}
	m.logID = last.ID
	return m
}

func (e *plEnv) m5Logs(t *testing.T, since m5Mark) []store.ActionLog {
	t.Helper()
	var out []store.ActionLog
	if err := e.DB.Where("group_id = ? AND id > ?", e.gid, since.logID).Order("id").Find(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func m5CallTarget(c faketg.Call) (field string, id int64) {
	switch c.Method {
	case "deleteMessage":
		n, _ := strconv.ParseInt(c.Params["message_id"], 10, 64)
		return "message", n
	case "banChatSenderChat":
		n, _ := strconv.ParseInt(c.Params["sender_chat_id"], 10, 64)
		return "target", n
	case "sendMessage":
		return "", 0
	}
	n, _ := strconv.ParseInt(c.Params["user_id"], 10, 64)
	return "target", n
}

func (e *plEnv) m5CheckLogsCoverCalls(t *testing.T, since m5Mark) []store.ActionLog {
	t.Helper()
	logs := e.m5Logs(t, since)
	used := make([]bool, len(logs))
	for _, meth := range m5ActionMethods {
		calls := e.TG.Calls(meth, e.chat)
		for _, c := range calls[since.calls[meth]:] {
			field, id := m5CallTarget(c)
			found := false
			for i, l := range logs {
				if used[i] {
					continue
				}
				switch field {
				case "message":
					found = l.TgMessageID != nil && *l.TgMessageID == id
				case "target":
					found = l.TargetTgID != nil && *l.TargetTgID == id
				default:
					found = l.Action == "send_message"
				}
				if found {
					used[i] = true
					break
				}
			}
			if !found {
				t.Errorf("%s %v has no action log row (logs %+v)", meth, c.Params, logs)
			}
		}
	}
	return logs
}

func (e *plEnv) m5CheckNoLLM(t *testing.T, since m5Mark) {
	t.Helper()
	if n := e.msRequests("") - since.llmReqs; n != 0 {
		t.Errorf("expression-only blueprint sent %d upstream requests", n)
	}
}

func (e *plEnv) m5CheckMarkerHidden(t *testing.T, marker string) {
	t.Helper()
	var logs []store.ActionLog
	if err := e.DB.Where("group_id = ?", e.gid).Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(logs)
	if strings.Contains(string(b), marker) {
		t.Errorf("marker %q found in action_logs", marker)
	}
	for _, line := range strings.Split(e.valkeyDump(t), "\n") {
		if strings.Contains(line, "delete:v1") && strings.Contains(line, marker) {
			t.Errorf("marker %q found in a delete:v1 payload", marker)
		}
	}
}

func (e *plEnv) m5Checks(t *testing.T, since m5Mark, marker string, exprOnly bool) []store.ActionLog {
	t.Helper()
	e.WaitIdle(t)
	logs := e.m5CheckLogsCoverCalls(t, since)
	if exprOnly {
		e.m5CheckNoLLM(t, since)
	}
	if marker != "" {
		e.m5CheckMarkerHidden(t, marker)
	}
	return logs
}

func m5Step(t *testing.T, tr records.Trace, nodeID string) records.Step {
	t.Helper()
	for _, s := range tr.Steps {
		if s.NodeID == nodeID {
			return s
		}
	}
	t.Fatalf("no step %s in %s", nodeID, msPath(tr))
	return records.Step{}
}

func (e *plEnv) m5Enable(t *testing.T, onFailure string, gs ...map[string]any) []int64 {
	t.Helper()
	ids := e.msEnableOnly(t, gs...)
	for _, id := range ids {
		e.debug(t, id, true)
		if onFailure != "" {
			e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(id)), map[string]any{"on_failure": onFailure}).want(t, "updateBlueprint on_failure", http.StatusOK)
		}
	}
	return ids
}

func m5Simple(action map[string]any, srcPort, actPort string, tail ...map[string]any) map[string]any {
	ns := []any{plSource(false, false, false), action}
	es := []any{edge("x1", "src", action["id"].(string)), msLink("x2", "src", srcPort, action["id"].(string), actPort)}
	prev := action["id"].(string)
	for i, n := range tail {
		ns = append(ns, n)
		es = append(es, edge("t"+strconv.Itoa(i), prev, n["id"].(string)))
		prev = n["id"].(string)
	}
	return graph2(ns, es)
}

func m5Status(t *testing.T, e *plEnv, uid int64) models.ChatMemberType {
	t.Helper()
	g, ok := e.TG.Group(e.chat)
	if !ok {
		t.Fatal("no fake group")
	}
	return g.Members[uid].Status
}

func m5Cond(profile bool, expr string, vars ...string) map[string]any {
	es := []any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "del1", "in"), msLink("x3", "src", "message", "del1", "message")}
	for i, v := range vars {
		es = append(es, msLink("v"+strconv.Itoa(i), "src", v, "c1", "src."+v))
	}
	return graph2([]any{plSource(false, false, profile), msCondNode("c1", "c1", expr), m5Action("del1", "delete_message", "a1", nil)}, es)
}

func (e *plEnv) m5Save(t *testing.T, g map[string]any) bpSavedJSON {
	t.Helper()
	e.seq++
	d := e.bpCreate(t, e.owner, "ms5-"+gcIDs(int64(e.seq)))
	r := e.bpSave(t, e.owner, d.ID, 1, g)
	r.want(t, "saveBlueprintVersion", http.StatusCreated)
	var sv bpSavedJSON
	mustJSON(t, r.body, &sv)
	return sv
}

type m5LogJSON struct {
	ID          int64   `json:"id"`
	Source      string  `json:"source"`
	BlueprintID *int64  `json:"blueprint_id"`
	ServiceKind *string `json:"service_kind"`
	Action      string  `json:"action"`
	Effective   *string `json:"effective"`
	Result      string  `json:"result"`
	Reason      *string `json:"reason"`
	Permission  bool    `json:"permission"`
	Raw         *string `json:"raw"`
	RecordID    *int64  `json:"record_id"`
	MessageID   *int64  `json:"message_id"`
}

type m5LogPageJSON struct {
	Total int64       `json:"total"`
	Items []m5LogJSON `json:"items"`
}

type m5FailureJSON struct {
	Source      string    `json:"source"`
	BlueprintID *int64    `json:"blueprint_id"`
	Reason      string    `json:"reason"`
	Count       int64     `json:"count"`
	LastAt      time.Time `json:"last_at"`
}

func (e *plEnv) m5LogPage(t *testing.T, c *http.Client, query string) m5LogPageJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/action-logs?"+query, nil)
	r.want(t, "listActionLogs", http.StatusOK)
	var p m5LogPageJSON
	mustJSON(t, r.body, &p)
	return p
}

func (e *plEnv) m5Failures(t *testing.T) []m5FailureJSON {
	t.Helper()
	r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/action-failures", nil)
	r.want(t, "listActionFailures", http.StatusOK)
	var out struct {
		Items []m5FailureJSON `json:"items"`
	}
	mustJSON(t, r.body, &out)
	return out.Items
}

func m5FindFailure(fs []m5FailureJSON, source string, bp *int64, reason string) *m5FailureJSON {
	for i, f := range fs {
		if f.Source == source && f.Reason == reason && (bp == nil) == (f.BlueprintID == nil) && (bp == nil || *bp == *f.BlueprintID) {
			return &fs[i]
		}
	}
	return nil
}

func (e *plEnv) m5Settings(t *testing.T, c *http.Client, kinds []string, muteAsBan bool) {
	t.Helper()
	r := e.call(t, c, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/settings", map[string]any{"delete_service_messages": kinds, "mute_channel_as_ban": muteAsBan})
	r.want(t, "setGroupSettings", http.StatusOK)
}

func TestMS5Acceptance(t *testing.T) {
	const chat = int64(-1008955)
	var clockShift atomic.Int64
	e := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneActions = func(a *actions.Options) {
			a.Clock = func() time.Time { return time.Now().Add(time.Duration(clockShift.Load())) }
		}
	})
	oa, oaPreset := e.platform(t, "OA", "openai-compatible", e.up.OpenAIURL(), "gpt-test")
	if err := e.DB.Model(&store.Group{}).Where("id = ?", e.gid).Update("blueprint_limit", 50).Error; err != nil {
		t.Fatal(err)
	}
	e.TG.SetBotAdminSilently(chat, true)
	uid := int64(500)
	sender := func() *models.User {
		uid++
		e.TG.AddMemberSilently(chat, uid, models.ChatMemberTypeMember)
		return plFrom(uid, "Spammer"+strconv.FormatInt(uid, 10))
	}

	t.Run("US1/delete_and_kick", func(t *testing.T) {
		qs := []map[string]any{msYesNo("a1"), msYesNo("a2"), msYesNo("a3"), msYesNo("a4"), msYesNo("a5")}
		d1 := msDecision("k1", "d1", e.jev, e.jevPreset, qs...)
		d2 := msDecision("k2", "d2", oa, oaPreset, msYesNo("ad"))
		probs := func(op string) string {
			var p []string
			for i := 1; i <= 5; i++ {
				p = append(p, "d1.a"+strconv.Itoa(i)+".prob "+op)
			}
			return "count([" + strings.Join(p, ", ") + "], #)"
		}
		g := graph2([]any{
			plSource(false, false, false), d1,
			msCondNode("c1", "c1", probs(">= 0.5")+" >= 3"),
			m5Action("del1", "delete_message", "a1", nil), m5Action("kick1", "kick", "a2", nil), msRecord("r1", "广告"),
			msCondNode("c2", "c2", probs("> 0.3")+" >= 1"), d2,
			msCondNode("c3", "c3", `d2.ad.answer == "yes"`),
			m5Action("del2", "delete_message", "a3", nil), m5Action("kick2", "kick", "a4", nil), msRecord("r2", "广告2"),
		}, []any{
			edge("x1", "src", "k1"), edge("x2", "k1", "c1"), msLink("x3", "k1", "result", "c1", "d1"),
			msLink("x4", "c1", "yes", "del1", "in"), edge("x5", "del1", "kick1"), edge("x6", "kick1", "r1"),
			msLink("x7", "src", "message", "del1", "message"), msLink("x8", "src", "sender", "kick1", "participant"),
			msLink("x9", "c1", "no", "c2", "in"), msLink("x10", "k1", "result", "c2", "d1"),
			msLink("x11", "c2", "yes", "k2", "in"), edge("x12", "k2", "c3"), msLink("x13", "k2", "result", "c3", "d2"),
			msLink("x14", "c3", "yes", "del2", "in"), edge("x15", "del2", "kick2"), edge("x16", "kick2", "r2"),
			msLink("x17", "src", "message", "del2", "message"), msLink("x18", "src", "sender", "kick2", "participant"),
		})
		if ck := e.msCheck(t, g); len(ck.Errors) != 0 {
			t.Fatalf("check: %+v", ck.Errors)
		}
		id := e.m5Enable(t, "", g)[0]
		const marker = "MARKER-ms5-us1-7c2e"

		for i, tc := range []struct {
			name    string
			answers map[string]string
			path    string
			oaCalls int
			del     string
			kick    string
		}{
			{"jev yes", map[string]string{"q1": "0.9", "q2": "0.9", "q3": "0.9", "q4": "0.1", "q5": "0.1"}, "src,k1,c1(yes),del1,kick1,r1", 0, "del1", "kick1"},
			{"llm yes", map[string]string{"q1": "yes", "q2": "0.1", "q3": "0.1", "q4": "0.1", "q5": "0.1"}, "src,k1,c1(no),c2(yes),k2,c3(yes),del2,kick2,r2", 1, "del2", "kick2"},
			{"jev sure no", map[string]string{"q1": "0.1", "q2": "0.1", "q3": "0.1", "q4": "0.1", "q5": "0.1"}, "src,k1,c1(no),c2(no)", 0, "", ""},
		} {
			e.up.SetAnswers(tc.answers)
			from := sender()
			mark := e.m5Mark(t)
			oaBefore := e.msRequests("/openai")
			recs := e.recordCount(t)
			e.push(models.Message{Text: marker + " " + tc.name, From: from})
			tr := e.msLastTrace(t, id, i+1)
			logs := e.m5Checks(t, mark, marker, false)
			if msPath(tr) != tc.path || e.msRequests("/openai")-oaBefore != tc.oaCalls {
				t.Fatalf("%s: path %s oa %d", tc.name, msPath(tr), e.msRequests("/openai")-oaBefore)
			}
			if tc.del == "" {
				if len(logs) != 0 || e.recordCount(t) != recs || len(e.TG.Calls("deleteMessage", chat)) != mark.calls["deleteMessage"] {
					t.Fatalf("%s: acted %+v", tc.name, logs)
				}
				continue
			}
			ds, ks := m5Step(t, tr, tc.del), m5Step(t, tr, tc.kick)
			if ds.Status != records.StatusOK || ds.Action == nil || ds.Action.Result != "ok" || ds.Action.MessageID == nil {
				t.Fatalf("%s: delete step %+v", tc.name, ds.Action)
			}
			if ks.Status != records.StatusOK || ks.Action == nil || ks.Action.Result != "ok" || ks.Action.Target == nil ||
				ks.Action.Target.ID != from.ID || ks.Action.Target.Name != from.FirstName {
				t.Fatalf("%s: kick step %+v", tc.name, ks.Action)
			}
			if e.TG.HasMessage(chat, *ds.Action.MessageID) || m5Status(t, e, from.ID) != models.ChatMemberTypeLeft {
				t.Fatalf("%s: message still there or member status %s", tc.name, m5Status(t, e, from.ID))
			}
			if len(e.TG.Calls("unbanChatMember", chat)) != mark.calls["unbanChatMember"]+1 {
				t.Fatalf("%s: unbanChatMember not called", tc.name)
			}
			if len(logs) != 2 || logs[0].Action != "delete_message" || logs[1].Action != "kick" || logs[0].Result != "ok" || logs[1].Result != "ok" {
				t.Fatalf("%s: logs %+v", tc.name, logs)
			}
			if n := e.recordCount(t); n != recs+1 {
				t.Fatalf("%s: records %d, want %d", tc.name, n, recs+1)
			}
		}
	})

	t.Run("US1/kick_can_rejoin", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("kick1", "kick", "a1", nil), "sender", "participant"))[0]
		from := sender()
		mark := e.m5Mark(t)
		e.push(models.Message{Text: "kick me", From: from})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		if s := m5Step(t, tr, "kick1"); s.Action == nil || s.Action.Result != "ok" || m5Status(t, e, from.ID) != models.ChatMemberTypeLeft {
			t.Fatalf("kick %+v status %s", s.Action, m5Status(t, e, from.ID))
		}
		e.TG.JoinMember(chat, from.ID, faketg.JoinOptions{})
		if m5Status(t, e, from.ID) != models.ChatMemberTypeMember {
			t.Fatalf("rejoin status %s", m5Status(t, e, from.ID))
		}
		e.WaitIdle(t)
	})

	t.Run("US1/ban_cannot_rejoin", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("ban1", "ban", "a1", nil), "sender", "participant"))[0]
		from := sender()
		mark := e.m5Mark(t)
		e.push(models.Message{Text: "ban me", From: from})
		tr := e.msLastTrace(t, id, 1)
		logs := e.m5Checks(t, mark, "", true)
		if s := m5Step(t, tr, "ban1"); s.Action == nil || s.Action.Result != "ok" || len(logs) != 1 || logs[0].Action != "ban" {
			t.Fatalf("ban %+v logs %+v", s.Action, logs)
		}
		if len(e.TG.Calls("banChatMember", chat)) != mark.calls["banChatMember"]+1 {
			t.Fatal("banChatMember not called")
		}
		e.TG.JoinMember(chat, from.ID, faketg.JoinOptions{})
		if m5Status(t, e, from.ID) != models.ChatMemberTypeBanned {
			t.Fatalf("rejoin status %s", m5Status(t, e, from.ID))
		}
	})

	t.Run("US1/no_record_node", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("del1", "delete_message", "a1", nil), "message", "message"))[0]
		mark := e.m5Mark(t)
		before := e.recordCount(t)
		e.push(models.Message{Text: "delete me", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		logs := e.m5Checks(t, mark, "", true)
		if s := m5Step(t, tr, "del1"); s.Action == nil || s.Action.Result != "ok" {
			t.Fatalf("delete %+v", s.Action)
		}
		if len(logs) != 1 || logs[0].Action != "delete_message" || e.recordCount(t) != before {
			t.Fatalf("logs %+v records %d->%d", logs, before, e.recordCount(t))
		}
	})

	t.Run("US1/channel_identity", func(t *testing.T) {
		for i, kind := range []string{"kick", "ban"} {
			id := e.m5Enable(t, "", m5Simple(m5Action("act1", kind, "a1", nil), "sender", "participant"))[0]
			channel := int64(-1007100 - i)
			mark := e.m5Mark(t)
			e.push(models.Message{Text: "频道 " + kind, From: plFrom(136817688, "Channel_Bot"), SenderChat: &models.Chat{ID: channel, Type: models.ChatTypeChannel, Title: "频道"}})
			tr := e.msLastTrace(t, id, 1)
			logs := e.m5Checks(t, mark, "", true)
			s := m5Step(t, tr, "act1")
			if s.Action == nil || s.Action.Result != "ok" || s.Action.Target == nil || s.Action.Target.ID != channel || !e.TG.SenderChatBanned(chat, channel) {
				t.Fatalf("%s: %+v", kind, s.Action)
			}
			if len(e.TG.Calls("banChatSenderChat", chat)) != mark.calls["banChatSenderChat"]+1 ||
				len(e.TG.Calls("unbanChatMember", chat)) != mark.calls["unbanChatMember"] || len(e.TG.Calls("banChatMember", chat)) != mark.calls["banChatMember"] {
				t.Fatalf("%s: wrong calls", kind)
			}
			if len(logs) != 1 || logs[0].Action != kind || logs[0].TargetTgID == nil || *logs[0].TargetTgID != channel {
				t.Fatalf("%s: logs %+v", kind, logs)
			}
		}
	})

	t.Run("US1/delete_twice", func(t *testing.T) {
		ids := e.m5Enable(t, "stop",
			m5Simple(m5Action("del1", "delete_message", "a1", nil), "message", "message"),
			m5Simple(m5Action("del2", "delete_message", "a1", nil), "message", "message", msRecord("r1", "二删")))
		mark := e.m5Mark(t)
		before := e.recordCount(t)
		e.push(models.Message{Text: "two deletes", From: sender()})
		e.WaitRecords(t, e.gid, before+1, plWait)
		logs := e.m5Checks(t, mark, "", true)
		for _, id := range ids {
			tr := e.msLastTrace(t, id, 1)
			if tr.Outcome != records.OutcomeEnded {
				t.Fatalf("blueprint %d outcome %s path %s", id, tr.Outcome, msPath(tr))
			}
		}
		if len(logs) != 2 || logs[0].Result != "ok" || logs[1].Result != "ok" {
			t.Fatalf("logs %+v", logs)
		}

		e.m5Enable(t, "stop", m5Simple(m5Action("del2", "delete_message", "a1", nil), "message", "message", msRecord("r1", "已删")))
		mark = e.m5Mark(t)
		before = e.recordCount(t)
		e.TG.FailNextWith("deleteMessage", chat, 1, http.StatusBadRequest, "Bad Request: message to delete not found")
		e.push(models.Message{Text: "gone already", From: sender()})
		e.WaitRecords(t, e.gid, before+1, plWait)
		if logs := e.m5Checks(t, mark, "", true); len(logs) != 1 || logs[0].Result != "ok" {
			t.Fatalf("already gone logs %+v", logs)
		}
	})

	t.Run("US1/mute", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Mute("mute1", "a1", 3600), "sender", "participant"))[0]
		from := sender()
		mark := e.m5Mark(t)
		start := time.Now()
		e.push(models.Message{Text: "mute me", From: from})
		tr := e.msLastTrace(t, id, 1)
		logs := e.m5Checks(t, mark, "", true)
		s := m5Step(t, tr, "mute1")
		if s.Action == nil || s.Action.Result != "ok" || s.Action.Seconds == nil || *s.Action.Seconds != 3600 || len(logs) != 1 || logs[0].Action != "mute" {
			t.Fatalf("mute %+v logs %+v", s.Action, logs)
		}
		r, ok := e.TG.Restriction(chat, from.ID)
		lo, hi := start.Add(time.Hour).Unix()-5, time.Now().Add(time.Hour).Unix()+5
		if !ok || int64(r.UntilDate) < lo || int64(r.UntilDate) > hi {
			t.Fatalf("restriction %+v ok %v, want until in [%d,%d]", r, ok, lo, hi)
		}
	})

	t.Run("US1/nil_participant", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("kick1", "kick", "a1", nil), "reply_sender", "participant"))[0]
		mark := e.m5Mark(t)
		e.push(models.Message{Text: "not a reply", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		logs := e.m5Checks(t, mark, "", true)
		s := m5Step(t, tr, "kick1")
		if s.Status != records.StatusFailed || s.Error == nil || s.Error.Category != "nil_input" || s.Action != nil {
			t.Fatalf("step %+v", s)
		}
		if len(logs) != 0 || len(e.TG.Calls("unbanChatMember", chat)) != mark.calls["unbanChatMember"] {
			t.Fatalf("acted: logs %+v", logs)
		}
	})

	t.Run("US1/kick_failed_terminates", func(t *testing.T) {
		ids := e.m5Enable(t, "stop",
			m5Simple(m5Action("kick1", "kick", "a1", nil), "sender", "participant"),
			plGraph(plSource(false, false, false), msRecord("r1", "后面")))
		e.TG.SetBotRights(chat, faketg.Rights{Delete: true, Invite: true, Send: true})
		defer e.TG.SetBotRights(chat, faketg.Rights{Delete: true, Restrict: true, Invite: true, Send: true})
		mark := e.m5Mark(t)
		before := e.recordCount(t)
		e.push(models.Message{Text: "kick fails", From: sender()})
		tr := e.msLastTrace(t, ids[0], 1)
		logs := e.m5Checks(t, mark, "", true)
		s := m5Step(t, tr, "kick1")
		if tr.Outcome != records.OutcomeFailed || s.Error == nil || s.Error.Category != "action" || s.Error.Reason != "no_restrict_right" ||
			s.Action == nil || s.Action.Result != "failed" {
			t.Fatalf("outcome %s step %+v action %+v", tr.Outcome, s.Error, s.Action)
		}
		if len(logs) != 1 || logs[0].Result != "failed" || logs[0].Reason == nil || *logs[0].Reason != "no_restrict_right" {
			t.Fatalf("logs %+v", logs)
		}
		if n := e.recordCount(t); n != before {
			t.Fatalf("later blueprint ran: records %d -> %d", before, n)
		}
	})

	t.Run("US2/1 link regex deletes", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Cond(false, `src.message.text matches "t\\.me/"`, "message"))[0]
		mark := e.m5Mark(t)
		e.push(models.Message{Text: "join t.me/spamchan now", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		e.push(models.Message{Text: "hello there", From: sender()})
		tr2 := e.msLastTrace(t, id, 2)
		logs := e.m5Checks(t, mark, "", true)
		if msPath(tr) != "src,c1(yes),del1" || msPath(tr2) != "src,c1(no)" {
			t.Fatalf("paths %s / %s", msPath(tr), msPath(tr2))
		}
		ds := m5Step(t, tr, "del1")
		if ds.Action == nil || ds.Action.Result != "ok" || ds.Action.MessageID == nil || e.TG.HasMessage(chat, *ds.Action.MessageID) {
			t.Fatalf("delete step %+v", ds.Action)
		}
		if len(logs) != 1 || len(e.TG.Calls("deleteMessage", chat)) != mark.calls["deleteMessage"]+1 {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US2/2 fields", func(t *testing.T) {
		link := models.Message{Text: "see https://a.b and @spam", From: sender(), Entities: []models.MessageEntity{
			{Type: models.MessageEntityTypeURL, Offset: 4, Length: 11},
			{Type: models.MessageEntityTypeMention, Offset: 20, Length: 5},
		}}
		for _, tc := range []struct {
			expr string
			vars []string
			msg  models.Message
			want string
		}{
			{"src.sender.is_bot", []string{"sender"}, models.Message{Text: "plain", From: sender()}, "src,c1(no)"},
			{"len(src.message.links) > 0", []string{"message"}, link, "src,c1(yes),del1"},
			{"len(src.message.links) > 0", []string{"message"}, models.Message{Text: "see a.b", From: sender()}, "src,c1(no)"},
			{`"@spam" in src.message.mentions`, []string{"message"}, link, "src,c1(yes),del1"},
		} {
			id := e.m5Enable(t, "", m5Cond(false, tc.expr, tc.vars...))[0]
			mark := e.m5Mark(t)
			m := tc.msg
			if m.From.ID == link.From.ID {
				m.From = sender()
			}
			e.push(m)
			tr := e.msLastTrace(t, id, 1)
			e.m5Checks(t, mark, "", true)
			if msPath(tr) != tc.want {
				t.Fatalf("%s: %s", tc.expr, msPath(tr))
			}
		}

		g := graph2([]any{mjSource(false), msCondNode("c1", "c1", `src.member_join.method == "invite_link"`), msRecord("r1", "链接入群")},
			[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "r1", "in"), msLink("x3", "src", "member_join", "c1", "src.member_join")})
		id := e.msEnableJoin(t, g)
		e.debug(t, id, true)
		mark := e.m5Mark(t)
		e.TG.JoinMember(chat, 5601, faketg.JoinOptions{InviteLink: &models.ChatInviteLink{InviteLink: "https://t.me/+z", Creator: models.User{ID: groupOwnerID, FirstName: "Owner"}}})
		if p := msPath(e.msLastTrace(t, id, 1)); p != "src,c1(yes),r1" {
			t.Fatalf("invite link join: %s", p)
		}
		e.TG.JoinMember(chat, 5602, faketg.JoinOptions{})
		if p := msPath(e.msLastTrace(t, id, 2)); p != "src,c1(no)" {
			t.Fatalf("self join: %s", p)
		}
		e.m5Checks(t, mark, "", true)
	})

	t.Run("US2/3-4 bio on demand", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			profile bool
			expr    string
			getChat int
			path    string
		}{
			{"reads bio", true, `src.sender.bio contains "代发"`, 1, "src,c1(yes),del1"},
			{"no bio", true, "src.sender.is_bot", 0, "src,c1(no)"},
			{"profile off", false, `src.sender.bio == ""`, 0, "src,c1(yes),del1"},
		} {
			id := e.m5Enable(t, "", m5Cond(tc.profile, tc.expr, "sender"))[0]
			from := sender()
			e.TG.SetUserBio(from.ID, "代发广告")
			mark := e.m5Mark(t)
			e.push(models.Message{Text: "hi", From: from})
			tr := e.msLastTrace(t, id, 1)
			e.m5Checks(t, mark, "", true)
			if msPath(tr) != tc.path || len(e.TG.Calls("getChat", from.ID)) != tc.getChat {
				t.Fatalf("%s: path %s getChat %d", tc.name, msPath(tr), len(e.TG.Calls("getChat", from.ID)))
			}
		}
	})

	t.Run("US2/5 rejected", func(t *testing.T) {
		for _, tc := range []struct {
			expr string
			want string
		}{
			{`src.sender.nmae == "x"`, "nodes/c1/config/expr expr_unknown_field [11,15) param=nmae"},
			{`src.sender == "x"`, "nodes/c1/config/expr expr_type_mismatch [11,13)"},
			{`src.message.text matches "("`, "nodes/c1/config/expr expr_regex [17,24) detail=error parsing regexp: "},
		} {
			e.seq++
			d := e.bpCreate(t, e.owner, "ms5r-"+gcIDs(int64(e.seq)))
			vars := []string{"sender"}
			if strings.Contains(tc.expr, "message") {
				vars = []string{"message"}
			}
			got := e.msSaveIssues(t, d.ID, m5Cond(false, tc.expr, vars...))
			if len(got) != 1 || !strings.HasPrefix(got[0], tc.want) {
				t.Errorf("%s: %v, want %s", tc.expr, got, tc.want)
			}
		}
	})

	t.Run("US2/6 maybe nil", func(t *testing.T) {
		sv := e.m5Save(t, m5Cond(false, "src.reply_sender.is_bot", "reply_sender"))
		if len(sv.Warnings) != 1 || sv.Warnings[0].Location != "nodes/c1/config/expr" || sv.Warnings[0].Code != "expr_maybe_nil" {
			t.Fatalf("warnings %+v", sv.Warnings)
		}
		sv = e.m5Save(t, m5Cond(false, "src.reply_sender != nil and src.reply_sender.is_bot", "reply_sender"))
		if len(sv.Warnings) != 0 {
			t.Fatalf("checked warnings %+v", sv.Warnings)
		}
	})

	t.Run("US2/7 milestone 4.5 graph", func(t *testing.T) {
		g := msVarBranch(plSource(false, false, false), "reply_sender")
		id := e.m5Enable(t, "", g)[0]
		mark := e.m5Mark(t)
		from := sender()
		e.push(models.Message{Text: "plain", From: from})
		if p := msPath(e.msLastTrace(t, id, 1)); p != "src,c1(no)" {
			t.Fatalf("not reply: %s", p)
		}
		e.push(models.Message{Text: "reply", From: sender(), ReplyToMessage: &models.Message{ID: 1, Text: "orig", From: from, Chat: models.Chat{ID: chat, Type: models.ChatTypeSupergroup}}})
		if p := msPath(e.msLastTrace(t, id, 2)); p != "src,c1(yes),r1" {
			t.Fatalf("reply: %s", p)
		}
		e.m5Checks(t, mark, "", true)
		r := e.bpSave(t, e.owner, id, 2, g)
		r.want(t, "save again", http.StatusCreated)
		var sv bpSavedJSON
		mustJSON(t, r.body, &sv)
		if len(sv.Warnings) != 0 {
			t.Fatalf("warnings %+v", sv.Warnings)
		}
	})

	allRights := faketg.Rights{Delete: true, Restrict: true, Invite: true, Send: true}

	t.Run("US6/no_delete_right", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("del1", "delete_message", "a1", nil), "message", "message"))[0]
		e.TG.SetBotRights(chat, faketg.Rights{Restrict: true, Invite: true, Send: true})
		defer e.TG.SetBotRights(chat, allRights)
		mark := e.m5Mark(t)
		for i := 1; i <= 2; i++ {
			e.push(models.Message{Text: "cannot delete", From: sender()})
			tr := e.msLastTrace(t, id, i)
			s := m5Step(t, tr, "del1")
			if s.Error == nil || s.Error.Category != "action" || s.Error.Reason != "no_delete_right" || s.Action == nil || s.Action.Result != "failed" {
				t.Fatalf("step %+v action %+v", s.Error, s.Action)
			}
		}
		logs := e.m5Checks(t, mark, "", true)
		if len(logs) != 2 || !logs[0].Permission || !logs[1].Permission || *logs[1].Reason != "no_delete_right" {
			t.Fatalf("logs %+v", logs)
		}
		f := m5FindFailure(e.m5Failures(t), store.ActionSourceBlueprint, &id, "no_delete_right")
		if f == nil || f.Count != 2 || !f.LastAt.Equal(logs[1].CreatedAt.UTC().Truncate(time.Second)) && !f.LastAt.Equal(logs[1].CreatedAt.UTC()) {
			t.Fatalf("failure %+v, last log at %v", f, logs[1].CreatedAt)
		}

		clockShift.Store(int64(-25 * time.Hour))
		e.push(models.Message{Text: "old failure", From: sender()})
		e.msLastTrace(t, id, 3)
		clockShift.Store(0)
		e.WaitIdle(t)
		if f := m5FindFailure(e.m5Failures(t), store.ActionSourceBlueprint, &id, "no_delete_right"); f == nil || f.Count != 2 {
			t.Fatalf("25 hours old failure counted: %+v", f)
		}
	})

	t.Run("US6/kick_admin_not_permission", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("kick1", "kick", "a1", nil), "sender", "participant"))[0]
		mark := e.m5Mark(t)
		e.push(models.Message{Text: "kick the admin", From: plFrom(groupAdminID, "Admin")})
		s := m5Step(t, e.msLastTrace(t, id, 1), "kick1")
		if s.Error == nil || s.Error.Reason != "target_is_admin" {
			t.Fatalf("step %+v", s.Error)
		}
		logs := e.m5Checks(t, mark, "", true)
		if len(logs) != 1 || logs[0].Permission || *logs[0].Reason != "target_is_admin" {
			t.Fatalf("logs %+v", logs)
		}
		for _, f := range e.m5Failures(t) {
			if f.Reason == "target_is_admin" {
				t.Fatalf("target_is_admin counted as permission failure: %+v", f)
			}
		}
	})

	t.Run("US6/list_filter_and_records", func(t *testing.T) {
		g := graph2([]any{plSource(false, false, false), msRecord("r1", "先记"), m5Action("del1", "delete_message", "a1", nil)},
			[]any{edge("x1", "src", "r1"), edge("x2", "r1", "del1"), msLink("x3", "src", "message", "del1", "message")})
		ids := e.m5Enable(t, "", g, m5Simple(m5Action("del2", "delete_message", "a1", nil), "message", "message"))
		e.TG.SetBotRights(chat, faketg.Rights{Restrict: true, Invite: true, Send: true})
		mark := e.m5Mark(t)
		before := e.recordCount(t)
		e.push(models.Message{Text: "two failing deletes", From: sender()})
		e.msLastTrace(t, ids[0], 1)
		e.msLastTrace(t, ids[1], 1)
		e.m5Checks(t, mark, "", true)
		e.TG.SetBotRights(chat, allRights)
		if e.recordCount(t) != before+1 {
			t.Fatalf("records %d -> %d", before, e.recordCount(t))
		}
		e.push(models.Message{Text: "one ok delete", From: sender()})
		e.msLastTrace(t, ids[1], 2)
		e.WaitIdle(t)

		var want int64
		if err := e.DB.Model(&store.ActionLog{}).Where("group_id = ? AND action = ? AND result = ?", e.gid, "delete_message", "failed").Count(&want).Error; err != nil {
			t.Fatal(err)
		}
		var seen []m5LogJSON
		for page := 1; ; page++ {
			p := e.m5LogPage(t, e.owner, "action=delete_message&result=failed&limit=2&page="+strconv.Itoa(page))
			if p.Total != want {
				t.Fatalf("total %d, want %d", p.Total, want)
			}
			if len(p.Items) == 0 {
				break
			}
			seen = append(seen, p.Items...)
		}
		if int64(len(seen)) != want {
			t.Fatalf("paged %d rows, want %d", len(seen), want)
		}
		withRec, without := false, false
		for i, it := range seen {
			if it.Action != "delete_message" || it.Result != "failed" || (i > 0 && it.ID >= seen[i-1].ID) {
				t.Fatalf("row %+v out of filter or order", it)
			}
			if it.BlueprintID != nil && *it.BlueprintID == ids[0] {
				withRec = it.RecordID != nil
			}
			if it.BlueprintID != nil && *it.BlueprintID == ids[1] && it.RecordID == nil {
				without = true
			}
		}
		if !withRec || !without {
			t.Fatalf("record_id: with record %v, without record null %v; rows %+v", withRec, without, seen)
		}
		for _, c := range []*http.Client{e.admin, e.root} {
			e.m5LogPage(t, c, "")
			e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/action-failures", nil).want(t, "listActionFailures", http.StatusOK)
		}
		e.call(t, e.plain, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/action-logs", nil).want(t, "listActionLogs as plain", http.StatusNotFound)
		e.call(t, e.plain, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/action-failures", nil).want(t, "listActionFailures as plain", http.StatusNotFound)
	})

	t.Run("US6/unknown_error_is_other", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Action("del1", "delete_message", "a1", nil), "message", "message"))[0]
		const raw = "Bad Request: something nobody has seen"
		mark := e.m5Mark(t)
		e.TG.FailNextWith("deleteMessage", chat, 1, http.StatusBadRequest, raw)
		e.push(models.Message{Text: "odd failure", From: sender()})
		s := m5Step(t, e.msLastTrace(t, id, 1), "del1")
		if s.Error == nil || s.Error.Reason != "other" || s.Action == nil || !strings.Contains(s.Action.Raw, raw) {
			t.Fatalf("step %+v action %+v", s.Error, s.Action)
		}
		e.m5Checks(t, mark, "", true)
		p := e.m5LogPage(t, e.owner, "limit=1")
		if len(p.Items) != 1 || p.Items[0].Reason == nil || *p.Items[0].Reason != "other" || p.Items[0].Raw == nil || !strings.Contains(*p.Items[0].Raw, raw) || p.Items[0].Permission {
			t.Fatalf("latest log %+v", p.Items)
		}
	})

	t.Run("US7/join_deleted_pin_kept", func(t *testing.T) {
		e.m5Enable(t, "")
		e.m5Settings(t, e.owner, []string{"join"}, false)
		defer e.m5Settings(t, e.owner, []string{}, false)
		mark := e.m5Mark(t)
		join := e.TG.PushServiceMessage(chat, faketg.ServiceJoin, 7001)
		pin := e.TG.PushServiceMessage(chat, faketg.ServicePin, groupOwnerID)
		e.TG.WaitFor("deleteMessage", mark.calls["deleteMessage"]+1, plWait)
		logs := e.m5Checks(t, mark, "", false)
		if e.TG.HasMessage(chat, join) || !e.TG.HasMessage(chat, pin) {
			t.Fatalf("join still there %v, pin gone %v", e.TG.HasMessage(chat, join), !e.TG.HasMessage(chat, pin))
		}
		if len(logs) != 1 || logs[0].Source != store.ActionSourceGroupSetting || logs[0].Action != "delete_service_message" || logs[0].Result != "ok" {
			t.Fatalf("logs %+v", logs)
		}
		p := e.m5LogPage(t, e.owner, "limit=1")
		if len(p.Items) != 1 || p.Items[0].Source != "group_setting" || p.Items[0].ServiceKind == nil || *p.Items[0].ServiceKind != "join" || p.Items[0].BlueprintID != nil {
			t.Fatalf("api log %+v", p.Items)
		}
	})

	t.Run("US7/all_off", func(t *testing.T) {
		e.m5Enable(t, "")
		mark := e.m5Mark(t)
		var ids []int
		for _, k := range []string{faketg.ServiceJoin, faketg.ServiceLeave, faketg.ServicePin, faketg.ServiceChatInfo, faketg.ServiceVideoChat, faketg.ServiceAutoDeleteTimer} {
			ids = append(ids, e.TG.PushServiceMessage(chat, k, 7002))
		}
		e.push(models.Message{Text: "after services", From: sender()})
		logs := e.m5Checks(t, mark, "", false)
		for _, id := range ids {
			if !e.TG.HasMessage(chat, id) {
				t.Fatalf("service message %d deleted with all switches off", id)
			}
		}
		if len(logs) != 0 || len(e.TG.Calls("deleteMessage", chat)) != mark.calls["deleteMessage"] {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US7/no_delete_right", func(t *testing.T) {
		e.m5Enable(t, "")
		e.m5Settings(t, e.owner, []string{"leave"}, false)
		defer e.m5Settings(t, e.owner, []string{}, false)
		e.TG.SetBotRights(chat, faketg.Rights{Restrict: true, Invite: true, Send: true})
		defer e.TG.SetBotRights(chat, allRights)
		mark := e.m5Mark(t)
		e.TG.PushServiceMessage(chat, faketg.ServiceLeave, 7003)
		e.TG.WaitFor("deleteMessage", mark.calls["deleteMessage"]+1, plWait)
		logs := e.m5Checks(t, mark, "", false)
		if len(logs) != 1 || logs[0].Result != "failed" || !logs[0].Permission || *logs[0].Reason != "no_delete_right" {
			t.Fatalf("logs %+v", logs)
		}
		if f := m5FindFailure(e.m5Failures(t), store.ActionSourceGroupSetting, nil, "no_delete_right"); f == nil || f.Count < 1 {
			t.Fatalf("group setting failure missing: %+v", e.m5Failures(t))
		}
	})

	t.Run("US7/mute_channel", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Simple(m5Mute("mute1", "a1", 600), "sender", "participant"))[0]
		for i, on := range []bool{false, true} {
			e.m5Settings(t, e.admin, []string{}, on)
			channel := int64(-1007200 - i)
			mark := e.m5Mark(t)
			e.push(models.Message{Text: "频道禁言", From: plFrom(136817688, "Channel_Bot"), SenderChat: &models.Chat{ID: channel, Type: models.ChatTypeChannel, Title: "频道"}})
			s := m5Step(t, e.msLastTrace(t, id, i+1), "mute1")
			logs := e.m5Checks(t, mark, "", true)
			if len(logs) != 1 {
				t.Fatalf("on=%v logs %+v", on, logs)
			}
			var d struct {
				Effective string `json:"effective"`
			}
			_ = json.Unmarshal([]byte(logs[0].Detail), &d)
			if !on {
				if s.Error == nil || s.Error.Reason != "target_unsupported" || logs[0].Result != "failed" || len(e.TG.Calls("banChatSenderChat", chat)) != mark.calls["banChatSenderChat"] {
					t.Fatalf("off: step %+v logs %+v", s.Error, logs)
				}
				continue
			}
			if s.Action == nil || s.Action.Result != "ok" || s.Action.Effective != "ban" || d.Effective != "ban" || !e.TG.SenderChatBanned(chat, channel) ||
				len(e.TG.Calls("banChatSenderChat", chat)) != mark.calls["banChatSenderChat"]+1 {
				t.Fatalf("on: step %+v logs %+v", s.Action, logs)
			}
		}
		e.m5Settings(t, e.admin, []string{}, false)
	})

	t.Run("US7/basic_group", func(t *testing.T) {
		const basic = int64(-1008956)
		gc := *e.gcEnv
		gc.chat = basic
		gc.gid = e.addGroup(t, basic, models.ChatTypeGroup, groupOwnerID, groupAdminID)
		b := &plEnv{gcEnv: &gc, log: e.log, jev: e.jev, jevPreset: e.jevPreset, seq: 1000}
		e.TG.SetBotAdminSilently(basic, true)
		for _, tc := range []struct {
			node   map[string]any
			ok     bool
			method string
			reason string
		}{
			{m5Mute("act1", "a1", 600), false, "", "chat_unsupported"},
			{m5Action("act1", "kick", "a1", nil), true, "banChatMember", ""},
			{m5Action("act1", "ban", "a1", nil), true, "banChatMember", ""},
		} {
			id := b.m5Enable(t, "", m5Simple(tc.node, "sender", "participant"))[0]
			uid++
			e.TG.AddMemberSilently(basic, uid, models.ChatMemberTypeMember)
			mark := b.m5Mark(t)
			b.push(models.Message{Text: "basic group", From: plFrom(uid, "Basic")})
			s := m5Step(t, b.msLastTrace(t, id, 1), "act1")
			b.m5Checks(t, mark, "", true)
			if !tc.ok {
				if s.Error == nil || s.Error.Reason != tc.reason || len(e.TG.Calls("restrictChatMember", basic)) != mark.calls["restrictChatMember"] {
					t.Fatalf("%s: step %+v", tc.node["kind"], s.Error)
				}
				continue
			}
			if s.Action == nil || s.Action.Result != "ok" || len(e.TG.Calls(tc.method, basic)) != mark.calls[tc.method]+1 || len(e.TG.Calls("unbanChatMember", basic)) != mark.calls["unbanChatMember"] {
				t.Fatalf("%s: step %+v", tc.node["kind"], s.Action)
			}
			if st := m5Status(t, b, uid); st != models.ChatMemberTypeBanned && st != models.ChatMemberTypeLeft {
				t.Fatalf("%s: member status %s", tc.node["kind"], st)
			}
		}
	})

	t.Run("US7/hundred_joins", func(t *testing.T) {
		id := e.m5Enable(t, "", plGraph(plSource(false, false, false), msRecord("r1", "普通")))[0]
		e.m5Settings(t, e.admin, []string{"join"}, false)
		defer e.m5Settings(t, e.owner, []string{}, false)
		mark := e.m5Mark(t)
		before := e.recordCount(t)
		for i := 0; i < 100; i++ {
			e.TG.PushServiceMessage(chat, faketg.ServiceJoin, int64(8000+i))
		}
		e.push(models.Message{Text: "ordinary after joins", From: sender()})
		rs := e.WaitRecords(t, e.gid, before+1, plWait)
		calls := e.TG.WaitFor("deleteMessage", mark.calls["deleteMessage"]+100, plWait)
		e.m5Checks(t, mark, "", true)
		got := calls[mark.calls["deleteMessage"]:]
		if len(got) != 100 {
			t.Fatalf("deleteMessage calls %d, want 100", len(got))
		}
		rec := rs[len(rs)-1]
		if rec.BlueprintID != id || !rec.CreatedAt.Before(got[99].At) {
			t.Fatalf("record at %v (blueprint %d) not before 100th delete at %v", rec.CreatedAt, rec.BlueprintID, got[99].At)
		}
	})
}

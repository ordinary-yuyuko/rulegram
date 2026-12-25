//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/go-telegram/bot/models"
	"github.com/hibiken/asynq"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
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
					found = l.Action != "send_message" && l.TgMessageID != nil && *l.TgMessageID == id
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
	b, _ := json.Marshal(logs) //nolint:musttag // test-only dump of the whole value; field names are fine as keys
	if strings.Contains(string(b), marker) {
		t.Errorf("marker %q found in action_logs", marker)
	}
	for line := range strings.SplitSeq(e.valkeyDump(t), "\n") {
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
	e.setEnabled(t, d.ID, false)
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

func m5Send(id, text string, extra map[string]any) map[string]any {
	cfg := map[string]any{"text": text, "mention_admins": false, "mentions": []any{}, "delete_after": 0}
	maps.Copy(cfg, extra)
	return m5Action(id, "send_message", "a1", cfg)
}

func m5DM(id, to string, selected []int64, text string) map[string]any {
	if selected == nil {
		selected = []int64{}
	}
	return m5Action(id, "dm_admins", "a1", map[string]any{"to": to, "selected": selected, "text": text})
}

// m5Chain runs src → nodes… in order; links are extra data edges.
func m5Chain(nodes []map[string]any, links ...map[string]any) map[string]any {
	ns := []any{plSource(false, false, false)}
	es := []any{}
	prev := "src"
	for i, n := range nodes {
		ns = append(ns, n)
		es = append(es, edge("c"+strconv.Itoa(i), prev, n["id"].(string)))
		prev = n["id"].(string)
	}
	for _, l := range links {
		es = append(es, l)
	}
	return graph2(ns, es)
}

func (e *plEnv) m5Sub(t *testing.T, chat int64, typ models.ChatType) *plEnv {
	t.Helper()
	gc := *e.gcEnv
	gc.chat = chat
	gc.gid = e.addGroup(t, chat, typ, groupOwnerID, groupAdminID)
	e.TG.SetBotAdminSilently(chat, true)
	return &plEnv{gcEnv: &gc, log: e.log, jev: e.jev, jevPreset: e.jevPreset, seq: 1000}
}

func (e *plEnv) m5SendPerMinute(t *testing.T, n int) {
	t.Helper()
	e.call(t, e.root, http.MethodPut, "/api/root/blueprint-settings", map[string]any{"group_limit": 10, "send_per_minute": n, "dry_run_per_minute": 10}).want(t, "setBlueprintSettings", http.StatusOK)
}

func (e *plEnv) m5Lang(t *testing.T, tgID int64, lang string) {
	t.Helper()
	if err := e.DB.Model(&store.User{}).Where("telegram_id = ?", tgID).Update("language_code", lang).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *plEnv) m5DelKeys(t *testing.T, pattern string) {
	t.Helper()
	ctx := context.Background()
	keys, err := e.Valkey.Keys(ctx, pattern).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) > 0 {
		if err := e.Valkey.Del(ctx, keys...).Err(); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *plEnv) m5ResetDM(t *testing.T) { e.m5DelKeys(t, "mdm:dm:*") }

func (e *plEnv) m5DMs(uid int64, since int) []faketg.SentMessage {
	return e.TG.Sent(uid)[since:]
}

func m5Utf16(s string) int { return len(utf16.Encode([]rune(s))) }

func m5Detail(t *testing.T, l store.ActionLog) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(l.Detail), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func m5JRSource() map[string]any {
	return map[string]any{"id": "src", "kind": "event_source", "ref": "src", "name": "消息源", "position": map[string]any{"x": 0, "y": 0},
		"config": map[string]any{"event": "join_request"}}
}

func (e *plEnv) m5EnableEvent(t *testing.T, event string, g map[string]any) int64 {
	t.Helper()
	for _, old := range e.active {
		e.setEnabled(t, old, false)
	}
	e.seq++
	r := e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "ms5e-" + gcIDs(int64(e.seq)), "event": event})
	r.want(t, "createBlueprint", http.StatusCreated)
	id := gcID(t, r.body)
	e.bpSave(t, e.owner, id, 1, g).want(t, "saveBlueprintVersion", http.StatusCreated)
	e.setEnabled(t, id, true)
	e.debug(t, id, true)
	e.active = []int64{id}
	return id
}

func m5JRGraph(expr string, tail ...map[string]any) map[string]any {
	ns := []any{m5JRSource(), msCondNode("c1", "c1", expr),
		m5Action("dec1", "decline_join_request", "a1", nil), m5Action("app1", "approve_join_request", "a2", nil)}
	es := []any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "dec1", "in"), msLink("x3", "c1", "no", "app1", "in"),
		msLink("x4", "src", "join_request", "c1", "src.join_request"),
		msLink("x5", "src", "join_request", "dec1", "join_request"), msLink("x6", "src", "join_request", "app1", "join_request")}
	for i, n := range tail {
		ns = append(ns, n)
		es = append(es, edge("t"+strconv.Itoa(i), "app1", n["id"].(string)))
	}
	return graph2(ns, es)
}

func (e *plEnv) m5StillPending(t *testing.T, uid int64) bool {
	t.Helper()
	form := url.Values{"chat_id": {strconv.FormatInt(e.chat, 10)}, "user_id": {strconv.FormatInt(uid, 10)}}
	resp, err := http.PostForm(e.TG.URL()+"/bot"+faketg.Token+"/declineChatJoinRequest", form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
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
	if err := e.DB.Model(&store.Group{}).Where("id = ?", e.gid).Update("blueprint_limit", 200).Error; err != nil {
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
			m5Action("del1", "delete_message", "a1", nil), m5Action("kick1", "kick", "a2", nil), plLabels("la", "广告"), m55Sink("r1"),
			msCondNode("c2", "c2", probs("> 0.3")+" >= 1"), d2,
			msCondNode("c3", "c3", `d2.ad.answer == "yes"`),
			m5Action("del2", "delete_message", "a3", nil), m5Action("kick2", "kick", "a4", nil), plLabels("lb", "广告2"),
		}, []any{
			edge("x1", "src", "k1"), edge("x2", "k1", "c1"), msLink("x3", "k1", "result", "c1", "d1"),
			msLink("x4", "c1", "yes", "del1", "in"), edge("x5", "del1", "kick1"), edge("x6", "kick1", "la"), edge("x6r", "la", "r1"),
			msLink("x7", "src", "message", "del1", "message"), msLink("x8", "src", "sender", "kick1", "participant"),
			msLink("x9", "c1", "no", "c2", "in"), msLink("x10", "k1", "result", "c2", "d1"),
			msLink("x11", "c2", "yes", "k2", "in"), edge("x12", "k2", "c3"), msLink("x13", "k2", "result", "c3", "d2"),
			msLink("x14", "c3", "yes", "del2", "in"), edge("x15", "del2", "kick2"), edge("x16", "kick2", "lb"), edge("x16r", "lb", "r1"),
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
			{"jev yes", map[string]string{"q1": "0.9", "q2": "0.9", "q3": "0.9", "q4": "0.1", "q5": "0.1"}, "src,k1,c1(yes),del1,kick1,la,r1", 0, "del1", "kick1"},
			{"llm yes", map[string]string{"q1": "yes", "q2": "0.1", "q3": "0.1", "q4": "0.1", "q5": "0.1"}, "src,k1,c1(no),c2(yes),k2,c3(yes),del2,kick2,lb,r1", 1, "del2", "kick2"},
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

	t.Run("US5/1 member bio kick then ban", func(t *testing.T) {
		mk := func(kind string) map[string]any {
			return graph2([]any{mjSource(false), msCondNode("c1", "c1", `src.member.bio contains "代发"`), m5Action("k1", kind, "a1", nil)},
				[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "k1", "in"),
					msLink("x3", "src", "member", "c1", "src.member"), msLink("x4", "src", "member", "k1", "participant")})
		}
		for _, tc := range []struct {
			kind  string
			after models.ChatMemberType
		}{{"kick", models.ChatMemberTypeMember}, {"ban", models.ChatMemberTypeBanned}} {
			id := e.m5EnableEvent(t, "member_join", mk(tc.kind))
			uid++
			e.TG.SetUserBio(uid, "专业代发")
			mark := e.m5Mark(t)
			e.TG.JoinMember(chat, uid, faketg.JoinOptions{})
			tr := e.msLastTrace(t, id, 1)
			logs := e.m5Checks(t, mark, "", true)
			if s := m5Step(t, tr, "k1"); s.Action == nil || s.Action.Result != "ok" || len(logs) != 1 || logs[0].Action != tc.kind ||
				logs[0].TargetTgID == nil || *logs[0].TargetTgID != uid {
				t.Fatalf("%s: path %s logs %+v", tc.kind, msPath(tr), logs)
			}
			e.setEnabled(t, id, false)
			e.TG.JoinMember(chat, uid, faketg.JoinOptions{})
			e.WaitIdle(t)
			if st := m5Status(t, e, uid); st != tc.after {
				t.Fatalf("%s rejoin status %s", tc.kind, st)
			}
		}
	})

	t.Run("US5/2 decline or approve join request", func(t *testing.T) {
		id := e.m5EnableEvent(t, "join_request", m5JRGraph(`src.join_request.bio == ""`))
		for i, tc := range []struct {
			bio    string
			method string
			path   string
		}{{"", "declineChatJoinRequest", "src,c1(yes),dec1"}, {"正常用户", "approveChatJoinRequest", "src,c1(no),app1"}} {
			uid++
			mark := e.m5Mark(t)
			e.TG.PushJoinRequest(chat, *plFrom(uid, "Applicant"), tc.bio, nil, 0)
			tr := e.msLastTrace(t, id, i+1)
			logs := e.m5Checks(t, mark, "", true)
			if msPath(tr) != tc.path {
				t.Fatalf("bio %q: %s", tc.bio, msPath(tr))
			}
			calls := e.TG.Calls(tc.method, chat)[mark.calls[tc.method]:]
			if len(calls) != 1 || calls[0].Params["user_id"] != strconv.FormatInt(uid, 10) || len(logs) != 1 {
				t.Fatalf("bio %q: calls %+v logs %+v", tc.bio, calls, logs)
			}
			if e.m5StillPending(t, uid) {
				t.Fatalf("bio %q: request still pending", tc.bio)
			}
		}
	})

	t.Run("US5/3 disabled or failed leaves request pending", func(t *testing.T) {
		id := e.m5EnableEvent(t, "join_request", m5JRGraph(`1 % len(src.join_request.bio) == 0`))
		uid++
		mark := e.m5Mark(t)
		e.TG.PushJoinRequest(chat, *plFrom(uid, "Applicant"), "", nil, 0)
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		if tr.Outcome != records.OutcomeFailed {
			t.Fatalf("outcome %s path %s", tr.Outcome, msPath(tr))
		}
		for _, m := range []string{"approveChatJoinRequest", "declineChatJoinRequest"} {
			if len(e.TG.Calls(m, chat)) != mark.calls[m] {
				t.Fatalf("%s called after failed condition", m)
			}
		}
		if !e.m5StillPending(t, uid) {
			t.Fatal("request not pending after failure")
		}

		e.setEnabled(t, id, false)
		uid++
		mark = e.m5Mark(t)
		e.TG.PushJoinRequest(chat, *plFrom(uid, "Applicant"), "", nil, 0)
		e.WaitIdle(t)
		for _, m := range []string{"approveChatJoinRequest", "declineChatJoinRequest"} {
			if len(e.TG.Calls(m, chat)) != mark.calls[m] {
				t.Fatalf("%s called for disabled blueprint", m)
			}
		}
		if len(e.traces(t, id)) != 1 || !e.m5StillPending(t, uid) {
			t.Fatal("disabled blueprint ran or request not pending")
		}
	})

	t.Run("US5/4 duplicate join request runs once", func(t *testing.T) {
		id := e.m5EnableEvent(t, "join_request", m5JRGraph(`src.join_request.bio == ""`))
		uid++
		mark := e.m5Mark(t)
		date := int(time.Now().Unix())
		e.TG.PushJoinRequest(chat, *plFrom(uid, "Applicant"), "", nil, date)
		e.TG.PushJoinRequest(chat, *plFrom(uid, "Applicant"), "", nil, date)
		e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		if n := len(e.TG.Calls("declineChatJoinRequest", chat)) - mark.calls["declineChatJoinRequest"]; n != 1 || len(e.traces(t, id)) != 1 {
			t.Fatalf("decline calls %d traces %d", n, len(e.traces(t, id)))
		}
	})

	t.Run("US5/5 records filter by join_request", func(t *testing.T) {
		id := e.m5EnableEvent(t, "join_request", m5JRGraph(`src.join_request.bio == ""`, msRecord("r1", "放行")))
		uid++
		mark := e.m5Mark(t)
		e.TG.PushJoinRequest(chat, *plFrom(uid, "Applicant"), "认真的人", &models.ChatInviteLink{InviteLink: "https://t.me/+jr", Name: "春季", Creator: models.User{ID: groupOwnerID, FirstName: "Owner"}}, 0)
		e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		p := e.list(t, e.owner, url.Values{"event": {"join_request"}})
		if p.Total < 1 {
			t.Fatal("no join_request records")
		}
		for _, it := range p.Items {
			if it.Event != "join_request" {
				t.Fatalf("filtered item %+v", it)
			}
		}
		top := p.Items[0]
		if top.BlueprintID != id || top.Summary.Subject == nil || !strings.Contains(top.Summary.Subject.Name, "Applicant") {
			t.Fatalf("top record %+v subject %+v", top, top.Summary.Subject)
		}
		d := e.detail(t, e.owner, top.ID)
		jr := d.Trace.Snapshot.JoinRequest
		if jr == nil || jr.Applicant.ID != uid || jr.Bio != "认真的人" || jr.InviteLink == nil || jr.InviteLink.Name != "春季" {
			t.Fatalf("snapshot join_request %+v", jr)
		}
		for _, it := range e.list(t, e.owner, url.Values{"event": {"message"}}).Items {
			if it.Event != "message" {
				t.Fatalf("message filter item %+v", it)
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
		if p := msPath(e.msLastTrace(t, id, 1)); p != "src,c1(yes),r1l,r1" {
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
		if p := msPath(e.msLastTrace(t, id, 2)); p != "src,c1(yes),r1l,r1" {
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
		if s.Error == nil || s.Error.Reason != "other" || s.Action == nil || s.Action.Raw != raw {
			t.Fatalf("step %+v action %+v", s.Error, s.Action)
		}
		e.m5Checks(t, mark, "", true)
		p := e.m5LogPage(t, e.owner, "limit=1")
		if len(p.Items) != 1 || p.Items[0].Reason == nil || *p.Items[0].Reason != "other" || p.Items[0].Raw == nil || *p.Items[0].Raw != raw || p.Items[0].Permission {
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
		// Paused queues let the 100 deletes and the blueprint task pile up together, so the check is
		// on the queue weights and not on how fast the worker drains deletes as they arrive.
		insp := asynq.NewInspectorFromRedisClient(e.Valkey)
		for _, q := range []string{queue.QueueDefault, queue.QueueDelete} {
			if err := insp.PauseQueue(q); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 100 {
			e.TG.PushServiceMessage(chat, faketg.ServiceJoin, int64(8000+i))
		}
		e.push(models.Message{Text: "ordinary after joins", From: sender()})
		eventually(t, "100 deletes and the blueprint task pending", func() bool {
			d, _ := e.Valkey.LLen(context.Background(), "asynq:{"+queue.QueueDelete+"}:pending").Result()
			b, _ := e.Valkey.LLen(context.Background(), "asynq:{"+queue.QueueDefault+"}:pending").Result()
			return d == 100 && b == 1
		})
		for _, q := range []string{queue.QueueDelete, queue.QueueDefault} {
			if err := insp.UnpauseQueue(q); err != nil {
				t.Fatal(err)
			}
		}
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

	t.Run("US3/1 mention sender and delete after", func(t *testing.T) {
		e.m5SendPerMinute(t, 20)
		const marker = "MARKER-ms5-us3-1b9f"
		sm := m5Send("sm1", "{{ src.sender.name }} 的消息已删除 "+marker, map[string]any{"delete_after": 1})
		id := e.m5Enable(t, "", m5Chain([]map[string]any{sm},
			msLink("l1", "src", "sender", "sm1", "@mention"), msLink("l2", "src", "sender", "sm1", "src.sender")))[0]
		mark := e.m5Mark(t)
		sent0, del0 := len(e.TG.Sent(chat)), len(e.TG.Calls("deleteMessage"))
		named := sender()
		e.push(models.Message{Text: "hi", From: named})
		tr := e.msLastTrace(t, id, 1)
		uid++
		e.TG.AddMemberSilently(chat, uid, models.ChatMemberTypeMember)
		bare := &models.User{ID: uid, FirstName: "无名"}
		e.push(models.Message{Text: "hi", From: bare})
		tr2 := e.msLastTrace(t, id, 2)
		sent := e.TG.Sent(chat)[sent0:]
		if len(sent) != 2 {
			t.Fatalf("sent %+v", sent)
		}
		if want := "@" + named.Username + " " + named.FirstName + " 的消息已删除 " + marker; sent[0].Text != want || len(sent[0].Entities) != 0 {
			t.Fatalf("named: %q entities %+v, want %q", sent[0].Text, sent[0].Entities, want)
		}
		if want := "无名 无名 的消息已删除 " + marker; sent[1].Text != want || len(sent[1].Entities) != 1 ||
			sent[1].Entities[0].Type != models.MessageEntityTypeTextMention || sent[1].Entities[0].Offset != 0 ||
			sent[1].Entities[0].Length != m5Utf16("无名") || sent[1].Entities[0].User == nil || sent[1].Entities[0].User.ID != bare.ID {
			t.Fatalf("bare: %q entities %+v", sent[1].Text, sent[1].Entities)
		}
		s := m5Step(t, tr, "sm1")
		a := s.Action
		if s.Status != records.StatusOK || a == nil || a.Result != "ok" || a.Text != named.FirstName+" 的消息已删除 "+marker || a.MessageID == nil || *a.MessageID != sent[0].ID ||
			a.DeleteAfter == nil || *a.DeleteAfter != 1 || len(a.Mentions) != 1 || a.Mentions[0].ID != named.ID || a.Mentions[0].Name != named.FirstName {
			t.Fatalf("step %+v action %+v", s, a)
		}
		if a2 := m5Step(t, tr2, "sm1").Action; a2 == nil || a2.MessageID == nil || *a2.MessageID != sent[1].ID {
			t.Fatalf("second step %+v", a2)
		}
		e.TG.WaitFor("deleteMessage", del0+2, plWait)
		logs := e.m5Checks(t, mark, marker, true)
		if e.TG.HasMessage(chat, sent[0].ID) || e.TG.HasMessage(chat, sent[1].ID) {
			t.Fatal("sent messages not deleted after 1 second")
		}
		n := map[string]int{}
		for _, l := range logs {
			n[l.Action+"/"+l.Result]++
		}
		if len(logs) != 4 || n["send_message/ok"] != 2 || n["delete_sent_message/ok"] != 2 {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US3/2 mention admins", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "请看一下", map[string]any{"mention_admins": true})}))[0]
		mark := e.m5Mark(t)
		sent0 := len(e.TG.Sent(chat))
		e.push(models.Message{Text: "hi", From: sender()})
		e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent := e.TG.Sent(chat)[sent0:]
		if len(sent) != 1 || len(sent[0].Entities) != 2 || sent[0].Entities[0].User.ID != groupOwnerID || sent[0].Entities[1].User.ID != groupAdminID ||
			!strings.HasSuffix(sent[0].Text, " 请看一下") {
			t.Fatalf("sent %+v", sent)
		}
		for _, en := range sent[0].Entities {
			if en.User.ID == faketg.BotID {
				t.Fatal("bot mentioned itself")
			}
		}
	})

	t.Run("US3/3 mention username", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "看这里", map[string]any{"mentions": []any{map[string]any{"username": "@someone"}}})}))[0]
		mark := e.m5Mark(t)
		sent0 := len(e.TG.Sent(chat))
		e.push(models.Message{Text: "hi", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent := e.TG.Sent(chat)[sent0:]
		if len(sent) != 1 || sent[0].Text != "@someone 看这里" {
			t.Fatalf("sent %+v", sent)
		}
		if a := m5Step(t, tr, "sm1").Action; a == nil || len(a.Mentions) != 1 || a.Mentions[0].Username != "someone" {
			t.Fatalf("trace mentions %+v", a)
		}
	})

	t.Run("US3/4 reply and deleted reply", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "收到", nil)}, msLink("l1", "src", "message", "sm1", "@reply")))[0]
		mark := e.m5Mark(t)
		sent0 := len(e.TG.Sent(chat))
		e.push(models.Message{Text: "reply to me", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent := e.TG.Sent(chat)[sent0:]
		a := m5Step(t, tr, "sm1").Action
		if len(sent) != 1 || sent[0].ReplyParameters == nil || a == nil || a.ReplyTo == nil || sent[0].ReplyParameters.MessageID != *a.ReplyTo {
			t.Fatalf("sent %+v action %+v", sent, a)
		}

		id = e.m5Enable(t, "", m5Chain([]map[string]any{m5Action("del1", "delete_message", "a2", nil), m5Send("sm1", "已删除", nil)},
			msLink("l1", "src", "message", "del1", "message"), msLink("l2", "src", "message", "sm1", "@reply")))[0]
		mark = e.m5Mark(t)
		sent0 = len(e.TG.Sent(chat))
		e.push(models.Message{Text: "delete then reply", From: sender()})
		tr = e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent = e.TG.Sent(chat)[sent0:]
		if a := m5Step(t, tr, "sm1").Action; len(sent) != 1 || sent[0].ReplyParameters != nil || a == nil || a.ReplyTo != nil || a.Result != "ok" {
			t.Fatalf("sent %+v action %+v", sent, a)
		}
	})

	t.Run("US3/5 nil segment", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "回复了[{{ src.reply_sender.name }}]", nil)},
			msLink("l1", "src", "reply_sender", "sm1", "src.reply_sender")))[0]
		mark := e.m5Mark(t)
		sent0 := len(e.TG.Sent(chat))
		e.push(models.Message{Text: "not a reply", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent := e.TG.Sent(chat)[sent0:]
		s := m5Step(t, tr, "sm1")
		if len(sent) != 1 || sent[0].Text != "回复了[]" || s.Status != records.StatusOK || s.Action == nil {
			t.Fatalf("sent %+v step %+v", sent, s)
		}
		found := false
		for _, r := range s.Action.Reads {
			found = found || (r.Nil && r.NilAt == "src.reply_sender")
		}
		if !found {
			t.Fatalf("reads %+v", s.Action.Reads)
		}
	})

	t.Run("US3/6 rate limited", func(t *testing.T) {
		b := e.m5Sub(t, -1008957, models.ChatTypeSupergroup)
		e.m5SendPerMinute(t, 5)
		defer e.m5SendPerMinute(t, 20)
		id := b.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "提醒", nil), msRecord("r1", "限频后")}))[0]
		mark := b.m5Mark(t)
		for i := 1; i <= 6; i++ {
			uid++
			e.TG.AddMemberSilently(b.chat, uid, models.ChatMemberTypeMember)
			b.push(models.Message{Text: "spam", From: plFrom(uid, "Rl")})
			tr := b.msLastTrace(t, id, i)
			s := m5Step(t, tr, "sm1")
			want := "ok"
			if i == 6 {
				want = "rate_limited"
			}
			if s.Status != records.StatusOK || s.Action == nil || s.Action.Result != want || msPath(tr) != "src,sm1,r1l,r1" {
				t.Fatalf("send %d: path %s step %+v action %+v", i, msPath(tr), s, s.Action)
			}
		}
		logs := b.m5Checks(t, mark, "", true)
		if len(logs) != 6 || logs[5].Result != "rate_limited" || logs[5].Reason == nil || *logs[5].Reason != "rate_limited" ||
			len(e.TG.Calls("sendMessage", b.chat)) != mark.calls["sendMessage"]+5 {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US3/7 raw symbols", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "原文：{{ src.message.text }}", nil)},
			msLink("l1", "src", "message", "sm1", "src.message")))[0]
		mark := e.m5Mark(t)
		sent0 := len(e.TG.Sent(chat))
		const raw = "*bold* _it_ <b>x</b> https://example.com"
		e.push(models.Message{Text: raw, From: sender()})
		e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent := e.TG.Sent(chat)[sent0:]
		if len(sent) != 1 || sent[0].Text != "原文："+raw || sent[0].ParseMode != "" || len(sent[0].Entities) != 0 ||
			sent[0].LinkPreview == nil || sent[0].LinkPreview.IsDisabled == nil || !*sent[0].LinkPreview.IsDisabled {
			t.Fatalf("sent %+v", sent)
		}
	})

	t.Run("US3/8 rejected templates", func(t *testing.T) {
		for _, tc := range []struct {
			text  string
			links []map[string]any
			want  string
		}{
			{"提醒 {{ src.sender }}", []map[string]any{msLink("l1", "src", "sender", "sm1", "src.sender")}, "nodes/sm1/config/text tpl_need_field [6,16) param=src.sender"},
			{"提醒 {{ d1.money.prob >= }}", nil, "nodes/sm1/config/text expr_syntax ["},
		} {
			e.seq++
			d := e.bpCreate(t, e.owner, "ms5t-"+gcIDs(int64(e.seq)))
			got := e.msSaveIssues(t, d.ID, m5Chain([]map[string]any{m5Send("sm1", tc.text, nil)}, tc.links...))
			if len(got) != 1 || !strings.HasPrefix(got[0], tc.want) {
				t.Errorf("%s: %v, want %s", tc.text, got, tc.want)
			}
		}
	})

	t.Run("US3/9 empty content", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "{{ src.reply_sender.name }}", nil)},
			msLink("l1", "src", "reply_sender", "sm1", "src.reply_sender")))[0]
		mark := e.m5Mark(t)
		e.push(models.Message{Text: "not a reply", From: sender()})
		s := m5Step(t, e.msLastTrace(t, id, 1), "sm1")
		logs := e.m5Checks(t, mark, "", true)
		if s.Status != records.StatusFailed || s.Error == nil || s.Error.Category != "action" || s.Error.Reason != "empty_content" {
			t.Fatalf("step %+v", s)
		}
		if len(logs) != 1 || logs[0].Result != "failed" || *logs[0].Reason != "empty_content" || len(e.TG.Calls("sendMessage", chat)) != mark.calls["sendMessage"] {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US3/10 message_empty warning", func(t *testing.T) {
		sv := e.m5Save(t, m5Chain([]map[string]any{m5Send("sm1", "", nil)}))
		if len(sv.Warnings) != 1 || sv.Warnings[0].Location != "nodes/sm1/config/text" || sv.Warnings[0].Code != "message_empty" {
			t.Fatalf("warnings %+v", sv.Warnings)
		}
		sv = e.m5Save(t, m5Chain([]map[string]any{m5Send("sm1", "", nil)}, msLink("l1", "src", "sender", "sm1", "@mention")))
		if len(sv.Warnings) != 0 {
			t.Fatalf("warnings with @mention %+v", sv.Warnings)
		}
	})

	t.Run("US3/11 truncated", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "{{ src.message.text }}", nil)},
			msLink("l1", "src", "sender", "sm1", "@mention"), msLink("l2", "src", "message", "sm1", "src.message")))[0]
		mark := e.m5Mark(t)
		sent0 := len(e.TG.Sent(chat))
		from := sender()
		e.push(models.Message{Text: strings.Repeat("长", 4096), From: from})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		sent := e.TG.Sent(chat)[sent0:]
		prefix := "@" + from.Username + " "
		if len(sent) != 1 || !strings.HasPrefix(sent[0].Text, prefix) || !strings.HasSuffix(sent[0].Text, "…") || m5Utf16(sent[0].Text) != 4096 {
			for _, m := range sent {
				t.Logf("sent %d %.40q", m5Utf16(m.Text), m.Text)
			}
			t.Fatalf("sent %d messages", len(sent))
		}
		if a := m5Step(t, tr, "sm1").Action; a == nil || !a.Truncated || a.Result != "ok" {
			t.Fatalf("action %+v", a)
		}
	})

	t.Run("US3/delete after group stopped serving", func(t *testing.T) {
		b := e.m5Sub(t, -1008958, models.ChatTypeSupergroup)
		id := b.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "稍后删除", map[string]any{"delete_after": 2})}))[0]
		mark := b.m5Mark(t)
		uid++
		e.TG.AddMemberSilently(b.chat, uid, models.ChatMemberTypeMember)
		b.push(models.Message{Text: "hi", From: plFrom(uid, "Gone")})
		a := m5Step(t, b.msLastTrace(t, id, 1), "sm1").Action
		if err := e.DB.Model(&store.Group{}).Where("id = ?", b.gid).Update("bot_status", store.BotStatusLeft).Error; err != nil {
			t.Fatal(err)
		}
		if a == nil || a.Result != "ok" || a.MessageID == nil {
			t.Fatalf("send %+v", a)
		}
		b.WaitIdleScheduled(t)
		logs := b.m5Checks(t, mark, "", true)
		if len(e.TG.Calls("deleteMessage", b.chat)) != mark.calls["deleteMessage"] || !e.TG.HasMessage(b.chat, *a.MessageID) {
			t.Fatal("deleted a message in a group that is no longer serving")
		}
		if len(logs) != 1 || logs[0].Action != "send_message" {
			t.Fatalf("logs %+v", logs)
		}
	})

	var title string
	if err := e.DB.Model(&store.Group{}).Where("id = ?", e.gid).Pluck("title", &title).Error; err != nil {
		t.Fatal(err)
	}
	about := func(text string) map[string]any { return m5DM("dm1", "owner", nil, text) }
	aboutLinks := []map[string]any{msLink("l1", "src", "message", "dm1", "@about"), msLink("l2", "src", "sender", "dm1", "src.sender")}
	const dmText = "{{ src.sender.name }} 发了一条可疑消息"

	t.Run("US4/1 owner gets dm with link", func(t *testing.T) {
		e.m5ResetDM(t)
		e.m5Lang(t, groupOwnerID, "zh-hans")
		const marker = "MARKER-ms5-us4-5d1a"
		id := e.m5Enable(t, "", m5Chain([]map[string]any{about(dmText + " " + marker)}, aboutLinks...))[0]
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		from := sender()
		e.push(models.Message{Text: "suspicious", From: from})
		tr := e.msLastTrace(t, id, 1)
		logs := e.m5Checks(t, mark, marker, true)
		dms := e.m5DMs(groupOwnerID, dm0)
		if len(dms) != 1 {
			t.Fatalf("dms %+v", dms)
		}
		header := "来自群「" + title + "」的蓝图「" + tr.BlueprintName + "」"
		link := "https://t.me/c/" + strconv.FormatInt(-chat-1000000000000, 10) + "/"
		if !strings.HasPrefix(dms[0].Text, header+"\n\n"+from.FirstName+" 发了一条可疑消息 "+marker+"\n\n") || !strings.Contains(dms[0].Text, "t.me/") ||
			dms[0].LinkPreview == nil || dms[0].LinkPreview.IsDisabled == nil || !*dms[0].LinkPreview.IsDisabled || strings.Contains(dms[0].Text, "by-trace") {
			t.Fatalf("dm %q (link like %s)", dms[0].Text, link)
		}
		s := m5Step(t, tr, "dm1")
		if s.Status != records.StatusOK || s.Action == nil || s.Action.Result != "ok" || len(s.Action.Recipients) != 1 ||
			s.Action.Recipients[0].ID != groupOwnerID || s.Action.Recipients[0].Result != "ok" {
			t.Fatalf("step %+v action %+v", s, s.Action)
		}
		if len(logs) != 1 || logs[0].Action != "dm_admins" || logs[0].Result != "ok" || logs[0].TargetTgID == nil || *logs[0].TargetTgID != groupOwnerID {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US4/2 deleted before dm", func(t *testing.T) {
		e.m5ResetDM(t)
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Action("del1", "delete_message", "a2", nil), about(dmText)},
			append([]map[string]any{msLink("l0", "src", "message", "del1", "message")}, aboutLinks...)...))[0]
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		e.push(models.Message{Text: "delete then tell", From: sender()})
		e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		dms := e.m5DMs(groupOwnerID, dm0)
		if len(dms) != 1 || !strings.Contains(dms[0].Text, "这条消息已删除，48 小时内可在群的「最近操作」里看到") || strings.Contains(dms[0].Text, "t.me/") {
			t.Fatalf("dms %+v", dms)
		}
	})

	t.Run("US4/3 basic group has no link", func(t *testing.T) {
		e.m5ResetDM(t)
		b := e.m5Sub(t, -1008959, models.ChatTypeGroup)
		id := b.m5Enable(t, "", m5Chain([]map[string]any{about(dmText)}, aboutLinks...))[0]
		mark := b.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		uid++
		e.TG.AddMemberSilently(b.chat, uid, models.ChatMemberTypeMember)
		b.push(models.Message{Text: "basic", From: plFrom(uid, "Basic")})
		s := m5Step(t, b.msLastTrace(t, id, 1), "dm1")
		b.m5Checks(t, mark, "", true)
		dms := e.m5DMs(groupOwnerID, dm0)
		if len(dms) != 1 || strings.Contains(dms[0].Text, "t.me/") || !strings.Contains(dms[0].Text, "Basic 发了一条可疑消息") || s.Status != records.StatusOK {
			t.Fatalf("dms %+v step %+v", dms, s)
		}
	})

	t.Run("US4/4 one admin never started the bot", func(t *testing.T) {
		e.m5ResetDM(t)
		e.TG.SetDMState(groupAdminID, faketg.DMNotStarted)
		defer e.TG.SetDMState(groupAdminID, faketg.DMStarted)
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5DM("dm1", "admins", nil, "有人发广告")}))[0]
		mark := e.m5Mark(t)
		dmO, dmA := len(e.TG.Sent(groupOwnerID)), len(e.TG.Sent(groupAdminID))
		e.push(models.Message{Text: "ad", From: sender()})
		s := m5Step(t, e.msLastTrace(t, id, 1), "dm1")
		logs := e.m5Checks(t, mark, "", true)
		if len(e.m5DMs(groupOwnerID, dmO)) != 1 || len(e.m5DMs(groupAdminID, dmA)) != 0 {
			t.Fatal("wrong recipients reached")
		}
		got := map[int64]string{}
		for _, r := range s.Action.Recipients {
			got[r.ID] = r.Result
		}
		if s.Status != records.StatusOK || s.Action.Result != "ok" || got[groupOwnerID] != "ok" || got[groupAdminID] != "undelivered" {
			t.Fatalf("step %+v recipients %+v", s, s.Action.Recipients)
		}
		byTarget := map[int64]string{}
		for _, l := range logs {
			if l.TargetTgID != nil {
				byTarget[*l.TargetTgID] = l.Result
			}
		}
		if len(logs) != 2 || byTarget[groupOwnerID] != "ok" || byTarget[groupAdminID] != "undelivered" {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US4/5 record link and by-trace", func(t *testing.T) {
		e.m5ResetDM(t)
		id := e.m5Enable(t, "", m5Chain([]map[string]any{msRecord("r1", "可疑"), about(dmText)}, aboutLinks...))[0]
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		before := e.recordCount(t)
		e.push(models.Message{Text: "record then tell", From: sender()})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		rs := e.WaitRecords(t, e.gid, before+1, plWait)
		dms := e.m5DMs(groupOwnerID, dm0)
		want := "/groups/" + gcIDs(e.gid) + "/records/by-trace/" + tr.ID
		if len(dms) != 1 || !strings.Contains(dms[0].Text, "执行记录：") || !strings.Contains(dms[0].Text, want) {
			t.Fatalf("dms %+v, want link %s", dms, want)
		}
		r := e.call(t, e.owner, http.MethodGet, "/api"+want, nil)
		r.want(t, "findExecutionRecordByTrace", http.StatusOK)
		var ref struct {
			RecordID int64 `json:"record_id"`
		}
		mustJSON(t, r.body, &ref)
		if ref.RecordID != rs[len(rs)-1].ID {
			t.Fatalf("by-trace %d, want %d", ref.RecordID, rs[len(rs)-1].ID)
		}
		base := "/api/groups/" + gcIDs(e.gid) + "/records/by-trace/"
		e.call(t, e.owner, http.MethodGet, base+"abc", nil).want(t, "malformed trace id", http.StatusNotFound)
		e.call(t, e.owner, http.MethodGet, base+"nosuchtask-"+gcIDs(id), nil).want(t, "unknown trace id", http.StatusNotFound)
		e.call(t, e.plain, http.MethodGet, "/api"+want, nil).want(t, "by-trace as plain", http.StatusNotFound)
		e.call(t, e.admin, http.MethodGet, "/api"+want, nil).want(t, "by-trace as admin", http.StatusOK)

		e.m5ResetDM(t)
		id = e.m5Enable(t, "", m5Chain([]map[string]any{about(dmText)}, aboutLinks...))[0]
		dm0 = len(e.TG.Sent(groupOwnerID))
		e.push(models.Message{Text: "no record", From: sender()})
		e.msLastTrace(t, id, 1)
		e.WaitIdle(t)
		if dms := e.m5DMs(groupOwnerID, dm0); len(dms) != 1 || strings.Contains(dms[0].Text, "by-trace") {
			t.Fatalf("dms without record %+v", dms)
		}
	})

	t.Run("US4/6 english recipient", func(t *testing.T) {
		e.m5ResetDM(t)
		e.m5Lang(t, groupOwnerID, "en")
		defer e.m5Lang(t, groupOwnerID, "zh-hans")
		id := e.m5Enable(t, "", m5Chain([]map[string]any{about(dmText)}, aboutLinks...))[0]
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		from := sender()
		e.push(models.Message{Text: "english", From: from})
		tr := e.msLastTrace(t, id, 1)
		e.m5Checks(t, mark, "", true)
		dms := e.m5DMs(groupOwnerID, dm0)
		header := "From blueprint \"" + tr.BlueprintName + "\" in group \"" + title + "\""
		if len(dms) != 1 || !strings.HasPrefix(dms[0].Text, header+"\n\n"+from.FirstName+" 发了一条可疑消息") {
			t.Fatalf("dms %+v", dms)
		}
	})

	t.Run("US4/7 one dm per minute with merged count", func(t *testing.T) {
		e.m5ResetDM(t)
		id := e.m5Enable(t, "", m5Chain([]map[string]any{about(dmText)}, aboutLinks...))[0]
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		for i, want := range []string{"ok", "rate_limited", "rate_limited"} {
			e.push(models.Message{Text: "again", From: sender()})
			s := m5Step(t, e.msLastTrace(t, id, i+1), "dm1")
			if s.Status != records.StatusOK || s.Action == nil || len(s.Action.Recipients) != 1 || s.Action.Recipients[0].Result != want {
				t.Fatalf("dm %d: step %+v action %+v", i+1, s, s.Action)
			}
		}
		if dms := e.m5DMs(groupOwnerID, dm0); len(dms) != 1 {
			t.Fatalf("dms within a minute %d", len(dms))
		}
		e.m5DelKeys(t, "mdm:dm:"+gcIDs(e.gid)+":"+gcIDs(groupOwnerID))
		e.push(models.Message{Text: "after window", From: sender()})
		s := m5Step(t, e.msLastTrace(t, id, 4), "dm1")
		logs := e.m5Checks(t, mark, "", true)
		dms := e.m5DMs(groupOwnerID, dm0)
		if len(dms) != 2 || !strings.HasSuffix(dms[1].Text, "另有 2 条") || s.Action.Recipients[0].Result != "ok" || s.Action.Recipients[0].Merged != 2 {
			t.Fatalf("dms %+v step %+v", dms, s.Action)
		}
		if len(logs) != 4 || logs[1].Result != "rate_limited" || logs[2].Result != "rate_limited" || logs[3].Result != "ok" || m5Detail(t, logs[3])["merged"] != float64(2) {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US4/8 no recipient", func(t *testing.T) {
		e.m5ResetDM(t)
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5DM("dm1", "selected", []int64{99001}, "x")}))[0]
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Calls("sendMessage"))
		e.push(models.Message{Text: "nobody", From: sender()})
		s := m5Step(t, e.msLastTrace(t, id, 1), "dm1")
		logs := e.m5Checks(t, mark, "", true)
		if s.Status != records.StatusFailed || s.Error == nil || s.Error.Category != "action" || s.Error.Reason != "no_recipient" {
			t.Fatalf("step %+v", s)
		}
		if len(logs) != 1 || logs[0].Result != "failed" || *logs[0].Reason != "no_recipient" || logs[0].TargetTgID != nil || len(e.TG.Calls("sendMessage")) != dm0 {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US4/deleted by an earlier blueprint", func(t *testing.T) {
		e.m5ResetDM(t)
		ids := e.m5Enable(t, "",
			m5Simple(m5Action("del1", "delete_message", "a1", nil), "message", "message"),
			m5Chain([]map[string]any{about(dmText)}, aboutLinks...))
		mark := e.m5Mark(t)
		dm0 := len(e.TG.Sent(groupOwnerID))
		e.push(models.Message{Text: "first deletes, second tells", From: sender()})
		e.msLastTrace(t, ids[0], 1)
		e.msLastTrace(t, ids[1], 1)
		e.m5Checks(t, mark, "", true)
		dms := e.m5DMs(groupOwnerID, dm0)
		if len(dms) != 1 || !strings.Contains(dms[0].Text, "这条消息已删除") || strings.Contains(dms[0].Text, "t.me/") {
			t.Fatalf("dms %+v", dms)
		}
	})
}

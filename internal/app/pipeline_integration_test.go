//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

const (
	plMemberID  = int64(31)
	plBotUserID = int64(32)
	plWait      = 20 * time.Second
)

type plEnv struct {
	*gcEnv
	log       *msLog
	jev       int64
	jevPreset int64
	seq       int
	active    []int64
}

type plRecordJSON struct {
	ID            int64           `json:"id"`
	CreatedAt     time.Time       `json:"created_at"`
	BlueprintID   int64           `json:"blueprint_id"`
	BlueprintName string          `json:"blueprint_name"`
	Version       int             `json:"version"`
	Event         string          `json:"event"`
	Trigger       string          `json:"trigger"`
	Edited        bool            `json:"edited"`
	Labels        []string        `json:"labels"`
	Summary       records.Summary `json:"summary"`
}

type plDetailJSON struct {
	plRecordJSON
	Trace records.Trace `json:"trace"`
	Graph struct {
		Nodes []struct {
			ID     string          `json:"id"`
			Kind   string          `json:"kind"`
			Config json.RawMessage `json:"config"`
		} `json:"nodes"`
	} `json:"graph"`
}

type plPageJSON struct {
	Items []plRecordJSON `json:"items"`
	Total int            `json:"total"`
}

func plStart(t *testing.T, chat int64, typ models.ChatType, tune func(*testutil.AppOptions)) *plEnv {
	t.Helper()
	up := fakellm.New(t)
	up.SetKeys(gcKey1, gcKey2)
	up.SetModels(fakellm.ProtocolOpenAI, []string{"m-a", "m-b"})
	log := &msLog{}
	ge := &groupsEnv{
		Clock: newTestClock(),
		Wrap:  &wrappedTG{gates: map[int64]chan struct{}{}, entered: make(chan int64, 16), extra: map[int64][]telegram.ChatMember{}},
	}
	opts := testutil.AppOptions{
		LLM:       up,
		LogWriter: log,
		Configure: func(c *config.Config) {
			c.Groups.AdminSweepInterval = time.Hour
			c.Log.Level = "debug"
		},
		TuneGroups: func(g *groups.Options) {
			ge.Wrap.Telegram = g.TG
			g.TG = ge.Wrap
		},
	}
	if tune != nil {
		tune(&opts)
	}
	ge.AppEnv = testutil.StartApp(t, opts)
	e := &plEnv{gcEnv: &gcEnv{groupsEnv: ge, up: up, chat: chat}, log: log}
	e.owner = browserFor(t, ge.AppEnv, groupOwnerID)
	e.admin = browserFor(t, ge.AppEnv, groupAdminID)
	e.plain = browserFor(t, ge.AppEnv, plainUserID)
	e.root = browserFor(t, ge.AppEnv, rootID)
	e.gid = e.addGroup(t, chat, typ, groupOwnerID, groupAdminID)
	r := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstream-templates", map[string]any{"name": "BYOK OpenAI", "protocol": "openai-compatible", "base_url": up.OpenAIURL()})
	r.want(t, "createLLMUpstreamTemplate", http.StatusCreated)
	e.tpl = gcID(t, r.body)
	e.jev, e.jevPreset = e.platform(t, "Jev", "jev", up.JevURL(), "jev-latest")
	return e
}

func (e *plEnv) platform(t *testing.T, name, protocol, baseURL, model string) (id, preset int64) {
	t.Helper()
	r := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", map[string]any{"name": name, "protocol": protocol, "base_url": baseURL, "key": gcKey1})
	r.want(t, "createLLMUpstream "+name, http.StatusCreated)
	id = gcID(t, r.body)
	r = e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams/"+gcIDs(id)+"/presets", map[string]any{"display_name": name + " preset", "model_id": model})
	r.want(t, "createLLMUpstreamPreset "+name, http.StatusCreated)
	return id, gcID(t, r.body)
}

func plSource(edits bool, exclude bool, profile bool) map[string]any {
	return map[string]any{"id": "src", "kind": "event_source", "ref": "src", "name": "消息源", "position": map[string]any{"x": 0, "y": 0},
		"config": map[string]any{"event": "message", "edits": edits,
			"exclude":        map[string]any{"admins": exclude, "bots": exclude, "channel_forwards": exclude},
			"sender_profile": profile}}
}

func plJevDecision(id, name string, upID, presetID int64, instructions string) map[string]any {
	return map[string]any{"id": id, "kind": "decision", "ref": id, "name": name, "position": map[string]any{"x": 240, "y": 0},
		"config": map[string]any{
			"llm_upstream": map[string]any{"kind": "platform", "id": upID},
			"model":        map[string]any{"preset_id": presetID},
			"blocks":       []string{"message", "sender"},
			"questions":    []any{map[string]any{"name": "money", "type": "yes_no", "instructions": instructions, "options": []any{}}},
		}}
}

func plRecord(label string) map[string]any {
	return map[string]any{"id": "r1", "kind": "record_sink", "ref": "r1", "name": "记录", "position": map[string]any{"x": 480, "y": 0},
		"config": map[string]any{"image_storage": "metadata"}, labelsKey: label}
}

const labelsKey = "_labels"

func plLabels(id string, labels ...string) map[string]any {
	return map[string]any{"id": id, "kind": "add_labels", "ref": "l" + id, "name": "标签" + id, "position": map[string]any{"x": 360, "y": 0},
		"config": map[string]any{"labels": labels}}
}

func expandLabels(ns, es []any) ([]any, []any) {
	var outN []any
	outE := append([]any(nil), es...)
	for _, n := range ns {
		m := n.(map[string]any)
		label, ok := m[labelsKey].(string)
		if !ok {
			outN = append(outN, n)
			continue
		}
		c := make(map[string]any, len(m))
		for k, v := range m {
			if k != labelsKey {
				c[k] = v
			}
		}
		if label == "" {
			outN = append(outN, c)
			continue
		}
		id := m["id"].(string)
		lid := id + "l"
		outN = append(outN, plLabels(lid, label), c)
		for i, e := range outE {
			em := e.(map[string]any)
			if to := em["to"].(map[string]any); to["node"] == id && to["port"] == "in" {
				outE[i] = map[string]any{"id": em["id"], "from": em["from"], "to": map[string]any{"node": lid, "port": "in"}}
			}
		}
		outE = append(outE, edge("lx"+id, lid, id))
	}
	return outN, outE
}

func plGraph(nodes ...map[string]any) map[string]any {
	ns := make([]any, len(nodes))
	es := []any{}
	for i, n := range nodes {
		ns[i] = n
		if i > 0 {
			es = append(es, edge("e"+strconv.Itoa(i), nodes[i-1]["id"].(string), n["id"].(string)))
		}
	}
	return graph2(ns, es)
}

func graph2(ns []any, es []any) map[string]any {
	ns, es = expandLabels(ns, es)
	srcID, srcVar := "", "message"
	for _, n := range ns {
		m := n.(map[string]any)
		if m["kind"] == "event_source" {
			srcID = m["id"].(string)
			if m["config"].(map[string]any)["event"] == "member_join" {
				srcVar = "member_join"
			}
			break
		}
	}
	for _, n := range ns {
		m := n.(map[string]any)
		if m["kind"] == "decision" && srcID != "" {
			es = append(es, map[string]any{"id": "v" + m["id"].(string),
				"from": map[string]any{"node": srcID, "port": srcVar}, "to": map[string]any{"node": m["id"], "port": "event"}})
		}
	}
	return map[string]any{"schema": 2, "nodes": ns, "edges": es}
}

func (e *plEnv) jevChain(label string, src map[string]any) map[string]any {
	return plGraph(src, plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容"), plRecord(label))
}

func (e *plEnv) only(t *testing.T, g map[string]any) (id int64, version int) {
	t.Helper()
	e.seq++
	d := e.bpCreate(t, e.owner, "pl"+strconv.Itoa(e.seq))
	r := e.bpSave(t, e.owner, d.ID, 1, g)
	r.want(t, "saveBlueprintVersion", http.StatusCreated)
	e.setEnabled(t, d.ID, true)
	for _, old := range e.active {
		e.setEnabled(t, old, false)
	}
	e.active = []int64{d.ID}
	return d.ID, 2
}

func (e *plEnv) setEnabled(t *testing.T, id int64, on bool) {
	t.Helper()
	e.call(t, e.owner, http.MethodPatch, bpPath(e.gid, gcIDs(id)), map[string]any{"enabled": on}).want(t, "updateBlueprint", http.StatusOK)
}

func (e *plEnv) save(t *testing.T, id int64, base int, g map[string]any) {
	t.Helper()
	e.bpSave(t, e.owner, id, base, g).want(t, "saveBlueprintVersion", http.StatusCreated)
}

func plFrom(id int64, name string) *models.User {
	return &models.User{ID: id, FirstName: name, Username: strings.ToLower(name)}
}

func (e *plEnv) push(m models.Message) {
	if m.From == nil && m.SenderChat == nil {
		m.From = plFrom(plMemberID, "Dee")
	}
	e.TG.PushGroupMessage(e.chat, m)
}

func (e *plEnv) decisions() int {
	n := 0
	for _, r := range e.up.Requests() {
		if r.Method == http.MethodPost {
			n++
		}
	}
	return n
}

func (e *plEnv) recordCount(t *testing.T) int {
	t.Helper()
	return int(countRows(t, e.AppEnv, &store.ExecutionRecord{}, "group_id = ?", e.gid))
}

func (e *plEnv) sentinel(t *testing.T, before int) {
	t.Helper()
	e.push(models.Message{Text: "sentinel"})
	e.WaitRecords(t, e.gid, before+1, plWait)
	e.WaitIdle(t)
	if n := e.recordCount(t); n != before+1 {
		t.Fatalf("%d records after the sentinel, want %d", n, before+1)
	}
}

func (e *plEnv) waitLog(t *testing.T, substr string, n int) {
	t.Helper()
	eventually(t, "log "+substr, func() bool { return strings.Count(e.log.String(), substr) >= n })
}

func (e *plEnv) list(t *testing.T, c *http.Client, q url.Values) plPageJSON {
	t.Helper()
	p := "/api/groups/" + gcIDs(e.gid) + "/records"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	r := e.call(t, c, http.MethodGet, p, nil)
	r.want(t, "listExecutionRecords", http.StatusOK)
	var out plPageJSON
	mustJSON(t, r.body, &out)
	return out
}

func (e *plEnv) detail(t *testing.T, c *http.Client, id int64) plDetailJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records/"+gcIDs(id), nil)
	r.want(t, "getExecutionRecord", http.StatusOK)
	var out plDetailJSON
	mustJSON(t, r.body, &out)
	return out
}

func (e *plEnv) latest(t *testing.T, n int) plDetailJSON {
	t.Helper()
	rs := e.WaitRecords(t, e.gid, n, plWait)
	return e.detail(t, e.owner, rs[len(rs)-1].ID)
}

func (e *plEnv) lastDecisionBody(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	rs := e.up.Requests()
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i].Method == http.MethodPost {
			return body(t, rs[i])
		}
	}
	t.Fatal("no decision request")
	return nil
}

func (e *plEnv) valkeyDump(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	keys, err := e.Valkey.Keys(ctx, "*").Result()
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k + " ")
		typ, err := e.Valkey.Type(ctx, k).Result()
		if err != nil {
			t.Fatal(err)
		}
		switch typ {
		case "string":
			v, _ := e.Valkey.Get(ctx, k).Result()
			sb.WriteString(v)
		case "hash":
			v, _ := e.Valkey.HGetAll(ctx, k).Result()
			for f, x := range v {
				sb.WriteString(f + "=" + x + " ")
			}
		case "list":
			v, _ := e.Valkey.LRange(ctx, k, 0, -1).Result()
			sb.WriteString(strings.Join(v, " "))
		case "set":
			v, _ := e.Valkey.SMembers(ctx, k).Result()
			sb.WriteString(strings.Join(v, " "))
		case "zset":
			v, _ := e.Valkey.ZRange(ctx, k, 0, -1).Result()
			sb.WriteString(strings.Join(v, " "))
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func (e *plEnv) taskKeys(t *testing.T) []string {
	t.Helper()
	keys, err := e.Valkey.Keys(context.Background(), "rg:task:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func stepKinds(tr records.Trace) []string {
	out := make([]string, len(tr.Steps))
	for i, s := range tr.Steps {
		out[i] = s.Kind
	}
	return out
}

func TestPipeline(t *testing.T) {
	const chat = int64(-1004801)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.TG.SetUserBio(plMemberID, "I like coins")

	bp, _ := e.only(t, e.jevChain("疑似广告", plSource(false, true, true)))

	t.Run("AS1-2 AS18 执行记录的列表、详情和用量记录的任务 ID", func(t *testing.T) {
		e.push(models.Message{Text: "转账 500 给我"})
		d := e.latest(t, 1)
		if d.Event != "message" || d.Trigger != "auto" || d.Edited || !slices.Equal(d.Labels, []string{"疑似广告"}) || d.BlueprintID != bp || d.Version != 2 {
			t.Fatalf("record fields: %+v", d.plRecordJSON)
		}
		s := d.Summary
		if s.Excerpt != "转账 500 给我" || s.Subject == nil || s.Subject.Name != "Dee" || len(s.Answers) != 1 || s.Answers[0].Question != "money" || s.Answers[0].Probability == nil {
			t.Fatalf("summary: %+v", s)
		}
		if s.Link == nil || !strings.HasPrefix(*s.Link, "https://t.me/c/") {
			t.Fatalf("supergroup record has no link: %+v", s.Link)
		}
		tr := d.Trace
		if !slices.Equal(stepKinds(tr), []string{"event_source", "decision", "add_labels", "record_sink"}) || tr.Outcome != records.OutcomeEnded ||
			tr.Recorded == nil || *tr.Recorded != "r1" || tr.Steps[3].Port == nil || *tr.Steps[3].Port != "out" {
			t.Fatalf("steps %v outcome %s", stepKinds(tr), tr.Outcome)
		}
		if tr.Snapshot.Message == nil || tr.Snapshot.Message.Text != "转账 500 给我" {
			t.Fatalf("snapshot: %+v", tr.Snapshot)
		}
		dec := tr.Steps[1].Decision
		if dec == nil || dec.Model == "" || dec.KeyType != "platform" || dec.Requests != 1 || dec.InputTokens == nil || dec.Answers["money"].Probability == nil {
			t.Fatalf("decision step: %+v", dec)
		}
		if len(d.Graph.Nodes) != 4 {
			t.Fatalf("graph: %+v", d.Graph)
		}
		var u []store.UsageRecord
		if err := e.DB.Where("task_ref = ?", tr.TaskID).Find(&u).Error; err != nil || len(u) != 1 {
			t.Fatalf("usage rows for task %s: %d %v", tr.TaskID, len(u), err)
		}
		if keys := e.taskKeys(t); len(keys) != 0 {
			t.Fatalf("staging left: %v", keys)
		}
	})

	t.Run("AS10-13 材料、简介只查一次、问题说明原样发出", func(t *testing.T) {
		calls := len(e.TG.Calls("getChat", plMemberID))
		e.push(models.Message{Text: "看看 这个", Entities: []models.MessageEntity{{Type: models.MessageEntityTypeTextLink, Offset: 3, Length: 2, URL: "https://hidden.example/x"}}})
		d := e.latest(t, 2)
		b := e.lastDecisionBody(t)
		if !strings.Contains(string(b["questions"]), "是否包含金钱相关内容") {
			t.Fatalf("instructions not sent verbatim: %s", b["questions"])
		}
		var mat map[string]json.RawMessage
		mustJSON(t, d.Trace.Steps[1].Decision.Material, &mat)
		keys := make([]string, 0, len(mat))
		for k := range mat {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"message", "sender"}) {
			t.Fatalf("material blocks %v: %s", keys, d.Trace.Steps[1].Decision.Material)
		}
		if !strings.Contains(string(mat["message"]), "https://hidden.example/x") || !strings.Contains(string(mat["sender"]), "I like coins") {
			t.Fatalf("material: %s", d.Trace.Steps[1].Decision.Material)
		}
		if len(d.Trace.Profiles) != 1 || d.Trace.Profiles[0].Kind != "sender" || d.Trace.Profiles[0].Status != "ok" || d.Trace.Profiles[0].FetchedAt.IsZero() {
			t.Fatalf("profiles: %+v", d.Trace.Profiles)
		}
		if got := len(e.TG.Calls("getChat", plMemberID)) - calls; got > 1 {
			t.Fatalf("getChat for the sender called %d times", got)
		}
	})

	t.Run("AS12 查简介失败照常调用", func(t *testing.T) {
		const other = int64(41)
		e.TG.FailNext("getChat", other, 1, 500, 0)
		e.push(models.Message{From: plFrom(other, "Olly"), Text: "hi"})
		d := e.latest(t, 3)
		dec := d.Trace.Steps[1].Decision
		if dec == nil || dec.Answers == nil || !slices.Contains(dec.Missing, records.Missing{Kind: "sender", Status: "failed"}) {
			t.Fatalf("decision: %+v", dec)
		}
		if len(d.Trace.Profiles) != 1 || d.Trace.Profiles[0].Status != "failed" {
			t.Fatalf("profiles: %+v", d.Trace.Profiles)
		}
	})

	t.Run("AS9 服务消息不进管道", func(t *testing.T) {
		n := e.recordCount(t)
		e.push(models.Message{LeftChatMember: plFrom(99, "Gone")})
		e.push(models.Message{NewChatMembers: []models.User{*plFrom(98, "New")}})
		e.sentinel(t, n)
	})

	t.Run("AS8 同一更新投递两次只执行一次", func(t *testing.T) {
		n, calls := e.recordCount(t), e.decisions()
		m := models.Message{ID: 5001, Date: int(time.Now().Unix()), Chat: models.Chat{ID: chat, Type: models.ChatTypeSupergroup, Title: "GC 1004801"}, From: plFrom(plMemberID, "Dee"), Text: "twice"}
		e.TG.PushUpdateTwice(models.Update{Message: &m})
		e.waitLog(t, `"reason":"duplicate"`, 1)
		e.WaitRecords(t, e.gid, n+1, plWait)
		e.WaitIdle(t)
		if e.recordCount(t) != n+1 || e.decisions() != calls+1 {
			t.Fatalf("records %d decisions %d, want %d and %d", e.recordCount(t), e.decisions(), n+1, calls+1)
		}
	})

	t.Run("AS6 排除开关", func(t *testing.T) {
		n, calls := e.recordCount(t), e.decisions()
		e.push(models.Message{From: plFrom(groupOwnerID, "Owner"), Text: "owner"})
		e.push(models.Message{From: plFrom(groupAdminID, "Admin"), Text: "admin"})
		e.push(models.Message{From: &models.User{ID: 1087968824, IsBot: true, FirstName: "Group"}, SenderChat: &models.Chat{ID: chat, Type: models.ChatTypeSupergroup}, Text: "anon admin"})
		e.push(models.Message{From: &models.User{ID: plBotUserID, IsBot: true, FirstName: "Robo"}, Text: "bot"})
		e.push(models.Message{From: &models.User{ID: 777000, FirstName: "Telegram"}, SenderChat: &models.Chat{ID: -1009999, Type: models.ChatTypeChannel, Title: "Chan"}, IsAutomaticForward: true, Text: "forward"})
		e.waitLog(t, `"reason":"excluded"`, 5)
		e.sentinel(t, n)
		if e.decisions() != calls+1 {
			t.Fatalf("excluded messages reached the upstream: %d", e.decisions()-calls)
		}
		bp2, _ := e.only(t, e.jevChain("all", plSource(false, false, true)))
		e.push(models.Message{From: plFrom(groupOwnerID, "Owner"), Text: "owner again"})
		d := e.latest(t, n+2)
		if d.BlueprintID != bp2 {
			t.Fatalf("owner message with exclusions off: %+v", d.plRecordJSON)
		}
	})

	t.Run("AS5 编辑开关和同一次编辑只执行一次", func(t *testing.T) {
		id, ver := e.only(t, e.jevChain("edit", plSource(false, true, true)))
		n := e.recordCount(t)
		e.push(models.Message{ID: 6001, Text: "before edit"})
		e.WaitRecords(t, e.gid, n+1, plWait)
		e.TG.PushGroupEdit(chat, models.Message{ID: 6001, From: plFrom(plMemberID, "Dee"), Text: "edited once"}, int(time.Now().Unix()))
		e.sentinel(t, n+1)

		e.save(t, id, ver, e.jevChain("edit", plSource(true, true, true)))
		calls := e.decisions()
		editAt := int(time.Now().Unix()) + 5
		em := models.Message{ID: 6001, From: plFrom(plMemberID, "Dee"), Text: "edited twice"}
		e.TG.PushGroupEdit(chat, em, editAt)
		e.TG.PushGroupEdit(chat, em, editAt)
		e.waitLog(t, `"reason":"duplicate"`, 2)
		d := e.latest(t, n+3)
		e.WaitIdle(t)
		if !d.Edited || d.Trace.EditDate == nil || d.Trace.EditDate.Unix() != int64(editAt) || d.Version != 3 {
			t.Fatalf("edited record: %+v edit_date %v", d.plRecordJSON, d.Trace.EditDate)
		}
		if e.recordCount(t) != n+3 || e.decisions() != calls+1 {
			t.Fatalf("records %d decisions %d", e.recordCount(t)-n, e.decisions()-calls)
		}
	})

	t.Run("AS4 AS16 改版前后各显示当时的图，US1 AS9 删除蓝图后记录仍在", func(t *testing.T) {
		id, ver := e.only(t, e.jevChain("v-one", plSource(false, true, true)))
		n := e.recordCount(t)
		e.push(models.Message{Text: "first"})
		first := e.latest(t, n+1)
		e.save(t, id, ver, e.jevChain("v-two", plSource(false, true, true)))
		e.push(models.Message{Text: "second"})
		second := e.latest(t, n+2)
		if first.Version != ver || second.Version != ver+1 || first.Trace.VersionID == second.Trace.VersionID {
			t.Fatalf("versions %d %d", first.Version, second.Version)
		}
		graphLabel := func(d plDetailJSON) string {
			for _, nd := range d.Graph.Nodes {
				if nd.Kind == "add_labels" {
					return string(nd.Config)
				}
			}
			return ""
		}
		if !strings.Contains(graphLabel(first), "v-one") || !strings.Contains(graphLabel(second), "v-two") {
			t.Fatalf("graphs %s / %s", graphLabel(first), graphLabel(second))
		}
		e.call(t, e.owner, http.MethodDelete, bpPath(e.gid, gcIDs(id)), nil).want(t, "deleteBlueprint", http.StatusNoContent)
		e.active = nil
		again := e.detail(t, e.owner, first.ID)
		if !strings.Contains(graphLabel(again), "v-one") || again.BlueprintName == "" {
			t.Fatalf("record after delete: %+v", again.plRecordJSON)
		}
	})

	t.Run("AS7 没有启用的蓝图时不生成任务", func(t *testing.T) {
		calls := e.decisions()
		before := strings.Count(e.log.String(), `"reason":"no_blueprint"`)
		e.push(models.Message{Text: "nobody listens"})
		e.waitLog(t, `"reason":"no_blueprint"`, before+1)
		if e.decisions() != calls || len(e.taskKeys(t)) != 0 {
			t.Fatal("a task ran without an enabled blueprint")
		}
	})

	t.Run("AS3 SC-002 没接记录节点不留数据", func(t *testing.T) {
		e.only(t, plGraph(plSource(false, true, true), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容")))
		n, calls := e.recordCount(t), e.decisions()
		const marker = "MARKER-7c1f0e93-unique"
		e.push(models.Message{Text: "转账 " + marker})
		eventually(t, "decision request", func() bool { return e.decisions() == calls+1 })
		e.WaitIdle(t)
		if e.recordCount(t) != n {
			t.Fatal("blueprint without a record node wrote a record")
		}
		if v := e.valkeyDump(t); strings.Contains(v, marker) {
			t.Fatalf("marker in Valkey:\n%s", v)
		}
		if db := msDumpDB(t, &msEnv{AppEnv: e.AppEnv}); strings.Contains(db, marker) {
			t.Fatal("marker in the database")
		}
		if strings.Contains(e.log.String(), marker) {
			t.Fatal("marker in the logs")
		}
	})

	t.Run("AS14 三种协议", func(t *testing.T) {
		oa, oaPreset := e.platform(t, "OA", "openai-compatible", e.up.OpenAIURL(), "gpt-test")
		an, anPreset := e.platform(t, "AN", "anthropic-compatible", e.up.AnthropicURL(), "claude-test")
		d2 := plJevDecision("d2", "OA", oa, oaPreset, "是否包含金钱相关内容")
		d2["position"] = map[string]any{"x": 300, "y": 100}
		d3 := plJevDecision("d3", "AN", an, anPreset, "是否包含金钱相关内容")
		d3["position"] = map[string]any{"x": 360, "y": 200}
		e.only(t, plGraph(plSource(false, true, true), plJevDecision("d1", "Jev", e.jev, e.jevPreset, "是否包含金钱相关内容"), d2, d3, plRecord("three")))
		n := e.recordCount(t)
		e.push(models.Message{Text: "three protocols"})
		d := e.latest(t, n+1)
		if !slices.Equal(stepKinds(d.Trace), []string{"event_source", "decision", "decision", "decision", "add_labels", "record_sink"}) {
			t.Fatalf("steps %v", stepKinds(d.Trace))
		}
		for _, s := range d.Trace.Steps[1:4] {
			a, ok := s.Decision.Answers["money"]
			if s.Status != "ok" || !ok || (a.Yes == nil && !a.Uncertain) {
				t.Fatalf("step %s: %+v", s.Name, s.Decision)
			}
		}
		if d.Trace.Steps[1].Decision.Answers["money"].Probability == nil {
			t.Fatal("Jev answer without probability")
		}
		if len(d.Trace.Profiles) != 1 {
			t.Fatalf("sender profile looked up %d times in one run", len(d.Trace.Profiles))
		}
	})

	t.Run("AS17 筛选和翻页，AS19 谁能看", func(t *testing.T) {
		all := e.recordCount(t)
		page := e.list(t, e.admin, url.Values{"limit": {"2"}})
		if len(page.Items) != 2 || page.Total != all || page.Items[0].ID < page.Items[1].ID {
			t.Fatalf("first page: %+v", page)
		}
		ids := map[int64]bool{}
		for p := 1; p <= (all+1)/2; p++ {
			pg := e.list(t, e.admin, url.Values{"limit": {"2"}, "page": {strconv.Itoa(p)}})
			if pg.Total != all {
				t.Fatalf("page %d total %d, want %d", p, pg.Total, all)
			}
			for _, it := range pg.Items {
				ids[it.ID] = true
			}
		}
		if len(ids) != all {
			t.Fatalf("paged through %d of %d records", len(ids), all)
		}
		if pg := e.list(t, e.admin, url.Values{"limit": {"2"}, "page": {strconv.Itoa(all + 5)}}); len(pg.Items) != 0 || pg.Total != all {
			t.Fatalf("past the end: %+v", pg)
		}
		for _, q := range []string{"limit=101", "limit=0", "page=0"} {
			e.call(t, e.admin, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records?"+q, nil).want(t, q, http.StatusUnprocessableEntity)
		}
		labeled := e.list(t, e.owner, url.Values{"label": {"疑似广告"}})
		if len(labeled.Items) == 0 {
			t.Fatal("no records with label")
		}
		for _, it := range labeled.Items {
			if !slices.Contains(it.Labels, "疑似广告") {
				t.Fatalf("label filter returned %+v", it)
			}
		}
		if labeled.Total != len(labeled.Items) {
			t.Fatalf("label total %d, items %d", labeled.Total, len(labeled.Items))
		}
		byBP := e.list(t, e.owner, url.Values{"blueprint_id": {gcIDs(bp)}})
		for _, it := range byBP.Items {
			if it.BlueprintID != bp {
				t.Fatalf("blueprint filter returned %+v", it)
			}
		}
		if len(byBP.Items) == 0 || len(e.list(t, e.owner, url.Values{"event": {"member_join"}}).Items) != 0 {
			t.Fatal("blueprint or event filter")
		}
		future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		if len(e.list(t, e.owner, url.Values{"since": {future}}).Items) != 0 || len(e.list(t, e.owner, url.Values{"until": {future}}).Items) != all {
			t.Fatal("time filter")
		}
		e.call(t, e.plain, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records", nil).want(t, "unrelated list", http.StatusNotFound)
		e.call(t, e.plain, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records/"+gcIDs(labeled.Items[0].ID), nil).want(t, "unrelated detail", http.StatusNotFound)
		e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records/999999", nil).want(t, "missing record", http.StatusNotFound)
	})
}

func TestPipelineQueuedChanges(t *testing.T) {
	const chat = int64(-1004802)
	e := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.Configure = func(c *config.Config) {
			c.Groups.AdminSweepInterval = time.Hour
			c.Log.Level = "debug"
			c.App.Roles = []string{"http", "bot"}
		}
	})
	e.only(t, e.jevChain("queued", plSource(false, true, true)))

	t.Run("worker 不在时任务等着，AS15 排队期间停用不执行", func(t *testing.T) {
		e.push(models.Message{Text: "while away"})
		eventually(t, "staged task", func() bool { return len(e.taskKeys(t)) == 1 })
		other, _ := e.only(t, e.jevChain("queued-2", plSource(false, true, true)))
		e.push(models.Message{Text: "second while away"})
		eventually(t, "two staged tasks", func() bool { return len(e.taskKeys(t)) == 2 })
		e.save(t, other, 2, e.jevChain("queued-2-v3", plSource(false, true, true)))

		e.StartRoles(t, "worker")
		rs := e.WaitRecords(t, e.gid, 2, plWait)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != 2 {
			t.Fatalf("%d records, want 2", n)
		}
		for _, r := range rs {
			if d := e.detail(t, e.owner, r.ID); d.BlueprintID != other || d.Version != 3 {
				t.Fatalf("record ran blueprint %d v%d, want %d v3", d.BlueprintID, d.Version, other)
			}
		}
	})
}

func TestPipelineAfterMigration(t *testing.T) {
	const (
		oldChat = int64(-4803)
		newChat = int64(-1004803)
	)
	e := plStart(t, oldChat, models.ChatTypeGroup, nil)
	e.only(t, e.jevChain("mig", plSource(false, true, true)))
	e.push(models.Message{Text: "before migration"})
	before := e.WaitRecords(t, e.gid, 1, plWait)
	if d := e.detail(t, e.owner, before[0].ID); d.Summary.Link != nil {
		t.Fatalf("AS18 basic group record has a link: %s", *d.Summary.Link)
	}

	e.TG.Migrate(oldChat, newChat, false)
	eventually(t, "migrated chat id", func() bool {
		g := dbGroupByID(t, e, e.gid)
		return g != nil && g.ChatID == newChat
	})
	e.chat = newChat
	e.push(models.Message{Text: "after migration"})
	rs := e.WaitRecords(t, e.gid, 2, plWait)
	if rs[0].ID != before[0].ID || rs[1].GroupID != e.gid {
		t.Fatalf("records after migration: %+v", rs)
	}
	if d := e.detail(t, e.owner, before[0].ID); d.ID != before[0].ID {
		t.Fatal("record before migration not readable")
	}
}

func dbGroupByID(t *testing.T, e *plEnv, id int64) *store.Group {
	t.Helper()
	var g store.Group
	if err := e.DB.Where("id = ?", id).Take(&g).Error; err != nil {
		return nil
	}
	return &g
}

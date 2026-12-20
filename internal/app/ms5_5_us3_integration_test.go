//go:build integration

package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

const m55PCChannel = int64(-1009001)

var m55PCOn = map[string]bool{"personal_channel": true}

// m55PCUser gives uid a personal channel with 3 subscribers, a description and one post.
func m55PCUser(e *plEnv, uid, ch int64) {
	e.TG.SetUserBio(uid, "hi")
	e.TG.SetPersonalChat(uid, models.Chat{ID: ch, Type: models.ChatTypeChannel, Title: "小频道", Username: "tiny"})
	e.TG.SetMemberCount(ch, 3)
	e.TG.SetChatDescription(ch, "频道介绍")
	e.TG.SetPersonalPosts(uid, []models.Message{{ID: 5, Date: 1700000000, Chat: models.Chat{ID: ch, Type: models.ChatTypeChannel}, Text: "最新一帖"}})
}

func m55PCStart(t *testing.T, chat int64, set map[string]bool) (*plEnv, *m55Seen) {
	t.Helper()
	e, seen := m55Start(t, chat, nil)
	if set == nil {
		set = m55PCOn
	}
	m55Grants(t, e, e.root, set).want(t, "setGrantDefaults", http.StatusOK)
	m55PCUser(e, plMemberID, m55PCChannel)
	return e, seen
}

func m55PCBranch(src map[string]any, v, expr string) map[string]any {
	return graph2([]any{src, msCondNode("c1", "c1", expr), msRecord("r1", v)},
		[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "r1", "in"), msLink("x3", "src", v, "c1", "src."+v)})
}

func m55PostCalls(e *plEnv) int { return len(e.TG.Calls("getUserPersonalChatMessages")) }

// m55PCPort runs one message through a debug-mode blueprint and returns the condition's port.
func m55PCPort(t *testing.T, e *plEnv, id int64, n int, m models.Message) string {
	t.Helper()
	e.push(m)
	tr := e.msLastTrace(t, id, n)
	for _, s := range tr.Steps {
		if s.Kind == "condition" {
			if s.Port == nil {
				t.Fatalf("condition failed %+v", s)
			}
			return *s.Port
		}
	}
	t.Fatalf("no condition step %+v", tr.Steps)
	return ""
}

const m55PCExpr = `src.sender.personal_channel != nil and src.sender.personal_channel.subscribers < 10`

func m55US3(t *testing.T) {
	t.Run("US3/material", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005571, nil)
		e.only(t, e.jevChain("u3", m55Source("message", m55PCOn)))
		e.push(models.Message{Text: "hello"})
		tr := e.latest(t, 1).Trace
		mat := m55Mat(t, tr)
		want := `"personal_channel":{"title":"小频道","username":"tiny","subscribers":3,"description":"频道介绍","latest_post":{"date":"2023-11-14T22:13:20Z","text":"最新一帖"}}`
		if !strings.Contains(mat, want) || strings.Contains(mat, `"bio"`) {
			t.Fatalf("material %s", mat)
		}
		if u, ok := m55Use(tr, "personal_channel", "31:-1009001"); !ok || u.Status != records.StatusOK {
			t.Fatalf("profiles %+v", tr.Profiles)
		}
		if m55Enrichment(t, tr).PersonalChannel != records.EnrichmentOn {
			t.Fatalf("enrichment %+v", tr.Enrichment)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/condition", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005572, nil)
		e.TG.SetUserBio(32, "plain")
		id, _ := e.only(t, m55PCBranch(m55Source("message", m55PCOn), "sender", m55PCExpr))
		e.debug(t, id, true)
		if p := m55PCPort(t, e, id, 1, models.Message{Text: "a"}); p != "yes" || e.decisions() != 0 {
			t.Fatalf("port %s decisions %d", p, e.decisions())
		}
		if p := m55PCPort(t, e, id, 2, models.Message{Text: "b", From: plFrom(32, "Bob")}); p != "no" {
			t.Fatalf("no channel port %s", p)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/maybe_nil", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005573, nil)
		g := m55PCBranch(m55Source("message", m55PCOn), "sender", `src.sender.personal_channel.subscribers < 10`)
		ws := m55Check(t, e, g)
		if !m55Has(ws, "expr_maybe_nil", "nodes/c1/config/expr", "src.sender.personal_channel") {
			t.Fatalf("warnings %+v", ws)
		}
		e.only(t, g)
		m55NoToken(t, e, seen)
	})

	for _, tc := range []struct {
		name string
		prep func(t *testing.T, e *plEnv, id int64)
		on   bool
		uid  int64
	}{
		{"off", nil, false, plMemberID},
		{"not_granted", func(t *testing.T, e *plEnv, _ int64) {
			m55Grants(t, e, e.root, map[string]bool{}).want(t, "setGrantDefaults", http.StatusOK)
		}, true, plMemberID},
		{"no_channel", func(t *testing.T, e *plEnv, _ int64) { e.TG.SetUserBio(32, "plain") }, true, 32},
		{"failed", func(t *testing.T, e *plEnv, _ int64) {
			e.TG.FailNext("getUserPersonalChatMessages", plMemberID, 10, http.StatusInternalServerError, 0)
			e.TG.FailNext("getChatMemberCount", m55PCChannel, 10, http.StatusInternalServerError, 0)
			e.TG.FailNext("getChat", m55PCChannel, 10, http.StatusInternalServerError, 0)
		}, true, plMemberID},
	} {
		t.Run("US3/nil_"+tc.name, func(t *testing.T) {
			e, seen := m55PCStart(t, -1005574, nil)
			id, _ := e.only(t, m55PCBranch(m55Source("message", map[string]bool{"personal_channel": tc.on}), "sender", `src.sender.personal_channel == nil`))
			e.debug(t, id, true)
			if tc.prep != nil {
				tc.prep(t, e, id)
			}
			if p := m55PCPort(t, e, id, 1, models.Message{Text: "x", From: plFrom(tc.uid, "U")}); p != "yes" {
				t.Fatalf("port %s", p)
			}
			m55NoToken(t, e, seen)
		})
	}

	t.Run("US3/not_read", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005575, nil)
		d := plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容")
		d["config"].(map[string]any)["blocks"] = []string{"message"}
		e.only(t, plGraph(m55Source("message", m55PCOn), d, plRecord("u3")))
		e.push(models.Message{Text: "hello"})
		tr := e.latest(t, 1).Trace
		if n := m55PostCalls(e); n != 0 || strings.Contains(m55Mat(t, tr), "personal_channel") {
			t.Fatalf("posts %d material %s", n, m55Mat(t, tr))
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/once_per_task", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005576, nil)
		e.msEnableOnly(t, m55PCBranch(m55Source("message", m55PCOn), "sender", m55PCExpr), e.jevChain("u3", m55Source("message", m55PCOn)))
		e.push(models.Message{Text: "hello"})
		rs := e.WaitRecords(t, e.gid, 2, plWait)
		if n := m55PostCalls(e); n != 1 {
			t.Fatalf("posts %d", n)
		}
		task := 0
		for _, r := range rs {
			tr := e.detail(t, e.owner, r.ID).Trace
			if u, ok := m55Use(tr, "personal_channel", "31:-1009001"); ok && u.Source == records.SourceTask {
				task++
			}
		}
		if task != 1 {
			t.Fatalf("task sources %d", task)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/channel_identity", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005577, nil)
		id, _ := e.only(t, m55PCBranch(m55Source("message", m55PCOn), "sender", `src.sender.personal_channel == nil`))
		e.debug(t, id, true)
		m := models.Message{Text: "x", SenderChat: &models.Chat{ID: -1009555, Type: models.ChatTypeChannel, Title: "C"}}
		if p := m55PCPort(t, e, id, 1, m); p != "yes" || m55PostCalls(e) != 0 {
			t.Fatalf("port %s posts %d", p, m55PostCalls(e))
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/scope", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005578, nil)
		g := m55PCBranch(m55Source("message", m55PCOn), "sender", m55PCExpr)
		r := e.call(t, e.owner, http.MethodPost, "/api/groups/"+gcIDs(e.gid)+"/blueprint-check", map[string]any{"graph": g})
		r.want(t, "checkBlueprintGraph", http.StatusOK)
		type shape struct {
			Kind     string           `json:"kind"`
			Fields   map[string]shape `json:"fields"`
			Nullable bool             `json:"nullable"`
		}
		var out struct {
			Scope map[string]shape `json:"scope"`
		}
		mustJSON(t, r.body, &out)
		pc := out.Scope["src"].Fields["sender"].Fields["personal_channel"]
		if pc.Kind != "struct" || !pc.Nullable || len(pc.Fields) != 5 {
			t.Fatalf("personal_channel %+v (%s)", pc, r.body)
		}
		for _, f := range []string{"id", "title", "username", "subscribers", "description"} {
			if _, ok := pc.Fields[f]; !ok {
				t.Fatalf("no %s in %+v", f, pc)
			}
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/images", func(t *testing.T) {
		e, seen := m55PCStart(t, -1005579, map[string]bool{"personal_channel": true, "images": true})
		m55AllowImages(t, e, e.jev)
		e.TG.SetChatAvatar(m55PCChannel, "cav", "cav-u")
		e.TG.AddFile("cav", "cav-u", m55PNG(t, 640, 640))
		e.TG.AddFile("post", "post-u", m55PNG(t, 800, 600))
		e.TG.SetPersonalPosts(plMemberID, []models.Message{{ID: 6, Date: 1700000000, Chat: models.Chat{ID: m55PCChannel, Type: models.ChatTypeChannel},
			Caption: "带图", Photo: []models.PhotoSize{{FileID: "post", FileUniqueID: "post-u", Width: 800, Height: 600}}}})
		e.only(t, e.jevChain("u3", m55Source("message", map[string]bool{"personal_channel": true, "images": true})))
		e.push(models.Message{Text: "hello"})
		tr := e.latest(t, 1).Trace
		if n := len(fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)); n != 2 {
			t.Fatalf("images %d", n)
		}
		for _, k := range []string{"channel_avatar", "channel_post"} {
			if it, ok := m55Entry(tr, k); !ok || it.Owner != "sender" || it.Status != "ok" {
				t.Fatalf("%s %+v", k, tr.Images)
			}
		}
		mat := m55Mat(t, tr)
		if !strings.Contains(mat, `"text":"带图","image":"img_`) || !strings.Contains(mat, `"avatar":"img_`) {
			t.Fatalf("material %s", mat)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US3/member_join", func(t *testing.T) {
		const chat = int64(-1005580)
		e, seen := m55PCStart(t, chat, nil)
		e.TG.SetBotAdmin(chat, true)
		m55PCUser(e, 201, -1009201)
		src := m55Source("member_join", m55PCOn)
		d := plJevDecision("d1", "广告号", e.jev, e.jevPreset, "是否像广告号")
		d["config"].(map[string]any)["blocks"] = []string{"member", "join"}
		g := graph2([]any{src, msCondNode("c1", "c1", `src.member.personal_channel != nil and src.member.personal_channel.subscribers == 3`), d, msRecord("r1", "j")},
			[]any{edge("x1", "src", "c1"), msLink("x2", "c1", "yes", "d1", "in"), edge("x3", "d1", "r1"), msLink("x4", "src", "member", "c1", "src.member")})
		e.msEnableJoin(t, g)
		e.TG.JoinMember(chat, 201, faketg.JoinOptions{})
		tr := e.latest(t, 1).Trace
		var mat struct {
			Member struct {
				PersonalChannel json.RawMessage `json:"personal_channel"`
			} `json:"member"`
		}
		mustJSON(t, []byte(m55Mat(t, tr)), &mat)
		if !strings.Contains(string(mat.Member.PersonalChannel), `"title":"小频道"`) {
			t.Fatalf("material %s", m55Mat(t, tr))
		}
		m55NoToken(t, e, seen)
	})
}

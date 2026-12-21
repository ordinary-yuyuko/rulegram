//go:build integration

package app_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func mjSource(exclude bool) map[string]any {
	return map[string]any{"id": "src", "kind": "event_source", "ref": "src", "name": "消息源", "position": map[string]any{"x": 0, "y": 0},
		"config": map[string]any{"event": "member_join",
			"exclude":        map[string]any{"bots": exclude, "added_by_admins": exclude},
			"sender_profile": true}}
}

func (e *plEnv) joinChain(label string, exclude bool) map[string]any {
	d := plJevDecision("d1", "广告号", e.jev, e.jevPreset, "是否像广告号")
	d["config"].(map[string]any)["blocks"] = []string{"member", "join"}
	return plGraph(mjSource(exclude), d, plRecord(label))
}

func (e *plEnv) create(t *testing.T, g map[string]any) int64 {
	t.Helper()
	e.seq++
	d := e.bpCreate(t, e.owner, "mj"+strconv.Itoa(e.seq))
	e.save(t, d.ID, 1, g)
	e.setEnabled(t, d.ID, true)
	return d.ID
}

func (e *plEnv) joinUpdate(member int64, date int) models.Update {
	u := models.User{ID: member, FirstName: "Rejoin"}
	return models.Update{ChatMember: &models.ChatMemberUpdated{
		Chat:          models.Chat{ID: e.chat, Type: models.ChatTypeSupergroup, Title: "GC " + strconv.FormatInt(-e.chat, 10)},
		From:          u,
		Date:          date,
		OldChatMember: models.ChatMember{Type: models.ChatMemberTypeLeft, Left: &models.ChatMemberLeft{User: &u}},
		NewChatMember: models.ChatMember{Type: models.ChatMemberTypeMember, Member: &models.ChatMemberMember{User: &u}},
	}}
}

func joinMaterial(t *testing.T, d plDetailJSON) map[string]map[string]any {
	t.Helper()
	if len(d.Trace.Steps) < 2 || d.Trace.Steps[1].Decision == nil {
		t.Fatalf("steps %v", stepKinds(d.Trace))
	}
	var mat map[string]map[string]any
	mustJSON(t, d.Trace.Steps[1].Decision.Material, &mat)
	return mat
}

func TestMemberJoin(t *testing.T) {
	const chat = int64(-1004901)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.TG.SetBotAdmin(chat, true)
	bp := e.create(t, e.joinChain("入群", true))
	e.active = []int64{bp}

	t.Run("AS1-2 材料和四种入群方式", func(t *testing.T) {
		e.TG.SetUserBio(201, "buy followers")
		e.TG.SetUserKind(chat, 201, false, true)
		e.TG.JoinMember(chat, 201, faketg.JoinOptions{})
		d := e.latest(t, 1)
		if d.Event != "member_join" || d.BlueprintID != bp || !slices.Equal(d.Labels, []string{"入群"}) || d.Summary.Subject == nil {
			t.Fatalf("record: %+v", d.plRecordJSON)
		}
		if d.Trace.Snapshot.Join == nil || d.Trace.Snapshot.Join.Member.ID != 201 {
			t.Fatalf("snapshot: %+v", d.Trace.Snapshot)
		}
		if f := d.Trace.Facts; f.MemberIsBot == nil || *f.MemberIsBot || f.AddedByAdmin == nil || *f.AddedByAdmin || f.SenderIsAdmin != nil || f.SenderIsBot != nil || f.AutomaticForward != nil {
			t.Fatalf("facts: %+v", f)
		}
		mat := joinMaterial(t, d)
		m := mat["member"]
		if len(mat) != 2 || m == nil || m["name"] == nil || m["is_bot"] != false || m["is_premium"] != true || m["bio"] != "buy followers" || mat["join"]["method"] != "self" {
			t.Fatalf("material: %s", d.Trace.Steps[1].Decision.Material)
		}
		if _, ok := m["username"]; !ok {
			t.Fatalf("member without username field: %v", m)
		}

		e.TG.JoinMember(chat, 202, faketg.JoinOptions{InviteLink: &models.ChatInviteLink{InviteLink: "https://t.me/+x", Name: "春季活动", Creator: models.User{ID: groupOwnerID, FirstName: "Owner"}}})
		if j := joinMaterial(t, e.latest(t, 2))["join"]; j["method"] != "invite_link" || j["invite_link_name"] != "春季活动" {
			t.Fatalf("invite link: %v", j)
		}
		e.TG.JoinMember(chat, 203, faketg.JoinOptions{ViaJoinRequest: true, By: groupAdminID})
		if j := joinMaterial(t, e.latest(t, 3))["join"]; j["method"] != "join_request" || j["added_by"] != nil {
			t.Fatalf("approved request: %v", j)
		}
		e.TG.AddMemberSilently(chat, 31, models.ChatMemberTypeMember)
		e.TG.JoinMember(chat, 204, faketg.JoinOptions{By: 31})
		j := joinMaterial(t, e.latest(t, 4))["join"]
		by, _ := j["added_by"].(map[string]any)
		if j["method"] != "added" || by == nil {
			t.Fatalf("added: %v", j)
		}
		if _, ok := by["username"]; !ok || by["name"] == nil {
			t.Fatalf("added_by: %v", by)
		}
	})

	t.Run("AS3 被提升、被限制、离群不算入群", func(t *testing.T) {
		n := e.recordCount(t)
		e.TG.SetMemberStatus(chat, 201, models.ChatMemberTypeAdministrator)
		e.TG.SetMemberStatus(chat, 202, models.ChatMemberTypeRestricted)
		e.TG.SetMemberStatus(chat, 203, models.ChatMemberTypeLeft)
		e.TG.JoinMember(chat, 205, faketg.JoinOptions{})
		e.WaitRecords(t, e.gid, n+1, plWait)
		e.WaitIdle(t)
		rs := e.WaitRecords(t, e.gid, n+1, plWait)
		if e.recordCount(t) != n+1 || e.detail(t, e.owner, rs[len(rs)-1].ID).Trace.Snapshot.Join.Member.ID != 205 {
			t.Fatalf("records %d, want %d", e.recordCount(t), n+1)
		}
	})

	t.Run("AS4 排除开关", func(t *testing.T) {
		n, calls := e.recordCount(t), e.decisions()
		before := strings.Count(e.log.String(), `"reason":"excluded"`)
		e.TG.SetUserKind(chat, 210, true, false)
		e.TG.JoinMember(chat, 210, faketg.JoinOptions{By: groupAdminID})
		e.TG.JoinMember(chat, 211, faketg.JoinOptions{By: groupAdminID})
		e.TG.JoinMember(chat, 212, faketg.JoinOptions{By: groupOwnerID})
		e.waitLog(t, `"reason":"excluded"`, before+3)
		e.TG.JoinMember(chat, 213, faketg.JoinOptions{ViaJoinRequest: true, By: groupAdminID})
		e.WaitRecords(t, e.gid, n+1, plWait)
		e.WaitIdle(t)
		if e.recordCount(t) != n+1 || e.decisions() != calls+1 {
			t.Fatalf("records %d decisions %d", e.recordCount(t)-n, e.decisions()-calls)
		}

		e.save(t, bp, 2, e.joinChain("入群", false))
		e.TG.SetUserKind(chat, 214, true, false)
		e.TG.JoinMember(chat, 214, faketg.JoinOptions{})
		e.TG.JoinMember(chat, 215, faketg.JoinOptions{By: groupAdminID})
		rs := e.WaitRecords(t, e.gid, n+3, plWait)
		got := []int64{}
		for _, r := range rs[len(rs)-2:] {
			got = append(got, e.detail(t, e.owner, r.ID).Trace.Snapshot.Join.Member.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, []int64{214, 215}) {
			t.Fatalf("joins with exclusions off: %v", got)
		}
	})

	t.Run("AS5 离群再加入算新的一次，重复投递只执行一次", func(t *testing.T) {
		n := e.recordCount(t)
		at := int(time.Now().Unix())
		e.TG.PushUpdateTwice(e.joinUpdate(220, at))
		e.waitLog(t, `"reason":"duplicate"`, 1)
		e.WaitRecords(t, e.gid, n+1, plWait)
		e.TG.PushUpdateTwice(e.joinUpdate(220, at+10))
		e.waitLog(t, `"reason":"duplicate"`, 2)
		e.WaitRecords(t, e.gid, n+2, plWait)
		e.WaitIdle(t)
		if e.recordCount(t) != n+2 {
			t.Fatalf("records %d, want %d", e.recordCount(t), n+2)
		}
	})

	t.Run("AS6 两种事件的蓝图各接各的", func(t *testing.T) {
		msgBP := e.create(t, e.jevChain("消息", plSource(false, true, true)))
		n := e.recordCount(t)
		e.TG.JoinMember(chat, 230, faketg.JoinOptions{})
		d := e.latest(t, n+1)
		e.WaitIdle(t)
		if d.BlueprintID != bp || e.recordCount(t) != n+1 {
			t.Fatalf("join ran %d, records %d", d.BlueprintID, e.recordCount(t)-n)
		}
		e.push(models.Message{Text: "hello"})
		d = e.latest(t, n+2)
		e.WaitIdle(t)
		if d.BlueprintID != msgBP || d.Event != "message" || e.recordCount(t) != n+2 {
			t.Fatalf("message ran %d, records %d", d.BlueprintID, e.recordCount(t)-n)
		}
	})

	t.Run("AS8 改成成员入群而勾着当前消息时保存被拒绝", func(t *testing.T) {
		d := e.bpCreate(t, e.owner, "mismatch")
		e.save(t, d.ID, 1, e.jevChain("m", plSource(false, true, true)))
		g := e.jevChain("m", mjSource(true))
		g["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)["blocks"] = []string{"message"}
		e.bpSave(t, e.owner, d.ID, 2, g).wantGraphError(t, "mismatch", "nodes/d1/config/blocks/0", "material_mismatch")
	})
}

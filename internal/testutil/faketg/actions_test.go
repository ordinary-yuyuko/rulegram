package faketg

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

const (
	sg   = int64(-1001)
	bg   = int64(-2001)
	user = int64(7)
)

func actSetup(t *testing.T, chatID int64, typ models.ChatType) *Server {
	s := setup(t, chatID, typ)
	s.SetBotAdminSilently(chatID, true)
	s.AddMemberSilently(chatID, user, models.ChatMemberTypeMember)
	return s
}

func wantErr(t *testing.T, code int, r apiResp, wantCode int, desc string) {
	t.Helper()
	if r.OK || code != wantCode || r.Description != desc {
		t.Errorf("got %d %q, want %d %q", code, r.Description, wantCode, desc)
	}
}

func mustOK(t *testing.T, s *Server, method string, kv ...string) {
	t.Helper()
	code, r := call(t, s, method, kv...)
	if !r.OK || code != http.StatusOK {
		t.Errorf("got %d %q", code, r.Description)
	}
}

func status(t *testing.T, s *Server, chatID, uid int64) models.ChatMemberType {
	t.Helper()
	g, _ := s.Group(chatID)
	return g.member(uid).Status
}

func TestRemoveThenRejoin(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	mustOK(t, s, "unbanChatMember", "chat_id", id(sg), "user_id", id(user))
	if st := status(t, s, sg, user); st != models.ChatMemberTypeLeft {
		t.Fatalf("status = %s", st)
	}
	s.JoinMember(sg, user, JoinOptions{})
	if st := status(t, s, sg, user); st != models.ChatMemberTypeMember {
		t.Errorf("rejoin status = %s", st)
	}
}

func TestBanBlocksRejoin(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	mustOK(t, s, "banChatMember", "chat_id", id(sg), "user_id", id(user))
	s.JoinMember(sg, user, JoinOptions{})
	if st := status(t, s, sg, user); st != models.ChatMemberTypeBanned {
		t.Errorf("status = %s", st)
	}
}

func TestBasicGroupBanIsRemove(t *testing.T) {
	s := actSetup(t, bg, models.ChatTypeGroup)
	mustOK(t, s, "banChatMember", "chat_id", id(bg), "user_id", id(user))
	s.JoinMember(bg, user, JoinOptions{})
	if st := status(t, s, bg, user); st != models.ChatMemberTypeMember {
		t.Errorf("status = %s", st)
	}
}

func TestMuteRecordsUntil(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	until := time.Now().Add(time.Hour).Unix()
	mustOK(t, s, "restrictChatMember", "chat_id", id(sg), "user_id", id(user), "until_date", id(until), "permissions", `{"can_send_messages":false}`)
	r, ok := s.Restriction(sg, user)
	if !ok || int64(r.UntilDate) != until || r.Permissions != `{"can_send_messages":false}` {
		t.Errorf("restriction = %+v %v", r, ok)
	}
	g, _ := s.Group(sg)
	if m := g.member(user); m.Status != models.ChatMemberTypeRestricted || !m.IsMember {
		t.Errorf("member = %+v", m)
	}
}

func TestBanSenderChatRecorded(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	mustOK(t, s, "banChatSenderChat", "chat_id", id(sg), "sender_chat_id", "-1009")
	if !s.SenderChatBanned(sg, -1009) {
		t.Error("not recorded")
	}
}

func TestMissingRights(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	s.SetBotRights(sg, Rights{})
	s.PushGroupText(sg, user, "x")
	u := drain(t, s)
	msg := u[len(u)-1].Message.ID
	cases := []struct {
		method string
		kv     []string
		desc   string
	}{
		{"deleteMessage", []string{"message_id", id(int64(msg))}, "Bad Request: message can't be deleted"},
		{"banChatMember", []string{"user_id", id(user)}, "Bad Request: not enough rights to restrict/unrestrict chat member"},
		{"unbanChatMember", []string{"user_id", id(user)}, "Bad Request: not enough rights to restrict/unrestrict chat member"},
		{"restrictChatMember", []string{"user_id", id(user)}, "Bad Request: not enough rights to restrict/unrestrict chat member"},
		{"approveChatJoinRequest", []string{"user_id", id(user)}, "Bad Request: not enough rights to manage chat join requests"},
		{"sendMessage", []string{"text", "hi"}, "Bad Request: not enough rights to send text messages to the chat"},
	}
	for _, c := range cases {
		code, r := call(t, s, c.method, append([]string{"chat_id", id(sg)}, c.kv...)...)
		wantErr(t, code, r, http.StatusBadRequest, c.desc)
	}
}

func TestTargetIsAdmin(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	s.AddMemberSilently(sg, 8, models.ChatMemberTypeAdministrator)
	code, r := call(t, s, "banChatMember", "chat_id", id(sg), "user_id", "8")
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: user is an administrator of the chat")
	code, r = call(t, s, "unbanChatMember", "chat_id", id(sg), "user_id", id(owner))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: can't remove chat owner")
	code, r = call(t, s, "restrictChatMember", "chat_id", id(sg), "user_id", id(BotID))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: can't restrict self")
}

func TestBasicGroupUnsupported(t *testing.T) {
	s := actSetup(t, bg, models.ChatTypeGroup)
	code, r := call(t, s, "unbanChatMember", "chat_id", id(bg), "user_id", id(user))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: method is available only in supergroup and channel chats")
	code, r = call(t, s, "banChatSenderChat", "chat_id", id(bg), "sender_chat_id", "-1009")
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: can't ban chats in basic groups")
	code, r = call(t, s, "restrictChatMember", "chat_id", id(bg), "user_id", id(user))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: method is available only in supergroups")
}

func TestDeleteMessages(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	code, r := call(t, s, "deleteMessage", "chat_id", id(sg), "message_id", "999999")
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: message to delete not found")
	s.PushGroupText(sg, user, "x")
	u := drain(t, s)
	msg := id(int64(u[len(u)-1].Message.ID))
	mustOK(t, s, "deleteMessage", "chat_id", id(sg), "message_id", msg)
	code, r = call(t, s, "deleteMessage", "chat_id", id(sg), "message_id", msg)
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: message to delete not found")
	_, sent := call(t, s, "sendMessage", "chat_id", id(sg), "text", "hi")
	var m models.Message
	if err := json.Unmarshal(sent.Result, &m); err != nil {
		t.Fatal(err)
	}
	mustOK(t, s, "deleteMessage", "chat_id", id(sg), "message_id", id(int64(m.ID)))
}

func TestJoinRequests(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	s.PushJoinRequest(sg, models.User{ID: 9, FirstName: "j"}, "bio", nil, 0)
	u := drain(t, s)
	jr := u[len(u)-1].ChatJoinRequest
	if jr == nil || jr.From.ID != 9 || jr.Bio != "bio" || jr.Date == 0 {
		t.Fatalf("update = %+v", u[len(u)-1])
	}
	mustOK(t, s, "approveChatJoinRequest", "chat_id", id(sg), "user_id", "9")
	if st := status(t, s, sg, 9); st != models.ChatMemberTypeMember {
		t.Errorf("status = %s", st)
	}
	code, r := call(t, s, "approveChatJoinRequest", "chat_id", id(sg), "user_id", "9")
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: HIDE_REQUESTER_MISSING")
	s.PushJoinRequest(sg, models.User{ID: 10}, "", nil, 0)
	mustOK(t, s, "declineChatJoinRequest", "chat_id", id(sg), "user_id", "10")
	code, r = call(t, s, "declineChatJoinRequest", "chat_id", id(sg), "user_id", "10")
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: HIDE_REQUESTER_MISSING")
}

func TestDMStates(t *testing.T) {
	s := New(t)
	mustOK(t, s, "sendMessage", "chat_id", "50", "text", "hi")
	for st, desc := range map[DMState]string{
		DMNotStarted:  "Forbidden: bot can't initiate conversation with a user",
		DMBlocked:     "Forbidden: bot was blocked by the user",
		DMDeactivated: "Forbidden: user is deactivated",
	} {
		s.SetDMState(51, st)
		code, r := call(t, s, "sendMessage", "chat_id", "51", "text", "hi")
		wantErr(t, code, r, http.StatusForbidden, desc)
	}
	if n := len(s.Sent(51)); n != 0 {
		t.Errorf("sent = %d", n)
	}
	if got := s.Sent(50); len(got) != 1 || got[0].Text != "hi" {
		t.Errorf("sent = %+v", got)
	}
}

func TestSentRecordsParams(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	mustOK(t, s, "sendMessage", "chat_id", id(sg), "text", "hi x",
		"entities", `[{"type":"text_mention","offset":3,"length":1,"user":{"id":7}}]`,
		"reply_parameters", `{"message_id":5,"allow_sending_without_reply":true}`,
		"link_preview_options", `{"is_disabled":true}`,
		"parse_mode", "HTML")
	got := s.Sent(sg)
	if len(got) != 1 {
		t.Fatalf("sent = %+v", got)
	}
	m := got[0]
	if m.Text != "hi x" || m.ParseMode != "HTML" || len(m.Entities) != 1 || m.Entities[0].User.ID != 7 ||
		m.ReplyParameters == nil || m.ReplyParameters.MessageID != 5 || m.LinkPreview == nil || !*m.LinkPreview.IsDisabled {
		t.Errorf("sent = %+v", m)
	}
	if len(s.WaitFor("sendMessage", 1, time.Second)) != 1 {
		t.Error("call not recorded")
	}
}

func TestFailNextWith(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	s.FailNextWith("banChatMember", sg, 1, http.StatusBadRequest, "Bad Request: something new")
	code, r := call(t, s, "banChatMember", "chat_id", id(sg), "user_id", id(user))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: something new")
	mustOK(t, s, "banChatMember", "chat_id", id(sg), "user_id", id(user))
}

func TestChatUsernameInUpdates(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	s.SetChatUsername(sg, "pubgroup")
	s.PushGroupText(sg, user, "x")
	u := drain(t, s)
	if c := u[len(u)-1].Message.Chat; c.Username != "pubgroup" {
		t.Errorf("chat = %+v", c)
	}
}

func TestPushServiceMessage(t *testing.T) {
	s := actSetup(t, sg, models.ChatTypeSupergroup)
	check := map[string]func(*models.Message) bool{
		ServiceJoin:            func(m *models.Message) bool { return len(m.NewChatMembers) == 1 },
		ServiceLeave:           func(m *models.Message) bool { return m.LeftChatMember != nil },
		ServicePin:             func(m *models.Message) bool { return m.PinnedMessage != nil },
		ServiceChatInfo:        func(m *models.Message) bool { return m.NewChatTitle != "" },
		ServiceVideoChat:       func(m *models.Message) bool { return m.VideoChatStarted != nil },
		ServiceAutoDeleteTimer: func(m *models.Message) bool { return m.MessageAutoDeleteTimerChanged != nil },
	}
	for kind, ok := range check {
		mid := s.PushServiceMessage(sg, kind, user)
		u := drain(t, s)
		m := u[len(u)-1].Message
		if m == nil || m.ID != mid || !ok(m) {
			t.Errorf("%s: %+v", kind, m)
		}
		if !s.HasMessage(sg, mid) {
			t.Errorf("%s: message not recorded", kind)
		}
	}
}

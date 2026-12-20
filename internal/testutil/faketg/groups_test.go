package faketg

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"
)

type apiResp struct {
	OK          bool            `json:"ok"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
	Parameters  struct {
		RetryAfter      int   `json:"retry_after"`
		MigrateToChatID int64 `json:"migrate_to_chat_id"`
	} `json:"parameters"`
}

func call(t *testing.T, s *Server, method string, kv ...string) (int, apiResp) {
	t.Helper()
	form := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		form.Set(kv[i], kv[i+1])
	}
	res, err := http.PostForm(s.URL()+"/bot"+Token+"/"+method, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var r apiResp
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, r
}

func id(v int64) string { return strconv.FormatInt(v, 10) }

func admins(t *testing.T, r apiResp) []models.ChatMember {
	t.Helper()
	var out []models.ChatMember
	if err := json.Unmarshal(r.Result, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func drain(t *testing.T, s *Server) []models.Update {
	t.Helper()
	_, r := call(t, s, "getUpdates", "offset", "0", "timeout", "0")
	var out []models.Update
	if err := json.Unmarshal(r.Result, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) > 0 {
		call(t, s, "getUpdates", "offset", id(out[len(out)-1].ID+1), "timeout", "0")
	}
	return out
}

const owner = int64(42)

func setup(t *testing.T, chatID int64, typ models.ChatType) *Server {
	s := New(t)
	s.NewGroup(chatID, "g", typ)
	s.AddMemberSilently(chatID, owner, models.ChatMemberTypeOwner)
	return s
}

func TestAdministratorsMigratedOldID(t *testing.T) {
	s := setup(t, -1, models.ChatTypeGroup)
	s.AddBotSilently(-1, owner)
	s.MigrateSilently(-1, -1001)
	code, r := call(t, s, "getChatAdministrators", "chat_id", "-1")
	if code != 400 || r.Parameters.MigrateToChatID != -1001 {
		t.Fatalf("got %d %+v", code, r)
	}
	code, r = call(t, s, "getChatAdministrators", "chat_id", "-1001")
	if code != 200 || len(admins(t, r)) != 1 {
		t.Fatalf("new id: %d %s", code, r.Result)
	}
}

func TestMigratedOldIDNotReportedByReadRequests(t *testing.T) {
	s := setup(t, -1, models.ChatTypeGroup)
	s.AddBotSilently(-1, owner)
	s.MigrateSilently(-1, -1001)
	for _, m := range []string{"getChat", "getChatMember", "leaveChat"} {
		code, r := call(t, s, m, "chat_id", "-1", "user_id", id(BotID))
		if code != 200 || r.Parameters.MigrateToChatID != 0 {
			t.Fatalf("%s: %d %+v", m, code, r)
		}
	}
}

func TestAdministratorsBotGoneFromGroup(t *testing.T) {
	for _, st := range []models.ChatMemberType{models.ChatMemberTypeBanned, models.ChatMemberTypeLeft} {
		s := setup(t, -1, models.ChatTypeGroup)
		s.AddBotSilently(-1, owner)
		s.SetMemberStatusSilently(-1, BotID, st)
		if code, _ := call(t, s, "getChatAdministrators", "chat_id", "-1"); code != 403 {
			t.Fatalf("%s: %d", st, code)
		}
	}
}

func TestAdministratorsSupergroupBanned(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.SetPublic(-100, true)
	s.KickBotSilently(-100, owner)
	if code, _ := call(t, s, "getChatAdministrators", "chat_id", "-100"); code != 403 {
		t.Fatal(code)
	}
}

func TestAdministratorsPrivateSupergroupNotMember(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	if code, _ := call(t, s, "getChatAdministrators", "chat_id", "-100"); code != 403 {
		t.Fatal(code)
	}
}

func TestAdministratorsPublicSupergroupNotMember(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.SetPublic(-100, true)
	s.AddMemberSilently(-100, 7, models.ChatMemberTypeAdministrator)
	s.AddMemberSilently(-100, 8, models.ChatMemberTypeMember)
	code, r := call(t, s, "getChatAdministrators", "chat_id", "-100")
	list := admins(t, r)
	if code != 200 || len(list) != 2 {
		t.Fatalf("%d %s", code, r.Result)
	}
	for _, m := range list {
		if m.Owner != nil && m.Owner.User.ID == BotID || m.Administrator != nil && m.Administrator.User.ID == BotID {
			t.Fatal("bot in list")
		}
	}
}

func TestAdministratorsIncludesBotWhenAdmin(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBotSilently(-100, owner)
	s.SetBotAdminSilently(-100, true)
	_, r := call(t, s, "getChatAdministrators", "chat_id", "-100")
	list := admins(t, r)
	if len(list) != 2 || list[1].Administrator == nil || list[1].Administrator.User.ID != BotID {
		t.Fatalf("%s", r.Result)
	}
}

func TestGetChatMemberSelf(t *testing.T) {
	cases := []struct {
		typ    models.ChatType
		public bool
		status models.ChatMemberType
		code   int
	}{
		{models.ChatTypeGroup, false, models.ChatMemberTypeLeft, 200},
		{models.ChatTypeGroup, false, models.ChatMemberTypeBanned, 200},
		{models.ChatTypeSupergroup, true, models.ChatMemberTypeBanned, 200},
		{models.ChatTypeSupergroup, true, models.ChatMemberTypeRestricted, 200},
		{models.ChatTypeSupergroup, false, models.ChatMemberTypeLeft, 403},
	}
	for _, c := range cases {
		s := setup(t, -100, c.typ)
		s.SetPublic(-100, c.public)
		s.SetMemberStatusSilently(-100, BotID, c.status)
		code, r := call(t, s, "getChatMember", "chat_id", "-100", "user_id", id(BotID))
		if code != c.code {
			t.Fatalf("%+v: %d", c, code)
		}
		if code != 200 {
			continue
		}
		var m models.ChatMember
		if err := json.Unmarshal(r.Result, &m); err != nil {
			t.Fatal(err)
		}
		if m.Type != c.status || (m.Restricted != nil && m.Restricted.IsMember) {
			t.Fatalf("%+v: %s", c, r.Result)
		}
	}
}

func TestUnknownChat(t *testing.T) {
	s := New(t)
	for _, m := range []string{"getChatAdministrators", "getChatMember", "getChat", "leaveChat"} {
		code, r := call(t, s, m, "chat_id", "-5", "user_id", id(BotID))
		if code != 400 || r.Description != "Bad Request: chat not found" {
			t.Fatalf("%s: %d %q", m, code, r.Description)
		}
	}
}

func TestGetChat(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBotSilently(-100, owner)
	code, r := call(t, s, "getChat", "chat_id", "-100")
	var c models.ChatFullInfo
	_ = json.Unmarshal(r.Result, &c)
	if code != 200 || c.Title != "g" || c.Type != models.ChatTypeSupergroup {
		t.Fatalf("%d %s", code, r.Result)
	}
}

func TestLeaveChat(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBotSilently(-100, owner)
	if code, _ := call(t, s, "leaveChat", "chat_id", "-100"); code != 200 {
		t.Fatal(code)
	}
	g, _ := s.Group(-100)
	if g.Bot.Status != models.ChatMemberTypeLeft {
		t.Fatal(g.Bot.Status)
	}
	ups := drain(t, s)
	if len(ups) != 1 || ups[0].MyChatMember == nil || ups[0].MyChatMember.From.ID != BotID || ups[0].MyChatMember.NewChatMember.Type != models.ChatMemberTypeLeft {
		t.Fatalf("%+v", ups)
	}
	if code, _ := call(t, s, "leaveChat", "chat_id", "-100"); code != 403 {
		t.Fatal(code)
	}
}

func TestSendMessage(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	if code, _ := call(t, s, "sendMessage", "chat_id", "-100", "text", "x"); code != 403 {
		t.Fatal(code)
	}
	s.AddBotSilently(-100, owner)
	code, r := call(t, s, "sendMessage", "chat_id", "-100", "text", "x")
	var m models.Message
	_ = json.Unmarshal(r.Result, &m)
	if code != 200 || m.Chat.Type != models.ChatTypeSupergroup || m.ID != s.Calls("sendMessage")[1].MessageID {
		t.Fatalf("%d %s", code, r.Result)
	}
	code, r = call(t, s, "sendMessage", "chat_id", "77", "text", "x")
	_ = json.Unmarshal(r.Result, &m)
	if code != 200 || m.Chat.Type != models.ChatTypePrivate {
		t.Fatalf("private: %d %s", code, r.Result)
	}
}

func TestFailNext(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBotSilently(-100, owner)
	s.FailNext("getChat", -100, 2, 429, 3)
	for range 2 {
		code, r := call(t, s, "getChat", "chat_id", "-100")
		if code != 429 || r.Parameters.RetryAfter != 3 {
			t.Fatalf("%d %+v", code, r)
		}
	}
	if code, _ := call(t, s, "getChat", "chat_id", "-100"); code != 200 {
		t.Fatal(code)
	}
	s.FailNext("getChatAdministrators", -100, 1, 500, 0)
	s.FailNext("leaveChat", 0, 1, 403, 0)
	if code, _ := call(t, s, "getChatAdministrators", "chat_id", "-100"); code != 500 {
		t.Fatal(code)
	}
	if code, _ := call(t, s, "leaveChat", "chat_id", "-100"); code != 403 {
		t.Fatal(code)
	}
}

func TestBotLifecycleUpdates(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBot(-100, owner)
	s.SetMemberStatus(-100, 9, models.ChatMemberTypeMember)
	s.SetBotAdmin(-100, true)
	s.AddMember(-100, 10, models.ChatMemberTypeMember)
	s.KickBot(-100, owner)
	ups := drain(t, s)
	if len(ups) != 4 {
		t.Fatalf("got %d updates", len(ups))
	}
	if u := ups[0].MyChatMember; u == nil || u.From.ID != owner || u.OldChatMember.Type != models.ChatMemberTypeLeft || u.NewChatMember.Type != models.ChatMemberTypeMember {
		t.Fatalf("add: %+v", ups[0])
	}
	if u := ups[1].MyChatMember; u == nil || u.NewChatMember.Type != models.ChatMemberTypeAdministrator {
		t.Fatalf("admin: %+v", ups[1])
	}
	if u := ups[2].ChatMember; u == nil || u.NewChatMember.Member.User.ID != 10 {
		t.Fatalf("member: %+v", ups[2])
	}
	if u := ups[3].MyChatMember; u == nil || u.NewChatMember.Type != models.ChatMemberTypeBanned {
		t.Fatalf("kick: %+v", ups[3])
	}
}

func TestRenameAndText(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.Rename(-100, "new")
	s.RenameSilently(-100, "newer")
	s.PushGroupText(-100, 9, "hi")
	ups := drain(t, s)
	if len(ups) != 2 || ups[0].Message.NewChatTitle != "new" || ups[1].Message.Text != "hi" || ups[1].Message.Chat.Title != "newer" || ups[1].Message.From.ID != 9 {
		t.Fatalf("%+v", ups)
	}
}

func TestMigrateOrder(t *testing.T) {
	for _, newFirst := range []bool{false, true} {
		s := setup(t, -1, models.ChatTypeGroup)
		s.Migrate(-1, -1001, newFirst)
		ups := drain(t, s)
		if len(ups) != 2 {
			t.Fatal(len(ups))
		}
		oldMsg, newMsg := ups[0].Message, ups[1].Message
		if newFirst {
			oldMsg, newMsg = newMsg, oldMsg
		}
		if oldMsg.Chat.ID != -1 || oldMsg.MigrateToChatID != -1001 || newMsg.Chat.ID != -1001 || newMsg.MigrateFromChatID != -1 || newMsg.Chat.Type != models.ChatTypeSupergroup {
			t.Fatalf("newFirst=%v: %+v %+v", newFirst, oldMsg, newMsg)
		}
	}
}

func TestSilentlyPushesNothing(t *testing.T) {
	s := setup(t, -1, models.ChatTypeGroup)
	s.AddBotSilently(-1, owner)
	s.SetBotAdminSilently(-1, true)
	s.AddMemberSilently(-1, 5, models.ChatMemberTypeMember)
	s.SetMemberStatusSilently(-1, 5, models.ChatMemberTypeAdministrator)
	s.RenameSilently(-1, "x")
	s.MigrateSilently(-1, -1001)
	s.KickBotSilently(-1001, owner)
	if ups := drain(t, s); len(ups) != 0 {
		t.Fatalf("%+v", ups)
	}
	g, _ := s.Group(-1001)
	if g.Bot.Status != models.ChatMemberTypeBanned || g.Members[5].Status != models.ChatMemberTypeAdministrator || g.Title != "x" {
		t.Fatalf("%+v", g)
	}
}

func TestAllowedUpdates(t *testing.T) {
	s := New(t)
	call(t, s, "getUpdates", "timeout", "0", "allowed_updates", `["message","chat_member"]`)
	got := s.AllowedUpdates()
	if len(got) != 2 || got[1] != "chat_member" {
		t.Fatal(got)
	}
}

func TestPushGroupMessageKeepsFields(t *testing.T) {
	s := setup(t, -1001, models.ChatTypeSupergroup)
	s.PushGroupMessage(-1001, models.Message{
		SenderChat:     &models.Chat{ID: -100777, Type: models.ChatTypeChannel},
		Text:           "hi",
		Entities:       []models.MessageEntity{{Type: models.MessageEntityTypeURL, Offset: 0, Length: 2}},
		ReplyToMessage: &models.Message{ID: 5},
	})
	ups := drain(t, s)
	if len(ups) != 1 || ups[0].Message == nil {
		t.Fatalf("updates %+v", ups)
	}
	m := ups[0].Message
	if m.ID == 0 || m.Date == 0 || m.Chat.ID != -1001 || m.Chat.Type != models.ChatTypeSupergroup || m.SenderChat.ID != -100777 || len(m.Entities) != 1 || m.ReplyToMessage.ID != 5 {
		t.Fatalf("message %+v", m)
	}
}

func TestPushGroupEdit(t *testing.T) {
	s := setup(t, -1001, models.ChatTypeSupergroup)
	s.PushGroupEdit(-1001, models.Message{ID: 9, Text: "x"}, 1234)
	ups := drain(t, s)
	if len(ups) != 1 || ups[0].EditedMessage == nil || ups[0].Message != nil {
		t.Fatalf("updates %+v", ups)
	}
	if e := ups[0].EditedMessage; e.ID != 9 || e.EditDate != 1234 || e.Chat.ID != -1001 {
		t.Fatalf("edit %+v", e)
	}
}

func TestPushUpdateTwice(t *testing.T) {
	s := New(t)
	s.PushUpdateTwice(models.Update{Message: &models.Message{ID: 1, Chat: models.Chat{ID: -1}}})
	ups := drain(t, s)
	if len(ups) != 2 || ups[0].ID != ups[1].ID {
		t.Fatalf("updates %+v", ups)
	}
}

func TestGetChatProfiles(t *testing.T) {
	s := setup(t, -1001, models.ChatTypeSupergroup)
	s.AddBotSilently(-1001, owner)
	s.SetUserBio(7, "hello")
	s.SetChatDescription(-100777, "chan")
	s.SetChatDescription(-1001, "grp")

	var info models.ChatFullInfo
	_, r := call(t, s, "getChat", "chat_id", "7")
	if err := json.Unmarshal(r.Result, &info); err != nil || !r.OK || info.ID != 7 || info.Type != models.ChatTypePrivate || info.Bio != "hello" {
		t.Fatalf("user %+v %v", info, err)
	}
	info = models.ChatFullInfo{}
	_, r = call(t, s, "getChat", "chat_id", "-100777")
	if err := json.Unmarshal(r.Result, &info); err != nil || info.Type != models.ChatTypeChannel || info.Description != "chan" {
		t.Fatalf("channel %+v %v", info, err)
	}
	info = models.ChatFullInfo{}
	_, r = call(t, s, "getChat", "chat_id", "-1001")
	if err := json.Unmarshal(r.Result, &info); err != nil || info.Title != "g" || info.Description != "grp" {
		t.Fatalf("group %+v %v", info, err)
	}
	code, r := call(t, s, "getChat", "chat_id", "8")
	if code != 400 || r.Description != "Bad Request: chat not found" {
		t.Fatalf("unknown %d %+v", code, r)
	}
}

func TestCallsByChat(t *testing.T) {
	s := New(t)
	s.SetUserBio(7, "")
	call(t, s, "getChat", "chat_id", "7")
	call(t, s, "getChat", "chat_id", "7")
	call(t, s, "getChat", "chat_id", "8")
	if n := len(s.Calls("getChat", 7)); n != 2 {
		t.Fatalf("chat 7: %d", n)
	}
	if n := len(s.Calls("getChat")); n != 3 {
		t.Fatalf("all: %d", n)
	}
}

func joinSetup(t *testing.T) *Server {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBotSilently(-100, owner)
	s.SetBotAdminSilently(-100, true)
	return s
}

func TestJoinMemberSelf(t *testing.T) {
	s := joinSetup(t)
	s.SetUserKind(-100, 9, false, true)
	link := &models.ChatInviteLink{InviteLink: "https://t.me/+x", Name: "spring", Creator: models.User{ID: owner}}
	s.JoinMember(-100, 9, JoinOptions{InviteLink: link})
	ups := drain(t, s)
	if len(ups) != 1 || ups[0].ChatMember == nil {
		t.Fatalf("updates = %+v", ups)
	}
	cm := ups[0].ChatMember
	if cm.Chat.ID != -100 || cm.From.ID != 9 || cm.Date == 0 {
		t.Fatalf("chat_member = %+v", cm)
	}
	if cm.OldChatMember.Type != models.ChatMemberTypeLeft || cm.NewChatMember.Type != models.ChatMemberTypeMember {
		t.Fatalf("old=%s new=%s", cm.OldChatMember.Type, cm.NewChatMember.Type)
	}
	u := cm.NewChatMember.Member.User
	if u.ID != 9 || !u.IsPremium || u.IsBot {
		t.Fatalf("user = %+v", u)
	}
	if cm.InviteLink == nil || cm.InviteLink.Name != "spring" || cm.ViaJoinRequest || cm.ViaChatFolderInviteLink {
		t.Fatalf("link fields = %+v", cm)
	}
	if g, _ := s.Group(-100); g.Members[9].Status != models.ChatMemberTypeMember {
		t.Fatalf("status = %s", g.Members[9].Status)
	}
}

func TestJoinMemberAddedBotAndFlags(t *testing.T) {
	s := joinSetup(t)
	s.SetUserKind(-100, 10, true, false)
	s.JoinMember(-100, 10, JoinOptions{By: owner, ViaJoinRequest: true, ViaChatFolderInviteLink: true})
	ups := drain(t, s)
	if len(ups) != 1 || ups[0].ChatMember == nil {
		t.Fatalf("updates = %+v", ups)
	}
	cm := ups[0].ChatMember
	if cm.From.ID != owner || !cm.NewChatMember.Member.User.IsBot || !cm.ViaJoinRequest || !cm.ViaChatFolderInviteLink || cm.InviteLink != nil {
		t.Fatalf("chat_member = %+v", cm)
	}
}

func TestJoinMemberNotDeliveredWithoutAdmin(t *testing.T) {
	s := setup(t, -100, models.ChatTypeSupergroup)
	s.AddBotSilently(-100, owner)
	s.JoinMember(-100, 9, JoinOptions{})
	if ups := drain(t, s); len(ups) != 0 {
		t.Fatalf("updates = %+v", ups)
	}
}

func TestJoinMemberDeliveredTwice(t *testing.T) {
	s := joinSetup(t)
	s.JoinMember(-100, 9, JoinOptions{})
	ups := drain(t, s)
	if len(ups) != 1 {
		t.Fatalf("updates = %+v", ups)
	}
	s.PushUpdateTwice(models.Update{ChatMember: ups[0].ChatMember})
	again := drain(t, s)
	if len(again) != 2 || again[0].ID != again[1].ID || again[0].ChatMember.NewChatMember.Member.User.ID != 9 || again[1].ChatMember.Date != ups[0].ChatMember.Date {
		t.Fatalf("updates = %+v", again)
	}
}

func TestGetChatAvatarPersonalUsername(t *testing.T) {
	s := setup(t, -1001, models.ChatTypeSupergroup)
	s.AddBotSilently(-1001, owner)
	s.SetUserBio(7, "hello")
	s.SetUserAvatar(7, "fid", "fuid")
	s.SetPersonalChat(7, models.Chat{ID: -100777, Type: models.ChatTypeChannel, Title: "pc", Username: "pcname"})
	s.SetChatDescription(-100777, "chan")
	s.SetChatAvatar(-100777, "cfid", "cfuid")
	s.SetChatUsername(-100777, "pcname")
	s.SetChatUsername(-1001, "grp")

	var info models.ChatFullInfo
	_, r := call(t, s, "getChat", "chat_id", "7")
	if err := json.Unmarshal(r.Result, &info); err != nil || info.Photo == nil || info.Photo.BigFileID != "fid" || info.Photo.BigFileUniqueID != "fuid" || info.Photo.SmallFileID == "" || info.Photo.SmallFileUniqueID == "" {
		t.Fatalf("user photo %+v %v", info.Photo, err)
	}
	if info.PersonalChat == nil || info.PersonalChat.ID != -100777 || info.PersonalChat.Title != "pc" || info.PersonalChat.Username != "pcname" {
		t.Fatalf("personal %+v", info.PersonalChat)
	}
	info = models.ChatFullInfo{}
	_, r = call(t, s, "getChat", "chat_id", "-100777")
	if err := json.Unmarshal(r.Result, &info); err != nil || info.Username != "pcname" || info.Photo == nil || info.Photo.BigFileID != "cfid" || info.PersonalChat != nil {
		t.Fatalf("channel %+v %v", info, err)
	}
	info = models.ChatFullInfo{}
	_, r = call(t, s, "getChat", "chat_id", "-1001")
	if err := json.Unmarshal(r.Result, &info); err != nil || info.Username != "grp" || info.Photo != nil {
		t.Fatalf("group %+v %v", info, err)
	}
}

func TestGetChatByUsername(t *testing.T) {
	s := setup(t, -1001, models.ChatTypeSupergroup)
	s.AddBotSilently(-1001, owner)
	s.SetChatDescription(-1001, "grp")
	s.SetUsername(-1001, "MyGroup")
	s.SetUserBio(7, "hello")
	s.SetUserName(7, "Ann", "Lee")
	s.SetUsername(7, "ann")
	s.SetChatDescription(-100777, "chan")
	s.SetUsername(-100777, "chan")
	s.SetUsername(BotID, "OtherBot")

	get := func(name string) (int, apiResp, models.ChatFullInfo) {
		code, r := call(t, s, "getChat", "chat_id", "@"+name)
		var info models.ChatFullInfo
		if r.OK {
			if err := json.Unmarshal(r.Result, &info); err != nil {
				t.Fatal(err)
			}
		}
		return code, r, info
	}
	if _, _, info := get("mygroup"); info.ID != -1001 || info.Username != "MyGroup" || info.Title != "g" || info.Description != "grp" {
		t.Fatalf("group %+v", info)
	}
	if _, _, info := get("ANN"); info.ID != 7 || info.Type != models.ChatTypePrivate || info.FirstName != "Ann" || info.LastName != "Lee" || info.Bio != "hello" || info.Username != "ann" {
		t.Fatalf("user %+v", info)
	}
	if _, _, info := get("chan"); info.ID != -100777 || info.Type != models.ChatTypeChannel || info.Description != "chan" {
		t.Fatalf("channel %+v", info)
	}
	if _, _, info := get("otherbot"); info.ID != BotID || info.Type != models.ChatTypePrivate || info.Username != "OtherBot" {
		t.Fatalf("bot %+v", info)
	}
	if code, r, _ := get("nobody"); code != 400 || r.Description != "Bad Request: chat not found" {
		t.Fatalf("unknown %d %+v", code, r)
	}
	s.SetUsernameAlias("alias", "ann")
	if _, _, info := get("Alias"); info.ID != 7 || info.Username != "ann" {
		t.Fatalf("alias %+v", info)
	}
	if c := s.Calls("getChat"); c[len(c)-1].Params["chat_id"] != "@Alias" {
		t.Fatalf("recorded %+v", c[len(c)-1].Params)
	}
	if code, r := call(t, s, "getChat", "chat_id", "-1001"); code != 200 || !r.OK {
		t.Fatalf("numeric %d %+v", code, r)
	}
}

func TestPersonalPosts(t *testing.T) {
	s := New(t)
	s.SetPersonalPosts(7, []models.Message{
		{ID: 1, Chat: models.Chat{ID: -100500, Type: models.ChatTypeChannel}, Text: "old"},
		{ID: 2, Chat: models.Chat{ID: -100600, Type: models.ChatTypeChannel}, Caption: "new"},
	})
	code, r := call(t, s, "getUserPersonalChatMessages", "user_id", "7", "limit", "1")
	var ms []models.Message
	_ = json.Unmarshal(r.Result, &ms)
	if code != 200 || len(ms) != 1 || ms[0].ID != 2 || ms[0].Chat.ID != -100600 {
		t.Fatalf("%d %s", code, r.Result)
	}
	code, r = call(t, s, "getUserPersonalChatMessages", "user_id", "8", "limit", "1")
	if code != 200 || string(r.Result) != "[]" {
		t.Fatalf("none: %d %s", code, r.Result)
	}
	s.FailNext("getUserPersonalChatMessages", 7, 1, 500, 0)
	if code, _ := call(t, s, "getUserPersonalChatMessages", "user_id", "7", "limit", "1"); code != 500 {
		t.Fatal(code)
	}
}

func TestMemberCount(t *testing.T) {
	s := New(t)
	s.SetMemberCount(-100500, 42)
	code, r := call(t, s, "getChatMemberCount", "chat_id", "-100500")
	if code != 200 || string(r.Result) != "42" {
		t.Fatalf("%d %s", code, r.Result)
	}
	if code, _ := call(t, s, "getChatMemberCount", "chat_id", "-100999"); code != 400 {
		t.Fatal(code)
	}
	s.FailNext("getChatMemberCount", -100500, 1, 500, 0)
	if code, _ := call(t, s, "getChatMemberCount", "chat_id", "-100500"); code != 500 {
		t.Fatal(code)
	}
}

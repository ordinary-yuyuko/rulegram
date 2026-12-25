package faketg

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

const (
	ubToken = "777001:AAuserbottokenuserbottokenuserbot01"
	ubID    = int64(777001)
	ubName  = "user_one_bot"
	ub2     = "777002:AAuserbottokenuserbottokenuserbot02"
	ub2ID   = int64(777002)
)

func callAs(t *testing.T, s *Server, token, method string, kv ...string) (int, apiResp) {
	t.Helper()
	form := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		form.Set(kv[i], kv[i+1])
	}
	res, err := http.PostForm(s.URL()+"/bot"+token+"/"+method, form)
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

func drainAs(t *testing.T, s *Server, token string) []models.Update {
	t.Helper()
	_, r := callAs(t, s, token, "getUpdates", "offset", "0", "timeout", "0")
	var out []models.Update
	if err := json.Unmarshal(r.Result, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) > 0 {
		callAs(t, s, token, "getUpdates", "offset", id(out[len(out)-1].ID+1), "timeout", "0")
	}
	return out
}

func multiSetup(t *testing.T) *Server {
	s := setup(t, sg, models.ChatTypeSupergroup)
	s.RegisterBot(BotSpec{Token: ubToken, ID: ubID, Username: ubName, FirstName: "One"})
	s.RegisterBot(BotSpec{Token: ub2, ID: ub2ID, Username: "user_two_bot"})
	s.AddMemberSilently(sg, user, models.ChatMemberTypeMember)
	return s
}

func TestRegisteredTokenAccepted(t *testing.T) {
	s := multiSetup(t)
	code, r := callAs(t, s, ubToken, "getMe")
	if code != http.StatusOK || !r.OK {
		t.Fatalf("getMe = %d %q", code, r.Description)
	}
	var me models.User
	_ = json.Unmarshal(r.Result, &me)
	if me.ID != ubID || me.Username != ubName || !me.IsBot {
		t.Errorf("getMe = %+v", me)
	}
	if code, _ := callAs(t, s, "999:nope", "getMe"); code != http.StatusUnauthorized {
		t.Errorf("unknown token = %d", code)
	}
	s.RevokeBot(ubToken)
	if code, _ := callAs(t, s, ubToken, "getMe"); code != http.StatusUnauthorized {
		t.Errorf("revoked token = %d", code)
	}
	if code, _ := call(t, s, "getMe"); code != http.StatusOK {
		t.Errorf("default token = %d", code)
	}
}

func TestPrivacyReportedPerBot(t *testing.T) {
	s := multiSetup(t)
	s.SetBotPrivacyFor(ubToken, true)
	_, r := callAs(t, s, ubToken, "getMe")
	var me models.BotFullInfo
	_ = json.Unmarshal(r.Result, &me)
	if me.CanReadAllGroupMessages {
		t.Error("privacy on but can read all")
	}
	_, r = call(t, s, "getMe")
	_ = json.Unmarshal(r.Result, &me)
	if !me.CanReadAllGroupMessages {
		t.Error("default bot privacy changed")
	}
}

func TestQueuesPerBot(t *testing.T) {
	s := multiSetup(t)
	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeAdministrator, true)
	s.PushMessage(models.ChatTypePrivate, user, "en", "hi main")
	up := drainAs(t, s, ubToken)
	if len(up) != 1 || up[0].MyChatMember == nil || up[0].MyChatMember.NewChatMember.Administrator == nil {
		t.Fatalf("user bot updates = %+v", up)
	}
	for _, u := range drain(t, s) {
		if u.MyChatMember != nil {
			t.Errorf("default bot got another bot's my_chat_member")
		}
	}
	if up := drainAs(t, s, ub2); len(up) != 0 {
		t.Errorf("bot outside group got %d updates", len(up))
	}
}

func TestGroupMessagesByIdentity(t *testing.T) {
	s := multiSetup(t)
	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeMember, false)
	s.SetBotPrivacyFor(ubToken, true)
	s.SetBotStatusFor(ub2, sg, owner, models.ChatMemberTypeMember, false)
	s.PushGroupText(sg, user, "hello")
	if up := drainAs(t, s, ubToken); len(up) != 0 {
		t.Errorf("privacy-on non-admin got %d messages", len(up))
	}
	if up := drainAs(t, s, ub2); len(up) != 1 || up[0].Message == nil || up[0].Message.Text != "hello" {
		t.Errorf("privacy-off member got %+v", up)
	}
	if up := drain(t, s); len(up) != 1 {
		t.Errorf("default bot got %d", len(up))
	}

	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeAdministrator, false)
	s.PushGroupText(sg, user, "again")
	if up := drainAs(t, s, ubToken); len(up) != 1 {
		t.Errorf("privacy-on admin got %d", len(up))
	}
}

func TestMemberEventsOnlyForAdmins(t *testing.T) {
	s := multiSetup(t)
	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeAdministrator, false)
	s.SetBotStatusFor(ub2, sg, owner, models.ChatMemberTypeMember, false)
	s.JoinMember(sg, 55, JoinOptions{})
	s.PushJoinRequest(sg, models.User{ID: 56, FirstName: "x"}, "", nil, 0)
	got := drainAs(t, s, ubToken)
	if len(got) != 2 || got[0].ChatMember == nil || got[1].ChatJoinRequest == nil {
		t.Errorf("admin bot got %+v", got)
	}
	if up := drainAs(t, s, ub2); len(up) != 0 {
		t.Errorf("non-admin bot got %d", len(up))
	}
	def := drain(t, s)
	if len(def) != 1 || def[0].ChatJoinRequest == nil {
		t.Errorf("default (non-admin) bot got %+v", def)
	}
}

func TestPerBotMembershipRightsAndDM(t *testing.T) {
	s := multiSetup(t)
	s.SetBotAdminSilently(sg, true)
	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeAdministrator, false)
	s.SetBotRightsFor(ubToken, sg, Rights{Send: true})

	code, r := callAs(t, s, ubToken, "banChatMember", "chat_id", id(sg), "user_id", id(user))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: not enough rights to restrict/unrestrict chat member")
	mustOK(t, s, "restrictChatMember", "chat_id", id(sg), "user_id", id(user), "permissions", "{}")

	code, r = callAs(t, s, ub2, "sendMessage", "chat_id", id(sg), "text", "x")
	wantErr(t, code, r, http.StatusForbidden, "Forbidden: bot is not a member of the supergroup chat")

	code, r = callAs(t, s, ubToken, "sendMessage", "chat_id", id(sg), "text", "from ub")
	if code != http.StatusOK {
		t.Fatalf("send = %d %q", code, r.Description)
	}
	var m models.Message
	_ = json.Unmarshal(r.Result, &m)
	if m.From == nil || m.From.ID != ubID {
		t.Errorf("from = %+v", m.From)
	}
	if got := s.SentBy(ubToken, sg); len(got) != 1 || got[0].Text != "from ub" {
		t.Errorf("SentBy = %+v", got)
	}
	if got := s.Sent(sg); len(got) != 0 {
		t.Errorf("default Sent = %+v", got)
	}

	code, r = callAs(t, s, ubToken, "getChatAdministrators", "chat_id", id(sg))
	if code != http.StatusOK {
		t.Fatal(r.Description)
	}
	ids := map[int64]bool{}
	for _, a := range admins(t, r) {
		if a.Administrator != nil {
			ids[a.Administrator.User.ID] = true
		}
	}
	if !ids[BotID] || !ids[ubID] {
		t.Errorf("admins = %v", ids)
	}
	_, r = call(t, s, "getChatMember", "chat_id", id(sg), "user_id", id(ubID))
	var cm models.ChatMember
	_ = json.Unmarshal(r.Result, &cm)
	if cm.Type != models.ChatMemberTypeAdministrator {
		t.Errorf("default sees user bot as %s", cm.Type)
	}

	s.SetDMStateFor(ubToken, user, DMNotStarted)
	code, _ = callAs(t, s, ubToken, "sendMessage", "chat_id", id(user), "text", "dm")
	if code != http.StatusForbidden {
		t.Errorf("user bot DM = %d", code)
	}
	if code, _ := call(t, s, "sendMessage", "chat_id", id(user), "text", "dm"); code != http.StatusOK {
		t.Errorf("default DM = %d", code)
	}

	mustOK(t, s, "sendMessage", "chat_id", id(sg), "text", "main")
	mainMsg := s.Sent(sg)[0].ID
	code, r = callAs(t, s, ubToken, "deleteMessage", "chat_id", id(sg), "message_id", itoa(mainMsg))
	wantErr(t, code, r, http.StatusBadRequest, "Bad Request: message can't be deleted")
	if code, r := callAs(t, s, ubToken, "deleteMessage", "chat_id", id(sg), "message_id", itoa(m.ID)); code != http.StatusOK {
		t.Errorf("delete own = %d %q", code, r.Description)
	}

	if code, _ := callAs(t, s, ubToken, "leaveChat", "chat_id", id(sg)); code != http.StatusOK {
		t.Fatal("leave")
	}
	g, _ := s.Group(sg)
	if g.Bots[ubID].Status != models.ChatMemberTypeLeft || g.Bot.Status != models.ChatMemberTypeAdministrator {
		t.Errorf("after leave: bots=%+v bot=%s", g.Bots, g.Bot.Status)
	}
}

func itoa(n int) string { return id(int64(n)) }

func TestFailToken(t *testing.T) {
	s := multiSetup(t)
	s.FailToken(ubToken, "getUpdates", 1, http.StatusConflict)
	code, r := callAs(t, s, ubToken, "getUpdates", "timeout", "0")
	if code != http.StatusConflict || !strings.HasPrefix(r.Description, "Conflict:") {
		t.Errorf("409 = %d %q", code, r.Description)
	}
	if code, _ := call(t, s, "getUpdates", "timeout", "0"); code != http.StatusOK {
		t.Errorf("default affected: %d", code)
	}
	s.FailToken(ubToken, "", 2, http.StatusUnauthorized)
	for i := 0; i < 2; i++ {
		if code, _ := callAs(t, s, ubToken, "getMe"); code != http.StatusUnauthorized {
			t.Errorf("401 #%d = %d", i, code)
		}
	}
	if code, _ := callAs(t, s, ubToken, "getMe"); code != http.StatusOK {
		t.Errorf("after injected = %d", code)
	}
}

func TestFilesPerBot(t *testing.T) {
	s := multiSetup(t)
	s.AddFileFor(ubToken, "F1", "U1", []byte("abc"))
	s.AddFile("F0", "U0", []byte("def"))
	if code, _ := callAs(t, s, ubToken, "getFile", "file_id", "F1"); code != http.StatusOK {
		t.Errorf("own file = %d", code)
	}
	code, r := call(t, s, "getFile", "file_id", "F1")
	wantErr(t, code, r, http.StatusBadRequest, fileGoneDesc)
	code, r = callAs(t, s, ubToken, "getFile", "file_id", "F0")
	wantErr(t, code, r, http.StatusBadRequest, fileGoneDesc)
	get := func(token, path string) int {
		res, err := http.Get(s.URL() + "/file/bot" + token + "/" + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := get(ubToken, "files/U1"); c != http.StatusOK {
		t.Errorf("download own = %d", c)
	}
	if c := get(Token, "files/U1"); c != http.StatusNotFound {
		t.Errorf("default downloads other's = %d", c)
	}
	if c := get("1:bad", "files/U1"); c != http.StatusUnauthorized {
		t.Errorf("bad token download = %d", c)
	}
	if s.Downloads("F1") != 1 {
		t.Errorf("downloads = %d", s.Downloads("F1"))
	}
}

func TestActivePolls(t *testing.T) {
	s := multiSetup(t)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			callAs(t, s, ubToken, "getUpdates", "timeout", "2")
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.ActivePolls(ubToken) < 2 && time.Now().Before(deadline) {
		s.WaitForToken(ubToken, "getUpdates", 2, 100*time.Millisecond)
	}
	if n := s.ActivePolls(ubToken); n != 2 {
		t.Errorf("active = %d", n)
	}
	if n := s.ActivePolls(Token); n != 0 {
		t.Errorf("default active = %d", n)
	}
	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeMember, true)
	wg.Wait()
	if n := s.ActivePolls(ubToken); n != 0 {
		t.Errorf("active after = %d", n)
	}
	if n := s.MaxActivePolls(ubToken); n != 2 {
		t.Errorf("max = %d", n)
	}
}

func TestCallsCarryToken(t *testing.T) {
	s := multiSetup(t)
	callAs(t, s, ubToken, "getMe")
	call(t, s, "getMe")
	if got := s.Calls("getMe"); len(got) != 1 || got[0].Token != Token {
		t.Errorf("default Calls = %+v", got)
	}
	if got := s.CallsFor(ubToken, "getMe"); len(got) != 1 || got[0].Token != ubToken {
		t.Errorf("CallsFor = %+v", got)
	}
	if got := s.WaitForToken(ubToken, "getMe", 1, time.Second); len(got) != 1 {
		t.Errorf("WaitForToken = %d", len(got))
	}
}

func TestBotFatherForwards(t *testing.T) {
	s := New(t)
	if !strings.Contains(BotFatherNewBotText(ubName, ubToken), "t.me/"+ubName) {
		t.Error("new bot text lacks username")
	}
	for _, text := range []string{BotFatherNewBotText(ubName, ubToken), BotFatherTokenText(ubToken)} {
		if strings.Count(text, ubToken) != 1 {
			t.Errorf("text %q lacks token", text)
		}
		s.PushBotFatherForward(user, text)
	}
	s.PushHiddenForward(user, "Someone", "x")
	up := drain(t, s)
	if len(up) != 3 {
		t.Fatalf("updates = %d", len(up))
	}
	for _, u := range up[:2] {
		m := u.Message
		o := m.ForwardOrigin
		if m.Chat.ID != user || m.Chat.Type != models.ChatTypePrivate || m.From.ID != user {
			t.Errorf("chat/from = %+v %+v", m.Chat, m.From)
		}
		if o == nil || o.Type != models.MessageOriginTypeUser || o.MessageOriginUser.SenderUser.ID != BotFatherID ||
			!o.MessageOriginUser.SenderUser.IsBot || o.MessageOriginUser.SenderUser.Username != "BotFather" {
			t.Errorf("origin = %+v", o)
		}
	}
	if BotFatherID != 93372553 {
		t.Errorf("BotFatherID = %d", BotFatherID)
	}
	h := up[2].Message.ForwardOrigin
	if h == nil || h.Type != models.MessageOriginTypeHiddenUser || h.MessageOriginHiddenUser.SenderUserName != "Someone" {
		t.Errorf("hidden origin = %+v", h)
	}
}

func TestDefaultBotUnchanged(t *testing.T) {
	s := multiSetup(t)
	if Token != "123456:fake-token" || BotID != 123456 || BotUsername != "madoumaki_test_bot" {
		t.Fatal("default constants changed")
	}
	s.SetBotStatusFor(ubToken, sg, owner, models.ChatMemberTypeAdministrator, false)
	s.AddBot(sg, owner)
	up := drain(t, s)
	if len(up) != 1 || up[0].MyChatMember == nil || up[0].MyChatMember.NewChatMember.Member.User.ID != BotID {
		t.Errorf("default my_chat_member = %+v", up)
	}
	if got := drainAs(t, s, ubToken); len(got) != 1 || got[0].ChatMember == nil || got[0].ChatMember.NewChatMember.Member.User.ID != BotID {
		t.Errorf("admin user bot should see the main bot join as chat_member: %+v", got)
	}
}

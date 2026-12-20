package telegram

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func actionFake(t *testing.T) (*faketg.Server, *Client) {
	t.Helper()
	fake := faketg.New(t)
	fake.NewGroup(-100, "g", models.ChatTypeSupergroup)
	fake.AddMemberSilently(-100, 1, models.ChatMemberTypeOwner)
	fake.AddMemberSilently(-100, 7, models.ChatMemberTypeMember)
	fake.SetBotAdminSilently(-100, true)
	return fake, newTestClient(t, fake)
}

func lastCall(t *testing.T, fake *faketg.Server, method string) map[string]string {
	t.Helper()
	calls := fake.Calls(method)
	if len(calls) != 1 {
		t.Fatalf("%s calls = %d", method, len(calls))
	}
	return calls[0].Params
}

func TestRemoveMember(t *testing.T) {
	fake, c := actionFake(t)
	if err := c.RemoveMember(context.Background(), -100, 7); err != nil {
		t.Fatal(err)
	}
	p := lastCall(t, fake, "unbanChatMember")
	if p["chat_id"] != "-100" || p["user_id"] != "7" {
		t.Errorf("params = %v", p)
	}
	if _, ok := p["only_if_banned"]; ok {
		t.Errorf("only_if_banned sent: %v", p)
	}
}

func TestBanMember(t *testing.T) {
	fake, c := actionFake(t)
	if err := c.BanMember(context.Background(), -100, 7); err != nil {
		t.Fatal(err)
	}
	p := lastCall(t, fake, "banChatMember")
	if p["user_id"] != "7" {
		t.Errorf("params = %v", p)
	}
	for _, k := range []string{"until_date", "revoke_messages"} {
		if _, ok := p[k]; ok {
			t.Errorf("%s sent: %v", k, p)
		}
	}
}

func TestBanSenderChat(t *testing.T) {
	fake, c := actionFake(t)
	if err := c.BanSenderChat(context.Background(), -100, -1009); err != nil {
		t.Fatal(err)
	}
	if p := lastCall(t, fake, "banChatSenderChat"); p["sender_chat_id"] != "-1009" {
		t.Errorf("params = %v", p)
	}
}

func TestMuteMember(t *testing.T) {
	for _, tc := range []struct {
		name  string
		until time.Time
		want  string
	}{
		{"timed", time.Unix(1800000000, 0), "1800000000"},
		{"forever", time.Time{}, "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, c := actionFake(t)
			if err := c.MuteMember(context.Background(), -100, 7, tc.until); err != nil {
				t.Fatal(err)
			}
			p := lastCall(t, fake, "restrictChatMember")
			got := p["until_date"]
			if got == "" {
				got = "0"
			}
			if got != tc.want {
				t.Errorf("until_date = %q, want %q", got, tc.want)
			}
			var perms map[string]bool
			if err := json.Unmarshal([]byte(p["permissions"]), &perms); err != nil {
				t.Fatalf("permissions %q: %v", p["permissions"], err)
			}
			if len(perms) == 0 {
				t.Errorf("permissions empty")
			}
			for k, v := range perms {
				if v {
					t.Errorf("permission %s = true", k)
				}
			}
		})
	}
}

func TestSendText(t *testing.T) {
	fake, c := actionFake(t)
	id, err := c.SendText(context.Background(), -100, OutMessage{
		Text:     "hi 张三",
		Entities: []Entity{{Offset: 3, Length: 2, UserID: 7}},
		ReplyTo:  55,
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls("sendMessage")
	if len(calls) != 1 || calls[0].MessageID != id || id == 0 {
		t.Fatalf("calls = %+v, id = %d", calls, id)
	}
	p := calls[0].Params
	if p["text"] != "hi 张三" {
		t.Errorf("text = %q", p["text"])
	}
	if _, ok := p["parse_mode"]; ok {
		t.Errorf("parse_mode sent")
	}
	var ents []models.MessageEntity
	if err := json.Unmarshal([]byte(p["entities"]), &ents); err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0].Type != models.MessageEntityTypeTextMention || ents[0].Offset != 3 || ents[0].Length != 2 || ents[0].User == nil || ents[0].User.ID != 7 {
		t.Errorf("entities = %s", p["entities"])
	}
	var lp models.LinkPreviewOptions
	if err := json.Unmarshal([]byte(p["link_preview_options"]), &lp); err != nil || lp.IsDisabled == nil || !*lp.IsDisabled {
		t.Errorf("link_preview_options = %q", p["link_preview_options"])
	}
	var rp models.ReplyParameters
	if err := json.Unmarshal([]byte(p["reply_parameters"]), &rp); err != nil || rp.MessageID != 55 || !rp.AllowSendingWithoutReply {
		t.Errorf("reply_parameters = %q", p["reply_parameters"])
	}
}

func TestSendTextNoReply(t *testing.T) {
	fake, c := actionFake(t)
	if _, err := c.SendText(context.Background(), 7, OutMessage{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	p := lastCall(t, fake, "sendMessage")
	if _, ok := p["reply_parameters"]; ok {
		t.Errorf("reply_parameters sent: %v", p)
	}
	if _, ok := p["entities"]; ok {
		t.Errorf("entities sent: %v", p)
	}
}

func TestJoinRequestCalls(t *testing.T) {
	fake, c := actionFake(t)
	fake.PushJoinRequest(-100, models.User{ID: 8, FirstName: "a"}, "", nil, 0)
	fake.PushJoinRequest(-100, models.User{ID: 9, FirstName: "b"}, "", nil, 0)
	if err := c.ApproveJoinRequest(context.Background(), -100, 8); err != nil {
		t.Fatal(err)
	}
	if err := c.DeclineJoinRequest(context.Background(), -100, 9); err != nil {
		t.Fatal(err)
	}
	if p := lastCall(t, fake, "approveChatJoinRequest"); p["user_id"] != "8" {
		t.Errorf("params = %v", p)
	}
	if p := lastCall(t, fake, "declineChatJoinRequest"); p["user_id"] != "9" {
		t.Errorf("params = %v", p)
	}
}

func TestDeleteMessage(t *testing.T) {
	fake, c := actionFake(t)
	id, err := c.SendText(context.Background(), -100, OutMessage{Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMessage(context.Background(), -100, id); err != nil {
		t.Fatal(err)
	}
	if p := lastCall(t, fake, "deleteMessage"); p["message_id"] != strconv.Itoa(id) {
		t.Errorf("params = %v", p)
	}
}

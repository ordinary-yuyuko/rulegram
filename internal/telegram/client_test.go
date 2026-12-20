package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func newTestClient(t *testing.T, fake *faketg.Server) *Client {
	t.Helper()
	c, err := New(faketg.Token, fake.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	c.retry = []time.Duration{time.Millisecond, time.Millisecond}
	return c
}

func TestGetMeWithRetry(t *testing.T) {
	fake := faketg.New(t)
	fake.FailGetMe(2)
	c := newTestClient(t, fake)
	me, err := c.GetMeWithRetry(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me.Username != faketg.BotUsername || me.ID != faketg.BotID {
		t.Errorf("me = %+v", me)
	}
	if n := len(fake.Calls("getMe")); n != 3 {
		t.Errorf("getMe calls = %d", n)
	}
}

func TestGetMeWithRetryGivesUp(t *testing.T) {
	fake := faketg.New(t)
	fake.FailGetMe(10)
	c := newTestClient(t, fake)
	_, err := c.GetMeWithRetry(context.Background())
	if err == nil || !strings.Contains(err.Error(), fake.URL()) {
		t.Fatalf("err = %v", err)
	}
	if n := len(fake.Calls("getMe")); n != 3 {
		t.Errorf("getMe calls = %d", n)
	}
}

func TestEditLoginMessage(t *testing.T) {
	fake := faketg.New(t)
	c := newTestClient(t, fake)
	if err := c.EditLoginMessage(context.Background(), 42, 1001, "zh-hans", botmsg.KindCancelledByRestart); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls("editMessageText")
	if len(calls) != 1 {
		t.Fatalf("calls = %d", len(calls))
	}
	p := calls[0].Params
	if p["chat_id"] != "42" || p["message_id"] != "1001" {
		t.Errorf("params = %v", p)
	}
	if p["text"] != botmsg.Text("zh", botmsg.KindCancelledByRestart, nil) {
		t.Errorf("text = %q", p["text"])
	}
	if !strings.Contains(p["reply_markup"], `"inline_keyboard":[]`) {
		t.Errorf("reply_markup = %q", p["reply_markup"])
	}
}

func TestGetUserProfile(t *testing.T) {
	fake := faketg.New(t)
	fake.NewGroup(-100, "g", models.ChatTypeSupergroup)
	fake.SetPublic(-100, true)
	c := newTestClient(t, fake)
	ctx := context.Background()

	p, st, err := c.GetUserProfile(ctx, -100)
	if err != nil || st != ProfileOK || p.ID != -100 || p.Type != "supergroup" {
		t.Fatalf("ok: %+v %q %v", p, st, err)
	}
	if p.Photo != (ProfilePhoto{}) || p.PersonalChat != (PersonalChat{}) {
		t.Fatalf("empty extras: %+v", p)
	}
	fake.SetUserBio(7, "b")
	fake.SetUserAvatar(7, "fid", "fuid")
	fake.SetPersonalChat(7, models.Chat{ID: -100777, Type: models.ChatTypeChannel, Title: "pc", Username: "pcname"})
	p, st, err = c.GetUserProfile(ctx, 7)
	if err != nil || st != ProfileOK || p.Bio != "b" || p.Photo != (ProfilePhoto{BigFileID: "fid", BigFileUniqueID: "fuid"}) || p.PersonalChat != (PersonalChat{ID: -100777, Title: "pc", Username: "pcname"}) {
		t.Fatalf("extras: %+v %q %v", p, st, err)
	}
	if _, st, err := c.GetUserProfile(ctx, -999); st != ProfileNotFound || err == nil {
		t.Fatalf("not found: %q %v", st, err)
	}
	fake.FailNext("getChat", -100, 1, 429, 3)
	if _, st, err := c.GetUserProfile(ctx, -100); st != ProfileFailed || err == nil {
		t.Fatalf("failed: %q %v", st, err)
	}
	if n := len(fake.Calls("getChat", -100)); n != 2 {
		t.Errorf("getChat calls = %d", n)
	}
}

func TestGetMePrivacyMode(t *testing.T) {
	fake := faketg.New(t)
	c := newTestClient(t, fake)
	me, err := c.GetMeWithRetry(context.Background())
	if err != nil || !me.CanReadAllGroupMessages {
		t.Fatalf("default: %+v %v", me, err)
	}
	fake.SetPrivacyMode(true)
	me, err = c.GetMeWithRetry(context.Background())
	if err != nil || me.CanReadAllGroupMessages {
		t.Fatalf("privacy on: %+v %v", me, err)
	}
}

func TestGetChatAdministratorsUsername(t *testing.T) {
	fake := faketg.New(t)
	fake.NewGroup(-100, "g", models.ChatTypeSupergroup)
	fake.AddMemberSilently(-100, 1, models.ChatMemberTypeOwner)
	fake.SetBotAdminSilently(-100, true)
	c := newTestClient(t, fake)
	ms, err := c.GetChatAdministrators(context.Background(), -100)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, m := range ms {
		got[m.UserID] = m.Username
	}
	if got[faketg.BotID] != faketg.BotUsername || got[1] != "" || len(got) != 2 {
		t.Errorf("usernames = %v", got)
	}
}

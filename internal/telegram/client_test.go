package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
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

func TestUnauthorizedCallback(t *testing.T) {
	fake := faketg.New(t)
	c := newTestClient(t, fake)
	var hits int
	c.OnUnauthorized(func() { hits++ })
	ctx := context.Background()

	fake.NewGroup(-100, "G", models.ChatTypeSupergroup)
	fake.AddBot(-100, 1)
	if err := c.SendGroupMessage(ctx, -100, "hi"); err != nil || hits != 0 {
		t.Fatalf("ok call: err=%v hits=%d", err, hits)
	}
	fake.FailToken(faketg.Token, "sendMessage", 1, 401)
	if err := c.SendGroupMessage(ctx, -100, "hi"); err == nil || hits != 1 {
		t.Fatalf("401: err=%v hits=%d", err, hits)
	}
	fake.FailToken(faketg.Token, "getChat", 1, 400)
	if _, err := c.GetChat(ctx, -100); err == nil || hits != 1 {
		t.Fatalf("400 counted as 401: err=%v hits=%d", err, hits)
	}

	fake.RevokeBot(faketg.Token)
	calls := []func() error{
		func() error { return c.DeleteMessage(ctx, -100, 1) },
		func() error { return c.RemoveMember(ctx, -100, 2) },
		func() error { return c.BanMember(ctx, -100, 2) },
		func() error { return c.BanSenderChat(ctx, -100, -200) },
		func() error { return c.MuteMember(ctx, -100, 2, time.Time{}) },
		func() error { _, err := c.SendText(ctx, -100, OutMessage{Text: "x"}); return err },
		func() error { return c.ApproveJoinRequest(ctx, -100, 2) },
		func() error { return c.DeclineJoinRequest(ctx, -100, 2) },
		func() error { _, err := c.GetMeWithRetry(ctx); return err },
		func() error { return c.EditLoginMessage(ctx, 42, 1, "en", botmsg.KindCancelledByRestart) },
		func() error { _, err := c.GetChatAdministrators(ctx, -100); return err },
		func() error { _, err := c.GetMyMembership(ctx, -100, 1); return err },
		func() error { _, err := c.GetChatMember(ctx, -100, 2); return err },
		func() error { _, err := c.GetChat(ctx, -100); return err },
		func() error { _, _, err := c.GetUserProfile(ctx, 2); return err },
		func() error { return c.LeaveChat(ctx, -100) },
		func() error { return c.SendGroupMessage(ctx, -100, "x") },
		func() error { _, _, err := c.LookupUsername(ctx, "someone"); return err },
		func() error { _, _, err := c.PersonalChannelPost(ctx, 2); return err },
		func() error { _, _, err := c.MemberCount(ctx, -100); return err },
		func() error { _, _, err := c.ChannelInfo(ctx, -100); return err },
	}
	for i, call := range calls {
		before := hits
		if err := call(); err == nil || hits != before+1 {
			t.Errorf("method %d after revoke: err=%v hits %d→%d", i, err, before, hits)
		}
	}

	plain := newTestClient(t, fake)
	if err := plain.SendGroupMessage(ctx, -100, "x"); err == nil {
		t.Fatal("revoked token accepted")
	}
}

func TestGetChatMember(t *testing.T) {
	fake := faketg.New(t)
	c := newTestClient(t, fake)
	ctx := context.Background()
	fake.NewGroup(-100, "G", models.ChatTypeSupergroup)
	fake.AddBot(-100, 1)
	fake.AddMemberSilently(-100, 2, models.ChatMemberTypeMember)
	fake.AddMemberSilently(-100, 3, models.ChatMemberTypeAdministrator)
	fake.AddMemberSilently(-100, 4, models.ChatMemberTypeLeft)

	for id, want := range map[int64]MemberState{
		2: {Present: true, Status: "member"},
		3: {Present: true, IsAdmin: true, Status: "administrator"},
		4: {Status: "left"},
	} {
		got, err := c.GetChatMember(ctx, -100, id)
		if err != nil || got != want {
			t.Errorf("member %d = %+v, %v; want %+v", id, got, err, want)
		}
	}
}

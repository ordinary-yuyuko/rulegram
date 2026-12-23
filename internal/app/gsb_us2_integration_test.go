//go:build integration

package app_test

import (
	"context"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil"
)

func TestGSBUS2ChatWithoutMainBot(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const owner, chat = int64(2401), int64(-1002401)
	owc := browserFor(t, e.AppEnv, owner)
	tok := e.register(t, owner, 7401)

	e.TG.NewGroup(chat, "no main bot", models.ChatTypeSupergroup)
	e.TG.AddMemberSilently(chat, owner, models.ChatMemberTypeOwner)
	e.join(tok, chat, owner)
	eventually(t, "user_bot_chats row", func() bool {
		c, err := store.GetUserBotChat(context.Background(), e.DB, 7401, chat)
		return err == nil && c.Status == store.BotStatusPresent
	})
	e.TG.PushGroupText(chat, owner, "hello")
	gsbSettle(t, e.AppEnv)

	if dbGroup(t, e.AppEnv, chat) != nil {
		t.Fatal("group registered without the main bot")
	}
	var n int64
	if err := e.DB.Model(&store.AdmissionRequest{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("admission requests %d %v", n, err)
	}
	if c := e.TG.CallsFor(tok, "leaveChat"); len(c) != 0 {
		t.Fatalf("user bot left: %+v", c)
	}
	var found bool
	for _, c := range e.myBot(t, owc, 7401).Chats {
		if c.ChatID == chat {
			found = true
			if c.GroupID != nil || gsbStr(c.Unavailable) != "main_bot_absent" {
				t.Fatalf("chat item %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("chat missing from the detail page")
	}
	if r := e.setGrant(t, owc, 7401, 999999, true); r.code != 404 && r.code != 409 {
		t.Fatalf("grant for an unregistered group: %d", r.code)
	}
}

func TestGSBUS2ChannelIgnored(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const owner, ch = int64(2501), int64(-1002501)
	browserFor(t, e.AppEnv, owner)
	tok := e.register(t, owner, 7501)

	e.TG.NewGroup(ch, "a channel", models.ChatTypeChannel)
	e.TG.AddMemberSilently(ch, owner, models.ChatMemberTypeOwner)
	e.join(tok, ch, owner)
	e.TG.WaitForToken(tok, "getUpdates", len(e.TG.CallsFor(tok, "getUpdates"))+1, waitTimeout)
	gsbSettle(t, e.AppEnv)

	if c := e.TG.CallsFor(tok, "leaveChat"); len(c) != 0 {
		t.Fatalf("user bot left the channel: %+v", c)
	}
	if _, err := store.GetUserBotChat(context.Background(), e.DB, 7501, ch); err == nil {
		t.Fatal("channel recorded as a chat")
	}
	if dbGroup(t, e.AppEnv, ch) != nil {
		t.Fatal("channel registered as a group")
	}
}

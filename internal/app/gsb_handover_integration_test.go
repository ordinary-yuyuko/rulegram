//go:build integration

package app_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/config"
	"github.com/madousho-ai/rulegram/internal/testutil"
	"github.com/madousho-ai/rulegram/internal/testutil/faketg"
)

func gsbHandoverEnv(t *testing.T, chat int64) (*plEnv, *testutil.PeerApp) {
	t.Helper()
	env := testutil.StartApp(t, testutil.AppOptions{Configure: func(c *config.Config) { c.App.Roles = []string{"http", "worker"} }})
	holder := env.StartPeer(t, "bot")
	env.TG.WaitFor("getUpdates", 1, waitTimeout)
	e := &plEnv{gcEnv: &gcEnv{groupsEnv: &groupsEnv{AppEnv: env}, chat: chat}}
	e.owner = browserFor(t, env, groupOwnerID)
	e.gid = gsbJoin(t, env, chat, groupOwnerID).ID
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	return e, holder
}

func gsbGroupMsg(chat int64, id int, text string) models.Message {
	return models.Message{ID: id, Date: int(time.Now().Unix()), Chat: models.Chat{ID: chat, Type: models.ChatTypeSupergroup},
		From: plFrom(plMemberID, "Dee"), Text: text}
}

func TestGSBHandoverSinglePollerAndNoLoss(t *testing.T) {
	const chat = int64(-1005601)
	e, holder := gsbHandoverEnv(t, chat)
	getMes := len(e.TG.Calls("getMe"))
	e.StartPeer(t, "bot")
	e.TG.WaitFor("getMe", getMes+1, waitTimeout)

	const before = 5
	for i := range before {
		e.TG.PushGroupMessage(chat, gsbGroupMsg(chat, 70001+i, "before "+strconv.Itoa(i)))
	}
	e.WaitRecords(t, e.gid, before, waitTimeout)
	if n := e.TG.MaxActivePolls(faketg.Token); n != 1 {
		t.Fatalf("two apps with the bot role: %d concurrent getUpdates", n)
	}

	const racing = 5
	for i := range racing {
		e.TG.PushGroupMessage(chat, gsbGroupMsg(chat, 70101+i, "racing "+strconv.Itoa(i)))
	}
	holder.Stop()

	dup := gsbGroupMsg(chat, 70201, "pushed twice")
	e.TG.PushUpdateTwice(models.Update{Message: &dup})
	want := before + racing + 1
	e.WaitRecords(t, e.gid, want, 30*time.Second)
	gsbSettle(t, e.AppEnv)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != want {
		t.Fatalf("records = %d, want %d", len(rs), want)
	}
	if n := e.TG.MaxActivePolls(faketg.Token); n != 1 {
		t.Fatalf("handover overlapped: %d concurrent getUpdates", n)
	}
}

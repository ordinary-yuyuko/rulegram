package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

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

//go:build integration

package app_test

import (
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

const chromeWindowsUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func TestBotLanguage(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{"zh-hans", "zh"},
		{"en", "en"},
		{"ja", "en"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			env := testutil.StartApp(t, testutil.AppOptions{})
			lr := createLogin(t, env, env.Client, map[string]string{"User-Agent": chromeWindowsUA})
			n := len(env.TG.Calls("sendMessage"))
			env.TG.PushMessage(models.ChatTypePrivate, rootID, tc.code, "/start "+lr.token(t))
			msg := nextCall(t, env.TG, "sendMessage", n)
			args := map[string]string{"ip": "127.0.0.1", "browser": "Chrome · Windows"}
			want := botmsg.Text(tc.want, botmsg.KindConfirm, args)
			if msg.Params["text"] != want {
				t.Fatalf("confirm text = %q, want %q", msg.Params["text"], want)
			}
			if other := map[string]string{"zh": "en", "en": "zh"}[tc.want]; msg.Params["text"] == botmsg.Text(other, botmsg.KindConfirm, args) {
				t.Fatalf("zh and en confirm texts are identical: %q", want)
			}
		})
	}
}

//go:build integration

package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/clientinfo"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

// quietWindow bounds how long we watch for a message that must not be sent.
const quietWindow = 300 * time.Millisecond

func assertEdit(t *testing.T, c faketg.Call, msgID int, kind botmsg.MessageKind) {
	t.Helper()
	if c.Params["message_id"] != itoa(msgID) {
		t.Fatalf("edited message %s, want %d", c.Params["message_id"], msgID)
	}
	if want := botmsg.Text(lang, kind, nil); c.Params["text"] != want {
		t.Fatalf("edited text = %q, want %q", c.Params["text"], want)
	}
}

func assertNoButtons(t *testing.T, c faketg.Call) {
	t.Helper()
	for _, row := range keyboard(t, c) {
		if len(row) > 0 {
			t.Fatalf("message has buttons: %s", c.Params["reply_markup"])
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestAntiPhishing(t *testing.T) {
	t.Run("1 wrong digits cancels", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		msg := openLink(t, env, rootID, lr.token(t))
		n := len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, msg.MessageID, wrongButtonData(t, msg, lr.Digits))
		assertEdit(t, nextCall(t, env.TG, "editMessageText", n), msg.MessageID, botmsg.KindWrongDigits)
		if status, _ := poll(t, env, env.Client); status != "cancelled" {
			t.Fatalf("poll = %q, want cancelled", status)
		}
	})

	t.Run("2 not me cancels", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		msg := openLink(t, env, rootID, lr.token(t))
		n := len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, msg.MessageID, notMeData(t, msg))
		assertEdit(t, nextCall(t, env.TG, "editMessageText", n), msg.MessageID, botmsg.KindNotMe)
		if status, _ := poll(t, env, env.Client); status != "cancelled" {
			t.Fatalf("poll = %q, want cancelled", status)
		}
	})

	t.Run("3 opened by another account", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		msgA := openLink(t, env, rootID, lr.token(t))
		edits := len(env.TG.Calls("editMessageText"))
		msgB := openLink(t, env, otherID, lr.token(t))
		if msgB.Params["chat_id"] != itoa(int(otherID)) || msgB.Params["text"] != botmsg.Text(lang, botmsg.KindInvalidatedOther, nil) {
			t.Fatalf("B got %v", msgB.Params)
		}
		assertNoButtons(t, msgB)
		assertEdit(t, nextCall(t, env.TG, "editMessageText", edits), msgA.MessageID, botmsg.KindCancelledByOther)
		if status, _ := poll(t, env, env.Client); status != "cancelled" {
			t.Fatalf("poll = %q, want cancelled", status)
		}

		edits = len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, msgA.MessageID, buttonData(t, msgA, lr.Digits))
		for _, c := range env.TG.Calls("editMessageText")[edits:] {
			if c.Params["text"] == botmsg.Text(lang, botmsg.KindSuccess, map[string]string{"public_url": env.BaseURL}) {
				t.Fatalf("A's click after conflict succeeded: %v", c.Params)
			}
		}
		if status, resp := poll(t, env, env.Client); status != "cancelled" || responseCookie(resp, "rg_session") != nil {
			t.Fatalf("poll after A's click = %q", status)
		}
	})

	t.Run("4 other browser never gets the session", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		other := env.NewBrowser()
		lr := createLogin(t, env, env.Client, nil)
		check := func(when string) {
			t.Helper()
			status, resp := poll(t, env, other)
			if status != "expired" || responseCookie(resp, "rg_session") != nil {
				t.Fatalf("%s: other browser poll = %q, cookies %v", when, status, resp.Header.Values("Set-Cookie"))
			}
		}
		check("before open")
		msg := openLink(t, env, rootID, lr.token(t))
		check("after open")
		n := len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, msg.MessageID, buttonData(t, msg, lr.Digits))
		nextCall(t, env.TG, "editMessageText", n)
		check("after confirm")

		// The other browser copying only the id must not work either; send it a forged rg_login.
		resp, _ := do(t, other, http.MethodPost, env.BaseURL+"/api/auth/login-requests/current/poll",
			map[string]string{"Cookie": "rg_login=" + loginID(t, msg) + ".AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
		if responseCookie(resp, "rg_session") != nil {
			t.Fatal("forged rg_login got a session")
		}

		if status, _ := poll(t, env, env.Client); status != "confirmed" {
			t.Fatalf("initiating browser poll = %q, want confirmed", status)
		}
	})

	t.Run("5 replay old rg_login after exchange", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		resp, body := do(t, env.Client, http.MethodPost, env.BaseURL+"/api/auth/login-requests", nil)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create: %d %s", resp.StatusCode, body)
		}
		old := responseCookie(resp, "rg_login")
		if old == nil {
			t.Fatal("no rg_login cookie")
		}
		lr := loginRequest{}
		mustJSON(t, body, &lr)
		msg := openLink(t, env, rootID, lr.token(t))
		n := len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, msg.MessageID, buttonData(t, msg, lr.Digits))
		nextCall(t, env.TG, "editMessageText", n)
		if status, _ := poll(t, env, env.Client); status != "confirmed" {
			t.Fatalf("first poll = %q", status)
		}

		replay := &http.Client{Timeout: 30 * time.Second}
		resp, body = do(t, replay, http.MethodPost, env.BaseURL+"/api/auth/login-requests/current/poll",
			map[string]string{"Cookie": "rg_login=" + old.Value})
		if resp.StatusCode != http.StatusOK || !jsonStatus(t, body, "expired") {
			t.Fatalf("replay: %d %s", resp.StatusCode, body)
		}
		if sc := resp.Header.Values("Set-Cookie"); len(sc) != 0 {
			t.Fatalf("replay response sets cookies: %v", sc)
		}
	})

	t.Run("6 expired before click", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		msg := openLink(t, env, rootID, lr.token(t))
		ctx := context.Background()
		keys, err := env.Valkey.Keys(ctx, "rg:login:*").Result()
		if err != nil || len(keys) == 0 {
			t.Fatalf("login keys %v: %v", keys, err)
		}
		if err := env.Valkey.Del(ctx, keys...).Err(); err != nil {
			t.Fatal(err)
		}
		n := len(env.TG.Calls("editMessageText"))
		ans := press(t, env, rootID, msg.MessageID, buttonData(t, msg, lr.Digits))
		if want := botmsg.Text(lang, botmsg.KindExpiredToast, nil); ans.Params["text"] != want {
			t.Fatalf("toast = %q, want %q", ans.Params["text"], want)
		}
		edit := nextCall(t, env.TG, "editMessageText", n)
		assertEdit(t, edit, msg.MessageID, botmsg.KindExpired)
		assertNoButtons(t, edit)
		if status, _ := poll(t, env, env.Client); status != "expired" {
			t.Fatalf("poll = %q, want expired", status)
		}
	})

	t.Run("7 rate limit ignores untrusted X-Forwarded-For", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		for i := 1; i <= 6; i++ {
			hdr := map[string]string{"X-Forwarded-For": "198.51.100." + itoa(i)}
			resp, body := do(t, env.NewBrowser(), http.MethodPost, env.BaseURL+"/api/auth/login-requests", hdr)
			if i <= 5 {
				if resp.StatusCode != http.StatusCreated {
					t.Fatalf("request %d: %d %s", i, resp.StatusCode, body)
				}
				continue
			}
			if resp.StatusCode != http.StatusTooManyRequests {
				t.Fatalf("request 6: %d %s", resp.StatusCode, body)
			}
			if resp.Header.Get("Retry-After") == "" {
				t.Fatal("429 without Retry-After")
			}
		}
	})

	t.Run("8 group start is ignored", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		env.TG.PushMessage(models.ChatTypeGroup, rootID, lang, "/start "+lr.token(t))
		env.TG.PushMessage(models.ChatTypeSupergroup, otherID, lang, "/start "+lr.token(t))
		if got := env.TG.WaitFor("sendMessage", 1, quietWindow); len(got) != 0 {
			t.Fatalf("bot replied in a group: %v", got[0].Params)
		}
		// The group message must not have locked or consumed the request.
		msg := openLink(t, env, rootID, lr.token(t))
		if msg.Params["text"] != confirmText("127.0.0.1", goBrowser) {
			t.Fatalf("private open after group = %q", msg.Params["text"])
		}
		if got := env.TG.Calls("sendMessage"); len(got) != 1 {
			t.Fatalf("sendMessage calls = %d, want 1", len(got))
		}
	})

	t.Run("same account reopens", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		first := openLink(t, env, rootID, lr.token(t))
		edits := len(env.TG.Calls("editMessageText"))
		second := openLink(t, env, rootID, lr.token(t))
		assertEdit(t, nextCall(t, env.TG, "editMessageText", edits), first.MessageID, botmsg.KindContinued)
		if second.Params["text"] != first.Params["text"] || second.MessageID == first.MessageID {
			t.Fatalf("second message = %v", second.Params)
		}
		if buttonData(t, second, lr.Digits) != buttonData(t, first, lr.Digits) {
			t.Fatal("digits changed on reopen")
		}
		n := len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, second.MessageID, buttonData(t, second, lr.Digits))
		nextCall(t, env.TG, "editMessageText", n)
		if status, _ := poll(t, env, env.Client); status != "confirmed" {
			t.Fatalf("poll = %q", status)
		}
	})

	t.Run("same browser restarts", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, nil)
		msg := openLink(t, env, rootID, lr.token(t))
		edits := len(env.TG.Calls("editMessageText"))
		createLogin(t, env, env.Client, nil)
		edit := nextCall(t, env.TG, "editMessageText", edits)
		assertEdit(t, edit, msg.MessageID, botmsg.KindCancelledByRestart)
		assertNoButtons(t, edit)
	})

	t.Run("start without argument", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		env.TG.PushMessage(models.ChatTypePrivate, rootID, lang, "/start")
		msg := nextCall(t, env.TG, "sendMessage", 0)
		if want := botmsg.Text(lang, botmsg.KindIntro, map[string]string{"public_url": env.BaseURL}); msg.Params["text"] != want {
			t.Fatalf("intro = %q, want %q", msg.Params["text"], want)
		}
		assertNoButtons(t, msg)
	})

	t.Run("invalid or expired token", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		for _, tok := range []string{"not-a-token", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
			msg := openLink(t, env, rootID, tok)
			if want := botmsg.Text(lang, botmsg.KindInvalid, nil); msg.Params["text"] != want {
				t.Fatalf("%s: reply = %q, want %q", tok, msg.Params["text"], want)
			}
			assertNoButtons(t, msg)
		}
	})

	t.Run("forged X-Forwarded-For is not shown", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{})
		lr := createLogin(t, env, env.Client, map[string]string{"X-Forwarded-For": "203.0.113.9"})
		msg := openLink(t, env, rootID, lr.token(t))
		if msg.Params["text"] != confirmText("127.0.0.1", goBrowser) {
			t.Fatalf("confirm text = %q", msg.Params["text"])
		}
	})

	t.Run("trusted proxy X-Forwarded-For is used", func(t *testing.T) {
		env := testutil.StartApp(t, testutil.AppOptions{Configure: func(c *config.Config) {
			c.Net.TrustedProxies = []string{"127.0.0.1/32"}
		}})
		lr := createLogin(t, env, env.Client, map[string]string{"X-Forwarded-For": "203.0.113.9"})
		msg := openLink(t, env, rootID, lr.token(t))
		if msg.Params["text"] != confirmText("203.0.113.9", goBrowser) {
			t.Fatalf("confirm text = %q", msg.Params["text"])
		}
		n := len(env.TG.Calls("editMessageText"))
		press(t, env, rootID, msg.MessageID, buttonData(t, msg, lr.Digits))
		nextCall(t, env.TG, "editMessageText", n)
		if status, _ := poll(t, env, env.Client); status != "confirmed" {
			t.Fatalf("poll = %q", status)
		}
		var sessions []store.Session
		if err := env.DB.Find(&sessions).Error; err != nil {
			t.Fatal(err)
		}
		if len(sessions) != 1 || sessions[0].IP != "203.0.113.9" {
			t.Fatalf("sessions = %+v", sessions)
		}
	})
}

// goBrowser is the summary of Go's default User-Agent, which the test clients send.
var goBrowser = clientinfo.Summarize("Go-http-client/1.1")

func loginID(t *testing.T, msg faketg.Call) string {
	t.Helper()
	data := notMeData(t, msg)
	// lg:{id}:x
	if len(data) < 5 {
		t.Fatalf("callback data %q", data)
	}
	return data[3 : len(data)-2]
}

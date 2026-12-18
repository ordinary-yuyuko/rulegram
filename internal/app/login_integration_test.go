//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

const (
	waitTimeout = 10 * time.Second
	lang        = "en"
	rootID      = int64(1)
	otherID     = int64(2)
)

type loginRequest struct {
	DeepLink  string `json:"deep_link"`
	Digits    int    `json:"digits"`
	ExpiresAt string `json:"expires_at"`
}

func (l loginRequest) token(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(l.DeepLink)
	if err != nil {
		t.Fatalf("parse deep_link %q: %v", l.DeepLink, err)
	}
	tok := u.Query().Get("start")
	if len(tok) != 43 {
		t.Fatalf("deep_link %q: start token has %d chars, want 43", l.DeepLink, len(tok))
	}
	return tok
}

func do(t *testing.T, c *http.Client, method, url string, hdr map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func createLogin(t *testing.T, env *testutil.AppEnv, c *http.Client, hdr map[string]string) loginRequest {
	t.Helper()
	resp, body := do(t, c, http.MethodPost, env.BaseURL+"/api/auth/login-requests", hdr)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("createLoginRequest: status %d, body %s", resp.StatusCode, body)
	}
	var lr loginRequest
	if err := json.Unmarshal(body, &lr); err != nil {
		t.Fatalf("decode createLoginRequest %s: %v", body, err)
	}
	return lr
}

func poll(t *testing.T, env *testutil.AppEnv, c *http.Client) (string, *http.Response) {
	t.Helper()
	resp, body := do(t, c, http.MethodPost, env.BaseURL+"/api/auth/login-requests/current/poll", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("poll: status %d, body %s", resp.StatusCode, body)
	}
	var out struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode poll %s: %v", body, err)
	}
	return out.Status, resp
}

func responseCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// nextCall waits for the (n+1)-th call of method, where n is how many there were before the action.
func nextCall(t *testing.T, tg *faketg.Server, method string, n int) faketg.Call {
	t.Helper()
	calls := tg.WaitFor(method, n+1, waitTimeout)
	if len(calls) <= n {
		t.Fatalf("no %s after %d existing calls", method, n)
	}
	return calls[n]
}

// openLink sends /start <token> privately and returns the bot's reply.
func openLink(t *testing.T, env *testutil.AppEnv, from int64, token string) faketg.Call {
	t.Helper()
	n := len(env.TG.Calls("sendMessage"))
	env.TG.PushMessage(models.ChatTypePrivate, from, lang, "/start "+token)
	msg := nextCall(t, env.TG, "sendMessage", n)
	if len(keyboard(t, msg)) > 0 {
		waitRecorded(t, env, msg)
	}
	return msg
}

// faketg records sendMessage before the bot gets the reply and stores the message id, so anything
// that later edits this message (conflict, reopen, restart) must wait until the id is in Valkey.
func waitRecorded(t *testing.T, env *testutil.AppEnv, msg faketg.Call) {
	t.Helper()
	key := kv.LoginKey(loginID(t, msg))
	want := strconv.Itoa(msg.MessageID)
	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		got, err := env.Valkey.HGet(context.Background(), key, "tg_message_id").Result()
		if err == nil && got == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("message %d never recorded on %s", msg.MessageID, key)
}

func keyboard(t *testing.T, c faketg.Call) [][]models.InlineKeyboardButton {
	t.Helper()
	raw := c.Params["reply_markup"]
	if raw == "" {
		return nil
	}
	var kb models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(raw), &kb); err != nil {
		t.Fatalf("decode reply_markup %s: %v", raw, err)
	}
	return kb.InlineKeyboard
}

// buttonData returns the callback_data of the digit button with the given number.
func buttonData(t *testing.T, c faketg.Call, digits int) string {
	t.Helper()
	want := twoDigits(digits)
	for _, row := range keyboard(t, c) {
		for _, b := range row {
			if b.Text == want {
				return b.CallbackData
			}
		}
	}
	t.Fatalf("no button %s in %s", want, c.Params["reply_markup"])
	return ""
}

func wrongButtonData(t *testing.T, c faketg.Call, digits int) string {
	t.Helper()
	kb := keyboard(t, c)
	if len(kb) == 0 {
		t.Fatal("confirm message has no keyboard")
	}
	for _, b := range kb[0] {
		if b.Text != twoDigits(digits) {
			return b.CallbackData
		}
	}
	t.Fatal("no wrong digit button")
	return ""
}

func notMeData(t *testing.T, c faketg.Call) string {
	t.Helper()
	kb := keyboard(t, c)
	if len(kb) != 2 || len(kb[1]) != 1 {
		t.Fatalf("keyboard layout: %s", c.Params["reply_markup"])
	}
	return kb[1][0].CallbackData
}

func twoDigits(n int) string {
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}

// press clicks a button and returns the answerCallbackQuery call, which the bot always sends first.
func press(t *testing.T, env *testutil.AppEnv, from int64, msgID int, data string) faketg.Call {
	t.Helper()
	n := len(env.TG.Calls("answerCallbackQuery"))
	env.TG.PushCallback(from, msgID, data)
	return nextCall(t, env.TG, "answerCallbackQuery", n)
}

func confirmText(ip, browser string) string {
	return botmsg.Text(lang, botmsg.KindConfirm, map[string]string{"ip": ip, "browser": browser})
}

// login runs the whole flow for tgID with client c and returns the session cookie value.
func login(t *testing.T, env *testutil.AppEnv, c *http.Client, tgID int64) string {
	t.Helper()
	lr := createLogin(t, env, c, nil)
	msg := openLink(t, env, tgID, lr.token(t))
	n := len(env.TG.Calls("editMessageText"))
	press(t, env, tgID, msg.MessageID, buttonData(t, msg, lr.Digits))
	nextCall(t, env.TG, "editMessageText", n)
	status, resp := poll(t, env, c)
	ck := responseCookie(resp, "rg_session")
	if status != "confirmed" || ck == nil {
		t.Fatalf("poll after confirm: status %q, rg_session %v", status, ck)
	}
	return ck.Value
}

func TestLoginEndToEnd(t *testing.T) {
	env := testutil.StartApp(t, testutil.AppOptions{})
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	lr := createLogin(t, env, env.Client, map[string]string{"User-Agent": ua})
	if !strings.HasPrefix(lr.DeepLink, "https://t.me/"+faketg.BotUsername+"?start=") {
		t.Fatalf("deep_link = %q", lr.DeepLink)
	}

	msg := openLink(t, env, rootID, lr.token(t))
	if want := confirmText("127.0.0.1", "Chrome · Windows"); msg.Params["text"] != want {
		t.Fatalf("confirm text = %q, want %q", msg.Params["text"], want)
	}
	if !strings.Contains(msg.Params["text"], "127.0.0.1") || !strings.Contains(msg.Params["text"], "Chrome · Windows") {
		t.Fatalf("confirm text lacks ip or browser: %q", msg.Params["text"])
	}
	kb := keyboard(t, msg)
	if len(kb) != 2 || len(kb[0]) != 3 || len(kb[1]) != 1 {
		t.Fatalf("keyboard layout: %s", msg.Params["reply_markup"])
	}
	if got := kb[1][0].Text; got != botmsg.Text(lang, botmsg.KindNotMeButton, nil) {
		t.Fatalf("last button = %q", got)
	}
	correct := 0
	for _, b := range kb[0] {
		if b.Text == twoDigits(lr.Digits) {
			correct++
		}
	}
	if correct != 1 {
		t.Fatalf("%d buttons show digits %d: %s", correct, lr.Digits, msg.Params["reply_markup"])
	}

	n := len(env.TG.Calls("editMessageText"))
	press(t, env, rootID, msg.MessageID, buttonData(t, msg, lr.Digits))
	edit := nextCall(t, env.TG, "editMessageText", n)
	if want := botmsg.Text(lang, botmsg.KindSuccess, map[string]string{"public_url": env.BaseURL}); edit.Params["text"] != want {
		t.Fatalf("edited text = %q, want %q", edit.Params["text"], want)
	}

	status, resp := poll(t, env, env.Client)
	if status != "confirmed" {
		t.Fatalf("poll status = %q", status)
	}
	if responseCookie(resp, "rg_session") == nil {
		t.Fatalf("poll response has no rg_session cookie: %v", resp.Header.Values("Set-Cookie"))
	}

	resp, body := do(t, env.Client, http.MethodGet, env.BaseURL+"/api/me", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("getMe: status %d, body %s", resp.StatusCode, body)
	}
	var me struct {
		TelegramID  int64  `json:"telegram_id"`
		DisplayName string `json:"display_name"`
		IsRoot      bool   `json:"is_root"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		t.Fatal(err)
	}
	if me.TelegramID != rootID || !me.IsRoot || me.DisplayName != "u1" {
		t.Fatalf("getMe = %+v", me)
	}
}

func mustJSON(t *testing.T, body []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(body, v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
}

func jsonStatus(t *testing.T, body []byte, want string) bool {
	t.Helper()
	var out struct {
		Status string `json:"status"`
	}
	mustJSON(t, body, &out)
	return out.Status == want
}

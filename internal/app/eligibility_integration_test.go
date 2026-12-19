//go:build integration

package app_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

const (
	elGroup    = int64(-1001)
	elOther    = int64(-1002)
	elOwner    = int64(10)
	elAdmin    = int64(11)
	elOutsider = int64(12)
	elRefresh  = 5 * time.Minute
)

type elEnv struct {
	*testutil.AppEnv
	offset atomic.Int64
	root   *http.Client
}

func (e *elEnv) advance(d time.Duration) { e.offset.Add(int64(d)) }

func startEligibility(t *testing.T) *elEnv {
	t.Helper()
	e := &elEnv{}
	e.AppEnv = testutil.StartApp(t, testutil.AppOptions{
		TuneGroups: func(o *groups.Options) {
			o.AdminRefresh = elRefresh
			o.Clock = func() time.Time { return time.Now().Add(time.Duration(e.offset.Load())) }
		},
	})
	e.root = e.NewBrowser()
	login(t, e.AppEnv, e.root, rootID)
	return e
}

// joinGroup lets the bot into a supergroup owned by elOwner with elAdmin as administrator and waits
// until the group and its admin list are recorded.
func (e *elEnv) joinGroup(t *testing.T, chatID int64) {
	t.Helper()
	e.TG.NewGroup(chatID, "g"+strconv.FormatInt(-chatID, 10), models.ChatTypeSupergroup)
	e.TG.AddMember(chatID, elOwner, models.ChatMemberTypeOwner)
	e.TG.AddMember(chatID, elAdmin, models.ChatMemberTypeAdministrator)
	e.TG.AddBot(chatID, elOwner)
	e.TG.SetBotAdmin(chatID, true)
	e.waitGroup(t, chatID, func(g *store.Group) bool {
		if g.BotStatus != store.BotStatusPresent || g.AdminsSyncedAt == nil {
			return false
		}
		_, err := store.GetGroupAdmin(context.Background(), e.DB, g.ID, elAdmin)
		return err == nil
	})
}

func (e *elEnv) waitGroup(t *testing.T, chatID int64, ok func(*store.Group) bool) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		g, err := store.GetGroupByChatID(context.Background(), e.DB, chatID)
		if err == nil && ok(g) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("group %d never reached the expected state", chatID)
}

func (e *elEnv) rootDo(t *testing.T, method, path, body string) {
	t.Helper()
	req, err := http.NewRequest(method, e.BaseURL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.root.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		t.Fatalf("%s %s: status %d, body %s", method, path, resp.StatusCode, b)
	}
}

func (e *elEnv) allowlistMode(t *testing.T) {
	t.Helper()
	e.rootDo(t, http.MethodPut, "/api/root/access-mode", `{"mode":"allowlist"}`)
}

func (e *elEnv) loginNotEligible(t *testing.T, c *http.Client, tgID int64) {
	t.Helper()
	lr := createLogin(t, e.AppEnv, c, nil)
	msg := openLink(t, e.AppEnv, tgID, lr.token(t))
	n := len(e.TG.Calls("editMessageText"))
	press(t, e.AppEnv, tgID, msg.MessageID, buttonData(t, msg, lr.Digits))
	edit := nextCall(t, e.TG, "editMessageText", n)
	if want := botmsg.Text(lang, botmsg.KindNotEligible, nil); edit.Params["text"] != want {
		t.Fatalf("edited text = %q, want %q", edit.Params["text"], want)
	}
	if len(keyboard(t, edit)) != 0 {
		t.Fatalf("buttons not removed: %s", edit.Params["reply_markup"])
	}
	for range 2 {
		status, resp := poll(t, e.AppEnv, c)
		if status != "not_eligible" || responseCookie(resp, "rg_session") != nil {
			t.Fatalf("poll: status %q, Set-Cookie %v", status, resp.Header.Values("Set-Cookie"))
		}
	}
}

func me(t *testing.T, e *elEnv, c *http.Client) *http.Response {
	t.Helper()
	resp, _ := do(t, c, http.MethodGet, e.BaseURL+"/api/me", nil)
	return resp
}

// expectRevoked waits until the next request fails because the login eligibility is gone, then
// checks the session was deleted and the cookie cleared.
func (e *elEnv) expectRevoked(t *testing.T, c *http.Client, tgID int64) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	var resp *http.Response
	for {
		resp = me(t, e, c)
		if resp.StatusCode != http.StatusOK || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("X-Rulegram-Reason") != "not_eligible" {
		t.Fatalf("status %d, reason %q", resp.StatusCode, resp.Header.Get("X-Rulegram-Reason"))
	}
	if ck := responseCookie(resp, "rg_session"); ck == nil || ck.MaxAge >= 0 {
		t.Fatalf("rg_session not cleared: %v", resp.Header.Values("Set-Cookie"))
	}
	var n int64
	err := e.DB.Model(&store.Session{}).
		Joins("JOIN users ON users.id = sessions.user_id").
		Where("users.telegram_id = ?", tgID).Count(&n).Error
	if err != nil || n != 0 {
		t.Fatalf("sessions left for %d: %d %v", tgID, n, err)
	}
	if resp := me(t, e, c); resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("X-Rulegram-Reason") != "" {
		t.Fatalf("after revoke: status %d, reason %q", resp.StatusCode, resp.Header.Get("X-Rulegram-Reason"))
	}
}

func TestEligibilityOpenModeAnyoneLogsIn(t *testing.T) {
	e := startEligibility(t)
	login(t, e.AppEnv, e.NewBrowser(), elOutsider)
}

func TestEligibilityNotEligibleLogin(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.joinGroup(t, elOther)
	e.allowlistMode(t)
	e.rootDo(t, http.MethodDelete, "/api/root/allowlist/"+strconv.FormatInt(elOther, 10), "")
	e.waitGroup(t, elOther, func(g *store.Group) bool { return g.BotStatus != store.BotStatusPresent })

	e.loginNotEligible(t, e.NewBrowser(), elOutsider)
	e.TG.AddMemberSilently(elOther, elOutsider, models.ChatMemberTypeOwner)
	e.loginNotEligible(t, e.NewBrowser(), elOutsider)
}

// Each test stays under the per-IP limit of 5 login requests a minute.
func TestEligibilityAllowlistedAdminsLogIn(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	login(t, e.AppEnv, e.NewBrowser(), elAdmin)
	login(t, e.AppEnv, e.NewBrowser(), elOwner)
	login(t, e.AppEnv, e.NewBrowser(), rootID)
}

func TestEligibilityAdminDemoted(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	c := e.NewBrowser()
	login(t, e.AppEnv, c, elAdmin)
	if resp := me(t, e, c); resp.StatusCode != http.StatusOK {
		t.Fatalf("me: %d", resp.StatusCode)
	}
	e.TG.SetMemberStatus(elGroup, elAdmin, models.ChatMemberTypeMember)
	e.expectRevoked(t, c, elAdmin)
}

func TestEligibilityMissedChatMemberUpdate(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	c := e.NewBrowser()
	login(t, e.AppEnv, c, elAdmin)
	e.TG.SetMemberStatusSilently(elGroup, elAdmin, models.ChatMemberTypeMember)
	if resp := me(t, e, c); resp.StatusCode != http.StatusOK {
		t.Fatalf("me before refresh interval: %d", resp.StatusCode)
	}
	e.advance(elRefresh + time.Second)
	e.expectRevoked(t, c, elAdmin)
}

func TestEligibilityRemovedFromAllowlist(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	c := e.NewBrowser()
	login(t, e.AppEnv, c, elAdmin)
	e.rootDo(t, http.MethodDelete, "/api/root/allowlist/"+strconv.FormatInt(elGroup, 10), "")
	e.expectRevoked(t, c, elAdmin)
}

func TestEligibilityBotKicked(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	c := e.NewBrowser()
	login(t, e.AppEnv, c, elOwner)
	e.TG.KickBot(elGroup, elOwner)
	e.expectRevoked(t, c, elOwner)
}

func TestEligibilityLoginRefreshesAdmins(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	e.TG.AddMemberSilently(elGroup, elOutsider, models.ChatMemberTypeAdministrator)
	e.advance(elRefresh + time.Second)
	c := e.NewBrowser()
	login(t, e.AppEnv, c, elOutsider)
	if resp := me(t, e, c); resp.StatusCode != http.StatusOK {
		t.Fatalf("me: %d", resp.StatusCode)
	}
}

func TestEligibilityUnknown(t *testing.T) {
	e := startEligibility(t)
	e.joinGroup(t, elGroup)
	e.allowlistMode(t)
	c := e.NewBrowser()
	login(t, e.AppEnv, c, elAdmin)

	e.TG.FailNext("getChatAdministrators", elGroup, 1000, http.StatusInternalServerError, 0)
	e.advance(3*elRefresh + time.Second)
	if resp := me(t, e, c); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("me: status %d, want 503", resp.StatusCode)
	}
	if resp := me(t, e, c); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("session should be kept: status %d", resp.StatusCode)
	}

	c2 := e.NewBrowser()
	lr := createLogin(t, e.AppEnv, c2, nil)
	msg := openLink(t, e.AppEnv, elOwner, lr.token(t))
	edits := len(e.TG.Calls("editMessageText"))
	sends := len(e.TG.Calls("sendMessage"))
	ans := press(t, e.AppEnv, elOwner, msg.MessageID, buttonData(t, msg, lr.Digits))
	retry := nextCall(t, e.TG, "sendMessage", sends)
	if want := botmsg.Text(lang, botmsg.KindEligibilityUnknown, nil); retry.Params["text"] != want {
		t.Fatalf("retry text = %q, want %q", retry.Params["text"], want)
	}
	if retry.At.Before(ans.At) {
		t.Fatal("retry message sent before answerCallbackQuery")
	}
	if retry.Params["reply_markup"] != "" {
		t.Fatalf("retry message has buttons: %s", retry.Params["reply_markup"])
	}
	if got := len(e.TG.Calls("editMessageText")); got != edits {
		t.Fatalf("original message edited")
	}
	if status, resp := poll(t, e.AppEnv, c2); status != "pending" || responseCookie(resp, "rg_session") != nil {
		t.Fatalf("poll: status %q", status)
	}
}

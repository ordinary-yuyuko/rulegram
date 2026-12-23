//go:build integration

package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/botmsg"
	"github.com/madousho-ai/rulegram/internal/config"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil"
	"github.com/madousho-ai/rulegram/internal/testutil/faketg"
	"github.com/madousho-ai/rulegram/internal/userbots"
)

type ubE2E struct {
	*gcEnv
	logs *msLog
}

func ubStart(t *testing.T, opts testutil.AppOptions) *ubE2E {
	t.Helper()
	logs := &msLog{}
	if opts.LogWriter == nil {
		opts.LogWriter = logs
	}
	if opts.UserBotSettings == nil {
		s := userbots.DefaultSettings()
		s.RegisterPerMinute = 60
		opts.UserBotSettings = &s
	}
	env := testutil.StartApp(t, opts)
	e := &ubE2E{gcEnv: &gcEnv{groupsEnv: &groupsEnv{AppEnv: env}}, logs: logs}
	e.root = browserFor(t, env, rootID)
	env.TG.WaitFor("getUpdates", 1, waitTimeout)
	return e
}

func ubTraceLogs(c *config.Config) { c.Log.Level = "trace" }

func ubToken(id int64, salt string) string {
	return fmt.Sprintf("%d:AAH%s%029d", id, salt, id)
}

func ubName(id int64) string { return "b" + strconv.FormatInt(id, 10) + "_bot" }

func (e *ubE2E) newBot(id int64, salt string) string {
	tok := ubToken(id, salt)
	e.TG.RegisterBot(faketg.BotSpec{Token: tok, ID: id, Username: ubName(id)})
	return tok
}

func (e *ubE2E) forward(t *testing.T, from int64, tok string) string {
	t.Helper()
	n := len(e.TG.Sent(from))
	e.TG.PushBotFatherForward(from, faketg.BotFatherNewBotText("x_bot", tok))
	return e.replyAfter(t, from, n)
}

func (e *ubE2E) replyAfter(t *testing.T, from int64, n int) string {
	t.Helper()
	var got []faketg.SentMessage
	eventually(t, fmt.Sprintf("main bot reply to %d", from), func() bool {
		got = e.TG.Sent(from)
		return len(got) > n
	})
	return got[n].Text
}

func ubText(kind botmsg.MessageKind, args map[string]string) string {
	return botmsg.Text("", kind, args)
}

func (e *ubE2E) register(t *testing.T, owner, id int64) string {
	t.Helper()
	tok := e.newBot(id, "")
	if r := e.forward(t, owner, tok); r != ubText(botmsg.KindRegRegistered, map[string]string{"username": ubName(id)}) {
		t.Fatalf("register %d: reply %q", id, r)
	}
	e.TG.WaitForToken(tok, "getUpdates", 1, waitTimeout)
	if len(e.TG.CallsFor(tok, "getUpdates")) == 0 {
		t.Fatalf("bot %d never polled", id)
	}
	return tok
}

func (e *ubE2E) bot(t *testing.T, id int64) *store.UserBot {
	t.Helper()
	b, err := store.GetUserBot(context.Background(), e.DB, id)
	if err != nil {
		t.Fatalf("user bot %d: %v", id, err)
	}
	return b
}

func (e *ubE2E) noBot(t *testing.T, id int64) {
	t.Helper()
	if _, err := store.GetUserBot(context.Background(), e.DB, id); err == nil {
		t.Fatalf("user bot %d registered", id)
	}
}

func (e *ubE2E) bind(t *testing.T, gid, botID int64) {
	t.Helper()
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		return store.SetServiceBot(context.Background(), tx, gid, store.ServiceBotKindUser, botID, time.Now().UTC())
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (e *ubE2E) join(tok string, chat, by int64) {
	e.TG.SetBotStatusFor(tok, chat, by, models.ChatMemberTypeAdministrator, true)
}

func (e *ubE2E) group(t *testing.T, gid int64) *store.Group {
	t.Helper()
	var g store.Group
	if err := e.DB.Where("id = ?", gid).Take(&g).Error; err != nil {
		t.Fatal(err)
	}
	return &g
}

func (e *ubE2E) serving(t *testing.T, c *http.Client, gid int64) (bool, string) {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(gid), nil)
	r.want(t, "getGroup", http.StatusOK)
	var out gsbGroupJSON
	mustJSON(t, r.body, &out)
	return out.Serving, gsbStr(out.NotServingReason)
}

func (e *ubE2E) waitServing(t *testing.T, c *http.Client, gid int64, want bool, reason string) {
	t.Helper()
	eventually(t, fmt.Sprintf("group %d serving %v %q", gid, want, reason), func() bool {
		s, r := e.serving(t, c, gid)
		return s == want && r == reason
	})
}

type ubMyBotJSON struct {
	BotID       int64  `json:"bot_id"`
	State       string `json:"state"`
	GroupsInUse int    `json:"groups_in_use"`
	Chats       []struct {
		ChatID        int64   `json:"chat_id"`
		GroupID       *int64  `json:"group_id"`
		Status        string  `json:"status"`
		InUse         bool    `json:"in_use"`
		Allowed       bool    `json:"allowed"`
		AutoOffReason *string `json:"auto_off_reason"`
		Unavailable   *string `json:"unavailable"`
	} `json:"chats"`
}

func (e *ubE2E) myBot(t *testing.T, c *http.Client, id int64) ubMyBotJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/my/bots/"+strconv.FormatInt(id, 10), nil)
	r.want(t, "getMyBot", http.StatusOK)
	var out ubMyBotJSON
	mustJSON(t, r.body, &out)
	return out
}

func (e *ubE2E) setGrant(t *testing.T, c *http.Client, id, gid int64, allowed bool) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPut, "/api/my/bots/"+strconv.FormatInt(id, 10)+"/grant", map[string]any{"group_id": gid, "allowed": allowed})
}

func (e *ubE2E) noLeak(t *testing.T, toks ...string) {
	t.Helper()
	logs := e.logs.String()
	for _, tok := range toks {
		if strings.Contains(logs, tok) {
			t.Fatalf("token %s… in the logs", tok[:12])
		}
		if _, secret, _ := strings.Cut(tok, ":"); strings.Contains(logs, secret) {
			t.Fatalf("token secret of %s… in the logs", tok[:12])
		}
	}
}

func TestGSBUS1RegisterKeepsTokenSecret(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{Configure: ubTraceLogs})
	const owner = int64(2101)
	owc := browserFor(t, e.AppEnv, owner)
	tok := e.register(t, owner, 7101)
	if b := e.bot(t, 7101); b.OwnerTgID != owner || b.TokenState != store.UserBotTokenOK || b.Username != ubName(7101) {
		t.Fatalf("bot row %+v", b)
	}

	bad := ubToken(7102, "")
	if r := e.forward(t, owner, bad); r != ubText(botmsg.KindRegTokenInvalid, nil) {
		t.Fatalf("unknown token: %q", r)
	}
	n := len(e.TG.Sent(owner))
	e.TG.PushHiddenForward(owner, "BotFather", faketg.BotFatherTokenText(bad))
	if r := e.replyAfter(t, owner, n); r != ubText(botmsg.KindRegHiddenOrigin, nil) {
		t.Fatalf("hidden: %q", r)
	}
	e.TG.FailNextWith("getUpdates", 0, 1, http.StatusBadRequest, "Bad Request: can't parse update "+tok)
	e.TG.WaitFor("getUpdates", len(e.TG.Calls("getUpdates"))+2, waitTimeout)

	for _, c := range []*http.Client{owc, e.root} {
		for _, p := range []string{"/api/my/bots", "/api/my/bots/7101", "/api/root/bots", "/api/root/bot-registrants/" + strconv.FormatInt(owner, 10)} {
			r := e.call(t, c, http.MethodGet, p, nil)
			if (c == e.root) != strings.HasPrefix(p, "/api/root/") && p != "/api/my/bots" {
				r.want(t, p, http.StatusNotFound)
				continue
			}
			r.want(t, p, http.StatusOK)
			if body := string(r.body); strings.Contains(body, tok) || strings.Contains(body, `"token"`) {
				t.Fatalf("%s leaks the token: %s", p, body)
			}
		}
	}
	gsbSettle(t, e.AppEnv)
	e.noLeak(t, tok, bad)
}

func TestGSBUS1Rejections(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const (
		owner    = int64(2201)
		stranger = int64(2202)
		banned   = int64(2203)
	)
	browserFor(t, e.AppEnv, owner)
	browserFor(t, e.AppEnv, banned)
	tok := e.newBot(7201, "")
	polls := func() int { return len(e.TG.CallsFor(tok, "getUpdates")) }

	if r := e.forward(t, stranger, tok); r != ubText(botmsg.KindRegNoAccount, nil) {
		t.Fatalf("never logged in: %q", r)
	}
	n := len(e.TG.Sent(owner))
	e.TG.PushHiddenForward(owner, "BotFather", faketg.BotFatherTokenText(tok))
	if r := e.replyAfter(t, owner, n); r != ubText(botmsg.KindRegHiddenOrigin, nil) {
		t.Fatalf("hidden: %q", r)
	}
	n = len(e.TG.Sent(owner))
	e.TG.PushForward(owner, models.MessageOrigin{Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{
		Type: models.MessageOriginTypeUser, Date: int(time.Now().Unix()), SenderUser: models.User{ID: 555, FirstName: "Mallory", Username: "mallory"},
	}}, faketg.BotFatherTokenText(tok))
	if r := e.replyAfter(t, owner, n); r != ubText(botmsg.KindRegNotBotFather, nil) {
		t.Fatalf("not BotFather: %q", r)
	}
	n = len(e.TG.Sent(owner))
	e.TG.PushMessage(models.ChatTypePrivate, owner, "", faketg.BotFatherTokenText(tok))
	if r := e.replyAfter(t, owner, n); r != ubText(botmsg.KindRegNotBotFather, nil) || strings.Contains(r, tok) {
		t.Fatalf("hand-typed: %q", r)
	}
	mainTok := strconv.FormatInt(faketg.BotID, 10) + ":AAH" + strings.Repeat("m", 32)
	if r := e.forward(t, owner, mainTok); r != ubText(botmsg.KindRegMainBot, nil) {
		t.Fatalf("main bot token: %q", r)
	}
	e.call(t, e.root, http.MethodPut, "/api/root/bot-registrants/"+strconv.FormatInt(banned, 10), map[string]any{"banned": true, "bot_limit": nil}).
		want(t, "ban", http.StatusOK)
	if r := e.forward(t, banned, tok); r != ubText(botmsg.KindRegBanned, nil) {
		t.Fatalf("banned: %q", r)
	}
	if r := e.forward(t, owner, ubToken(7202, "")); r != ubText(botmsg.KindRegTokenInvalid, nil) {
		t.Fatalf("token invalid: %q", r)
	}
	gsbSettle(t, e.AppEnv)
	e.noBot(t, 7201)
	e.noBot(t, 7202)
	if polls() != 0 {
		t.Fatalf("rejected bot polled %d times", polls())
	}
}

func TestGSBUS1SameTokenAndChatsBefore(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const owner, chat = int64(2301), int64(-1002301)
	owc := browserFor(t, e.AppEnv, owner)
	g := gsbJoin(t, e.AppEnv, chat, owner)
	tok := e.newBot(7301, "")
	e.TG.SetBotStatusFor(tok, chat, owner, models.ChatMemberTypeAdministrator, false)

	if r := e.forward(t, owner, tok); !strings.Contains(r, ubName(7301)) {
		t.Fatalf("register: %q", r)
	}
	rev := e.bot(t, 7301).TokenRev
	eventually(t, "probed chat on the detail page", func() bool {
		for _, c := range e.myBot(t, owc, 7301).Chats {
			if c.ChatID == chat && c.GroupID != nil && *c.GroupID == g.ID && c.Allowed {
				return true
			}
		}
		return false
	})
	today := func() int {
		r := e.call(t, e.root, http.MethodGet, "/api/root/bot-registrants/"+strconv.FormatInt(owner, 10), nil)
		r.want(t, "getBotRegistrant", http.StatusOK)
		var v struct {
			RegisteredToday int `json:"registered_today"`
		}
		mustJSON(t, r.body, &v)
		return v.RegisteredToday
	}
	before := today()
	if r := e.forward(t, owner, tok); r != ubText(botmsg.KindRegAlreadyRegistered, map[string]string{"username": ubName(7301)}) {
		t.Fatalf("same token: %q", r)
	}
	if e.bot(t, 7301).TokenRev != rev || today() != before {
		t.Fatal("same token changed token_rev or the day's count")
	}
}

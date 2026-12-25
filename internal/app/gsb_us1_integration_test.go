//go:build integration

package app_test

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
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

func gsbActChain(profile bool) map[string]any {
	dm := m5DM("dm1", "admins", nil, "有人发广告")
	dm["ref"] = "dm1"
	del := m5Action("del1", "delete_message", "del1", nil)
	ns := []any{plSource(false, false, profile), del, gsbSend("m1", "已处理"), dm, plRecord("")}
	es := []any{edge("x1", "src", "del1"), msLink("x2", "src", "message", "del1", "message"), edge("x3", "del1", "m1"), edge("x4", "m1", "dm1"), edge("x5", "dm1", "r1")}
	return graph2(ns, es)
}

func TestGSBUS1UserBotDoesTheWork(t *testing.T) {
	const chat, x = int64(-1003601), int64(7611)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	e.only(t, gsbActChain(true))
	dmsBefore := len(e.TG.Sent(groupAdminID))
	mainSends := gsbMainCalls(e, "sendMessage", chat)

	e.push(models.Message{ID: 36001, Text: "广告"})
	e.latest(t, 1)
	e.WaitIdle(t)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 1 {
		t.Fatalf("records %d, want one task for one message", len(rs))
	}
	if n := gsbCalls(e, xTok, "deleteMessage", chat); n != 1 {
		t.Fatalf("deleteMessage by X %d", n)
	}
	if n := gsbCalls(e, xTok, "sendMessage", chat); n != 1 {
		t.Fatalf("sendMessage by X %d", n)
	}
	if len(e.TG.SentBy(xTok, groupAdminID)) != 1 || len(e.TG.Sent(groupAdminID)) != dmsBefore {
		t.Fatalf("dm: by X %d, by main %d → %d", len(e.TG.SentBy(xTok, groupAdminID)), dmsBefore, len(e.TG.Sent(groupAdminID)))
	}
	if gsbMainCalls(e, "deleteMessage", chat) != 0 || gsbMainCalls(e, "sendMessage", chat) != mainSends {
		t.Fatal("main bot acted in a group served by X")
	}

	r := gsbRecords(t, e.AppEnv, chat)[0]
	if r.BotID == nil || *r.BotID != x || r.BotOwnerTgID == nil || *r.BotOwnerTgID != groupOwnerID {
		t.Fatalf("record bot %v owner %v", r.BotID, r.BotOwnerTgID)
	}
	if !strings.Contains(r.Trace, fmt.Sprintf(`"bot":{"id":%d,"owner_tg_id":%d}`, x, groupOwnerID)) {
		t.Fatalf("trace without bot: %s", r.Trace)
	}
	ls := gsbActionLogs(t, e.AppEnv, chat)
	if len(ls) < 3 {
		t.Fatalf("action logs %+v", ls)
	}
	for _, l := range ls {
		if l.BotID == nil || *l.BotID != x || l.BotOwnerTgID == nil || *l.BotOwnerTgID != groupOwnerID {
			t.Fatalf("action log %s bot %v owner %v", l.Action, l.BotID, l.BotOwnerTgID)
		}
	}
}

func TestGSBUS1OneTaskPerEvent(t *testing.T) {
	const chat, x = int64(-1003602), int64(7621)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	e.only(t, plGraph(plSource(true, false, false), plRecord("")))
	e.create(t, e.joinChain("join", false))

	e.push(models.Message{ID: 36011, Text: "hello"})
	e.WaitRecords(t, e.gid, 1, plWait)
	e.TG.PushGroupEdit(chat, models.Message{ID: 36011, Text: "hello edited", From: plFrom(plMemberID, "Dee")}, int(time.Now().Unix()))
	e.WaitRecords(t, e.gid, 2, plWait)
	e.TG.JoinMember(chat, 36099, faketg.JoinOptions{})
	e.WaitRecords(t, e.gid, 3, plWait)
	e.WaitIdle(t)

	rs := gsbRecords(t, e.AppEnv, chat)
	if len(rs) != 3 {
		t.Fatalf("records %d, want message, edit and join once each", len(rs))
	}
	for _, r := range rs {
		if r.BotID == nil || *r.BotID != x {
			t.Fatalf("record %d by bot %v", r.ID, r.BotID)
		}
	}
	if n := len(e.TG.CallsFor(xTok, "getUpdates")); n == 0 {
		t.Fatal("X never polled")
	}
}

func TestGSBUS1ServiceMessageDeletedByServiceBot(t *testing.T) {
	const chat, x = int64(-1003603), int64(7631)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	e.m5Settings(t, e.owner, []string{"join"}, false)

	id := e.TG.PushServiceMessage(chat, faketg.ServiceJoin, 36101)
	eventually(t, "service message deleted", func() bool { return gsbCalls(e, xTok, "deleteMessage", chat) == 1 })
	e.WaitIdle(t)
	if gsbMainCalls(e, "deleteMessage", chat) != 0 {
		t.Fatal("main bot deleted the service message too")
	}
	if e.TG.HasMessage(chat, id) {
		t.Fatal("service message still there")
	}
	if ls := gsbActionLogs(t, e.AppEnv, chat); len(ls) != 1 || ls[0].BotID == nil || *ls[0].BotID != x {
		t.Fatalf("action logs %+v", ls)
	}
}

func TestGSBUS1MainBotRowsAndListItems(t *testing.T) {
	const chat, other, x = int64(-1003604), int64(-1003605), int64(7641)
	e, ub := gsbPipeline(t, chat, nil)
	gsbServe(t, e, ub, groupOwnerID, x)
	g := m5Simple(m5Action("del1", "delete_message", "del1", nil), "message", "message", plRecord(""))
	e.only(t, g)
	sub := e.m5Sub(t, other, models.ChatTypeSupergroup)
	sub.only(t, g)

	e.push(models.Message{ID: 36201, Text: "x"})
	sub.push(models.Message{ID: 36202, Text: "main"})
	e.WaitRecords(t, e.gid, 1, plWait)
	e.WaitRecords(t, sub.gid, 1, plWait)
	e.WaitIdle(t)

	mr := gsbRecords(t, e.AppEnv, other)
	ml := gsbActionLogs(t, e.AppEnv, other)
	if len(mr) != 1 || mr[0].BotID == nil || *mr[0].BotID != faketg.BotID || mr[0].BotOwnerTgID != nil {
		t.Fatalf("main bot record %+v", mr)
	}
	if len(ml) != 1 || ml[0].BotID == nil || *ml[0].BotID != faketg.BotID || ml[0].BotOwnerTgID != nil {
		t.Fatalf("main bot action log %+v", ml)
	}

	for _, path := range []string{"/records", "/action-logs"} {
		items := gsbListBots(t, e, path).Items
		if len(items) == 0 || items[0].Bot == nil || items[0].Bot.ID != x || items[0].Bot.IsInstance || gsbStr(items[0].Bot.Username) != ubName(x) ||
			items[0].Bot.Owner == nil || items[0].Bot.Owner.TelegramID != groupOwnerID {
			t.Fatalf("%s items %+v", path, items)
		}
		mainItems := gsbListBots(t, sub, path).Items
		if len(mainItems) == 0 || mainItems[0].Bot == nil || mainItems[0].Bot.ID != faketg.BotID || !mainItems[0].Bot.IsInstance || mainItems[0].Bot.Owner != nil {
			t.Fatalf("%s main bot items %+v", path, mainItems)
		}
	}
	r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records/"+gcIDs(gsbRecords(t, e.AppEnv, chat)[0].ID), nil)
	r.want(t, "getExecutionRecord", http.StatusOK)
	var detail struct {
		Bot *gsbBotJSON `json:"bot"`
	}
	mustJSON(t, r.body, &detail)
	if detail.Bot == nil || detail.Bot.ID != x {
		t.Fatalf("record detail %s", r.body)
	}

	e.call(t, e.owner, http.MethodDelete, "/api/my/bots/"+strconv.FormatInt(x, 10), nil).want(t, "deleteMyBot", http.StatusNoContent)
	for _, path := range []string{"/records", "/action-logs"} {
		items := gsbListBots(t, e, path).Items
		if len(items) == 0 || items[0].Bot == nil || items[0].Bot.ID != x || items[0].Bot.Username != nil {
			t.Fatalf("%s after delete %+v", path, items)
		}
	}
}

func TestGSBUS1SharedPoolAndProfileCache(t *testing.T) {
	const chat, other, x, y = int64(-1003606), int64(-1003607), int64(7651), int64(7652)
	e, ub := gsbPipeline(t, chat, nil)
	m55Grants(t, e, e.root, map[string]bool{"images": true, "references": true, "image_storage": true}).want(t, "setGrantDefaults", http.StatusOK)
	m55AllowImages(t, e, e.jev)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	sub := e.m5Sub(t, other, models.ChatTypeSupergroup)
	yTok := gsbServe(t, sub, ub, groupOwnerID, y)
	src := m55Source("message", map[string]bool{"images": true, "references": true, "sender_profile": true})
	e.only(t, e.m55StoredChain(src, "stored"))
	sub.only(t, sub.m55StoredChain(src, "stored"))
	png := m55PNG(t, 300, 200)
	e.TG.AddFileFor(xTok, "pool-a", "pool-u", png)
	e.TG.AddFileFor(yTok, "pool-b", "pool-u", png)
	e.TG.SetChatUsername(-1007101, "gsb_ref")

	pa := models.Message{ID: 36301, Caption: "看 @gsb_ref", Photo: []models.PhotoSize{{FileID: "pool-a", FileUniqueID: "pool-u", Width: 300, Height: 200}},
		CaptionEntities: []models.MessageEntity{{Type: models.MessageEntityTypeMention, Offset: 2, Length: 8}}}
	e.push(pa)
	tr := e.latest(t, 1).Trace
	if e.TG.Downloads("pool-a") != 1 || len(tr.Images) == 0 || tr.Images[0].Status != "ok" {
		t.Fatalf("X download %d images %+v", e.TG.Downloads("pool-a"), tr.Images)
	}
	senderByX := gsbCalls(e, xTok, "getChat", plMemberID)

	pb := pa
	pb.ID = 36302
	pb.Photo = []models.PhotoSize{{FileID: "pool-b", FileUniqueID: "pool-u", Width: 300, Height: 200}}
	sub.push(pb)
	tr = sub.latest(t, 1).Trace
	if e.TG.Downloads("pool-b") != 0 || len(tr.Images) == 0 || tr.Images[0].Status != "ok" {
		t.Fatalf("Y downloaded a pooled image: %d images %+v", e.TG.Downloads("pool-b"), tr.Images)
	}
	if senderByX == 0 || gsbCalls(e, yTok, "getChat", plMemberID) == 0 || gsbMainCalls(e, "getChat", plMemberID) != 0 {
		t.Fatalf("sender profile: X %d Y %d main %d", senderByX, gsbCalls(e, yTok, "getChat", plMemberID), gsbMainCalls(e, "getChat", plMemberID))
	}
	if u, ok := m55Use(tr, "reference", "gsb_ref"); !ok || u.Source != records.SourceCache {
		t.Fatalf("reference profile not shared: %+v", u)
	}
}

func TestGSBUS1DryRunUsesRecordBot(t *testing.T) {
	const chat, x = int64(-1003608), int64(7661)
	e, ub := gsbPipeline(t, chat, nil)
	m55Grants(t, e, e.root, map[string]bool{"images": true}).want(t, "setGrantDefaults", http.StatusOK)
	m55AllowImages(t, e, e.jev)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	bp, _ := e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	png := m55PNG(t, 300, 200)
	e.TG.AddFileFor(xTok, "dry-a", "dry-a-u", png)
	e.TG.AddFileFor(xTok, "dry-b", "dry-b-u", png)
	e.push(models.Message{ID: 36401, Caption: "a", Photo: []models.PhotoSize{{FileID: "dry-a", FileUniqueID: "dry-a-u", Width: 300, Height: 200}}})
	e.push(models.Message{ID: 36402, Caption: "b", Photo: []models.PhotoSize{{FileID: "dry-b", FileUniqueID: "dry-b-u", Width: 300, Height: 200}}})
	rs := e.WaitRecords(t, e.gid, 2, plWait)
	e.WaitIdle(t)
	slices.SortFunc(rs, func(a, b store.ExecutionRecord) int { return cmp.Compare(*a.TgMessageID, *b.TgMessageID) })

	g := e.jevChain("dry", m55Source("message", m55ImagesOn))
	tr := e.m55Dry(t, e.owner, bp, g, m55Rec(rs[0].ID), nil).ok(t, "dry run from X's record")
	if e.TG.Downloads("dry-a") != 1 || len(tr.Images) == 0 || tr.Images[0].Status != "ok" {
		t.Fatalf("dry run download %d images %+v", e.TG.Downloads("dry-a"), tr.Images)
	}

	e.call(t, e.owner, http.MethodDelete, "/api/my/bots/"+strconv.FormatInt(x, 10), nil).want(t, "deleteMyBot", http.StatusNoContent)
	tr = e.m55Dry(t, e.owner, bp, g, m55Rec(rs[1].ID), nil).ok(t, "dry run after X was deleted")
	if e.TG.Downloads("dry-b") != 0 || len(tr.Images) == 0 || tr.Images[0].Status == "ok" {
		t.Fatalf("deleted bot: download %d images %+v", e.TG.Downloads("dry-b"), tr.Images)
	}
}

func TestGSBUS1DryRunFormWithoutServiceBot(t *testing.T) {
	const chat = int64(-1003609)
	e, _ := gsbPipeline(t, chat, nil)
	gsbClear(t, e, e.owner, e.gid).want(t, "clearGroupServiceBot", http.StatusOK)
	bp := e.m55Blueprint(t, "message")
	g := e.jevChain("dry", m55Source("message", map[string]bool{"sender_profile": true}))
	methods := []string{"getChat", "getFile", "getUserProfilePhotos", "getChatMember"}
	before := map[string]int{}
	for _, m := range methods {
		before[m] = len(e.TG.Calls(m))
	}
	e.m55Dry(t, e.owner, bp, g, m55FormMsg("hi", ""), nil).ok(t, "form dry run")
	for _, m := range methods {
		if n := len(e.TG.Calls(m)); n != before[m] {
			t.Fatalf("%s called %d times during a dry run of an unserved group", m, n-before[m])
		}
	}
}

func TestGSBUS1OnePollerForTwoGroups(t *testing.T) {
	const chat, other, x = int64(-1003610), int64(-1003611), int64(7671)
	e, ub := gsbPipeline(t, chat, nil)
	xTok := gsbServe(t, e, ub, groupOwnerID, x)
	sub := e.m5Sub(t, other, models.ChatTypeSupergroup)
	gsbJoinBot(t, sub, ub, xTok, x, other, sub.gid, groupOwnerID)
	gsbSelectUser(t, sub, sub.owner, sub.gid, x).want(t, "setGroupServiceBot B", http.StatusOK)
	g := plGraph(plSource(false, false, false), plRecord(""))
	e.only(t, g)
	sub.only(t, g)

	e.push(models.Message{ID: 36501, Text: "a"})
	sub.push(models.Message{ID: 36502, Text: "b"})
	e.WaitRecords(t, e.gid, 1, plWait)
	sub.WaitRecords(t, sub.gid, 1, plWait)
	if n := e.TG.MaxActivePolls(xTok); n != 1 {
		t.Fatalf("X polled by %d at once", n)
	}
}

func TestGSBUS1PrivacyHint(t *testing.T) {
	const chat, x = int64(-1003612), int64(7681)
	e, ub := gsbPipeline(t, chat, nil)
	tok := ub.newBot(x, "")
	e.TG.SetBotPrivacyFor(tok, true)
	if r := ub.forward(t, groupOwnerID, tok); r != ubText(botmsg.KindRegRegistered, map[string]string{"username": ubName(x)}) {
		t.Fatalf("register: %q", r)
	}
	e.TG.WaitForToken(tok, "getUpdates", 1, waitTimeout)
	e.TG.SetBotStatusFor(tok, chat, groupOwnerID, models.ChatMemberTypeMember, true)
	eventually(t, "X seen as a member", func() bool {
		c, err := store.GetUserBotChat(context.Background(), e.DB, x, chat)
		return err == nil && c.Status == store.BotStatusPresent
	})
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "setGroupServiceBot", http.StatusOK)

	r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/service-bot", nil)
	r.want(t, "getGroupServiceBot", http.StatusOK)
	var v struct {
		Current *struct {
			BotID            *int64  `json:"bot_id"`
			IsAdmin          *bool   `json:"is_admin"`
			ReadsAllMessages *bool   `json:"reads_all_messages"`
			DMLink           *string `json:"dm_link"`
			Owner            *struct {
				TelegramID int64 `json:"telegram_id"`
			} `json:"owner"`
		} `json:"current"`
	}
	mustJSON(t, r.body, &v)
	c := v.Current
	if c == nil || c.BotID == nil || *c.BotID != x || c.IsAdmin == nil || *c.IsAdmin || c.ReadsAllMessages == nil || *c.ReadsAllMessages ||
		gsbStr(c.DMLink) != "https://t.me/"+ubName(x) || c.Owner == nil || c.Owner.TelegramID != groupOwnerID {
		t.Fatalf("current %s", r.body)
	}
}

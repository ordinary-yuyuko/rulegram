package bot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-telegram/bot/models"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/bot"
	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/logx"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

const publicURL = "https://admin.example.com"

const wait = 5 * time.Second

type env struct {
	svc *auth.Service
	tg  *faketg.Server
	mr  *miniredis.Miniredis
	db  *gorm.DB

	stop    func(t *testing.T)
	settled <-chan struct{}
}

const settleText = "settle-sentinel"

// settleWatch sees the bot's trace of each update as the poller hands it over, without changing
// what the wrapped handler receives.
type settleWatch struct {
	slog.Handler

	once *sync.Once
	seen chan struct{}
}

func (w settleWatch) Enabled(ctx context.Context, l slog.Level) bool {
	return l == logx.LevelTrace || w.Handler.Enabled(ctx, l)
}

func (w settleWatch) Handle(ctx context.Context, r slog.Record) error {
	if r.Level == logx.LevelTrace && r.Message == "telegram update received" {
		r.Attrs(func(a slog.Attr) bool {
			if raw, ok := a.Value.Any().(json.RawMessage); ok && strings.Contains(string(raw), settleText) {
				w.once.Do(func() { close(w.seen) })
				return false
			}
			return true
		})
	}
	if !w.Handler.Enabled(ctx, r.Level) {
		return nil
	}
	return w.Handler.Handle(ctx, r)
}

func (w settleWatch) WithAttrs(as []slog.Attr) slog.Handler {
	return settleWatch{Handler: w.Handler.WithAttrs(as), once: w.once, seen: w.seen}
}

func (w settleWatch) WithGroup(name string) slog.Handler {
	return settleWatch{Handler: w.Handler.WithGroup(name), once: w.once, seen: w.seen}
}

// settle stops the bot once every update pushed so far has been handled. It pushes a channel
// message the bot ignores; the poller hands updates over one at a time in arrival order, so once
// that one is traced every earlier update is in the dispatcher, and stopping drains it.
func (e *env) settle(t *testing.T) {
	t.Helper()
	e.tg.PushMessage(models.ChatTypeChannel, -1009999, "", settleText)
	select {
	case <-e.settled:
	case <-time.After(wait):
		t.Fatal("settle update never reached the bot")
	}
	e.stop(t)
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, nil)
}

func newEnvWith(t *testing.T, el auth.Eligibility) *env {
	t.Helper()
	return newEnvLog(t, el, slog.New(slog.DiscardHandler))
}

func newEnvLog(t *testing.T, el auth.Eligibility, log *slog.Logger) *env {
	t.Helper()
	return newEnvIntake(t, el, log, nil)
}

func newEnvIntake(t *testing.T, el auth.Eligibility, log *slog.Logger, in intake.Accepter) *env {
	t.Helper()
	return newEnvFull(t, el, log, in, false)
}

func newEnvFull(t *testing.T, el auth.Eligibility, log *slog.Logger, in intake.Accepter, withGroups bool) *env {
	t.Helper()
	return newEnvQueue(t, el, log, in, withGroups, nil)
}

func newEnvQueue(t *testing.T, el auth.Eligibility, log *slog.Logger, in intake.Accepter, withGroups bool, q queue.Queue) *env {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	fake := faketg.New(t)
	client, err := telegram.New(faketg.Token, fake.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	db := testutil.OpenTestDB(t)
	svc := auth.NewService(auth.Options{
		DB: db, Redis: rdb, Notifier: client,
		PublicURL: publicURL, BotUsername: faketg.BotUsername, Eligibility: el,
	})
	ctx, cancel := context.WithCancel(context.Background())
	var gs *groups.Service
	if withGroups {
		gs = groups.New(groups.Options{DB: db, KV: kv.NewStore(rdb), TG: client, BotID: faketg.BotID, Log: log, AdminRefresh: time.Hour, DefaultLocale: "en", Lifetime: ctx})
	}
	settled := make(chan struct{})
	botLog := slog.New(settleWatch{Handler: log.Handler(), once: &sync.Once{}, seen: settled})
	done := make(chan error, 1)
	go func() {
		done <- bot.Start(ctx, bot.Deps{Auth: svc, TG: client, Groups: gs, Intake: in, Queue: q, Lease: bot.NewLease(kv.NewStore(rdb), "test")}, bot.Config{
			Token: faketg.Token, BotID: faketg.BotID, Endpoint: fake.URL(), PublicURL: publicURL,
			Log: botLog,
		})
	}()
	var stopOnce sync.Once
	stop := func(t *testing.T) {
		stopOnce.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("bot.Start: %v", err)
				}
			case <-time.After(wait):
				t.Error("bot did not stop")
			}
		})
	}
	t.Cleanup(func() { stop(t) })
	if got := fake.WaitFor("deleteWebhook", 1, wait); len(got) != 1 || got[0].Params["drop_pending_updates"] == "true" {
		t.Fatalf("deleteWebhook calls %+v", got)
	}
	return &env{svc: svc, tg: fake, mr: mr, db: db, stop: stop, settled: settled}
}

var startRe = regexp.MustCompile(`\?start=(.+)$`)

func (e *env) create(t *testing.T) (digits int, token string) {
	t.Helper()
	info := clientinfo.Info{IP: netip.MustParseAddr("203.0.113.7"), UserAgent: "ua", Browser: "Chrome · Windows"}
	view, _, err := e.svc.CreateLoginRequest(context.Background(), info, "")
	if err != nil {
		t.Fatal(err)
	}
	m := startRe.FindStringSubmatch(view.DeepLink)
	if m == nil {
		t.Fatalf("deep link %q", view.DeepLink)
	}
	return view.Digits, m[1]
}

func keyboard(t *testing.T, c faketg.Call) [][]models.InlineKeyboardButton {
	t.Helper()
	var kb models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(c.Params["reply_markup"]), &kb); err != nil {
		t.Fatalf("reply_markup %q: %v", c.Params["reply_markup"], err)
	}
	return kb.InlineKeyboard
}

var cbRe = regexp.MustCompile(`^lg:([A-Za-z0-9_-]{22}):(\d\d|x)$`)

type confirm struct {
	id      string
	digits  []string
	notMe   string
	chatID  int64
	at      time.Time
	rawText string
}

func (e *env) openConfirm(t *testing.T, user int64, lang, token string, nth int) confirm {
	t.Helper()
	e.tg.PushMessage(models.ChatTypePrivate, user, lang, "/start "+token)
	calls := e.tg.WaitFor("sendMessage", nth, wait)
	if len(calls) < nth {
		t.Fatalf("sendMessage calls %d, want %d", len(calls), nth)
	}
	c := calls[nth-1]
	kb := keyboard(t, c)
	if len(kb) != 2 || len(kb[0]) != 3 || len(kb[1]) != 1 {
		t.Fatalf("keyboard layout %+v", kb)
	}
	var out confirm
	out.rawText = c.Params["text"]
	out.chatID, _ = strconv.ParseInt(c.Params["chat_id"], 10, 64)
	for _, b := range kb[0] {
		m := cbRe.FindStringSubmatch(b.CallbackData)
		if m == nil || m[2] == "x" || b.Text != m[2] {
			t.Fatalf("digit button %+v", b)
		}
		if out.id != "" && out.id != m[1] {
			t.Fatalf("mixed ids in %+v", kb)
		}
		out.id = m[1]
		out.digits = append(out.digits, m[2])
	}
	if want := "lg:" + out.id + ":x"; kb[1][0].CallbackData != want {
		t.Fatalf("not-me callback %q, want %q", kb[1][0].CallbackData, want)
	}
	out.notMe = kb[1][0].Text
	out.at = c.At
	return out
}

func TestStartTokenSendsConfirmAndCorrectPickSucceeds(t *testing.T) {
	e := newEnv(t)
	digits, token := e.create(t)
	c := e.openConfirm(t, 42, "zh-hans", token, 1)
	want := botmsg.Text("zh", botmsg.KindConfirm, map[string]string{"ip": "203.0.113.7", "browser": "Chrome · Windows"})
	if c.rawText != want {
		t.Fatalf("confirm text %q, want %q", c.rawText, want)
	}
	if c.notMe != "不是我" {
		t.Fatalf("not-me text %q", c.notMe)
	}
	found := false
	for _, d := range c.digits {
		if d == fmt.Sprintf("%02d", digits) {
			found = true
		}
	}
	if !found {
		t.Fatalf("digits %v missing %d", c.digits, digits)
	}

	e.tg.PushCallback(42, 77, "lg:"+c.id+":"+fmt.Sprintf("%02d", digits))
	ans := e.tg.WaitFor("answerCallbackQuery", 1, wait)
	edits := e.tg.WaitFor("editMessageText", 1, wait)
	if len(ans) != 1 || ans[0].Params["text"] != "" {
		t.Fatalf("answer %+v", ans)
	}
	if len(edits) != 1 {
		t.Fatalf("edits %+v", edits)
	}
	ed := edits[0]
	if ed.At.Before(ans[0].At) {
		t.Fatal("editMessageText before answerCallbackQuery")
	}
	if ed.Params["message_id"] != "77" {
		t.Fatalf("edited message %q", ed.Params["message_id"])
	}
	// faketg 的回调不带 language_code，所以是英文。
	if wantText := botmsg.Text("en", botmsg.KindSuccess, map[string]string{"public_url": publicURL}); ed.Params["text"] != wantText {
		t.Fatalf("success text %q, want %q", ed.Params["text"], wantText)
	}
	if kb := keyboard(t, ed); len(kb) != 0 {
		t.Fatalf("buttons not removed: %+v", kb)
	}
}

func TestAllowedUpdatesLocked(t *testing.T) {
	want := []string{"message", "edited_message", "callback_query", "my_chat_member", "chat_member", "chat_join_request"}
	if !slices.Equal(bot.AllowedUpdates, want) {
		t.Fatalf("AllowedUpdates = %v, want %v", bot.AllowedUpdates, want)
	}
	e := newEnv(t)
	calls := e.tg.WaitFor("getUpdates", 1, wait)
	var got []string
	if len(calls) == 0 || json.Unmarshal([]byte(calls[0].Params["allowed_updates"]), &got) != nil || !slices.Equal(got, want) {
		t.Fatalf("getUpdates allowed_updates = %+v", calls)
	}
}

func TestGroupStartIgnored(t *testing.T) {
	e := newEnv(t)
	_, token := e.create(t)
	e.tg.PushMessage(models.ChatTypeGroup, -100, "en", "/start "+token)
	e.tg.PushMessage(models.ChatTypeSupergroup, -101, "en", "/start")
	// 之后再发一条私聊，确认前两条已经处理完。
	e.tg.PushMessage(models.ChatTypePrivate, 42, "en", "/start")
	e.tg.WaitFor("sendMessage", 1, wait)
	e.settle(t)
	calls := e.tg.Calls("sendMessage")
	if len(calls) != 1 || calls[0].Params["chat_id"] != "42" {
		t.Fatalf("sendMessage %+v", calls)
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestTraceLogsEveryUpdate(t *testing.T) {
	for _, level := range []string{"trace", "debug"} {
		t.Run(level, func(t *testing.T) {
			var out syncBuf
			e := newEnvLog(t, nil, logx.New(level, &out))
			e.tg.PushMessage(models.ChatTypePrivate, 42, "en", "/start")
			e.tg.WaitFor("sendMessage", 1, wait)
			traced := strings.Contains(out.String(), `"level":"TRACE","msg":"telegram update received"`)
			if traced != (level == "trace") {
				t.Fatalf("level %s, log:\n%s", level, out.String())
			}
			if strings.Contains(out.String(), "/start") {
				t.Fatalf("private text in trace log:\n%s", out.String())
			}
		})
	}
}

func TestTracePrivateOnlyMetadata(t *testing.T) {
	var out syncBuf
	e := newEnvLog(t, nil, logx.New("trace", &out))
	secret := strings.Repeat("A", 35)
	tok := "7123456789:" + secret
	e.tg.PushBotFatherForward(42, faketg.BotFatherTokenText(tok))
	e.tg.PushMessage(models.ChatTypePrivate, 42, "en", "/start")
	e.tg.WaitFor("sendMessage", 1, wait)
	log := out.String()
	for _, bad := range []string{tok, secret, "HTTP API", "/start", "entities", "BotFather"} {
		if strings.Contains(log, bad) {
			t.Fatalf("trace log contains %q:\n%s", bad, log)
		}
	}
	for _, want := range []string{`"forwarded":true`, `"forwarded":false`, `"from":42`, `"text_len":6`, `"text_len":` + strconv.Itoa(len(faketg.BotFatherTokenText(tok)))} {
		if !strings.Contains(log, want) {
			t.Errorf("trace log lacks %s:\n%s", want, log)
		}
	}
}

func TestTraceGroupRedacted(t *testing.T) {
	var out syncBuf
	e := newEnvLog(t, nil, logx.New("trace", &out))
	secret := strings.Repeat("A", 35)
	tok := "7123456789:" + secret
	e.tg.NewGroup(-100777, "G", models.ChatTypeSupergroup)
	e.tg.PushGroupText(-100777, 42, "leaked "+tok+" here")
	e.tg.PushMessage(models.ChatTypePrivate, 42, "en", "/start")
	e.tg.WaitFor("sendMessage", 1, wait)
	log := out.String()
	if strings.Contains(log, secret) {
		t.Fatalf("token in trace log:\n%s", log)
	}
	if !strings.Contains(log, `"text":"leaked *** here"`) || !strings.Contains(log, `"id":-100777`) {
		t.Errorf("group update not logged in full:\n%s", log)
	}
}

func TestBareStartRepliesIntro(t *testing.T) {
	e := newEnv(t)
	e.tg.PushMessage(models.ChatTypePrivate, 42, "en", "/start")
	calls := e.tg.WaitFor("sendMessage", 1, wait)
	if len(calls) != 1 {
		t.Fatalf("sendMessage %+v", calls)
	}
	want := botmsg.Text("en", botmsg.KindIntro, map[string]string{"public_url": publicURL})
	if calls[0].Params["text"] != want {
		t.Fatalf("intro %q, want %q", calls[0].Params["text"], want)
	}
}

func TestInvalidTokenReply(t *testing.T) {
	e := newEnv(t)
	e.tg.PushMessage(models.ChatTypePrivate, 42, "en", "/start nope")
	calls := e.tg.WaitFor("sendMessage", 1, wait)
	if len(calls) != 1 || calls[0].Params["text"] != botmsg.Text("en", botmsg.KindInvalid, nil) {
		t.Fatalf("sendMessage %+v", calls)
	}
}

func TestNotOwnerToast(t *testing.T) {
	e := newEnv(t)
	_, token := e.create(t)
	c := e.openConfirm(t, 42, "en", token, 1)
	e.tg.PushCallback(43, 5, "lg:"+c.id+":"+c.digits[0])
	ans := e.tg.WaitFor("answerCallbackQuery", 1, wait)
	if len(ans) != 1 || ans[0].Params["text"] != botmsg.Text("en", botmsg.KindNotOwner, nil) {
		t.Fatalf("answer %+v", ans)
	}
	e.settle(t)
	if got := e.tg.Calls("editMessageText"); len(got) != 0 {
		t.Fatalf("message edited: %+v", got)
	}
}

func TestExpiredToast(t *testing.T) {
	e := newEnv(t)
	_, token := e.create(t)
	c := e.openConfirm(t, 42, "en", token, 1)
	e.mr.FastForward(auth.LoginTTL + time.Minute)
	e.tg.PushCallback(42, 9, "lg:"+c.id+":"+c.digits[0])
	ans := e.tg.WaitFor("answerCallbackQuery", 1, wait)
	if len(ans) != 1 || ans[0].Params["text"] != botmsg.Text("en", botmsg.KindExpiredToast, nil) {
		t.Fatalf("answer %+v", ans)
	}
	edits := e.tg.WaitFor("editMessageText", 1, wait)
	if len(edits) != 1 || edits[0].Params["text"] != botmsg.Text("en", botmsg.KindExpired, nil) || edits[0].Params["message_id"] != "9" {
		t.Fatalf("edits %+v", edits)
	}
}

func TestSameAccountReopenEditsOldFirst(t *testing.T) {
	e := newEnv(t)
	_, token := e.create(t)
	first := e.openConfirm(t, 42, "en", token, 1)
	// sendMessage 返回后 bot 才调用 RecordLoginMessage；同一私聊的更新按顺序处理，第二次打开时旧消息已记下。
	second := e.openConfirm(t, 42, "en", token, 2)
	edits := e.tg.WaitFor("editMessageText", 1, wait)
	if len(edits) != 1 || edits[0].Params["text"] != botmsg.Text("en", botmsg.KindContinued, nil) {
		t.Fatalf("edits %+v", edits)
	}
	if edits[0].At.After(second.at) {
		t.Fatal("new message sent before old one was edited")
	}
	if edits[0].Params["chat_id"] != "42" || edits[0].Params["message_id"] == "" {
		t.Fatalf("edit target %+v", edits[0].Params)
	}
	a, b := slices.Sorted(slices.Values(first.digits)), slices.Sorted(slices.Values(second.digits))
	if !slices.Equal(a, b) {
		t.Fatalf("digits changed %v -> %v", first.digits, second.digits)
	}
	if first.id != second.id || first.chatID != 42 {
		t.Fatalf("ids %q %q", first.id, second.id)
	}
}

func TestLogoutRevokesAllSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	info := clientinfo.Info{IP: netip.MustParseAddr("203.0.113.7"), UserAgent: "ua", Browser: "Chrome · Windows"}
	for _, tgID := range []int64{42, 42, 43} {
		u, err := store.UpsertUserByTelegramID(ctx, e.db, store.Profile{TelegramID: tgID, DisplayName: "u"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.svc.IssueSession(ctx, e.db, u.ID, info); err != nil {
			t.Fatal(err)
		}
	}
	e.tg.PushMessage(models.ChatTypeGroup, -100, "en", "/logout")
	e.tg.PushMessage(models.ChatTypePrivate, 42, "zh-hans", "/logout@"+faketg.BotUsername)
	calls := e.tg.WaitFor("sendMessage", 1, wait)
	if len(calls) != 1 || calls[0].Params["chat_id"] != "42" || calls[0].Params["text"] != botmsg.Text("zh", botmsg.KindLoggedOutAll, nil) {
		t.Fatalf("sendMessage %+v", calls)
	}
	var sessions []store.Session
	if err := e.db.Preload("User").Find(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].User.TelegramID != 43 {
		t.Fatalf("sessions left = %+v", sessions)
	}
}

func TestRegistersCommands(t *testing.T) {
	e := newEnv(t)
	calls := e.tg.WaitFor("setMyCommands", 2, wait)
	if len(calls) != 2 {
		t.Fatalf("setMyCommands %+v", calls)
	}
	for i, lang := range []string{"", "zh"} {
		c := calls[i]
		if c.Params["language_code"] != lang || c.Params["scope"] != `{"type":"all_private_chats"}` {
			t.Fatalf("call %d params %+v", i, c.Params)
		}
		var cmds []models.BotCommand
		if err := json.Unmarshal([]byte(c.Params["commands"]), &cmds); err != nil {
			t.Fatal(err)
		}
		want := []models.BotCommand{
			{Command: "start", Description: botmsg.Text(lang, botmsg.KindStartCommand, nil)},
			{Command: "logout", Description: botmsg.Text(lang, botmsg.KindLogoutCommand, nil)},
		}
		if !slices.Equal(cmds, want) {
			t.Fatalf("lang %q commands %+v, want %+v", lang, cmds, want)
		}
	}
}

type fixedEligibility struct{ r auth.EligibilityResult }

func (f fixedEligibility) Eligible(context.Context, int64, bool) (auth.EligibilityResult, error) {
	return f.r, nil
}

func TestCorrectPickNotEligible(t *testing.T) {
	e := newEnvWith(t, fixedEligibility{auth.EligibleNo})
	digits, token := e.create(t)
	c := e.openConfirm(t, 42, "en", token, 1)
	e.tg.PushCallback(42, 77, "lg:"+c.id+":"+fmt.Sprintf("%02d", digits))
	ans := e.tg.WaitFor("answerCallbackQuery", 1, wait)
	edits := e.tg.WaitFor("editMessageText", 1, wait)
	if len(ans) != 1 || ans[0].Params["text"] != "" || len(edits) != 1 {
		t.Fatalf("answer %+v edits %+v", ans, edits)
	}
	if edits[0].At.Before(ans[0].At) {
		t.Fatal("editMessageText before answerCallbackQuery")
	}
	if edits[0].Params["text"] != botmsg.Text("en", botmsg.KindNotEligible, nil) || edits[0].Params["message_id"] != "77" {
		t.Fatalf("edit %+v", edits[0].Params)
	}
	if kb := keyboard(t, edits[0]); len(kb) != 0 {
		t.Fatalf("buttons not removed: %+v", kb)
	}
}

func TestCorrectPickEligibilityUnknown(t *testing.T) {
	e := newEnvWith(t, fixedEligibility{auth.EligibleUnknown})
	digits, token := e.create(t)
	c := e.openConfirm(t, 42, "en", token, 1)
	e.tg.PushCallback(42, 77, "lg:"+c.id+":"+fmt.Sprintf("%02d", digits))
	ans := e.tg.WaitFor("answerCallbackQuery", 1, wait)
	sends := e.tg.WaitFor("sendMessage", 2, wait)
	if len(ans) != 1 || ans[0].Params["text"] != "" || len(sends) != 2 {
		t.Fatalf("answer %+v sends %+v", ans, sends)
	}
	if sends[1].At.Before(ans[0].At) || sends[1].Params["text"] != botmsg.Text("en", botmsg.KindEligibilityUnknown, nil) {
		t.Fatalf("retry message %+v", sends[1])
	}
	if got := e.tg.Calls("editMessageText"); len(got) != 0 {
		t.Fatalf("message edited: %+v", got)
	}
}

type fakeIntake struct {
	mu    sync.Mutex
	snaps []material.Snapshot
	chats []int64
	srcs  []intake.Source
	// changed is closed and replaced on every Accept so waiters can block on it.
	changed chan struct{}
}

func (f *fakeIntake) changedLocked() chan struct{} {
	if f.changed == nil {
		f.changed = make(chan struct{})
	}
	return f.changed
}

func (f *fakeIntake) next() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changedLocked()
}

func (f *fakeIntake) Accept(_ context.Context, src intake.Source, chatID int64, snap material.Snapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.srcs = append(f.srcs, src)
	f.chats = append(f.chats, chatID)
	f.snaps = append(f.snaps, snap)
	close(f.changedLocked())
	f.changed = make(chan struct{})
	return nil
}

func (f *fakeIntake) taken() ([]int64, []material.Snapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.chats), slices.Clone(f.snaps)
}

func TestEditedMessagesReachIntake(t *testing.T) {
	const chat = int64(-1007001)
	in := &fakeIntake{}
	e := newEnvIntake(t, nil, slog.New(slog.DiscardHandler), in)
	from := &models.User{ID: 51, FirstName: "Dee"}
	e.tg.PushGroupEdit(chat, models.Message{ID: 7, From: from, LeftChatMember: &models.User{ID: 9}}, 100)
	e.tg.PushUpdateTwice(models.Update{EditedMessage: &models.Message{ID: 8, From: from, Chat: models.Chat{ID: 51, Type: models.ChatTypePrivate}, Text: "private edit", EditDate: 100}})
	e.tg.PushGroupEdit(chat, models.Message{ID: 9, From: from, Text: "edited"}, 200)

	e.settle(t)
	chats, snaps := in.taken()
	if len(snaps) == 0 {
		t.Fatal("edited group message never reached intake")
	}
	if len(snaps) != 1 || chats[0] != chat || snaps[0].Message == nil || snaps[0].Message.ID != 9 || snaps[0].Message.EditDate != 200 || snaps[0].Message.Text != "edited" {
		t.Fatalf("intake got %v %+v", chats, snaps)
	}
	in.mu.Lock()
	src := in.srcs[0]
	in.mu.Unlock()
	if src.BotID != faketg.BotID {
		t.Fatalf("intake source %+v", src)
	}
}

func TestMemberJoinsReachIntake(t *testing.T) {
	const chat = int64(-1007002)
	in := &fakeIntake{}
	e := newEnvFull(t, nil, slog.New(slog.DiscardHandler), in, true)
	e.tg.NewGroup(chat, "G", models.ChatTypeSupergroup)
	e.tg.AddMemberSilently(chat, 40, models.ChatMemberTypeAdministrator)
	e.tg.AddMemberSilently(chat, 41, models.ChatMemberTypeMember)
	e.tg.AddBotSilently(chat, 40)
	e.tg.SetBotAdminSilently(chat, true)
	granted := true
	if err := e.db.Create(&store.Group{ChatID: chat, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now(),
		ServiceBotKind: store.ServiceBotKindInstance, InstanceBotGrant: &granted}).Error; err != nil {
		t.Fatal(err)
	}

	e.tg.SetMemberStatus(chat, 41, models.ChatMemberTypeAdministrator)
	e.tg.SetMemberStatus(chat, 41, models.ChatMemberTypeRestricted)
	e.tg.SetUserKind(chat, 60, true, false)
	e.tg.JoinMember(chat, 60, faketg.JoinOptions{By: 40})
	e.tg.JoinMember(chat, 50, faketg.JoinOptions{ViaJoinRequest: true, By: 40})

	e.settle(t)
	chats, snaps := in.taken()
	if len(snaps) < 2 {
		t.Fatalf("joins never reached intake: %d", len(snaps))
	}
	if len(snaps) != 2 || chats[0] != chat || chats[1] != chat {
		t.Fatalf("intake got %v %+v", chats, snaps)
	}
	bot, req := snaps[0].Join, snaps[1].Join
	if snaps[0].Event != material.EventMemberJoin || bot == nil || bot.Member.ID != 60 || !bot.Member.IsBot || bot.Actor.ID != 40 || material.JoinMethod(*bot) != material.JoinByAdded {
		t.Fatalf("bot join %+v", snaps[0])
	}
	if req == nil || req.Member.ID != 50 || material.JoinMethod(*req) != material.JoinByRequest || snaps[1].Chat.ID != chat {
		t.Fatalf("request join %+v", snaps[1])
	}
}

func TestJoinRequestsReachIntake(t *testing.T) {
	const chat = int64(-1007003)
	in := &fakeIntake{}
	e := newEnvFull(t, nil, slog.New(slog.DiscardHandler), in, true)
	e.tg.NewGroup(chat, "G", models.ChatTypeSupergroup)
	e.tg.AddMemberSilently(chat, 40, models.ChatMemberTypeAdministrator)
	e.tg.AddBotSilently(chat, 40)
	e.tg.SetBotAdminSilently(chat, true)
	granted := true
	if err := e.db.Create(&store.Group{ChatID: chat, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now(),
		ServiceBotKind: store.ServiceBotKindInstance, InstanceBotGrant: &granted}).Error; err != nil {
		t.Fatal(err)
	}
	e.tg.PushJoinRequest(chat, models.User{ID: 201, FirstName: "张三"}, "代发", &models.ChatInviteLink{Name: "官网", Creator: models.User{ID: 40}}, 99)

	e.settle(t)
	chats, snaps := in.taken()
	if len(snaps) == 0 {
		t.Fatal("join request never reached intake")
	}
	r := snaps[0].JoinRequest
	if len(snaps) != 1 || chats[0] != chat || snaps[0].Event != material.EventJoinRequest || r == nil || r.Applicant.ID != 201 || r.Bio != "代发" || r.Date != 99 || r.InviteLink == nil || r.InviteLink.Name != "官网" {
		t.Fatalf("intake got %v %+v", chats, snaps)
	}
}

func TestUnservedGroupStillRefreshes(t *testing.T) {
	const chat = int64(-1007009)
	in := &fakeIntake{}
	e := newEnvFull(t, nil, slog.New(slog.DiscardHandler), in, true)
	e.tg.NewGroup(chat, "G", models.ChatTypeSupergroup)
	e.tg.AddMemberSilently(chat, 40, models.ChatMemberTypeAdministrator)
	e.tg.AddMemberSilently(chat, 41, models.ChatMemberTypeMember)
	e.tg.AddBotSilently(chat, 40)
	e.tg.SetBotAdminSilently(chat, true)
	g := &store.Group{ChatID: chat, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := e.db.Create(g).Error; err != nil {
		t.Fatal(err)
	}

	e.tg.SetMemberStatus(chat, 41, models.ChatMemberTypeAdministrator)
	e.tg.JoinMember(chat, 60, faketg.JoinOptions{By: 40})
	e.tg.PushGroupText(chat, 41, "hello")
	e.tg.Rename(chat, "Renamed")

	e.settle(t)
	var cur store.Group
	if err := e.db.Take(&cur, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cur.Title != "Renamed" {
		t.Fatal("title never refreshed")
	}
	if _, err := store.GetGroupAdmin(context.Background(), e.db, g.ID, 41); err != nil {
		t.Fatalf("admin change not observed: %v", err)
	}
	if _, snaps := in.taken(); len(snaps) != 0 {
		t.Fatalf("unserved group reached intake: %+v", snaps)
	}
	if calls := e.tg.Calls("leaveChat"); len(calls) != 0 {
		t.Fatalf("left an unserved group: %+v", calls)
	}
}

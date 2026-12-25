package auth_test

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type seqRandom struct {
	n    byte
	ints []int
}

func (r *seqRandom) Bytes(n int) []byte {
	r.n++
	b := make([]byte, n)
	for i := range b {
		b[i] = r.n + byte(i)
	}
	return b
}

func (r *seqRandom) Intn(n int) int {
	if len(r.ints) == 0 {
		return n / 2
	}
	v := r.ints[0] % n
	r.ints = r.ints[1:]
	return v
}

type edit struct {
	chat, msg int64
	lang      string
	kind      botmsg.MessageKind
}

type fakeNotifier struct {
	mu    sync.Mutex
	edits []edit
}

func (f *fakeNotifier) EditLoginMessage(_ context.Context, chat, msg int64, lang string, kind botmsg.MessageKind) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edits = append(f.edits, edit{chat, msg, lang, kind})
	return nil
}

type loginEnv struct {
	svc      *auth.Service
	db       *gorm.DB
	mr       *miniredis.Miniredis
	notifier *fakeNotifier
	random   *seqRandom
}

func newLoginEnv(t *testing.T) *loginEnv {
	t.Helper()
	return newLoginEnvWith(t, nil)
}

func newLoginEnvWith(t *testing.T, el auth.Eligibility) *loginEnv {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	e := &loginEnv{db: testutil.OpenTestDB(t), mr: mr, notifier: &fakeNotifier{}, random: &seqRandom{}}
	e.svc = auth.NewService(auth.Options{
		DB: e.db, Redis: rdb, Random: e.random, Notifier: e.notifier, BotUsername: "madoumaki_bot", Eligibility: el,
		Clock: &fakeClock{now: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)},
	})
	return e
}

var deepLinkRe = regexp.MustCompile(`^https://t\.me/madoumaki_bot\?start=([A-Za-z0-9_-]{43})$`)

func (e *loginEnv) create(t *testing.T, oldCookie string) (auth.LoginRequestView, string, string) {
	t.Helper()
	view, cookie, err := e.svc.CreateLoginRequest(context.Background(), testInfo, oldCookie)
	if err != nil {
		t.Fatal(err)
	}
	m := deepLinkRe.FindStringSubmatch(view.DeepLink)
	if m == nil {
		t.Fatalf("deep link %q", view.DeepLink)
	}
	return view, cookie, m[1]
}

var alice = auth.TelegramUser{ID: 42, Username: "alice", FirstName: "Alice", LastName: "Liddell", LanguageCode: "en"}
var bob = auth.TelegramUser{ID: 43, FirstName: "Bob", LanguageCode: "zh-hans"}

func choice(n int) string { return strconv.Itoa(n) }

func wrongDigit(view auth.LoginRequestView, open auth.OpenResult) int {
	for _, b := range open.Buttons {
		if b != view.Digits {
			return b
		}
	}
	return 0
}

func TestLoginMainFlow(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnv(t)
	e.random.ints = []int{37, 5, 80}
	view, cookie, token := e.create(t, "")
	if view.Digits < 10 || view.Digits > 99 {
		t.Fatalf("digits %d", view.Digits)
	}
	if !view.ExpiresAt.Equal(time.Date(2026, 12, 18, 10, 5, 0, 0, time.UTC)) {
		t.Fatalf("expires %v", view.ExpiresAt)
	}

	open, err := e.svc.OpenLink(ctx, token, alice, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if open.Kind != botmsg.KindConfirm || open.IP != "203.0.113.7" || open.Browser != "Chrome · Windows" || len(open.RequestID) != 22 || open.EditFirst != nil {
		t.Fatalf("open: %+v", open)
	}
	seen, correct := map[int]bool{}, 0
	for _, b := range open.Buttons {
		if b < 10 || b > 99 || seen[b] {
			t.Fatalf("buttons %v", open.Buttons)
		}
		seen[b] = true
		if b == view.Digits {
			correct++
		}
	}
	if correct != 1 {
		t.Fatalf("buttons %v digits %d", open.Buttons, view.Digits)
	}
	if err := e.svc.RecordLoginMessage(ctx, open.RequestID, 1000, 7, "en"); err != nil {
		t.Fatal(err)
	}

	if st, _, err := e.svc.Poll(ctx, cookie); err != nil || st != auth.StatusPending {
		t.Fatalf("poll pending: %v %v", st, err)
	}
	res, err := e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits))
	if err != nil || !res.Confirmed || !res.EditMessage || res.Message != botmsg.KindSuccess || res.ShowToast {
		t.Fatalf("choose: %+v %v", res, err)
	}
	st, token2, err := e.svc.Poll(ctx, cookie)
	if err != nil || st != auth.StatusConfirmed || token2 == "" {
		t.Fatalf("poll: %v %q %v", st, token2, err)
	}
	cur, _, err := e.svc.Authenticate(ctx, token2)
	if err != nil || cur.User.TelegramID != 42 || cur.User.DisplayName != "Alice Liddell" || *cur.User.Username != "alice" {
		t.Fatalf("auth: %+v %v", cur, err)
	}
	var sess store.Session
	if err := e.db.Where("id = ?", cur.SessionID).Take(&sess).Error; err != nil {
		t.Fatal(err)
	}
	if sess.IP != "203.0.113.7" || sess.Browser != "Chrome · Windows" || sess.UserAgent != "ua" {
		t.Fatalf("session: %+v", sess)
	}
	if st, tok, _ := e.svc.Poll(ctx, cookie); st != auth.StatusExpired || tok != "" {
		t.Fatalf("replay: %v %q", st, tok)
	}
}

func TestPollDBFailureReverts(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnv(t)
	view, cookie, token := e.create(t, "")
	open, _ := e.svc.OpenLink(ctx, token, alice, 1000)
	_, _ = e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits))
	sqlDB, _ := e.db.DB()
	_ = sqlDB.Close()
	if _, _, err := e.svc.Poll(ctx, cookie); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("poll with db down: %v", err)
	}
	if got := e.mr.HGet(kv.LoginKey(open.RequestID), "status"); got != "confirmed" {
		t.Fatalf("not reverted: %q", got)
	}
}

func TestLoginUnavailable(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnv(t)
	e.mr.Close()
	if _, _, err := e.svc.CreateLoginRequest(ctx, testInfo, ""); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("create: %v", err)
	}
	if _, err := e.svc.OpenLink(ctx, "tok", alice, 1); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("open: %v", err)
	}
	if _, err := e.svc.Choose(ctx, "id", alice, "47"); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("choose: %v", err)
	}
	if _, _, err := e.svc.Poll(ctx, "id.key"); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("poll: %v", err)
	}
}

func TestLoginRateLimited(t *testing.T) {
	e := newLoginEnv(t)
	for i := 0; i < 5; i++ {
		e.create(t, "")
	}
	_, _, err := e.svc.CreateLoginRequest(context.Background(), testInfo, "")
	var rl *auth.ErrRateLimited
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 || rl.RetryAfter > time.Minute {
		t.Fatalf("6th: %v", err)
	}
}

func TestRestartCancelsOld(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnv(t)
	_, cookie, token := e.create(t, "")
	open, _ := e.svc.OpenLink(ctx, token, alice, 1000)
	_ = e.svc.RecordLoginMessage(ctx, open.RequestID, 1000, 7, "en")
	e.create(t, cookie)
	if st, _, _ := e.svc.Poll(ctx, cookie); st != auth.StatusCancelled {
		t.Fatalf("old poll: %v", st)
	}
	if len(e.notifier.edits) != 1 || e.notifier.edits[0] != (edit{1000, 7, "en", botmsg.KindCancelledByRestart}) {
		t.Fatalf("edits %+v", e.notifier.edits)
	}
	e.create(t, "garbage")
	e.create(t, strings.Split(cookie, ".")[0]+".wrongkey")
	if len(e.notifier.edits) != 1 {
		t.Fatalf("bad cookie triggered edits %+v", e.notifier.edits)
	}
}

func TestOpenLinkCases(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnv(t)
	if r, err := e.svc.OpenLink(ctx, "unknown", alice, 1000); err != nil || r.Kind != botmsg.KindInvalid {
		t.Fatalf("unknown: %+v %v", r, err)
	}

	_, cookie, token := e.create(t, "")
	first, _ := e.svc.OpenLink(ctx, token, alice, 1000)
	_ = e.svc.RecordLoginMessage(ctx, first.RequestID, 1000, 7, "en")
	again, err := e.svc.OpenLink(ctx, token, alice, 1000)
	if err != nil || again.Kind != botmsg.KindConfirm || again.EditFirst == nil ||
		*again.EditFirst != (auth.MessageRef{ChatID: 1000, MessageID: 7, Lang: "en"}) || again.EditFirstKind != botmsg.KindContinued {
		t.Fatalf("same account: %+v %v", again, err)
	}
	_ = e.svc.RecordLoginMessage(ctx, first.RequestID, 1000, 8, "en")

	other, err := e.svc.OpenLink(ctx, token, bob, 2000)
	if err != nil || other.Kind != botmsg.KindInvalidatedOther {
		t.Fatalf("other account: %+v %v", other, err)
	}
	if len(e.notifier.edits) != 1 || e.notifier.edits[0] != (edit{1000, 8, "en", botmsg.KindCancelledByOther}) {
		t.Fatalf("edits %+v", e.notifier.edits)
	}
	if st, _, _ := e.svc.Poll(ctx, cookie); st != auth.StatusCancelled {
		t.Fatalf("poll: %v", st)
	}
	if r, _ := e.svc.OpenLink(ctx, token, alice, 1000); r.Kind != botmsg.KindInvalid {
		t.Fatalf("reopen cancelled: %+v", r)
	}
}

func TestChooseCases(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnv(t)
	view, _, token := e.create(t, "")
	open, _ := e.svc.OpenLink(ctx, token, alice, 1000)

	if r, _ := e.svc.Choose(ctx, open.RequestID, bob, choice(view.Digits)); !r.ShowToast || r.Toast != botmsg.KindNotOwner || r.EditMessage {
		t.Fatalf("not owner: %+v", r)
	}
	if r, _ := e.svc.Choose(ctx, open.RequestID, alice, choice(wrongDigit(view, open))); r.Message != botmsg.KindWrongDigits || !r.EditMessage || r.Confirmed {
		t.Fatalf("wrong: %+v", r)
	}
	if r, _ := e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits)); !r.ShowToast || r.Toast != botmsg.KindExpiredToast || r.EditMessage {
		t.Fatalf("already handled: %+v", r)
	}

	view, _, token = e.create(t, "")
	open, _ = e.svc.OpenLink(ctx, token, alice, 1000)
	if r, _ := e.svc.Choose(ctx, open.RequestID, alice, auth.ChoiceNotMe); r.Message != botmsg.KindNotMe || !r.EditMessage {
		t.Fatalf("not me: %+v", r)
	}

	e.mr.Del(kv.LoginKey(open.RequestID))
	r, _ := e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits))
	if !r.ShowToast || r.Toast != botmsg.KindExpiredToast || !r.EditMessage || r.Message != botmsg.KindExpired {
		t.Fatalf("missing: %+v", r)
	}
}

type fakeEligibility struct {
	mu     sync.Mutex
	result auth.EligibilityResult
	err    error
	calls  []bool
}

func (f *fakeEligibility) Eligible(_ context.Context, _ int64, atLogin bool) (auth.EligibilityResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, atLogin)
	return f.result, f.err
}

func TestChooseEligibility(t *testing.T) {
	ctx := context.Background()
	el := &fakeEligibility{result: auth.EligibleUnknown}
	e := newLoginEnvWith(t, el)
	view, cookie, token := e.create(t, "")
	open, _ := e.svc.OpenLink(ctx, token, alice, 1000)

	if _, proceed, err := e.svc.PreCheck(ctx, open.RequestID, alice, choice(wrongDigit(view, open))); proceed || err != nil {
		t.Fatalf("wrong digit should not proceed: %v %v", proceed, err)
	}
	view, cookie, token = e.create(t, "")
	open, _ = e.svc.OpenLink(ctx, token, alice, 1000)
	if len(el.calls) != 0 {
		t.Fatalf("eligibility asked before a correct pick: %v", el.calls)
	}

	_, proceed, err := e.svc.PreCheck(ctx, open.RequestID, alice, choice(view.Digits))
	if err != nil || !proceed {
		t.Fatalf("precheck: %v %v", proceed, err)
	}
	r, err := e.svc.Decide(ctx, open.RequestID, alice, choice(view.Digits))
	if err != nil || r.Send != botmsg.KindEligibilityUnknown || r.EditMessage || r.Confirmed || r.ShowToast {
		t.Fatalf("unknown: %+v %v", r, err)
	}
	if st, _, _ := e.svc.Poll(ctx, cookie); st != auth.StatusPending {
		t.Fatalf("unknown poll: %v", st)
	}

	el.result = auth.EligibleNo
	r, err = e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits))
	if err != nil || r.Message != botmsg.KindNotEligible || !r.EditMessage || r.Confirmed {
		t.Fatalf("no: %+v %v", r, err)
	}
	for range 2 {
		if st, tok, _ := e.svc.Poll(ctx, cookie); st != auth.StatusNotEligible || tok != "" {
			t.Fatalf("not eligible poll: %v %q", st, tok)
		}
	}
	if len(el.calls) != 2 || !el.calls[0] || !el.calls[1] {
		t.Fatalf("calls %v", el.calls)
	}

	el.result = auth.EligibleYes
	view, cookie, token = e.create(t, "")
	open, _ = e.svc.OpenLink(ctx, token, alice, 1000)
	if r, _ := e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits)); !r.Confirmed {
		t.Fatalf("yes: %+v", r)
	}
	if st, tok, _ := e.svc.Poll(ctx, cookie); st != auth.StatusConfirmed || tok == "" {
		t.Fatalf("yes poll: %v", st)
	}

	el.err = errors.New("boom")
	view, _, token = e.create(t, "")
	open, _ = e.svc.OpenLink(ctx, token, alice, 1000)
	if _, err := e.svc.Decide(ctx, open.RequestID, alice, choice(view.Digits)); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("err: %v", err)
	}
}

func TestChooseBotsOnlyLogsIn(t *testing.T) {
	ctx := context.Background()
	el := &fakeEligibility{result: auth.EligibleBotsOnly}
	e := newLoginEnvWith(t, el)
	view, cookie, token := e.create(t, "")
	open, _ := e.svc.OpenLink(ctx, token, alice, 1000)
	if r, err := e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits)); err != nil || !r.Confirmed || r.Message != botmsg.KindSuccess {
		t.Fatalf("bots only: %+v %v", r, err)
	}
	if st, tok, _ := e.svc.Poll(ctx, cookie); st != auth.StatusConfirmed || tok == "" {
		t.Fatalf("bots only poll: %v", st)
	}
}

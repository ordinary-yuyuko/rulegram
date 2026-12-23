package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/botmsg"
	"github.com/madousho-ai/rulegram/internal/testutil/faketg"
	"github.com/madousho-ai/rulegram/internal/userbots"
)

type blockingJob struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	ctxErr  error
	ran     bool
}

func newBlockingJob() *blockingJob {
	return &blockingJob{started: make(chan struct{}), release: make(chan struct{})}
}

func (j *blockingJob) route(d *dispatcher, work context.Context) tgbot.HandlerFunc {
	return func(_ context.Context, _ *tgbot.Bot, u *models.Update) {
		d.Submit(work, 1, func(ctx context.Context) {
			close(j.started)
			select {
			case <-j.release:
			case <-ctx.Done():
			}
			j.mu.Lock()
			j.ran, j.ctxErr = true, ctx.Err()
			j.mu.Unlock()
		})
	}
}

func pollerFor(t *testing.T, tg *faketg.Server, route func(*dispatcher, context.Context) tgbot.HandlerFunc, w waitFunc) *poller {
	t.Helper()
	p, err := startPoller(context.Background(), pollerConfig{
		Token: faketg.Token, Endpoint: tg.URL(), Allowed: AllowedUpdates,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Wait: w, Route: route,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPollerDrainsQueueWithLiveContext(t *testing.T) {
	tg := faketg.New(t)
	job := newBlockingJob()
	var waited []time.Duration
	var mu sync.Mutex
	p := pollerFor(t, tg, job.route, func(done <-chan struct{}, d time.Duration) bool {
		mu.Lock()
		waited = append(waited, d)
		mu.Unlock()
		<-done
		return true
	})
	tg.PushMessage(models.ChatTypePrivate, 42, "en", "hi")
	<-job.started
	stopped := make(chan struct{})
	go func() { p.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("stop returned before the queue drained")
	case <-time.After(100 * time.Millisecond):
	}
	close(job.release)
	select {
	case <-stopped:
	case <-time.After(testWait):
		t.Fatal("stop did not return")
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	if !job.ran || job.ctxErr != nil {
		t.Fatalf("job ran=%v ctx err=%v", job.ran, job.ctxErr)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(waited, []time.Duration{drainWait}) || drainWait != 20*time.Second {
		t.Fatalf("waited %v", waited)
	}
}

func TestPollerDrainGivesUp(t *testing.T) {
	tg := faketg.New(t)
	job := newBlockingJob()
	p := pollerFor(t, tg, job.route, func(<-chan struct{}, time.Duration) bool { return false })
	tg.PushMessage(models.ChatTypePrivate, 42, "en", "hi")
	<-job.started
	p.Stop()
	job.mu.Lock()
	defer job.mu.Unlock()
	if !job.ran || job.ctxErr == nil {
		t.Fatalf("job ran=%v ctx err=%v", job.ran, job.ctxErr)
	}
}

func TestPollerLongPollAndUpdates(t *testing.T) {
	tg := faketg.New(t)
	p := pollerFor(t, tg, (&blockingJob{}).route, realWait)
	defer p.Stop()
	calls := tg.WaitFor("getUpdates", 1, testWait)
	if len(calls) == 0 {
		t.Fatal("no getUpdates")
	}
	if pollTimeout != 25*time.Second || calls[0].Params["timeout"] != "24" {
		t.Fatalf("poll timeout %v, sent %q", pollTimeout, calls[0].Params["timeout"])
	}
	got := tg.AllowedUpdates()
	want := []string{"message", "edited_message", "callback_query", "my_chat_member", "chat_member", "chat_join_request"}
	if !slices.Equal(got, want) {
		t.Fatalf("allowed_updates %v", got)
	}
}

func TestPollerErrorsRedacted(t *testing.T) {
	tg := faketg.New(t)
	var out syncBuffer
	tok := "7123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_"
	tg.FailNextWith("getUpdates", 0, 1, 400, "Bad Request: "+tok)
	p, err := startPoller(context.Background(), pollerConfig{
		Token: faketg.Token, Endpoint: tg.URL(), Allowed: AllowedUpdates,
		Log: slog.New(slog.NewTextHandler(&out, nil)), Wait: realWait, Route: (&blockingJob{}).route,
	})
	if err != nil {
		t.Fatal(err)
	}
	tg.WaitFor("getUpdates", 2, 10*time.Second)
	p.Stop()
	log := out.String()
	if !strings.Contains(log, "telegram polling error") || strings.Contains(log, "AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_") {
		t.Fatalf("log:\n%s", log)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

const ubToken = "7001:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

type fakeUserBots struct {
	mu       sync.Mutex
	invalid  []int64
	occupied []time.Time
	cleared  int
	selfs    []string
	seen     []int64
	forwards []userbots.Forward
	reply    userbots.Reply
}

func (f *fakeUserBots) Wanted(context.Context) ([]userbots.Want, error) { return nil, nil }
func (f *fakeUserBots) Register(_ context.Context, fw userbots.Forward) userbots.Reply {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forwards = append(f.forwards, fw)
	return f.reply
}
func (f *fakeUserBots) ObserveSelf(_ context.Context, _ int64, c userbots.Chat, status string, admin bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selfs = append(f.selfs, fmt.Sprintf("%d:%s:%v", c.ID, status, admin))
	return nil
}
func (f *fakeUserBots) Seen(_ context.Context, _ int64, c userbots.Chat) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, c.ID)
	return nil
}
func (f *fakeUserBots) MarkTokenInvalid(_ context.Context, _ int64, rev int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalid = append(f.invalid, rev)
}
func (f *fakeUserBots) MarkOccupied(_ context.Context, _ int64, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.occupied = append(f.occupied, at)
}
func (f *fakeUserBots) ClearOccupied(context.Context, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared++
}

func (f *fakeUserBots) get(fn func(f *fakeUserBots) bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return fn(f)
}

type fakeBotKV struct {
	mu    sync.Mutex
	cool  map[string]time.Time
	lasts int
}

func (k *fakeBotKV) TakeCooldown(_ context.Context, key string, d time.Duration) (bool, time.Duration, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cool == nil {
		k.cool = map[string]time.Time{}
	}
	if _, ok := k.cool[key]; ok {
		return false, d, nil
	}
	k.cool[key] = time.Now()
	return true, 0, nil
}

func (k *fakeBotKV) SetBotLast(context.Context, int64, time.Time) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.lasts++
	return nil
}

type stepClock struct {
	mu   sync.Mutex
	now  time.Time
	step time.Duration
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(c.step)
	return c.now
}

type ubEnv struct {
	tg   *faketg.Server
	ub   *fakeUserBots
	kv   *fakeBotKV
	p    *poller
	hold atomic.Bool
}

func startUserPoller(t *testing.T, spec PollSpec, now func() time.Time, tune ...func(*faketg.Server)) *ubEnv {
	t.Helper()
	e := &ubEnv{tg: faketg.New(t), ub: &fakeUserBots{}, kv: &fakeBotKV{}}
	e.hold.Store(true)
	e.tg.RegisterBot(faketg.BotSpec{Token: ubToken, ID: 7001, Username: "b7001"})
	for _, f := range tune {
		f(e.tg)
	}
	h := &handler{botID: faketg.BotID, log: slog.New(slog.NewTextHandler(io.Discard, nil)), userBots: e.ub, kv: e.kv}
	spec.BotID, spec.Token = 7001, ubToken
	s, err := h.userStarter(Config{Endpoint: e.tg.URL(), OccupiedAfter: 600 * time.Millisecond, ConflictQuiet: 300 * time.Millisecond}, e.hold.Load, now)(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	e.p = s.(*poller)
	t.Cleanup(e.p.Stop)
	return e
}

func (e *ubEnv) wait(t *testing.T, what string, fn func(f *fakeUserBots) bool) {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for !e.ub.get(fn) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *ubEnv) done(t *testing.T) {
	t.Helper()
	select {
	case <-e.p.Done():
	case <-time.After(testWait):
		t.Fatal("poller did not stop itself")
	}
}

func TestUserPollerNoMainBotSetup(t *testing.T) {
	e := startUserPoller(t, PollSpec{Rev: 3}, time.Now)
	calls := e.tg.WaitForToken(ubToken, "getUpdates", 1, testWait)
	if len(calls) == 0 {
		t.Fatal("no getUpdates")
	}
	var got []string
	_ = json.Unmarshal([]byte(calls[0].Params["allowed_updates"]), &got)
	if slices.Contains(got, "callback_query") || !slices.Contains(got, "chat_member") {
		t.Fatalf("allowed %v", got)
	}
	for _, m := range []string{"deleteWebhook", "setMyCommands"} {
		if n := len(e.tg.CallsFor(ubToken, m)); n != 0 {
			t.Fatalf("%s called %d times", m, n)
		}
	}
}

func TestUserPollerUnauthorizedStops(t *testing.T) {
	e := startUserPoller(t, PollSpec{Rev: 3}, time.Now, func(tg *faketg.Server) { tg.FailToken(ubToken, "getUpdates", 1, 401) })
	e.done(t)
	if !e.ub.get(func(f *fakeUserBots) bool { return slices.Equal(f.invalid, []int64{3}) }) {
		t.Fatalf("invalid %v", e.ub.invalid)
	}
	n := len(e.tg.CallsFor(ubToken, "getUpdates"))
	time.Sleep(300 * time.Millisecond)
	if m := len(e.tg.CallsFor(ubToken, "getUpdates")); m != n {
		t.Fatalf("kept polling after 401: %d → %d", n, m)
	}
}

func TestUserPollerPersistentConflictMarksOccupied(t *testing.T) {
	clk := &stepClock{now: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), step: 200 * time.Millisecond}
	e := startUserPoller(t, PollSpec{Rev: 1}, clk.Now, func(tg *faketg.Server) { tg.FailToken(ubToken, "getUpdates", 1000, 409) })
	e.done(t)
	if !e.ub.get(func(f *fakeUserBots) bool { return len(f.occupied) == 1 }) {
		t.Fatal("not marked occupied")
	}
	if n := len(e.tg.CallsFor(ubToken, "deleteWebhook")); n != 0 {
		t.Fatalf("deleteWebhook %d", n)
	}
}

func TestUserPollerShortConflictsNotOccupied(t *testing.T) {
	for _, tc := range []struct {
		name string
		step time.Duration
		hold bool
	}{{"gaps", 400 * time.Millisecond, true}, {"no lease", 200 * time.Millisecond, false}} {
		t.Run(tc.name, func(t *testing.T) {
			clk := &stepClock{now: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), step: tc.step}
			e := startUserPoller(t, PollSpec{Rev: 1}, clk.Now, func(tg *faketg.Server) { tg.FailToken(ubToken, "getUpdates", 4, 409) })
			e.hold.Store(tc.hold)
			e.tg.WaitForToken(ubToken, "getUpdates", 6, testWait)
			select {
			case <-e.p.Done():
				t.Fatal("poller stopped")
			default:
			}
			if e.ub.get(func(f *fakeUserBots) bool { return len(f.occupied) != 0 }) {
				t.Fatal("marked occupied")
			}
		})
	}
}

func TestUserPollerTrialRun(t *testing.T) {
	since := time.Now()
	e := startUserPoller(t, PollSpec{Rev: 1, OccupiedSince: &since}, time.Now)
	e.wait(t, "cleared after a quiet window", func(f *fakeUserBots) bool { return f.cleared == 1 })

	e = startUserPoller(t, PollSpec{Rev: 1, OccupiedSince: &since}, time.Now, func(tg *faketg.Server) { tg.FailToken(ubToken, "getUpdates", 1, 409) })
	e.done(t)
	time.Sleep(400 * time.Millisecond)
	if e.ub.get(func(f *fakeUserBots) bool { return f.cleared != 0 || len(f.occupied) != 0 }) {
		t.Fatal("trial with a conflict cleared or re-marked")
	}
}

func TestUserPollerUpdates(t *testing.T) {
	e := startUserPoller(t, PollSpec{Rev: 1}, time.Now)
	e.tg.NewGroup(-100, "g", models.ChatTypeSupergroup)
	e.tg.AddMemberSilently(-100, 60, models.ChatMemberTypeOwner)
	e.tg.SetBotStatusFor(ubToken, -100, 60, models.ChatMemberTypeAdministrator, true)
	e.wait(t, "observe self", func(f *fakeUserBots) bool { return slices.Equal(f.selfs, []string{"-100:present:true"}) })
	e.tg.PushGroupText(-100, 60, "hi")
	e.wait(t, "seen", func(f *fakeUserBots) bool { return slices.Contains(f.seen, -100) })

	e.tg.PushPrivateTo(ubToken, 42, "zh", "hello")
	e.tg.PushPrivateTo(ubToken, 42, "zh", "again")
	sent := func() []faketg.SentMessage { return e.tg.SentBy(ubToken, 42) }
	deadline := time.Now().Add(testWait)
	for len(sent()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if s := sent(); len(s) != 1 || s[0].Text != botmsg.Text("zh", botmsg.KindUserBotAbout, nil) {
		t.Fatalf("dm replies %+v", s)
	}
	if len(e.tg.SentBy(faketg.Token, 42)) != 0 {
		t.Fatal("main bot replied")
	}
	e.kv.mu.Lock()
	defer e.kv.mu.Unlock()
	if e.kv.lasts != 1 {
		t.Fatalf("rg:bots:last written %d times", e.kv.lasts)
	}
}

func TestMainBotForwardRegisters(t *testing.T) {
	tg := faketg.New(t)
	ub := &fakeUserBots{reply: userbots.Reply{Code: "registered", Kind: botmsg.KindUserBotAbout}}
	h := &handler{botID: faketg.BotID, log: slog.New(slog.NewTextHandler(io.Discard, nil)), userBots: ub}
	p := pollerFor(t, tg, h.route, realWait)
	defer p.Stop()
	tg.PushBotFatherForward(42, "/start "+faketg.BotFatherTokenText(ubToken))
	deadline := time.Now().Add(testWait)
	for len(tg.Sent(42)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !ub.get(func(f *fakeUserBots) bool {
		return len(f.forwards) == 1 && f.forwards[0].FromID == 42 && f.forwards[0].OriginKind == userbots.OriginUser &&
			f.forwards[0].OriginID == faketg.BotFatherID && f.forwards[0].OriginIsBot && f.forwards[0].OriginUsername == "BotFather" &&
			strings.Contains(f.forwards[0].Text, ubToken)
	}) {
		t.Fatalf("forwards %+v", ub.forwards)
	}
	if s := tg.Sent(42); len(s) != 1 || s[0].Text != botmsg.Text("", botmsg.KindUserBotAbout, nil) {
		t.Fatalf("reply %+v", s)
	}
}

func TestMainBotHandTypedToken(t *testing.T) {
	tg := faketg.New(t)
	ub := &fakeUserBots{}
	h := &handler{botID: faketg.BotID, log: slog.New(slog.NewTextHandler(io.Discard, nil)), userBots: ub}
	p := pollerFor(t, tg, h.route, realWait)
	defer p.Stop()
	tg.PushMessage(models.ChatTypePrivate, 42, "zh", "my token "+ubToken)
	tg.PushMessage(models.ChatTypePrivate, 43, "", "just chatting")
	deadline := time.Now().Add(testWait)
	for len(tg.Sent(42)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	s := tg.Sent(42)
	if len(s) != 1 || s[0].Text != botmsg.Text("zh", botmsg.KindRegNotBotFather, nil) || strings.Contains(s[0].Text, ubToken) {
		t.Fatalf("reply %+v", s)
	}
	if len(tg.Sent(43)) != 0 || ub.get(func(f *fakeUserBots) bool { return len(f.forwards) != 0 }) {
		t.Fatal("plain text answered or registered")
	}
}

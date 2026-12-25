package groups

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

var (
	errForbidden    = fmt.Errorf("%w, Forbidden: bot was kicked from the supergroup chat", bot.ErrorForbidden)
	errChatNotFound = fmt.Errorf("%w, Bad Request: chat not found", bot.ErrorBadRequest)
	errOtherBad     = fmt.Errorf("%w, Bad Request: something else", bot.ErrorBadRequest)
	errNetwork      = errors.New("dial tcp: connection refused")
)

// doneCounter counts how many callers reached their wait on the shared sync.
type doneCounter struct {
	context.Context

	n *waitCount
}

type waitCount struct {
	n atomic.Int32
	// poke has room for one pending wake-up, so a send that finds it full loses nothing.
	poke chan struct{}
}

func newWaitCount() *waitCount { return &waitCount{poke: make(chan struct{}, 1)} }

func (w *waitCount) atLeast(t *testing.T, n int32) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for w.n.Load() < n {
		select {
		case <-w.poke:
		case <-deadline:
			t.Fatalf("only %d callers reached the wait, want %d", w.n.Load(), n)
		}
	}
}

func (c doneCounter) Done() <-chan struct{} {
	c.n.n.Add(1)
	select {
	case c.n.poke <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func (h *harness) gate() chan struct{} {
	g := make(chan struct{})
	h.tg.set(func() { h.tg.gate = g })
	return g
}

func TestSyncSingleFlight(t *testing.T) {
	h := newHarness(t)
	g := h.seed(t, -10, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.admins[-10] = []telegram.ChatMember{botMember(), owner(1, "Ann")} })
	gate := h.gate()

	const n = 6
	waiting := newWaitCount()
	results := make([]SyncResult, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			results[i], errs[i] = h.svc.Sync(doneCounter{context.Background(), waiting}, g, SyncOptions{})
		})
	}
	waiting.atLeast(t, n)
	close(gate)
	wg.Wait()
	if c := h.tg.count("admins:"); c != 1 {
		t.Fatalf("getChatAdministrators called %d times", c)
	}
	for i := range n {
		if errs[i] != nil || results[i] != (SyncResult{ChatID: -10, Present: true}) {
			t.Fatalf("caller %d: %+v %v", i, results[i], errs[i])
		}
	}
	if a := h.admins(t, g.ID); len(a) != 1 || a[0].TelegramID != 1 || a[0].AdminType != store.AdminTypeOwner {
		t.Fatalf("admins = %+v", a)
	}
	if _, err := h.svc.Sync(context.Background(), g, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if c := h.tg.count("admins:"); c != 2 {
		t.Fatalf("finished flight was reused: %d calls", c)
	}
}

func TestSyncWaiterCancelDoesNotAffectOthers(t *testing.T) {
	h := newHarness(t)
	g := h.seed(t, -11, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.admins[-11] = []telegram.ChatMember{botMember()} })
	gate := h.gate()
	entered := make(chan struct{}, 1)
	h.tg.set(func() { h.tg.entered = entered })

	waiting := newWaitCount()
	cctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := h.svc.Sync(doneCounter{cctx, waiting}, g, SyncOptions{})
		first <- err
	}()
	second := make(chan error, 1)
	go func() {
		_, err := h.svc.Sync(doneCounter{context.Background(), waiting}, g, SyncOptions{})
		second <- err
	}()
	waiting.atLeast(t, 2)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("sync never reached getChatAdministrators")
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller: %v", err)
	}
	h.tg.mu.Lock()
	inflightCtxErr := h.tg.lastCtx.Err()
	h.tg.mu.Unlock()
	if inflightCtxErr != nil {
		t.Fatalf("caller cancel reached the sync: %v", inflightCtxErr)
	}
	close(gate)
	if err := <-second; err != nil {
		t.Fatalf("other caller: %v", err)
	}
	if h.group(t, -11).AdminsSyncedAt == nil {
		t.Fatal("sync did not complete")
	}
}

func TestSyncLifetimeCancel(t *testing.T) {
	life, stop := context.WithCancel(context.Background())
	h := newHarness(t, func(o *Options) { o.Lifetime = life })
	g := h.seed(t, -12, store.BotStatusPresent, -1)
	_ = h.gate()
	entered := make(chan struct{}, 1)
	h.tg.set(func() { h.tg.entered = entered })
	done := make(chan error, 1)
	go func() {
		_, err := h.svc.Sync(context.Background(), g, SyncOptions{})
		done <- err
	}()
	<-entered
	stop()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("sync succeeded after lifetime cancel")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight sync not cancelled")
	}
	if got := h.group(t, -12); got.BotStatus != store.BotStatusPresent || got.AdminsSyncedAt != nil {
		t.Fatalf("registration changed: %+v", got)
	}
}

func TestSyncBackoff(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	g := h.seed(t, -13, store.BotStatusPresent, -1)
	if err := h.kv.SetBackoff(ctx, kv.GroupBackoffKey(-13), time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Sync(ctx, g, SyncOptions{}); !errors.Is(err, ErrBackedOff) {
		t.Fatalf("err = %v", err)
	}
	if c := h.tg.count("admins:"); c != 0 {
		t.Fatalf("request sent while backed off: %d", c)
	}

	cases := []struct {
		chat int64
		err  error
		want time.Duration
	}{
		{-14, errNetwork, 5 * time.Second},
		{-15, errOtherBad, 5 * time.Second},
		{-16, &bot.TooManyRequestsError{Message: "Too Many Requests", RetryAfter: 37}, 37 * time.Second},
	}
	for _, c := range cases {
		g := h.seed(t, c.chat, store.BotStatusPresent, time.Minute, store.GroupAdmin{TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "Ann"})
		h.tg.set(func() { h.tg.adminsErr[c.chat] = c.err })
		_, err := h.svc.Sync(ctx, g, SyncOptions{})
		if !errors.Is(err, ErrTelegram) {
			t.Fatalf("chat %d: err = %v", c.chat, err)
		}
		if d := h.mr.TTL(kv.GroupBackoffKey(c.chat)); d != c.want {
			t.Fatalf("chat %d: backoff = %v, want %v", c.chat, d, c.want)
		}
		got := h.group(t, c.chat)
		if got.BotStatus != store.BotStatusPresent || !got.AdminsSyncedAt.Equal(*g.AdminsSyncedAt) || len(h.admins(t, g.ID)) != 1 {
			t.Fatalf("chat %d: unrecognized error changed the registration: %+v", c.chat, got)
		}
		before := h.tg.count("admins:")
		if _, err := h.svc.Sync(ctx, g, SyncOptions{}); !errors.Is(err, ErrBackedOff) || h.tg.count("admins:") != before {
			t.Fatalf("chat %d: backoff not honoured: %v", c.chat, err)
		}
	}
}

func TestSyncGone(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	for i, err := range []error{errForbidden, errChatNotFound} {
		chat := int64(-20 - i)
		g := h.seed(t, chat, store.BotStatusPresent, time.Minute, store.GroupAdmin{TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "Ann"})
		h.tg.set(func() { h.tg.adminsErr[chat] = err })
		res, serr := h.svc.Sync(ctx, g, SyncOptions{})
		if serr != nil || res.Present {
			t.Fatalf("chat %d: %+v %v", chat, res, serr)
		}
		got := h.group(t, chat)
		if got.BotStatus != store.BotStatusLeft || got.LeftAt == nil || len(h.admins(t, g.ID)) != 1 {
			t.Fatalf("chat %d: %+v", chat, got)
		}
		if h.mr.Exists(kv.GroupBackoffKey(chat)) {
			t.Fatalf("chat %d: gone must not back off", chat)
		}
	}
}

func TestSyncRecordsStartTime(t *testing.T) {
	h := newHarness(t)
	g := h.seed(t, -30, store.BotStatusPresent, -1)
	start := h.clock.Now()
	h.tg.set(func() {
		h.tg.admins[-30] = []telegram.ChatMember{botMember(), admin(2, "Bo")}
		h.tg.onAdmins = func() { h.clock.Add(3 * time.Second) }
	})
	if _, err := h.svc.Sync(context.Background(), g, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := h.group(t, -30).AdminsSyncedAt; got == nil || !got.Equal(start) {
		t.Fatalf("admins_synced_at = %v, want fetch start %v", got, start)
	}
}

func TestSyncPublicSupergroupAsksAboutBot(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	list := []telegram.ChatMember{owner(1, "Ann"), {UserID: 5, IsBot: true, Status: "administrator"}}

	g := h.seed(t, -40, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.admins[-40] = list; h.tg.member[-40] = false })
	if res, err := h.svc.Sync(ctx, g, SyncOptions{}); err != nil || res.Present {
		t.Fatalf("%+v %v", res, err)
	}
	if h.tg.count("member:-40") != 1 || h.group(t, -40).BotStatus != store.BotStatusLeft {
		t.Fatal("list without bot and not a member must mark left")
	}

	g = h.seed(t, -41, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.admins[-41] = list; h.tg.member[-41] = true })
	if res, err := h.svc.Sync(ctx, g, SyncOptions{}); err != nil || !res.Present {
		t.Fatalf("%+v %v", res, err)
	}
	a := h.admins(t, g.ID)
	if len(a) != 1 || a[0].TelegramID != 1 {
		t.Fatalf("bots must be dropped from the admin list: %+v", a)
	}

	g = h.seed(t, -42, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.admins[-42] = list; h.tg.memberErr[-42] = errForbidden })
	if _, err := h.svc.Sync(ctx, g, SyncOptions{}); err != nil || h.group(t, -42).BotStatus != store.BotStatusLeft {
		t.Fatalf("forbidden membership: %v", err)
	}

	g = h.seed(t, -43, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.admins[-43] = []telegram.ChatMember{botMember(), owner(1, "Ann")} })
	if _, err := h.svc.Sync(ctx, g, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if h.tg.count("member:-43") != 0 {
		t.Fatal("asked about the bot although it was in the list")
	}
}

func TestSyncFindsMigration(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	g := h.seed(t, -50, store.BotStatusPresent, -1)
	g.Type = "group"
	h.db.Model(g).Update("type", "group")
	h.allow(t, -50)
	h.tg.set(func() {
		h.tg.adminsErr[-50] = &bot.MigrateError{Message: "Bad Request: group chat was upgraded to a supergroup chat", MigrateToChatID: -1005}
		h.tg.admins[-1005] = []telegram.ChatMember{botMember(), owner(1, "Ann")}
	})
	res, err := h.svc.Sync(ctx, g, SyncOptions{})
	if err != nil || res != (SyncResult{ChatID: -1005, Present: true}) {
		t.Fatalf("%+v %v", res, err)
	}
	got := h.group(t, -1005)
	if got.ID != g.ID || got.Type != "supergroup" || got.AdminsSyncedAt == nil || len(h.admins(t, g.ID)) != 1 {
		t.Fatalf("group = %+v", got)
	}
	if ok, _ := store.AllowlistContains(ctx, h.db, -1005); !ok {
		t.Fatal("allowlist entry not re-keyed")
	}
	if h.mr.Exists(kv.GroupBackoffKey(-50)) {
		t.Fatal("migration must not back off")
	}
}

func TestProbeOfUpgradedGroupFindsMigration(t *testing.T) {
	ctx := context.Background()

	t.Run("migrated basic group keeps its registration", func(t *testing.T) {
		h := newHarness(t)
		h.setMode(t, store.AccessModeAllowlist)
		other := h.seed(t, -71, store.BotStatusPresent, time.Minute)
		h.db.Model(other).Update("type", "group")
		h.allow(t, -71)
		g := h.seed(t, -70, store.BotStatusPresent, time.Minute)
		h.db.Model(g).Update("type", "group")
		h.allow(t, -70)
		h.tg.set(func() {
			h.tg.admins[-71] = []telegram.ChatMember{botMember(), owner(2, "Bo")}
			h.tg.adminsErr[-70] = &bot.MigrateError{Message: "Bad Request: group chat was upgraded to a supergroup chat", MigrateToChatID: -1007}
			h.tg.admins[-1007] = []telegram.ChatMember{botMember(), owner(1, "Ann")}
		})
		h.svc.Probe(ctx, -1007, "G", "supergroup")
		got := h.group(t, -1007)
		if got.ID != g.ID || got.Type != "supergroup" || got.BotStatus != store.BotStatusPresent {
			t.Fatalf("group = %+v", got)
		}
		if c := h.tg.count("leave:"); c != 0 {
			t.Fatalf("bot left %d times", c)
		}
		var n int64
		h.db.Model(&store.Group{}).Count(&n)
		if n != 2 {
			t.Fatalf("%d groups", n)
		}
	})

	t.Run("genuinely new supergroup is still blocked", func(t *testing.T) {
		h := newHarness(t)
		h.setMode(t, store.AccessModeAllowlist)
		g := h.seed(t, -72, store.BotStatusPresent, time.Minute)
		h.db.Model(g).Update("type", "group")
		h.tg.set(func() {
			h.tg.admins[-72] = []telegram.ChatMember{botMember(), owner(2, "Bo")}
			h.tg.admins[-1008] = []telegram.ChatMember{botMember(), owner(1, "Ann")}
		})
		h.svc.Probe(ctx, -1008, "G", "supergroup")
		if c := h.tg.count("admins:-72"); c != 1 {
			t.Fatalf("basic group synced %d times", c)
		}
		if c := h.tg.count("leave:-1008"); c != 1 {
			t.Fatalf("bot left %d times", c)
		}
	})
}

func TestEnsureFresh(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	refresh := h.svc.AdminRefresh()
	ann := store.GroupAdmin{TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "Ann"}

	fresh := h.seed(t, -60, store.BotStatusPresent, refresh-time.Second, ann)
	fr, err := h.svc.EnsureFresh(ctx, fresh)
	if err != nil || fr.Stale || fr.Gone || fr.Group.ID != fresh.ID || h.tg.count("admins:-60") != 0 {
		t.Fatalf("fresh: %+v %v", fr, err)
	}

	stale := h.seed(t, -61, store.BotStatusPresent, refresh+time.Second, ann)
	h.tg.set(func() { h.tg.admins[-61] = []telegram.ChatMember{botMember(), admin(2, "Bo")} })
	fr, err = h.svc.EnsureFresh(ctx, stale)
	if err != nil || fr.Stale || fr.Gone || !fr.Group.AdminsSyncedAt.Equal(h.clock.Now()) {
		t.Fatalf("refreshed: %+v %v", fr, err)
	}
	if a := h.admins(t, stale.ID); len(a) != 1 || a[0].TelegramID != 2 {
		t.Fatalf("admins = %+v", a)
	}

	usable := h.seed(t, -62, store.BotStatusPresent, 3*refresh, ann)
	h.tg.set(func() { h.tg.adminsErr[-62] = errNetwork })
	fr, err = h.svc.EnsureFresh(ctx, usable)
	if err != nil || !fr.Stale || fr.Gone || fr.Group.ID != usable.ID {
		t.Fatalf("stale usable: %+v %v", fr, err)
	}

	for _, ago := range []time.Duration{3*refresh + time.Second, -1} {
		chat := int64(-63)
		if ago < 0 {
			chat = -64
		}
		g := h.seed(t, chat, store.BotStatusPresent, ago, ann)
		h.tg.set(func() { h.tg.adminsErr[chat] = errNetwork })
		if _, err := h.svc.EnsureFresh(ctx, g); !errors.Is(err, ErrAdminsUnavailable) {
			t.Fatalf("chat %d unavailable: %v", chat, err)
		}
	}

	gone := h.seed(t, -65, store.BotStatusPresent, refresh+time.Second, ann)
	h.tg.set(func() { h.tg.adminsErr[-65] = errForbidden })
	fr, err = h.svc.EnsureFresh(ctx, gone)
	if err != nil || !fr.Gone {
		t.Fatalf("gone: %+v %v", fr, err)
	}

	late := h.seed(t, -66, store.BotStatusPresent, refresh+time.Second, ann)
	h.tg.set(func() { h.tg.admins[-66] = []telegram.ChatMember{botMember(), owner(1, "Ann")} })
	if _, err := h.svc.EnsureFresh(ctx, late); err != nil {
		t.Fatal(err)
	}
	fr, err = h.svc.EnsureFresh(ctx, late)
	if err != nil || fr.Stale || h.tg.count("admins:-66") != 1 {
		t.Fatalf("stale row read before another sync finished: %+v %v, calls %d", fr, err, h.tg.count("admins:-66"))
	}
}

func TestObserveJoinAndLeave(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.tg.set(func() { h.tg.admins[-70] = []telegram.ChatMember{botMember(), owner(1, "Ann")} })
	obs := joinObs(SourceUpdate)
	obs.ChatID = -70
	if err := h.svc.Observe(ctx, obs); err != nil {
		t.Fatal(err)
	}
	g := h.group(t, -70)
	if g.BotStatus != store.BotStatusPresent || *g.AddedByID != 2 || g.Title != "New" || g.AdminsSyncedAt == nil {
		t.Fatalf("group = %+v", g)
	}
	if len(h.admins(t, g.ID)) != 1 || h.tg.count("admins:-70") != 1 {
		t.Fatal("join did not sync the admin list")
	}
	if err := h.svc.Observe(ctx, obs); err != nil {
		t.Fatal(err)
	}
	if h.tg.count("admins:-70") != 1 {
		t.Fatal("repeated join synced again")
	}

	if err := h.svc.Observe(ctx, Observation{ChatID: -70, Member: &MemberChange{TelegramID: 3, AdminType: store.AdminTypeAdmin, DisplayName: "Cy"}}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Observe(ctx, Observation{ChatID: -70, Member: &MemberChange{TelegramID: 1}}); err != nil {
		t.Fatal(err)
	}
	a := h.admins(t, g.ID)
	if len(a) != 1 || a[0].TelegramID != 3 || !h.group(t, -70).AdminsSyncedAt.Equal(*g.AdminsSyncedAt) {
		t.Fatalf("member changes: %+v", a)
	}

	if err := h.svc.Observe(ctx, Observation{ChatID: -70, Present: new(false)}); err != nil {
		t.Fatal(err)
	}
	if got := h.group(t, -70); got.BotStatus != store.BotStatusLeft || got.ID != g.ID || len(h.admins(t, g.ID)) != 1 {
		t.Fatalf("left: %+v", got)
	}
}

func TestObserveBlockedJoin(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.setMode(t, store.AccessModeAllowlist)
	obs := joinObs(SourceUpdate)
	obs.ChatID = -80
	for i := 1; i <= 2; i++ {
		if err := h.svc.Observe(ctx, obs); err != nil {
			t.Fatal(err)
		}
		req, err := store.GetAdmissionRequest(ctx, h.db, -80)
		if err != nil || req.Count != i || *req.AddedByID != 2 {
			t.Fatalf("join %d: %+v %v", i, req, err)
		}
		if h.tg.count("send:-80") != i || h.tg.count("leave:-80") != i {
			t.Fatalf("join %d: notices=%d leaves=%d", i, h.tg.count("send:-80"), h.tg.count("leave:-80"))
		}
	}
	if _, err := store.GetGroupByChatID(ctx, h.db, -80); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("blocked group registered: %v", err)
	}

	probe := joinObs(SourceProbe)
	probe.ChatID = -80
	if err := h.svc.Observe(ctx, probe); err != nil {
		t.Fatal(err)
	}
	if req, _ := store.GetAdmissionRequest(ctx, h.db, -80); req.Count != 2 || h.tg.count("send:-80") != 2 || h.tg.count("leave:-80") != 3 {
		t.Fatalf("probe retry: %+v notices=%d", req, h.tg.count("send:-80"))
	}

	probe.ChatID = -81
	if err := h.svc.Observe(ctx, probe); err != nil {
		t.Fatal(err)
	}
	if req, err := store.GetAdmissionRequest(ctx, h.db, -81); err != nil || req.Count != 1 || req.AddedByID != nil || h.tg.count("send:-81") != 1 {
		t.Fatalf("first probe: %+v %v", req, err)
	}

	h.allow(t, -82)
	obs.ChatID = -82
	h.tg.set(func() { h.tg.admins[-82] = []telegram.ChatMember{botMember()} })
	if err := h.svc.Observe(ctx, obs); err != nil {
		t.Fatal(err)
	}
	if h.group(t, -82).BotStatus != store.BotStatusPresent || h.tg.count("leave:-82") != 0 {
		t.Fatal("allowlisted join blocked")
	}
}

func TestObserveMigrationOrders(t *testing.T) {
	ctx := context.Background()
	ann := store.GroupAdmin{TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "Ann"}

	t.Run("migration before new id is seen", func(t *testing.T) {
		h := newHarness(t)
		old := h.seed(t, -1, store.BotStatusPresent, time.Minute, ann)
		h.allow(t, -1)
		for range 3 {
			if err := h.svc.ObserveMigration(ctx, -1, -1001); err != nil {
				t.Fatal(err)
			}
		}
		got := h.group(t, -1001)
		if got.ID != old.ID || got.Type != "supergroup" || got.BotStatus != store.BotStatusPresent || len(h.admins(t, old.ID)) != 1 {
			t.Fatalf("group = %+v", got)
		}
		if _, err := store.GetGroupByChatID(ctx, h.db, -1); !errors.Is(err, store.ErrNotFound) {
			t.Fatal("old id still registered")
		}
		if ok, _ := store.AllowlistContains(ctx, h.db, -1001); !ok {
			t.Fatal("allowlist not re-keyed")
		}
		if err := h.svc.Observe(ctx, Observation{ChatID: -1001, Present: new(true), Source: SourceUpdate}); err != nil {
			t.Fatal(err)
		}
		var n int64
		h.db.Model(&store.Group{}).Count(&n)
		if n != 1 {
			t.Fatalf("%d groups after later update", n)
		}
	})

	t.Run("new id registered first", func(t *testing.T) {
		h := newHarness(t)
		old := h.seed(t, -2, store.BotStatusLeft, time.Minute, ann)
		dup := h.seed(t, -1002, store.BotStatusPresent, -1, store.GroupAdmin{TelegramID: 9, AdminType: store.AdminTypeOwner, DisplayName: "Z"})
		if err := store.SaveAdmissionRequest(ctx, h.db, &store.AdmissionRequest{ChatID: -2, Title: "old", FirstSeenAt: tNow, LastSeenAt: tNow, Count: 4, Status: store.AdmissionRejected}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveAdmissionRequest(ctx, h.db, &store.AdmissionRequest{ChatID: -1002, Title: "new", FirstSeenAt: tNow, LastSeenAt: tNow, Count: 1, Status: store.AdmissionPending}); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.svc.ObserveMigration(ctx, -2, -1002); err != nil {
				t.Fatal(err)
			}
		}
		got := h.group(t, -1002)
		if got.ID != old.ID || got.BotStatus != store.BotStatusPresent || got.Type != "supergroup" {
			t.Fatalf("group = %+v", got)
		}
		if _, err := store.GetGroup(ctx, h.db, dup.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatal("duplicate row kept")
		}
		if a := h.admins(t, old.ID); len(a) != 1 || a[0].TelegramID != 1 {
			t.Fatalf("admins = %+v", a)
		}
		if req, err := store.GetAdmissionRequest(ctx, h.db, -1002); err != nil || req.Count != 4 {
			t.Fatalf("request from old id must win: %+v %v", req, err)
		}
	})

	t.Run("service bots", func(t *testing.T) {
		h := newHarness(t)
		old := h.seed(t, -4, store.BotStatusPresent, time.Minute, ann)
		dup := h.seed(t, -1004, store.BotStatusPresent, -1)
		for _, id := range []int64{70, 71} {
			if err := h.db.Create(&store.UserBot{BotID: id, OwnerTgID: 1, Username: "b", Name: "b", TokenRev: id, TokenState: store.UserBotTokenOK, RegisteredAt: tNow}).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := h.db.Transaction(func(tx *gorm.DB) error {
			if err := store.SetServiceBot(ctx, tx, old.ID, store.ServiceBotKindUser, 70, tNow); err != nil {
				return err
			}
			return store.SetServiceBot(ctx, tx, dup.ID, store.ServiceBotKindUser, 71, tNow)
		}); err != nil {
			t.Fatal(err)
		}
		if err := h.db.Omit("Group").Create(&store.UserBotGrant{BotID: 70, GroupID: old.ID, Allowed: true, ChangedAt: tNow}).Error; err != nil {
			t.Fatal(err)
		}
		if err := h.db.Omit("Group").Create(&store.UserBotGrant{BotID: 71, GroupID: dup.ID, Allowed: true, ChangedAt: tNow}).Error; err != nil {
			t.Fatal(err)
		}
		if err := h.svc.ObserveMigration(ctx, -4, -1004); err != nil {
			t.Fatal(err)
		}
		got := h.group(t, -1004)
		if got.ID != old.ID || got.ServiceBotKind != store.ServiceBotKindUser || got.ServiceBotID == nil || *got.ServiceBotID != 70 {
			t.Fatalf("binding lost: %+v", got)
		}
		if gr, err := store.GetUserBotGrant(ctx, h.db, 70, old.ID); err != nil || !gr.Allowed {
			t.Fatalf("grant lost: %+v %v", gr, err)
		}
		b, err := store.GetUserBot(ctx, h.db, 71)
		if err != nil || b.IdleSince == nil {
			t.Fatalf("merged-away binding not cleared: %+v %v", b, err)
		}
		var n int64
		h.db.Model(&store.UserBotGrant{}).Where("bot_id = ?", 71).Count(&n)
		if n != 0 {
			t.Fatalf("grants of the deleted row: %d", n)
		}
	})

	t.Run("unknown old id", func(t *testing.T) {
		h := newHarness(t)
		g := h.seed(t, -1003, store.BotStatusPresent, -1)
		if err := h.svc.ObserveMigration(ctx, -3, -1003); err != nil {
			t.Fatal(err)
		}
		if got := h.group(t, -1003); !reflect.DeepEqual(got.ID, g.ID) || got.BotStatus != store.BotStatusPresent {
			t.Fatalf("group = %+v", got)
		}
	})
}

func TestEnforce(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	h.seed(t, -90, store.BotStatusPresent, -1)
	h.svc.Enforce(ctx, -90, true)
	if h.tg.count("send:-90") != 1 || h.tg.count("leave:-90") != 1 || h.group(t, -90).BotStatus != store.BotStatusLeft {
		t.Fatal("enforce with notice")
	}

	h.seed(t, -91, store.BotStatusPresent, -1)
	h.svc.Enforce(ctx, -91, false)
	if h.tg.count("send:-91") != 0 || h.group(t, -91).BotStatus != store.BotStatusLeft {
		t.Fatal("retry must not send the notice")
	}

	h.seed(t, -92, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.leaveErr[-92] = errNetwork })
	h.svc.Enforce(ctx, -92, false)
	if h.group(t, -92).BotStatus != store.BotStatusPresent || h.mr.TTL(kv.GroupBackoffKey(-92)) != 5*time.Second {
		t.Fatal("failed leave must back off and keep present")
	}
	h.svc.Enforce(ctx, -92, true)
	if h.tg.count("leave:-92") != 1 || h.tg.count("send:-92") != 0 {
		t.Fatal("backed-off enforce still talked to Telegram")
	}

	h.seed(t, -93, store.BotStatusPresent, -1)
	h.tg.set(func() { h.tg.leaveErr[-93] = errForbidden })
	h.svc.Enforce(ctx, -93, false)
	if h.group(t, -93).BotStatus != store.BotStatusLeft || h.mr.Exists(kv.GroupBackoffKey(-93)) {
		t.Fatal("gone on leave must count as left")
	}

	quiet := newHarness(t, func(o *Options) { o.LeaveNotice = false })
	quiet.svc.Enforce(ctx, -94, true)
	if quiet.tg.count("send:") != 0 || quiet.tg.count("leave:-94") != 1 {
		t.Fatal("leave_notice=false still sent the notice")
	}
}

func TestRefreshInfo(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, func(o *Options) { o.ManualCooldown = 30 * time.Second })
	g := h.seed(t, -100, store.BotStatusPresent, -1)
	h.tg.set(func() {
		h.tg.admins[-100] = []telegram.ChatMember{botMember(), owner(1, "Ann")}
		h.tg.chat[-100] = telegram.ChatInfo{ID: -100, Type: "supergroup", Title: "Renamed"}
	})
	r, err := h.svc.RefreshInfo(ctx, g)
	if err != nil || r.Result != RefreshDone || r.RetryAfter != 30*time.Second {
		t.Fatalf("%+v %v", r, err)
	}
	if h.group(t, -100).Title != "Renamed" || h.tg.count("chat:-100") != 1 {
		t.Fatal("refresh did not fetch chat info")
	}
	h.mr.FastForward(10 * time.Second)
	r, err = h.svc.RefreshInfo(ctx, g)
	if err != nil || r.Result != RefreshCooldown || r.RetryAfter != 20*time.Second || h.tg.count("admins:-100") != 1 {
		t.Fatalf("cooldown: %+v %v", r, err)
	}

	h.mr.FastForward(21 * time.Second)
	h.tg.set(func() { h.tg.chatErr[-100] = errNetwork })
	r, err = h.svc.RefreshInfo(ctx, g)
	if err != nil || r.Result != RefreshFailed || r.RetryAfter != 30*time.Second {
		t.Fatalf("failed: %+v %v", r, err)
	}
	h.mr.FastForward(6 * time.Second)
	if r, _ := h.svc.RefreshInfo(ctx, g); r.Result != RefreshCooldown {
		t.Fatalf("failed refresh must keep the cooldown: %+v", r)
	}
}

func TestSweepOnce(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	refresh := h.svc.AdminRefresh()
	h.seed(t, -201, store.BotStatusPresent, refresh+time.Minute)
	h.seed(t, -202, store.BotStatusPresent, -1)
	h.seed(t, -203, store.BotStatusPresent, refresh+time.Hour)
	h.seed(t, -204, store.BotStatusPresent, refresh-time.Second)
	h.seed(t, -205, store.BotStatusLeft, -1)
	h.seed(t, -206, store.BotStatusPresent, -1)
	for _, c := range []int64{-201, -202, -203, -206} {
		h.tg.set(func() { h.tg.admins[c] = []telegram.ChatMember{botMember()} })
	}
	if err := h.svc.SweepOnce(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var order []string
	order = append(order, h.tg.calls...)
	if len(order) != 4 {
		t.Fatalf("calls = %v", order)
	}
	never := map[string]bool{order[0]: true, order[1]: true}
	if !never["admins:-202"] || !never["admins:-206"] || order[2] != "admins:-203" || order[3] != "admins:-201" {
		t.Fatalf("sweep order = %v", order)
	}
	if err := h.svc.SweepOnce(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if len(h.tg.calls) != 4 {
		t.Fatalf("synced groups swept again: %v", h.tg.calls)
	}
}

func TestRefreshInfoDoesNotJoinPlainSync(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	g := h.seed(t, -110, store.BotStatusPresent, -1)
	h.tg.set(func() {
		h.tg.admins[-110] = []telegram.ChatMember{botMember(), owner(1, "Ann")}
		h.tg.chat[-110] = telegram.ChatInfo{ID: -110, Type: "supergroup", Title: "Renamed"}
	})
	gate := h.gate()
	entered := make(chan struct{}, 4)
	h.tg.set(func() { h.tg.entered = entered })
	plain := make(chan error, 1)
	go func() {
		_, err := h.svc.Sync(ctx, g, SyncOptions{})
		plain <- err
	}()
	<-entered
	refreshed := make(chan RefreshResult, 1)
	go func() {
		r, _ := h.svc.RefreshInfo(ctx, g)
		refreshed <- r
	}()
	<-entered
	close(gate)
	if err := <-plain; err != nil {
		t.Fatal(err)
	}
	if r := <-refreshed; r.Result != RefreshDone {
		t.Fatalf("refresh = %+v", r)
	}
	if h.tg.count("chat:-110") != 1 || h.group(t, -110).Title != "Renamed" {
		t.Fatal("刷新群信息 joined a plain sync and skipped getChat")
	}
}

func TestEnforceKeepsNoticeThroughBackoff(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.seed(t, -120, store.BotStatusPresent, -1)
	if err := h.kv.SetBackoff(ctx, kv.GroupBackoffKey(-120), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	h.svc.Enforce(ctx, -120, true)
	if len(h.tg.calls) != 0 {
		t.Fatalf("backed off enforce called Telegram: %v", h.tg.calls)
	}
	h.mr.FastForward(6 * time.Second)
	h.tg.set(func() { h.tg.leaveErr[-120] = errNetwork })
	h.svc.Enforce(ctx, -120, false)
	if h.tg.count("send:-120") != 1 || h.tg.count("leave:-120") != 1 {
		t.Fatalf("first leave that ran: %v", h.tg.calls)
	}
	h.mr.FastForward(6 * time.Second)
	h.tg.set(func() { delete(h.tg.leaveErr, -120) })
	h.svc.Enforce(ctx, -120, false)
	if h.tg.count("send:-120") != 1 || h.tg.count("leave:-120") != 2 || h.group(t, -120).BotStatus != store.BotStatusLeft {
		t.Fatalf("notice must go out once per leave: %v", h.tg.calls)
	}

	h.seed(t, -121, store.BotStatusPresent, -1)
	h.svc.Enforce(ctx, -121, false)
	if h.tg.count("send:-121") != 0 {
		t.Fatal("a leave without a pending notice sent one")
	}

	quiet := newHarness(t, func(o *Options) { o.LeaveNotice = false })
	_ = quiet.kv.SetBackoff(ctx, kv.GroupBackoffKey(-122), 5*time.Second)
	quiet.svc.Enforce(ctx, -122, true)
	quiet.mr.FastForward(6 * time.Second)
	quiet.svc.Enforce(ctx, -122, false)
	if quiet.tg.count("send:") != 0 || quiet.tg.count("leave:-122") != 1 {
		t.Fatalf("leave_notice=false: %v", quiet.tg.calls)
	}

	broken := newHarness(t)
	broken.mr.Close()
	broken.svc.Enforce(ctx, -123, true)
	if len(broken.tg.calls) != 0 {
		t.Fatalf("unreadable backoff must not leave: %v", broken.tg.calls)
	}
}

func TestProbeOfAbsentBotKeepsRegistration(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.seed(t, -130, store.BotStatusLeft, -1)
	g := h.group(t, -130)
	h.tg.set(func() { h.tg.adminsErr[-130] = errForbidden })
	if _, err := h.svc.SyncChat(ctx, -130, SyncOptions{Title: "From update", Type: "group"}); err != nil {
		t.Fatal(err)
	}
	h.tg.set(func() { delete(h.tg.adminsErr, -130); h.tg.admins[-130] = []telegram.ChatMember{owner(1, "Ann")} })
	if _, err := h.svc.SyncChat(ctx, -130, SyncOptions{Title: "From update", Type: "group"}); err != nil {
		t.Fatal(err)
	}
	got := h.group(t, -130)
	if got.Title != g.Title || got.Type != g.Type || !got.UpdatedAt.Equal(g.UpdatedAt) {
		t.Fatalf("probe that found the bot absent changed the registration: %+v", got)
	}
}

func TestSyncStoresAdminUsernames(t *testing.T) {
	h := newHarness(t)
	g := h.seed(t, -31, store.BotStatusPresent, -1)
	withName := owner(1, "Ann")
	withName.Username = "ann_tg"
	h.tg.set(func() { h.tg.admins[-31] = []telegram.ChatMember{botMember(), withName, admin(2, "Bo")} })
	if _, err := h.svc.Sync(context.Background(), g, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, a := range h.admins(t, g.ID) {
		u := ""
		if a.Username != nil {
			u = *a.Username
		}
		got[a.TelegramID] = u
	}
	if want := map[int64]string{1: "ann_tg", 2: ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("usernames = %v, want %v", got, want)
	}
}

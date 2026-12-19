package groups

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

const testBotID = 999

type fakeTG struct {
	mu        sync.Mutex
	admins    map[int64][]telegram.ChatMember
	adminsErr map[int64]error
	member    map[int64]bool
	memberErr map[int64]error
	chat      map[int64]telegram.ChatInfo
	chatErr   map[int64]error
	leaveErr  map[int64]error
	calls     []string
	sent      []int64
	left      []int64
	// gate, when set, holds getChatAdministrators until it is closed or the request's ctx ends.
	gate    chan struct{}
	entered chan struct{}
	// onAdmins runs inside getChatAdministrators, e.g. to move the clock during a fetch.
	onAdmins func()
	lastCtx  context.Context
}

func newFakeTG() *fakeTG {
	return &fakeTG{
		admins: map[int64][]telegram.ChatMember{}, adminsErr: map[int64]error{},
		member: map[int64]bool{}, memberErr: map[int64]error{},
		chat: map[int64]telegram.ChatInfo{}, chatErr: map[int64]error{}, leaveErr: map[int64]error{},
	}
}

func (f *fakeTG) record(c string) {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
}

func (f *fakeTG) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if len(c) >= len(prefix) && c[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}

func (f *fakeTG) GetChatAdministrators(ctx context.Context, chatID int64) ([]telegram.ChatMember, error) {
	f.record("admins:" + itoa(chatID))
	f.mu.Lock()
	gate, entered, hook := f.gate, f.entered, f.onAdmins
	f.lastCtx = ctx
	f.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if hook != nil {
		hook()
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.adminsErr[chatID]; err != nil {
		return nil, err
	}
	return append([]telegram.ChatMember(nil), f.admins[chatID]...), nil
}

func (f *fakeTG) GetMyMembership(_ context.Context, chatID, _ int64) (bool, error) {
	f.record("member:" + itoa(chatID))
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.member[chatID], f.memberErr[chatID]
}

func (f *fakeTG) GetChat(_ context.Context, chatID int64) (telegram.ChatInfo, error) {
	f.record("chat:" + itoa(chatID))
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chat[chatID], f.chatErr[chatID]
}

func (f *fakeTG) LeaveChat(_ context.Context, chatID int64) error {
	f.record("leave:" + itoa(chatID))
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.leaveErr[chatID]; err != nil {
		return err
	}
	f.left = append(f.left, chatID)
	return nil
}

func (f *fakeTG) SendGroupMessage(_ context.Context, chatID int64, _ string) error {
	f.record("send:" + itoa(chatID))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, chatID)
	return nil
}

func (f *fakeTG) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type harness struct {
	svc   *Service
	db    *gorm.DB
	tg    *fakeTG
	mr    *miniredis.Miniredis
	kv    *kv.Store
	clock *testClock
}

func newHarness(t *testing.T, tweak ...func(*Options)) *harness {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	h := &harness{db: db, tg: newFakeTG(), mr: mr, kv: kv.NewStore(rc), clock: &testClock{t: tNow}}
	o := Options{DB: db, KV: h.kv, TG: h.tg, Clock: h.clock.Now, BotID: testBotID, LeaveNotice: true, AdminRefresh: 5 * time.Minute, DefaultLocale: "en"}
	for _, f := range tweak {
		f(&o)
	}
	h.svc = New(o)
	return h
}

func (h *harness) setMode(t *testing.T, mode string) {
	t.Helper()
	err := h.db.Transaction(func(tx *gorm.DB) error {
		return store.SetAccessMode(context.Background(), tx, mode, 1, h.clock.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (h *harness) allow(t *testing.T, chatID int64) {
	t.Helper()
	if err := store.CreateAllowlistEntry(context.Background(), h.db, &store.GroupAllowlistEntry{ChatID: chatID, Source: store.AllowlistSourceManual, CreatedBy: 1, CreatedAt: tNow}); err != nil {
		t.Fatal(err)
	}
}

// seed registers a group directly; syncedAgo < 0 leaves it never synced.
func (h *harness) seed(t *testing.T, chatID int64, status string, syncedAgo time.Duration, admins ...store.GroupAdmin) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "G" + itoa(chatID), Type: "supergroup", BotStatus: status, JoinedAt: tBefore}
	if syncedAgo >= 0 {
		at := h.clock.Now().Add(-syncedAgo)
		g.AdminsSyncedAt = &at
	}
	if err := h.db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	if len(admins) > 0 {
		if err := store.ReplaceGroupAdmins(context.Background(), h.db, g.ID, admins); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (h *harness) group(t *testing.T, chatID int64) *store.Group {
	t.Helper()
	g, err := store.GetGroupByChatID(context.Background(), h.db, chatID)
	if err != nil {
		t.Fatalf("group %d: %v", chatID, err)
	}
	return g
}

func (h *harness) admins(t *testing.T, groupID int64) []store.GroupAdmin {
	t.Helper()
	a, err := store.ListGroupAdmins(context.Background(), h.db, groupID)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func botMember() telegram.ChatMember {
	return telegram.ChatMember{UserID: testBotID, IsBot: true, Status: "administrator"}
}

func owner(id int64, first string) telegram.ChatMember {
	return telegram.ChatMember{UserID: id, Status: "creator", FirstName: first}
}

func admin(id int64, first string) telegram.ChatMember {
	return telegram.ChatMember{UserID: id, Status: "administrator", FirstName: first}
}

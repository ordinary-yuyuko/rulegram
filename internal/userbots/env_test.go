package userbots_test

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

const (
	mainBot = faketg.BotID
	rootID  = int64(1)
)

var tNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

type sentDM struct {
	To   int64
	Text string
}

type fakeMain struct {
	mu      sync.Mutex
	sent    []sentDM
	members map[[2]int64]telegram.MemberState
	errs    map[[2]int64]error
	asked   [][2]int64
}

func (f *fakeMain) SendGroupMessage(_ context.Context, chatID int64, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sentDM{chatID, text})
	return nil
}

func (f *fakeMain) GetChatMember(_ context.Context, chatID, userID int64) (telegram.MemberState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := [2]int64{chatID, userID}
	f.asked = append(f.asked, k)
	if err := f.errs[k]; err != nil {
		return telegram.MemberState{}, err
	}
	return f.members[k], nil
}

func (f *fakeMain) sentTo(id int64) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, s := range f.sent {
		if s.To == id {
			out = append(out, s.Text)
		}
	}
	return out
}

type env struct {
	svc  *userbots.Service
	db   *gorm.DB
	kv   *kv.Store
	mr   *miniredis.Miniredis
	tg   *faketg.Server
	main *fakeMain
	key  secrets.Key
	now  time.Time
	opts userbots.Options
}

func testKey(t *testing.T) secrets.Key {
	t.Helper()
	k, err := secrets.ParseKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func newEnvDB(t *testing.T, db *gorm.DB, shared *env) *env {
	t.Helper()
	e := &env{db: db, now: tNow}
	if shared != nil {
		e.kv, e.mr, e.tg, e.main, e.key = shared.kv, shared.mr, shared.tg, shared.main, shared.key
	} else {
		e.mr = miniredis.RunT(t)
		c := redis.NewClient(&redis.Options{Addr: e.mr.Addr()})
		t.Cleanup(func() { _ = c.Close() })
		e.kv = kv.NewStore(c)
		e.tg = faketg.New(t)
		e.main = &fakeMain{members: map[[2]int64]telegram.MemberState{}, errs: map[[2]int64]error{}}
		e.key = testKey(t)
	}
	clock := func() time.Time { return e.now }
	g := groups.New(groups.Options{DB: db, BotID: mainBot, Clock: clock})
	e.opts = userbots.Options{
		DB: db, Groups: g, Clock: clock, KV: e.kv, TG: e.main, MainBotID: mainBot,
		Endpoint: e.tg.URL(), Key: e.key, BotFatherID: faketg.BotFatherID, RootIDs: []int64{rootID},
		Location: time.UTC, DefaultLocale: "en",
		Wait:       func(context.Context, time.Duration) error { return nil },
		Background: func(f func()) { f() },
	}
	e.svc = userbots.New(e.opts)
	return e
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvDB(t, testdb.Open(t), nil)
}

func (e *env) user(t *testing.T, tgID int64) {
	t.Helper()
	if _, err := store.UpsertUserByTelegramID(context.Background(), e.db, store.Profile{TelegramID: tgID, DisplayName: "u"}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func botToken(id int64) string { return itoa(id) + ":AA" + strings.Repeat("x", 31) }

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func (e *env) fatherForward(from int64, text string) userbots.Forward {
	return userbots.Forward{FromID: from, OriginKind: userbots.OriginUser, OriginID: faketg.BotFatherID, OriginIsBot: true, OriginUsername: "BotFather", Text: text}
}

func newBotText(token string) string {
	return "Done! Congratulations on your new bot. You will find it at t.me/x_bot.\n\nUse this token to access the HTTP API:\n" + token + "\nKeep your token secure and store it safely."
}

func (e *env) registerBot(t *testing.T, owner, botID int64) {
	t.Helper()
	tok := botToken(botID)
	e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: botID, Username: "b" + itoa(botID) + "_bot", FirstName: "B" + itoa(botID)})
	if r := e.svc.Register(context.Background(), e.fatherForward(owner, newBotText(tok))); r.Code != userbots.ReplyRegistered {
		t.Fatalf("register %d: %+v", botID, r)
	}
}

func (e *env) bot(t *testing.T, id int64) store.UserBot {
	t.Helper()
	b, err := store.GetUserBot(context.Background(), e.db, id)
	if err != nil {
		t.Fatal(err)
	}
	return *b
}

func (e *env) seedAdmins(t *testing.T, chatID int64, admins ...store.GroupAdmin) *store.Group {
	t.Helper()
	g := e.seed(t, chatID)
	at := e.now
	if err := e.db.Model(g).UpdateColumn("admins_synced_at", at).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceGroupAdmins(context.Background(), e.db, g.ID, admins); err != nil {
		t.Fatal(err)
	}
	g.AdminsSyncedAt = &at
	return g
}

func owner(id int64) store.GroupAdmin {
	return store.GroupAdmin{TelegramID: id, AdminType: store.AdminTypeOwner, DisplayName: "o"}
}

func admin(id int64) store.GroupAdmin {
	return store.GroupAdmin{TelegramID: id, AdminType: store.AdminTypeAdmin, DisplayName: "a"}
}

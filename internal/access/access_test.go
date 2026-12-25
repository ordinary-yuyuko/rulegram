package access_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/access"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

const (
	rootID = 1
	botID  = 999
)

var tNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

type recorder struct {
	mu      sync.Mutex
	removed []int64
}

func (r *recorder) EnforceRemoved(_ context.Context, chatID int64) {
	r.mu.Lock()
	r.removed = append(r.removed, chatID)
	r.mu.Unlock()
}

func newAccess(t *testing.T) (*access.Service, *gorm.DB, *recorder) {
	t.Helper()
	db := testdb.Open(t)
	rec := &recorder{}
	clock := tNow
	var mu sync.Mutex
	s := access.New(access.Options{
		DB: db, Enforcer: rec, Background: func(f func()) { f() },
		Clock: func() time.Time { mu.Lock(); defer mu.Unlock(); clock = clock.Add(time.Second); return clock },
	})
	return s, db, rec
}

func seedGroup(t *testing.T, db *gorm.DB, chatID int64, status string) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "T" + string(rune('A'-chatID%26)), Type: "supergroup", BotStatus: status, JoinedAt: tNow}
	if err := db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func seedRequest(t *testing.T, db *gorm.DB, chatID int64, status string, seen time.Time) {
	t.Helper()
	r := &store.AdmissionRequest{ChatID: chatID, Title: "R", FirstSeenAt: seen, LastSeenAt: seen, Count: 1, Status: status}
	if err := store.SaveAdmissionRequest(context.Background(), db, r); err != nil {
		t.Fatal(err)
	}
}

func TestSetMode(t *testing.T) {
	ctx := context.Background()
	s, db, _ := newAccess(t)
	seedGroup(t, db, -1, store.BotStatusPresent)
	seedGroup(t, db, -2, store.BotStatusPresent)
	seedGroup(t, db, -3, store.BotStatusLeft)
	if err := s.AddAllowlist(ctx, -2, rootID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetMode(ctx, "closed", rootID); !errors.Is(err, access.ErrInvalid) {
		t.Fatalf("invalid mode: %v", err)
	}
	added, err := s.SetMode(ctx, store.AccessModeAllowlist, rootID)
	if err != nil || added != 1 {
		t.Fatalf("added=%d err=%v", added, err)
	}
	m, _ := s.Mode(ctx)
	if m.Value != store.AccessModeAllowlist || m.UpdatedBy == nil || *m.UpdatedBy != rootID {
		t.Fatalf("mode = %+v", m)
	}
	e, err := store.GetAllowlistEntry(ctx, db, -1)
	if err != nil || e.Source != store.AllowlistSourceModeSwitch || e.Title == nil || *e.Title == "" || e.CreatedBy != rootID {
		t.Fatalf("auto entry = %+v %v", e, err)
	}
	if e, _ := store.GetAllowlistEntry(ctx, db, -2); e.Source != store.AllowlistSourceManual {
		t.Fatal("existing entry overwritten")
	}
	if ok, _ := store.AllowlistContains(ctx, db, -3); ok {
		t.Fatal("left group added")
	}
	if added, err := s.SetMode(ctx, store.AccessModeAllowlist, rootID); err != nil || added != 0 {
		t.Fatalf("same mode again: %d %v", added, err)
	}
	if added, err := s.SetMode(ctx, store.AccessModeOpen, rootID); err != nil || added != 0 {
		t.Fatalf("to open: %d %v", added, err)
	}
	if m, _ := s.Mode(ctx); m.Value != store.AccessModeOpen {
		t.Fatalf("mode = %+v", m)
	}
	if ok, _ := store.AllowlistContains(ctx, db, -1); !ok {
		t.Fatal("switching to open must keep the allowlist")
	}
}

func TestAllowlist(t *testing.T) {
	ctx := context.Background()
	s, db, rec := newAccess(t)
	seedGroup(t, db, -10, store.BotStatusPresent)
	seedRequest(t, db, -10, store.AdmissionRejected, tNow)

	for _, id := range []int64{0, 5} {
		if err := s.AddAllowlist(ctx, id, rootID); !errors.Is(err, access.ErrInvalid) {
			t.Fatalf("chat %d: %v", id, err)
		}
	}
	if err := s.AddAllowlist(ctx, -10, rootID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAdmissionRequest(ctx, db, -10); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("request not dropped")
	}
	if err := s.AddAllowlist(ctx, -10, rootID); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	if err := s.AddAllowlist(ctx, -11, rootID); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&store.User{TelegramID: rootID, DisplayName: "Root", FirstLoginAt: tNow, LastLoginAt: tNow}).Error; err != nil {
		t.Fatal(err)
	}

	item, err := s.AllowlistItem(ctx, -10)
	if err != nil || item.Title == nil || item.GroupID == nil || *item.GroupBotStatus != store.BotStatusPresent || *item.CreatorName != "Root" || item.Source != store.AllowlistSourceManual {
		t.Fatalf("item = %+v %v", item, err)
	}
	item, err = s.AllowlistItem(ctx, -11)
	if err != nil || item.Title != nil || item.GroupID != nil {
		t.Fatalf("unregistered item = %+v %v", item, err)
	}
	if _, err := s.AllowlistItem(ctx, -12); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}

	page, more, err := s.ListAllowlist(ctx, nil, 1)
	if err != nil || !more || len(page) != 1 || page[0].ChatID != -11 {
		t.Fatalf("page 1: %+v %v %v", page, more, err)
	}
	page, more, err = s.ListAllowlist(ctx, &access.TimeKey{At: page[0].CreatedAt, ChatID: page[0].ChatID}, 1)
	if err != nil || more || len(page) != 1 || page[0].ChatID != -10 {
		t.Fatalf("page 2: %+v %v %v", page, more, err)
	}

	if err := s.RemoveAllowlist(ctx, -11, rootID); err != nil || len(rec.removed) != 0 {
		t.Fatalf("open mode removal must not enforce: %v %v", err, rec.removed)
	}
	if err := s.RemoveAllowlist(ctx, -11, rootID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing entry: %v", err)
	}
	if _, err := s.SetMode(ctx, store.AccessModeAllowlist, rootID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveAllowlist(ctx, -10, rootID); err != nil || len(rec.removed) != 1 || rec.removed[0] != -10 {
		t.Fatalf("allowlist mode removal: %v %v", err, rec.removed)
	}
}

func TestRequests(t *testing.T) {
	ctx := context.Background()
	s, db, _ := newAccess(t)
	seedRequest(t, db, -20, store.AdmissionPending, tNow)
	seedRequest(t, db, -21, store.AdmissionPending, tNow.Add(time.Minute))
	seedRequest(t, db, -22, store.AdmissionPending, tNow)

	if _, _, err := s.ListRequests(ctx, "x", nil, 10); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	page, more, err := s.ListRequests(ctx, store.AdmissionPending, nil, 2)
	if err != nil || !more || len(page) != 2 || page[0].ChatID != -21 || page[1].ChatID != -20 {
		t.Fatalf("page 1: %+v", page)
	}
	page, more, err = s.ListRequests(ctx, store.AdmissionPending, &access.TimeKey{At: page[1].LastSeenAt, ChatID: page[1].ChatID}, 2)
	if err != nil || more || len(page) != 1 || page[0].ChatID != -22 {
		t.Fatalf("page 2: %+v", page)
	}

	if err := s.Reject(ctx, -20, rootID); err != nil {
		t.Fatal(err)
	}
	r, _ := store.GetAdmissionRequest(ctx, db, -20)
	if r.Status != store.AdmissionRejected || r.DecidedBy == nil || *r.DecidedBy != rootID || r.DecidedAt == nil {
		t.Fatalf("rejected = %+v", r)
	}
	if err := s.Reject(ctx, -20, rootID); err != nil {
		t.Fatalf("reject twice: %v", err)
	}
	if err := s.Approve(ctx, -20, rootID); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("approve rejected: %v", err)
	}
	if err := s.Restore(ctx, -20, rootID); err != nil {
		t.Fatal(err)
	}
	if r, _ := store.GetAdmissionRequest(ctx, db, -20); r.Status != store.AdmissionPending {
		t.Fatalf("restored = %+v", r)
	}
	if err := s.Restore(ctx, -20, rootID); err != nil {
		t.Fatalf("restore twice: %v", err)
	}
	if rejected, _, _ := s.ListRequests(ctx, store.AdmissionRejected, nil, 10); len(rejected) != 0 {
		t.Fatalf("rejected list = %+v", rejected)
	}

	if err := s.Approve(ctx, -20, rootID); err != nil {
		t.Fatal(err)
	}
	e, err := store.GetAllowlistEntry(ctx, db, -20)
	if err != nil || e.Source != store.AllowlistSourceApproved || e.Title == nil || *e.Title != "R" {
		t.Fatalf("entry = %+v %v", e, err)
	}
	if _, err := store.GetAdmissionRequest(ctx, db, -20); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("request kept after approval")
	}
	for _, f := range []func(context.Context, int64, int64) error{s.Approve, s.Reject, s.Restore} {
		if err := f(ctx, -99, rootID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing request: %v", err)
		}
	}
}

func TestDisplayName(t *testing.T) {
	s, db, _ := newAccess(t)
	if s.DisplayName(context.Background(), rootID) != nil {
		t.Fatal("unknown root has a name")
	}
	db.Create(&store.User{TelegramID: rootID, DisplayName: "Root", FirstLoginAt: tNow, LastLoginAt: tNow})
	if n := s.DisplayName(context.Background(), rootID); n == nil || *n != "Root" {
		t.Fatalf("name = %v", n)
	}
}

type quietTG struct{}

// The post-join sync would make a stray group leave and hide the race, so it always fails here.
func (quietTG) GetChatAdministrators(context.Context, int64) ([]telegram.ChatMember, error) {
	return nil, errors.New("unavailable")
}
func (quietTG) GetMyMembership(context.Context, int64, int64) (bool, error) { return true, nil }
func (quietTG) GetChat(context.Context, int64) (telegram.ChatInfo, error) {
	return telegram.ChatInfo{}, nil
}
func (quietTG) LeaveChat(context.Context, int64) error                { return nil }
func (quietTG) SendGroupMessage(context.Context, int64, string) error { return nil }

// A join committed before the switch is picked up by it; a join after it is blocked. Without the
// shared lock on the mode row a group could end up present but outside the allowlist.
func TestSetModeExcludesJoins(t *testing.T) {
	ctx := context.Background()
	s, db, _ := newAccess(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	gs := groups.New(groups.Options{DB: db, KV: kv.NewStore(rc), TG: quietTG{}, BotID: botID, AdminRefresh: time.Minute, DefaultLocale: "en"})

	for round := range 5 {
		if _, err := s.SetMode(ctx, store.AccessModeOpen, rootID); err != nil {
			t.Fatal(err)
		}
		const joins = 12
		var wg sync.WaitGroup
		errs := make(chan error, joins+1)
		start := make(chan struct{})
		for i := range joins {
			chat := -int64(1000*(round+1) + i)
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- gs.Observe(ctx, groups.Observation{ChatID: chat, Type: "supergroup", Present: ptr(true), Source: groups.SourceUpdate, AddedBy: &groups.Person{ID: 7, Name: "P"}})
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.SetMode(ctx, store.AccessModeAllowlist, rootID)
			errs <- err
		}()
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}

		var stray int64
		err := db.Model(&store.Group{}).
			Where("bot_status = ? AND chat_id NOT IN (SELECT chat_id FROM group_allowlist)", store.BotStatusPresent).
			Count(&stray).Error
		if err != nil || stray != 0 {
			t.Fatalf("round %d: %d present groups outside the allowlist (%v)", round, stray, err)
		}
		var present, requests int64
		db.Model(&store.Group{}).Where("chat_id <= ? AND chat_id > ?", -1000*(round+1), -1000*(round+2)).Count(&present)
		db.Model(&store.AdmissionRequest{}).Where("chat_id <= ? AND chat_id > ?", -1000*(round+1), -1000*(round+2)).Count(&requests)
		if present+requests != joins {
			t.Fatalf("round %d: %d registered + %d requests, want %d joins accounted for", round, present, requests, joins)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestPreviewModeMatchesSwitch(t *testing.T) {
	ctx := context.Background()
	s, db, _ := newAccess(t)
	no := false
	seedGroup(t, db, -11, store.BotStatusPresent)
	listed := seedGroup(t, db, -12, store.BotStatusPresent)
	denied := seedGroup(t, db, -13, store.BotStatusPresent)
	chosen := seedGroup(t, db, -14, store.BotStatusPresent)
	seedGroup(t, db, -15, store.BotStatusLeft)
	if err := store.CreateAllowlistEntry(ctx, db, &store.GroupAllowlistEntry{ChatID: listed.ChatID, Source: store.AllowlistSourceManual, CreatedBy: rootID, CreatedAt: tNow}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetInstanceBotGrant(ctx, db, denied.ID, &no); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return store.SetServiceBot(ctx, tx, chosen.ID, store.ServiceBotKindInstance, 0, tNow)
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.PreviewMode(ctx, "nope"); !errors.Is(err, access.ErrInvalid) {
		t.Fatalf("unknown mode: %v", err)
	}
	if p, err := s.PreviewMode(ctx, store.AccessModeOpen); err != nil || p != (access.ModePreview{}) {
		t.Fatalf("preview open from open: %+v %v", p, err)
	}
	p, err := s.PreviewMode(ctx, store.AccessModeAllowlist)
	if err != nil {
		t.Fatal(err)
	}
	if p.InstanceBotGroups != 2 || p.AddedToAllowlist != 3 {
		t.Fatalf("preview = %+v, want 2 instance bot groups, 3 added", p)
	}
	added, err := s.SetMode(ctx, store.AccessModeAllowlist, rootID)
	if err != nil {
		t.Fatal(err)
	}
	if int64(added) != p.AddedToAllowlist {
		t.Fatalf("switch added %d, preview said %d", added, p.AddedToAllowlist)
	}
	if p, err := s.PreviewMode(ctx, store.AccessModeAllowlist); err != nil || p != (access.ModePreview{}) {
		t.Fatalf("preview after the switch: %+v %v", p, err)
	}
}

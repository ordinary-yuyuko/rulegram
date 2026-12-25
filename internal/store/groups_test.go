package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func newGroup(t *testing.T, db *gorm.DB, chatID int64) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "g", Type: "group", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
	if err := store.CreateGroup(context.Background(), db, g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestAccessModeSeeded(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	s, err := store.GetAccessMode(ctx, db)
	if err != nil || s.Value != store.AccessModeOpen || s.UpdatedBy != nil {
		t.Fatalf("seed = %+v, %v", s, err)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		mode, err := store.LockAccessMode(ctx, tx)
		if err != nil || mode != store.AccessModeOpen {
			t.Fatalf("lock = %q, %v", mode, err)
		}
		return store.SetAccessMode(ctx, tx, store.AccessModeAllowlist, 7, time.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	s, _ = store.GetAccessMode(ctx, db)
	if s.Value != store.AccessModeAllowlist || s.UpdatedBy == nil || *s.UpdatedBy != 7 {
		t.Fatalf("after set = %+v", s)
	}
}

func TestGroupAdmins(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newGroup(t, db, -100)

	err := db.Transaction(func(tx *gorm.DB) error {
		locked, err := store.LockGroupByChatID(ctx, tx, -100)
		if err != nil || locked == nil || locked.ID != g.ID {
			t.Fatalf("lock = %+v, %v", locked, err)
		}
		missing, err := store.LockGroupByChatID(ctx, tx, -999)
		if err != nil || missing != nil {
			t.Fatalf("lock missing = %+v, %v", missing, err)
		}
		return store.ReplaceGroupAdmins(ctx, tx, g.ID, []store.GroupAdmin{
			{TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "Owner"},
			{TelegramID: 2, AdminType: store.AdminTypeAdmin, DisplayName: "Admin"},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceGroupAdmins(ctx, db, g.ID, []store.GroupAdmin{{TelegramID: 3, AdminType: store.AdminTypeAdmin, DisplayName: "C"}}); err != nil {
		t.Fatal(err)
	}
	admins, err := store.ListGroupAdmins(ctx, db, g.ID)
	if err != nil || len(admins) != 1 || admins[0].TelegramID != 3 {
		t.Fatalf("replace = %+v, %v", admins, err)
	}

	if err := store.UpsertGroupAdmin(ctx, db, store.GroupAdmin{GroupID: g.ID, TelegramID: 3, AdminType: store.AdminTypeOwner, DisplayName: "C2"}); err != nil {
		t.Fatal(err)
	}
	a, err := store.GetGroupAdmin(ctx, db, g.ID, 3)
	if err != nil || a.AdminType != store.AdminTypeOwner || a.DisplayName != "C2" {
		t.Fatalf("upsert = %+v, %v", a, err)
	}
	if err := store.DeleteGroupAdmin(ctx, db, g.ID, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetGroupAdmin(ctx, db, g.ID, 3); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete err = %v", err)
	}

	_ = store.ReplaceGroupAdmins(ctx, db, g.ID, []store.GroupAdmin{{TelegramID: 4, AdminType: store.AdminTypeAdmin, DisplayName: "D"}})
	if err := store.DeleteGroup(ctx, db, g.ID); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&store.GroupAdmin{}).Count(&n)
	if n != 0 {
		t.Fatalf("admins not cascaded: %d", n)
	}
	if _, err := store.GetGroup(ctx, db, g.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get deleted = %v", err)
	}
}

func TestUpdateGroupSelectsFields(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newGroup(t, db, -100)
	g.Title = "new"
	g.BotStatus = store.BotStatusLeft
	if err := store.UpdateGroup(ctx, db, g, "Title"); err != nil {
		t.Fatal(err)
	}
	got, _ := store.GetGroup(ctx, db, g.ID)
	if got.Title != "new" || got.BotStatus != store.BotStatusPresent {
		t.Fatalf("got %+v", got)
	}
}

func TestAllowlistAndRequests(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	e := &store.GroupAllowlistEntry{ChatID: -1, Source: store.AllowlistSourceManual, CreatedBy: 9, CreatedAt: time.Now().UTC()}
	if err := store.CreateAllowlistEntry(ctx, db, e); err != nil {
		t.Fatal(err)
	}
	dup := *e
	if err := store.CreateAllowlistEntry(ctx, db, &dup); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("duplicate err = %v", err)
	}
	if ok, err := store.AllowlistContains(ctx, db, -1); err != nil || !ok {
		t.Fatalf("contains = %v, %v", ok, err)
	}
	if err := store.DeleteAllowlistEntry(ctx, db, -1); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteAllowlistEntry(ctx, db, -1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing = %v", err)
	}
	if _, err := store.GetAllowlistEntry(ctx, db, -1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing = %v", err)
	}

	now := time.Now().UTC()
	r := &store.AdmissionRequest{ChatID: -2, Title: "t", FirstSeenAt: now, LastSeenAt: now, Count: 1, Status: store.AdmissionPending}
	if err := store.SaveAdmissionRequest(ctx, db, r); err != nil {
		t.Fatal(err)
	}
	r.Count = 2
	if err := store.SaveAdmissionRequest(ctx, db, r); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetAdmissionRequest(ctx, db, -2)
	if err != nil || got.Count != 2 {
		t.Fatalf("request = %+v, %v", got, err)
	}
	if err := store.DeleteAdmissionRequest(ctx, db, -2); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAdmissionRequest(ctx, db, -2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete = %v", err)
	}
}

func TestReKeyChat(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	entry := func(chatID int64, src string) *store.GroupAllowlistEntry {
		return &store.GroupAllowlistEntry{ChatID: chatID, Source: src, CreatedBy: 1, CreatedAt: now}
	}
	req := func(chatID int64, title string) *store.AdmissionRequest {
		return &store.AdmissionRequest{ChatID: chatID, Title: title, FirstSeenAt: now, LastSeenAt: now, Count: 1, Status: store.AdmissionPending}
	}

	t.Run("only old", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		_ = store.CreateAllowlistEntry(ctx, db, entry(-1, store.AllowlistSourceManual))
		_ = store.SaveAdmissionRequest(ctx, db, req(-1, "old"))
		if err := store.ReKeyChat(ctx, db, -1, -1001); err != nil {
			t.Fatal(err)
		}
		if ok, _ := store.AllowlistContains(ctx, db, -1001); !ok {
			t.Error("allowlist not moved")
		}
		if ok, _ := store.AllowlistContains(ctx, db, -1); ok {
			t.Error("old allowlist entry left behind")
		}
		if r, err := store.GetAdmissionRequest(ctx, db, -1001); err != nil || r.Title != "old" {
			t.Errorf("request not moved: %+v %v", r, err)
		}
	})
	t.Run("both", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		_ = store.CreateAllowlistEntry(ctx, db, entry(-1, store.AllowlistSourceApproved))
		_ = store.CreateAllowlistEntry(ctx, db, entry(-1001, store.AllowlistSourceManual))
		_ = store.SaveAdmissionRequest(ctx, db, req(-1, "old"))
		_ = store.SaveAdmissionRequest(ctx, db, req(-1001, "new"))
		if err := store.ReKeyChat(ctx, db, -1, -1001); err != nil {
			t.Fatal(err)
		}
		if e, err := store.GetAllowlistEntry(ctx, db, -1001); err != nil || e.Source != store.AllowlistSourceApproved {
			t.Errorf("allowlist = %+v %v", e, err)
		}
		if r, err := store.GetAdmissionRequest(ctx, db, -1001); err != nil || r.Title != "old" {
			t.Errorf("request = %+v %v", r, err)
		}
	})
	t.Run("user bot chats", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		older, newer := now.Add(-time.Hour).Truncate(time.Microsecond), now.Truncate(time.Microsecond)
		for id := int64(1); id <= 4; id++ {
			if err := db.Create(&store.UserBot{BotID: id, OwnerTgID: 1, Username: "b", Name: "b", TokenRev: id, TokenState: store.UserBotTokenOK, RegisteredAt: now}).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range []store.UserBotChat{
			{BotID: 1, ChatID: -1, Title: "old", SeenAt: older},
			{BotID: 1, ChatID: -1001, Title: "new", SeenAt: newer},
			{BotID: 2, ChatID: -1, Title: "old", SeenAt: older},
			{BotID: 3, ChatID: -1001, Title: "new", SeenAt: older},
			{BotID: 4, ChatID: -1, Title: "old", SeenAt: newer},
			{BotID: 4, ChatID: -1001, Title: "new", SeenAt: older},
		} {
			c.Status, c.Type = store.BotStatusPresent, "group"
			if err := store.UpsertUserBotChat(ctx, db, c); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.ReKeyChat(ctx, db, -1, -1001); err != nil {
			t.Fatal(err)
		}
		var rows []store.UserBotChat
		if err := db.Order("bot_id").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, r := range rows {
			if r.ChatID != -1001 {
				t.Errorf("bot %d still at %d", r.BotID, r.ChatID)
			}
			got[r.BotID] = r.Title
		}
		want := map[int64]string{1: "new", 2: "old", 3: "new", 4: "old"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("user bot chats = %v, want %v", got, want)
		}
	})
	t.Run("only new", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		_ = store.CreateAllowlistEntry(ctx, db, entry(-1001, store.AllowlistSourceManual))
		if err := store.ReKeyChat(ctx, db, -1, -1001); err != nil {
			t.Fatal(err)
		}
		if ok, _ := store.AllowlistContains(ctx, db, -1001); !ok {
			t.Error("new entry removed")
		}
	})
}

func TestGroupKVColumns(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newGroup(t, db, -1)
	got, err := store.GetGroup(ctx, db, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.KVItemLimit != nil || got.KVRate != nil || got.KVBurst != nil || got.KVDisabled {
		t.Fatalf("defaults %+v", got)
	}
	limit, rate, burst := 10, 5, 7
	got.KVItemLimit, got.KVRate, got.KVBurst, got.KVDisabled = &limit, &rate, &burst, true
	if err := store.UpdateGroup(ctx, db, got, "kv_item_limit", "kv_rate", "kv_burst", "kv_disabled"); err != nil {
		t.Fatal(err)
	}
	again, err := store.GetGroup(ctx, db, g.ID)
	if err != nil || *again.KVItemLimit != 10 || *again.KVRate != 5 || *again.KVBurst != 7 || !again.KVDisabled {
		t.Fatalf("round trip %+v %v", again, err)
	}
}

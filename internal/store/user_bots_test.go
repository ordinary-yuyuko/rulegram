package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func seedUserBot(t *testing.T, db *gorm.DB, botID, owner int64) store.UserBot {
	t.Helper()
	b := store.UserBot{
		BotID: botID, OwnerTgID: owner, Username: "b" + time.Now().Format("150405"), Name: "Bot",
		TokenCiphertext: []byte{1, 2, 3}, TokenRev: 1, TokenState: store.UserBotTokenOK,
		RegisteredAt: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC),
	}
	if err := store.CreateUserBot(context.Background(), db, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUserBotSeqSeededAndAdvances(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	var seq store.UserBotSeq
	if err := db.Take(&seq, 1).Error; err != nil || seq.TokenRev != 0 {
		t.Fatalf("seed: %+v %v", seq, err)
	}
	var revs []int64
	for i := 0; i < 2; i++ {
		if err := db.Transaction(func(tx *gorm.DB) error {
			rev, err := store.NextTokenRev(ctx, tx)
			revs = append(revs, rev)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if revs[0] != 1 || revs[1] != 2 {
		t.Fatalf("revs = %v", revs)
	}
}

func TestUserBotsCRUD(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	b := seedUserBot(t, db, 7001, 42)
	seedUserBot(t, db, 7002, 42)
	seedUserBot(t, db, 7003, 43)

	dup := b
	if err := store.CreateUserBot(ctx, db, &dup); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("duplicate bot: %v", err)
	}
	got, err := store.GetUserBot(ctx, db, 7001)
	if err != nil || got.OwnerTgID != 42 || string(got.TokenCiphertext) != string(b.TokenCiphertext) || got.IdleSince != nil {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := store.GetUserBot(ctx, db, 9999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing bot: %v", err)
	}
	mine, err := store.ListUserBotsByOwner(ctx, db, 42)
	if err != nil || len(mine) != 2 || mine[0].BotID != 7001 || mine[1].BotID != 7002 {
		t.Fatalf("by owner: %+v %v", mine, err)
	}
	all, err := store.ListUserBots(ctx, db)
	if err != nil || len(all) != 3 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	if n, err := store.CountUserBots(ctx, db); err != nil || n != 3 {
		t.Fatalf("count: %d %v", n, err)
	}
	if n, err := store.CountUserBotsByOwner(ctx, db, 42); err != nil || n != 2 {
		t.Fatalf("count by owner: %d %v", n, err)
	}
}

func TestUserBotChatsAndGrants(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	seedUserBot(t, db, 7001, 42)
	g := seedServiceBotGroup(t, db, -7200, store.BotStatusPresent)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	c := store.UserBotChat{BotID: 7001, ChatID: g.ChatID, Status: store.BotStatusPresent, IsAdmin: true, Title: "G", Type: "supergroup", SeenAt: at}
	if err := store.UpsertUserBotChat(ctx, db, c); err != nil {
		t.Fatal(err)
	}
	left := at.Add(time.Hour)
	c.Status, c.IsAdmin, c.Title, c.SeenAt, c.LeftAt = store.BotStatusLeft, false, "G2", left, &left
	if err := store.UpsertUserBotChat(ctx, db, c); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetUserBotChat(ctx, db, 7001, g.ChatID)
	if err != nil || got.Status != store.BotStatusLeft || got.IsAdmin || got.Title != "G2" || got.LeftAt == nil || !got.SeenAt.Equal(left) {
		t.Fatalf("chat: %+v %v", got, err)
	}
	if _, err := store.GetUserBotChat(ctx, db, 7001, -1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing chat: %v", err)
	}
	if err := store.UpsertUserBotChat(ctx, db, store.UserBotChat{BotID: 9999, ChatID: -1, Status: store.BotStatusPresent, Title: "x", Type: "group", SeenAt: at}); !errors.Is(err, store.ErrForeignKey) {
		t.Fatalf("chat of a missing bot: %v", err)
	}
	chats, err := store.ListUserBotChats(ctx, db, 7001)
	if err != nil || len(chats) != 1 {
		t.Fatalf("list chats: %+v %v", chats, err)
	}

	grant := store.UserBotGrant{BotID: 7001, GroupID: g.ID, Allowed: true, OwnerWasAdmin: true, ChangedAt: at}
	created, err := store.CreateUserBotGrantIfAbsent(ctx, db, grant)
	if err != nil || !created {
		t.Fatalf("create grant: %v %v", created, err)
	}
	other := grant
	other.Allowed = false
	if created, err := store.CreateUserBotGrantIfAbsent(ctx, db, other); err != nil || created {
		t.Fatalf("second create: %v %v", created, err)
	}
	reason, by := "lost_admin", int64(42)
	grant.Allowed, grant.OwnerWasAdmin, grant.AutoOffReason, grant.AutoOffAt, grant.ChangedBy = false, false, &reason, &at, &by
	if err := store.SaveUserBotGrant(ctx, db, grant); err != nil {
		t.Fatal(err)
	}
	gg, err := store.GetUserBotGrant(ctx, db, 7001, g.ID)
	if err != nil || gg.Allowed || gg.OwnerWasAdmin || gg.AutoOffReason == nil || *gg.AutoOffReason != reason || gg.ChangedBy == nil || *gg.ChangedBy != 42 {
		t.Fatalf("grant: %+v %v", gg, err)
	}
	if _, err := store.GetUserBotGrant(ctx, db, 7001, g.ID+1000); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing grant: %v", err)
	}
	byGroup, err := store.ListUserBotGrantsByGroup(ctx, db, g.ID)
	if err != nil || len(byGroup) != 1 {
		t.Fatalf("grants by group: %+v %v", byGroup, err)
	}
	byBot, err := store.ListUserBotGrantsByBot(ctx, db, 7001)
	if err != nil || len(byBot) != 1 {
		t.Fatalf("grants by bot: %+v %v", byBot, err)
	}

	if err := store.DeleteUserBot(ctx, db, 7001); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Table("user_bot_chats").Where("bot_id = ?", 7001).Count(&n)
	if n != 0 {
		t.Fatalf("chats left after delete: %d", n)
	}
	db.Table("user_bot_grants").Where("bot_id = ?", 7001).Count(&n)
	if n != 0 {
		t.Fatalf("grants left after delete: %d", n)
	}
	if err := store.DeleteUserBot(ctx, db, 7001); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete again: %v", err)
	}
}

func TestUserBotGrantsCascadeWithGroup(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	seedUserBot(t, db, 7001, 42)
	g := seedServiceBotGroup(t, db, -7201, store.BotStatusPresent)
	at := time.Now().UTC()
	if _, err := store.CreateUserBotGrantIfAbsent(ctx, db, store.UserBotGrant{BotID: 7001, GroupID: g.ID, Allowed: true, ChangedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteGroup(ctx, db, g.ID); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Table("user_bot_grants").Where("group_id = ?", g.ID).Count(&n)
	if n != 0 {
		t.Fatalf("grants left after group delete: %d", n)
	}
	if _, err := store.CreateUserBotGrantIfAbsent(ctx, db, store.UserBotGrant{BotID: 7001, GroupID: g.ID + 1000, ChangedAt: at}); !errors.Is(err, store.ErrForeignKey) {
		t.Fatalf("grant of a missing group: %v", err)
	}
}

func TestUserBotBlocksHaveNoForeignKey(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	changed, err := store.BlockUserBot(ctx, db, 8001, 111, at)
	if err != nil || !changed {
		t.Fatalf("block an unregistered bot: %v %v", changed, err)
	}
	if changed, err := store.BlockUserBot(ctx, db, 8001, 111, at); err != nil || changed {
		t.Fatalf("block again: %v %v", changed, err)
	}
	seedUserBot(t, db, 8001, 42)
	if err := store.DeleteUserBot(ctx, db, 8001); err != nil {
		t.Fatal(err)
	}
	blocked, err := store.IsUserBotBlocked(ctx, db, 8001)
	if err != nil || !blocked {
		t.Fatalf("block gone with the bot row: %v %v", blocked, err)
	}
	blocks, err := store.ListUserBotBlocks(ctx, db)
	if err != nil || len(blocks) != 1 || blocks[0].BlockedBy != 111 || !blocks[0].BlockedAt.Equal(at) {
		t.Fatalf("list blocks: %+v %v", blocks, err)
	}
	if changed, err := store.UnblockUserBot(ctx, db, 8001); err != nil || !changed {
		t.Fatalf("unblock: %v %v", changed, err)
	}
	if changed, err := store.UnblockUserBot(ctx, db, 8001); err != nil || changed {
		t.Fatalf("unblock again: %v %v", changed, err)
	}
	if blocked, _ := store.IsUserBotBlocked(ctx, db, 8001); blocked {
		t.Fatal("still blocked")
	}
}

func TestBotRegistrants(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	if _, err := store.GetBotRegistrant(ctx, db, 42); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing registrant: %v", err)
	}
	if banned, err := store.IsRegistrantBanned(ctx, db, 42); err != nil || banned {
		t.Fatalf("banned without a row: %v %v", banned, err)
	}

	for i, day := range []string{"2026-12-23", "2026-12-23", "2026-12-24"} {
		n, err := store.BumpRegistrantCount(ctx, db, 42, day)
		want := []int{1, 2, 1}[i]
		if err != nil || n != want {
			t.Fatalf("bump %d on %s = %d, %v; want %d", i, day, n, err, want)
		}
	}
	r, err := store.GetBotRegistrant(ctx, db, 42)
	if err != nil || r.RegDay != "2026-12-24" || r.RegCount != 1 || r.Banned {
		t.Fatalf("registrant: %+v %v", r, err)
	}

	changed, err := store.SetRegistrantBanned(ctx, db, 42, true, 111, at)
	if err != nil || !changed {
		t.Fatalf("ban: %v %v", changed, err)
	}
	if changed, err := store.SetRegistrantBanned(ctx, db, 42, true, 111, at); err != nil || changed {
		t.Fatalf("ban again: %v %v", changed, err)
	}
	r, _ = store.GetBotRegistrant(ctx, db, 42)
	if !r.Banned || r.BannedBy == nil || *r.BannedBy != 111 || r.BannedAt == nil || r.RegCount != 1 {
		t.Fatalf("banned registrant: %+v", r)
	}
	if banned, _ := store.IsRegistrantBanned(ctx, db, 42); !banned {
		t.Fatal("not banned")
	}

	if changed, err := store.SetRegistrantBanned(ctx, db, 77, true, 111, at); err != nil || !changed {
		t.Fatalf("ban a new registrant: %v %v", changed, err)
	}
	if changed, err := store.SetRegistrantBanned(ctx, db, 42, false, 111, at); err != nil || !changed {
		t.Fatalf("unban: %v %v", changed, err)
	}
	r, _ = store.GetBotRegistrant(ctx, db, 42)
	if r.Banned || r.BannedBy != nil || r.BannedAt != nil {
		t.Fatalf("unbanned registrant: %+v", r)
	}
}

func TestUserBotLimitColumn(t *testing.T) {
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC()
	limit := 5
	u := store.User{TelegramID: 42, DisplayName: "u", FirstLoginAt: now, LastLoginAt: now, BotLimit: &limit}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	var got store.User
	if err := db.Take(&got, u.ID).Error; err != nil || got.BotLimit == nil || *got.BotLimit != 5 {
		t.Fatalf("bot_limit: %+v %v", got, err)
	}
}

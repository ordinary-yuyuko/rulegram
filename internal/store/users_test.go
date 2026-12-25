package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func TestUpsertUserWritesTimes(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	u, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 5, DisplayName: "a"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !u.FirstLoginAt.Equal(t0) || !u.LastLoginAt.Equal(t0) || u.LastUsedAt == nil || !u.LastUsedAt.Equal(t0) {
		t.Fatalf("new user: %+v", u)
	}
	t1 := t0.Add(48 * time.Hour)
	if _, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 5, DisplayName: "b"}, t1); err != nil {
		t.Fatal(err)
	}
	var got store.User
	if err := db.Where("telegram_id = ?", 5).Take(&got).Error; err != nil {
		t.Fatal(err)
	}
	if !got.FirstLoginAt.Equal(t0) || !got.LastLoginAt.Equal(t1) || got.LastUsedAt == nil || !got.LastUsedAt.Equal(t1) || got.DisplayName != "b" {
		t.Fatalf("returning user: %+v", got)
	}

	if err := store.TouchUserLastUsed(ctx, db, u.ID, t1.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("telegram_id = ?", 5).Take(&got).Error; err != nil {
		t.Fatal(err)
	}
	if !got.LastUsedAt.Equal(t1.Add(time.Hour)) || !got.LastLoginAt.Equal(t1) {
		t.Fatalf("touch: %+v", got)
	}
}

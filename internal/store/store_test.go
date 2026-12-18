package store_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

func ptr(s string) *string { return &s }

func TestUpsertUser(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)

	u1, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{
		TelegramID: 42, Username: ptr("alice"), DisplayName: "Alice A", LanguageCode: ptr("en"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if u1.ID == 0 || !u1.FirstLoginAt.Equal(u1.LastLoginAt) {
		t.Fatalf("insert path: %+v", u1)
	}

	time.Sleep(5 * time.Millisecond)
	u2, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 42, DisplayName: "Alice"})
	if err != nil {
		t.Fatal(err)
	}

	var got store.User
	if err := db.First(&got, u1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if u2.ID != u1.ID || got.Username != nil || got.LanguageCode != nil || got.DisplayName != "Alice" {
		t.Errorf("update path did not write zero values: %+v", got)
	}
	if !got.FirstLoginAt.Equal(u1.FirstLoginAt) || !got.LastLoginAt.After(u1.LastLoginAt) {
		t.Errorf("login times: first %v→%v last %v→%v", u1.FirstLoginAt, got.FirstLoginAt, u1.LastLoginAt, got.LastLoginAt)
	}
	var n int64
	db.Model(&store.User{}).Count(&n)
	if n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func newSession(id string, userID int64, token string, lastUsed time.Time) *store.Session {
	h := sha256.Sum256([]byte(token))
	return &store.Session{
		ID: id, TokenHash: h[:], UserID: userID,
		LastUsedAt: lastUsed, ExpiresAt: lastUsed.Add(30 * 24 * time.Hour),
		IP: "203.0.113.1", UserAgent: "ua", Browser: "Chrome · Windows",
	}
}

func hash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

func TestSessions(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC()

	alice, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 1, DisplayName: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 2, DisplayName: "Bob"})
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range []*store.Session{
		newSession("a1", alice.ID, "tok-a1", now.Add(-2*time.Hour)),
		newSession("a2", alice.ID, "tok-a2", now.Add(-time.Hour)),
		newSession("b1", bob.ID, "tok-b1", now),
	} {
		if err := store.CreateSession(ctx, db, s); err != nil {
			t.Fatal(err)
		}
	}
	expired := newSession("a3", alice.ID, "tok-a3", now.Add(-31*24*time.Hour))
	if err := store.CreateSession(ctx, db, expired); err != nil {
		t.Fatal(err)
	}

	t.Run("find active with user", func(t *testing.T) {
		s, err := store.FindActiveSessionByTokenHash(ctx, db, hash("tok-a1"), now)
		if err != nil {
			t.Fatal(err)
		}
		if s.ID != "a1" || s.User.TelegramID != 1 {
			t.Errorf("got %+v", s)
		}
	})

	t.Run("expired not returned", func(t *testing.T) {
		_, err := store.FindActiveSessionByTokenHash(ctx, db, hash("tok-a3"), now)
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("touch and list order", func(t *testing.T) {
		if err := store.TouchSession(ctx, db, "a1", now, now.Add(30*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		list, err := store.ListSessionsByUser(ctx, db, alice.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 3 || list[0].ID != "a1" || list[1].ID != "a2" || list[2].ID != "a3" {
			ids := []string{}
			for _, s := range list {
				ids = append(ids, s.ID)
			}
			t.Errorf("order = %v", ids)
		}
	})

	t.Run("delete expired", func(t *testing.T) {
		n, err := store.DeleteExpiredSessions(ctx, db, now)
		if err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete scoped to user", func(t *testing.T) {
		if n, err := store.DeleteSession(ctx, db, "b1", alice.ID); err != nil || n != 0 {
			t.Errorf("cross-user delete n=%d err=%v", n, err)
		}
		if n, err := store.DeleteSession(ctx, db, "a2", alice.ID); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete by token hash", func(t *testing.T) {
		if n, err := store.DeleteSessionByTokenHash(ctx, db, hash("tok-a1")); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete by user", func(t *testing.T) {
		if err := store.CreateSession(ctx, db, newSession("a4", alice.ID, "tok-a4", now)); err != nil {
			t.Fatal(err)
		}
		if n, err := store.DeleteSessionsByUser(ctx, db, alice.ID); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete by telegram id", func(t *testing.T) {
		if err := store.CreateSession(ctx, db, newSession("a5", alice.ID, "tok-a5", now)); err != nil {
			t.Fatal(err)
		}
		if err := store.CreateSession(ctx, db, newSession("b2", bob.ID, "tok-b2", now)); err != nil {
			t.Fatal(err)
		}
		if n, err := store.DeleteSessionsByTelegramID(ctx, db, alice.TelegramID); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
		var left int64
		db.Model(&store.Session{}).Where("user_id = ?", bob.ID).Count(&left)
		if left != 2 {
			t.Errorf("bob sessions = %d, want b1 and b2", left)
		}
	})

	t.Run("cascade on user delete", func(t *testing.T) {
		if err := db.Delete(&store.User{}, bob.ID).Error; err != nil {
			t.Fatal(err)
		}
		var n int64
		db.Model(&store.Session{}).Where("user_id = ?", bob.ID).Count(&n)
		if n != 0 {
			t.Errorf("sessions left = %d", n)
		}
	})
}

func TestOpenSQLiteCreatesDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "rulegram.db")
	db, err := store.Open(config.Database{Driver: "sqlite", DSN: path})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

package auth_test

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestLoginWritesLastUsed(t *testing.T) {
	ctx := context.Background()
	e := newLoginEnvWith(t, nil)
	view, cookie, token := e.create(t, "")
	open, _ := e.svc.OpenLink(ctx, token, alice, 1000)
	if r, _ := e.svc.Choose(ctx, open.RequestID, alice, choice(view.Digits)); !r.Confirmed {
		t.Fatalf("choose: %+v", r)
	}
	if st, _, err := e.svc.Poll(ctx, cookie); st != auth.StatusConfirmed || err != nil {
		t.Fatalf("poll: %v %v", st, err)
	}
	var u store.User
	if err := e.db.Where("telegram_id = ?", alice.ID).Take(&u).Error; err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	if u.LastUsedAt == nil || !u.LastUsedAt.Equal(want) || !u.LastLoginAt.Equal(want) || !u.FirstLoginAt.Equal(want) {
		t.Fatalf("user times: %+v", u)
	}
}

func userLastUsed(t *testing.T, db *gorm.DB, tgID int64) *time.Time {
	t.Helper()
	var u store.User
	if err := db.Where("telegram_id = ?", tgID).Take(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.LastUsedAt
}

func TestAuthenticateWritesLastUsed(t *testing.T) {
	ctx := context.Background()
	svc, db, clk, u := newTestService(t)
	token, _, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	start := userLastUsed(t, db, 7)

	clk.Advance(30 * time.Second)
	if _, _, err := svc.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}
	if got := userLastUsed(t, db, 7); (got == nil) != (start == nil) || got != nil && !got.Equal(*start) {
		t.Fatalf("written within a minute: %v -> %v", start, got)
	}

	clk.Advance(31 * time.Second)
	if _, refresh, err := svc.Authenticate(ctx, token); err != nil || !refresh {
		t.Fatalf("renewal: %v %v", refresh, err)
	}
	if got := userLastUsed(t, db, 7); got == nil || !got.Equal(clk.now) {
		t.Fatalf("renewal did not write last_used_at: %v, want %v", got, clk.now)
	}
}

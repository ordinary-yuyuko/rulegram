package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func TestRootIsDecidedByConfigNotSession(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	const a = int64(42)
	u, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: a, DisplayName: "A"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	before := auth.NewService(auth.Options{DB: db, RootIDs: []int64{a}})
	token, _, err := before.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	if !before.IsRoot(a) {
		t.Fatal("IsRoot(A) = false with rootIDs={A}")
	}

	after := auth.NewService(auth.Options{DB: db, RootIDs: nil})
	if after.IsRoot(a) {
		t.Fatal("IsRoot(A) = true after restart with rootIDs={}")
	}
	cur, _, err := after.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("session no longer valid after restart: %v", err)
	}
	if cur.User.TelegramID != a {
		t.Fatalf("session user = %d, want %d", cur.User.TelegramID, a)
	}
}

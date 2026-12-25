package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func TestSecretsCountAndResetUserBots(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, b := range []store.UserBot{
		{BotID: 1, TokenCiphertext: []byte("c1"), TokenState: store.UserBotTokenOK},
		{BotID: 2, TokenCiphertext: []byte("c2"), TokenState: store.UserBotTokenInvalid, TokenInvalidAt: &now},
		{BotID: 3, TokenState: store.UserBotTokenInvalid},
	} {
		b.OwnerTgID, b.Username, b.Name, b.TokenRev, b.RegisteredAt = 9, "b", "b", b.BotID, now
		if err := store.CreateUserBot(ctx, db, &b); err != nil {
			t.Fatal(err)
		}
	}
	platform, group, bots, err := store.CountStoredSecrets(ctx, db)
	if err != nil || platform != 0 || group != 0 || bots != 2 {
		t.Fatalf("count = %d %d %d %v", platform, group, bots, err)
	}
	_, _, tokens, err := store.ResetSecrets(ctx, db)
	if err != nil || tokens != 2 {
		t.Fatalf("reset = %d %v", tokens, err)
	}
	var rows []store.UserBot
	if err := db.Order("bot_id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, b := range rows {
		if len(b.TokenCiphertext) != 0 || b.TokenState != store.UserBotTokenInvalid || b.TokenInvalidAt == nil {
			t.Errorf("bot %d after reset: %+v", b.BotID, b)
		}
	}
	if !rows[1].TokenInvalidAt.Equal(now) {
		t.Errorf("an earlier invalid time was overwritten: %v", rows[1].TokenInvalidAt)
	}
	if _, _, bots, _ := store.CountStoredSecrets(ctx, db); bots != 0 {
		t.Fatalf("count after reset = %d", bots)
	}
}

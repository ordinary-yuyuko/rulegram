package userbots_test

import (
	"context"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestWanted(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	for _, o := range []int64{42, 43, rootID} {
		e.user(t, o)
	}
	for bot, o := range map[int64]int64{7001: 42, 7002: 42, 7003: 43, 7004: 43, 7005: rootID} {
		e.registerBot(t, o, bot)
	}
	e.svc.MarkTokenInvalid(ctx, 7002, e.bot(t, 7002).TokenRev)
	if err := e.svc.SetDisabled(ctx, 7003, rootID, true); err != nil {
		t.Fatal(err)
	}
	e.svc.MarkOccupied(ctx, 7004, tNow)
	if err := e.svc.Retry(ctx, 7004, 43); err != nil {
		t.Fatal(err)
	}

	got, err := e.svc.Wanted(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, w := range got {
		ids[w.BotID] = true
		if w.Token != botToken(w.BotID) || w.Rev != e.bot(t, w.BotID).TokenRev {
			t.Fatalf("want %+v", w)
		}
		if (w.BotID == 7004) != (w.OccupiedSince != nil && w.RetryNow) {
			t.Fatalf("occupied flags %+v", w)
		}
	}
	if len(got) != 3 || !ids[7001] || !ids[7004] || !ids[7005] {
		t.Fatalf("wanted %v", ids)
	}

	if err := e.svc.SetBanned(ctx, 43, rootID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Wanted(ctx); len(got) != 2 || got[0].BotID != 7001 || got[1].BotID != 7005 {
		t.Fatalf("after ban %+v", got)
	}
	if err := e.db.Model(&store.UserBot{}).Where("bot_id = ?", 7001).UpdateColumn("token_ciphertext", nil).Error; err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Wanted(ctx); len(got) != 1 || got[0].BotID != 7005 {
		t.Fatalf("after reset %+v", got)
	}
}

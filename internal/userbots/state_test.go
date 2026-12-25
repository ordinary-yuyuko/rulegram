package userbots_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

func TestMarkTokenInvalidNeedsCurrentRev(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	old := e.bot(t, 7001).TokenRev

	tok := botToken(7001) + "z"
	e.tg.RegisterBot(faketg.BotSpec{Token: tok, ID: 7001, Username: "b7001_bot", FirstName: "B"})
	e.mr.FlushAll()
	if r := e.svc.Register(ctx, e.fatherForward(42, newBotText(tok))); r.Code != userbots.ReplyTokenReplaced {
		t.Fatalf("new token: %+v", r)
	}
	cur := e.bot(t, 7001).TokenRev
	if cur == old {
		t.Fatal("token rev unchanged")
	}

	e.svc.MarkTokenInvalid(ctx, 7001, old)
	if b := e.bot(t, 7001); b.TokenState != store.UserBotTokenOK || b.TokenInvalidAt != nil {
		t.Fatalf("stale rev marked the new token: %+v", b)
	}
	if n := len(e.main.sentTo(42)); n != 0 {
		t.Fatalf("stale rev notified: %d", n)
	}

	e.svc.MarkTokenInvalid(ctx, 7001, cur)
	b := e.bot(t, 7001)
	if b.TokenState != store.UserBotTokenInvalid || b.TokenInvalidAt == nil || !b.TokenInvalidAt.Equal(tNow) {
		t.Fatalf("current rev: %+v", b)
	}
	if n := len(e.main.sentTo(42)); n != 1 {
		t.Fatalf("notices = %d", n)
	}
	e.svc.MarkTokenInvalid(ctx, 7001, cur)
	if n := len(e.main.sentTo(42)); n != 1 {
		t.Fatalf("second mark notified again: %d", n)
	}
}

func TestOccupied(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.user(t, 42)
	e.registerBot(t, 42, 7001)
	at := tNow.Add(time.Minute)
	e.svc.MarkOccupied(ctx, 7001, at)
	e.svc.MarkOccupied(ctx, 7001, at.Add(time.Hour))
	if b := e.bot(t, 7001); b.OccupiedSince == nil || !b.OccupiedSince.Equal(at) {
		t.Fatalf("occupied: %+v", b.OccupiedSince)
	}
	e.svc.ClearOccupied(ctx, 7001)
	if b := e.bot(t, 7001); b.OccupiedSince != nil {
		t.Fatalf("cleared: %+v", b.OccupiedSince)
	}
}

//go:build integration

package app_test

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/app"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

func TestGSBLifecyclePurgeOnLeave(t *testing.T) {
	const chat, x = int64(-1008501), int64(8511)
	clk := newTestClock()
	e, ub := gsbPipeline(t, chat, func(o *testutil.AppOptions) {
		o.TuneRetention = func(r *retention.Options) { r.Clock = clk.Now }
		m8bAfterLeft(time.Hour)(o)
	})
	gsbServe(t, e, ub, groupOwnerID, x)
	if err := e.DB.Model(&store.Group{}).Where("id = ?", e.gid).UpdateColumns(map[string]any{
		"service_bot_delegation": true, "send_nodes_delegation": true, "instance_bot_grant": true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	e.TG.KickBot(chat, groupOwnerID)
	eventually(t, "main bot left", func() bool { return dbGroup(t, e.AppEnv, chat).BotStatus == store.BotStatusLeft })
	clk.Advance(2 * time.Hour)
	if err := e.Retention.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	g := ub.group(t, e.gid)
	if g.PurgedAt == nil || g.ServiceBotKind != store.ServiceBotKindNone || g.ServiceBotID != nil || g.UnboundReason == nil || *g.UnboundReason != "group_purged" {
		t.Fatalf("binding after purge: %+v", g)
	}
	if g.ServiceBotDelegation || g.SendNodesDelegation || g.InstanceBotGrant == nil || !*g.InstanceBotGrant {
		t.Fatalf("switches after purge: %+v", g)
	}
	var n int64
	if err := e.DB.Model(&store.UserBotGrant{}).Where("group_id = ?", e.gid).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("grants after purge: %d %v", n, err)
	}
	if b := ub.bot(t, x); b.IdleSince == nil {
		t.Fatal("bot not idle after its only group was purged")
	}
}

func TestGSBLifecycleMigration(t *testing.T) {
	const oldChat, newChat, x, y = int64(-8601), int64(-1008601), int64(8611), int64(8612)
	e, ub := gsbPipeline(t, oldChat, nil)
	gsbServe(t, e, ub, groupOwnerID, x)
	yTok := ub.register(t, groupOwnerID, y)
	newGID := e.addGroup(t, newChat, "supergroup", groupOwnerID)
	ub.join(yTok, newChat, groupOwnerID)
	eventually(t, "y seen in the new chat", func() bool {
		c, err := store.GetUserBotChat(context.Background(), e.DB, y, newChat)
		return err == nil && c.Status == store.BotStatusPresent
	})

	if err := e.Groups.ObserveMigration(context.Background(), oldChat, newChat); err != nil {
		t.Fatal(err)
	}
	if n := gsbCountRows(t, e.DB, &store.Group{}, "id = ?", newGID); n != 0 {
		t.Fatal("merged group row kept")
	}
	g := ub.group(t, e.gid)
	if g.ChatID != newChat || g.ServiceBotKind != store.ServiceBotKindUser || g.ServiceBotID == nil || *g.ServiceBotID != x {
		t.Fatalf("binding after migration: %+v", g)
	}
	if gr := ub.grant(t, x, e.gid); gr == nil || !gr.Allowed {
		t.Fatalf("grant after migration: %+v", gr)
	}
	if c, err := store.GetUserBotChat(context.Background(), e.DB, x, newChat); err != nil || c.Status != store.BotStatusPresent {
		t.Fatalf("x not moved to the new chat id: %+v %v", c, err)
	}
	if n := gsbCountRows(t, e.DB, &store.UserBotChat{}, "chat_id = ?", oldChat); n != 0 {
		t.Fatalf("%d rows left at the old chat id", n)
	}
	if _, err := store.GetUserBotChat(context.Background(), e.DB, y, newChat); err != nil {
		t.Fatalf("another bot's row at the new chat id: %v", err)
	}
	ub.waitServing(t, e.owner, e.gid, true, "")
}

func gsbCountRows(t *testing.T, db *gorm.DB, model any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGSBLifecycleSecretsReset(t *testing.T) {
	ctx := context.Background()
	e := ubStart(t, testutil.AppOptions{})
	const reg, x = int64(8701), int64(8711)
	browserFor(t, e.AppEnv, reg)
	e.register(t, reg, x)

	cfg := config.Default()
	var out, errOut bytes.Buffer
	if err := app.ResetSecrets(ctx, cfg, false, app.Options{DB: e.DB, Stdout: &out, Stderr: &errOut}); err != nil {
		t.Fatalf("dry run: %v; %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "and clear 1 user bot tokens\n") {
		t.Fatalf("dry run = %q", out.String())
	}
	out.Reset()
	if err := app.ResetSecrets(ctx, cfg, true, app.Options{DB: e.DB, Stdout: &out, Stderr: &errOut}); err != nil {
		t.Fatalf("reset: %v; %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "and cleared 1 user bot tokens\n") {
		t.Fatalf("reset = %q", out.String())
	}
	if b := e.bot(t, x); len(b.TokenCiphertext) != 0 || b.TokenState != store.UserBotTokenInvalid || b.TokenInvalidAt == nil {
		t.Fatalf("bot after reset: %+v", b)
	}

	db := testutil.OpenTestDB(t)
	if err := store.CreateUserBot(ctx, db, &store.UserBot{BotID: x, OwnerTgID: reg, Username: "x", Name: "x", TokenCiphertext: []byte("sealed elsewhere"),
		TokenRev: 1, TokenState: store.UserBotTokenOK, RegisteredAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if msg := gsbStartupError(t, db); !strings.Contains(msg, "user bot tokens") {
		t.Fatalf("startup with only a user bot token stored: %q", msg)
	}
}

func gsbStartupError(t *testing.T, db *gorm.DB) string {
	t.Helper()
	tg := faketg.New(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.App.PublicURL = "http://" + ln.Addr().String()
	cfg.App.Listen = ln.Addr().String()
	cfg.App.Roles = []string{"http"}
	cfg.Images.Dir = t.TempDir()
	cfg.Telegram.Token = faketg.Token
	cfg.Telegram.APIEndpoint = tg.URL()
	cfg.Auth.RootIDs = []int64{1}
	cfg.Valkey.URL = "redis://" + miniredis.RunT(t).Addr()
	cfg.Secrets.Key = testutil.RandomSecretsKey(t)
	var stderr syncBuffer
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := app.Run(ctx, cfg, nil, app.Options{Version: "test", Stderr: &stderr, DB: db, Listener: ln}); err == nil {
		t.Fatal("started with a token sealed by another key")
	}
	return stderr.String()
}

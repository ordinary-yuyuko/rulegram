//go:build integration

package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/app"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

func parseTestKey(t *testing.T) secrets.Key {
	t.Helper()
	k, err := secrets.ParseKey(testutil.RandomSecretsKey(t))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func countChecks(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&store.InstanceSetting{}).Where("key = ?", store.SettingSecretsCheck).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSecretsCheckConcurrent(t *testing.T) {
	ctx := context.Background()

	t.Run("same key", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		k := parseTestKey(t)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = app.CheckSecrets(ctx, db, k) }()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Errorf("check %d: %v", i, err)
			}
		}
		if n := countChecks(t, db); n != 1 {
			t.Errorf("secrets.check rows = %d", n)
		}
	})

	t.Run("different keys", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		keys := []secrets.Key{parseTestKey(t), parseTestKey(t)}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = app.CheckSecrets(ctx, db, keys[i]) }()
		}
		wg.Wait()
		ok, mismatch := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, app.ErrSecretsMismatch):
				mismatch++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}
		if ok != 1 || mismatch != 1 {
			t.Errorf("ok = %d, mismatch = %d", ok, mismatch)
		}
		if n := countChecks(t, db); n != 1 {
			t.Errorf("secrets.check rows = %d", n)
		}
	})
}

type resetCounts struct {
	keyed, llmUpstreams, templates, presets, groupLLMUpstreams, usage, checks int64
	delegation                                                                bool
}

func readResetCounts(t *testing.T, db *gorm.DB, groupID int64) resetCounts {
	t.Helper()
	var c resetCounts
	db.Model(&store.LLMUpstream{}).Where("key_ciphertext IS NOT NULL OR key_last4 IS NOT NULL").Count(&c.keyed)
	db.Model(&store.LLMUpstream{}).Count(&c.llmUpstreams)
	db.Model(&store.LLMUpstreamTemplate{}).Count(&c.templates)
	db.Model(&store.LLMUpstreamPreset{}).Count(&c.presets)
	db.Model(&store.GroupLLMUpstream{}).Count(&c.groupLLMUpstreams)
	db.Model(&store.UsageRecord{}).Count(&c.usage)
	c.checks = countChecks(t, db)
	var g store.Group
	if err := db.First(&g, groupID).Error; err != nil {
		t.Fatal(err)
	}
	c.delegation = g.LLMUpstreamDelegation
	return c
}

func seedSecrets(t *testing.T, db *gorm.DB, k secrets.Key) int64 {
	t.Helper()
	ctx := context.Background()
	if err := app.CheckSecrets(ctx, db, k); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	last4 := "abcd"
	var llmUpstreamIDs []int64
	for i := range 4 {
		ch := store.LLMUpstream{Name: fmt.Sprintf("p%d", i), Protocol: store.ProtocolOpenAI, BaseURL: "https://example.invalid",
			Enabled: true, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
		must(db.Create(&ch).Error)
		llmUpstreamIDs = append(llmUpstreamIDs, ch.ID)
		if i < 3 {
			must(db.Model(&ch).Select("KeyCiphertext", "KeyLast4").Updates(&store.LLMUpstream{
				KeyCiphertext: k.Seal(secrets.LLMUpstreamOwner(ch.ID), []byte("sk-platform-key-abcd")), KeyLast4: &last4}).Error)
		}
	}
	for i := range 2 {
		must(db.Create(&store.LLMUpstreamPreset{LLMUpstreamID: llmUpstreamIDs[0], DisplayName: fmt.Sprintf("m%d", i), ModelID: "gpt",
			ExtraParams: "{}", CreatedBy: 1, CreatedAt: now, UpdatedAt: now}).Error)
	}
	tpl := store.LLMUpstreamTemplate{Name: "tpl", Protocol: store.ProtocolOpenAI, BaseURL: "https://example.invalid",
		Enabled: true, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
	must(db.Create(&tpl).Error)
	g := store.Group{ChatID: -1001, Title: "g", Type: "supergroup", BotStatus: "member", JoinedAt: now,
		CreatedAt: now, UpdatedAt: now, LLMUpstreamDelegation: true}
	must(db.Create(&g).Error)
	for i := range 5 {
		gc := store.GroupLLMUpstream{GroupID: g.ID, TemplateID: &tpl.ID, Name: fmt.Sprintf("gc%d", i), KeyCiphertext: []byte{0},
			CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
		must(db.Create(&gc).Error)
		must(db.Model(&gc).Update("key_ciphertext", k.Seal(secrets.GroupLLMUpstreamOwner(gc.ID), []byte("sk-group-key"))).Error)
	}
	for range 3 {
		must(db.Create(&store.UsageRecord{At: now, GroupID: g.ID, LLMUpstreamKind: "platform", LLMUpstreamID: llmUpstreamIDs[0],
			RequestedModel: "gpt", KeyType: "platform", DurationMS: 10, Outcome: "ok"}).Error)
	}
	return g.ID
}

func TestSecretsReset(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	groupID := seedSecrets(t, db, parseTestKey(t))

	before := readResetCounts(t, db, groupID)
	want := resetCounts{keyed: 3, llmUpstreams: 4, templates: 1, presets: 2, groupLLMUpstreams: 5, usage: 3, checks: 1, delegation: true}
	if before != want {
		t.Fatalf("seed = %+v", before)
	}

	cfg := config.Default()
	var out, errOut bytes.Buffer
	if err := app.ResetSecrets(ctx, cfg, false, app.Options{DB: db, Stdout: &out, Stderr: &errOut}); err != nil {
		t.Fatalf("dry run: %v; stderr %s", err, errOut.String())
	}
	wantOut := "would clear 3 platform LLM upstream keys, delete 5 group LLM upstreams with their keys, and clear 0 user bot tokens\nnothing changed; run again with --yes to proceed\n"
	if out.String() != wantOut {
		t.Errorf("dry run stdout = %q", out.String())
	}
	if got := readResetCounts(t, db, groupID); got != before {
		t.Errorf("dry run changed data: %+v", got)
	}

	out.Reset()
	if err := app.ResetSecrets(ctx, cfg, true, app.Options{DB: db, Stdout: &out, Stderr: &errOut}); err != nil {
		t.Fatalf("reset: %v; stderr %s", err, errOut.String())
	}
	if out.Len() == 0 {
		t.Error("reset printed nothing")
	}
	after := readResetCounts(t, db, groupID)
	want = resetCounts{keyed: 0, llmUpstreams: 4, templates: 1, presets: 2, groupLLMUpstreams: 0, usage: 3, checks: 0, delegation: true}
	if after != want {
		t.Errorf("after reset = %+v", after)
	}

	runWithDB(t, db, testutil.RandomSecretsKey(t))

	bad := config.Default()
	bad.Database.Driver = "mysql"
	errOut.Reset()
	err := app.ResetSecrets(ctx, bad, false, app.Options{Stdout: io.Discard, Stderr: &errOut})
	var exit *app.ExitError
	if !errors.As(err, &exit) || exit.Code != 2 {
		t.Errorf("bad database config: %v", err)
	}
}

func runWithDB(t *testing.T, db *gorm.DB, key string) {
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
	cfg.Secrets.Key = key
	var stderr syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- app.Run(ctx, cfg, nil, app.Options{Version: "test", Stderr: &stderr, DB: db, Listener: ln})
	}()
	deadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("Run exited early: %v; stderr %s", err, stderr.String())
		default:
		}
		resp, err := http.Get(cfg.App.PublicURL + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("never healthy; stderr %s", stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not stop")
	}
}

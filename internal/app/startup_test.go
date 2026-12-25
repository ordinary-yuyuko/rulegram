package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/app"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// setBaseEnv sets a valid configuration through environment variables; each case then overrides one thing.
func setBaseEnv(t *testing.T, tg *faketg.Server, valkeyURL string) {
	t.Helper()
	t.Setenv("MADOUMAKI_APP_PUBLIC_URL", "http://127.0.0.1:8080")
	t.Setenv("MADOUMAKI_APP_LISTEN", "127.0.0.1:0")
	t.Setenv("MADOUMAKI_TELEGRAM_TOKEN", faketg.Token)
	t.Setenv("MADOUMAKI_TELEGRAM_API_ENDPOINT", tg.URL())
	t.Setenv("MADOUMAKI_AUTH_ROOT_IDS", "1")
	t.Setenv("MADOUMAKI_VALKEY_URL", valkeyURL)
	t.Setenv("MADOUMAKI_DATABASE_DRIVER", "sqlite")
	t.Setenv("MADOUMAKI_DATABASE_DSN", filepath.Join(t.TempDir(), "madoumaki.db"))
	t.Setenv("MADOUMAKI_NET_TRUSTED_PROXIES", "")
	t.Setenv("MADOUMAKI_LOG_LEVEL", "info")
	t.Setenv("MADOUMAKI_IMAGES_DIR", t.TempDir())
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MADOUMAKI_SECRETS_KEY", base64.StdEncoding.EncodeToString(key))
}

func runFromEnv(t *testing.T, ctx context.Context, roles []string, stderr *syncBuffer) error {
	t.Helper()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return app.Run(ctx, cfg, roles, app.Options{Stderr: stderr, Version: "test"})
}

func wantExit2(t *testing.T, err error, stderr *syncBuffer, substrs ...string) {
	t.Helper()
	var exit *app.ExitError
	if !errors.As(err, &exit) || exit.Code != 2 {
		t.Fatalf("err = %v, want exit code 2", err)
	}
	for _, s := range substrs {
		if !strings.Contains(err.Error(), s) || !strings.Contains(stderr.String(), s) {
			t.Errorf("error %q / stderr %q lacks %q", err, stderr.String(), s)
		}
	}
}

func TestStartupChecks(t *testing.T) {
	t.Run("missing root_ids", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		t.Setenv("MADOUMAKI_AUTH_ROOT_IDS", "")
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, "auth.root_ids", "MADOUMAKI_AUTH_ROOT_IDS")
	})

	t.Run("unreachable valkey", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://127.0.0.1:1/0")
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, "cannot reach Valkey")
		if n := len(tg.Calls("getMe")); n != 0 {
			t.Errorf("getMe called %d times before Valkey check passed", n)
		}
	})

	t.Run("getMe rejects token", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		t.Setenv("MADOUMAKI_TELEGRAM_TOKEN", "999:wrong-token")
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, tg.URL())
	})

	t.Run("bad trusted_proxies before any network", func(t *testing.T) {
		tg := faketg.New(t)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		var dialed atomic.Int32
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				dialed.Add(1)
				c.Close()
			}
		}()
		setBaseEnv(t, tg, "redis://"+ln.Addr().String())
		t.Setenv("MADOUMAKI_NET_TRUSTED_PROXIES", "10.0.0.0/33")
		var stderr syncBuffer
		err = runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, "net.trusted_proxies", "MADOUMAKI_NET_TRUSTED_PROXIES")
		// Run has returned, so any dial it made has already been accepted or is queued; closing and
		// draining makes the counter final.
		ln.Close()
		if n := dialed.Load(); n != 0 {
			t.Errorf("valkey address dialed %d times", n)
		}
		if n := len(tg.Calls("getMe")); n != 0 {
			t.Errorf("getMe called %d times", n)
		}
	})
}

func TestStartupImagesDir(t *testing.T) {
	t.Run("worker cannot write", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MADOUMAKI_IMAGES_DIR", filepath.Join(blocker, "images"))
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), []string{"worker"}, &stderr)
		wantExit2(t, err, &stderr, "images dir", blocker)
	})

	t.Run("http only read-only dir", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		dir := filepath.Join(t.TempDir(), "ro")
		if err := os.Mkdir(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MADOUMAKI_IMAGES_DIR", dir)
		var stderr syncBuffer
		startAndStop(t, &stderr)
	})

	t.Run("http only missing dir", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		t.Setenv("MADOUMAKI_IMAGES_DIR", filepath.Join(t.TempDir(), "absent"))
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), []string{"http"}, &stderr)
		wantExit2(t, err, &stderr, "images dir")
	})
}

func TestRoles(t *testing.T) {
	for _, roles := range [][]string{{"http"}, {"bot"}, {"http", "bot", "worker"}} {
		t.Run(strings.Join(roles, ","), func(t *testing.T) {
			tg := faketg.New(t)
			setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
			var stderr syncBuffer
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- runFromEnv(t, ctx, roles, &stderr) }()

			deadline := time.Now().Add(10 * time.Second)
			for !strings.Contains(stderr.String(), "madoumaki started") {
				select {
				case err := <-done:
					cancel()
					t.Fatalf("Run exited early: %v; stderr %s", err, stderr.String())
				default:
				}
				if time.Now().After(deadline) {
					cancel()
					t.Fatalf("never started; stderr %s", stderr.String())
				}
				time.Sleep(10 * time.Millisecond)
			}
			if has := contains(roles, "bot"); has {
				if len(tg.WaitFor("getUpdates", 1, 10*time.Second)) == 0 {
					t.Error("bot role never polled getUpdates")
				}
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Run: %v", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("Run did not stop")
			}
			out := stderr.String()
			checks := map[string]string{
				"http":   "http listening",
				"worker": "worker role started",
			}
			for role, line := range checks {
				if got := strings.Contains(out, line); got != contains(roles, role) {
					t.Errorf("role %s: log has %q = %v; stderr %s", role, line, got, out)
				}
			}
		})
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

const secretsMismatchErr = `startup error: secrets.key (MADOUMAKI_SECRETS_KEY) does not match the keys stored in the database; restore the original key, or run "madoumaki secrets reset" to clear all stored keys and user bot tokens`

func startAndStop(t *testing.T, stderr *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runFromEnv(t, ctx, []string{"http"}, stderr) }()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(stderr.String(), "madoumaki started") {
		select {
		case err := <-done:
			t.Fatalf("Run exited early: %v; stderr %s", err, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("never started; stderr %s", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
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

func openEnvDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := store.Open(config.Database{Driver: "sqlite", DSN: os.Getenv("MADOUMAKI_DATABASE_DSN")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func seedForeignPlatformKey(t *testing.T, db *gorm.DB) {
	t.Helper()
	other, err := secrets.ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ch := store.LLMUpstream{Name: "p", Protocol: store.ProtocolOpenAI, BaseURL: "https://example.invalid", Enabled: true,
		KeyCiphertext: []byte{0}, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	ct := other.Seal(secrets.LLMUpstreamOwner(ch.ID), []byte("sk-foreign-key-value"))
	if err := db.Model(&ch).Update("key_ciphertext", ct).Error; err != nil {
		t.Fatal(err)
	}
}

func TestSecretsKeyStartup(t *testing.T) {
	for _, roles := range [][]string{nil, {"bot"}} {
		t.Run("missing key "+strings.Join(roles, ","), func(t *testing.T) {
			tg := faketg.New(t)
			setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
			t.Setenv("MADOUMAKI_SECRETS_KEY", "")
			var stderr syncBuffer
			err := runFromEnv(t, context.Background(), roles, &stderr)
			wantExit2(t, err, &stderr, "secrets.key", "MADOUMAKI_SECRETS_KEY")
		})
	}

	t.Run("short key", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		t.Setenv("MADOUMAKI_SECRETS_KEY", "dGVzdA==")
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, "got 4 bytes")
		if strings.Contains(stderr.String(), "dGVzdA==") {
			t.Errorf("stderr leaks the key: %s", stderr.String())
		}
	})

	t.Run("fresh database then restart", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		var first, second syncBuffer
		startAndStop(t, &first)
		startAndStop(t, &second)
		s, err := store.GetSetting(context.Background(), openEnvDB(t), store.SettingSecretsCheck)
		if err != nil || s == nil {
			t.Fatalf("secrets.check = %v, %v", s, err)
		}
	})

	t.Run("ciphertext from another key", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		db := openEnvDB(t)
		seedForeignPlatformKey(t, db)
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, secretsMismatchErr)
		if n := len(tg.Calls("getMe")); n != 0 {
			t.Errorf("getMe called %d times before the secrets check passed", n)
		}
	})

	t.Run("check value deleted while ciphertext remains", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		var stderr syncBuffer
		startAndStop(t, &stderr)
		db := openEnvDB(t)
		seedForeignPlatformKey(t, db)
		if err := store.DeleteSetting(context.Background(), db, store.SettingSecretsCheck); err != nil {
			t.Fatal(err)
		}
		tg2 := faketg.New(t)
		t.Setenv("MADOUMAKI_TELEGRAM_API_ENDPOINT", tg2.URL())
		var stderr2 syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr2)
		wantExit2(t, err, &stderr2, secretsMismatchErr)
		if n := len(tg2.Calls("getMe")); n != 0 {
			t.Errorf("getMe called %d times before the secrets check passed", n)
		}
	})
}

func TestStartupExports(t *testing.T) {
	writeConfig := func(t *testing.T, body string) string {
		p := filepath.Join(t.TempDir(), "madoumaki.toml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(t *testing.T, path string, roles []string, stderr *syncBuffer) error {
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return app.Run(context.Background(), cfg, roles, app.Options{Stderr: stderr, Version: "test"})
	}
	blocked := func(t *testing.T) string {
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(blocker, "sub")
	}

	t.Run("local dir not writable", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		dir := blocked(t)
		path := writeConfig(t, "[exports]\nbackend = \"l1\"\ntemp_dir = \""+t.TempDir()+"\"\n[exports.backends.l1]\ntype = \"local\"\ndir = \""+dir+"\"\n")
		var stderr syncBuffer
		err := run(t, path, []string{"worker"}, &stderr)
		wantExit2(t, err, &stderr, dir, "(exports.backends.l1.dir, MADOUMAKI_EXPORTS_BACKENDS_L1_DIR)")
	})

	t.Run("temp dir not writable", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		tmp := blocked(t)
		path := writeConfig(t, "[exports]\ntemp_dir = \""+tmp+"\"\n[exports.backends.l1]\ntype = \"local\"\ndir = \""+t.TempDir()+"\"\n")
		var stderr syncBuffer
		err := run(t, path, []string{"worker"}, &stderr)
		wantExit2(t, err, &stderr, tmp, "(exports.temp_dir, MADOUMAKI_EXPORTS_TEMP_DIR)")
	})

	t.Run("backend refers to missing id", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		t.Setenv("MADOUMAKI_EXPORTS_BACKEND", "ghost")
		var stderr syncBuffer
		err := run(t, filepath.Join(t.TempDir(), "missing.toml"), nil, &stderr)
		wantExit2(t, err, &stderr, "exports.backend (MADOUMAKI_EXPORTS_BACKEND)")
	})

	t.Run("unconfigured starts and creates nothing", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		tmp := filepath.Join(t.TempDir(), "exports-tmp")
		t.Setenv("MADOUMAKI_EXPORTS_TEMP_DIR", tmp)
		var stderr syncBuffer
		startAndStop(t, &stderr)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- runFromEnv(t, ctx, []string{"worker"}, &stderr) }()
		deadline := time.Now().Add(10 * time.Second)
		for strings.Count(stderr.String(), "madoumaki started") < 2 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("Run: %v; stderr %s", err, stderr.String())
		}
		if _, err := os.Stat(tmp); !os.IsNotExist(err) {
			t.Errorf("temp dir created: %v", err)
		}
	})

	t.Run("configured worker creates dirs", func(t *testing.T) {
		tg := faketg.New(t)
		setBaseEnv(t, tg, "redis://"+miniredis.RunT(t).Addr())
		root := t.TempDir()
		tmp, dir := filepath.Join(root, "tmp"), filepath.Join(root, "exports")
		t.Setenv("MADOUMAKI_EXPORTS_TEMP_DIR", tmp)
		cfg, err := config.Load(writeConfig(t, "[exports]\nbackend = \"l1\"\n[exports.backends.l1]\ntype = \"local\"\ndir = \""+dir+"\"\n"))
		if err != nil {
			t.Fatal(err)
		}
		var stderr syncBuffer
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- app.Run(ctx, cfg, []string{"worker"}, app.Options{Stderr: &stderr, Version: "test"}) }()
		deadline := time.Now().Add(10 * time.Second)
		for !strings.Contains(stderr.String(), "madoumaki started") && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("Run: %v; stderr %s", err, stderr.String())
		}
		for _, d := range []string{tmp, dir} {
			if st, err := os.Stat(d); err != nil || !st.IsDir() {
				t.Errorf("%s not created: %v", d, err)
			}
		}
	})
}

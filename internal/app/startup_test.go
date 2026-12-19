package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/app"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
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
	t.Setenv("RULEGRAM_APP_PUBLIC_URL", "http://127.0.0.1:8080")
	t.Setenv("RULEGRAM_APP_LISTEN", "127.0.0.1:0")
	t.Setenv("RULEGRAM_TELEGRAM_TOKEN", faketg.Token)
	t.Setenv("RULEGRAM_TELEGRAM_API_ENDPOINT", tg.URL())
	t.Setenv("RULEGRAM_AUTH_ROOT_IDS", "1")
	t.Setenv("RULEGRAM_VALKEY_URL", valkeyURL)
	t.Setenv("RULEGRAM_DATABASE_DRIVER", "sqlite")
	t.Setenv("RULEGRAM_DATABASE_DSN", filepath.Join(t.TempDir(), "rulegram.db"))
	t.Setenv("RULEGRAM_NET_TRUSTED_PROXIES", "")
	t.Setenv("RULEGRAM_LOG_LEVEL", "info")
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RULEGRAM_SECRETS_KEY", base64.StdEncoding.EncodeToString(key))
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
		t.Setenv("RULEGRAM_AUTH_ROOT_IDS", "")
		var stderr syncBuffer
		err := runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, "auth.root_ids", "RULEGRAM_AUTH_ROOT_IDS")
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
		t.Setenv("RULEGRAM_TELEGRAM_TOKEN", "999:wrong-token")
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
		t.Setenv("RULEGRAM_NET_TRUSTED_PROXIES", "10.0.0.0/33")
		var stderr syncBuffer
		err = runFromEnv(t, context.Background(), nil, &stderr)
		wantExit2(t, err, &stderr, "net.trusted_proxies", "RULEGRAM_NET_TRUSTED_PROXIES")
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
			for !strings.Contains(stderr.String(), "rulegram started") {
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

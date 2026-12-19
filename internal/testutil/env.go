//go:build integration

package testutil

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/app"
	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

type AppOptions struct {
	UseMiniredis bool
	Configure    func(*config.Config)
	// TuneGroups sets groups.Options fields such as Clock or shorter cooldowns.
	TuneGroups func(*groups.Options)
	// SecretsKey is the base64 secrets.key; empty means a fresh random key per app.
	SecretsKey       string
	LLM              *fakellm.Server
	TuneLLMUpstreams func(*llmupstreams.Options)
	TuneBlueprint    func(*blueprint.Options)
	// ExtraLLMHosts are host:port pairs besides LLM that the LLM transport may dial,
	// e.g. a second fakellm or a closed port.
	ExtraLLMHosts []string
	// LogWriter receives the app's log output; nil discards it.
	LogWriter io.Writer
}

type AppEnv struct {
	BaseURL    string
	TG         *faketg.Server
	Client     *http.Client
	Miniredis  *miniredis.Miniredis
	DB         *gorm.DB
	Valkey     *redis.Client
	NewBrowser func() *http.Client
	// Groups is the running app's groups service, for calling SweepOnce directly.
	Groups       *groups.Service
	LLMUpstreams *llmupstreams.Service
	Blueprints   *blueprint.Service
}

func StartApp(t *testing.T, opts AppOptions) *AppEnv {
	t.Helper()
	env := &AppEnv{TG: faketg.New(t)}

	valkeyURL := os.Getenv("RULEGRAM_TEST_VALKEY_URL")
	// RULEGRAM_TEST_VALKEY_URL=miniredis runs every app on an in-process miniredis, for machines without Valkey.
	if valkeyURL == "miniredis" {
		opts.UseMiniredis = true
	}
	if opts.UseMiniredis {
		env.Miniredis = miniredis.RunT(t)
		valkeyURL = "redis://" + env.Miniredis.Addr()
	} else if valkeyURL == "" {
		valkeyURL = "redis://127.0.0.1:6379/15"
	}
	rdb, err := kv.New(valkeyURL)
	if err != nil {
		t.Fatalf("valkey url: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	if !opts.UseMiniredis {
		if err := rdb.FlushDB(context.Background()).Err(); err != nil {
			t.Fatalf("flush valkey at %s: %v", valkeyURL, err)
		}
	}
	env.Valkey = rdb

	db := OpenTestDB(t)
	env.DB = db

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	env.BaseURL = "http://" + ln.Addr().String()

	cfg := config.Default()
	cfg.App.PublicURL = env.BaseURL
	cfg.App.Listen = ln.Addr().String()
	cfg.Telegram.Token = faketg.Token
	cfg.Telegram.APIEndpoint = env.TG.URL()
	cfg.Auth.RootIDs = []int64{1}
	cfg.Valkey.URL = valkeyURL
	cfg.Log.Level = "warn"
	if opts.SecretsKey == "" {
		opts.SecretsKey = RandomSecretsKey(t)
	}
	cfg.Secrets.Key = opts.SecretsKey
	if opts.Configure != nil {
		opts.Configure(cfg)
	}

	tgURL, _ := url.Parse(env.TG.URL())
	tgClient := &http.Client{Transport: onlyHost{t: t, host: tgURL.Host, next: http.DefaultTransport}}

	upHost := ""
	if opts.LLM != nil {
		upHost = opts.LLM.Host()
	}
	upTransport := onlyHost{t: t, host: upHost, extra: opts.ExtraLLMHosts, next: http.DefaultTransport}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	started := make(chan app.Started, 1)
	logW := io.Writer(io.Discard)
	if opts.LogWriter != nil {
		logW = opts.LogWriter
	}
	go func() {
		done <- app.Run(ctx, cfg, nil, app.Options{
			TelegramHTTPClient: tgClient,
			Version:            "test",
			Stderr:             logW,
			DB:                 db,
			Listener:           ln,
			TuneGroups:         opts.TuneGroups,
			LLMTransport:       upTransport,
			TuneLLMUpstreams:   opts.TuneLLMUpstreams,
			TuneBlueprint:      opts.TuneBlueprint,
			Started:            func(s app.Started) { started <- s },
		})
	}()
	t.Cleanup(func() {
		// The client transport can leave a dialed-but-unused connection, which http.Server.Shutdown only
		// gives up on after 5s; closing them here keeps each test's shutdown instant.
		http.DefaultTransport.(*http.Transport).CloseIdleConnections()
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("app.Run: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Errorf("app.Run did not stop")
		}
	})

	if err := waitHealthy(env.BaseURL, done); err != nil {
		t.Fatal(err)
	}
	st := <-started
	env.Groups = st.Groups
	env.LLMUpstreams = st.LLMUpstreams
	env.Blueprints = st.Blueprints

	env.NewBrowser = func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, Timeout: 30 * time.Second}
	}
	env.Client = env.NewBrowser()
	return env
}

func RandomSecretsKey(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func waitHealthy(base string, done <-chan error) error {
	deadline := time.Now().Add(20 * time.Second)
	client := &http.Client{Timeout: time.Second}
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return fmt.Errorf("app.Run exited before becoming healthy: %v", err)
		default:
		}
		resp, err := client.Get(base + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("%s/healthz did not return 200 in time", base)
}

type onlyHost struct {
	t     *testing.T
	host  string
	extra []string
	next  http.RoundTripper
}

func (o onlyHost) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != o.host && !slices.Contains(o.extra, req.URL.Host) {
		o.t.Errorf("unexpected outbound request to %s", req.URL)
		return nil, fmt.Errorf("outbound request to %s blocked in tests", req.URL.Host)
	}
	return o.next.RoundTrip(req)
}

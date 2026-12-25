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
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/app"
	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/bot"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/imagestore"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketme"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type AppOptions struct {
	UseMiniredis bool
	Configure    func(*config.Config)
	// TuneGroups sets groups.Options fields such as Clock or shorter cooldowns.
	TuneGroups func(*groups.Options)
	// TuneUserBots sets userbots.Options fields such as Clock.
	TuneUserBots    func(*userbots.Options)
	TuneAuth        func(*auth.Options)
	UserBotSettings *userbots.Settings
	TuneBot         func(*bot.Config)
	// SecretsKey is the base64 secrets.key; empty means a fresh random key per app.
	SecretsKey        string
	LLM               *fakellm.Server
	TuneLLMUpstreams  func(*llmupstreams.Options)
	TuneBlueprint     func(*blueprint.Options)
	TuneIntake        func(*intake.Options)
	TuneRunner        func(*runner.Options)
	TuneRecords       func(*records.Options)
	TuneProfiles      func(*profiles.Options)
	TuneEnrich        func(*enrich.Options)
	TuneActions       func(*actions.Options)
	TuneImages        func(*imagestore.Options)
	TuneRetention     func(*retention.Options)
	TuneRecordExports func(*recordexports.Options)
	TuneGroupKV       func(*groupkv.Options)
	NoRecordExports   bool
	TuneTG            func(*faketg.Server)
	// ExtraLLMHosts are host:port pairs besides LLM that the LLM transport may dial,
	// e.g. a second fakellm or a closed port.
	ExtraLLMHosts []string
	// LogWriter receives the app's log output; nil discards it.
	LogWriter io.Writer
}

type AppEnv struct {
	BaseURL    string
	TG         *faketg.Server
	TME        *faketme.Server
	Client     *http.Client
	Miniredis  *miniredis.Miniredis
	DB         *gorm.DB
	Valkey     *redis.Client
	NewBrowser func() *http.Client
	// Groups is the running app's groups service, for calling SweepOnce directly.
	Groups        *groups.Service
	LLMUpstreams  *llmupstreams.Service
	Blueprints    *blueprint.Service
	Records       *records.Service
	Images        *imagestore.Store
	Retention     *retention.Service
	RecordExports *recordexports.Service
	Runner        *runner.Runner
	GroupKV       *groupkv.Service
	UserBots      *userbots.Service
	ImagesDir     string
	StartRoles    func(t *testing.T, roles ...string)
	StartPeer     func(t *testing.T, roles ...string) *PeerApp
}

type PeerApp struct {
	Started app.Started
	Stop    func()
}

func StartApp(t *testing.T, opts AppOptions) *AppEnv {
	t.Helper()
	env := &AppEnv{TG: faketg.New(t), TME: faketme.New(t)}
	if opts.TuneTG != nil {
		opts.TuneTG(env.TG)
	}

	valkeyURL := os.Getenv("MADOUMAKI_TEST_VALKEY_URL")
	// MADOUMAKI_TEST_VALKEY_URL=miniredis runs every app on an in-process miniredis, for machines without Valkey.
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

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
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
	cfg.Images.Dir = t.TempDir()
	cfg.LLM.MaxRetries = 0
	if !opts.NoRecordExports {
		cfg.Exports = config.Exports{Backend: "local", TempDir: t.TempDir(),
			Backends: map[string]config.ExportBackend{"local": {Type: "local", Dir: t.TempDir()}}}
	}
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
	logW := io.Discard
	if opts.LogWriter != nil {
		logW = opts.LogWriter
	}
	appOpts := func(ln net.Listener, started func(app.Started)) app.Options {
		return app.Options{
			TelegramHTTPClient: tgClient,
			Version:            "test",
			Stderr:             logW,
			DB:                 db,
			Listener:           ln,
			TuneGroups:         opts.TuneGroups,
			TuneUserBots:       opts.TuneUserBots,
			TuneAuth:           opts.TuneAuth,
			TuneBot:            opts.TuneBot,
			LLMTransport:       upTransport,
			TuneLLMUpstreams:   opts.TuneLLMUpstreams,
			TuneBlueprint:      opts.TuneBlueprint,
			TuneIntake:         opts.TuneIntake,
			TuneRunner:         opts.TuneRunner,
			TuneRecords:        opts.TuneRecords,
			TuneProfiles:       opts.TuneProfiles,
			TuneEnrich:         opts.TuneEnrich,
			TuneActions:        opts.TuneActions,
			TuneImages:         opts.TuneImages,
			TuneRetention:      opts.TuneRetention,
			TuneGroupKV:        opts.TuneGroupKV,
			TuneRecordExports: func(o *recordexports.Options) {
				o.ScheduleEvery, o.CleanEvery = 24*time.Hour, 24*time.Hour
				if opts.TuneRecordExports != nil {
					opts.TuneRecordExports(o)
				}
			},
			TuneQueue:  func(q *queue.Options) { q.TaskCheckInterval = 20 * time.Millisecond },
			TmeBaseURL: env.TME.URL,
			Started:    started,
		}
	}
	go func() {
		done <- app.Run(ctx, cfg, nil, appOpts(ln, func(s app.Started) { started <- s }))
	}()
	t.Cleanup(func() {
		// The client transport can leave a dialed-but-unused connection, which http.Server.Shutdown only
		// gives up on after 5s; closing them here keeps each test's shutdown instant.
		closeIdleConnections()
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
	env.StartRoles = func(t *testing.T, roles ...string) {
		t.Helper()
		c := *cfg
		c.App.Roles = nil
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- app.Run(ctx, &c, roles, appOpts(nil, nil)) }()
		t.Cleanup(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("app.Run %v: %v", roles, err)
				}
			case <-time.After(15 * time.Second):
				t.Errorf("app.Run %v did not stop", roles)
			}
		})
	}
	env.StartPeer = func(t *testing.T, roles ...string) *PeerApp {
		t.Helper()
		c := *cfg
		c.App.Roles = nil
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		started := make(chan app.Started, 1)
		go func() { done <- app.Run(ctx, &c, roles, appOpts(nil, func(s app.Started) { started <- s })) }()
		var once sync.Once
		p := &PeerApp{Stop: func() {
			once.Do(func() {
				closeIdleConnections()
				cancel()
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("app.Run peer %v: %v", roles, err)
					}
				case <-time.After(15 * time.Second):
					t.Errorf("app.Run peer %v did not stop", roles)
				}
			})
		}}
		t.Cleanup(p.Stop)
		select {
		case p.Started = <-started:
		case err := <-done:
			once.Do(func() {})
			cancel()
			t.Fatalf("app.Run peer %v exited before starting: %v", roles, err)
		case <-time.After(20 * time.Second):
			t.Fatalf("app.Run peer %v did not start", roles)
		}
		return p
	}

	if err := waitHealthy(env.BaseURL, done); err != nil {
		t.Fatal(err)
	}
	st := <-started
	env.Groups = st.Groups
	env.LLMUpstreams = st.LLMUpstreams
	env.Blueprints = st.Blueprints
	env.Records = st.Records
	env.Images = st.Images
	env.Retention = st.Retention
	env.RecordExports = st.RecordExports
	env.Runner = st.Runner
	env.GroupKV = st.GroupKV
	env.UserBots = st.UserBots
	if opts.UserBotSettings != nil {
		if err := env.UserBots.SetSettings(context.Background(), 1, *opts.UserBotSettings); err != nil {
			t.Fatalf("user bot settings: %v", err)
		}
	}
	env.ImagesDir = cfg.Images.Dir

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
			return fmt.Errorf("app.Run exited before becoming healthy: %w", err)
		default:
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base+"/healthz", nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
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

func (e *AppEnv) WaitRecords(t *testing.T, groupID int64, n int, timeout time.Duration) []store.ExecutionRecord {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		var rs []store.ExecutionRecord
		if err := e.DB.Where("group_id = ?", groupID).Order("id").Find(&rs).Error; err != nil {
			t.Fatal(err)
		}
		if len(rs) >= n {
			return rs
		}
		if time.Now().After(deadline) {
			t.Fatalf("group %d has %d execution records after %v, want %d", groupID, len(rs), timeout, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (e *AppEnv) RunImageCleanup(ctx context.Context) (refs, files int, err error) {
	return e.Images.Cleanup(ctx)
}

func (e *AppEnv) WaitIdle(t *testing.T) {
	t.Helper()
	e.waitQueues(t, false)
}

func (e *AppEnv) WaitIdleScheduled(t *testing.T) {
	t.Helper()
	e.waitQueues(t, true)
}

func (e *AppEnv) waitQueues(t *testing.T, scheduled bool) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var pending, active, delayed int64
		for _, q := range []string{"default", "delete"} {
			p, err := e.Valkey.LLen(ctx, "asynq:{"+q+"}:pending").Result()
			if err != nil {
				t.Fatal(err)
			}
			a, err := e.Valkey.LLen(ctx, "asynq:{"+q+"}:active").Result()
			if err != nil {
				t.Fatal(err)
			}
			pending, active = pending+p, active+a
			if scheduled {
				d, err := e.Valkey.ZCard(ctx, "asynq:{"+q+"}:scheduled").Result()
				if err != nil {
					t.Fatal(err)
				}
				delayed += d
			}
		}
		running := 0
		if e.Runner != nil {
			running = e.Runner.Active()
		}
		if pending == 0 && active == 0 && delayed == 0 && running == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("asynq still has %d pending, %d active and %d delayed tasks; %d executions still running", pending, active, delayed, running)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func closeIdleConnections() {
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

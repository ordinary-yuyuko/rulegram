package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "MADOUMAKI_") {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
}

func writeTOML(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "madoumaki.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const validTOML = `
[app]
public_url = "https://madoumaki.example.com"
[telegram]
token = "123:abc"
[auth]
root_ids = [111]
[valkey]
url = "redis://valkey:6379/0"
[secrets]
key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
[images]
dir = "/srv/images"
`

var noSecretsKeyTOML = strings.Replace(validTOML, "[secrets]", "[x]", 1)

func TestDefaults(t *testing.T) {
	clearEnv(t)
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"app.listen", cfg.App.Listen, ":8080"},
		{"app.roles", cfg.App.Roles, []string{"http", "bot", "worker"}},
		{"telegram.api_endpoint", cfg.Telegram.APIEndpoint, "https://api.telegram.org"},
		{"telegram.botfather_id", cfg.Telegram.BotFatherID, int64(93372553)},
		{"database.driver", cfg.Database.Driver, "sqlite"},
		{"database.dsn", cfg.Database.DSN, "/data/madoumaki.db"},
		{"log.level", cfg.Log.Level, "info"},
		{"net.trusted_proxies", len(cfg.Net.TrustedProxies), 0},
		{"groups.leave_notice", cfg.Groups.LeaveNotice, true},
		{"groups.admin_refresh", cfg.Groups.AdminRefresh, 5 * time.Minute},
		{"groups.admin_sweep_interval", cfg.Groups.AdminSweepInterval, time.Minute},
		{"groups.admin_sweep_concurrency", cfg.Groups.AdminSweepConcurrency, 2},
		{"groups.default_locale", cfg.Groups.DefaultLocale, "en"},
		{"groups.retention_after_left", cfg.Groups.RetentionAfterLeft, time.Duration(0)},
		{"llm.timeout", cfg.LLM.Timeout, 30 * time.Second},
		{"secrets.key", cfg.Secrets.Key, ""},
		{"worker.concurrency", cfg.Worker.Concurrency, 10},
		{"images.dir", cfg.Images.Dir, ""},
		{"llm.max_retries", cfg.LLM.MaxRetries, 2},
		{"llm.retry_backoff", cfg.LLM.RetryBackoff, time.Second},
		{"queue.max_wait", cfg.Queue.MaxWait, 10 * time.Minute},
		{"quota.timezone", cfg.Quota.Timezone, "UTC"},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %#v, want %#v", c.name, c.got, c.want)
		}
	}
}

func TestLoadTOMLAndEnv(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		check func(t *testing.T, c *Config)
	}{
		{"toml only", nil, func(t *testing.T, c *Config) {
			if c.App.PublicURL != "https://madoumaki.example.com" || c.Telegram.Token != "123:abc" ||
				!reflect.DeepEqual(c.Auth.RootIDs, []int64{111}) || c.Valkey.URL != "redis://valkey:6379/0" {
				t.Errorf("unexpected config %+v", c)
			}
			if errs := c.Validate(); len(errs) != 0 {
				t.Errorf("unexpected errors %v", errs)
			}
		}},
		{"env overrides toml", map[string]string{
			"MADOUMAKI_TELEGRAM_TOKEN":  "999:zzz",
			"MADOUMAKI_DATABASE_DRIVER": "postgres",
			"MADOUMAKI_DATABASE_DSN":    "postgres://x",
		}, func(t *testing.T, c *Config) {
			if c.Telegram.Token != "999:zzz" || c.Database.Driver != "postgres" || c.Database.DSN != "postgres://x" {
				t.Errorf("env not applied: %+v", c)
			}
		}},
		{"list parsing", map[string]string{
			"MADOUMAKI_AUTH_ROOT_IDS":       " 111 , 222,333 ",
			"MADOUMAKI_APP_ROLES":           "http, bot",
			"MADOUMAKI_NET_TRUSTED_PROXIES": "10.0.0.0/8, 192.168.1.1 ,::1",
		}, func(t *testing.T, c *Config) {
			if !reflect.DeepEqual(c.Auth.RootIDs, []int64{111, 222, 333}) {
				t.Errorf("root_ids = %v", c.Auth.RootIDs)
			}
			if !reflect.DeepEqual(c.App.Roles, []string{"http", "bot"}) {
				t.Errorf("roles = %v", c.App.Roles)
			}
			if !reflect.DeepEqual(c.Net.TrustedProxies, []string{"10.0.0.0/8", "192.168.1.1", "::1"}) {
				t.Errorf("trusted_proxies = %v", c.Net.TrustedProxies)
			}
			if errs := c.Validate(); len(errs) != 0 {
				t.Errorf("unexpected errors %v", errs)
			}
		}},
		{"groups env overrides", map[string]string{
			"MADOUMAKI_GROUPS_LEAVE_NOTICE":            "false",
			"MADOUMAKI_GROUPS_ADMIN_REFRESH":           "90s",
			"MADOUMAKI_GROUPS_ADMIN_SWEEP_INTERVAL":    "15s",
			"MADOUMAKI_GROUPS_ADMIN_SWEEP_CONCURRENCY": "4",
		}, func(t *testing.T, c *Config) {
			g := c.Groups
			if g.LeaveNotice || g.AdminRefresh != 90*time.Second || g.AdminSweepInterval != 15*time.Second || g.AdminSweepConcurrency != 4 {
				t.Errorf("groups env not applied: %+v", g)
			}
			if errs := c.Validate(); len(errs) != 0 {
				t.Errorf("unexpected errors %v", errs)
			}
		}},
		{"bad int64 in list", map[string]string{"MADOUMAKI_AUTH_ROOT_IDS": "111,abc"}, func(t *testing.T, c *Config) {
			errs := c.Validate()
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), "MADOUMAKI_AUTH_ROOT_IDS") {
				t.Errorf("errs = %v", errs)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			c, err := Load(writeTOML(t, validTOML))
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, c)
		})
	}
}

func TestGroupsFromTOML(t *testing.T) {
	clearEnv(t)
	c, err := Load(writeTOML(t, validTOML+`
[groups]
leave_notice = false
admin_refresh = "2m30s"
admin_sweep_interval = "20s"
admin_sweep_concurrency = 3
default_locale = "zh-CN"
`))
	if err != nil {
		t.Fatal(err)
	}
	want := Groups{AdminRefresh: 150 * time.Second, AdminSweepInterval: 20 * time.Second, AdminSweepConcurrency: 3, DefaultLocale: "zh-CN"}
	if c.Groups != want {
		t.Errorf("groups = %+v, want %+v", c.Groups, want)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Errorf("unexpected errors %v", errs)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		toml   string
		env    map[string]string
		wantN  int
		expect []string
	}{
		{"missing root_ids", strings.Replace(validTOML, "root_ids = [111]", "", 1), nil, 1,
			[]string{"auth.root_ids", "MADOUMAKI_AUTH_ROOT_IDS", "at least one Telegram user ID"}},
		{"all required missing at once", "", nil, 6,
			[]string{"app.public_url", "telegram.token", "auth.root_ids", "valkey.url", "secrets.key", "images.dir"}},
		{"invalid cidr", validTOML, map[string]string{"MADOUMAKI_NET_TRUSTED_PROXIES": "10.0.0.0/33,nope"}, 2,
			[]string{"net.trusted_proxies (MADOUMAKI_NET_TRUSTED_PROXIES)", "10.0.0.0/33", "nope"}},
		{"postgres without dsn", validTOML, map[string]string{"MADOUMAKI_DATABASE_DRIVER": "postgres"}, 1,
			[]string{"database.dsn (MADOUMAKI_DATABASE_DSN)"}},
		{"groups bounds", validTOML, map[string]string{
			"MADOUMAKI_GROUPS_ADMIN_REFRESH":           "29s",
			"MADOUMAKI_GROUPS_ADMIN_SWEEP_INTERVAL":    "9s",
			"MADOUMAKI_GROUPS_ADMIN_SWEEP_CONCURRENCY": "17",
			"MADOUMAKI_GROUPS_DEFAULT_LOCALE":          "fr",
		}, 4, []string{
			"groups.admin_refresh (MADOUMAKI_GROUPS_ADMIN_REFRESH)", "groups.admin_sweep_interval (MADOUMAKI_GROUPS_ADMIN_SWEEP_INTERVAL)",
			"groups.admin_sweep_concurrency (MADOUMAKI_GROUPS_ADMIN_SWEEP_CONCURRENCY)", "groups.default_locale (MADOUMAKI_GROUPS_DEFAULT_LOCALE)",
		}},
		{"groups concurrency zero", validTOML, map[string]string{"MADOUMAKI_GROUPS_ADMIN_SWEEP_CONCURRENCY": "0"}, 1,
			[]string{"groups.admin_sweep_concurrency", "between 1 and 16"}},
		{"groups unparsable env", validTOML, map[string]string{
			"MADOUMAKI_GROUPS_LEAVE_NOTICE":            "maybe",
			"MADOUMAKI_GROUPS_ADMIN_REFRESH":           "5 minutes",
			"MADOUMAKI_GROUPS_ADMIN_SWEEP_CONCURRENCY": "two",
		}, 3, []string{"MADOUMAKI_GROUPS_LEAVE_NOTICE", "invalid boolean", "MADOUMAKI_GROUPS_ADMIN_REFRESH", "invalid duration",
			"MADOUMAKI_GROUPS_ADMIN_SWEEP_CONCURRENCY", "invalid integer"}},
		{"secrets.key missing with empty root_ids", strings.Replace(strings.Replace(validTOML, "root_ids = [111]", "", 1), "[secrets]", "[x]", 1), nil, 2,
			[]string{"config error: secrets.key (MADOUMAKI_SECRETS_KEY) is required; generate one with: openssl rand -base64 32", "auth.root_ids"}},
		{"secrets.key not base64", noSecretsKeyTOML, map[string]string{"MADOUMAKI_SECRETS_KEY": "not base64!"}, 1,
			[]string{"config error: secrets.key (MADOUMAKI_SECRETS_KEY) is not valid base64"}},
		{"secrets.key 4 bytes", noSecretsKeyTOML, map[string]string{"MADOUMAKI_SECRETS_KEY": "dGVzdA=="}, 1,
			[]string{"config error: secrets.key (MADOUMAKI_SECRETS_KEY) must be base64 of exactly 32 bytes, got 4 bytes"}},
		{"llm.timeout too short", validTOML, map[string]string{"MADOUMAKI_LLM_TIMEOUT": "500ms"}, 1,
			[]string{"config error: llm.timeout (MADOUMAKI_LLM_TIMEOUT) must be between 1s and 10m, got 500ms"}},
		{"llm.timeout too long", validTOML, map[string]string{"MADOUMAKI_LLM_TIMEOUT": "11m"}, 1,
			[]string{"llm.timeout (MADOUMAKI_LLM_TIMEOUT) must be between 1s and 10m"}},
		{"llm.timeout ok", validTOML, map[string]string{"MADOUMAKI_LLM_TIMEOUT": "30s"}, 0, nil},
		{"worker.concurrency zero", validTOML, map[string]string{"MADOUMAKI_WORKER_CONCURRENCY": "0"}, 1,
			[]string{"config error: worker.concurrency (MADOUMAKI_WORKER_CONCURRENCY) must be between 1 and 100, got 0"}},
		{"worker.concurrency 1", validTOML, map[string]string{"MADOUMAKI_WORKER_CONCURRENCY": "1"}, 0, nil},
		{"worker.concurrency 100", validTOML, map[string]string{"MADOUMAKI_WORKER_CONCURRENCY": "100"}, 0, nil},
		{"worker.concurrency 101", validTOML, map[string]string{"MADOUMAKI_WORKER_CONCURRENCY": "101"}, 1,
			[]string{"worker.concurrency (MADOUMAKI_WORKER_CONCURRENCY) must be between 1 and 100, got 101"}},
		{"llm.max_retries -1", validTOML, map[string]string{"MADOUMAKI_LLM_MAX_RETRIES": "-1"}, 1,
			[]string{"llm.max_retries (MADOUMAKI_LLM_MAX_RETRIES) must be between 0 and 5, got -1"}},
		{"llm.max_retries 6", validTOML, map[string]string{"MADOUMAKI_LLM_MAX_RETRIES": "6"}, 1,
			[]string{"llm.max_retries (MADOUMAKI_LLM_MAX_RETRIES)"}},
		{"llm.max_retries bounds ok", validTOML, map[string]string{"MADOUMAKI_LLM_MAX_RETRIES": "0"}, 0, nil},
		{"llm.max_retries 5 ok", validTOML, map[string]string{"MADOUMAKI_LLM_MAX_RETRIES": "5"}, 0, nil},
		{"llm.retry_backoff 99ms", validTOML, map[string]string{"MADOUMAKI_LLM_RETRY_BACKOFF": "99ms"}, 1,
			[]string{"llm.retry_backoff (MADOUMAKI_LLM_RETRY_BACKOFF) must be between 100ms and 30s, got 99ms"}},
		{"llm.retry_backoff 31s", validTOML, map[string]string{"MADOUMAKI_LLM_RETRY_BACKOFF": "31s"}, 1,
			[]string{"llm.retry_backoff (MADOUMAKI_LLM_RETRY_BACKOFF)"}},
		{"llm.retry_backoff 100ms ok", validTOML, map[string]string{"MADOUMAKI_LLM_RETRY_BACKOFF": "100ms"}, 0, nil},
		{"llm.retry_backoff 30s ok", validTOML, map[string]string{"MADOUMAKI_LLM_RETRY_BACKOFF": "30s"}, 0, nil},
		{"queue.max_wait 59s", validTOML, map[string]string{"MADOUMAKI_QUEUE_MAX_WAIT": "59s"}, 1,
			[]string{"queue.max_wait (MADOUMAKI_QUEUE_MAX_WAIT) must be between 1m and 55m, got 59s"}},
		{"queue.max_wait 56m", validTOML, map[string]string{"MADOUMAKI_QUEUE_MAX_WAIT": "56m"}, 1,
			[]string{"queue.max_wait (MADOUMAKI_QUEUE_MAX_WAIT)"}},
		{"queue.max_wait 1m ok", validTOML, map[string]string{"MADOUMAKI_QUEUE_MAX_WAIT": "1m"}, 0, nil},
		{"queue.max_wait 55m ok", validTOML, map[string]string{"MADOUMAKI_QUEUE_MAX_WAIT": "55m"}, 0, nil},
		{"quota.timezone empty", validTOML + "[quota]\ntimezone = \"\"\n", nil, 1,
			[]string{"quota.timezone (MADOUMAKI_QUOTA_TIMEZONE)"}},
		{"quota.timezone Local", validTOML, map[string]string{"MADOUMAKI_QUOTA_TIMEZONE": "Local"}, 1,
			[]string{"quota.timezone (MADOUMAKI_QUOTA_TIMEZONE)", "Local"}},
		{"quota.timezone unknown", validTOML, map[string]string{"MADOUMAKI_QUOTA_TIMEZONE": "Nope/Zone"}, 1,
			[]string{"quota.timezone (MADOUMAKI_QUOTA_TIMEZONE)", "Nope/Zone"}},
		{"groups.retention_after_left 0 ok", validTOML, map[string]string{"MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT": "0"}, 0, nil},
		{"groups.retention_after_left 1h ok", validTOML, map[string]string{"MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT": "1h"}, 0, nil},
		{"groups.retention_after_left 59m", validTOML, map[string]string{"MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT": "59m"}, 1,
			[]string{"groups.retention_after_left (MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT)", "59m"}},
		{"groups.retention_after_left -1h", validTOML, map[string]string{"MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT": "-1h"}, 1,
			[]string{"groups.retention_after_left (MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT)"}},
		{"bad role and url", validTOML, map[string]string{"MADOUMAKI_APP_ROLES": "http,admin", "MADOUMAKI_APP_PUBLIC_URL": "not a url"}, 2,
			[]string{"app.roles", "admin", "app.public_url"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			c, err := Load(writeTOML(t, tt.toml))
			if err != nil {
				t.Fatal(err)
			}
			errs := c.Validate()
			if len(errs) != tt.wantN {
				t.Fatalf("got %d errors, want %d: %v", len(errs), tt.wantN, errs)
			}
			var all strings.Builder
			for _, e := range errs {
				if !strings.HasPrefix(e.Error(), "config error: ") {
					t.Errorf("bad format: %q", e)
				}
				all.WriteString(e.Error() + "\n")
			}
			for _, s := range tt.expect {
				if !strings.Contains(all.String(), s) {
					t.Errorf("errors missing %q:\n%s", s, all.String())
				}
			}
			for _, v := range tt.env {
				if strings.Contains(tt.name, "secrets.key") && strings.Contains(all.String(), v) {
					t.Errorf("errors leak secrets.key value %q:\n%s", v, all.String())
				}
			}
		})
	}
}

func TestSecretsKeyPrecedence(t *testing.T) {
	const fileKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	const envKey = "HyAhIiMkJSYnKCkqKywtLi8wMTIzNDU2Nzg5Ojs8PT4="
	for _, tc := range []struct {
		name, toml, want string
	}{
		{"file wins over env", validTOML, fileKey},
		{"env used when file has none", noSecretsKeyTOML, envKey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("MADOUMAKI_SECRETS_KEY", envKey)
			c, err := Load(writeTOML(t, tc.toml))
			if err != nil {
				t.Fatal(err)
			}
			if c.Secrets.Key != tc.want {
				t.Errorf("secrets.key = %q, want %q", c.Secrets.Key, tc.want)
			}
			if errs := c.Validate(); len(errs) != 0 {
				t.Errorf("unexpected errors %v", errs)
			}
		})
	}
}

func TestValidateDatabase(t *testing.T) {
	c := Default()
	c.Database.DSN = DefaultSQLiteDSN
	if err := ValidateDatabase(c); err != nil {
		t.Errorf("telegram and valkey unset: %v", err)
	}
	c.Database.Driver = "postgres"
	c.Database.DSN = ""
	if err := ValidateDatabase(c); err == nil || !strings.Contains(err.Error(), "database.dsn (MADOUMAKI_DATABASE_DSN)") {
		t.Errorf("postgres without dsn: %v", err)
	}
	c.Database.Driver = "mysql"
	if err := ValidateDatabase(c); err == nil || !strings.Contains(err.Error(), "database.driver (MADOUMAKI_DATABASE_DRIVER)") {
		t.Errorf("bad driver: %v", err)
	}
}

func TestWorkerConcurrency(t *testing.T) {
	clearEnv(t)
	c, err := Load(writeTOML(t, validTOML+"[worker]\nconcurrency = 7\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Worker.Concurrency != 7 {
		t.Fatalf("toml concurrency = %d, want 7", c.Worker.Concurrency)
	}
	t.Setenv("MADOUMAKI_WORKER_CONCURRENCY", "42")
	c, err = Load(writeTOML(t, validTOML+"[worker]\nconcurrency = 7\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Worker.Concurrency != 42 {
		t.Fatalf("env concurrency = %d, want 42", c.Worker.Concurrency)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestImagesDir(t *testing.T) {
	clearEnv(t)
	t.Setenv("MADOUMAKI_IMAGES_DIR", "/srv/img")
	cfg, err := Load(writeTOML(t, validTOML))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Images.Dir != "/srv/img" {
		t.Errorf("images.dir = %q, want /srv/img", cfg.Images.Dir)
	}

	clearEnv(t)
	cfg, err = Load(filepath.Join("..", "..", "config.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Images.Dir != "data/images" {
		t.Errorf("example images.dir = %q, want data/images", cfg.Images.Dir)
	}
	if cfg.Telegram.BotFatherID != 93372553 {
		t.Errorf("example telegram.botfather_id = %d, want 93372553", cfg.Telegram.BotFatherID)
	}

	noImages := strings.Replace(validTOML, "[images]\ndir = \"/srv/images\"\n", "", 1)
	for name, body := range map[string]string{"missing": noImages, "empty": noImages + "[images]\ndir = \"\"\n"} {
		clearEnv(t)
		cfg, err = Load(writeTOML(t, body))
		if err != nil {
			t.Fatal(err)
		}
		errs := cfg.Validate()
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), "images.dir (MADOUMAKI_IMAGES_DIR)") {
			t.Errorf("%s images.dir: %v", name, errs)
		}
	}
}

func TestMS7Settings(t *testing.T) {
	clearEnv(t)
	t.Setenv("MADOUMAKI_LLM_MAX_RETRIES", "4")
	t.Setenv("MADOUMAKI_LLM_RETRY_BACKOFF", "250ms")
	t.Setenv("MADOUMAKI_QUEUE_MAX_WAIT", "3m")
	t.Setenv("MADOUMAKI_QUOTA_TIMEZONE", "Asia/Shanghai")
	c, err := Load(writeTOML(t, validTOML))
	if err != nil {
		t.Fatal(err)
	}
	if c.LLM.MaxRetries != 4 || c.LLM.RetryBackoff != 250*time.Millisecond || c.Queue.MaxWait != 3*time.Minute || c.Quota.Timezone != "Asia/Shanghai" {
		t.Fatalf("env not applied: llm=%+v queue=%+v quota=%+v", c.LLM, c.Queue, c.Quota)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if loc := c.Quota.Location(); loc == nil || loc.String() != "Asia/Shanghai" {
		t.Errorf("quota location = %v, want Asia/Shanghai", loc)
	}
}

func TestRetentionAfterLeft(t *testing.T) {
	clearEnv(t)
	c, err := Load(writeTOML(t, validTOML+"[groups]\nretention_after_left = \"2h\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Groups.RetentionAfterLeft != 2*time.Hour {
		t.Errorf("toml retention_after_left = %v", c.Groups.RetentionAfterLeft)
	}
	t.Setenv("MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT", "72h")
	c, err = Load(writeTOML(t, validTOML))
	if err != nil {
		t.Fatal(err)
	}
	if c.Groups.RetentionAfterLeft != 72*time.Hour {
		t.Errorf("env retention_after_left = %v", c.Groups.RetentionAfterLeft)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Errorf("unexpected errors %v", errs)
	}
}

func TestExampleQuota(t *testing.T) {
	clearEnv(t)
	c, err := Load(filepath.Join("..", "..", "config.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.LLM.MaxRetries != 2 || c.LLM.RetryBackoff != time.Second || c.Queue.MaxWait != 10*time.Minute || c.Quota.Timezone != "UTC" {
		t.Errorf("example: llm=%+v queue=%+v quota=%+v", c.LLM, c.Queue, c.Quota)
	}
	if c.Telegram.BotFatherID != 93372553 {
		t.Errorf("example telegram.botfather_id = %d", c.Telegram.BotFatherID)
	}
}

func TestBotFatherID(t *testing.T) {
	clearEnv(t)
	c, err := Load(writeTOML(t, validTOML))
	if err != nil {
		t.Fatal(err)
	}
	if c.Telegram.BotFatherID != 93372553 {
		t.Errorf("default botfather_id = %d", c.Telegram.BotFatherID)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Errorf("unexpected errors %v", errs)
	}

	t.Setenv("MADOUMAKI_TELEGRAM_BOTFATHER_ID", "777")
	c, err = Load(writeTOML(t, strings.Replace(validTOML, "[telegram]\n", "[telegram]\nbotfather_id = 555\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Telegram.BotFatherID != 777 {
		t.Errorf("env botfather_id = %d, want 777", c.Telegram.BotFatherID)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Errorf("unexpected errors %v", errs)
	}

	t.Setenv("MADOUMAKI_TELEGRAM_BOTFATHER_ID", "x")
	c, err = Load(writeTOML(t, validTOML))
	if err != nil {
		t.Fatal(err)
	}
	if errs := c.Validate(); len(errs) == 0 || !strings.Contains(errs[0].Error(), "MADOUMAKI_TELEGRAM_BOTFATHER_ID") {
		t.Errorf("bad env botfather_id: %v", errs)
	}

	for _, v := range []string{"0", "-5"} {
		t.Setenv("MADOUMAKI_TELEGRAM_BOTFATHER_ID", v)
		c, err = Load(writeTOML(t, validTOML))
		if err != nil {
			t.Fatal(err)
		}
		errs := c.Validate()
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), "telegram.botfather_id") {
			t.Errorf("botfather_id %s: %v", v, errs)
		}
	}
}

func TestExports(t *testing.T) {
	clearEnv(t)
	cfg, err := Load(writeTOML(t, validTOML))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Exports.TempDir != "data/exports-tmp" || cfg.Exports.Backend != "" {
		t.Errorf("exports defaults = %+v", cfg.Exports)
	}
	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("empty backend: %v", errs)
	}

	clearEnv(t)
	cfg, err = Load(writeTOML(t, validTOML+`
[exports]
backend = "nope"
[exports.backends.odd]
type = "ftp"
[exports.backends.s3-main]
type = "s3"
endpoint = "https://s3.example.com"
region = "us-east-1"
[exports.backends.l1]
type = "local"
`))
	if err != nil {
		t.Fatal(err)
	}
	errs := cfg.Validate()
	joined := ""
	var joinedSb541 strings.Builder
	for _, e := range errs {
		joinedSb541.WriteString(e.Error() + "\n")
	}
	joined += joinedSb541.String()
	for _, want := range []string{
		"exports.backend (MADOUMAKI_EXPORTS_BACKEND)",
		"exports.backends.odd.type (MADOUMAKI_EXPORTS_BACKENDS_ODD_TYPE)",
		"exports.backends.s3-main.bucket (MADOUMAKI_EXPORTS_BACKENDS_S3_MAIN_BUCKET)",
		"exports.backends.l1.dir (MADOUMAKI_EXPORTS_BACKENDS_L1_DIR)",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	if len(errs) != 4 {
		t.Errorf("errs = %v", errs)
	}

	clearEnv(t)
	cfg, err = Load(writeTOML(t, validTOML+`
[exports.backends.Bad_ID]
type = "local"
dir = "x"
`))
	if err != nil {
		t.Fatal(err)
	}
	if errs := cfg.Validate(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "exports.backends.Bad_ID") {
		t.Errorf("bad id: %v", errs)
	}

	clearEnv(t)
	t.Setenv("MADOUMAKI_EXPORTS_BACKENDS_S3_MAIN_SECRET_ACCESS_KEY", "topsecret")
	t.Setenv("MADOUMAKI_EXPORTS_BACKENDS_GHOST_TYPE", "local")
	t.Setenv("MADOUMAKI_EXPORTS_BACKENDS_GHOST_DIR", "/g")
	t.Setenv("MADOUMAKI_EXPORTS_BACKEND", "s3-main")
	t.Setenv("MADOUMAKI_EXPORTS_TEMP_DIR", "/t")
	cfg, err = Load(writeTOML(t, validTOML+`
[exports.backends.s3-main]
type = "s3"
endpoint = "https://s3.example.com"
region = "us-east-1"
bucket = "b"
secret_access_key = "fromfile"
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Exports.Backends["s3-main"].SecretAccessKey; got != "topsecret" {
		t.Errorf("secret = %q", got)
	}
	if _, ok := cfg.Exports.Backends["ghost"]; ok || len(cfg.Exports.Backends) != 1 {
		t.Errorf("env created backend: %+v", cfg.Exports.Backends)
	}
	if cfg.Exports.Backend != "s3-main" || cfg.Exports.TempDir != "/t" {
		t.Errorf("exports env = %+v", cfg.Exports)
	}
	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("errs = %v", errs)
	}

	clearEnv(t)
	cfg, err = Load(writeTOML(t, validTOML+`
[exports.backends.x]
type = "s3"
endpoint = "https://s3.example.com"
region = "r"
bucket = "b"
secret_access_key = "hush-hush"
[exports.backends.x-public]
type = "s3"
endpoint = "notaurl"
region = "r"
bucket = "b"
`))
	if err != nil {
		t.Fatal(err)
	}
	errs = cfg.Validate()
	joined = ""
	var joinedSb620 strings.Builder
	for _, e := range errs {
		joinedSb620.WriteString(e.Error() + "\n")
	}
	joined += joinedSb620.String()
	if !strings.Contains(joined, "MADOUMAKI_EXPORTS_BACKENDS_X_PUBLIC_ENDPOINT") || !strings.Contains(joined, "exports.backends.x-public.endpoint") || len(errs) != 2 {
		t.Errorf("collision: %v", errs)
	}
	if strings.Contains(joined, "hush-hush") {
		t.Errorf("secret leaked: %s", joined)
	}
}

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
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "RULEGRAM_") {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
}

func writeTOML(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "rulegram.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const validTOML = `
[app]
public_url = "https://rulegram.example.com"
[telegram]
token = "123:abc"
[auth]
root_ids = [111]
[valkey]
url = "redis://valkey:6379/0"
`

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
		{"database.driver", cfg.Database.Driver, "sqlite"},
		{"database.dsn", cfg.Database.DSN, "/data/rulegram.db"},
		{"log.level", cfg.Log.Level, "info"},
		{"net.trusted_proxies", len(cfg.Net.TrustedProxies), 0},
		{"groups.leave_notice", cfg.Groups.LeaveNotice, true},
		{"groups.admin_refresh", cfg.Groups.AdminRefresh, 5 * time.Minute},
		{"groups.admin_sweep_interval", cfg.Groups.AdminSweepInterval, time.Minute},
		{"groups.admin_sweep_concurrency", cfg.Groups.AdminSweepConcurrency, 2},
		{"groups.default_locale", cfg.Groups.DefaultLocale, "en"},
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
			if c.App.PublicURL != "https://rulegram.example.com" || c.Telegram.Token != "123:abc" ||
				!reflect.DeepEqual(c.Auth.RootIDs, []int64{111}) || c.Valkey.URL != "redis://valkey:6379/0" {
				t.Errorf("unexpected config %+v", c)
			}
			if errs := c.Validate(); len(errs) != 0 {
				t.Errorf("unexpected errors %v", errs)
			}
		}},
		{"env overrides toml", map[string]string{
			"RULEGRAM_TELEGRAM_TOKEN":  "999:zzz",
			"RULEGRAM_DATABASE_DRIVER": "postgres",
			"RULEGRAM_DATABASE_DSN":    "postgres://x",
		}, func(t *testing.T, c *Config) {
			if c.Telegram.Token != "999:zzz" || c.Database.Driver != "postgres" || c.Database.DSN != "postgres://x" {
				t.Errorf("env not applied: %+v", c)
			}
		}},
		{"list parsing", map[string]string{
			"RULEGRAM_AUTH_ROOT_IDS":       " 111 , 222,333 ",
			"RULEGRAM_APP_ROLES":           "http, bot",
			"RULEGRAM_NET_TRUSTED_PROXIES": "10.0.0.0/8, 192.168.1.1 ,::1",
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
			"RULEGRAM_GROUPS_LEAVE_NOTICE":            "false",
			"RULEGRAM_GROUPS_ADMIN_REFRESH":           "90s",
			"RULEGRAM_GROUPS_ADMIN_SWEEP_INTERVAL":    "15s",
			"RULEGRAM_GROUPS_ADMIN_SWEEP_CONCURRENCY": "4",
		}, func(t *testing.T, c *Config) {
			g := c.Groups
			if g.LeaveNotice || g.AdminRefresh != 90*time.Second || g.AdminSweepInterval != 15*time.Second || g.AdminSweepConcurrency != 4 {
				t.Errorf("groups env not applied: %+v", g)
			}
			if errs := c.Validate(); len(errs) != 0 {
				t.Errorf("unexpected errors %v", errs)
			}
		}},
		{"bad int64 in list", map[string]string{"RULEGRAM_AUTH_ROOT_IDS": "111,abc"}, func(t *testing.T, c *Config) {
			errs := c.Validate()
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), "RULEGRAM_AUTH_ROOT_IDS") {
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
			[]string{"auth.root_ids", "RULEGRAM_AUTH_ROOT_IDS", "at least one Telegram user ID"}},
		{"all required missing at once", "", nil, 4,
			[]string{"app.public_url", "telegram.token", "auth.root_ids", "valkey.url"}},
		{"invalid cidr", validTOML, map[string]string{"RULEGRAM_NET_TRUSTED_PROXIES": "10.0.0.0/33,nope"}, 2,
			[]string{"net.trusted_proxies (RULEGRAM_NET_TRUSTED_PROXIES)", "10.0.0.0/33", "nope"}},
		{"postgres without dsn", validTOML, map[string]string{"RULEGRAM_DATABASE_DRIVER": "postgres"}, 1,
			[]string{"database.dsn (RULEGRAM_DATABASE_DSN)"}},
		{"groups bounds", validTOML, map[string]string{
			"RULEGRAM_GROUPS_ADMIN_REFRESH":           "29s",
			"RULEGRAM_GROUPS_ADMIN_SWEEP_INTERVAL":    "9s",
			"RULEGRAM_GROUPS_ADMIN_SWEEP_CONCURRENCY": "17",
			"RULEGRAM_GROUPS_DEFAULT_LOCALE":          "fr",
		}, 4, []string{
			"groups.admin_refresh (RULEGRAM_GROUPS_ADMIN_REFRESH)", "groups.admin_sweep_interval (RULEGRAM_GROUPS_ADMIN_SWEEP_INTERVAL)",
			"groups.admin_sweep_concurrency (RULEGRAM_GROUPS_ADMIN_SWEEP_CONCURRENCY)", "groups.default_locale (RULEGRAM_GROUPS_DEFAULT_LOCALE)",
		}},
		{"groups concurrency zero", validTOML, map[string]string{"RULEGRAM_GROUPS_ADMIN_SWEEP_CONCURRENCY": "0"}, 1,
			[]string{"groups.admin_sweep_concurrency", "between 1 and 16"}},
		{"groups unparsable env", validTOML, map[string]string{
			"RULEGRAM_GROUPS_LEAVE_NOTICE":            "maybe",
			"RULEGRAM_GROUPS_ADMIN_REFRESH":           "5 minutes",
			"RULEGRAM_GROUPS_ADMIN_SWEEP_CONCURRENCY": "two",
		}, 3, []string{"RULEGRAM_GROUPS_LEAVE_NOTICE", "invalid boolean", "RULEGRAM_GROUPS_ADMIN_REFRESH", "invalid duration",
			"RULEGRAM_GROUPS_ADMIN_SWEEP_CONCURRENCY", "invalid integer"}},
		{"bad role and url", validTOML, map[string]string{"RULEGRAM_APP_ROLES": "http,admin", "RULEGRAM_APP_PUBLIC_URL": "not a url"}, 2,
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
		})
	}
}

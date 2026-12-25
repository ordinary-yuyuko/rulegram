package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/madousho-ai/madoumaki/internal/secrets"
)

func (c *Config) Validate() []error {
	errs := append([]error(nil), c.envErrs...)
	fail := func(section, key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("config error: %s.%s (%s) %s", section, key, envName(section, key), fmt.Sprintf(format, args...)))
	}
	checkURL := func(section, key, v string, required bool) {
		if v == "" {
			if required {
				fail(section, key, "is required")
			}
			return
		}
		u, err := url.Parse(v)
		if err != nil || u.Scheme == "" || u.Host == "" {
			fail(section, key, "must be an absolute URL, got %q", v)
		}
	}

	checkURL("app", "public_url", c.App.PublicURL, true)
	checkURL("telegram", "api_endpoint", c.Telegram.APIEndpoint, false)
	checkURL("valkey", "url", c.Valkey.URL, true)

	for _, r := range c.App.Roles {
		if r != "http" && r != "bot" && r != "worker" {
			fail("app", "roles", "unknown role %q, must be a subset of http,bot,worker", r)
		}
	}
	if c.Telegram.BotFatherID <= 0 {
		fail("telegram", "botfather_id", "must be a positive Telegram user ID, got %d", c.Telegram.BotFatherID)
	}
	if c.Telegram.Token == "" {
		fail("telegram", "token", "is required")
	}
	if len(c.Auth.RootIDs) == 0 {
		fail("auth", "root_ids", "must contain at least one Telegram user ID")
	}
	if err := ValidateDatabase(c); err != nil {
		errs = append(errs, err)
	}
	if c.Secrets.Key == "" {
		fail("secrets", "key", "is required; generate one with: openssl rand -base64 32")
	} else if _, err := secrets.ParseKey(c.Secrets.Key); err != nil {
		var le *secrets.KeyLengthError
		if errors.As(err, &le) {
			fail("secrets", "key", "must be base64 of exactly 32 bytes, got %d bytes", le.Got)
		} else {
			fail("secrets", "key", "is not valid base64")
		}
	}
	if t := c.LLM.Timeout; t < time.Second || t > 10*time.Minute {
		fail("llm", "timeout", "must be between 1s and 10m, got %s", t)
	}
	if n := c.LLM.MaxRetries; n < 0 || n > 5 {
		fail("llm", "max_retries", "must be between 0 and 5, got %d", n)
	}
	if d := c.LLM.RetryBackoff; d < 100*time.Millisecond || d > 30*time.Second {
		fail("llm", "retry_backoff", "must be between 100ms and 30s, got %s", d)
	}
	if d := c.Queue.MaxWait; d < time.Minute || d > 55*time.Minute {
		fail("queue", "max_wait", "must be between 1m and 55m, got %s", d)
	}
	c.Quota.loc = nil
	switch tz := c.Quota.Timezone; tz {
	case "", "Local":
		fail("quota", "timezone", "must be an IANA time zone name such as UTC or Asia/Shanghai, got %q", tz)
	default:
		if loc, err := time.LoadLocation(tz); err != nil {
			fail("quota", "timezone", "unknown time zone %q", tz)
		} else {
			c.Quota.loc = loc
		}
	}
	if n := c.Worker.Concurrency; n < 1 || n > 100 {
		fail("worker", "concurrency", "must be between 1 and 100, got %d", n)
	}
	if c.Images.Dir == "" {
		fail("images", "dir", "is required")
	}
	for _, p := range c.Net.TrustedProxies {
		if _, err := ParsePrefix(p); err != nil {
			fail("net", "trusted_proxies", "invalid CIDR or IP %q", p)
		}
	}
	switch c.Log.Level {
	case "trace", "debug", "info", "warn", "error":
	default:
		fail("log", "level", "must be one of trace, debug, info, warn, error, got %q", c.Log.Level)
	}
	if c.Groups.AdminRefresh < 30*time.Second {
		fail("groups", "admin_refresh", "must be at least 30s, got %s", c.Groups.AdminRefresh)
	}
	if c.Groups.AdminSweepInterval < 10*time.Second {
		fail("groups", "admin_sweep_interval", "must be at least 10s, got %s", c.Groups.AdminSweepInterval)
	}
	if n := c.Groups.AdminSweepConcurrency; n < 1 || n > 16 {
		fail("groups", "admin_sweep_concurrency", "must be between 1 and 16, got %d", n)
	}
	if d := c.Groups.RetentionAfterLeft; d != 0 && d < time.Hour {
		fail("groups", "retention_after_left", "must be 0 or at least 1h, got %s", d)
	}
	switch c.Groups.DefaultLocale {
	case "zh-CN", "en":
	default:
		fail("groups", "default_locale", "must be zh-CN or en, got %q", c.Groups.DefaultLocale)
	}
	errs = append(errs, c.validateExports()...)
	return errs
}

var backendIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

func (c *Config) validateExports() []error {
	var errs []error
	fail := func(id, key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("config error: exports.backends.%s.%s (%s) %s", id, key, backendEnvName(id, key), fmt.Sprintf(format, args...)))
	}
	if c.Exports.Backend != "" {
		if _, ok := c.Exports.Backends[c.Exports.Backend]; !ok {
			errs = append(errs, fmt.Errorf("config error: exports.backend (%s) refers to undefined backend %q", envName("exports", "backend"), c.Exports.Backend))
		}
	}
	if c.Exports.TempDir == "" {
		errs = append(errs, fmt.Errorf("config error: exports.temp_dir (%s) is required", envName("exports", "temp_dir")))
	}
	ids := make([]string, 0, len(c.Exports.Backends))
	for id := range c.Exports.Backends {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	envOwner := map[string]string{}
	for _, id := range ids {
		if !backendIDPattern.MatchString(id) {
			errs = append(errs, fmt.Errorf("config error: exports.backends.%s invalid backend ID, must be 1-32 characters of a-z, 0-9 and -", id))
			continue
		}
		b := c.Exports.Backends[id]
		bt := reflect.TypeOf(b)
		for i := 0; i < bt.NumField(); i++ {
			key := bt.Field(i).Tag.Get("toml")
			env := backendEnvName(id, key)
			if other, ok := envOwner[env]; ok {
				errs = append(errs, fmt.Errorf("config error: exports.backends.%s.%s (%s) environment variable name collides with exports.backends.%s", id, key, env, other))
				continue
			}
			envOwner[env] = id + "." + key
		}
		checkURL := func(key, v string, required bool) {
			if v == "" {
				if required {
					fail(id, key, "is required")
				}
				return
			}
			u, err := url.Parse(v)
			if err != nil || u.Scheme == "" || u.Host == "" {
				fail(id, key, "must be an absolute URL, got %q", v)
			}
		}
		switch b.Type {
		case "local":
			if b.Dir == "" {
				fail(id, "dir", "is required")
			}
		case "s3":
			checkURL("endpoint", b.Endpoint, true)
			checkURL("public_endpoint", b.PublicEndpoint, false)
			if b.Region == "" {
				fail(id, "region", "is required")
			}
			if b.Bucket == "" {
				fail(id, "bucket", "is required")
			}
		default:
			fail(id, "type", "must be local or s3, got %q", b.Type)
		}
	}
	return errs
}

func ValidateDatabase(c *Config) error {
	fail := func(key, format string, args ...any) error {
		return fmt.Errorf("config error: database.%s (%s) %s", key, envName("database", key), fmt.Sprintf(format, args...))
	}
	switch c.Database.Driver {
	case "sqlite":
	case "postgres":
		if c.Database.DSN == "" {
			return fail("dsn", "is required when database.driver is postgres")
		}
	default:
		return fail("driver", "must be sqlite or postgres, got %q", c.Database.Driver)
	}
	return nil
}

func ParsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"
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
	if c.Telegram.Token == "" {
		fail("telegram", "token", "is required")
	}
	if len(c.Auth.RootIDs) == 0 {
		fail("auth", "root_ids", "must contain at least one Telegram user ID")
	}
	switch c.Database.Driver {
	case "sqlite":
	case "postgres":
		if c.Database.DSN == "" {
			fail("database", "dsn", "is required when database.driver is postgres")
		}
	default:
		fail("database", "driver", "must be sqlite or postgres, got %q", c.Database.Driver)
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
	switch c.Groups.DefaultLocale {
	case "zh-CN", "en":
	default:
		fail("groups", "default_locale", "must be zh-CN or en, got %q", c.Groups.DefaultLocale)
	}
	return errs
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

//go:build integration

package app_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

type pfKindJSON struct {
	Kind           string `json:"kind"`
	TTLSeconds     int    `json:"ttl_seconds"`
	DefaultSeconds int    `json:"default_seconds"`
	MaxSeconds     int    `json:"max_seconds"`
}

type pfEnv struct {
	*plEnv

	clk *testClock
	n   int
}

func (e *pfEnv) setTTL(t *testing.T, seconds int) []pfKindJSON {
	t.Helper()
	r := e.call(t, e.root, http.MethodPut, "/api/root/profile-cache", map[string]any{"kinds": []any{map[string]any{"kind": "sender", "ttl_seconds": seconds}}})
	r.want(t, "setProfileCache", http.StatusOK)
	var out struct {
		Kinds []pfKindJSON `json:"kinds"`
	}
	mustJSON(t, r.body, &out)
	return out.Kinds
}

func (e *pfEnv) say(t *testing.T, user int64) (source string, fetches int) {
	t.Helper()
	before := len(e.TG.Calls("getChat", user))
	e.n++
	e.push(models.Message{From: plFrom(user, "U"), Text: "hello"})
	d := e.latest(t, e.n)
	if len(d.Trace.Profiles) != 1 || d.Trace.Profiles[0].Kind != "sender" {
		t.Fatalf("profiles: %+v", d.Trace.Profiles)
	}
	return d.Trace.Profiles[0].Source, len(e.TG.Calls("getChat", user)) - before
}

func (e *pfEnv) wantSay(t *testing.T, what string, user int64, source string, fetches int) {
	t.Helper()
	s, f := e.say(t, user)
	if s != source || f != fetches {
		t.Fatalf("%s: source %q fetches %d, want %q %d", what, s, f, source, fetches)
	}
}

func TestProfileCache(t *testing.T) {
	clk := newTestClock()
	pe := plStart(t, -1008301, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneProfiles = func(p *profiles.Options) { p.Clock = clk.Now }
	})
	e := &pfEnv{plEnv: pe, clk: clk}
	e.only(t, e.jevChain("pf", plSource(false, true, true)))
	for u := int64(501); u <= 505; u++ {
		e.TG.SetUserBio(u, "bio")
	}

	t.Run("默认值", func(t *testing.T) {
		r := e.call(t, e.root, http.MethodGet, "/api/root/profile-cache", nil)
		r.want(t, "getProfileCache", http.StatusOK)
		var out struct {
			Kinds []pfKindJSON `json:"kinds"`
		}
		mustJSON(t, r.body, &out)
		want := []pfKindJSON{
			{Kind: "sender", TTLSeconds: 1800, DefaultSeconds: 1800, MaxSeconds: 3600},
			{Kind: "reference", TTLSeconds: 1800, DefaultSeconds: 1800, MaxSeconds: 3600},
			{Kind: "public_page", TTLSeconds: 172800, DefaultSeconds: 172800, MaxSeconds: 604800},
			{Kind: "personal_channel", TTLSeconds: 43200, DefaultSeconds: 43200, MaxSeconds: 86400},
			{Kind: "sticker_set", TTLSeconds: 86400, DefaultSeconds: 86400, MaxSeconds: 604800},
			{Kind: "custom_emoji", TTLSeconds: 604800, DefaultSeconds: 604800, MaxSeconds: 2592000},
		}
		if !slices.Equal(out.Kinds, want) {
			t.Fatalf("profile cache: %s", r.body)
		}
	})

	t.Run("AS1 SC-009 30 分钟内连发只查一次", func(t *testing.T) {
		const u = int64(501)
		e.wantSay(t, "first", u, "fetched", 1)
		for range 3 {
			e.clk.Advance(9 * time.Minute)
			e.wantSay(t, "within ttl", u, "cache", 0)
		}
		e.clk.Advance(4 * time.Minute)
		e.wantSay(t, "after ttl", u, "fetched", 1)
	})

	t.Run("AS2 查询失败 1 分钟内不再查", func(t *testing.T) {
		const u = int64(502)
		e.TG.FailNext("getChat", u, 1, 500, 0)
		e.wantSay(t, "failed", u, "fetched", 1)
		e.clk.Advance(30 * time.Second)
		e.wantSay(t, "failure cached", u, "cache", 0)
		e.clk.Advance(31 * time.Second)
		e.wantSay(t, "failure expired", u, "fetched", 1)
	})

	t.Run("AS3 缓存时间 0 每次都查", func(t *testing.T) {
		const u = int64(503)
		e.setTTL(t, 0)
		e.wantSay(t, "ttl 0 first", u, "fetched", 1)
		e.wantSay(t, "ttl 0 second", u, "fetched", 1)
	})

	t.Run("AS4 从 1 小时调到 1 分钟后旧缓存当作过期", func(t *testing.T) {
		const u = int64(504)
		if ks := e.setTTL(t, 3600); ks[0].TTLSeconds != 3600 {
			t.Fatalf("kinds %+v", ks)
		}
		e.wantSay(t, "1h first", u, "fetched", 1)
		e.clk.Advance(2 * time.Minute)
		e.wantSay(t, "1h cached", u, "cache", 0)
		e.setTTL(t, 60)
		e.wantSay(t, "shortened", u, "fetched", 1)
	})

	t.Run("AS5 清空后重新查，两个进程立刻一致", func(t *testing.T) {
		const u = int64(505)
		e.setTTL(t, 300)
		e.StartRoles(t, "worker")
		e.wantSay(t, "before clear", u, "fetched", 1)
		e.wantSay(t, "cached", u, "cache", 0)
		e.call(t, e.root, http.MethodPost, "/api/root/profile-cache/clear", map[string]any{"kind": "sender"}).want(t, "clearProfileCache sender", http.StatusNoContent)
		e.wantSay(t, "after clear", u, "fetched", 1)
		for range 4 {
			e.wantSay(t, "after clear cached", u, "cache", 0)
		}
		e.call(t, e.root, http.MethodPost, "/api/root/profile-cache/clear", map[string]any{"kind": nil}).want(t, "clearProfileCache all", http.StatusNoContent)
		e.wantSay(t, "after clear all", u, "fetched", 1)
		for range 4 {
			e.wantSay(t, "after clear all cached", u, "cache", 0)
		}
	})

	t.Run("AS6 超出范围 422", func(t *testing.T) {
		for _, s := range []int{-1, 3601} {
			e.call(t, e.root, http.MethodPut, "/api/root/profile-cache", map[string]any{"kinds": []any{map[string]any{"kind": "sender", "ttl_seconds": s}}}).
				wantReason(t, "out of range", http.StatusUnprocessableEntity, "invalid_input")
		}
		if ks := e.setTTL(t, 3600); ks[0].TTLSeconds != 3600 {
			t.Fatalf("kinds %+v", ks)
		}
	})

	t.Run("US6 AS11 非 Root 调资料缓存接口 404", func(t *testing.T) {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/api/root/profile-cache", nil},
			{http.MethodPut, "/api/root/profile-cache", map[string]any{"kinds": []any{map[string]any{"kind": "sender", "ttl_seconds": 10}}}},
			{http.MethodPost, "/api/root/profile-cache/clear", map[string]any{"kind": nil}},
		} {
			for _, who := range []*http.Client{e.owner, e.admin, e.plain} {
				e.call(t, who, c.method, c.path, c.body).want(t, "non-root "+c.method+" "+c.path, http.StatusNotFound)
			}
		}
	})

	t.Run("隐私模式关着", func(t *testing.T) {
		if s := botStatus(t, e.plEnv); !s.CanRead || s.Username != faketg.BotUsername {
			t.Fatalf("bot status %+v", s)
		}
	})
}

type botStatusJSON struct {
	Username string `json:"username"`
	CanRead  bool   `json:"can_read_all_group_messages"`
}

func botStatus(t *testing.T, e *plEnv) botStatusJSON {
	t.Helper()
	r := e.call(t, e.root, http.MethodGet, "/api/root/bot-status", nil)
	r.want(t, "getBotStatus", http.StatusOK)
	var s botStatusJSON
	mustJSON(t, r.body, &s)
	return s
}

func TestPrivacyModeWarning(t *testing.T) {
	e := plStart(t, -1008302, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneTG = func(s *faketg.Server) { s.SetPrivacyMode(true) }
	})
	if s := botStatus(t, e); s.CanRead || s.Username != faketg.BotUsername {
		t.Fatalf("bot status %+v", s)
	}
	if !strings.Contains(e.log.String(), "privacy mode is on") {
		t.Fatalf("no privacy warning in startup log:\n%s", e.log.String())
	}
	e.call(t, e.owner, http.MethodGet, "/api/root/bot-status", nil).want(t, "non-root bot status", http.StatusNotFound)
}

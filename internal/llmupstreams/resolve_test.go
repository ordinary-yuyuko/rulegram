package llmupstreams

import (
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestResolvePlatform(t *testing.T) {
	key := []byte("ct")
	ok := store.LLMUpstream{Enabled: true, KeyCiphertext: key}
	zeroEx := &store.LLMUpstreamGroupQuota{QuotaLimit: ptr[int64](0)}
	limitedDefault := func(c store.LLMUpstream, n int64) store.LLMUpstream {
		c.QuotaUnit, c.QuotaPeriod, c.QuotaLimit = ptr("calls"), ptr("week"), ptr(n)
		return c
	}
	cases := []struct {
		name    string
		c       store.LLMUpstream
		presets int
		ex      *store.LLMUpstreamGroupQuota
		usable  bool
		reason  string
	}{
		{"disabled, no key, no models", store.LLMUpstream{}, 0, nil, false, ReasonLLMUpstreamDisabled},
		{"disabled with key and models", store.LLMUpstream{KeyCiphertext: key}, 2, nil, false, ReasonLLMUpstreamDisabled},
		{"no key, no models", store.LLMUpstream{Enabled: true}, 0, nil, false, ReasonNoKey},
		{"no key with models", store.LLMUpstream{Enabled: true}, 1, nil, false, ReasonNoKey},
		{"no models", store.LLMUpstream{Enabled: true, KeyCiphertext: key}, 0, nil, false, ReasonNoModels},
		{"usable", store.LLMUpstream{Enabled: true, KeyCiphertext: key}, 1, nil, true, ""},
		{"exception zero", limitedDefault(ok, 500), 1, zeroEx, false, ReasonQuotaZero},
		{"default unlimited, exception zero", ok, 1, zeroEx, false, ReasonQuotaZero},
		{"default zero, no exception", limitedDefault(ok, 0), 1, nil, true, ""},
		{"exception unlimited", limitedDefault(ok, 0), 1, &store.LLMUpstreamGroupQuota{}, true, ""},
		{"exception limited", ok, 1, &store.LLMUpstreamGroupQuota{QuotaUnit: ptr("calls"), QuotaPeriod: ptr("week"), QuotaLimit: ptr[int64](3)}, true, ""},
		{"disabled and exception zero", store.LLMUpstream{KeyCiphertext: key}, 1, zeroEx, false, ReasonLLMUpstreamDisabled},
		{"no key and exception zero", store.LLMUpstream{Enabled: true}, 1, zeroEx, false, ReasonNoKey},
		{"no models and exception zero", ok, 0, zeroEx, false, ReasonNoModels},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, r := ResolvePlatform(tc.c, tc.presets, tc.ex)
			if u != tc.usable || r != tc.reason {
				t.Fatalf("got (%v, %q), want (%v, %q)", u, r, tc.usable, tc.reason)
			}
		})
	}
}

func TestResolveGroup(t *testing.T) {
	off, on := &store.LLMUpstreamTemplate{}, &store.LLMUpstreamTemplate{Enabled: true}
	cases := []struct {
		name          string
		gc            store.GroupLLMUpstream
		custom        bool
		group         int64
		found, usable bool
		reason        string
	}{
		{"other group, template disabled", store.GroupLLMUpstream{GroupID: 2, Template: off}, true, 1, false, false, ""},
		{"other group, template enabled", store.GroupLLMUpstream{GroupID: 2, Template: on}, true, 1, false, false, ""},
		{"template disabled", store.GroupLLMUpstream{GroupID: 1, Template: off}, true, 1, true, false, ReasonTemplateDisabled},
		{"usable", store.GroupLLMUpstream{GroupID: 1, Template: on}, false, 1, true, true, ""},
		{"own base URL, allowed", store.GroupLLMUpstream{GroupID: 1}, true, 1, true, true, ""},
		{"own base URL, switched off", store.GroupLLMUpstream{GroupID: 1}, false, 1, true, false, ReasonCustomBaseURLDisabled},
		{"own base URL, other group", store.GroupLLMUpstream{GroupID: 2}, true, 1, false, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, u, r := ResolveGroup(tc.gc, tc.group, tc.custom)
			if f != tc.found || u != tc.usable || r != tc.reason {
				t.Fatalf("got (%v, %v, %q), want (%v, %v, %q)", f, u, r, tc.found, tc.usable, tc.reason)
			}
		})
	}
}

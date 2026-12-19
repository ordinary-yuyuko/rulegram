package llmupstreams

import (
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestResolvePlatform(t *testing.T) {
	key := []byte("ct")
	cases := []struct {
		name    string
		c       store.Channel
		presets int
		usable  bool
		reason  string
	}{
		{"disabled, no key, no models", store.Channel{}, 0, false, ReasonLLMUpstreamDisabled},
		{"disabled with key and models", store.Channel{KeyCiphertext: key}, 2, false, ReasonLLMUpstreamDisabled},
		{"no key, no models", store.Channel{Enabled: true}, 0, false, ReasonNoKey},
		{"no key with models", store.Channel{Enabled: true}, 1, false, ReasonNoKey},
		{"no models", store.Channel{Enabled: true, KeyCiphertext: key}, 0, false, ReasonNoModels},
		{"usable", store.Channel{Enabled: true, KeyCiphertext: key}, 1, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, r := ResolvePlatform(tc.c, tc.presets)
			if u != tc.usable || r != tc.reason {
				t.Fatalf("got (%v, %q), want (%v, %q)", u, r, tc.usable, tc.reason)
			}
		})
	}
}

func TestResolveGroup(t *testing.T) {
	cases := []struct {
		name          string
		gc            store.GroupChannel
		tmpl          store.ChannelTemplate
		group         int64
		found, usable bool
		reason        string
	}{
		{"other group, template disabled", store.GroupChannel{GroupID: 2}, store.ChannelTemplate{}, 1, false, false, ""},
		{"other group, template enabled", store.GroupChannel{GroupID: 2}, store.ChannelTemplate{Enabled: true}, 1, false, false, ""},
		{"template disabled", store.GroupChannel{GroupID: 1}, store.ChannelTemplate{}, 1, true, false, ReasonTemplateDisabled},
		{"usable", store.GroupChannel{GroupID: 1}, store.ChannelTemplate{Enabled: true}, 1, true, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, u, r := ResolveGroup(tc.gc, tc.tmpl, tc.group)
			if f != tc.found || u != tc.usable || r != tc.reason {
				t.Fatalf("got (%v, %v, %q), want (%v, %v, %q)", f, u, r, tc.found, tc.usable, tc.reason)
			}
		})
	}
}

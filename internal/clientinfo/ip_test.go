package clientinfo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	cases := []struct {
		name    string
		trusted []netip.Prefix
		remote  string
		xff     []string
		want    string
	}{
		{"no trusted proxies ignores forged xff", nil, "203.0.113.5:1234", []string{"1.2.3.4"}, "203.0.113.5"},
		{"untrusted remote ignores xff", trusted, "203.0.113.5:1234", []string{"1.2.3.4"}, "203.0.113.5"},
		{"trusted proxy yields real ip", trusted, "10.0.0.1:80", []string{"198.51.100.7"}, "198.51.100.7"},
		{"multi hop skips trusted from right", trusted, "10.0.0.1:80", []string{"6.6.6.6, 198.51.100.7, 10.0.0.2"}, "198.51.100.7"},
		{"multiple xff headers", trusted, "10.0.0.1:80", []string{"6.6.6.6", "198.51.100.7, 10.0.0.3"}, "198.51.100.7"},
		{"malformed xff falls back", trusted, "10.0.0.1:80", []string{"198.51.100.7, garbage"}, "10.0.0.1"},
		{"missing xff falls back", trusted, "10.0.0.1:80", nil, "10.0.0.1"},
		{"all hops trusted falls back", trusted, "10.0.0.1:80", []string{"10.0.0.5"}, "10.0.0.1"},
		{"ipv4-mapped remote normalized", nil, "[::ffff:203.0.113.5]:1234", nil, "203.0.113.5"},
		{"ipv4-mapped remote matches v4 trust", trusted, "[::ffff:10.0.0.1]:80", []string{"::ffff:198.51.100.7"}, "198.51.100.7"},
		{"ipv6 trusted proxy", trusted, "[fd00::1]:80", []string{"2001:db8::1"}, "2001:db8::1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = c.remote
			for _, v := range c.xff {
				req.Header.Add("X-Forwarded-For", v)
			}
			got := NewResolver(c.trusted).ClientIP(req)
			if got != netip.MustParseAddr(c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestBucket(t *testing.T) {
	cases := map[string]string{
		"203.0.113.5":          "203.0.113.5",
		"::ffff:203.0.113.5":   "203.0.113.5",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64",
	}
	for in, want := range cases {
		if got := Bucket(netip.MustParseAddr(in)); got != want {
			t.Errorf("Bucket(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestContext(t *testing.T) {
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("empty context should have no info")
	}
	info := Info{IP: netip.MustParseAddr("203.0.113.5"), UserAgent: "ua", Browser: "Chrome · Windows"}
	got, ok := FromContext(WithInfo(context.Background(), info))
	if !ok || got != info {
		t.Fatalf("got %+v %v", got, ok)
	}
}

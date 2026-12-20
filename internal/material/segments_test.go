package material

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseReferenceKeys(t *testing.T) {
	for _, tc := range []struct {
		in, key string
		ok      bool
	}{
		{"@X", "username:x", true},
		{"@Some_Bot", "username:some_bot", true},
		{"t.me/x/123", "username:x", true},
		{"https://t.me/Foo", "username:foo", true},
		{"telegram.me/x", "username:x", true},
		{"https://t.me/s/chan", "username:chan", true},
		{"t.me/+abc", "invite:abc", true},
		{"t.me/joinchat/abc", "invite:abc", true},
		{"t.me/c/123/4", "", false},
		{"t.me/addstickers/pack", "", false},
		{"tg://resolve?domain=x", "", false},
		{"telegram.dog/x", "", false},
		{"https://x.t.me", "", false},
		{"t.me/JoinChat/x", "", false},
	} {
		got, ok := ParseReference(tc.in)
		if ok != tc.ok || got.Key != tc.key {
			t.Errorf("ParseReference(%q) = %+v, %v; want %q, %v", tc.in, got, ok, tc.key, tc.ok)
		}
		if ok && got.Text != tc.in {
			t.Errorf("ParseReference(%q).Text = %q", tc.in, got.Text)
		}
	}
}

func legacyValidReference(text string) bool {
	if strings.HasPrefix(text, "@") {
		return referenceUsername.MatchString(strings.TrimPrefix(text, "@"))
	}
	input := text
	if !strings.Contains(input, "://") {
		input = "https://" + input
	}
	u, err := url.Parse(input)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if (host != "t.me" && host != "telegram.me") || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return false
	}
	if strings.HasPrefix(parts[0], "+") || (parts[0] == "joinchat" && len(parts) > 1) {
		return true
	}
	if parts[0] == "s" && len(parts) > 1 {
		parts = parts[1:]
	}
	switch strings.ToLower(parts[0]) {
	case "c", "s", "joinchat", "share", "addstickers", "addemoji", "setlanguage", "proxy", "socks", "login", "iv", "boost", "gift", "invoice", "m":
		return false
	}
	return referenceUsername.MatchString(parts[0])
}

func TestParseReferenceMatchesValidReference(t *testing.T) {
	want := map[string]bool{
		"@a": true, "@1a": false, "@a-b": false, "@" + "a1234567890123456789012345678901": true, "@" + "a12345678901234567890123456789012": false,
		"http://t.me/x": true, "https://t.me/x": true, "ftp://t.me/x": false, "https://u:p@t.me/x": false,
		"https://t.me:443/x": true, "https://t.me:8443/x": false, "https://TELEGRAM.ME/x": true, "https://example.com/x": false,
		"t.me/": false, "t.me": false, "t.me/+": true, "t.me/joinchat": false, "t.me/joinchat/k": true, "t.me/JoinChat/k": false,
		"t.me/s/name": true, "t.me/s": false, "t.me/s/c": false,
		"t.me/c/1": false, "t.me/share/url": false, "t.me/addemoji/x": false, "t.me/setlanguage/x": false, "t.me/proxy?x": false,
		"t.me/socks?x": false, "t.me/login/1": false, "t.me/iv?url": false, "t.me/boost/x": false, "t.me/gift/x": false,
		"t.me/invoice/x": false, "t.me/m/x": false, "t.me/M/x": false, "t.me/name/123": true, "t.me/1name": false,
		"tg://resolve": false, "telegram.dog/x": false, "https://a.t.me/x": false,
	}
	for in, ok := range want {
		_, got := ParseReference(in)
		if got != ok || legacyValidReference(in) != got || validReference(in) != got {
			t.Errorf("%q: ParseReference ok=%v validReference=%v want %v", in, got, legacyValidReference(in), ok)
		}
	}
}

func keys(ts []Target) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.Key)
	}
	return out
}

func TestReferences(t *testing.T) {
	u := "https://t.me/btn"
	dup := "t.me/Alice"
	m := Message{
		Text:     "@alice 看 t.me/+inv 和 @Alice 还有 @bob",
		Entities: []Entity{{Type: "mention", Offset: 0, Length: 6}, {Type: "mention", Offset: 23, Length: 4}},
		Caption:  "配文 https://t.me/cap",
		Buttons:  [][]Button{{{Text: "a", URL: &u}, {Text: "b", URL: &dup}}},
		Reply:    &Message{Text: "@replyonly"},
	}
	snap := msgSnap(m)
	got := References(snap, []string{BlockSender, BlockReply, BlockMessage})
	want := []string{"username:alice", "invite:inv", "username:bob", "username:cap", "username:btn"}
	if !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("References = %v, want %v", keys(got), want)
	}
	if got[0].Text != "@alice" || got[0].Layer != 1 {
		t.Errorf("first = %+v", got[0])
	}
	if r := References(snap, []string{BlockReply, BlockSender}); len(r) != 0 {
		t.Errorf("reply only = %v", keys(r))
	}
}

func TestBioReferences(t *testing.T) {
	got := BioReferences("找我 @x 或者 t.me/+y")
	if want := []string{"username:x", "invite:y"}; !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("BioReferences = %v, want %v", keys(got), want)
	}
}

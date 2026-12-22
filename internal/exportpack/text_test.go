package exportpack

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

func toMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func slice16(s string, off, n int) string {
	u := utf16.Encode([]rune(s))
	if off < 0 || n < 0 || off+n > len(u) {
		return "<out of range>"
	}
	return string(utf16.Decode(u[off : off+n]))
}

func ent(typ, s, sub string) material.Entity {
	i := strings.Index(s, sub)
	if i < 0 {
		panic(sub)
	}
	return material.Entity{Type: typ, Offset: len(utf16.Encode([]rune(s[:i]))), Length: len(utf16.Encode([]rune(sub)))}
}

func textSnapshot(text string, ents []material.Entity, people ...material.Person) records.Trace {
	tr := messageTrace(people[0], text)
	tr.Snapshot.Chat.Username = sp("oldgroup")
	tr.Snapshot.Message.Entities = ents
	for i, p := range people[1:] {
		tr.Snapshot.Message.Entities = append(tr.Snapshot.Message.Entities, material.Entity{Type: "text_mention", Offset: 1000 + i, User: &p})
	}
	return tr
}

func TestReplaceText(t *testing.T) {
	bob := material.Person{ID: 4242, Name: "Bob", Username: sp("bob")}
	x := material.Person{ID: 8, Name: "X", Username: sp("xx")}
	smith := material.Person{ID: 99, Name: "Bob Smith"}
	user1 := material.Person{ID: 55, Name: "user_1"}
	type wantEnt struct {
		typ, text string
	}
	cases := []struct {
		name   string
		opts   []string
		text   string
		ents   func(s string) []material.Entity
		people []material.Person
		want   string
		ents2  []wantEnt
	}{
		{
			name: "emoji, mention, group link, nested", opts: []string{"group", "names"},
			text: "😀 @bob see https://t.me/c/1234567/45 ok",
			ents: func(s string) []material.Entity {
				return []material.Entity{ent("bold", s, "@bob see"), ent("mention", s, "@bob"), ent("url", s, "https://t.me/c/1234567/45")}
			},
			people: []material.Person{bob}, want: "😀 @user_1 see https://t.me/c/1/45 ok",
			ents2: []wantEnt{{"bold", "@user_1 see"}, {"mention", "@user_1"}, {"url", "https://t.me/c/1/45"}},
		},
		{
			name: "links and contacts", opts: []string{"links", "contacts"},
			text: "😀😀 call +123456 or a@b.cc via https://ex.com/p",
			ents: func(s string) []material.Entity {
				return []material.Entity{ent("phone_number", s, "+123456"), ent("email", s, "a@b.cc"), ent("url", s, "https://ex.com/p")}
			},
			people: []material.Person{bob}, want: "😀😀 call phone_1 or email_1 via https://link.invalid/1",
			ents2: []wantEnt{{"phone_number", "phone_1"}, {"email", "email_1"}, {"url", "https://link.invalid/1"}},
		},
		{name: "one-char name kept", opts: []string{"names"}, text: "X said hi to @xx", people: []material.Person{x}, want: "X said hi to @user_1"},
		{name: "username whole word, any case", opts: []string{"names"}, text: "@BOB and @bobby and mail@bob", people: []material.Person{bob}, want: "@user_1 and @bobby and mail@bob"},
		{name: "number whole", opts: []string{"user_ids"}, text: "4242 and 142424 and 42420", people: []material.Person{bob}, want: "1 and 142424 and 42420"},
		{name: "longest first", opts: []string{"names"}, text: "Bob Smith met Bob", people: []material.Person{bob, smith}, want: "user_1 met user_2"},
		{name: "one pass", opts: []string{"names"}, text: "Bob and user_1", people: []material.Person{bob, user1}, want: "user_1 and user_2"},
		{name: "t.me username", opts: []string{"names", "group"}, text: "see t.me/Bob/12 and https://t.me/oldgroup, t.me/bobby", people: []material.Person{bob}, want: "see t.me/user_1/12 and https://t.me/group_1, t.me/bobby"},
		{name: "group title, username and ids", opts: []string{"group"}, text: "Current Group @curgroup -1001234567 t.me/c/1234567/9", people: []material.Person{bob}, want: "group_1 @group_1 1 t.me/c/1/9"},
		{
			name: "mention resolves to snapshot person", opts: []string{"contacts"}, text: "hey @Bob",
			ents:   func(s string) []material.Entity { return []material.Entity{ent("mention", s, "@Bob")} },
			people: []material.Person{bob}, want: "hey @user_1", ents2: []wantEnt{{"mention", "@user_1"}},
		},
		{
			name: "partial overlap dropped", opts: []string{"names"}, text: "Bob says",
			ents: func(s string) []material.Entity {
				return []material.Entity{ent("italic", s, "ob s"), ent("bold", s, "Bob"), ent("code", s, "says")}
			},
			people: []material.Person{bob}, want: "user_1 says", ents2: []wantEnt{{"bold", "user_1"}, {"code", "says"}},
		},
		{name: "nothing checked", opts: []string{}, text: "Bob 4242 @bob", people: []material.Person{bob}, want: "Bob 4242 @bob"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ents []material.Entity
			if c.ents != nil {
				ents = c.ents(c.text)
			}
			l := redactLiner(c.opts...)
			r := l.newRow(textSnapshot(c.text, ents, c.people...), nil)
			got, gotEnts := r.replace(c.text, ents)
			if got != c.want {
				t.Fatalf("text = %q, want %q", got, c.want)
			}
			if c.ents2 == nil {
				return
			}
			if len(gotEnts) != len(c.ents2) {
				t.Fatalf("entities = %v", gotEnts)
			}
			for i, w := range c.ents2 {
				if gotEnts[i].Type != w.typ || slice16(got, gotEnts[i].Offset, gotEnts[i].Length) != w.text {
					t.Errorf("entity %d = %s %q, want %s %q", i, gotEnts[i].Type, slice16(got, gotEnts[i].Offset, gotEnts[i].Length), w.typ, w.text)
				}
			}
		})
	}
}

func TestOneCharNameField(t *testing.T) {
	x := material.Person{ID: 8, Name: "X"}
	m := lineMap(t, redactLiner("names"), messageTrace(x, "X here"))
	msg := m["trace"].(map[string]any)["snapshot"].(map[string]any)["message"].(map[string]any)
	if msg["text"] != "X here" || from(m)["name"] != "user_1" {
		t.Fatalf("text %v, from %v", msg["text"], from(m))
	}
}

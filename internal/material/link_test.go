package material_test

import (
	"reflect"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

func TestMessageLink(t *testing.T) {
	name := "pubgroup"
	cases := []struct {
		chat material.Chat
		want string
	}{
		{material.Chat{ID: -1001234567890, Type: "supergroup", Username: &name}, "https://t.me/pubgroup/42"},
		{material.Chat{ID: -1001234567890, Type: "supergroup"}, "https://t.me/c/1234567890/42"},
		{material.Chat{ID: -555, Type: "group"}, ""},
	}
	for _, c := range cases {
		if got := material.MessageLink(c.chat, 42); got != c.want {
			t.Fatalf("%+v: %q", c.chat, got)
		}
	}
}

func TestEntityLinksMentions(t *testing.T) {
	text := "😀 a.com @bob 点 here a.com @carol t.me/x"
	u := "https://btn.example"
	entities := []material.Entity{
		{Type: "url", Offset: 3, Length: 5},
		{Type: "mention", Offset: 9, Length: 4},
		{Type: "text_link", Offset: 16, Length: 4, URL: "https://hidden.example"},
		{Type: "url", Offset: 21, Length: 5},
		{Type: "text_mention", Offset: 27, Length: 6, User: &material.Person{ID: 1}},
		{Type: "mention", Offset: 27, Length: 6},
	}
	buttons := [][]material.Button{{{Text: "go", URL: &u}, {Text: "cb"}}}
	links := material.EntityLinks(text, entities, buttons)
	if want := []string{"a.com", "https://hidden.example", "a.com", u}; !reflect.DeepEqual(links, want) {
		t.Fatalf("links: %q", links)
	}
	mentions := material.EntityMentions(text, entities)
	if want := []string{"@bob", "@carol"}; !reflect.DeepEqual(mentions, want) {
		t.Fatalf("mentions: %q", mentions)
	}
	if got := material.EntityLinks("plain t.me/x @bob", nil, nil); got == nil || len(got) != 0 {
		t.Fatalf("no entities: %q", got)
	}
	if got := material.EntityMentions("😀", []material.Entity{{Type: "mention", Offset: 1, Length: 1}}); len(got) != 0 {
		t.Fatalf("surrogate: %q", got)
	}
}

package exportpack

import (
	"context"
	"errors"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func redactLiner(opts ...string) *liner {
	l := newLinerWith(fakeVersions(map[int64]blueprint.Graph{}))
	l.redaction = &opts
	l.group = groupInfo{ChatID: -1001234567, Title: "Current Group", Username: sp("curgroup")}
	return l
}

func messageTrace(from material.Person, text string) records.Trace {
	return records.Trace{V: records.TraceVersion, GroupID: 3, Event: material.EventMessage, Labels: []string{},
		Snapshot: material.Snapshot{Event: material.EventMessage, Chat: material.Chat{ID: -1001234567, Type: "supergroup", Title: "Current Group"},
			Message: &material.Message{ID: 50, From: &from, Text: material.OptString(text)}}}
}

func lineMap(t *testing.T, l *liner, tr records.Trace) map[string]any {
	t.Helper()
	rec := store.ExecutionRecord{ID: 1, GroupID: tr.GroupID, VersionID: tr.VersionID, Event: tr.Event}
	ln, err := l.line(context.Background(), rec, tr)
	if err != nil {
		t.Fatal(err)
	}
	return toMap(t, ln)
}

func from(m map[string]any) map[string]any {
	return m["trace"].(map[string]any)["snapshot"].(map[string]any)["message"].(map[string]any)["from"].(map[string]any)
}

func TestIDKindsStartAtOne(t *testing.T) {
	ids := newIDTable()
	checks := []struct {
		name string
		got  []int
	}{
		{"account", []int{ids.person(ident{id: 500, hasID: true}), ids.person(ident{id: 501, hasID: true}), ids.person(ident{id: 500, hasID: true})}},
		{"channel", []int{ids.person(ident{id: -100500, hasID: true, channel: true}), ids.person(ident{id: -100501, hasID: true, channel: true})}},
		{"message", []int{ids.message(77), ids.message(78), ids.message(77)}},
		{"invite", []int{ids.invite("a", 1), ids.invite("a", 2), ids.invite("a", 1)}},
		{"link", []int{ids.link("https://x"), ids.link("https://y")}},
		{"phone", []int{ids.phone("+1"), ids.phone("+2")}},
		{"email", []int{ids.email("a@b"), ids.email("c@d")}},
	}
	want := map[string][]int{"account": {1, 2, 1}, "channel": {1, 2}, "message": {1, 2, 1}, "invite": {1, 2, 1}, "link": {1, 2}, "phone": {1, 2}, "email": {1, 2}}
	for _, c := range checks {
		w := want[c.name]
		for i := range w {
			if c.got[i] != w[i] {
				t.Errorf("%s: got %v, want %v", c.name, c.got, w)
				break
			}
		}
	}
}

func TestIDUsernameThenID(t *testing.T) {
	ids := newIDTable()
	a := ids.person(ident{username: "Bob"})
	b := ids.person(ident{id: 9, hasID: true, username: "bob"})
	c := ids.person(ident{id: 9, hasID: true})
	if a != 1 || b != 1 || c != 1 {
		t.Fatalf("got %d %d %d", a, b, c)
	}
}

func TestIDSamePersonAcrossRecords(t *testing.T) {
	l := redactLiner("user_ids", "names")
	bob := material.Person{ID: 4242, Name: "Bob", Username: sp("bob")}
	other := material.Person{ID: 77, Name: "Eve"}
	m1 := lineMap(t, l, messageTrace(other, "x"))
	m2 := lineMap(t, l, messageTrace(bob, "y"))
	m3 := lineMap(t, l, messageTrace(bob, "z"))
	if from(m1)["id"] != 1.0 || from(m2)["id"] != 2.0 || from(m3)["id"] != 2.0 || from(m3)["name"] != "user_2" {
		t.Fatalf("got %v %v %v", from(m1), from(m2), from(m3))
	}

	l = redactLiner("user_ids", "names", "contacts")
	tr := messageTrace(other, "hi @carol")
	tr.Snapshot.Message.Entities = []material.Entity{{Type: "mention", Offset: 3, Length: 6}}
	m := lineMap(t, l, tr)
	if txt := m["trace"].(map[string]any)["snapshot"].(map[string]any)["message"].(map[string]any)["text"]; txt != "hi @user_2" {
		t.Fatalf("text = %v", txt)
	}
	carol := material.Person{ID: 31337, Name: "Carol", Username: sp("Carol")}
	if f := from(lineMap(t, l, messageTrace(carol, "q"))); f["id"] != 2.0 || f["username"] != "user_2" {
		t.Fatalf("carol = %v", f)
	}
}

func TestIDOnlyOneOfIDsAndNames(t *testing.T) {
	bob := material.Person{ID: 4242, Name: "Bob", Username: sp("bob")}
	f := from(lineMap(t, redactLiner("user_ids"), messageTrace(bob, "x")))
	if f["id"] != 1.0 || f["name"] != "Bob" || f["username"] != "bob" {
		t.Fatalf("user_ids only: %v", f)
	}
	f = from(lineMap(t, redactLiner("names"), messageTrace(bob, "x")))
	if f["id"] != 4242.0 || f["name"] != "user_1" || f["username"] != "user_1" {
		t.Fatalf("names only: %v", f)
	}
	noUser := material.Person{ID: 5, Name: "Nu"}
	if f := from(lineMap(t, redactLiner("names"), messageTrace(noUser, "x"))); f["username"] != nil {
		t.Fatalf("missing username became %v", f["username"])
	}
}

func TestIDLimit(t *testing.T) {
	old := maxIDs
	maxIDs = 3
	t.Cleanup(func() { maxIDs = old })
	l := redactLiner("user_ids")
	rec := store.ExecutionRecord{ID: 1, Event: "message"}
	var err error
	for i := range 5 {
		if _, err = l.line(context.Background(), rec, messageTrace(material.Person{ID: int64(100 + i), Name: "P"}, "x")); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

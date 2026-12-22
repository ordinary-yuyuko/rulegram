package exportpack

import (
	"errors"
	"strconv"
	"strings"
)

var (
	ErrTooLarge   = errors.New("export exceeds the size limit")
	ErrEmpty      = errors.New("no execution records match")
	ErrUnreadable = errors.New("no matching execution record could be read")
)

var maxIDs = 2_000_000

type ident struct {
	id       int64
	hasID    bool
	username string
	name     string
	channel  bool
}

type personTable struct {
	byID  map[int64]int
	byKey map[string]int
	next  int
}

type counter struct {
	m    map[string]int
	next int
}

type idTable struct {
	total    int
	err      error
	accounts personTable
	channels personTable
	messages map[int64]int
	counters map[string]*counter
}

func newIDTable() *idTable {
	return &idTable{
		accounts: personTable{byID: map[int64]int{}, byKey: map[string]int{}},
		channels: personTable{byID: map[int64]int{}, byKey: map[string]int{}},
		messages: map[int64]int{},
		counters: map[string]*counter{},
	}
}

func (t *idTable) grow() bool {
	if t.total >= maxIDs {
		t.err = ErrTooLarge
		return false
	}
	t.total++
	return true
}

func (t *idTable) person(p ident) int {
	tb := &t.accounts
	if p.channel {
		tb = &t.channels
	}
	key := ""
	switch {
	case p.username != "":
		key = "username:" + strings.ToLower(p.username)
	case !p.hasID && p.name != "":
		key = "name:" + p.name
	}
	if p.hasID {
		if n, ok := tb.byID[p.id]; ok {
			if _, ok := tb.byKey[key]; key != "" && !ok {
				tb.byKey[key] = n
			}
			return n
		}
	}
	if n, ok := tb.byKey[key]; key != "" && ok {
		if p.hasID {
			tb.byID[p.id] = n
		}
		return n
	}
	if !t.grow() {
		return 0
	}
	tb.next++
	if p.hasID {
		tb.byID[p.id] = tb.next
	}
	if key != "" {
		tb.byKey[key] = tb.next
	}
	return tb.next
}

func (t *idTable) knownUsername(u string) (int, bool, bool) {
	key := "username:" + strings.ToLower(u)
	if n, ok := t.accounts.byKey[key]; ok {
		return n, false, true
	}
	if n, ok := t.channels.byKey[key]; ok {
		return n, true, true
	}
	return 0, false, false
}

func (t *idTable) message(id int64) int {
	if n, ok := t.messages[id]; ok {
		return n
	}
	if !t.grow() {
		return 0
	}
	n := len(t.messages) + 1
	t.messages[id] = n
	return n
}

func (t *idTable) count(kind, key string) int {
	c := t.counters[kind]
	if c == nil {
		c = &counter{m: map[string]int{}}
		t.counters[kind] = c
	}
	if n, ok := c.m[key]; ok {
		return n
	}
	if !t.grow() {
		return 0
	}
	c.next++
	c.m[key] = c.next
	return c.next
}

func (t *idTable) invite(name string, creator int64) int {
	return t.count("invite", name+"\x00"+strconv.FormatInt(creator, 10))
}

func (t *idTable) link(s string) int  { return t.count("link", s) }
func (t *idTable) phone(s string) int { return t.count("phone", s) }
func (t *idTable) email(s string) int { return t.count("email", s) }

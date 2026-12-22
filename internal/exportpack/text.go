package exportpack

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

const (
	matchLiteral = iota
	matchUsername
	matchTme
	matchNumber
)

type entry struct {
	kind int
	pat  string
	repl func() string
}

type replacer struct {
	entries []entry
	seen    map[[2]string]bool
}

func (rp *replacer) add(kind int, pat string, repl func() string) {
	if pat == "" {
		return
	}
	if kind == matchUsername || kind == matchTme {
		pat = asciiLower(pat)
	}
	k := [2]string{strconv.Itoa(kind), pat}
	if rp.seen == nil {
		rp.seen = map[[2]string]bool{}
	}
	if rp.seen[k] {
		return
	}
	rp.seen[k] = true
	rp.entries = append(rp.entries, entry{kind: kind, pat: pat, repl: repl})
}

func (rp *replacer) name(s string, repl func() string) {
	if utf8.RuneCountInString(s) >= 2 {
		rp.add(matchLiteral, s, repl)
	}
}

func (rp *replacer) username(u string, repl func() string) {
	rp.add(matchUsername, u, repl)
	rp.add(matchTme, u, repl)
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

type span struct {
	start, end int
	e          int
	out        string
}

func (rp *replacer) find(text string) []span {
	lower := asciiLower(text)
	var cands []span
	for ei, e := range rp.entries {
		hay, needle, prefix := text, e.pat, ""
		switch e.kind {
		case matchUsername:
			hay, prefix = lower, "@"
		case matchTme:
			hay, prefix = lower, "t.me/"
		}
		needle = prefix + needle
		for from := 0; ; {
			i := strings.Index(hay[from:], needle)
			if i < 0 {
				break
			}
			s, end := from+i, from+i+len(needle)
			from = s + 1
			ok := true
			switch e.kind {
			case matchUsername:
				ok = (s == 0 || !wordByte(text[s-1]) && text[s-1] != '@' && text[s-1] != '.') && (end == len(text) || !wordByte(text[end]))
			case matchTme:
				ok = end == len(text) || !wordByte(text[end])
			case matchNumber:
				ok = (s == 0 || !digit(text[s-1])) && (end == len(text) || !digit(text[end]))
			}
			if ok {
				cands = append(cands, span{start: s, end: end, e: ei})
			}
		}
	}
	slices.SortStableFunc(cands, func(a, b span) int {
		if d := (b.end - b.start) - (a.end - a.start); d != 0 {
			return d
		}
		return a.start - b.start
	})
	var taken []span
	for _, c := range cands {
		if !slices.ContainsFunc(taken, func(t span) bool { return c.start < t.end && t.start < c.end }) {
			taken = append(taken, c)
		}
	}
	slices.SortFunc(taken, func(a, b span) int { return a.start - b.start })
	for i := range taken {
		e := rp.entries[taken[i].e]
		switch e.kind {
		case matchUsername:
			taken[i].out = "@" + e.repl()
		case matchTme:
			taken[i].out = text[taken[i].start:taken[i].start+len("t.me/")] + e.repl()
		default:
			taken[i].out = e.repl()
		}
	}
	return taken
}

// Telegram 的标注按 UTF-16 码元记 offset/length（emoji 占两个），不能按字节或按字符算：
// 先把旧偏移换成字节位置，换字以后再按新文字数回 UTF-16，否则标注会错位。
func (rp *replacer) apply(text string, ents []material.Entity) (string, []material.Entity) {
	spans := rp.find(text)
	if len(spans) == 0 {
		return text, ents
	}
	var b strings.Builder
	pos := 0
	for _, s := range spans {
		b.WriteString(text[pos:s.start])
		b.WriteString(s.out)
		pos = s.end
	}
	b.WriteString(text[pos:])
	out := b.String()
	if ents == nil {
		return out, nil
	}
	oldBytes := utf16ToByte(text)
	newUnits := byteToUTF16(out)
	moved := func(p int) (int, bool) {
		shift := 0
		for _, s := range spans {
			if p > s.start && p < s.end {
				return 0, false
			}
			if s.end <= p {
				shift += len(s.out) - (s.end - s.start)
			}
		}
		return p + shift, true
	}
	kept := []material.Entity{}
	for _, e := range ents {
		bs, ok1 := oldBytes[e.Offset]
		be, ok2 := oldBytes[e.Offset+e.Length]
		if !ok1 || !ok2 || be < bs {
			continue
		}
		ns, ok1 := moved(bs)
		ne, ok2 := moved(be)
		if !ok1 || !ok2 {
			continue
		}
		e.Offset = newUnits[ns]
		e.Length = newUnits[ne] - newUnits[ns]
		kept = append(kept, e)
	}
	return out, kept
}

func utf16ToByte(s string) map[int]int {
	m := map[int]int{}
	u := 0
	for i, r := range s {
		m[u] = i
		u++
		if r > 0xffff {
			u++
		}
	}
	m[u] = len(s)
	return m
}

func byteToUTF16(s string) map[int]int {
	m := map[int]int{}
	u := 0
	for i, r := range s {
		m[i] = u
		u++
		if r > 0xffff {
			u++
		}
	}
	m[len(s)] = u
	return m
}

const (
	optGroup    = "group"
	optUserIDs  = "user_ids"
	optNames    = "names"
	optProfiles = "profiles"
	optContacts = "contacts"
	optLinks    = "links"
)

var profileImageKinds = map[string]bool{"sender_avatar": true, "channel_avatar": true, "channel_post": true}

func originIdent(o material.Origin) ident {
	return ident{username: deref(o.Username), name: o.Name, channel: o.Type == "channel"}
}

func (r *row) snapshotPeople() []ident {
	var out []ident
	addP := func(p *material.Person) {
		if p != nil {
			out = append(out, personIdent(*p))
		}
	}
	var msg func(m *material.Message)
	msg = func(m *material.Message) {
		if m == nil {
			return
		}
		addP(m.From)
		if c := m.SenderChat; c != nil && !r.isGroupChat(c.ID) {
			out = append(out, chatIdent(*c))
		}
		addP(m.ViaBot)
		for _, es := range [][]material.Entity{m.Entities, m.CaptionEntities} {
			for _, e := range es {
				addP(e.User)
			}
		}
		if o := m.ForwardOrigin; o != nil {
			out = append(out, originIdent(*o))
		}
		msg(m.Reply)
	}
	msg(r.snap.Message)
	if j := r.snap.Join; j != nil {
		addP(&j.Member)
		addP(&j.Actor)
		if j.InviteLink != nil {
			addP(&j.InviteLink.Creator)
		}
	}
	if j := r.snap.JoinRequest; j != nil {
		addP(&j.Applicant)
		if j.InviteLink != nil {
			addP(&j.InviteLink.Creator)
		}
	}
	return out
}

func (r *row) mentionAlias(username string) string {
	if p, ok := r.people[asciiLower(username)]; ok {
		return r.alias(p)
	}
	return r.alias(ident{username: username})
}

func (r *row) buildReplacer() {
	people := r.snapshotPeople()
	for _, p := range people {
		if k := asciiLower(p.username); k != "" {
			if _, ok := r.people[k]; !ok {
				r.people[k] = p
			}
		}
	}
	if !r.redacted {
		return
	}
	rp := &r.rep
	if r.on(optGroup) {
		g1 := func() string { return "group_1" }
		one := func() string { return "1" }
		for _, t := range []string{r.group.Title, r.chat.Title} {
			rp.name(t, g1)
		}
		for _, u := range []*string{r.group.Username, r.chat.Username} {
			if u != nil {
				rp.username(*u, g1)
			}
		}
		for _, id := range []int64{r.group.ChatID, r.chat.ID} {
			if id == 0 {
				continue
			}
			s := strconv.FormatInt(id, 10)
			rp.add(matchNumber, s, one)
			if rest, ok := strings.CutPrefix(s, "-100"); ok {
				rp.add(matchNumber, rest, one)
			}
		}
	}
	for _, p := range people {
		alias := func() string { return r.alias(p) }
		if r.on(optUserIDs) && p.hasID {
			rp.add(matchNumber, strconv.FormatInt(p.id, 10), func() string { return strconv.Itoa(r.num(p)) })
		}
		if r.on(optNames) {
			rp.name(p.name, alias)
			if p.username != "" {
				rp.username(p.username, alias)
			}
		}
	}
	var msg func(m *material.Message)
	msg = func(m *material.Message) {
		if m == nil {
			return
		}
		r.entityEntries(string(m.Text), m.Entities)
		r.entityEntries(string(m.Caption), m.CaptionEntities)
		msg(m.Reply)
	}
	msg(r.snap.Message)
}

func (r *row) entityEntries(text string, ents []material.Entity) {
	at := utf16ToByte(text)
	rp := &r.rep
	for _, e := range ents {
		s, ok1 := at[e.Offset]
		end, ok2 := at[e.Offset+e.Length]
		frag := ""
		if ok1 && ok2 && end > s {
			frag = text[s:end]
		}
		switch e.Type {
		case "mention":
			if u, ok := strings.CutPrefix(frag, "@"); ok && r.on(optContacts) {
				rp.add(matchUsername, u, func() string { return r.mentionAlias(u) })
			}
		case "text_mention":
			if e.User != nil && r.on(optContacts) {
				p := personIdent(*e.User)
				rp.name(frag, func() string { return r.alias(p) })
			}
		case "phone_number":
			if r.on(optContacts) {
				rp.add(matchLiteral, frag, func() string { return "phone_" + strconv.Itoa(r.ids.phone(frag)) })
			}
		case "email":
			if r.on(optContacts) {
				rp.add(matchLiteral, frag, func() string { return "email_" + strconv.Itoa(r.ids.email(frag)) })
			}
		case "url":
			if r.on(optLinks) {
				rp.add(matchLiteral, frag, func() string { return r.link(frag) })
			}
		case "text_link":
			if r.on(optLinks) {
				u := e.URL
				rp.add(matchLiteral, u, func() string { return r.link(u) })
			}
		}
	}
}

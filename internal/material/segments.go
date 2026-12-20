package material

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var referenceUsername = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)
var referenceTokens = regexp.MustCompile(`(?i)https?://[^\s<>"']+|(?:t\.me|telegram\.me)/[^\s<>"']+|@[A-Za-z][A-Za-z0-9_]{0,31}`)

type Target struct {
	Key   string
	Text  string
	Layer int
}

// 认不认一段文字的规则不能改：它决定了材料怎么切片，改了会让四项增强都关着时的材料也变，违反「材料逐字节不变」。
func ParseReference(text string) (Target, bool) {
	if strings.HasPrefix(text, "@") {
		name := strings.TrimPrefix(text, "@")
		if !referenceUsername.MatchString(name) {
			return Target{}, false
		}
		return Target{Key: "username:" + strings.ToLower(name), Text: text}, true
	}
	input := text
	if !strings.Contains(input, "://") {
		input = "https://" + input
	}
	u, err := url.Parse(input)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Target{}, false
	}
	host := strings.ToLower(u.Hostname())
	if (host != "t.me" && host != "telegram.me") || (u.Port() != "" && u.Port() != "443") {
		return Target{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return Target{}, false
	}
	if strings.HasPrefix(parts[0], "+") {
		return Target{Key: "invite:" + strings.TrimPrefix(parts[0], "+"), Text: text}, true
	}
	if parts[0] == "joinchat" && len(parts) > 1 {
		return Target{Key: "invite:" + parts[1], Text: text}, true
	}
	if parts[0] == "s" && len(parts) > 1 {
		parts = parts[1:]
	}
	switch strings.ToLower(parts[0]) {
	case "c", "s", "joinchat", "share", "addstickers", "addemoji", "setlanguage", "proxy", "socks", "login", "iv", "boost", "gift", "invoice", "m":
		return Target{}, false
	}
	if !referenceUsername.MatchString(parts[0]) {
		return Target{}, false
	}
	return Target{Key: "username:" + strings.ToLower(parts[0]), Text: text}, true
}

func validReference(text string) bool {
	_, ok := ParseReference(text)
	return ok
}

func segmentTarget(s Segment) (Target, bool) {
	switch s.Type {
	case "mention":
		return ParseReference(s.Text)
	case "link":
		return ParseReference(s.URL)
	}
	return Target{}, false
}

type targetList struct {
	seen map[string]bool
	out  []Target
}

func (l *targetList) add(t Target, ok bool) {
	if !ok || l.seen[t.Key] {
		return
	}
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	l.seen[t.Key] = true
	t.Layer = 1
	l.out = append(l.out, t)
}

func (l *targetList) addText(text string, entities []Entity) {
	for _, s := range segmentText(text, entities, "") {
		l.add(segmentTarget(s))
	}
}

func References(snap Snapshot, blocks []string) []Target {
	m := snap.Message
	if m == nil {
		return nil
	}
	var l targetList
	for _, b := range blocks {
		if b != BlockMessage {
			continue
		}
		l.addText(string(m.Text), m.Entities)
		l.addText(string(m.Caption), m.CaptionEntities)
		for _, row := range m.Buttons {
			for _, btn := range row {
				if btn.URL != nil {
					l.add(ParseReference(*btn.URL))
				}
			}
		}
		break
	}
	return l.out
}

func BioReferences(bio string) []Target {
	var l targetList
	l.addText(bio, nil)
	return l.out
}

type span struct {
	start, end int
	kind, url  string
}

func utf16Boundaries(text string) map[int]int {
	// Telegram 实体的 offset/length 按 UTF-16 码元计，不是字节也不是 rune；
	// 先建 UTF-16 偏移到字节偏移的表，落在代理对中间的偏移查不到，实体就丢掉。
	boundaries := map[int]int{}
	units := 0
	for pos, r := range text {
		boundaries[units] = pos
		units++
		if r > 0xffff {
			units++
		}
	}
	boundaries[units] = len(text)
	return boundaries
}

func entityText(text string, boundaries map[int]int, e Entity) (string, bool) {
	start, ok := boundaries[e.Offset]
	end, okEnd := boundaries[e.Offset+e.Length]
	if !ok || !okEnd || end <= start {
		return "", false
	}
	return text[start:end], true
}

func EntityLinks(text string, entities []Entity, buttons [][]Button) []string {
	boundaries := utf16Boundaries(text)
	links := []string{}
	for _, e := range entities {
		switch e.Type {
		case "url":
			if v, ok := entityText(text, boundaries, e); ok {
				links = append(links, v)
			}
		case "text_link":
			links = append(links, e.URL)
		}
	}
	for _, row := range buttons {
		for _, b := range row {
			if b.URL != nil {
				links = append(links, *b.URL)
			}
		}
	}
	return links
}

func EntityMentions(text string, entities []Entity) []string {
	boundaries := utf16Boundaries(text)
	mentions := []string{}
	for _, e := range entities {
		if e.Type != "mention" {
			continue
		}
		if v, ok := entityText(text, boundaries, e); ok {
			mentions = append(mentions, v)
		}
	}
	return mentions
}

func textSpans(text string, entities []Entity) []span {
	boundaries := utf16Boundaries(text)
	var spans []span
	add := func(s span) {
		if s.start < 0 || s.end > len(text) || s.end <= s.start {
			return
		}
		for _, old := range spans {
			if s.start < old.end && old.start < s.end {
				return
			}
		}
		spans = append(spans, s)
	}
	for _, e := range entities {
		start, ok := boundaries[e.Offset]
		end, okEnd := boundaries[e.Offset+e.Length]
		if !ok || !okEnd || end <= start {
			continue
		}
		s := span{start: start, end: end}
		switch e.Type {
		case "mention":
			if !validReference(text[start:end]) {
				continue
			}
			s.kind = "mention"
		case "text_mention":
			s.kind = "mention"
		case "url":
			s.kind = "link"
			s.url = text[start:end]
		case "text_link":
			s.kind = "link"
			s.url = e.URL
		default:
			continue
		}
		add(s)
	}
	for _, match := range referenceTokens.FindAllStringIndex(text, -1) {
		start, end := match[0], match[1]
		if start > 0 {
			previous := text[start-1]
			if previous >= 'A' && previous <= 'Z' || previous >= 'a' && previous <= 'z' || previous >= '0' && previous <= '9' || strings.ContainsRune("_@./:-", rune(previous)) {
				continue
			}
		}
		value := strings.TrimRight(text[start:end], ".,;:!?，。；！？)]}）】")
		end = start + len(value)
		if strings.HasPrefix(value, "@") && end < len(text) {
			next := text[end]
			if next >= 'A' && next <= 'Z' || next >= 'a' && next <= 'z' || next >= '0' && next <= '9' || next == '_' {
				continue
			}
		}
		if !validReference(value) {
			continue
		}
		s := span{start: start, end: end, kind: "link", url: value}
		if strings.HasPrefix(value, "@") {
			s.kind = "mention"
			s.url = ""
		}
		add(s)
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	return spans
}

func segmentText(text string, entities []Entity, source string) []Segment {
	var parts []Segment
	pos := 0
	for _, s := range textSpans(text, entities) {
		if s.start > pos {
			parts = append(parts, Segment{Type: "text", Text: text[pos:s.start], Source: source})
		}
		parts = append(parts, Segment{Type: s.kind, Text: text[s.start:s.end], URL: s.url, Source: source})
		pos = s.end
	}
	if pos < len(text) {
		parts = append(parts, Segment{Type: "text", Text: text[pos:], Source: source})
	}
	return parts
}

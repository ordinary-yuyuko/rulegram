package actions

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

const MaxMessageLen = 4096

type Composed struct {
	Text      string
	Entities  []telegram.Entity
	Truncated bool
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func dedupMentions(ms []Mention) []Mention {
	ids := map[int64]bool{}
	names := map[string]bool{}
	var out []Mention
	for _, m := range ms {
		u := strings.ToLower(strings.TrimPrefix(m.Username, "@"))
		if (m.TgID != 0 && ids[m.TgID]) || (u != "" && names[u]) {
			continue
		}
		if m.TgID != 0 {
			ids[m.TgID] = true
		}
		if u != "" {
			names[u] = true
		}
		out = append(out, m)
	}
	return out
}

func ComposeGroup(mentions []Mention, body string) Composed {
	var b strings.Builder
	var c Composed
	n := 0
	for _, m := range dedupMentions(mentions) {
		if n > 0 {
			b.WriteByte(' ')
			n++
		}
		var part string
		switch u := strings.TrimPrefix(m.Username, "@"); {
		case u != "":
			part = "@" + u
		case m.IsChannel:
			part = m.Name
		default:
			part = m.Name
			if part == "" {
				part = strconv.FormatInt(m.TgID, 10)
			}
			if m.TgID != 0 {
				c.Entities = append(c.Entities, telegram.Entity{Offset: n, Length: utf16Len(part), UserID: m.TgID})
			}
		}
		b.WriteString(part)
		n += utf16Len(part)
	}
	if body != "" {
		if n > 0 {
			b.WriteByte(' ')
			n++
		}
		body, c.Truncated = truncate(body, MaxMessageLen-n)
		b.WriteString(body)
	}
	c.Text = b.String()
	return c
}

func truncate(s string, room int) (string, bool) {
	if utf16Len(s) <= room {
		return s, false
	}
	keep := room - 1
	n := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if n+w > keep {
			return s[:i] + "…", true
		}
		n += w
	}
	return s, false
}

type DMParts struct {
	Lang          string
	GroupTitle    string
	BlueprintName string
	Body          string
	AboutURL      string
	AboutDeleted  bool
	RecordURL     string
	Merged        int
}

func ComposeDM(p DMParts) Composed {
	header := botmsg.Text(p.Lang, botmsg.KindDMHeader, map[string]string{"group": p.GroupTitle, "blueprint": p.BlueprintName})
	var tail []string
	switch {
	case p.AboutDeleted:
		tail = append(tail, botmsg.Text(p.Lang, botmsg.KindDMAboutDeleted, nil))
	case p.AboutURL != "":
		tail = append(tail, p.AboutURL)
	}
	if p.RecordURL != "" {
		tail = append(tail, botmsg.Text(p.Lang, botmsg.KindDMRecordLink, map[string]string{"url": p.RecordURL}))
	}
	if p.Merged > 0 {
		tail = append(tail, botmsg.Text(p.Lang, botmsg.KindDMMerged, map[string]string{"n": strconv.Itoa(p.Merged)}))
	}
	tailText := strings.Join(tail, "\n")
	var c Composed
	blocks := []string{header}
	if p.Body != "" {
		fixed := utf16Len(header) + 2
		if tailText != "" {
			fixed += 2 + utf16Len(tailText)
		}
		var body string
		body, c.Truncated = truncate(p.Body, MaxMessageLen-fixed)
		blocks = append(blocks, body)
	}
	if tailText != "" {
		blocks = append(blocks, tailText)
	}
	c.Text = strings.Join(blocks, "\n\n")
	return c
}

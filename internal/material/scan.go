package material

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var scanTokens = regexp.MustCompile(`(?i)tg://[^\s<>"']+|https?://[^\s<>"']+|[a-z0-9_.-]*(?:t\.me|telegram\.me|telegram\.dog)(?:/[^\s<>"']*)?|@[A-Za-z][A-Za-z0-9_]{0,31}`)

const MaxCustomEmoji = 3

// normalizeScan folds what spammers use to dodge the plain parser; it feeds only the enrichment
// scan, never segmentation, so material with enrichment off stays byte-identical.
func normalizeScan(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\u2060' || r == '\ufeff' || r == '\u00ad' || r == '\u180e':
			continue
		case r == '\ufe6b':
			r = '@'
		case r >= '\uff01' && r <= '\uff5e':
			r -= 0xfee0
		}
		b.WriteRune(r)
	}
	return b.String()
}

func ParseExtended(text string) (Target, bool) {
	if t, ok := ParseReference(text); ok {
		return t, true
	}
	if len(text) > 5 && strings.EqualFold(text[:5], "tg://") {
		u, err := url.Parse(text)
		if err != nil {
			return Target{}, false
		}
		q := u.Query()
		switch strings.ToLower(u.Host) {
		case "resolve":
			if d := q.Get("domain"); referenceUsername.MatchString(d) {
				return Target{Key: "username:" + strings.ToLower(d), Text: text}, true
			}
		case "join":
			if inv := q.Get("invite"); inv != "" {
				return Target{Key: "invite:" + inv, Text: text}, true
			}
		}
		return Target{}, false
	}
	input := text
	if !strings.Contains(input, "://") {
		input = "https://" + input
	}
	u, err := url.Parse(input)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || (u.Port() != "" && u.Port() != "443") {
		return Target{}, false
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "telegram.dog":
		if t, ok := ParseReference("https://t.me" + u.EscapedPath()); ok {
			t.Text = text
			return t, true
		}
	case strings.HasSuffix(host, ".t.me"):
		sub := strings.TrimSuffix(host, ".t.me")
		if sub != "www" && referenceUsername.MatchString(sub) {
			return Target{Key: "username:" + sub, Text: text}, true
		}
	}
	return Target{}, false
}

func ScanReferences(text string) []Target {
	var l targetList
	l.addScan(text, "")
	return l.out
}

func (l *targetList) addScan(text, skip string) {
	text = normalizeScan(text)
	for _, match := range scanTokens.FindAllStringIndex(text, -1) {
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
		if t, ok := ParseExtended(value); ok && t.Key != skip {
			l.add(t, true)
		}
	}
}

func (l *targetList) addURL(u, skip string) {
	if t, ok := ParseExtended(u); ok && t.Key != skip {
		l.add(t, true)
	}
}

func ownKey(s Segment) string {
	switch s.Type {
	case "mention":
		if t, ok := ParseReference(s.Text); ok {
			return t.Key
		}
	case "link":
		if t, ok := ParseExtended(s.URL); ok {
			return t.Key
		}
	}
	return ""
}

func MessageTargets(snap Snapshot, blocks []string) []Target {
	m := snap.Message
	if m == nil || !slices.Contains(blocks, BlockMessage) {
		return nil
	}
	var l targetList
	for _, t := range References(snap, blocks) {
		l.add(t, true)
	}
	segs := append(segmentText(string(m.Text), m.Entities, ""), segmentText(string(m.Caption), m.CaptionEntities, "caption")...)
	for _, s := range segs {
		if s.Type == "link" {
			l.addURL(s.URL, "")
		}
		l.addScan(s.Text, ownKey(s))
	}
	for _, row := range m.Buttons {
		for _, b := range row {
			if b.URL != nil {
				l.addURL(*b.URL, "")
			}
			l.addScan(b.Text, "")
		}
	}
	return l.out
}

func CustomEmojiIDs(m *Message) []string {
	var out []string
	for _, es := range [][]Entity{m.Entities, m.CaptionEntities} {
		for _, e := range es {
			if len(out) == MaxCustomEmoji {
				return out
			}
			if e.Type == "custom_emoji" && e.CustomEmojiID != "" && !slices.Contains(out, e.CustomEmojiID) {
				out = append(out, e.CustomEmojiID)
			}
		}
	}
	return out
}

func StickerSetNames(m *Message) []string {
	var out []string
	for _, md := range m.Media {
		if md.SetName != "" && !slices.Contains(out, md.SetName) {
			out = append(out, md.SetName)
		}
	}
	return out
}

func statusEmoji(snap Snapshot, blocks []string, p *Profile) string {
	if p == nil || p.EmojiStatus == "" {
		return ""
	}
	if slices.Contains(blocks, BlockSender) && snap.Message != nil || slices.Contains(blocks, BlockMember) && snap.Join != nil {
		return p.EmojiStatus
	}
	return ""
}

func PackSources(snap Snapshot, blocks []string, p *Profile) (sets, emoji []string) {
	if m := snap.Message; m != nil && slices.Contains(blocks, BlockMessage) {
		sets, emoji = StickerSetNames(m), CustomEmojiIDs(m)
	}
	if s := statusEmoji(snap, blocks, p); s != "" && !slices.Contains(emoji, s) {
		emoji = append(emoji, s)
	}
	return sets, emoji
}

func emojiPacks(m *Message, extra Extra) []string {
	var out []string
	for _, id := range CustomEmojiIDs(m) {
		if name := extra.CustomEmoji[id]; name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func participantName(snap Snapshot, block string) (string, bool) {
	switch block {
	case BlockSender:
		if snap.Message != nil {
			return renderSender(snap.Message, nil).Name, true
		}
	case BlockMember:
		switch {
		case snap.Join != nil:
			return snap.Join.Member.Name, true
		case snap.JoinRequest != nil:
			return snap.JoinRequest.Applicant.Name, true
		}
	}
	return "", false
}

func FieldTargets(snap Snapshot, blocks []string, extra Extra) []Target {
	var l targetList
	if m := snap.Message; m != nil && slices.Contains(blocks, BlockMessage) {
		for _, name := range StickerSetNames(m) {
			l.addScan(extra.StickerSets[name], "")
		}
		for _, name := range emojiPacks(m, extra) {
			l.addScan(extra.StickerSets[name], "")
		}
		if o := m.ForwardOrigin; o != nil {
			l.addScan(displayName(o.Name, o.Username), "")
		}
		if m.ViaBot != nil {
			l.addScan(displayName(m.ViaBot.Name, m.ViaBot.Username), "")
		}
		for _, md := range m.Media {
			l.addScan(md.FileName, "")
			l.addScan(md.Title, "")
			l.addScan(md.Performer, "")
		}
	}
	for _, b := range []string{BlockSender, BlockMember} {
		if !slices.Contains(blocks, b) {
			continue
		}
		name, ok := participantName(snap, b)
		if !ok {
			continue
		}
		l.addScan(name, "")
		if s := statusEmoji(snap, []string{b}, extra.SenderProfile); s != "" {
			l.addScan(extra.StickerSets[extra.CustomEmoji[s]], "")
		}
		if c := extra.Channel[b]; c != nil {
			l.addScan(c.Title, "")
			l.addScan(c.Description, "")
			if c.LatestPost != nil {
				l.addScan(c.LatestPost.Text, "")
			}
		}
	}
	return l.out
}

func fieldLinks(text string, refs map[string]*RefProfile, skip string) []bioLinkJSON {
	if refs == nil || text == "" {
		return nil
	}
	var l targetList
	l.addScan(text, skip)
	if len(l.out) == 0 {
		return nil
	}
	out := make([]bioLinkJSON, len(l.out))
	for i, t := range l.out {
		out[i] = bioLinkJSON{Text: t.Text, Profile: refProfileOut(refs[t.Key], true)}
	}
	return out
}

type packJSON struct {
	SetName       string        `json:"set_name"`
	SetTitle      string        `json:"set_title,omitempty"`
	SetTitleLinks []bioLinkJSON `json:"set_title_links,omitempty"`
}

func packOut(name string, extra Extra) *packJSON {
	title := extra.StickerSets[name]
	return &packJSON{SetName: name, SetTitle: title, SetTitleLinks: fieldLinks(title, extra.References, "")}
}

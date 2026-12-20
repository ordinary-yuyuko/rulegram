package material

import (
	"encoding/json"
	"fmt"
	"strconv"
)

const (
	BlockSender  = "sender"
	BlockReply   = "reply"
	BlockMessage = "message"
	BlockMember  = "member"
	BlockJoin    = "join"

	BlockJoinRequest = "join_request"
)

type Profile struct {
	Bio         *string
	Description *string
}

type Extra struct {
	SenderProfile *Profile
	References    map[string]*RefProfile
	BioLinks      map[string][]BioLink
}

type RefProfile struct {
	Kind     string
	Name     string
	About    string
	Audience string
	Links    []BioLink
}

type BioLink struct {
	Text    string
	Profile *RefProfile
}

type refProfileJSON struct {
	Kind        string        `json:"kind"`
	Name        string        `json:"name"`
	Bio         *string       `json:"bio,omitempty"`
	Description *string       `json:"description,omitempty"`
	Audience    string        `json:"audience,omitempty"`
	Links       []bioLinkJSON `json:"links,omitempty"`
}

type bioLinkJSON struct {
	Text    string          `json:"text"`
	Profile *refProfileJSON `json:"profile"`
}

func refProfileOut(p *RefProfile, withLinks bool) *refProfileJSON {
	if p == nil {
		return nil
	}
	about := p.About
	out := &refProfileJSON{Kind: p.Kind, Name: p.Name, Audience: p.Audience}
	if p.Kind == "group" || p.Kind == "channel" {
		out.Description = &about
	} else {
		out.Bio = &about
	}
	if withLinks {
		out.Links = bioLinksOut(p.Links)
	}
	return out
}

func bioLinksOut(links []BioLink) []bioLinkJSON {
	if len(links) == 0 {
		return nil
	}
	out := make([]bioLinkJSON, len(links))
	for i, l := range links {
		out[i] = bioLinkJSON{Text: l.Text, Profile: refProfileOut(l.Profile, false)}
	}
	return out
}

func profileRaw(p *RefProfile) json.RawMessage {
	raw, _ := json.Marshal(refProfileOut(p, true))
	return raw
}

type Segment struct {
	Type          string            `json:"type"`
	Text          string            `json:"text,omitempty"`
	URL           string            `json:"url,omitempty"`
	Source        string            `json:"source,omitempty"`
	Media         []Media           `json:"media,omitempty"`
	Buttons       []ButtonRef       `json:"buttons,omitempty"`
	Links         map[string]string `json:"links,omitempty"`
	ViaBot        string            `json:"via_bot,omitempty"`
	ForwardedFrom string            `json:"forwarded_from,omitempty"`
	Profile       json.RawMessage   `json:"profile,omitempty"`

	Profiles map[string]json.RawMessage `json:"profiles,omitempty"`
}

type ButtonRef struct {
	Text  string `json:"text"`
	Link  string `json:"link,omitempty"`
	Count int    `json:"count"`
}

type senderMaterial struct {
	Name        string  `json:"name"`
	Username    *string `json:"username"`
	IsBot       *bool   `json:"is_bot"`
	IsPremium   *bool   `json:"is_premium"`
	Bio         *string `json:"bio,omitempty"`
	Description *string `json:"description,omitempty"`

	Links []bioLinkJSON `json:"links,omitempty"`
}

type replyMaterial struct {
	Sender  senderMaterial `json:"sender"`
	Message []Segment      `json:"message"`
	Quote   *string        `json:"quote,omitempty"`
}

type addedBy struct {
	Name     string  `json:"name"`
	Username *string `json:"username"`
}

type joinMaterial struct {
	Method         string   `json:"method"`
	InviteLinkName string   `json:"invite_link_name,omitempty"`
	AddedBy        *addedBy `json:"added_by,omitempty"`
}

type joinRequestMaterial struct {
	InviteLinkName string `json:"invite_link_name,omitempty"`
}

type output struct {
	Sender  json.RawMessage `json:"sender,omitempty"`
	Reply   json.RawMessage `json:"reply,omitempty"`
	Message json.RawMessage `json:"message,omitempty"`
	Member  json.RawMessage `json:"member,omitempty"`
	Join    json.RawMessage `json:"join,omitempty"`

	JoinRequest json.RawMessage `json:"join_request,omitempty"`
}

func Render(s Snapshot, blocks []string, extra Extra) (json.RawMessage, error) {
	var out output
	for _, b := range blocks {
		var v any
		var slot *json.RawMessage
		switch b {
		case BlockSender:
			if s.Message == nil {
				continue
			}
			sm := renderSender(s.Message, extra.SenderProfile)
			sm.Links = bioLinksOut(extra.BioLinks[BlockSender])
			v, slot = sm, &out.Sender
		case BlockReply:
			if s.Message == nil {
				continue
			}
			slot = &out.Reply
			if r := s.Message.Reply; r != nil {
				v = replyMaterial{Sender: renderSender(r, nil), Message: segments(r, nil), Quote: s.Message.Quote}
			}
		case BlockMessage:
			if s.Message == nil {
				continue
			}
			v, slot = segments(s.Message, extra.References), &out.Message
		case BlockMember:
			var pm senderMaterial
			switch {
			case s.Join != nil:
				pm = renderPerson(s.Join.Member, extra.SenderProfile)
			case s.JoinRequest != nil:
				var profile *Profile
				if bio := s.JoinRequest.Bio; bio != "" {
					profile = &Profile{Bio: &bio}
				}
				pm = renderPerson(s.JoinRequest.Applicant, profile)
			default:
				continue
			}
			pm.Links = bioLinksOut(extra.BioLinks[BlockMember])
			v = pm
			slot = &out.Member
		case BlockJoin:
			if s.Join == nil {
				continue
			}
			v, slot = renderJoin(*s.Join), &out.Join
		case BlockJoinRequest:
			if s.JoinRequest == nil {
				continue
			}
			m := joinRequestMaterial{}
			if l := s.JoinRequest.InviteLink; l != nil {
				m.InviteLinkName = l.Name
			}
			v, slot = m, &out.JoinRequest
		default:
			return nil, fmt.Errorf("material: unknown block %q", b)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		*slot = raw
	}
	return json.Marshal(out)
}

func boolPtr(b bool) *bool { return &b }

func renderPerson(p Person, profile *Profile) senderMaterial {
	m := senderMaterial{Name: p.Name, Username: p.Username, IsBot: boolPtr(p.IsBot), IsPremium: boolPtr(p.IsPremium)}
	if profile != nil {
		m.Bio = profile.Bio
	}
	return m
}

func renderSender(m *Message, profile *Profile) senderMaterial {
	if c := m.SenderChat; c != nil {
		out := senderMaterial{Name: c.Title, Username: c.Username}
		if profile != nil {
			out.Description = profile.Description
		}
		return out
	}
	if m.From != nil {
		return renderPerson(*m.From, profile)
	}
	return senderMaterial{}
}

func renderJoin(j Join) joinMaterial {
	out := joinMaterial{Method: JoinMethod(j)}
	switch out.Method {
	case JoinByInviteLink:
		if j.InviteLink != nil {
			out.InviteLinkName = j.InviteLink.Name
		}
	case JoinByAdded:
		out.AddedBy = &addedBy{Name: j.Actor.Name, Username: j.Actor.Username}
	}
	return out
}

func displayName(name string, username *string) string {
	if username != nil && *username != "" {
		return name + " (@" + *username + ")"
	}
	return name
}

func segments(m *Message, refs map[string]*RefProfile) []Segment {
	parts := segmentText(string(m.Text), m.Entities, "")
	parts = append(parts, segmentText(string(m.Caption), m.CaptionEntities, "caption")...)
	if refs != nil {
		for i := range parts {
			if t, ok := segmentTarget(parts[i]); ok {
				parts[i].Profile = profileRaw(refs[t.Key])
			}
		}
	}
	if len(m.Media) > 0 {
		parts = append(parts, Segment{Type: "media", Media: m.Media})
	}
	if b := buttonsSegment(m.Buttons); b != nil {
		if refs != nil {
			for id, u := range b.Links {
				if t, ok := ParseReference(u); ok {
					if b.Profiles == nil {
						b.Profiles = map[string]json.RawMessage{}
					}
					b.Profiles[id] = profileRaw(refs[t.Key])
				}
			}
		}
		parts = append(parts, *b)
	}
	src := Segment{Type: "source"}
	if m.ViaBot != nil {
		src.ViaBot = displayName(m.ViaBot.Name, m.ViaBot.Username)
	}
	if o := m.ForwardOrigin; o != nil {
		src.ForwardedFrom = displayName(o.Name, o.Username)
	}
	if src.ViaBot != "" || src.ForwardedFrom != "" {
		parts = append(parts, src)
	}
	if parts == nil {
		parts = []Segment{}
	}
	return parts
}

func buttonsSegment(rows [][]Button) *Segment {
	var buttons []ButtonRef
	links := map[string]string{}
	linkIDs := map[string]string{}
	indices := map[[2]string]int{}
	for _, row := range rows {
		for _, b := range row {
			u := ""
			if b.URL != nil {
				u = *b.URL
			}
			key := [2]string{b.Text, u}
			if i, ok := indices[key]; ok {
				buttons[i].Count++
				continue
			}
			id := ""
			if u != "" {
				if existing, ok := linkIDs[u]; ok {
					id = existing
				} else {
					id = strconv.Itoa(len(links) + 1)
					links[id] = u
					linkIDs[u] = id
				}
			}
			indices[key] = len(buttons)
			buttons = append(buttons, ButtonRef{Text: b.Text, Link: id, Count: 1})
		}
	}
	if len(buttons) == 0 {
		return nil
	}
	return &Segment{Type: "buttons", Buttons: buttons, Links: links}
}

package material

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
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
	Channel       map[string]*ChannelMaterial
	Images        map[string]ImageRefs
}

const (
	ImageSenderAvatar  = "avatar:sender"
	ImageChannelAvatar = "avatar:channel"
	ImageChannelPost   = "post:channel"
)

type ChannelMaterial struct {
	Title       string
	Username    string
	Subscribers int
	Description string
	LatestPost  *ChannelPost
}

type ChannelPost struct {
	Date time.Time
	Text string
}

type channelJSON struct {
	Title       string           `json:"title"`
	Username    string           `json:"username"`
	Subscribers int              `json:"subscribers"`
	Description string           `json:"description"`
	LatestPost  *channelPostJSON `json:"latest_post"`
	Avatar      string           `json:"avatar,omitempty"`
}

type channelPostJSON struct {
	Date  string `json:"date"`
	Text  string `json:"text"`
	Image string `json:"image,omitempty"`
}

func channelRaw(channels map[string]*ChannelMaterial, block string, images map[string]ImageRefs) json.RawMessage {
	if channels == nil {
		return nil
	}
	c := channels[block]
	if c == nil {
		return json.RawMessage("null")
	}
	out := channelJSON{Title: c.Title, Username: c.Username, Subscribers: c.Subscribers, Description: c.Description,
		Avatar: images[ImageChannelAvatar].Image}
	if p := c.LatestPost; p != nil {
		out.LatestPost = &channelPostJSON{Date: p.Date.UTC().Format(time.RFC3339), Text: p.Text, Image: images[ImageChannelPost].Image}
	}
	raw, _ := json.Marshal(out)
	return raw
}

type ImageRefs struct {
	Image     string
	Last      string
	Frames    bool
	Thumbnail bool
}

type MediaItem struct {
	Type      string `json:"type"`
	FileName  string `json:"file_name,omitempty"`
	Title     string `json:"title,omitempty"`
	Performer string `json:"performer,omitempty"`
	MimeType  string `json:"mime_type,omitempty"`
	Emoji     string `json:"emoji,omitempty"`
	SetName   string `json:"set_name,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Question  string `json:"question,omitempty"`

	Image       string     `json:"image,omitempty"`
	ImageSource string     `json:"image_source,omitempty"`
	Frames      []FrameRef `json:"frames,omitempty"`
}

type FrameRef struct {
	Position string `json:"position"`
	Image    string `json:"image"`
}

func mediaItems(media []Media, images map[string]ImageRefs) []MediaItem {
	out := make([]MediaItem, len(media))
	for i, m := range media {
		out[i] = MediaItem{Type: m.Type, FileName: m.FileName, Title: m.Title, Performer: m.Performer, MimeType: m.MimeType,
			Emoji: m.Emoji, SetName: m.SetName, Duration: m.Duration, Question: m.Question}
		if images == nil {
			continue
		}
		for _, f := range m.Files {
			ref, ok := images[f.FileUniqueID]
			if !ok || ref.Image == "" {
				continue
			}
			switch {
			case ref.Frames:
				out[i].Frames = []FrameRef{{Position: "first", Image: ref.Image}}
				if ref.Last != "" {
					out[i].Frames = append(out[i].Frames, FrameRef{Position: "last", Image: ref.Last})
				}
			default:
				out[i].Image = ref.Image
				if ref.Thumbnail {
					out[i].ImageSource = "thumbnail"
				}
			}
			break
		}
	}
	return out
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
	Media         []MediaItem       `json:"media,omitempty"`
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

	Links  []bioLinkJSON `json:"links,omitempty"`
	Avatar string        `json:"avatar,omitempty"`

	PersonalChannel json.RawMessage `json:"personal_channel,omitempty"`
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
			sm.Avatar = extra.Images[ImageSenderAvatar].Image
			sm.PersonalChannel = channelRaw(extra.Channel, BlockSender, extra.Images)
			v, slot = sm, &out.Sender
		case BlockReply:
			if s.Message == nil {
				continue
			}
			slot = &out.Reply
			if r := s.Message.Reply; r != nil {
				v = replyMaterial{Sender: renderSender(r, nil), Message: segments(r, nil, nil), Quote: s.Message.Quote}
			}
		case BlockMessage:
			if s.Message == nil {
				continue
			}
			v, slot = segments(s.Message, extra.References, extra.Images), &out.Message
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
			pm.PersonalChannel = channelRaw(extra.Channel, BlockMember, extra.Images)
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

func segments(m *Message, refs map[string]*RefProfile, images map[string]ImageRefs) []Segment {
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
		parts = append(parts, Segment{Type: "media", Media: mediaItems(m.Media, images)})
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

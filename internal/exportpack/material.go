package exportpack

import (
	"bytes"
	"encoding/json"

	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
)

type outMaterial struct {
	Sender      present[matSender]      `json:"sender,omitzero"`
	Reply       present[matReply]       `json:"reply,omitzero"`
	Message     present[[]matSegment]   `json:"message,omitzero"`
	Member      present[matSender]      `json:"member,omitzero"`
	Join        present[matJoin]        `json:"join,omitzero"`
	JoinRequest present[matJoinRequest] `json:"join_request,omitzero"`
}

type matSender struct {
	Name            string              `json:"name"`
	NameLinks       []matBioLink        `json:"name_links,omitempty"`
	Username        *string             `json:"username"`
	IsBot           *bool               `json:"is_bot"`
	IsPremium       *bool               `json:"is_premium"`
	Bio             *string             `json:"bio,omitempty"`
	Description     *string             `json:"description,omitempty"`
	Links           []matBioLink        `json:"links,omitempty"`
	Avatar          string              `json:"avatar,omitempty"`
	PersonalChannel present[matChannel] `json:"personal_channel,omitzero"`
	EmojiStatusPack *matPack            `json:"emoji_status_pack,omitempty"`
}

type matPack struct {
	SetName       string       `json:"set_name"`
	SetTitle      string       `json:"set_title,omitempty"`
	SetTitleLinks []matBioLink `json:"set_title_links,omitempty"`
}

type matChannel struct {
	Title            string          `json:"title"`
	TitleLinks       []matBioLink    `json:"title_links,omitempty"`
	Username         string          `json:"username"`
	Subscribers      int             `json:"subscribers"`
	Description      string          `json:"description"`
	DescriptionLinks []matBioLink    `json:"description_links,omitempty"`
	LatestPost       *matChannelPost `json:"latest_post"`
	Avatar           string          `json:"avatar,omitempty"`
}

type matChannelPost struct {
	Date      string       `json:"date"`
	Text      string       `json:"text"`
	TextLinks []matBioLink `json:"text_links,omitempty"`
	Image     string       `json:"image,omitempty"`
}

type matRefProfile struct {
	Kind        string       `json:"kind"`
	Name        string       `json:"name"`
	Bio         *string      `json:"bio,omitempty"`
	Description *string      `json:"description,omitempty"`
	Audience    string       `json:"audience,omitempty"`
	Links       []matBioLink `json:"links,omitempty"`
}

type matBioLink struct {
	Text    string         `json:"text"`
	Profile *matRefProfile `json:"profile"`
}

type matReply struct {
	Sender  matSender    `json:"sender"`
	Message []matSegment `json:"message"`
	Quote   *string      `json:"quote,omitempty"`
}

type matSegment struct {
	Type          string                    `json:"type"`
	Text          string                    `json:"text,omitempty"`
	URL           string                    `json:"url,omitempty"`
	Source        string                    `json:"source,omitempty"`
	Media         []matMediaItem            `json:"media,omitempty"`
	Buttons       []matButtonRef            `json:"buttons,omitempty"`
	Links         map[string]string         `json:"links,omitempty"`
	ViaBot        string                    `json:"via_bot,omitempty"`
	ForwardedFrom string                    `json:"forwarded_from,omitempty"`
	Profile       present[matRefProfile]    `json:"profile,omitzero"`
	Profiles      map[string]*matRefProfile `json:"profiles,omitempty"`

	ViaBotLinks        []matBioLink `json:"via_bot_links,omitempty"`
	ForwardedFromLinks []matBioLink `json:"forwarded_from_links,omitempty"`
	TextLinks          []matBioLink `json:"text_links,omitempty"`
	Packs              []*matPack   `json:"packs,omitempty"`
}

type matMediaItem struct {
	Type           string       `json:"type"`
	FileName       string       `json:"file_name,omitempty"`
	FileNameLinks  []matBioLink `json:"file_name_links,omitempty"`
	Title          string       `json:"title,omitempty"`
	TitleLinks     []matBioLink `json:"title_links,omitempty"`
	Performer      string       `json:"performer,omitempty"`
	PerformerLinks []matBioLink `json:"performer_links,omitempty"`
	MimeType       string       `json:"mime_type,omitempty"`
	Emoji          string       `json:"emoji,omitempty"`
	SetName        string       `json:"set_name,omitempty"`

	SetTitle      string       `json:"set_title,omitempty"`
	SetTitleLinks []matBioLink `json:"set_title_links,omitempty"`

	Duration    int           `json:"duration,omitempty"`
	Question    string        `json:"question,omitempty"`
	Image       string        `json:"image,omitempty"`
	ImageSource string        `json:"image_source,omitempty"`
	Frames      []matFrameRef `json:"frames,omitempty"`
}

type matFrameRef struct {
	Position string `json:"position"`
	Image    string `json:"image"`
}

type matButtonRef struct {
	Text      string       `json:"text"`
	Link      string       `json:"link,omitempty"`
	Count     int          `json:"count"`
	TextLinks []matBioLink `json:"text_links,omitempty"`
}

type matJoin struct {
	Method         string      `json:"method"`
	InviteLinkName string      `json:"invite_link_name,omitempty"`
	AddedBy        *matAddedBy `json:"added_by,omitempty"`
}

type matAddedBy struct {
	Name     string  `json:"name"`
	Username *string `json:"username"`
}

type matJoinRequest struct {
	InviteLinkName string `json:"invite_link_name,omitempty"`
}

func (r *row) material(raw json.RawMessage) *outMaterial {
	var m outMaterial
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '{' || json.Unmarshal(t, &m) != nil {
		return nil
	}
	msg := r.snap.Message
	if s := m.Sender.V; s != nil {
		r.matSenderVar(s, nodes.VarSender)
	}
	if s := m.Member.V; s != nil {
		v := nodes.VarMember
		if r.snap.Join == nil {
			v = nodes.VarApplicant
		}
		r.matSenderVar(s, v)
	}
	if rp := m.Reply.V; rp != nil {
		r.matSenderVar(&rp.Sender, nodes.VarReplySender)
		var reply *material.Message
		if msg != nil {
			reply = msg.Reply
		}
		r.matSegments(rp.Message, reply)
		rp.Quote = r.textPtr(rp.Quote)
	}
	if ms := m.Message.V; ms != nil {
		r.matSegments(*ms, msg)
	}
	if j := m.Join.V; j != nil {
		j.InviteLinkName = r.snapInviteName(j.InviteLinkName)
		if a := j.AddedBy; a != nil && r.snap.Join != nil {
			who := personIdent(r.snap.Join.Actor)
			a.Name = r.nameOf(who, a.Name)
			a.Username = r.usernameOf(who, a.Username)
		} else if a != nil {
			a.Name = r.text(a.Name)
		}
	}
	if j := m.JoinRequest.V; j != nil {
		j.InviteLinkName = r.snapInviteName(j.InviteLinkName)
	}
	return &m
}

func (r *row) matSenderVar(s *matSender, v string) {
	who, isGroup, found := r.whoOf(v)
	r.matSender(s, who, isGroup, found)
}

func (r *row) matSender(s *matSender, who ident, isGroup, found bool) {
	switch {
	case isGroup:
		s.Name = r.groupName(s.Name)
		s.Username = r.groupUsername(s.Username)
	case found:
		s.Name = r.nameOf(who, s.Name)
		s.Username = r.usernameOf(who, s.Username)
	default:
		s.Name = r.text(s.Name)
	}
	s.NameLinks = r.matLinks(s.NameLinks)
	s.EmojiStatusPack = r.matPack(s.EmojiStatusPack)
	if r.on(optProfiles) {
		s.Bio, s.Description, s.Links, s.Avatar, s.PersonalChannel = nil, nil, nil, "", present[matChannel]{}
		return
	}
	s.Bio = r.textPtr(s.Bio)
	s.Description = r.textPtr(s.Description)
	r.matBioLinks(s.Links)
	if c := s.PersonalChannel.V; c != nil {
		c.Title = r.text(c.Title)
		c.Username = r.text(c.Username)
		c.Description = r.text(c.Description)
		c.TitleLinks, c.DescriptionLinks = r.matLinks(c.TitleLinks), r.matLinks(c.DescriptionLinks)
		if p := c.LatestPost; p != nil {
			p.Text = r.text(p.Text)
			p.TextLinks = r.matLinks(p.TextLinks)
		}
	}
}

func (r *row) matLinks(ls []matBioLink) []matBioLink {
	if r.on(optProfiles) {
		return nil
	}
	r.matBioLinks(ls)
	return ls
}

func (r *row) matPack(p *matPack) *matPack {
	if p == nil {
		return nil
	}
	p.SetName = r.text(p.SetName)
	if r.on(optProfiles) {
		p.SetTitle, p.SetTitleLinks = "", nil
		return p
	}
	p.SetTitle = r.text(p.SetTitle)
	r.matBioLinks(p.SetTitleLinks)
	return p
}

func (r *row) matBioLinks(ls []matBioLink) {
	for i := range ls {
		ls[i].Text = r.text(ls[i].Text)
		r.matRefProfile(ls[i].Profile)
	}
}

func (r *row) matRefProfile(p *matRefProfile) {
	if p == nil {
		return
	}
	p.Name = r.text(p.Name)
	p.Bio = r.textPtr(p.Bio)
	p.Description = r.textPtr(p.Description)
	p.Audience = r.text(p.Audience)
	r.matBioLinks(p.Links)
}

func (r *row) displayName(p ident, name string, username *string) string {
	n, u := r.nameOf(p, name), r.usernameOf(p, username)
	if u != nil && *u != "" {
		return n + " (@" + *u + ")"
	}
	return n
}

func (r *row) matSegments(ss []matSegment, src *material.Message) {
	for i := range ss {
		s := &ss[i]
		s.Text = r.text(s.Text)
		s.URL = r.link(s.URL)
		for k, u := range s.Links {
			s.Links[k] = r.link(u)
		}
		switch {
		case s.ViaBot == "":
		case src != nil && src.ViaBot != nil && r.on(optNames):
			s.ViaBot = r.displayName(personIdent(*src.ViaBot), src.ViaBot.Name, src.ViaBot.Username)
		default:
			s.ViaBot = r.text(s.ViaBot)
		}
		switch {
		case s.ForwardedFrom == "":
		case src != nil && src.ForwardOrigin != nil && r.on(optNames):
			o := src.ForwardOrigin
			s.ForwardedFrom = r.displayName(originIdent(*o), o.Name, o.Username)
		default:
			s.ForwardedFrom = r.text(s.ForwardedFrom)
		}
		s.ViaBotLinks, s.ForwardedFromLinks, s.TextLinks = r.matLinks(s.ViaBotLinks), r.matLinks(s.ForwardedFromLinks), r.matLinks(s.TextLinks)
		for j := range s.Packs {
			s.Packs[j] = r.matPack(s.Packs[j])
		}
		if r.on(optProfiles) {
			s.Profile, s.Profiles = present[matRefProfile]{}, nil
		} else {
			r.matRefProfile(s.Profile.V)
			for _, p := range s.Profiles {
				r.matRefProfile(p)
			}
		}
		for j := range s.Media {
			md := &s.Media[j]
			md.FileName = r.text(md.FileName)
			md.Title = r.text(md.Title)
			md.Performer = r.text(md.Performer)
			md.FileNameLinks, md.TitleLinks, md.PerformerLinks = r.matLinks(md.FileNameLinks), r.matLinks(md.TitleLinks), r.matLinks(md.PerformerLinks)
			md.SetName = r.text(md.SetName)
			if r.on(optProfiles) {
				md.SetTitle, md.SetTitleLinks = "", nil
			} else {
				md.SetTitle = r.text(md.SetTitle)
				r.matBioLinks(md.SetTitleLinks)
			}
			md.Question = r.text(md.Question)
		}
		for j := range s.Buttons {
			s.Buttons[j].Text = r.text(s.Buttons[j].Text)
			s.Buttons[j].TextLinks = r.matLinks(s.Buttons[j].TextLinks)
		}
	}
}

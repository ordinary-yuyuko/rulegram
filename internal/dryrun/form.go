package dryrun

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
)

const (
	MaxFormText    = 4096
	MaxFormButtons = 20
	MaxUploads     = 4
	MaxUploadBytes = 4 << 20
)

type FormPerson struct {
	Name      string `json:"name"`
	Username  string `json:"username,omitempty"`
	IsBot     bool   `json:"is_bot,omitempty"`
	IsPremium bool   `json:"is_premium,omitempty"`
	Bio       string `json:"bio,omitempty"`
}

type FormButton struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

type FormMessage struct {
	Text      string       `json:"text,omitempty"`
	Buttons   []FormButton `json:"buttons,omitempty"`
	Forwarded bool         `json:"forwarded,omitempty"`
}

type FormReply struct {
	Text   string      `json:"text,omitempty"`
	Sender *FormPerson `json:"sender,omitempty"`
}

type Form struct {
	Message        *FormMessage `json:"message,omitempty"`
	Sender         *FormPerson  `json:"sender,omitempty"`
	Reply          *FormReply   `json:"reply,omitempty"`
	Member         *FormPerson  `json:"member,omitempty"`
	Method         string       `json:"method,omitempty"`
	InviteLinkName string       `json:"invite_link_name,omitempty"`
	Applicant      *FormPerson  `json:"applicant,omitempty"`
	Bio            string       `json:"bio,omitempty"`
}

type FieldError struct {
	Field string
	Code  string
}

type FormError struct{ Fields []FieldError }

func (e *FormError) Error() string {
	var b strings.Builder
	b.WriteString("sample_invalid")
	for _, f := range e.Fields {
		b.WriteString(" [" + f.Field + " " + f.Code + "]")
	}
	return b.String()
}

type Upload struct {
	FileUniqueID string
	Image        imaging.Image
	Status       imaging.Status
}

type FormResult struct {
	Snapshot material.Snapshot
	Bio      string
	Uploads  []Upload
}

func bad(field, code string) error {
	return &FormError{Fields: []FieldError{{Field: field, Code: code}}}
}

func FormSnapshot(event string, f Form, images [][]byte, chat material.Chat, now time.Time) (FormResult, error) {
	if event != material.EventMessage && len(images) > 0 {
		return FormResult{}, bad("images", "not_allowed")
	}
	out := FormResult{Snapshot: material.Snapshot{V: material.SchemaVersion, Event: event, Chat: chat}}
	date := int(now.Unix())
	switch event {
	case material.EventMessage:
		m, err := formMessage(f, images, date, &out)
		if err != nil {
			return FormResult{}, err
		}
		out.Snapshot.Message = m
	case material.EventMemberJoin:
		if f.Member == nil {
			return FormResult{}, bad("member", "required")
		}
		p, err := person("member", *f.Member)
		if err != nil {
			return FormResult{}, err
		}
		j := &material.Join{Date: date, Member: p, Actor: p}
		switch f.Method {
		case material.JoinBySelf:
		case material.JoinByInviteLink:
			j.InviteLink = &material.InviteLink{Name: f.InviteLinkName}
		case material.JoinByRequest:
			j.ViaJoinRequest = true
			j.InviteLink = inviteLink(f.InviteLinkName)
		case material.JoinByAdded:
			// 手填的成员 ID 是 0，拉人的群管理员必须是另一个 ID，JoinMethod 才认得出「被拉进来」。
			j.Actor = material.Person{ID: -1}
		default:
			return FormResult{}, bad("method", "invalid_value")
		}
		out.Snapshot.Join = j
		out.Bio = f.Member.Bio
	case material.EventJoinRequest:
		if f.Applicant == nil {
			return FormResult{}, bad("applicant", "required")
		}
		p, err := person("applicant", *f.Applicant)
		if err != nil {
			return FormResult{}, err
		}
		out.Snapshot.JoinRequest = &material.JoinRequest{Date: date, Applicant: p, Bio: f.Bio, InviteLink: inviteLink(f.InviteLinkName)}
		out.Bio = f.Bio
	default:
		return FormResult{}, bad("event", "invalid_value")
	}
	return out, nil
}

func formMessage(f Form, images [][]byte, date int, out *FormResult) (*material.Message, error) {
	if f.Message == nil {
		return nil, bad("message", "required")
	}
	if f.Sender == nil {
		return nil, bad("sender", "required")
	}
	if utf8.RuneCountInString(f.Message.Text) > MaxFormText {
		return nil, bad("message.text", "too_long")
	}
	if len(f.Message.Buttons) > MaxFormButtons {
		return nil, bad("message.buttons", "too_many")
	}
	if len(images) > MaxUploads {
		return nil, bad("images", "too_many")
	}
	for i, b := range images {
		if len(b) > MaxUploadBytes {
			return nil, bad("images["+strconv.Itoa(i)+"]", "too_large")
		}
	}
	from, err := person("sender", *f.Sender)
	if err != nil {
		return nil, err
	}
	m := &material.Message{Date: date, From: &from}
	if len(images) > 0 {
		m.Caption = material.OptString(f.Message.Text)
	} else {
		m.Text = material.OptString(f.Message.Text)
	}
	for _, b := range f.Message.Buttons {
		btn := material.Button{Text: b.Text}
		if b.URL != "" {
			u := b.URL
			btn.URL = &u
		}
		m.Buttons = append(m.Buttons, []material.Button{btn})
	}
	if f.Message.Forwarded {
		m.ForwardOrigin = &material.Origin{Type: "hidden_user", Name: from.Name}
	}
	if r := f.Reply; r != nil {
		reply := &material.Message{Date: date, Text: material.OptString(r.Text)}
		if r.Sender != nil {
			rp, err := person("reply.sender", FormPerson{Name: r.Sender.Name, Username: r.Sender.Username, IsBot: r.Sender.IsBot, IsPremium: r.Sender.IsPremium})
			if err != nil {
				return nil, err
			}
			reply.From = &rp
		}
		m.Reply = reply
	}
	for i, b := range images {
		id := "upload:" + strconv.Itoa(i)
		img, st := imaging.Normalize(b)
		m.Media = append(m.Media, material.Media{Type: "photo", Files: []material.File{{
			Role: material.RoleOriginal, FileID: id, FileUniqueID: id, Width: img.Width, Height: img.Height, Bytes: int64(len(b)),
		}}})
		out.Uploads = append(out.Uploads, Upload{FileUniqueID: id, Image: img, Status: st})
	}
	out.Bio = f.Sender.Bio
	return m, nil
}

func person(field string, p FormPerson) (material.Person, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return material.Person{}, bad(field+".name", "required")
	}
	out := material.Person{Name: name, IsBot: p.IsBot, IsPremium: p.IsPremium}
	if u := strings.TrimPrefix(strings.TrimSpace(p.Username), "@"); u != "" {
		out.Username = &u
	}
	return out, nil
}

func inviteLink(name string) *material.InviteLink {
	if name == "" {
		return nil
	}
	return &material.InviteLink{Name: name}
}

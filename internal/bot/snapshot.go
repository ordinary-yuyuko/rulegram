package bot

import (
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func ordinaryMessage(m *models.Message) bool {
	return m.Text != "" || m.Caption != "" ||
		len(m.Photo) > 0 || m.Video != nil || m.Animation != nil || m.Audio != nil || m.Voice != nil ||
		m.Document != nil || m.Sticker != nil || m.VideoNote != nil || m.Story != nil || m.PaidMedia != nil ||
		m.LivePhoto != nil || m.Poll != nil || m.Contact != nil || m.Location != nil || m.Venue != nil ||
		m.Dice != nil || m.Game != nil
}

func messageSnapshot(chat models.Chat, m *models.Message) (material.Snapshot, bool) {
	if m == nil || !ordinaryMessage(m) {
		return material.Snapshot{}, false
	}
	msg := snapshotMessage(m)
	// 话题里每条消息的 reply_to_message 都指向话题的建立消息（服务消息），
	// 所以被回复的消息也要过普通消息的白名单，否则话题里每条消息都带一个无意义的「回复」。
	if r := m.ReplyToMessage; r != nil && ordinaryMessage(r) {
		msg.Reply = snapshotMessage(r)
	}
	return material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: snapshotChat(chat), Message: msg}, true
}

func joinSnapshot(chat models.Chat, u *models.ChatMemberUpdated) material.Snapshot {
	j := &material.Join{
		Date:                    u.Date,
		Actor:                   snapshotPerson(u.From),
		ViaJoinRequest:          u.ViaJoinRequest,
		ViaChatFolderInviteLink: u.ViaChatFolderInviteLink,
	}
	if member := telegram.MemberUser(u.NewChatMember); member != nil {
		j.Member = snapshotPerson(*member)
	}
	if l := u.InviteLink; l != nil {
		j.InviteLink = &material.InviteLink{Name: l.Name, Creator: snapshotPerson(l.Creator)}
	}
	return material.Snapshot{V: material.SchemaVersion, Event: material.EventMemberJoin, Chat: snapshotChat(chat), Join: j}
}

func joinRequestSnapshot(chat models.Chat, r *models.ChatJoinRequest) material.Snapshot {
	jr := &material.JoinRequest{Date: r.Date, Applicant: snapshotPerson(r.From), Bio: r.Bio}
	if l := r.InviteLink; l != nil {
		jr.InviteLink = &material.InviteLink{Name: l.Name, Creator: snapshotPerson(l.Creator)}
	}
	return material.Snapshot{V: material.SchemaVersion, Event: material.EventJoinRequest, Chat: snapshotChat(chat), JoinRequest: jr}
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func snapshotPerson(u models.User) material.Person {
	return material.Person{
		ID:        u.ID,
		Name:      strings.TrimSpace(u.FirstName + " " + u.LastName),
		Username:  optString(u.Username),
		IsBot:     u.IsBot,
		IsPremium: u.IsPremium,
	}
}

func snapshotChat(c models.Chat) material.Chat {
	return material.Chat{ID: c.ID, Type: string(c.Type), Title: c.Title, Username: optString(c.Username)}
}

func snapshotEntities(es []models.MessageEntity) []material.Entity {
	out := make([]material.Entity, 0, len(es))
	for _, e := range es {
		me := material.Entity{Type: string(e.Type), Offset: e.Offset, Length: e.Length, URL: e.URL, CustomEmojiID: e.CustomEmojiID}
		if e.User != nil {
			p := snapshotPerson(*e.User)
			me.User = &p
		}
		out = append(out, me)
	}
	return out
}

func snapshotMessage(m *models.Message) *material.Message {
	msg := &material.Message{
		ID:                 m.ID,
		Date:               m.Date,
		EditDate:           m.EditDate,
		IsAutomaticForward: m.IsAutomaticForward,
		Text:               material.OptString(m.Text),
		Entities:           snapshotEntities(m.Entities),
		Caption:            material.OptString(m.Caption),
		CaptionEntities:    snapshotEntities(m.CaptionEntities),
		Media:              snapshotMedia(m),
		Buttons:            snapshotButtons(m.ReplyMarkup),
		ForwardOrigin:      snapshotOrigin(m.ForwardOrigin),
	}
	// 有 SenderChat 时 From 是 @GroupAnonymousBot 或 777000 这类占位账号，照样记下，
	// 但判断发送者时不能看它（见 Snapshot.Sender），否则匿名群管理员会被当成 bot 排除。
	if m.From != nil {
		p := snapshotPerson(*m.From)
		msg.From = &p
	}
	if m.SenderChat != nil {
		c := snapshotChat(*m.SenderChat)
		msg.SenderChat = &c
	}
	if m.ViaBot != nil {
		p := snapshotPerson(*m.ViaBot)
		msg.ViaBot = &p
	}
	if m.Quote != nil {
		msg.Quote = &m.Quote.Text
	}
	return msg
}

func snapshotMedia(m *models.Message) []material.Media {
	out := []material.Media{}
	if a := m.Audio; a != nil {
		out = append(out, material.Media{Type: "audio", FileName: a.FileName, Title: a.Title, Performer: a.Performer, MimeType: a.MimeType, Duration: a.Duration})
	}
	if v := m.Voice; v != nil {
		out = append(out, material.Media{Type: "voice", MimeType: v.MimeType, Duration: v.Duration})
	}
	if v := m.Video; v != nil {
		out = append(out, material.Media{Type: "video", FileName: v.FileName, MimeType: v.MimeType, Duration: v.Duration})
	}
	if a := m.Animation; a != nil {
		out = append(out, material.Media{Type: "animation", FileName: a.FileName, MimeType: a.MimeType, Duration: a.Duration,
			Files: withThumbnail(file(a.FileID, a.FileUniqueID, a.Width, a.Height, a.FileSize), a.Thumbnail)})
	}
	if d := m.Document; d != nil {
		md := material.Media{Type: "document", FileName: d.FileName, MimeType: d.MimeType}
		// Telegram 给每条动图同时填 animation 和 document，两条都带文件同一张图会取两次。
		// 镜像出来的 document 条目不能去掉，去掉会改变四项增强都关着时的材料。
		if d.MimeType == "image/gif" && m.Animation == nil {
			md.Files = withThumbnail(file(d.FileID, d.FileUniqueID, 0, 0, d.FileSize), d.Thumbnail)
		}
		out = append(out, md)
	}
	if s := m.Sticker; s != nil {
		ms := material.Media{Type: "sticker", Emoji: s.Emoji, SetName: s.SetName,
			Files: withThumbnail(file(s.FileID, s.FileUniqueID, s.Width, s.Height, int64(s.FileSize)), s.Thumbnail)}
		switch {
		case s.IsAnimated:
			ms.Format = material.StickerAnimated
		case s.IsVideo:
			ms.Format = material.StickerVideo
		}
		out = append(out, ms)
	}
	if len(m.Photo) > 0 {
		mp := material.Media{Type: "photo"}
		for _, p := range m.Photo {
			mp.Files = append(mp.Files, file(p.FileID, p.FileUniqueID, p.Width, p.Height, int64(p.FileSize))...)
		}
		out = append(out, mp)
	}
	if v := m.VideoNote; v != nil {
		out = append(out, material.Media{Type: "video_note", Duration: v.Duration})
	}
	if p := m.Poll; p != nil {
		out = append(out, material.Media{Type: "poll", Question: p.Question})
	}
	if v := m.Venue; v != nil {
		out = append(out, material.Media{Type: "venue", Title: v.Title})
	}
	for _, k := range []struct {
		present bool
		kind    string
	}{
		{m.Story != nil, "story"}, {m.PaidMedia != nil, "paid_media"}, {m.LivePhoto != nil, "live_photo"},
		{m.Contact != nil, "contact"}, {m.Location != nil, "location"}, {m.Dice != nil, "dice"}, {m.Game != nil, "game"},
	} {
		if k.present {
			out = append(out, material.Media{Type: k.kind})
		}
	}
	return out
}

func file(id, uniqueID string, w, h int, size int64) []material.File {
	if id == "" {
		return nil
	}
	return []material.File{{Role: material.RoleOriginal, FileID: id, FileUniqueID: uniqueID, Width: w, Height: h, Bytes: size}}
}

func withThumbnail(files []material.File, t *models.PhotoSize) []material.File {
	if files == nil || t == nil || t.FileID == "" {
		return files
	}
	return append(files, material.File{Role: material.RoleThumbnail, FileID: t.FileID, FileUniqueID: t.FileUniqueID,
		Width: t.Width, Height: t.Height, Bytes: int64(t.FileSize)})
}

func snapshotButtons(markup *models.InlineKeyboardMarkup) [][]material.Button {
	out := [][]material.Button{}
	if markup == nil {
		return out
	}
	for _, row := range markup.InlineKeyboard {
		r := make([]material.Button, 0, len(row))
		for _, b := range row {
			url := b.URL
			if url == "" && b.WebApp != nil {
				url = b.WebApp.URL
			}
			r = append(r, material.Button{Text: b.Text, URL: optString(url)})
		}
		out = append(out, r)
	}
	return out
}

func snapshotOrigin(o *models.MessageOrigin) *material.Origin {
	if o == nil {
		return nil
	}
	switch o.Type {
	case models.MessageOriginTypeUser:
		if o.MessageOriginUser != nil {
			u := o.MessageOriginUser.SenderUser
			return &material.Origin{Type: "user", Name: strings.TrimSpace(u.FirstName + " " + u.LastName), Username: optString(u.Username)}
		}
	case models.MessageOriginTypeHiddenUser:
		if o.MessageOriginHiddenUser != nil {
			return &material.Origin{Type: "hidden_user", Name: o.MessageOriginHiddenUser.SenderUserName}
		}
	case models.MessageOriginTypeChat:
		if o.MessageOriginChat != nil {
			c := o.MessageOriginChat.SenderChat
			return &material.Origin{Type: "chat", Name: c.Title, Username: optString(c.Username)}
		}
	case models.MessageOriginTypeChannel:
		if o.MessageOriginChannel != nil {
			c := o.MessageOriginChannel.Chat
			return &material.Origin{Type: "channel", Name: c.Title, Username: optString(c.Username)}
		}
	}
	return nil
}

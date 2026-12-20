package bot

import (
	"reflect"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

var testChat = models.Chat{ID: -1001, Type: models.ChatTypeSupergroup, Title: "群"}

func sptr(s string) *string { return &s }

func TestMessageSnapshotRejectsServiceMessages(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  models.Message
	}{
		{"new members", models.Message{NewChatMembers: []models.User{{ID: 2}}}},
		{"left member", models.Message{LeftChatMember: &models.User{ID: 2}}},
		{"pinned", models.Message{PinnedMessage: &models.MaybeInaccessibleMessage{Message: &models.Message{Text: "x"}}}},
		{"new title", models.Message{NewChatTitle: "t"}},
		{"migrate", models.Message{MigrateToChatID: -1002}},
		{"topic created", models.Message{ForumTopicCreated: &models.ForumTopicCreated{Name: "t"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := messageSnapshot(testChat, &tc.msg); ok {
				t.Fatal("service message accepted")
			}
		})
	}
}

func TestMessageSnapshotMedia(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  models.Message
		want material.Media
	}{
		{"photo", models.Message{Photo: []models.PhotoSize{{FileID: "f"}}}, material.Media{Type: "photo"}},
		{"video", models.Message{Video: &models.Video{FileID: "f", FileName: "v.mp4", MimeType: "video/mp4", Duration: 3}}, material.Media{Type: "video", FileName: "v.mp4", MimeType: "video/mp4", Duration: 3}},
		{"animation", models.Message{Animation: &models.Animation{FileName: "a.gif", MimeType: "image/gif", Duration: 2}}, material.Media{Type: "animation", FileName: "a.gif", MimeType: "image/gif", Duration: 2}},
		{"audio", models.Message{Audio: &models.Audio{Title: "T", Performer: "P", FileName: "a.mp3", MimeType: "audio/mpeg", Duration: 9}}, material.Media{Type: "audio", Title: "T", Performer: "P", FileName: "a.mp3", MimeType: "audio/mpeg", Duration: 9}},
		{"voice", models.Message{Voice: &models.Voice{MimeType: "audio/ogg", Duration: 4}}, material.Media{Type: "voice", MimeType: "audio/ogg", Duration: 4}},
		{"document", models.Message{Document: &models.Document{FileName: "a.pdf", MimeType: "application/pdf"}}, material.Media{Type: "document", FileName: "a.pdf", MimeType: "application/pdf"}},
		{"sticker", models.Message{Sticker: &models.Sticker{Emoji: "🙂", SetName: "set"}}, material.Media{Type: "sticker", Emoji: "🙂", SetName: "set"}},
		{"video_note", models.Message{VideoNote: &models.VideoNote{Duration: 5}}, material.Media{Type: "video_note", Duration: 5}},
		{"poll", models.Message{Poll: &models.Poll{Question: "Q?"}}, material.Media{Type: "poll", Question: "Q?"}},
		{"venue", models.Message{Venue: &models.Venue{Title: "Cafe"}}, material.Media{Type: "venue", Title: "Cafe"}},
		{"story", models.Message{Story: &models.Story{}}, material.Media{Type: "story"}},
		{"paid_media", models.Message{PaidMedia: &models.PaidMediaInfo{}}, material.Media{Type: "paid_media"}},
		{"live_photo", models.Message{LivePhoto: &models.LivePhoto{}}, material.Media{Type: "live_photo"}},
		{"contact", models.Message{Contact: &models.Contact{}}, material.Media{Type: "contact"}},
		{"location", models.Message{Location: &models.Location{}}, material.Media{Type: "location"}},
		{"dice", models.Message{Dice: &models.Dice{}}, material.Media{Type: "dice"}},
		{"game", models.Message{Game: &models.Game{}}, material.Media{Type: "game"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ok := messageSnapshot(testChat, &tc.msg)
			if !ok {
				t.Fatal("not ordinary")
			}
			if want := []material.Media{tc.want}; !reflect.DeepEqual(s.Message.Media, want) {
				t.Fatalf("media = %+v, want %+v", s.Message.Media, want)
			}
		})
	}
}

func TestMessageSnapshotButtons(t *testing.T) {
	m := models.Message{Text: "x", ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: "url", URL: "https://t.me/x", WebApp: &models.WebAppInfo{URL: "https://ignored.test"}},
		{Text: "app", WebApp: &models.WebAppInfo{URL: "https://app.test"}},
		{Text: "cb", CallbackData: "opaque"},
	}}}}
	s, _ := messageSnapshot(testChat, &m)
	want := [][]material.Button{{{Text: "url", URL: sptr("https://t.me/x")}, {Text: "app", URL: sptr("https://app.test")}, {Text: "cb"}}}
	if !reflect.DeepEqual(s.Message.Buttons, want) {
		t.Fatalf("buttons = %+v", s.Message.Buttons)
	}
}

func TestMessageSnapshotForwardOrigin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		origin models.MessageOrigin
		want   material.Origin
	}{
		{"user", models.MessageOrigin{Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{SenderUser: models.User{FirstName: "A", LastName: "B", Username: "ab"}}}, material.Origin{Type: "user", Name: "A B", Username: sptr("ab")}},
		{"hidden_user", models.MessageOrigin{Type: models.MessageOriginTypeHiddenUser, MessageOriginHiddenUser: &models.MessageOriginHiddenUser{SenderUserName: "Ghost"}}, material.Origin{Type: "hidden_user", Name: "Ghost"}},
		{"chat", models.MessageOrigin{Type: models.MessageOriginTypeChat, MessageOriginChat: &models.MessageOriginChat{SenderChat: models.Chat{Title: "G"}}}, material.Origin{Type: "chat", Name: "G"}},
		{"channel", models.MessageOrigin{Type: models.MessageOriginTypeChannel, MessageOriginChannel: &models.MessageOriginChannel{Chat: models.Chat{Title: "Some Channel", Username: "somechan"}}}, material.Origin{Type: "channel", Name: "Some Channel", Username: sptr("somechan")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := messageSnapshot(testChat, &models.Message{Text: "x", ForwardOrigin: &tc.origin})
			if !reflect.DeepEqual(*s.Message.ForwardOrigin, tc.want) {
				t.Fatalf("origin = %+v", *s.Message.ForwardOrigin)
			}
		})
	}
}

func TestMessageSnapshotReply(t *testing.T) {
	topic := &models.Message{ID: 1, ForumTopicCreated: &models.ForumTopicCreated{Name: "t"}}
	s, ok := messageSnapshot(testChat, &models.Message{ID: 2, Text: "x", ReplyToMessage: topic})
	if !ok || s.Message.Reply != nil {
		t.Fatalf("reply to topic creation = %+v", s.Message.Reply)
	}
	inner := &models.Message{ID: 0, Text: "deep"}
	orig := &models.Message{ID: 3, Text: "原文", From: &models.User{ID: 9, FirstName: "Carol"}, ReplyToMessage: inner}
	s, _ = messageSnapshot(testChat, &models.Message{ID: 4, Text: "x", ReplyToMessage: orig, Quote: &models.TextQuote{Text: "原"},
		ExternalReply: &models.ExternalReplyInfo{}, ReplyToStory: &models.Story{}})
	r := s.Message.Reply
	if r == nil || r.ID != 3 || r.Text != "原文" || r.From.Name != "Carol" || r.Reply != nil {
		t.Fatalf("reply = %+v", r)
	}
	if s.Message.Quote == nil || *s.Message.Quote != "原" {
		t.Fatal("quote missing")
	}
}

func TestMessageSnapshotSenderChat(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  models.Message
		chat int64
	}{
		{"anonymous admin", models.Message{Text: "x", From: &models.User{ID: 1087968824, IsBot: true, FirstName: "Group", Username: "GroupAnonymousBot"}, SenderChat: &testChat}, testChat.ID},
		{"linked channel", models.Message{Text: "x", IsAutomaticForward: true, From: &models.User{ID: 777000, FirstName: "Telegram"}, SenderChat: &models.Chat{ID: -100500, Type: models.ChatTypeChannel, Title: "Chan", Username: "chan"}}, -100500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ok := messageSnapshot(testChat, &tc.msg)
			if !ok {
				t.Fatal("not ordinary")
			}
			if s.Message.From == nil || s.Message.From.ID != tc.msg.From.ID {
				t.Fatal("from must still be recorded")
			}
			p, c := s.Sender()
			if p != nil || c == nil || c.ID != tc.chat {
				t.Fatalf("sender = %+v %+v", p, c)
			}
		})
	}
}

func TestMessageSnapshotFields(t *testing.T) {
	m := models.Message{ID: 42, Date: 100, EditDate: 200, From: &models.User{ID: 111, FirstName: " Alice ", Username: "alice", IsPremium: true},
		Text: "看看 这个", Entities: []models.MessageEntity{{Type: models.MessageEntityTypeTextLink, Offset: 3, Length: 2, URL: "https://example.com"}},
		ViaBot: &models.User{ID: 5, FirstName: "Helper", Username: "helperbot", IsBot: true}}
	s, ok := messageSnapshot(testChat, &m)
	if !ok || s.V != material.SchemaVersion || s.Event != material.EventMessage || s.Chat.ID != testChat.ID || s.Chat.Type != "supergroup" {
		t.Fatalf("snapshot = %+v", s)
	}
	got := s.Message
	if got.ID != 42 || got.Date != 100 || got.EditDate != 200 || got.From.Name != "Alice" || *got.From.Username != "alice" || !got.From.IsPremium ||
		len(got.Entities) != 1 || got.Entities[0].URL != "https://example.com" || got.ViaBot.Name != "Helper" {
		t.Fatalf("message = %+v", got)
	}
}

func TestJoinSnapshot(t *testing.T) {
	bob := models.User{ID: 222, FirstName: "Bob", IsPremium: true}
	admin := models.User{ID: 111, FirstName: "Alice", Username: "alice"}
	u := &models.ChatMemberUpdated{
		Chat: testChat, From: admin, Date: 77,
		OldChatMember:  models.ChatMember{Type: models.ChatMemberTypeLeft, Left: &models.ChatMemberLeft{User: &bob}},
		NewChatMember:  models.ChatMember{Type: models.ChatMemberTypeMember, Member: &models.ChatMemberMember{User: &bob}},
		InviteLink:     &models.ChatInviteLink{Name: "春季活动", Creator: admin},
		ViaJoinRequest: true,
	}
	s := joinSnapshot(testChat, u)
	j := s.Join
	if s.Event != material.EventMemberJoin || j == nil || j.Date != 77 || j.Member.ID != 222 || j.Member.Username != nil || !j.Member.IsPremium ||
		j.Actor.ID != 111 || j.InviteLink == nil || j.InviteLink.Name != "春季活动" || j.InviteLink.Creator.ID != 111 || !j.ViaJoinRequest {
		t.Fatalf("join = %+v", j)
	}
	if material.JoinMethod(*j) != material.JoinByRequest {
		t.Fatal("approved join request must be join_request")
	}
}

func TestJoinRequestSnapshot(t *testing.T) {
	zhang := models.User{ID: 201, FirstName: "张三"}
	s := joinRequestSnapshot(testChat, &models.ChatJoinRequest{Chat: testChat, From: zhang, Date: 77, Bio: "代发广告",
		InviteLink: &models.ChatInviteLink{Name: "官网", Creator: models.User{ID: 111, FirstName: "Alice"}}})
	r := s.JoinRequest
	if s.Event != material.EventJoinRequest || s.Chat.ID != testChat.ID || r == nil || r.Date != 77 || r.Applicant.ID != 201 || r.Applicant.Name != "张三" ||
		r.Bio != "代发广告" || r.InviteLink == nil || r.InviteLink.Name != "官网" || r.InviteLink.Creator.ID != 111 || s.Message != nil || s.Join != nil {
		t.Fatalf("snapshot = %+v", s)
	}
	s = joinRequestSnapshot(testChat, &models.ChatJoinRequest{Chat: testChat, From: zhang})
	if s.JoinRequest.InviteLink != nil || s.JoinRequest.Bio != "" {
		t.Fatalf("bare request = %+v", s.JoinRequest)
	}
}

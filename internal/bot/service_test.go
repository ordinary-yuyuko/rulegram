package bot

import (
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/groups"
)

func TestServiceKind(t *testing.T) {
	u := &models.User{ID: 1}
	cases := []struct {
		name string
		m    *models.Message
		want string
	}{
		{"new_chat_members", &models.Message{NewChatMembers: []models.User{*u}}, groups.ServiceJoin},
		{"left_chat_member", &models.Message{LeftChatMember: u}, groups.ServiceLeave},
		{"pinned_message", &models.Message{PinnedMessage: &models.MaybeInaccessibleMessage{}}, groups.ServicePin},
		{"new_chat_title", &models.Message{NewChatTitle: "T"}, groups.ServiceChatInfo},
		{"new_chat_photo", &models.Message{NewChatPhoto: []models.PhotoSize{{FileID: "p"}}}, groups.ServiceChatInfo},
		{"delete_chat_photo", &models.Message{DeleteChatPhoto: true}, groups.ServiceChatInfo},
		{"video_chat_scheduled", &models.Message{VideoChatScheduled: &models.VideoChatScheduled{}}, groups.ServiceVideoChat},
		{"video_chat_started", &models.Message{VideoChatStarted: &models.VideoChatStarted{}}, groups.ServiceVideoChat},
		{"video_chat_ended", &models.Message{VideoChatEnded: &models.VideoChatEnded{}}, groups.ServiceVideoChat},
		{"video_chat_participants_invited", &models.Message{VideoChatParticipantsInvited: &models.VideoChatParticipantsInvited{}}, groups.ServiceVideoChat},
		{"message_auto_delete_timer_changed", &models.Message{MessageAutoDeleteTimerChanged: &models.MessageAutoDeleteTimerChanged{}}, groups.ServiceAutoDeleteTimer},
		{"text", &models.Message{Text: "hi"}, ""},
		{"photo", &models.Message{Photo: []models.PhotoSize{{FileID: "p"}}}, ""},
		{"nil", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := serviceKind(c.m)
			if got != c.want || ok != (c.want != "") {
				t.Fatalf("serviceKind = %q, %v; want %q", got, ok, c.want)
			}
		})
	}
}

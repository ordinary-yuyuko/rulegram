package bot

import (
	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/groups"
)

func serviceKind(m *models.Message) (string, bool) {
	switch {
	case m == nil:
		return "", false
	case len(m.NewChatMembers) > 0:
		return groups.ServiceJoin, true
	case m.LeftChatMember != nil:
		return groups.ServiceLeave, true
	case m.PinnedMessage != nil:
		return groups.ServicePin, true
	case m.NewChatTitle != "" || len(m.NewChatPhoto) > 0 || m.DeleteChatPhoto:
		return groups.ServiceChatInfo, true
	case m.VideoChatScheduled != nil || m.VideoChatStarted != nil || m.VideoChatEnded != nil || m.VideoChatParticipantsInvited != nil:
		return groups.ServiceVideoChat, true
	case m.MessageAutoDeleteTimerChanged != nil:
		return groups.ServiceAutoDeleteTimer, true
	}
	return "", false
}

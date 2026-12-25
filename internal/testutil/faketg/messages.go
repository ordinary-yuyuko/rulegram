package faketg

import (
	"time"

	"github.com/go-telegram/bot/models"
)

func (s *Server) SetUserBio(userID int64, bio string) {
	s.withLock(func() { s.bios[userID] = bio })
}

func (s *Server) SetChatDescription(chatID int64, desc string) {
	s.withLock(func() {
		if g := s.groups[chatID]; g != nil {
			g.Desc = desc
			return
		}
		s.channels[chatID] = desc
	})
}

func (s *Server) SetUserAvatar(userID int64, fileID, uniqueID string) {
	s.setAvatar(userID, fileID, uniqueID)
}

func (s *Server) SetChatAvatar(chatID int64, fileID, uniqueID string) {
	s.setAvatar(chatID, fileID, uniqueID)
}

func (s *Server) setAvatar(id int64, fileID, uniqueID string) {
	s.withLock(func() {
		s.avatars[id] = models.ChatPhoto{
			SmallFileID: fileID + "_small", SmallFileUniqueID: uniqueID + "_small",
			BigFileID: fileID, BigFileUniqueID: uniqueID,
		}
	})
}

func (s *Server) SetPersonalChat(userID int64, chat models.Chat) {
	s.withLock(func() { s.personal[userID] = chat })
}

type emojiStatus struct {
	id      string
	expires int
}

func (s *Server) SetEmojiStatus(id int64, emojiID string, expires int) {
	s.withLock(func() { s.statuses[id] = emojiStatus{id: emojiID, expires: expires} })
}

func (s *Server) chatInfoLocked(info models.ChatFullInfo) models.ChatFullInfo {
	if p, ok := s.avatars[info.ID]; ok {
		info.Photo = &p
	}
	if c, ok := s.personal[info.ID]; ok {
		info.PersonalChat = &c
	}
	if info.Username == "" {
		info.Username = s.usernames[info.ID]
	}
	if st, ok := s.statuses[info.ID]; ok {
		info.EmojiStatusCustomEmojiID, info.EmojiStatusExpirationDate = st.id, st.expires
	}
	return info
}

func (s *Server) fillGroupMessageLocked(chatID int64, m *models.Message) {
	if m.ID == 0 {
		s.nextMsg++
		m.ID = s.nextMsg
	}
	if m.Date == 0 {
		m.Date = int(time.Now().Unix())
	}
	if g := s.groups[chatID]; g != nil {
		if m.Chat.ID == 0 {
			m.Chat = g.chat()
		}
		g.acts().messages[m.ID] = 0
	} else if m.Chat.ID == 0 {
		m.Chat = models.Chat{ID: chatID, Type: models.ChatTypeSupergroup}
	}
}

func (s *Server) PushGroupMessage(chatID int64, m models.Message) {
	s.withLock(func() {
		s.fillGroupMessageLocked(chatID, &m)
		s.pushGroupLocked(chatID, toMessage, models.Update{Message: &m})
	})
}

func (s *Server) PushGroupEdit(chatID int64, m models.Message, editDate int) {
	s.withLock(func() {
		s.fillGroupMessageLocked(chatID, &m)
		m.EditDate = editDate
		s.pushGroupLocked(chatID, toMessage, models.Update{EditedMessage: &m})
	})
}

func (s *Server) PushUpdateTwice(u models.Update) {
	s.withLock(func() {
		u.ID = s.def.nextUpd
		s.def.nextUpd++
		s.def.updates = append(s.def.updates, u, u)
		s.notifyLocked()
	})
}

func (s *Server) SetChatUsername(chatID int64, username string) {
	s.withLock(func() {
		if g := s.groups[chatID]; g != nil {
			g.Username = username
			return
		}
		s.usernames[chatID] = username
	})
}

func (s *Server) PushJoinRequest(chatID int64, user models.User, bio string, inviteLink *models.ChatInviteLink, date int) {
	s.withLock(func() {
		g := s.groupLocked(chatID)
		if date == 0 {
			date = int(time.Now().Unix())
		}
		g.acts().pending[user.ID] = true
		s.pushGroupLocked(chatID, toJoinRequest, models.Update{ChatJoinRequest: &models.ChatJoinRequest{
			Chat:       g.chat(),
			From:       user,
			UserChatID: user.ID,
			Date:       date,
			Bio:        bio,
			InviteLink: inviteLink,
		}})
	})
}

const (
	ServiceJoin            = "join"
	ServiceLeave           = "leave"
	ServicePin             = "pin"
	ServiceChatInfo        = "chat_info"
	ServiceVideoChat       = "video_chat"
	ServiceAutoDeleteTimer = "auto_delete_timer"
)

func (s *Server) PushServiceMessage(chatID int64, kind string, fromID int64) int {
	var id int
	s.withLock(func() {
		g := s.groupLocked(chatID)
		s.groupMessageLocked(g, fromID, func(m *models.Message) {
			id = m.ID
			switch kind {
			case ServiceJoin:
				m.NewChatMembers = []models.User{*m.From}
			case ServiceLeave:
				m.LeftChatMember = m.From
			case ServicePin:
				m.PinnedMessage = &models.MaybeInaccessibleMessage{
					Type:    models.MaybeInaccessibleMessageTypeMessage,
					Message: &models.Message{ID: m.ID - 1, Date: m.Date, Chat: m.Chat, Text: "pinned"},
				}
			case ServiceChatInfo:
				m.NewChatTitle = g.Title
			case ServiceVideoChat:
				m.VideoChatStarted = &models.VideoChatStarted{}
			case ServiceAutoDeleteTimer:
				m.MessageAutoDeleteTimerChanged = &models.MessageAutoDeleteTimerChanged{MessageAutoDeleteTime: 86400}
			default:
				panic("faketg: unknown service message kind " + kind)
			}
		})
	})
	return id
}

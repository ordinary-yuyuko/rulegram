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
	} else if m.Chat.ID == 0 {
		m.Chat = models.Chat{ID: chatID, Type: models.ChatTypeSupergroup}
	}
}

func (s *Server) PushGroupMessage(chatID int64, m models.Message) {
	s.withLock(func() {
		s.fillGroupMessageLocked(chatID, &m)
		s.pushLocked(models.Update{Message: &m})
	})
}

func (s *Server) PushGroupEdit(chatID int64, m models.Message, editDate int) {
	s.withLock(func() {
		s.fillGroupMessageLocked(chatID, &m)
		m.EditDate = editDate
		s.pushLocked(models.Update{EditedMessage: &m})
	})
}

func (s *Server) PushUpdateTwice(u models.Update) {
	s.withLock(func() {
		u.ID = s.nextUpd
		s.nextUpd++
		s.updates = append(s.updates, u, u)
		s.notifyLocked()
	})
}

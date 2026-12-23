package faketg

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-telegram/bot/models"
)

type Rights struct {
	Delete   bool
	Restrict bool
	Invite   bool
	Send     bool
}

type DMState int

const (
	DMStarted DMState = iota
	DMNotStarted
	DMBlocked
	DMDeactivated
)

type Restriction struct {
	UntilDate   int
	Permissions string
}

type SentMessage struct {
	ID              int
	Text            string
	Entities        []models.MessageEntity
	ReplyParameters *models.ReplyParameters
	LinkPreview     *models.LinkPreviewOptions
	ParseMode       string
}

type groupActions struct {
	rights       *Rights
	botRights    map[int64]*Rights
	messages     map[int]int64
	bannedChats  map[int64]bool
	restrictions map[int64]Restriction
	pending      map[int64]bool
}

func (g *Group) acts() *groupActions {
	if g.actions == nil {
		g.actions = &groupActions{botRights: map[int64]*Rights{}, messages: map[int]int64{}, bannedChats: map[int64]bool{}, restrictions: map[int64]Restriction{}, pending: map[int64]bool{}}
	}
	return g.actions
}

func (g *Group) rightsFor(b *botState) Rights {
	set := g.acts().rights
	if b.id != BotID {
		set = g.acts().botRights[b.id]
	}
	if st := g.self(b).Status; st != models.ChatMemberTypeAdministrator && st != models.ChatMemberTypeOwner {
		r := Rights{Send: true}
		if set != nil {
			r.Send = set.Send
		}
		return r
	}
	if set != nil {
		return *set
	}
	return Rights{Delete: true, Restrict: true, Invite: true, Send: true}
}

func (s *Server) SetBotRights(chatID int64, r Rights) {
	s.withLock(func() { s.groupLocked(chatID).acts().rights = &r })
}

func (s *Server) SetDMState(userID int64, st DMState) {
	s.withLock(func() { s.def.dm[userID] = st })
}

func (s *Server) Sent(chatID int64) []SentMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SentMessage(nil), s.def.sent[chatID]...)
}

func (s *Server) Restriction(chatID, userID int64) (Restriction, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.groupLocked(chatID).acts().restrictions[userID]
	return r, ok
}

func (s *Server) SenderChatBanned(chatID, senderChatID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.groupLocked(chatID).acts().bannedChats[senderChatID]
}

func (s *Server) HasMessage(chatID int64, messageID int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.groupLocked(chatID).acts().messages[messageID]
	return ok
}

func (s *Server) recordMessageLocked(chatID int64, id int, fromBot bool) {
	if g := s.groups[chatID]; g != nil {
		var sender int64
		if fromBot {
			sender = BotID
		}
		g.acts().messages[id] = sender
	}
}

func (s *Server) recordSentLocked(b *botState, chatID int64, id int, params map[string]string) {
	m := SentMessage{ID: id, Text: params["text"], ParseMode: params["parse_mode"]}
	if v := params["entities"]; v != "" {
		_ = json.Unmarshal([]byte(v), &m.Entities)
	}
	if v := params["reply_parameters"]; v != "" {
		m.ReplyParameters = &models.ReplyParameters{}
		_ = json.Unmarshal([]byte(v), m.ReplyParameters)
	}
	if v := params["link_preview_options"]; v != "" {
		m.LinkPreview = &models.LinkPreviewOptions{}
		_ = json.Unmarshal([]byte(v), m.LinkPreview)
	}
	b.sent[chatID] = append(b.sent[chatID], m)
}

func badReq(w http.ResponseWriter, desc string) {
	writeErr(w, http.StatusBadRequest, "Bad Request: "+desc)
}

func (s *Server) handlePrivateSendLocked(w http.ResponseWriter, b *botState, chatID int64, params map[string]string, msgID int) bool {
	switch b.dm[chatID] {
	case DMNotStarted:
		writeErr(w, http.StatusForbidden, "Forbidden: bot can't initiate conversation with a user")
		return true
	case DMBlocked:
		writeErr(w, http.StatusForbidden, "Forbidden: bot was blocked by the user")
		return true
	case DMDeactivated:
		writeErr(w, http.StatusForbidden, "Forbidden: user is deactivated")
		return true
	}
	s.recordSentLocked(b, chatID, msgID, params)
	return false
}

func (s *Server) groupSendLocked(w http.ResponseWriter, b *botState, g *Group, params map[string]string, msgID int) {
	if !g.rightsFor(b).Send {
		badReq(w, "not enough rights to send text messages to the chat")
		return
	}
	g.acts().messages[msgID] = b.id
	s.recordSentLocked(b, g.ID, msgID, params)
	writeOK(w, models.Message{ID: msgID, Date: int(time.Now().Unix()), Chat: g.chat(), From: g.self(b).user(), Text: params["text"]})
}

func targetCheck(w http.ResponseWriter, g *Group, self, uid int64, method string) bool {
	if uid == self {
		if method == "unbanChatMember" || method == "banChatMember" {
			badReq(w, "can't remove chat owner")
		} else {
			badReq(w, "can't restrict self")
		}
		return true
	}
	switch g.member(uid).Status {
	case models.ChatMemberTypeOwner:
		badReq(w, "can't remove chat owner")
		return true
	case models.ChatMemberTypeAdministrator:
		badReq(w, "user is an administrator of the chat")
		return true
	}
	return false
}

func (s *Server) handleActionLocked(w http.ResponseWriter, b *botState, method string, params map[string]string) bool {
	switch method {
	case "deleteMessage", "unbanChatMember", "banChatMember", "banChatSenderChat", "restrictChatMember", "approveChatJoinRequest", "declineChatJoinRequest":
	default:
		return false
	}
	chatID, _ := strconv.ParseInt(params["chat_id"], 10, 64)
	g := s.groups[chatID]
	if g == nil {
		chatNotFound(w)
		return true
	}
	if g.MigratedTo != 0 {
		migrated(w, g)
		return true
	}
	if self := g.self(b); !self.present() {
		notMember(w, g, self)
		return true
	}
	basic := g.Type == models.ChatTypeGroup
	rights := g.rightsFor(b)
	a := g.acts()
	uid, _ := strconv.ParseInt(params["user_id"], 10, 64)
	switch method {
	case "deleteMessage":
		id, _ := strconv.Atoi(params["message_id"])
		sender, ok := a.messages[id]
		fromBot := sender == b.id
		if !ok {
			badReq(w, "message to delete not found")
			return true
		}
		if !fromBot && !rights.Delete {
			badReq(w, "message can't be deleted")
			return true
		}
		delete(a.messages, id)
	case "unbanChatMember":
		if basic {
			badReq(w, "method is available only in supergroup and channel chats")
			return true
		}
		if !rights.Restrict {
			badReq(w, "not enough rights to restrict/unrestrict chat member")
			return true
		}
		if targetCheck(w, g, b.id, uid, method) {
			return true
		}
		s.leaveLocked(g, uid)
	case "banChatMember":
		if !rights.Restrict {
			badReq(w, "not enough rights to restrict/unrestrict chat member")
			return true
		}
		if targetCheck(w, g, b.id, uid, method) {
			return true
		}
		if basic {
			s.leaveLocked(g, uid)
		} else {
			m := g.member(uid)
			m.Status = models.ChatMemberTypeBanned
			m.IsMember = false
			g.Members[uid] = m
		}
	case "banChatSenderChat":
		if basic {
			badReq(w, "can't ban chats in basic groups")
			return true
		}
		if !rights.Restrict {
			badReq(w, "not enough rights to restrict/unrestrict chat member")
			return true
		}
		sc, _ := strconv.ParseInt(params["sender_chat_id"], 10, 64)
		a.bannedChats[sc] = true
	case "restrictChatMember":
		if basic {
			badReq(w, "method is available only in supergroups")
			return true
		}
		if !rights.Restrict {
			badReq(w, "not enough rights to restrict/unrestrict chat member")
			return true
		}
		if targetCheck(w, g, b.id, uid, method) {
			return true
		}
		until, _ := strconv.Atoi(params["until_date"])
		a.restrictions[uid] = Restriction{UntilDate: until, Permissions: params["permissions"]}
		m := g.member(uid)
		m.IsMember = m.present()
		m.Status = models.ChatMemberTypeRestricted
		g.Members[uid] = m
	case "approveChatJoinRequest", "declineChatJoinRequest":
		if !rights.Invite {
			badReq(w, "not enough rights to manage chat join requests")
			return true
		}
		if !a.pending[uid] {
			badReq(w, "HIDE_REQUESTER_MISSING")
			return true
		}
		delete(a.pending, uid)
		if method == "approveChatJoinRequest" {
			m := g.member(uid)
			if m.Status != models.ChatMemberTypeBanned {
				m.Status = models.ChatMemberTypeMember
				m.IsMember = false
				g.Members[uid] = m
			}
		}
	}
	writeOK(w, true)
	return true
}

func (s *Server) leaveLocked(g *Group, uid int64) {
	m := g.member(uid)
	m.Status = models.ChatMemberTypeLeft
	m.IsMember = false
	g.Members[uid] = m
	delete(g.acts().restrictions, uid)
}

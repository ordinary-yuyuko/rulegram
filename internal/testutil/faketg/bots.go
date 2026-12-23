package faketg

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/go-telegram/bot/models"
)

const BotFatherID = int64(93372553)

type BotSpec struct {
	Token     string
	ID        int64
	Username  string
	FirstName string
}

type botState struct {
	token    string
	id       int64
	username string
	first    string
	revoked  bool
	privacy  bool
	updates  []models.Update
	nextUpd  int64
	dm       map[int64]DMState
	sent     map[int64][]SentMessage
	polls    int
	maxPolls int
}

func newBotState(token string, id int64, username, first string) *botState {
	return &botState{token: token, id: id, username: username, first: first, nextUpd: 1, dm: map[int64]DMState{}, sent: map[int64][]SentMessage{}}
}

func (b *botState) member(status models.ChatMemberType) Member {
	if b.id == BotID {
		return botMember(status)
	}
	return Member{ID: b.id, FirstName: b.first, IsBot: true, Status: status, Username: b.username}
}

func (s *Server) RegisterBot(spec BotSpec) {
	s.withLock(func() {
		if spec.FirstName == "" {
			spec.FirstName = spec.Username
		}
		b := newBotState(spec.Token, spec.ID, spec.Username, spec.FirstName)
		s.bots[spec.Token] = b
		s.byID[spec.ID] = b
	})
}

func (s *Server) RevokeBot(token string) {
	s.withLock(func() { s.botLocked(token).revoked = true })
}

func (s *Server) botLocked(token string) *botState {
	b := s.bots[token]
	if b == nil {
		panic("faketg: unknown bot token")
	}
	return b
}

func (s *Server) SetBotPrivacyFor(token string, on bool) {
	s.withLock(func() { s.botLocked(token).privacy = on })
}

func (s *Server) SetDMStateFor(token string, userID int64, st DMState) {
	s.withLock(func() { s.botLocked(token).dm[userID] = st })
}

func (s *Server) SetBotRightsFor(token string, chatID int64, r Rights) {
	s.withLock(func() {
		b := s.botLocked(token)
		a := s.groupLocked(chatID).acts()
		if b.id == BotID {
			a.rights = &r
			return
		}
		a.botRights[b.id] = &r
	})
}

func (s *Server) SentBy(token string, chatID int64) []SentMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SentMessage(nil), s.botLocked(token).sent[chatID]...)
}

func (s *Server) FailToken(token, method string, n, code int) {
	desc := http.StatusText(code)
	switch code {
	case http.StatusUnauthorized:
		desc = "Unauthorized"
	case http.StatusConflict:
		desc = "Conflict: terminated by other getUpdates request; make sure that only one bot instance is running"
	}
	s.withLock(func() {
		s.fails = append(s.fails, &failRule{token: token, method: method, n: n, code: code, desc: desc})
	})
}

func (s *Server) AddFileFor(token, fileID, uniqueID string, data []byte) {
	s.withLock(func() {
		s.files[fileID] = &fakeFile{owner: token, uniqueID: uniqueID, path: "files/" + uniqueID, data: data}
	})
}

func (s *Server) ActivePolls(token string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.bots[token]; b != nil {
		return b.polls
	}
	return 0
}

func (s *Server) MaxActivePolls(token string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.bots[token]; b != nil {
		return b.maxPolls
	}
	return 0
}

func (s *Server) SetBotStatusFor(token string, chatID, by int64, status models.ChatMemberType, notify bool) {
	s.withLock(func() {
		b := s.botLocked(token)
		if b.id == BotID {
			s.setBotLocked(chatID, by, status, notify)
			return
		}
		g := s.groupLocked(chatID)
		old := g.self(b)
		g.Bots[b.id] = b.member(status)
		if notify {
			s.myChatMemberForLocked(b, g, by, old)
		}
	})
}

func (g *Group) self(b *botState) Member {
	if b.id == BotID {
		return g.Bot
	}
	if m, ok := g.Bots[b.id]; ok {
		return m
	}
	return b.member(models.ChatMemberTypeLeft)
}

func (g *Group) setSelf(b *botState, m Member) {
	if b.id == BotID {
		g.Bot = m
		return
	}
	g.Bots[b.id] = m
}

func (s *Server) pushToLocked(b *botState, u models.Update) {
	u.ID = b.nextUpd
	b.nextUpd++
	b.updates = append(b.updates, u)
	s.notifyLocked()
}

type audience int

const (
	toMessage audience = iota
	toMember
	toJoinRequest
)

func (s *Server) fanoutLocked(g *Group, kind audience, u models.Update, skip int64) {
	ids := make([]int64, 0, len(g.Bots))
	for id := range g.Bots {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		m, b := g.Bots[id], s.byID[id]
		if id == skip || b == nil || !m.present() {
			continue
		}
		admin := m.Status == models.ChatMemberTypeAdministrator
		if !admin && (kind != toMessage || b.privacy) {
			continue
		}
		s.pushToLocked(b, u)
	}
}

func memberUpdate(g *Group, by Member, old, cur Member) models.ChatMemberUpdated {
	return models.ChatMemberUpdated{
		Chat:          g.chat(),
		From:          *by.user(),
		Date:          int(time.Now().Unix()),
		OldChatMember: old.chatMember(),
		NewChatMember: cur.chatMember(),
	}
}

func (s *Server) myChatMemberForLocked(b *botState, g *Group, by int64, old Member) {
	cur := g.self(b)
	up := memberUpdate(g, g.member(by), old, cur)
	s.pushToLocked(b, models.Update{MyChatMember: &up})
	if b.id != BotID && g.Bot.Status == models.ChatMemberTypeAdministrator {
		s.pushLocked(models.Update{ChatMember: &up})
	}
	s.fanoutLocked(g, toMember, models.Update{ChatMember: &up}, b.id)
}

func BotFatherNewBotText(username, token string) string {
	return fmt.Sprintf("Done! Congratulations on your new bot. You will find it at t.me/%s. You can now add a description, about section and profile picture for your bot, see /help for a list of commands. By the way, when you've finished creating your cool bot, ping our Bot Support if you want a better username for it. Just make sure the bot is fully operational before you do this.\n\nUse this token to access the HTTP API:\n%s\nKeep your token secure and store it safely, it can be used by anyone to control your bot.\n\nFor a description of the Bot API, see this page: https://core.telegram.org/bots/api", username, token)
}

func BotFatherTokenText(token string) string {
	return "You can use this token to access HTTP API:\n" + token + "\n\nFor a description of the Bot API, see this page: https://core.telegram.org/bots/api"
}

func (s *Server) PushForward(fromID int64, origin models.MessageOrigin, text string) {
	s.withLock(func() {
		s.nextMsg++
		now := int(time.Now().Unix())
		s.pushLocked(models.Update{Message: &models.Message{
			ID:            s.nextMsg,
			Date:          now,
			Chat:          models.Chat{ID: fromID, Type: models.ChatTypePrivate},
			From:          &models.User{ID: fromID, FirstName: "u" + strconv.FormatInt(fromID, 10)},
			Text:          text,
			ForwardOrigin: &origin,
		}})
	})
}

func (s *Server) PushBotFatherForward(fromID int64, text string) {
	s.PushForward(fromID, models.MessageOrigin{Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{
		Type: models.MessageOriginTypeUser, Date: int(time.Now().Unix()),
		SenderUser: models.User{ID: BotFatherID, IsBot: true, FirstName: "BotFather", Username: "BotFather"},
	}}, text)
}

func (s *Server) PushHiddenForward(fromID int64, senderName, text string) {
	s.PushForward(fromID, models.MessageOrigin{Type: models.MessageOriginTypeHiddenUser, MessageOriginHiddenUser: &models.MessageOriginHiddenUser{
		Type: models.MessageOriginTypeHiddenUser, Date: int(time.Now().Unix()), SenderUserName: senderName,
	}}, text)
}

func (s *Server) pushGroupLocked(chatID int64, kind audience, u models.Update) {
	s.pushLocked(u)
	if g := s.groups[chatID]; g != nil {
		s.fanoutLocked(g, kind, u, 0)
	}
}

func (s *Server) ClearFailsFor(token string) {
	s.withLock(func() {
		kept := s.fails[:0]
		for _, f := range s.fails {
			if f.token != token {
				kept = append(kept, f)
			}
		}
		s.fails = kept
	})
}

func (s *Server) PushPrivateTo(token string, fromID int64, lang, text string) {
	s.withLock(func() {
		s.nextMsg++
		s.pushToLocked(s.botLocked(token), models.Update{Message: &models.Message{
			ID:   s.nextMsg,
			Date: int(time.Now().Unix()),
			Chat: models.Chat{ID: fromID, Type: models.ChatTypePrivate},
			From: &models.User{ID: fromID, FirstName: "u" + strconv.FormatInt(fromID, 10), LanguageCode: lang},
			Text: text,
		}})
	})
}

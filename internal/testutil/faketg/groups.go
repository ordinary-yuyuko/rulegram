package faketg

import (
	"encoding/json"
	"maps"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"
)

type Member struct {
	ID        int64
	FirstName string
	IsBot     bool
	IsPremium bool
	Status    models.ChatMemberType
	IsMember  bool
	Username  string
}

type Group struct {
	ID         int64
	Title      string
	Type       models.ChatType
	Public     bool
	Members    map[int64]Member
	Bot        Member
	Bots       map[int64]Member
	MigratedTo int64
	Desc       string
	Username   string

	actions *groupActions
}

type failRule struct {
	token      string
	method     string
	chatID     int64
	n          int
	code       int
	retryAfter int
	desc       string
}

func botMember(status models.ChatMemberType) Member {
	return Member{ID: BotID, FirstName: "Madoumaki", IsBot: true, Status: status}
}

func (m Member) present() bool {
	switch m.Status {
	case models.ChatMemberTypeOwner, models.ChatMemberTypeAdministrator, models.ChatMemberTypeMember:
		return true
	case models.ChatMemberTypeRestricted:
		return m.IsMember
	case models.ChatMemberTypeLeft, models.ChatMemberTypeBanned:
	}
	return false
}

func (m Member) user() *models.User {
	u := &models.User{ID: m.ID, IsBot: m.IsBot, IsPremium: m.IsPremium, FirstName: m.FirstName, Username: m.Username}
	if m.ID == BotID {
		u.Username = BotUsername
	}
	return u
}

func (m Member) chatMember() models.ChatMember {
	u := m.user()
	cm := models.ChatMember{Type: m.Status}
	switch m.Status {
	case models.ChatMemberTypeOwner:
		cm.Owner = &models.ChatMemberOwner{User: u}
	case models.ChatMemberTypeAdministrator:
		cm.Administrator = &models.ChatMemberAdministrator{User: *u}
	case models.ChatMemberTypeMember:
		cm.Member = &models.ChatMemberMember{User: u}
	case models.ChatMemberTypeRestricted:
		cm.Restricted = &models.ChatMemberRestricted{User: u, IsMember: m.IsMember}
	case models.ChatMemberTypeBanned:
		cm.Banned = &models.ChatMemberBanned{User: u}
	case models.ChatMemberTypeLeft:
		fallthrough
	default:
		cm.Type = models.ChatMemberTypeLeft
		cm.Left = &models.ChatMemberLeft{User: u}
	}
	return cm
}

func (g *Group) chat() models.Chat {
	return models.Chat{ID: g.ID, Type: g.Type, Title: g.Title, Username: g.Username}
}

func (g *Group) member(id int64) Member {
	if id == BotID {
		return g.Bot
	}
	if m, ok := g.Bots[id]; ok {
		return m
	}
	if m, ok := g.Members[id]; ok {
		return m
	}
	return Member{ID: id, FirstName: "u" + strconv.FormatInt(id, 10), Status: models.ChatMemberTypeLeft}
}

func (g *Group) ownerID() int64 {
	var best int64
	for id, m := range g.Members {
		if m.Status == models.ChatMemberTypeOwner && (best == 0 || id < best) {
			best = id
		}
	}
	return best
}

func (s *Server) groupLocked(chatID int64) *Group {
	g := s.groups[chatID]
	if g == nil {
		panic("faketg: unknown group " + strconv.FormatInt(chatID, 10))
	}
	return g
}

func (s *Server) NewGroup(id int64, title string, typ models.ChatType) *Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := &Group{ID: id, Title: title, Type: typ, Members: map[int64]Member{}, Bots: map[int64]Member{}, Bot: botMember(models.ChatMemberTypeLeft)}
	s.groups[id] = g
	return g
}

func (s *Server) SetPublic(chatID int64, public bool) {
	s.mu.Lock()
	s.groupLocked(chatID).Public = public
	s.mu.Unlock()
}

func (s *Server) Group(chatID int64) (Group, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.groups[chatID]
	if !ok {
		return Group{}, false
	}
	cp := *g
	cp.Members = make(map[int64]Member, len(g.Members))
	maps.Copy(cp.Members, g.Members)
	cp.Bots = make(map[int64]Member, len(g.Bots))
	maps.Copy(cp.Bots, g.Bots)
	return cp, true
}

func (s *Server) myChatMemberLocked(g *Group, by int64, old Member) {
	s.myChatMemberForLocked(s.def, g, by, old)
}

func (s *Server) setBotLocked(chatID, by int64, status models.ChatMemberType, notify bool) {
	g := s.groupLocked(chatID)
	old := g.Bot
	g.Bot = botMember(status)
	if notify {
		s.myChatMemberLocked(g, by, old)
	}
}

func (s *Server) AddBot(chatID, by int64) {
	s.withLock(func() { s.setBotLocked(chatID, by, models.ChatMemberTypeMember, true) })
}
func (s *Server) AddBotSilently(chatID, by int64) {
	s.withLock(func() { s.setBotLocked(chatID, by, models.ChatMemberTypeMember, false) })
}
func (s *Server) KickBot(chatID, by int64) {
	s.withLock(func() { s.setBotLocked(chatID, by, models.ChatMemberTypeBanned, true) })
}
func (s *Server) KickBotSilently(chatID, by int64) {
	s.withLock(func() { s.setBotLocked(chatID, by, models.ChatMemberTypeBanned, false) })
}

func (s *Server) setBotAdmin(chatID int64, on, notify bool) {
	s.withLock(func() {
		st := models.ChatMemberTypeMember
		if on {
			st = models.ChatMemberTypeAdministrator
		}
		s.setBotLocked(chatID, s.groupLocked(chatID).ownerID(), st, notify)
	})
}

func (s *Server) SetBotAdmin(chatID int64, on bool)         { s.setBotAdmin(chatID, on, true) }
func (s *Server) SetBotAdminSilently(chatID int64, on bool) { s.setBotAdmin(chatID, on, false) }

func (s *Server) setMember(chatID, userID int64, status models.ChatMemberType, notify bool) {
	s.withLock(func() {
		g := s.groupLocked(chatID)
		old := g.member(userID)
		m := old
		m.Status = status
		m.IsMember = status == models.ChatMemberTypeRestricted && old.present()
		if userID == BotID {
			g.Bot = m
		} else {
			g.Members[userID] = m
		}
		if !notify {
			return
		}
		if userID == BotID {
			s.myChatMemberLocked(g, g.ownerID(), old)
			return
		}
		up := models.Update{ChatMember: &models.ChatMemberUpdated{
			Chat:          g.chat(),
			From:          *m.user(),
			Date:          int(time.Now().Unix()),
			OldChatMember: old.chatMember(),
			NewChatMember: m.chatMember(),
		}}
		s.fanoutLocked(g, toMember, up, 0)
		// Telegram only delivers chat_member updates to bots that administer the chat.
		if g.Bot.Status != models.ChatMemberTypeAdministrator {
			return
		}
		s.pushLocked(up)
	})
}

func (s *Server) AddMember(chatID, userID int64, status models.ChatMemberType) {
	s.setMember(chatID, userID, status, true)
}
func (s *Server) AddMemberSilently(chatID, userID int64, status models.ChatMemberType) {
	s.setMember(chatID, userID, status, false)
}
func (s *Server) SetMemberStatus(chatID, userID int64, status models.ChatMemberType) {
	s.setMember(chatID, userID, status, true)
}
func (s *Server) SetMemberStatusSilently(chatID, userID int64, status models.ChatMemberType) {
	s.setMember(chatID, userID, status, false)
}

type JoinOptions struct {
	By                      int64
	InviteLink              *models.ChatInviteLink
	ViaJoinRequest          bool
	ViaChatFolderInviteLink bool
}

func (s *Server) SetUserKind(chatID, userID int64, isBot, premium bool) {
	s.withLock(func() {
		g := s.groupLocked(chatID)
		m := g.member(userID)
		m.IsBot = isBot
		m.IsPremium = premium
		g.Members[userID] = m
	})
}

func (s *Server) JoinMember(chatID, userID int64, opts JoinOptions) {
	s.withLock(func() {
		g := s.groupLocked(chatID)
		m := g.member(userID)
		if m.Status == models.ChatMemberTypeBanned {
			return
		}
		old := m
		old.Status = models.ChatMemberTypeLeft
		old.IsMember = false
		m.Status = models.ChatMemberTypeMember
		m.IsMember = false
		g.Members[userID] = m
		by := opts.By
		if by == 0 {
			by = userID
		}
		up := models.Update{ChatMember: &models.ChatMemberUpdated{
			Chat:                    g.chat(),
			From:                    *g.member(by).user(),
			Date:                    int(time.Now().Unix()),
			OldChatMember:           old.chatMember(),
			NewChatMember:           m.chatMember(),
			InviteLink:              opts.InviteLink,
			ViaJoinRequest:          opts.ViaJoinRequest,
			ViaChatFolderInviteLink: opts.ViaChatFolderInviteLink,
		}}
		s.fanoutLocked(g, toMember, up, 0)
		if g.Bot.Status != models.ChatMemberTypeAdministrator {
			return
		}
		s.pushLocked(up)
	})
}

func (s *Server) groupMessageLocked(g *Group, fromID int64, fill func(*models.Message)) {
	s.nextMsg++
	msg := &models.Message{ID: s.nextMsg, Date: int(time.Now().Unix()), Chat: g.chat(), From: g.member(fromID).user()}
	fill(msg)
	g.acts().messages[msg.ID] = 0
	s.pushLocked(models.Update{Message: msg})
	s.fanoutLocked(g, toMessage, models.Update{Message: msg}, 0)
}

func (s *Server) rename(chatID int64, title string, notify bool) {
	s.withLock(func() {
		g := s.groupLocked(chatID)
		g.Title = title
		if notify {
			s.groupMessageLocked(g, g.ownerID(), func(m *models.Message) { m.NewChatTitle = title })
		}
	})
}

func (s *Server) Rename(chatID int64, title string)         { s.rename(chatID, title, true) }
func (s *Server) RenameSilently(chatID int64, title string) { s.rename(chatID, title, false) }

func (s *Server) migrate(oldID, newID int64, newFirst, notify bool) {
	s.withLock(func() {
		old := s.groupLocked(oldID)
		ng := &Group{ID: newID, Title: old.Title, Type: models.ChatTypeSupergroup, Members: map[int64]Member{}, Bots: map[int64]Member{}, Bot: old.Bot}
		maps.Copy(ng.Members, old.Members)
		maps.Copy(ng.Bots, old.Bots)
		old.MigratedTo = newID
		s.groups[newID] = ng
		if !notify {
			return
		}
		by := old.ownerID()
		pushOld := func() {
			s.groupMessageLocked(old, by, func(m *models.Message) { m.MigrateToChatID = newID })
		}
		pushNew := func() {
			s.groupMessageLocked(ng, by, func(m *models.Message) { m.MigrateFromChatID = oldID })
		}
		if newFirst {
			pushNew()
			pushOld()
		} else {
			pushOld()
			pushNew()
		}
	})
}

func (s *Server) Migrate(oldID, newID int64, newFirst bool) { s.migrate(oldID, newID, newFirst, true) }
func (s *Server) MigrateSilently(oldID, newID int64)        { s.migrate(oldID, newID, false, false) }

func (s *Server) PushGroupText(chatID, fromID int64, text string) {
	s.withLock(func() {
		s.groupMessageLocked(s.groupLocked(chatID), fromID, func(m *models.Message) { m.Text = text })
	})
}

func (s *Server) FailNext(method string, chatID int64, n int, code int, retryAfter int) {
	s.withLock(func() {
		s.fails = append(s.fails, &failRule{token: Token, method: method, chatID: chatID, n: n, code: code, retryAfter: retryAfter})
	})
}

func (s *Server) FailNextWith(method string, chatID int64, n int, code int, description string) {
	s.withLock(func() {
		s.fails = append(s.fails, &failRule{token: Token, method: method, chatID: chatID, n: n, code: code, desc: description})
	})
}

func (s *Server) takeFailLocked(token, method string, chatID int64) *failRule {
	for i, f := range s.fails {
		if f.token == token && (f.method == "" || f.method == method) && (f.chatID == 0 || f.chatID == chatID) {
			f.n--
			if f.n <= 0 {
				s.fails = append(s.fails[:i], s.fails[i+1:]...)
			}
			return f
		}
	}
	return nil
}

func writeFail(w http.ResponseWriter, f *failRule) {
	switch {
	case f.desc != "":
		writeErr(w, f.code, f.desc)
	case f.code == http.StatusTooManyRequests:
		writeErrParams(w, f.code, "Too Many Requests: retry after "+strconv.Itoa(f.retryAfter), map[string]any{"retry_after": f.retryAfter})
	case f.code == http.StatusForbidden:
		writeErr(w, f.code, "Forbidden: bot is not a member of the group chat")
	case f.code == http.StatusBadRequest:
		writeErr(w, f.code, "Bad Request: injected failure")
	default:
		writeErr(w, f.code, http.StatusText(f.code))
	}
}

func notMember(w http.ResponseWriter, g *Group, self Member) {
	switch {
	case self.Status == models.ChatMemberTypeBanned && g.Type == models.ChatTypeSupergroup:
		writeErr(w, http.StatusForbidden, "Forbidden: bot was kicked from the supergroup chat")
	case self.Status == models.ChatMemberTypeBanned:
		writeErr(w, http.StatusForbidden, "Forbidden: bot was kicked from the group chat")
	case g.Type == models.ChatTypeSupergroup:
		writeErr(w, http.StatusForbidden, "Forbidden: bot is not a member of the supergroup chat")
	default:
		writeErr(w, http.StatusForbidden, "Forbidden: bot is not a member of the group chat")
	}
}

func chatNotFound(w http.ResponseWriter) {
	writeErr(w, http.StatusBadRequest, "Bad Request: chat not found")
}

func migrated(w http.ResponseWriter, g *Group) {
	writeErrParams(w, http.StatusBadRequest, "Bad Request: group chat was upgraded to a supergroup chat", map[string]any{"migrate_to_chat_id": g.MigratedTo})
}

func (s *Server) handleUnknownChatLocked(w http.ResponseWriter, method string, chatID int64) bool {
	if method == "getChat" {
		if info, ok := s.privateChatInfoLocked(chatID); ok {
			writeOK(w, s.chatInfoLocked(info))
			return true
		}
	}
	switch method {
	case "getChatAdministrators", "getChatMember", "getChat", "leaveChat":
		chatNotFound(w)
		return true
	}
	return false
}

func (s *Server) privateChatInfoLocked(chatID int64) (models.ChatFullInfo, bool) {
	if sb := s.byID[chatID]; sb != nil && sb != s.def {
		return models.ChatFullInfo{ID: sb.id, Type: models.ChatTypePrivate, FirstName: sb.first, Username: sb.username}, true
	}
	if chatID == BotID {
		username := s.usernames[BotID]
		if username == "" {
			username = BotUsername
		}
		return models.ChatFullInfo{ID: BotID, Type: models.ChatTypePrivate, FirstName: "Madoumaki", Username: username}, true
	}
	bio, hasBio := s.bios[chatID]
	name, hasName := s.names[chatID]
	if hasBio || hasName {
		return models.ChatFullInfo{ID: chatID, Type: models.ChatTypePrivate, FirstName: name[0], LastName: name[1], Bio: bio}, true
	}
	if desc, ok := s.channels[chatID]; ok {
		return models.ChatFullInfo{ID: chatID, Type: models.ChatTypeChannel, Description: desc}, true
	}
	if _, ok := s.usernames[chatID]; ok {
		typ := models.ChatTypeChannel
		if chatID >= 0 {
			typ = models.ChatTypePrivate
		}
		return models.ChatFullInfo{ID: chatID, Type: typ}, true
	}
	return models.ChatFullInfo{}, false
}

func (g *Group) adminChatMembers() []models.ChatMember {
	all := []Member{g.Bot}
	for _, m := range g.Bots {
		all = append(all, m)
	}
	for _, m := range g.Members {
		all = append(all, m)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	out := []models.ChatMember{}
	for _, m := range all {
		if m.Status == models.ChatMemberTypeOwner || m.Status == models.ChatMemberTypeAdministrator {
			out = append(out, m.chatMember())
		}
	}
	return out
}

// handleGroupLocked answers per research R1; ok=false means chatID is not a fake group.
func (s *Server) handleGroupLocked(w http.ResponseWriter, b *botState, method string, params map[string]string, msgID int) bool {
	chatID, _ := strconv.ParseInt(params["chat_id"], 10, 64)
	g := s.groups[chatID]
	if g == nil {
		return s.handleUnknownChatLocked(w, method, chatID)
	}
	self := g.self(b)
	readable := self.present() || (g.Type == models.ChatTypeSupergroup && g.Public && self.Status != models.ChatMemberTypeBanned)
	switch method {
	case "getChatAdministrators":
		if g.MigratedTo != 0 {
			migrated(w, g)
			return true
		}
		if !readable {
			notMember(w, g, self)
			return true
		}
		writeOK(w, g.adminChatMembers())
	case "getChatMember":
		if g.Type == models.ChatTypeSupergroup && !g.Public && !self.present() {
			notMember(w, g, self)
			return true
		}
		uid, _ := strconv.ParseInt(params["user_id"], 10, 64)
		cm := g.member(uid).chatMember()
		writeOK(w, &cm)
	case "getChat":
		if g.MigratedTo == 0 && !readable {
			notMember(w, g, self)
			return true
		}
		writeOK(w, s.chatInfoLocked(models.ChatFullInfo{ID: g.ID, Type: g.Type, Title: g.Title, Username: g.Username, Description: g.Desc}))
	case "leaveChat":
		if !self.present() {
			notMember(w, g, self)
			return true
		}
		g.setSelf(b, b.member(models.ChatMemberTypeLeft))
		s.myChatMemberForLocked(b, g, b.id, self)
		writeOK(w, true)
	case "sendMessage":
		if g.MigratedTo != 0 {
			migrated(w, g)
			return true
		}
		if !self.present() {
			notMember(w, g, self)
			return true
		}
		s.groupSendLocked(w, b, g, params, msgID)
	default:
		return false
	}
	return true
}

func (s *Server) SetUsername(chatID int64, username string) {
	s.SetChatUsername(chatID, username)
}

func (s *Server) SetUserName(userID int64, first, last string) {
	s.withLock(func() { s.names[userID] = [2]string{first, last} })
}

func (s *Server) SetUsernameAlias(asked, returned string) {
	s.withLock(func() { s.aliases[strings.ToLower(asked)] = returned })
}

func (s *Server) lookupUsernameLocked(name string) (int64, bool) {
	if to, ok := s.aliases[strings.ToLower(name)]; ok {
		name = to
	}
	for id, g := range s.groups {
		if g.Username != "" && strings.EqualFold(g.Username, name) {
			return id, true
		}
	}
	for id, u := range s.usernames {
		if strings.EqualFold(u, name) {
			return id, true
		}
	}
	if _, set := s.usernames[BotID]; !set && strings.EqualFold(BotUsername, name) {
		return BotID, true
	}
	for id, b := range s.byID {
		if b != s.def && strings.EqualFold(b.username, name) {
			return id, true
		}
	}
	return 0, false
}

func (s *Server) SetPersonalPosts(userID int64, posts []models.Message) {
	s.withLock(func() { s.posts[userID] = append([]models.Message(nil), posts...) })
}

func (s *Server) SetMemberCount(chatID int64, n int) {
	s.withLock(func() { s.counts[chatID] = n })
}

func (s *Server) handleChannelLocked(w http.ResponseWriter, method string, params map[string]string) bool {
	switch method {
	case "getUserPersonalChatMessages":
		uid, _ := strconv.ParseInt(params["user_id"], 10, 64)
		limit, _ := strconv.Atoi(params["limit"])
		posts := s.posts[uid]
		out := []models.Message{}
		for i := len(posts) - 1; i >= 0 && len(out) < limit; i-- {
			out = append(out, posts[i])
		}
		writeOK(w, out)
	case "getChatMemberCount":
		chatID, _ := strconv.ParseInt(params["chat_id"], 10, 64)
		n, ok := s.counts[chatID]
		if !ok {
			chatNotFound(w)
			return true
		}
		writeOK(w, n)
	case "getStickerSet":
		set, ok := s.sets[strings.ToLower(params["name"])]
		if !ok {
			writeErr(w, http.StatusBadRequest, "Bad Request: STICKERSET_INVALID")
			return true
		}
		writeOK(w, set)
	case "getCustomEmojiStickers":
		var ids []string
		_ = json.Unmarshal([]byte(params["custom_emoji_ids"]), &ids)
		out := []models.Sticker{}
		for _, id := range ids {
			if set, ok := s.emoji[id]; ok {
				out = append(out, models.Sticker{FileID: "ce-" + id, FileUniqueID: "ceu-" + id, Type: "custom_emoji", CustomEmojiID: id, SetName: set})
			}
		}
		writeOK(w, out)
	default:
		return false
	}
	return true
}

func (s *Server) SetCustomEmoji(id, setName string) {
	s.withLock(func() { s.emoji[id] = setName })
}

func (s *Server) SetStickerSet(name, title string) {
	s.withLock(func() {
		s.sets[strings.ToLower(name)] = models.StickerSet{Name: name, Title: title, StickerType: "regular", Stickers: []models.Sticker{}}
	})
}

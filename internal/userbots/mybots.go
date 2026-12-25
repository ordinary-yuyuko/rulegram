package userbots

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	StateOK           = "ok"
	StateTokenInvalid = "token_invalid"
	StateOccupied     = "occupied"
	StateDisabled     = "disabled"

	UnavailableMainBotAbsent = "main_bot_absent"
	UnavailableAdminsUnknown = "admins_unknown"

	CannotRegisterBanned   = "banned"
	CannotRegisterAtLimit  = "at_limit"
	CannotRegisterBotsOnly = "bots_only"
)

type BotItem struct {
	BotID            int64
	Username         string
	Name             string
	State            string
	ReadsAllMessages bool
	RegisteredAt     time.Time
	GroupsInUse      int
	IdleSince        *time.Time
}

type MyBots struct {
	Items          []BotItem
	Used           int
	Limit          int
	CanRegister    bool
	CannotRegister string
}

type ChatItem struct {
	ChatID        int64
	Title         string
	GroupID       *int64
	Status        string
	IsAdmin       bool
	MyAdminType   *string
	InUse         bool
	Allowed       bool
	AutoOffReason *string
	Unavailable   string
}

type BotDetail struct {
	BotItem
	Chats []ChatItem
}

type GroupRef struct {
	ID    int64
	Title string
}

type botFacts struct {
	blocked map[int64]bool
	banned  map[int64]bool
	inUse   map[int64][]GroupRef
}

func loadFacts(ctx context.Context, db *gorm.DB, bots []store.UserBot) (botFacts, error) {
	f := botFacts{blocked: map[int64]bool{}, banned: map[int64]bool{}, inUse: map[int64][]GroupRef{}}
	if len(bots) == 0 {
		return f, nil
	}
	ids := make([]int64, len(bots))
	owners := make([]int64, len(bots))
	for i, b := range bots {
		ids[i], owners[i] = b.BotID, b.OwnerTgID
	}
	var blocked []int64
	if err := db.WithContext(ctx).Model(&store.UserBotBlock{}).Where("bot_id IN ?", ids).Pluck("bot_id", &blocked).Error; err != nil {
		return f, err
	}
	for _, id := range blocked {
		f.blocked[id] = true
	}
	var banned []int64
	if err := db.WithContext(ctx).Model(&store.BotRegistrant{}).Where("tg_id IN ? AND banned = ?", owners, true).Pluck("tg_id", &banned).Error; err != nil {
		return f, err
	}
	for _, id := range banned {
		f.banned[id] = true
	}
	var used []store.Group
	if err := db.WithContext(ctx).Select("id", "title", "service_bot_id").
		Where("service_bot_kind = ? AND service_bot_id IN ?", store.ServiceBotKindUser, ids).Order("id").Find(&used).Error; err != nil {
		return f, err
	}
	for _, g := range used {
		f.inUse[*g.ServiceBotID] = append(f.inUse[*g.ServiceBotID], GroupRef{ID: g.ID, Title: g.Title})
	}
	return f, nil
}

func (f botFacts) item(b store.UserBot) BotItem {
	st := StateOK
	switch {
	case f.blocked[b.BotID] || f.banned[b.OwnerTgID]:
		st = StateDisabled
	case b.TokenState != store.UserBotTokenOK:
		st = StateTokenInvalid
	case b.OccupiedSince != nil:
		st = StateOccupied
	}
	return BotItem{BotID: b.BotID, Username: b.Username, Name: b.Name, State: st, ReadsAllMessages: b.ReadsAllMessages,
		RegisteredAt: b.RegisteredAt, GroupsInUse: len(f.inUse[b.BotID]), IdleSince: b.IdleSince}
}

func (s *Service) MyBots(ctx context.Context, tgID int64) (MyBots, error) {
	bots, err := store.ListUserBotsByOwner(ctx, s.o.DB, tgID)
	if err != nil {
		return MyBots{}, err
	}
	f, err := loadFacts(ctx, s.o.DB, bots)
	if err != nil {
		return MyBots{}, err
	}
	out := MyBots{Items: make([]BotItem, 0, len(bots)), Used: len(bots), Limit: -1, CanRegister: true}
	for _, b := range bots {
		out.Items = append(out.Items, f.item(b))
	}
	if s.isRoot(tgID) {
		return out, nil
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return MyBots{}, err
	}
	if out.Limit, err = s.perUserLimit(ctx, s.o.DB, tgID, settings); err != nil {
		return MyBots{}, err
	}
	banned, err := store.IsRegistrantBanned(ctx, s.o.DB, tgID)
	if err != nil {
		return MyBots{}, err
	}
	botsOnly := false
	if !banned && s.o.Eligibility != nil {
		el, err := s.o.Eligibility.Eligible(ctx, tgID, false)
		if err != nil {
			return MyBots{}, err
		}
		botsOnly = el == authz.BotsOnly
	}
	switch {
	case banned:
		out.CanRegister, out.CannotRegister = false, CannotRegisterBanned
	case botsOnly:
		out.CanRegister, out.CannotRegister = false, CannotRegisterBotsOnly
	case out.Used >= out.Limit:
		out.CanRegister, out.CannotRegister = false, CannotRegisterAtLimit
	}
	return out, nil
}

func (s *Service) MyBot(ctx context.Context, tgID, botID int64) (BotDetail, error) {
	b, err := s.ownBot(ctx, botID, tgID)
	if err != nil {
		return BotDetail{}, err
	}
	f, err := loadFacts(ctx, s.o.DB, []store.UserBot{*b})
	if err != nil {
		return BotDetail{}, err
	}
	d := BotDetail{BotItem: f.item(*b), Chats: []ChatItem{}}
	chats, err := store.ListUserBotChats(ctx, s.o.DB, botID)
	if err != nil {
		return BotDetail{}, err
	}
	usedBy := map[int64]bool{}
	for _, g := range f.inUse[botID] {
		usedBy[g.ID] = true
	}
	for _, c := range chats {
		item := ChatItem{ChatID: c.ChatID, Title: c.Title, Status: c.Status, IsAdmin: c.IsAdmin}
		g, err := store.GetGroupByChatID(ctx, s.o.DB, c.ChatID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return BotDetail{}, err
		}
		if g != nil {
			id := g.ID
			item.GroupID, item.InUse = &id, usedBy[g.ID]
			if gr, err := store.GetUserBotGrant(ctx, s.o.DB, botID, g.ID); err == nil {
				item.Allowed, item.AutoOffReason = gr.Allowed, gr.AutoOffReason
			} else if !errors.Is(err, store.ErrNotFound) {
				return BotDetail{}, err
			}
			var a store.GroupAdmin
			if err := s.o.DB.WithContext(ctx).Where("group_id = ? AND telegram_id = ?", g.ID, tgID).Take(&a).Error; err == nil {
				t := a.AdminType
				item.MyAdminType = &t
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return BotDetail{}, err
			}
		}
		if c.Status != store.BotStatusPresent && !item.InUse {
			continue
		}
		switch {
		case g == nil || g.BotStatus != store.BotStatusPresent:
			item.Unavailable = UnavailableMainBotAbsent
		case g.AdminsSyncedAt == nil:
			item.Unavailable = UnavailableAdminsUnknown
		}
		d.Chats = append(d.Chats, item)
	}
	return d, nil
}

func (s *Service) Impact(ctx context.Context, tgID, botID int64) ([]GroupRef, error) {
	b, err := s.ownBot(ctx, botID, tgID)
	if err != nil {
		return nil, err
	}
	f, err := loadFacts(ctx, s.o.DB, []store.UserBot{*b})
	if err != nil {
		return nil, err
	}
	out := f.inUse[botID]
	if out == nil {
		out = []GroupRef{}
	}
	return out, nil
}

type BotOwner struct {
	TelegramID  int64
	DisplayName *string
}

type RootBotItem struct {
	BotItem
	Owner        BotOwner
	Disabled     bool
	LastUpdateAt *time.Time
	Groups       []GroupRef
}

type RootBotFilter struct {
	Q     string
	State string
}

func (s *Service) RootBots(ctx context.Context, f RootBotFilter, page, limit int) ([]RootBotItem, int, error) {
	bots, err := store.ListUserBots(ctx, s.o.DB)
	if err != nil {
		return nil, 0, err
	}
	facts, err := loadFacts(ctx, s.o.DB, bots)
	if err != nil {
		return nil, 0, err
	}
	q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Q), "@")))
	var match []RootBotItem
	for _, b := range bots {
		item := RootBotItem{BotItem: facts.item(b), Owner: BotOwner{TelegramID: b.OwnerTgID}, Disabled: facts.blocked[b.BotID], Groups: facts.inUse[b.BotID]}
		if item.Groups == nil {
			item.Groups = []GroupRef{}
		}
		if f.State != "" && item.State != f.State {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(b.Username), q) && !strings.Contains(strings.ToLower(b.Name), q) &&
			!strings.Contains(strconv.FormatInt(b.BotID, 10), q) && !strings.Contains(strconv.FormatInt(b.OwnerTgID, 10), q) {
			continue
		}
		match = append(match, item)
	}
	sort.SliceStable(match, func(i, j int) bool { return match[i].RegisteredAt.After(match[j].RegisteredAt) })
	total := len(match)
	if limit <= 0 {
		limit = 50
	}
	if page < 1 {
		page = 1
	}
	start := (page - 1) * limit
	if start > total {
		start = total
	}
	end := min(start+limit, total)
	out := match[start:end]
	ids := make([]int64, len(out))
	owners := make([]int64, len(out))
	for i, it := range out {
		ids[i], owners[i] = it.BotID, it.Owner.TelegramID
	}
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, owners)
	if err != nil {
		return nil, 0, err
	}
	last := map[int64]time.Time{}
	if s.o.KV != nil {
		if last, err = s.o.KV.BotLast(ctx, ids); err != nil {
			s.o.Log.Warn("read user bot last update failed", "err", err)
			last = map[int64]time.Time{}
		}
	}
	for i := range out {
		if n, ok := names[out[i].Owner.TelegramID]; ok {
			out[i].Owner.DisplayName = &n
		}
		if t, ok := last[out[i].BotID]; ok {
			out[i].LastUpdateAt = &t
		}
	}
	return out, total, nil
}

type Leader struct {
	Held  bool
	ID    string
	Host  string
	Since time.Time
}

func (s *Service) Leader(ctx context.Context) (Leader, error) {
	raw, ok, err := s.o.KV.GetString(ctx, kv.BotLeaderKey)
	if err != nil || !ok {
		return Leader{}, err
	}
	var v struct {
		ID    string    `json:"id"`
		Host  string    `json:"host"`
		Since time.Time `json:"since"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return Leader{}, err
	}
	return Leader{Held: true, ID: v.ID, Host: v.Host, Since: v.Since}, nil
}

type RegistrantView struct {
	TelegramID      int64
	DisplayName     *string
	HasAccount      bool
	Banned          bool
	BotLimit        *int
	Bots            []BotItem
	RegisteredToday int
}

func (s *Service) Registrant(ctx context.Context, tgID int64) (RegistrantView, error) {
	v := RegistrantView{TelegramID: tgID, Bots: []BotItem{}}
	var u store.User
	err := s.o.DB.WithContext(ctx).Where("telegram_id = ?", tgID).Take(&u).Error
	switch {
	case err == nil:
		v.HasAccount, v.DisplayName, v.BotLimit = true, &u.DisplayName, u.BotLimit
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return RegistrantView{}, err
	}
	r, err := store.GetBotRegistrant(ctx, s.o.DB, tgID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return RegistrantView{}, err
	}
	if r != nil {
		v.Banned = r.Banned
		if r.RegDay == s.now().In(s.o.Location).Format("2006-01-02") {
			v.RegisteredToday = r.RegCount
		}
	}
	bots, err := store.ListUserBotsByOwner(ctx, s.o.DB, tgID)
	if err != nil {
		return RegistrantView{}, err
	}
	f, err := loadFacts(ctx, s.o.DB, bots)
	if err != nil {
		return RegistrantView{}, err
	}
	for _, b := range bots {
		v.Bots = append(v.Bots, f.item(b))
	}
	return v, nil
}

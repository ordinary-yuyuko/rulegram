package userbots

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Owner struct {
	TelegramID  int64
	DisplayName *string
}

type Current struct {
	Kind             string
	BotID            *int64
	Username         string
	Name             string
	Owner            *Owner
	Status           string
	IsAdmin          *bool
	ReadsAllMessages *bool
	DMLink           string
}

type Candidate struct {
	Kind       string
	BotID      *int64
	Username   string
	Name       string
	Selectable bool
	Why        string
}

type View struct {
	Current          *Current
	Implicit         bool
	Serving          bool
	NotServingReason string
	UnboundReason    *string
	UnboundAt        *time.Time
	MainBotStatus    string
	Candidates       []Candidate
}

type InstanceGrant struct {
	Exception *bool
	Default   bool
	Effective bool
}

func (s *Service) InstanceGrant(ctx context.Context, groupID int64) (InstanceGrant, error) {
	g, err := s.o.Groups.Group(ctx, groupID)
	if err != nil {
		return InstanceGrant{}, err
	}
	mode, err := s.o.Groups.Mode(ctx)
	if err != nil {
		return InstanceGrant{}, err
	}
	return InstanceGrant{Exception: g.InstanceBotGrant, Default: groups.InstanceBotGranted(nil, mode), Effective: groups.InstanceBotGranted(g.InstanceBotGrant, mode)}, nil
}

func (s *Service) SetInstanceGrant(ctx context.Context, groupID int64, exception *bool) error {
	return store.SetInstanceBotGrant(ctx, s.o.DB, groupID, exception)
}

func (s *Service) View(ctx context.Context, groupID int64) (View, error) {
	d, err := s.o.Groups.Detail(ctx, groupID)
	if err != nil {
		return View{}, err
	}
	mode, err := s.o.Groups.Mode(ctx)
	if err != nil {
		return View{}, err
	}
	g := d.Group
	v := View{
		Implicit:         d.ServiceBot.Implicit,
		Serving:          d.Serving,
		NotServingReason: d.NotServingReason,
		MainBotStatus:    g.BotStatus,
	}
	if g.ServiceBotKind == store.ServiceBotKindNone {
		v.UnboundReason, v.UnboundAt = g.UnboundReason, g.UnboundAt
	}
	switch d.ServiceBot.Kind {
	case store.ServiceBotKindInstance:
		v.Current = &Current{Kind: store.ServiceBotKindInstance, Status: g.BotStatus}
	case store.ServiceBotKindUser:
		cur, err := s.userCurrent(ctx, &g, d.ServiceBot.BotID)
		if err != nil {
			return View{}, err
		}
		v.Current = cur
	}
	instance := Candidate{Kind: store.ServiceBotKindInstance, Selectable: groups.InstanceBotGranted(g.InstanceBotGrant, mode)}
	if !instance.Selectable {
		instance.Why = groups.WhyInstanceNotGranted
	}
	v.Candidates = []Candidate{instance}
	users, err := s.userCandidates(ctx, &g)
	if err != nil {
		return View{}, err
	}
	v.Candidates = append(v.Candidates, users...)
	return v, nil
}

func (s *Service) userCurrent(ctx context.Context, g *store.Group, botID *int64) (*Current, error) {
	cur := &Current{Kind: store.ServiceBotKindUser, BotID: botID}
	if botID == nil {
		return cur, nil
	}
	b, err := store.GetUserBot(ctx, s.o.DB, *botID)
	if errors.Is(err, store.ErrNotFound) {
		return cur, nil
	}
	if err != nil {
		return nil, err
	}
	reads := b.ReadsAllMessages
	cur.Username, cur.Name, cur.ReadsAllMessages = b.Username, b.Name, &reads
	if b.Username != "" {
		cur.DMLink = "https://t.me/" + b.Username
	}
	if cur.Owner, err = s.owner(ctx, b.OwnerTgID); err != nil {
		return nil, err
	}
	cur.Status = store.BotStatusLeft
	c, err := store.GetUserBotChat(ctx, s.o.DB, *botID, g.ChatID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if c != nil {
		admin := c.Status == store.BotStatusPresent && c.IsAdmin
		cur.Status, cur.IsAdmin = c.Status, &admin
	}
	return cur, nil
}

func (s *Service) owner(ctx context.Context, tgID int64) (*Owner, error) {
	o := &Owner{TelegramID: tgID}
	var u store.User
	err := s.o.DB.WithContext(ctx).Select("display_name").Where("telegram_id = ?", tgID).Take(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return o, nil
	}
	if err != nil {
		return nil, err
	}
	o.DisplayName = &u.DisplayName
	return o, nil
}

func (s *Service) userCandidates(ctx context.Context, g *store.Group) ([]Candidate, error) {
	var bots []store.UserBot
	err := s.o.DB.WithContext(ctx).
		Where("bot_id IN (SELECT bot_id FROM user_bot_chats WHERE chat_id = ? AND status = ?)", g.ChatID, store.BotStatusPresent).
		Order("bot_id").Find(&bots).Error
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(bots))
	for i := range bots {
		b := &bots[i]
		why, err := botWhy(ctx, s.o.DB, b)
		if err != nil {
			return nil, err
		}
		if why == "" {
			if why, err = grantWhy(ctx, s.o.DB, b.BotID, g.ID); err != nil {
				return nil, err
			}
		}
		id := b.BotID
		out = append(out, Candidate{Kind: store.ServiceBotKindUser, BotID: &id, Username: b.Username, Name: b.Name, Selectable: why == "", Why: why})
	}
	return out, nil
}

func (s *Service) Usernames(ctx context.Context, botIDs []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(botIDs) == 0 {
		return out, nil
	}
	var bots []store.UserBot
	if err := s.o.DB.WithContext(ctx).Select("bot_id", "username").Where("bot_id IN ?", botIDs).Find(&bots).Error; err != nil {
		return nil, err
	}
	for _, b := range bots {
		out[b.BotID] = b.Username
	}
	return out, nil
}

func (s *Service) Owners(ctx context.Context, tgIDs []int64) (map[int64]*Owner, error) {
	out := map[int64]*Owner{}
	for _, id := range tgIDs {
		if _, ok := out[id]; ok {
			continue
		}
		o, err := s.owner(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = o
	}
	return out, nil
}

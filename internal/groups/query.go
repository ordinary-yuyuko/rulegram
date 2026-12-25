package groups

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type GroupView struct {
	ID          int64
	ChatID      int64
	Title       string
	Type        string
	BotStatus   string
	Serving     bool
	AddedByID   *int64
	AddedByName *string
	JoinedAt    time.Time
	LeftAt      *time.Time
	PurgedAt    *time.Time

	GrantReferences      *bool
	GrantPublicPages     *bool
	GrantImages          *bool
	GrantPersonalChannel *bool
	GrantImageStorage    *bool

	ServiceBotKind     string
	ServiceBotID       *int64
	ServiceBotUsername *string
	InstanceBotGrant   *bool
	InstanceBotGranted bool `gorm:"-"`
}

type AllFilter struct {
	Q         string
	BotStatus string
	Serving   *bool
}

const groupColumns = "groups.id, groups.chat_id, groups.title, groups.type, groups.bot_status, groups.added_by_id, groups.added_by_name, groups.joined_at, groups.left_at, groups.purged_at, " +
	"groups.grant_references, groups.grant_public_pages, groups.grant_images, groups.grant_personal_channel, groups.grant_image_storage, " +
	"groups.service_bot_kind, groups.service_bot_id, groups.instance_bot_grant, user_bots.username AS service_bot_username"

const joinServiceUserBot = "LEFT JOIN user_bots ON groups.service_bot_kind = '" + store.ServiceBotKindUser + "' AND user_bots.bot_id = groups.service_bot_id"

func InstanceBotGranted(grant *bool, mode string) bool {
	if grant != nil {
		return *grant
	}
	return mode == store.AccessModeAllowlist
}

func fillGranted(v *GroupView, mode string) {
	v.InstanceBotGranted = InstanceBotGranted(v.InstanceBotGrant, mode)
}

func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + strings.ToLower(r.Replace(q)) + "%"
}

func (s *Service) ListAll(ctx context.Context, f AllFilter, beforeID int64, limit int) ([]GroupView, bool, error) {
	mode, err := s.Mode(ctx)
	if err != nil {
		return nil, false, err
	}
	q := s.o.DB.WithContext(ctx).Table("groups").Select(groupColumns+", ? AS serving", ServingColumn(mode)).Joins(joinServiceUserBot)
	if beforeID > 0 {
		q = q.Where("groups.id < ?", beforeID)
	}
	if text := strings.TrimSpace(f.Q); text != "" {
		if id, err := strconv.ParseInt(text, 10, 64); err == nil {
			q = q.Where("groups.chat_id = ?", id)
		} else {
			q = q.Where(`LOWER(groups.title) LIKE ? ESCAPE '\'`, likePattern(text))
		}
	}
	if f.BotStatus != "" {
		q = q.Where("groups.bot_status = ?", f.BotStatus)
	}
	if f.Serving != nil {
		if *f.Serving {
			q = q.Where(ServingSQL(mode))
		} else {
			q = q.Where("NOT (?)", ServingSQL(mode))
		}
	}
	var out []GroupView
	if err := q.Order("groups.id DESC").Limit(limit + 1).Scan(&out).Error; err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	for i := range out {
		fillGranted(&out[i], mode)
	}
	return out, more, nil
}

type MyGroupView struct {
	GroupView

	AdminType string
}

func (s *Service) ListMine(ctx context.Context, telegramID int64) ([]MyGroupView, error) {
	mode, err := s.Mode(ctx)
	if err != nil {
		return nil, err
	}
	var out []MyGroupView
	err = s.o.DB.WithContext(ctx).Table("groups").
		Select(groupColumns+", group_admins.admin_type, ? AS serving", ServingColumn(mode)).
		Joins("JOIN group_admins ON group_admins.group_id = groups.id").
		Joins(joinServiceUserBot).
		Where("group_admins.telegram_id = ?", telegramID).
		Order(clause.OrderBy{Expression: clause.Expr{SQL: "CASE WHEN groups.bot_status = ? THEN 0 ELSE 1 END, groups.title, groups.id", Vars: []any{store.BotStatusPresent}, WithoutParentheses: true}}).
		Scan(&out).Error
	for i := range out {
		fillGranted(&out[i].GroupView, mode)
	}
	return out, err
}

type GroupDetail struct {
	Group            store.Group
	Serving          bool
	NotServingReason string
	ServiceBot       ServiceBotView
	SendNodes        SendNodesView
	Admins           []store.GroupAdmin
}

type ServiceBotView struct {
	Kind       string
	BotID      *int64
	Username   *string
	Implicit   bool
	Delegation bool
}

type SendNodesView struct {
	Delegation bool
}

func (s *Service) Detail(ctx context.Context, groupID int64) (GroupDetail, error) {
	g, err := store.GetGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return GroupDetail{}, err
	}
	st, implicit, err := s.serviceState(ctx, g)
	if err != nil {
		return GroupDetail{}, err
	}
	admins, err := store.ListGroupAdmins(ctx, s.o.DB, groupID)
	if err != nil {
		return GroupDetail{}, err
	}
	sb := ServiceBotView{Delegation: g.ServiceBotDelegation, Implicit: implicit}
	switch {
	case implicit:
		sb.Kind = store.ServiceBotKindInstance
	case g.ServiceBotKind == store.ServiceBotKindInstance || g.ServiceBotKind == store.ServiceBotKindUser:
		sb.Kind, sb.BotID = g.ServiceBotKind, g.ServiceBotID
	}
	if sb.Kind == store.ServiceBotKindUser && sb.BotID != nil {
		b, err := store.GetUserBot(ctx, s.o.DB, *sb.BotID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return GroupDetail{}, err
		}
		if b != nil {
			sb.Username = &b.Username
		}
	}
	return GroupDetail{Group: *g, Serving: st.Serving, NotServingReason: st.Why, ServiceBot: sb,
		SendNodes: SendNodesView{Delegation: g.SendNodesDelegation}, Admins: admins}, nil
}

func (s *Service) GroupByChatID(ctx context.Context, chatID int64) (*store.Group, bool, error) {
	g, err := store.GetGroupByChatID(ctx, s.o.DB, chatID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return g, true, nil
}

func (s *Service) Group(ctx context.Context, groupID int64) (*store.Group, error) {
	return store.GetGroup(ctx, s.o.DB, groupID)
}

const (
	RefreshDone     = "refreshed"
	RefreshCooldown = "cooldown"
	RefreshFailed   = "failed"
)

type RefreshResult struct {
	Result     string
	RetryAfter time.Duration
}

// ManualCooldown is how long 刷新群信息 of g is still cooling down; 0 when it can run.
func (s *Service) ManualCooldown(ctx context.Context, g *store.Group) (time.Duration, error) {
	return s.o.KV.Remaining(ctx, kv.GroupManualKey(g.ID))
}

// RefreshInfo is 刷新群信息. A failed refresh still holds the cooldown, so retrying cannot hammer Telegram.
func (s *Service) RefreshInfo(ctx context.Context, g *store.Group) (RefreshResult, error) {
	key := kv.GroupManualKey(g.ID)
	ok, wait, err := s.o.KV.TakeCooldown(ctx, key, s.o.ManualCooldown)
	if err != nil {
		return RefreshResult{}, err
	}
	if !ok {
		return RefreshResult{Result: RefreshCooldown, RetryAfter: wait}, nil
	}
	if _, err := s.Sync(ctx, g, SyncOptions{WithChatInfo: true}); err != nil {
		if ctx.Err() != nil {
			return RefreshResult{}, ctx.Err()
		}
		wait, _ := s.o.KV.Remaining(ctx, key)
		return RefreshResult{Result: RefreshFailed, RetryAfter: wait}, nil
	}
	return RefreshResult{Result: RefreshDone, RetryAfter: s.o.ManualCooldown}, nil
}

const sweepBatch = 500

func (s *Service) SweepOnce(ctx context.Context, concurrency int) error {
	due := s.now().Add(-s.o.AdminRefresh)
	var list []store.Group
	err := s.o.DB.WithContext(ctx).
		Where("bot_status = ? AND (admins_synced_at IS NULL OR admins_synced_at < ?)", store.BotStatusPresent, due).
		// NULLs sort first in SQLite and last in PostgreSQL; ordering on IS NOT NULL makes both put them first.
		Order("(admins_synced_at IS NOT NULL), admins_synced_at").
		Limit(sweepBatch).Find(&list).Error
	if err != nil {
		return err
	}
	if concurrency < 1 {
		concurrency = 1
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for i := range list {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(g *store.Group) {
			defer wg.Done()
			defer func() { <-sem }()
			if _, err := s.Sync(ctx, g, SyncOptions{}); err != nil && !errors.Is(err, ErrBackedOff) {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(&list[i])
	}
	wg.Wait()
	if len(errs) > 0 {
		s.o.Log.InfoContext(ctx, "group sweep had failures", "groups", len(list), "failed", len(errs))
	}
	return ctx.Err()
}

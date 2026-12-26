package authz

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrUnknown   = errors.New("admin list unavailable")
)

const (
	ActionGroupView                  = "group.view"
	ActionGroupInfoRefresh           = "group.info.refresh"
	ActionGroupLLMUpstreamsView      = "group.llm_upstreams.view"
	ActionGroupLLMUpstreamsManage    = "group.llm_upstreams.manage"
	ActionGroupLLMUpstreamsDelegate  = "group.llm_upstreams.delegate"
	ActionInstanceGroups             = "instance.groups.list"
	ActionInstanceAccessMgr          = "instance.access.manage"
	ActionInstanceLLMUpstreams       = "instance.llm_upstreams.manage"
	ActionGroupBlueprintsView        = "group.blueprints.view"
	ActionGroupBlueprintsManage      = "group.blueprints.manage"
	ActionGroupRecordsView           = "group.records.view"
	ActionGroupRecordsDelete         = "group.records.delete"
	ActionGroupRetentionManage       = "group.retention.manage"
	ActionGroupBlueprintsGC          = "group.blueprints.gc"
	ActionInstanceBlueprints         = "instance.blueprints.manage"
	ActionInstanceProfiles           = "instance.profiles.manage"
	ActionGroupActionsView           = "group.actions.view"
	ActionGroupSettingsManage        = "group.settings.manage"
	ActionGroupRecordsExport         = "group.records.export"
	ActionGroupRecordsExportDelegate = "group.records.export.delegate"
	ActionInstanceRecordExports      = "instance.record_exports.manage"
	ActionGroupKVView                = "group.kv.view"
	ActionGroupKVManage              = "group.kv.manage"
	ActionGroupServiceBotManage      = "group.service_bot.manage"
	ActionGroupServiceBotDelegate    = "group.service_bot.delegate"
	ActionGroupSendNodesManage       = "group.send_nodes.manage"
	ActionGroupSendNodesEnable       = "group.send_nodes.enable"
	ActionInstanceBots               = "instance.bots.manage"
)

const (
	SwitchLLMUpstreamDelegation  = "llm_upstream_delegation"
	SwitchRecordExportDelegation = "record_export_delegation"
	SwitchServiceBotDelegation   = "service_bot_delegation"
	SwitchSendNodesDelegation    = "send_nodes_delegation"
)

// Entry is one 群操作: the 群管理类型 allowed to do it (empty means Root only), plus an optional
// group switch that, when on, also allows 群管理员.
type Entry struct {
	Types       []string
	AdminSwitch string
}

var Table = map[string]Entry{
	ActionGroupView:                  {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupInfoRefresh:           {Types: []string{store.AdminTypeOwner}},
	ActionGroupLLMUpstreamsView:      {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupLLMUpstreamsManage:    {Types: []string{store.AdminTypeOwner}, AdminSwitch: SwitchLLMUpstreamDelegation},
	ActionGroupLLMUpstreamsDelegate:  {Types: []string{store.AdminTypeOwner}},
	ActionInstanceGroups:             {},
	ActionInstanceAccessMgr:          {},
	ActionInstanceLLMUpstreams:       {},
	ActionGroupBlueprintsView:        {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupBlueprintsManage:      {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupRecordsView:           {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupRecordsDelete:         {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupRetentionManage:       {Types: []string{store.AdminTypeOwner}},
	ActionGroupBlueprintsGC:          {Types: []string{store.AdminTypeOwner}},
	ActionInstanceBlueprints:         {},
	ActionInstanceProfiles:           {},
	ActionGroupActionsView:           {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupSettingsManage:        {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupRecordsExport:         {Types: []string{store.AdminTypeOwner}, AdminSwitch: SwitchRecordExportDelegation},
	ActionGroupRecordsExportDelegate: {Types: []string{store.AdminTypeOwner}},
	ActionInstanceRecordExports:      {},
	ActionGroupKVView:                {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupKVManage:              {Types: []string{store.AdminTypeOwner, store.AdminTypeAdmin}},
	ActionGroupServiceBotManage:      {Types: []string{store.AdminTypeOwner}, AdminSwitch: SwitchServiceBotDelegation},
	ActionGroupServiceBotDelegate:    {Types: []string{store.AdminTypeOwner}},
	ActionGroupSendNodesManage:       {Types: []string{store.AdminTypeOwner}, AdminSwitch: SwitchSendNodesDelegation},
	ActionGroupSendNodesEnable:       {Types: []string{store.AdminTypeOwner}},
	ActionInstanceBots:               {},
}

func GroupActions() []string { return append([]string(nil), groupActions...) }

var groupActions = []string{
	ActionGroupView, ActionGroupInfoRefresh,
	ActionGroupLLMUpstreamsView, ActionGroupLLMUpstreamsManage, ActionGroupLLMUpstreamsDelegate,
	ActionGroupBlueprintsView, ActionGroupBlueprintsManage, ActionGroupRecordsView,
	ActionGroupRecordsDelete, ActionGroupRetentionManage, ActionGroupBlueprintsGC,
	ActionGroupActionsView, ActionGroupSettingsManage,
	ActionGroupRecordsExport, ActionGroupRecordsExportDelegate,
	ActionGroupKVView, ActionGroupKVManage,
	ActionGroupServiceBotManage, ActionGroupServiceBotDelegate,
	ActionGroupSendNodesManage, ActionGroupSendNodesEnable,
}

func switchOn(g *store.Group, name string) bool {
	if g == nil {
		return false
	}
	switch name {
	case SwitchLLMUpstreamDelegation:
		return g.LLMUpstreamDelegation
	case SwitchRecordExportDelegation:
		return g.RecordExportDelegation
	case SwitchServiceBotDelegation:
		return g.ServiceBotDelegation
	case SwitchSendNodesDelegation:
		return g.SendNodesDelegation
	}
	return false
}

func allowed(e Entry, adminType string, g *store.Group) bool {
	if slices.Contains(e.Types, adminType) {
		return true
	}
	return adminType == store.AdminTypeAdmin && e.AdminSwitch != "" && switchOn(g, e.AdminSwitch)
}

type Caller struct {
	TelegramID int64
	IsRoot     bool
}

type Grant struct {
	Group     *store.Group
	AdminType string
	SyncedAt  *time.Time
	Stale     bool
}

type RootOnly struct{}

func (RootOnly) Authorize(_ context.Context, c Caller, _ string, _ string) (Grant, error) {
	if c.IsRoot {
		return Grant{}, nil
	}
	return Grant{}, ErrNotFound
}

type Options struct {
	DB                 *gorm.DB
	Groups             *groups.Service
	RootIDs            []int64
	LoginConcurrency   int
	LoginRefreshBudget time.Duration
}

type Service struct {
	o     Options
	roots map[int64]struct{}
}

func New(o Options) *Service {
	if o.LoginConcurrency < 1 {
		o.LoginConcurrency = 1
	}
	if o.LoginRefreshBudget == 0 {
		o.LoginRefreshBudget = 10 * time.Second
	}
	roots := map[int64]struct{}{}
	for _, id := range o.RootIDs {
		roots[id] = struct{}{}
	}
	return &Service{o: o, roots: roots}
}

func (s *Service) IsRoot(id int64) bool {
	_, ok := s.roots[id]
	return ok
}

func (s *Service) Authorize(ctx context.Context, c Caller, action, groupIDParam string) (Grant, error) {
	entry, known := Table[action]
	if !known {
		return Grant{}, ErrNotFound
	}
	if groupIDParam == "" {
		if c.IsRoot {
			return Grant{}, nil
		}
		return Grant{}, ErrNotFound
	}
	id, err := strconv.ParseInt(groupIDParam, 10, 64)
	if err != nil {
		return Grant{}, ErrNotFound
	}
	g, err := s.o.Groups.Group(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return Grant{}, ErrNotFound
	}
	if err != nil {
		return Grant{}, err
	}
	if c.IsRoot {
		admin, err := store.GetGroupAdmin(ctx, s.o.DB, g.ID, c.TelegramID)
		t := ""
		if err == nil && g.BotStatus == store.BotStatusPresent {
			t = admin.AdminType
		}
		return Grant{Group: g, AdminType: t, SyncedAt: g.AdminsSyncedAt}, nil
	}
	if g.BotStatus != store.BotStatusPresent || (len(entry.Types) == 0 && entry.AdminSwitch == "") {
		return Grant{}, ErrNotFound
	}
	fr, err := s.freshness(ctx, action, g)
	if err != nil {
		if errors.Is(err, groups.ErrAdminsUnavailable) {
			return Grant{}, ErrUnknown
		}
		return Grant{}, err
	}
	if fr.Gone {
		return Grant{}, ErrNotFound
	}
	g = fr.Group
	admin, err := store.GetGroupAdmin(ctx, s.o.DB, g.ID, c.TelegramID)
	if errors.Is(err, store.ErrNotFound) {
		return Grant{}, ErrNotFound
	}
	if err != nil {
		return Grant{}, err
	}
	if !allowed(entry, admin.AdminType, g) {
		return Grant{}, ErrForbidden
	}
	return Grant{Group: g, AdminType: admin.AdminType, SyncedAt: g.AdminsSyncedAt, Stale: fr.Stale}, nil
}

// freshness decides 刷新群信息 on the current list while its cooldown runs: the refresh itself will
// answer "cooldown" without Telegram, and refreshing the list here would call Telegram anyway or
// turn a list older than three intervals into 503.
func (s *Service) freshness(ctx context.Context, action string, g *store.Group) (groups.Freshness, error) {
	if action == ActionGroupInfoRefresh {
		wait, err := s.o.Groups.ManualCooldown(ctx, g)
		if err != nil {
			return groups.Freshness{}, err
		}
		if wait > 0 {
			return groups.Freshness{Group: g, Stale: s.o.Groups.Stale(g)}, nil
		}
	}
	return s.o.Groups.EnsureFresh(ctx, g)
}

// AllowedActions is the group-scoped actions a caller may perform, for the frontend's buttons.
func AllowedActions(c Caller, adminType string, g *store.Group) []string {
	out := []string{}
	for _, a := range groupActions {
		if c.IsRoot || allowed(Table[a], adminType, g) {
			out = append(out, a)
		}
	}
	return out
}

type Eligibility int

const (
	No Eligibility = iota
	Yes
	Unknown
	BotsOnly
)

// Eligible is 登录权限. atLogin adds a bounded refresh of every stale allowlisted group, so a new
// admin whose promotion was never seen can still log in.
func (s *Service) Eligible(ctx context.Context, telegramID int64, atLogin bool) (Eligibility, error) {
	el, err := s.eligible(ctx, telegramID, atLogin)
	if err != nil || el != No {
		return el, err
	}
	n, err := store.CountUserBotsByOwner(ctx, s.o.DB, telegramID)
	if err != nil {
		return Unknown, err
	}
	if n > 0 {
		return BotsOnly, nil
	}
	return No, nil
}

func (s *Service) eligible(ctx context.Context, telegramID int64, atLogin bool) (Eligibility, error) {
	mode, err := s.o.Groups.Mode(ctx)
	if err != nil {
		return Unknown, err
	}
	if mode != store.AccessModeAllowlist || s.IsRoot(telegramID) {
		return Yes, nil
	}
	cands, err := s.candidates(ctx, telegramID)
	if err != nil {
		return Unknown, err
	}
	for i := range cands {
		if !s.o.Groups.Stale(&cands[i]) {
			return Yes, nil
		}
	}
	unknown := false
	for i := range cands {
		fr, err := s.o.Groups.EnsureFresh(ctx, &cands[i])
		if err != nil {
			if errors.Is(err, groups.ErrAdminsUnavailable) {
				unknown = true
				continue
			}
			return Unknown, err
		}
		if fr.Gone {
			continue
		}
		if fr.Stale {
			return Yes, nil
		}
		if _, err := store.GetGroupAdmin(ctx, s.o.DB, fr.Group.ID, telegramID); err == nil {
			return Yes, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return Unknown, err
		}
	}
	if atLogin {
		u, err := s.refreshAll(ctx, telegramID)
		if err != nil {
			return Unknown, err
		}
		if u == Yes {
			return Yes, nil
		}
		if u == Unknown {
			unknown = true
		}
	}
	if unknown {
		return Unknown, nil
	}
	return No, nil
}

func (s *Service) candidates(ctx context.Context, telegramID int64) ([]store.Group, error) {
	var out []store.Group
	err := s.o.DB.WithContext(ctx).Model(&store.Group{}).
		Joins("JOIN group_admins ON group_admins.group_id = groups.id").
		Where("group_admins.telegram_id = ? AND groups.bot_status = ? AND groups.chat_id IN (SELECT chat_id FROM group_allowlist)", telegramID, store.BotStatusPresent).
		Find(&out).Error
	return out, err
}

func (s *Service) refreshAll(ctx context.Context, telegramID int64) (Eligibility, error) {
	var stale []store.Group
	err := s.o.DB.WithContext(ctx).
		Where("bot_status = ? AND chat_id IN (SELECT chat_id FROM group_allowlist)", store.BotStatusPresent).
		Find(&stale).Error
	if err != nil {
		return Unknown, err
	}
	stale = slices.DeleteFunc(stale, func(g store.Group) bool { return !s.o.Groups.Stale(&g) })
	if len(stale) == 0 {
		return No, nil
	}
	rctx, cancel := context.WithTimeout(ctx, s.o.LoginRefreshBudget)
	defer cancel()
	sem := make(chan struct{}, s.o.LoginConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := false
	for i := range stale {
		select {
		case sem <- struct{}{}:
		case <-rctx.Done():
		}
		if rctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(g *store.Group) {
			defer wg.Done()
			defer func() { <-sem }()
			// Running out of the login budget is not a failure: the decision falls back to the lists we have.
			if _, err := s.o.Groups.EnsureFresh(rctx, g); errors.Is(err, groups.ErrAdminsUnavailable) && rctx.Err() == nil {
				mu.Lock()
				failed = true
				mu.Unlock()
			}
		}(&stale[i])
	}
	wg.Wait()
	cands, err := s.candidates(ctx, telegramID)
	if err != nil {
		return Unknown, err
	}
	// Candidates left stale here are the ones step ② could not refresh; their old list is not usable.
	for i := range cands {
		if !s.o.Groups.Stale(&cands[i]) {
			return Yes, nil
		}
	}
	if len(cands) > 0 || failed {
		return Unknown, nil
	}
	return No, nil
}

package groups

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func ModeAllows(mode string, allowlisted bool) bool {
	return mode != store.AccessModeAllowlist || allowlisted
}

// ServingSQL and ServingColumn are ServiceState's verdict as SQL on the groups table; tests keep the
// three in step.
func ServingSQL(mode string) clause.Expr {
	userBot := gorm.Expr("groups.service_bot_kind = ? AND EXISTS (SELECT 1 FROM user_bots ub WHERE ub.bot_id = groups.service_bot_id"+
		" AND NOT EXISTS (SELECT 1 FROM user_bot_blocks ubb WHERE ubb.bot_id = ub.bot_id)"+
		" AND NOT EXISTS (SELECT 1 FROM bot_registrants br WHERE br.tg_id = ub.owner_tg_id AND br.banned = ?)"+
		" AND ub.token_state = ? AND ub.occupied_since IS NULL"+
		" AND EXISTS (SELECT 1 FROM user_bot_chats ubc WHERE ubc.bot_id = ub.bot_id AND ubc.chat_id = groups.chat_id AND ubc.status = ?)"+
		" AND EXISTS (SELECT 1 FROM user_bot_grants ubg WHERE ubg.bot_id = ub.bot_id AND ubg.group_id = groups.id AND ubg.allowed = ?))",
		store.ServiceBotKindUser, true, store.UserBotTokenOK, store.BotStatusPresent, true)
	if mode == store.AccessModeAllowlist {
		return gorm.Expr("groups.bot_status = ? AND groups.chat_id IN (SELECT chat_id FROM group_allowlist) AND "+
			"((groups.service_bot_kind IN (?, ?) AND (groups.instance_bot_grant IS NULL OR groups.instance_bot_grant = ?)) OR (?))",
			store.BotStatusPresent, "", store.ServiceBotKindInstance, true, userBot)
	}
	return gorm.Expr("groups.bot_status = ? AND ((groups.service_bot_kind = ? AND groups.instance_bot_grant = ?) OR (?))",
		store.BotStatusPresent, store.ServiceBotKindInstance, true, userBot)
}

func ServingColumn(mode string) clause.Expr {
	return gorm.Expr("(?)", ServingSQL(mode))
}

func (s *Service) Mode(ctx context.Context) (string, error) {
	st, err := store.GetAccessMode(ctx, s.o.DB)
	return st.Value, err
}

const (
	WhyNotAdmitted        = "not_admitted"
	WhyMainBotAbsent      = "main_bot_absent"
	WhyNoneSelected       = "none_selected"
	WhyUnbound            = "unbound"
	WhyInstanceNotGranted = "instance_not_granted"
	WhyBotMissing         = "bot_missing"
	WhyBotDisabled        = "bot_disabled"
	WhyRegistrantBanned   = "registrant_banned"
	WhyTokenInvalid       = "token_invalid"
	WhyOccupied           = "occupied"
	WhyBotAbsent          = "bot_absent"
	WhyNotAllowed         = "not_allowed"
)

type ServiceState struct {
	Admitted bool
	BotID    int64
	Epoch    int64
	Serving  bool
	Why      string
}

func (s *Service) ServiceState(ctx context.Context, g *store.Group) (ServiceState, error) {
	st, _, err := s.serviceState(ctx, g)
	return st, err
}

func (s *Service) serviceState(ctx context.Context, g *store.Group) (ServiceState, bool, error) {
	if g == nil {
		return ServiceState{Why: WhyMainBotAbsent}, false, nil
	}
	mode, err := s.Mode(ctx)
	if err != nil {
		return ServiceState{}, false, err
	}
	allowlisted := false
	if mode == store.AccessModeAllowlist {
		if allowlisted, err = store.AllowlistContains(ctx, s.o.DB, g.ChatID); err != nil {
			return ServiceState{}, false, err
		}
	}
	implicit := g.ServiceBotKind == "" && mode == store.AccessModeAllowlist && allowlisted
	st := judge(g, mode, allowlisted, s.o.BotID)
	if st.Admitted && g.ServiceBotKind == store.ServiceBotKindUser {
		why, err := s.userBotWhy(ctx, g, st.BotID)
		if err != nil {
			return ServiceState{}, false, err
		}
		st.Why, st.Serving = why, why == ""
	}
	return st, implicit, nil
}

func (s *Service) userBotWhy(ctx context.Context, g *store.Group, botID int64) (string, error) {
	db := s.o.DB
	b, err := store.GetUserBot(ctx, db, botID)
	if errors.Is(err, store.ErrNotFound) {
		return WhyBotMissing, nil
	}
	if err != nil {
		return "", err
	}
	if blocked, err := store.IsUserBotBlocked(ctx, db, botID); err != nil || blocked {
		return WhyBotDisabled, err
	}
	if banned, err := store.IsRegistrantBanned(ctx, db, b.OwnerTgID); err != nil || banned {
		return WhyRegistrantBanned, err
	}
	if b.TokenState != store.UserBotTokenOK {
		return WhyTokenInvalid, nil
	}
	if b.OccupiedSince != nil {
		return WhyOccupied, nil
	}
	c, err := store.GetUserBotChat(ctx, db, botID, g.ChatID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if c == nil || c.Status != store.BotStatusPresent {
		return WhyBotAbsent, nil
	}
	gr, err := store.GetUserBotGrant(ctx, db, botID, g.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if gr == nil || !gr.Allowed {
		return WhyNotAllowed, nil
	}
	return "", nil
}

func judge(g *store.Group, mode string, allowlisted bool, mainBotID int64) ServiceState {
	st := ServiceState{Epoch: g.ServiceBotEpoch}
	if !ModeAllows(mode, allowlisted) {
		st.Why = WhyNotAdmitted
		return st
	}
	if g.BotStatus != store.BotStatusPresent {
		st.Why = WhyMainBotAbsent
		return st
	}
	st.Admitted = true
	allowlistMode := mode == store.AccessModeAllowlist
	kind := g.ServiceBotKind
	switch kind {
	case "":
		if !allowlistMode || !allowlisted {
			st.Why = WhyNoneSelected
			return st
		}
		kind = store.ServiceBotKindInstance
	case store.ServiceBotKindNone:
		st.Why = WhyUnbound
		return st
	}
	switch kind {
	case store.ServiceBotKindInstance:
		st.BotID = mainBotID
		if (g.InstanceBotGrant == nil || !*g.InstanceBotGrant) && (g.InstanceBotGrant != nil || !allowlistMode) {
			st.Why = WhyInstanceNotGranted
			return st
		}
		st.Serving = true
		return st
	default:
		if g.ServiceBotID != nil {
			st.BotID = *g.ServiceBotID
		}
		st.Why = WhyBotMissing
		return st
	}
}

// Enforce makes the bot leave a group the allowlist blocks. notice is false for retries, so a
// group sees the leave notice at most once per leave.
func (s *Service) Enforce(ctx context.Context, chatID int64, notice bool) {
	ctx = context.WithoutCancel(ctx)
	wait, err := s.o.KV.Remaining(ctx, kv.GroupBackoffKey(chatID))
	if err != nil {
		s.o.Log.WarnContext(ctx, "read group backoff failed", "chat_id", chatID, "err", err)
	}
	if err != nil || wait > 0 {
		// Retries come with notice=false, so a skipped noticed leave must leave its notice pending.
		if notice && s.o.LeaveNotice {
			if perr := s.o.KV.SetBackoff(ctx, kv.GroupNoticeKey(chatID), pendingNoticeTTL); perr != nil {
				s.o.Log.WarnContext(ctx, "keep leave notice pending failed", "chat_id", chatID, "err", perr)
			}
		}
		return
	}
	if s.o.LeaveNotice && s.takeNotice(ctx, chatID, notice) {
		s.Notify(ctx, chatID, botmsg.KindLeaveNotice)
	}
	err = s.o.TG.LeaveChat(ctx, chatID)
	if err != nil {
		kind, _, retry := telegram.Classify(err)
		if kind != telegram.KindGone {
			d := s.o.Backoff
			if kind == telegram.KindRateLimited && retry > 0 {
				d = retry
			}
			if berr := s.o.KV.SetBackoff(ctx, kv.GroupBackoffKey(chatID), d); berr != nil {
				s.o.Log.WarnContext(ctx, "set group backoff failed", "chat_id", chatID, "err", berr)
			}
			s.o.Log.InfoContext(ctx, "leave group failed", "chat_id", chatID, "err", err)
			return
		}
	}
	if err := s.Observe(ctx, Observation{ChatID: chatID, Present: new(false), Source: SourceProbe}); err != nil {
		s.o.Log.WarnContext(ctx, "record leave failed", "chat_id", chatID, "err", err)
	}
}

const pendingNoticeTTL = time.Hour

// takeNotice says whether this leave carries the notice: an explicit one, or one a leave skipped by
// backoff left pending. Taking the pending marker either way keeps it to one notice per leave.
func (s *Service) takeNotice(ctx context.Context, chatID int64, notice bool) bool {
	pending, err := s.o.KV.Take(ctx, kv.GroupNoticeKey(chatID))
	if err != nil {
		s.o.Log.WarnContext(ctx, "take pending leave notice failed", "chat_id", chatID, "err", err)
	}
	return notice || pending
}

func (s *Service) EnforceRemoved(ctx context.Context, chatID int64) {
	g, err := store.GetGroupByChatID(ctx, s.o.DB, chatID)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		s.o.Log.WarnContext(ctx, "load group failed", "chat_id", chatID, "err", err)
		return
	}
	if g.BotStatus != store.BotStatusPresent {
		return
	}
	s.Enforce(ctx, chatID, true)
}

func (s *Service) Notify(ctx context.Context, chatID int64, kind botmsg.MessageKind) {
	if err := s.o.TG.SendGroupMessage(ctx, chatID, botmsg.Text(s.o.DefaultLocale, kind, nil)); err != nil {
		s.o.Log.InfoContext(ctx, "send group message failed", "chat_id", chatID, "err", err)
	}
}

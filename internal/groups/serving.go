package groups

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/rulegram/internal/botmsg"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/telegram"
)

func ModeAllows(mode string, allowlisted bool) bool {
	return mode != store.AccessModeAllowlist || allowlisted
}

// Serving is the rules ServingSQL covers, for a group whose allowlist membership is known: the main
// bot is in the group and the mode admits it.
func Serving(g *store.Group, mode string, allowlisted bool) bool {
	return g != nil && g.BotStatus == store.BotStatusPresent && ModeAllows(mode, allowlisted)
}

// ServingSQL is Serving as a condition on the groups table; tests keep it in step with ServiceState.
func ServingSQL(mode string) clause.Expr {
	if mode == store.AccessModeAllowlist {
		return gorm.Expr("groups.bot_status = ? AND groups.chat_id IN (SELECT chat_id FROM group_allowlist)", store.BotStatusPresent)
	}
	return gorm.Expr("groups.bot_status = ?", store.BotStatusPresent)
}

func ServingColumn(mode string) clause.Expr {
	if mode == store.AccessModeAllowlist {
		return gorm.Expr("(groups.bot_status = ? AND groups.chat_id IN (SELECT chat_id FROM group_allowlist))", store.BotStatusPresent)
	}
	return gorm.Expr("(groups.bot_status = ?)", store.BotStatusPresent)
}

func (s *Service) Mode(ctx context.Context) (string, error) {
	st, err := store.GetAccessMode(ctx, s.o.DB)
	return st.Value, err
}

const (
	WhyNotAdmitted   = "not_admitted"
	WhyMainBotAbsent = "main_bot_absent"
)

type ServiceState struct {
	Admitted bool
	BotID    int64
	Epoch    int64
	Serving  bool
	Why      string
}

func (s *Service) ServiceState(ctx context.Context, g *store.Group) (ServiceState, error) {
	if g == nil {
		return ServiceState{Why: WhyMainBotAbsent}, nil
	}
	mode, err := s.Mode(ctx)
	if err != nil {
		return ServiceState{}, err
	}
	allowlisted := false
	if mode == store.AccessModeAllowlist {
		if allowlisted, err = store.AllowlistContains(ctx, s.o.DB, g.ChatID); err != nil {
			return ServiceState{}, err
		}
	}
	if !ModeAllows(mode, allowlisted) {
		return ServiceState{Why: WhyNotAdmitted}, nil
	}
	if g.BotStatus != store.BotStatusPresent {
		return ServiceState{Why: WhyMainBotAbsent}, nil
	}
	return ServiceState{Admitted: true, BotID: s.o.BotID, Serving: true}, nil
}

// Enforce makes the bot leave a group the allowlist blocks. notice is false for retries, so a
// group sees the leave notice at most once per leave.
func (s *Service) Enforce(ctx context.Context, chatID int64, notice bool) {
	ctx = context.WithoutCancel(ctx)
	wait, err := s.o.KV.Remaining(ctx, kv.GroupBackoffKey(chatID))
	if err != nil {
		s.o.Log.Warn("read group backoff failed", "chat_id", chatID, "err", err)
	}
	if err != nil || wait > 0 {
		// Retries come with notice=false, so a skipped noticed leave must leave its notice pending.
		if notice && s.o.LeaveNotice {
			if perr := s.o.KV.SetBackoff(ctx, kv.GroupNoticeKey(chatID), pendingNoticeTTL); perr != nil {
				s.o.Log.Warn("keep leave notice pending failed", "chat_id", chatID, "err", perr)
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
				s.o.Log.Warn("set group backoff failed", "chat_id", chatID, "err", berr)
			}
			s.o.Log.Info("leave group failed", "chat_id", chatID, "err", err)
			return
		}
	}
	if err := s.Observe(ctx, Observation{ChatID: chatID, Present: boolPtr(false), Source: SourceProbe}); err != nil {
		s.o.Log.Warn("record leave failed", "chat_id", chatID, "err", err)
	}
}

const pendingNoticeTTL = time.Hour

// takeNotice says whether this leave carries the notice: an explicit one, or one a leave skipped by
// backoff left pending. Taking the pending marker either way keeps it to one notice per leave.
func (s *Service) takeNotice(ctx context.Context, chatID int64, notice bool) bool {
	pending, err := s.o.KV.Take(ctx, kv.GroupNoticeKey(chatID))
	if err != nil {
		s.o.Log.Warn("take pending leave notice failed", "chat_id", chatID, "err", err)
	}
	return notice || pending
}

func (s *Service) EnforceRemoved(ctx context.Context, chatID int64) {
	g, err := store.GetGroupByChatID(ctx, s.o.DB, chatID)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		s.o.Log.Warn("load group failed", "chat_id", chatID, "err", err)
		return
	}
	if g.BotStatus != store.BotStatusPresent {
		return
	}
	s.Enforce(ctx, chatID, true)
}

func (s *Service) Notify(ctx context.Context, chatID int64, kind botmsg.MessageKind) {
	if err := s.o.TG.SendGroupMessage(ctx, chatID, botmsg.Text(s.o.DefaultLocale, kind, nil)); err != nil {
		s.o.Log.Info("send group message failed", "chat_id", chatID, "err", err)
	}
}

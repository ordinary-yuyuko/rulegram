package bot

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

const (
	occupiedAfter = 60 * time.Second
	conflictQuiet = 35 * time.Second
	lastEvery     = 10 * time.Second
	dmCooldown    = 10 * time.Minute
)

type UserBots interface {
	Wanted(ctx context.Context) ([]userbots.Want, error)
	Register(ctx context.Context, f userbots.Forward) userbots.Reply
	ObserveSelf(ctx context.Context, botID int64, chat userbots.Chat, status string, isAdmin bool) error
	Seen(ctx context.Context, botID int64, chat userbots.Chat) error
	MarkTokenInvalid(ctx context.Context, botID, tokenRev int64)
	MarkOccupied(ctx context.Context, botID int64, at time.Time)
	ClearOccupied(ctx context.Context, botID int64)
}

type botKV interface {
	TakeCooldown(ctx context.Context, key string, d time.Duration) (bool, time.Duration, error)
	SetBotLast(ctx context.Context, botID int64, at time.Time) error
}

var userAllowedUpdates = slices.DeleteFunc(slices.Clone(AllowedUpdates), func(s string) bool { return s == "callback_query" })

type userPoll struct {
	h       *handler
	spec    PollSpec
	after   time.Duration
	quiet   time.Duration
	now     func() time.Time
	holding func() bool

	mu         sync.Mutex
	first      time.Time
	last       time.Time
	conflicted bool
	lastWrite  time.Time
}

func (h *handler) userStarter(cfg Config, holding func() bool, now func() time.Time) func(context.Context, PollSpec) (stopper, error) {
	after, quiet := cfg.OccupiedAfter, cfg.ConflictQuiet
	if after == 0 {
		after = occupiedAfter
	}
	if quiet == 0 {
		quiet = conflictQuiet
	}
	return func(ctx context.Context, spec PollSpec) (stopper, error) {
		u := &userPoll{h: h, spec: spec, after: after, quiet: quiet, now: now, holding: holding}
		pc := pollerConfig{
			Token: spec.Token, Endpoint: cfg.Endpoint, Client: cfg.HTTPClient, Allowed: userAllowedUpdates,
			Log: h.log.With("bot_id", spec.BotID), Wait: realWait, Route: u.route, OnError: u.onError,
			// No deleteWebhook, unlike the main bot: it would delete a webhook the registrant set up
			// themselves.
		}
		if spec.OccupiedSince != nil {
			pc.Watch = u.trial
		}
		return startPoller(ctx, pc)
	}
}

func (u *userPoll) onError(err error, cancel context.CancelFunc) {
	ctx := context.Background()
	switch {
	case errors.Is(err, tgbot.ErrorUnauthorized):
		u.h.userBots.MarkTokenInvalid(ctx, u.spec.BotID, u.spec.Rev)
		cancel()
	case errors.Is(err, tgbot.ErrorConflict):

		u.mu.Lock()
		defer u.mu.Unlock()
		if u.spec.OccupiedSince != nil {
			u.conflicted = true
			cancel()
			return
		}
		now := u.now()
		if u.first.IsZero() || now.Sub(u.last) >= u.quiet {
			u.first = now
		}
		u.last = now
		// The window must stay longer than the lease TTL: during a handover the old leader polls
		// until its lease runs out, and a shorter window would take that for an occupied bot.
		if now.Sub(u.first) >= u.after && u.holding() {
			u.h.userBots.MarkOccupied(ctx, u.spec.BotID, now)
			cancel()
		}
	}
}

func (u *userPoll) trial(ctx context.Context, _ context.CancelFunc) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(u.quiet):
	}
	u.mu.Lock()
	conflicted := u.conflicted
	u.mu.Unlock()
	if !conflicted && ctx.Err() == nil {
		u.h.userBots.ClearOccupied(context.WithoutCancel(ctx), u.spec.BotID)
	}
}

func (u *userPoll) route(work context.Context, d *dispatcher) tgbot.HandlerFunc {
	return func(_ context.Context, b *tgbot.Bot, upd *models.Update) {
		u.touch(work)
		u.handle(work, d, b, upd)
	}
}

func (u *userPoll) touch(ctx context.Context) {
	if u.h.kv == nil {
		return
	}
	now := time.Now()
	u.mu.Lock()
	due := now.Sub(u.lastWrite) >= lastEvery
	if due {
		u.lastWrite = now
	}
	u.mu.Unlock()
	if !due {
		return
	}
	if err := u.h.kv.SetBotLast(ctx, u.spec.BotID, now); err != nil {
		u.h.log.WarnContext(ctx, "write bot last update failed", "bot_id", u.spec.BotID, "err", err)
	}
}

func (u *userPoll) handle(ctx context.Context, d *dispatcher, b *tgbot.Bot, upd *models.Update) {
	u.h.trace(ctx, upd)
	if m := upd.Message; m != nil && m.Chat.Type == models.ChatTypePrivate {
		if m.From != nil {
			d.Submit(ctx, m.From.ID, func(ctx context.Context) { u.onDM(ctx, b, m) })
		}
		return
	}
	if cm := upd.MyChatMember; cm != nil {
		if isGroup(cm.Chat.Type) {
			d.Submit(ctx, cm.Chat.ID, func(ctx context.Context) { u.onSelf(ctx, cm) })
		}
		return
	}
	c := chatOf(upd)
	if !isGroup(c.Type) {
		return
	}
	d.Submit(ctx, c.ID, func(ctx context.Context) {
		if err := u.h.userBots.Seen(ctx, u.spec.BotID, userbots.Chat{ID: c.ID, Title: c.Title, Type: string(c.Type)}); err != nil {
			u.h.log.WarnContext(ctx, "record user bot chat failed", "bot_id", u.spec.BotID, "err", err)
		}
		u.serve(ctx, c, upd)
	})
}

func (u *userPoll) serve(ctx context.Context, chat models.Chat, upd *models.Update) {
	h := u.h
	if h.groups == nil || h.intake == nil {
		return
	}
	g, ok, err := h.groups.GroupByChatID(ctx, chat.ID)
	if err != nil {
		h.logErr("load group failed", chat.ID, err)
		return
	}
	if !ok {
		return
	}
	st, err := h.groups.ServiceState(ctx, g)
	if err != nil {
		h.logErr("check serving failed", chat.ID, err)
		return
	}
	if !st.Serving || st.BotID != u.spec.BotID {
		return
	}
	src := intake.Source{BotID: u.spec.BotID}
	switch {
	case upd.Message != nil:
		h.deleteService(ctx, g, st, upd.Message)
		h.accept(ctx, src, chat, upd.Message)
	case upd.EditedMessage != nil:
		h.accept(ctx, src, chat, upd.EditedMessage)
	case upd.ChatJoinRequest != nil:
		h.logErr("intake accept failed", chat.ID, h.intake.Accept(ctx, src, chat.ID, joinRequestSnapshot(chat, upd.ChatJoinRequest)))
	case upd.ChatMember != nil:
		cm := upd.ChatMember
		if telegram.MemberUser(cm.NewChatMember) != nil && telegram.MemberPresent(cm.NewChatMember) && !telegram.MemberPresent(cm.OldChatMember) {
			h.logErr("intake accept failed", chat.ID, h.intake.Accept(ctx, src, chat.ID, joinSnapshot(chat, cm)))
		}
	}
}

func (u *userPoll) onSelf(ctx context.Context, cm *models.ChatMemberUpdated) {
	status, admin := store.BotStatusLeft, false
	switch m := cm.NewChatMember; m.Type {
	case models.ChatMemberTypeOwner, models.ChatMemberTypeMember:
		status = store.BotStatusPresent
	case models.ChatMemberTypeAdministrator:
		status, admin = store.BotStatusPresent, true
	case models.ChatMemberTypeRestricted:
		if m.Restricted != nil && m.Restricted.IsMember {
			status = store.BotStatusPresent
		}
	case models.ChatMemberTypeLeft, models.ChatMemberTypeBanned:
	}
	chat := userbots.Chat{ID: cm.Chat.ID, Title: cm.Chat.Title, Type: string(cm.Chat.Type)}
	if err := u.h.userBots.ObserveSelf(ctx, u.spec.BotID, chat, status, admin); err != nil {
		u.h.log.WarnContext(ctx, "record user bot membership failed", "bot_id", u.spec.BotID, "err", err)
	}
}

func (u *userPoll) onDM(ctx context.Context, b *tgbot.Bot, m *models.Message) {
	if u.h.kv == nil {
		return
	}
	ok, _, err := u.h.kv.TakeCooldown(ctx, kv.UserBotDMKey(u.spec.BotID, m.From.ID), dmCooldown)
	if err != nil {
		u.h.log.WarnContext(ctx, "user bot reply cooldown failed", "bot_id", u.spec.BotID, "err", err)
		return
	}
	if ok {
		u.h.send(ctx, b, m.Chat.ID, botmsg.Text(m.From.LanguageCode, botmsg.KindUserBotAbout, nil), nil)
	}
}

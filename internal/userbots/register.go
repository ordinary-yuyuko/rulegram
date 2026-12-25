package userbots

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

const (
	OriginUser    = "user"
	OriginHidden  = "hidden"
	OriginChat    = "chat"
	OriginChannel = "channel"
)

type Forward struct {
	FromID         int64
	OriginKind     string
	OriginID       int64
	OriginIsBot    bool
	OriginUsername string
	Text           string
}

const (
	ReplyRateLimited       = "rate_limited"
	ReplyNoAccount         = "no_account"
	ReplyBanned            = "banned"
	ReplyNotEligible       = "not_eligible"
	ReplyHiddenOrigin      = "hidden_origin"
	ReplyNotBotFather      = "not_botfather"
	ReplyNoToken           = "no_token"
	ReplyMainBot           = "main_bot"
	ReplyTokenInvalid      = "token_invalid"
	ReplyTryLater          = "try_later"
	ReplyOwnedByOther      = "owned_by_other"
	ReplyAlreadyRegistered = "already_registered"
	ReplyTotalLimit        = "total_limit"
	ReplyPerUserLimit      = "per_user_limit"
	ReplyDailyLimit        = "daily_limit"
	ReplyRegistered        = "registered"
	ReplyTokenReplaced     = "token_replaced"
	ReplyTransferred       = "transferred"
)

var replyKinds = map[string]botmsg.MessageKind{
	ReplyRateLimited:       botmsg.KindRegRateLimited,
	ReplyNoAccount:         botmsg.KindRegNoAccount,
	ReplyBanned:            botmsg.KindRegBanned,
	ReplyNotEligible:       botmsg.KindRegNotEligible,
	ReplyHiddenOrigin:      botmsg.KindRegHiddenOrigin,
	ReplyNotBotFather:      botmsg.KindRegNotBotFather,
	ReplyNoToken:           botmsg.KindRegNoToken,
	ReplyMainBot:           botmsg.KindRegMainBot,
	ReplyTokenInvalid:      botmsg.KindRegTokenInvalid,
	ReplyTryLater:          botmsg.KindRegTryLater,
	ReplyOwnedByOther:      botmsg.KindRegOwnedByOther,
	ReplyAlreadyRegistered: botmsg.KindRegAlreadyRegistered,
	ReplyTotalLimit:        botmsg.KindRegTotalLimit,
	ReplyPerUserLimit:      botmsg.KindRegPerUserLimit,
	ReplyDailyLimit:        botmsg.KindRegDailyLimit,
	ReplyRegistered:        botmsg.KindRegRegistered,
	ReplyTokenReplaced:     botmsg.KindRegTokenReplaced,
	ReplyTransferred:       botmsg.KindRegTransferred,
}

type Reply struct {
	Code string
	Kind botmsg.MessageKind
	Args map[string]string
}

func reply(code string, args map[string]string) Reply {
	return Reply{Code: code, Kind: replyKinds[code], Args: args}
}

var tokenPattern = regexp.MustCompile(`[0-9]+:[A-Za-z0-9_-]{30,}`)

func FindToken(text string) (string, bool) {
	m := tokenPattern.FindAllString(text, -1)
	if len(m) != 1 {
		return "", false
	}
	return m[0], true
}

type limitHitError struct{ code, limit string }

func (e *limitHitError) Error() string { return "user bot registration: " + e.code }

type registration struct {
	botID    int64
	owner    int64
	token    string
	username string
	name     string
	readsAll bool
	mode     string
}

const (
	modeNew      = "new"
	modeReplace  = "replace"
	modeTransfer = "transfer"
)

func (s *Service) Register(ctx context.Context, f Forward) Reply {
	root := s.isRoot(f.FromID)
	settings, err := s.Settings(ctx)
	if err != nil {
		s.o.Log.WarnContext(ctx, "load user bot settings failed", "err", err)
		return reply(ReplyTryLater, nil)
	}
	if !root {
		ok, _, err := s.o.KV.AllowKey(ctx, kv.BotRegRateKey(f.FromID), settings.RegisterPerMinute, time.Minute)
		if err != nil {
			s.o.Log.WarnContext(ctx, "registration rate limit failed", "err", err)
			return reply(ReplyTryLater, nil)
		}
		if !ok {
			return reply(ReplyRateLimited, nil)
		}
	}

	var n int64
	if err := s.o.DB.WithContext(ctx).Model(&store.User{}).Where("telegram_id = ?", f.FromID).Count(&n).Error; err != nil {
		return reply(ReplyTryLater, nil)
	}
	if n == 0 {
		return reply(ReplyNoAccount, nil)
	}
	if banned, err := store.IsRegistrantBanned(ctx, s.o.DB, f.FromID); err != nil {
		return reply(ReplyTryLater, nil)
	} else if banned {
		return reply(ReplyBanned, nil)
	}
	tier := authz.Yes
	if !root && s.o.Eligibility != nil {
		el, err := s.o.Eligibility.Eligible(ctx, f.FromID, false)
		switch {
		case err != nil || el == authz.Unknown:
			return reply(ReplyTryLater, nil)
		case el == authz.No:
			return reply(ReplyNotEligible, nil)
		}
		tier = el
	}

	switch {
	case f.OriginKind == OriginHidden:
		return reply(ReplyHiddenOrigin, nil)
	case f.OriginKind != OriginUser || f.OriginID != s.o.BotFatherID || !f.OriginIsBot || f.OriginUsername != "BotFather":
		return reply(ReplyNotBotFather, nil)
	}
	token, ok := FindToken(f.Text)
	if !ok {
		return reply(ReplyNoToken, nil)
	}
	prefix, _, _ := strings.Cut(token, ":")
	botID, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || botID <= 0 {
		return reply(ReplyNoToken, nil)
	}
	if botID == s.o.MainBotID {
		return reply(ReplyMainBot, nil)
	}
	if tier == authz.BotsOnly {
		b, err := store.GetUserBot(ctx, s.o.DB, botID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return reply(ReplyTryLater, nil)
		}
		if b == nil || b.OwnerTgID != f.FromID {
			return reply(ReplyNotEligible, nil)
		}
	}

	me, code := s.getMe(ctx, token)
	if code != "" {
		return reply(code, nil)
	}
	if me.ID != botID {
		return reply(ReplyTokenInvalid, nil)
	}

	r := registration{botID: botID, owner: f.FromID, token: token, username: me.Username, name: me.FirstName, readsAll: me.CanReadAllGroupMessages, mode: modeNew}
	existing, err := store.GetUserBot(ctx, s.o.DB, botID)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return reply(ReplyTryLater, nil)
	case existing.OwnerTgID == f.FromID:
		if old, err := s.o.Key.Open(secrets.UserBotOwner(botID), existing.TokenCiphertext); err == nil && bytes.Equal(old, []byte(token)) {
			return reply(ReplyAlreadyRegistered, map[string]string{"username": existing.Username})
		}
		r.mode = modeReplace
	default:
		if len(existing.TokenCiphertext) > 0 {
			old, err := s.o.Key.Open(secrets.UserBotOwner(botID), existing.TokenCiphertext)
			if err != nil {
				return reply(ReplyTryLater, nil)
			}
			if _, code := s.getMe(ctx, string(old)); code != ReplyTokenInvalid {
				if code == "" {
					return reply(ReplyOwnedByOther, nil)
				}
				return reply(ReplyTryLater, nil)
			}
		}
		r.mode = modeTransfer
	}

	notices, err := s.commitRegistration(ctx, r, root, settings, existing)
	if hit, ok := errors.AsType[*limitHitError](err); ok {
		return reply(hit.code, map[string]string{"limit": hit.limit})
	}
	if err != nil {
		s.o.Log.WarnContext(ctx, "store user bot registration failed", "bot_id", botID, "err", err)
		return reply(ReplyTryLater, nil)
	}
	s.changed(ctx)
	sendAll(ctx, notices)
	s.o.Background(func() { s.probeOwnerGroups(context.WithoutCancel(ctx), botID, f.FromID) })
	args := map[string]string{"username": me.Username}
	switch r.mode {
	case modeReplace:
		return reply(ReplyTokenReplaced, args)
	case modeTransfer:
		return reply(ReplyTransferred, args)
	}
	return reply(ReplyRegistered, args)
}

func (s *Service) getMe(ctx context.Context, token string) (meInfo, string) {
	c, err := telegram.New(token, s.o.Endpoint, s.o.HTTPClient)
	if err != nil {
		return meInfo{}, ReplyTryLater
	}
	u, err := c.Bot.GetMe(ctx)
	if errors.Is(err, bot.ErrorUnauthorized) {
		return meInfo{}, ReplyTokenInvalid
	}
	if err != nil || u == nil {
		return meInfo{}, ReplyTryLater
	}
	return meInfo{ID: u.ID, Username: u.Username, FirstName: u.FirstName, CanReadAllGroupMessages: u.CanReadAllGroupMessages}, ""
}

type meInfo struct {
	ID                      int64
	Username                string
	FirstName               string
	CanReadAllGroupMessages bool
}

func (s *Service) commitRegistration(ctx context.Context, r registration, root bool, settings Settings, existing *store.UserBot) ([]groups.Notice, error) {
	now := s.now()
	day := now.In(s.o.Location).Format("2006-01-02")
	var notices []groups.Notice
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The transaction's first statement and a real write, so every registration is serialized
		// on it (SQLite has no row locks); it is also the only source of token_rev, which must never
		// be handed out twice, even after the bot row is deleted.
		rev, err := store.NextTokenRev(ctx, tx)
		if err != nil {
			return err
		}
		if !root {
			if err := s.checkLimits(ctx, tx, r, settings, day); err != nil {
				return err
			}
		}
		ct := s.o.Key.Seal(secrets.UserBotOwner(r.botID), []byte(r.token))
		switch r.mode {
		case modeNew:
			b := store.UserBot{BotID: r.botID, OwnerTgID: r.owner, Username: r.username, Name: r.name, TokenCiphertext: ct, TokenRev: rev,
				TokenState: store.UserBotTokenOK, ReadsAllMessages: r.readsAll, RegisteredAt: now, IdleSince: &now}
			if err := store.CreateUserBot(ctx, tx, &b); err != nil {
				return err
			}
		default:
			cols := map[string]any{
				"token_ciphertext": ct, "token_rev": rev, "token_state": store.UserBotTokenOK, "token_invalid_at": nil,
				"occupied_since": nil, "username": r.username, "name": r.name, "reads_all_messages": r.readsAll,
			}
			if r.mode == modeTransfer {
				ns, err := s.unbindUsing(ctx, tx, existing, ReasonTransferred, 0)
				if err != nil {
					return err
				}
				notices = ns
				if err := tx.Where("bot_id = ?", r.botID).Delete(&store.UserBotGrant{}).Error; err != nil {
					return err
				}
				cols["owner_tg_id"], cols["registered_at"], cols["idle_since"] = r.owner, now, now
			}
			if err := tx.Model(&store.UserBot{}).Where("bot_id = ?", r.botID).UpdateColumns(cols).Error; err != nil {
				return err
			}
		}
		_, err = store.BumpRegistrantCount(ctx, tx, r.owner, day)
		return err
	})
	if err != nil {
		return nil, err
	}
	return notices, nil
}

func (s *Service) checkLimits(ctx context.Context, tx *gorm.DB, r registration, settings Settings, day string) error {
	if r.mode == modeNew {
		total, err := store.CountUserBots(ctx, tx)
		if err != nil {
			return err
		}
		if total >= int64(settings.TotalLimit) {
			return &limitHitError{ReplyTotalLimit, strconv.Itoa(settings.TotalLimit)}
		}
		limit, err := s.perUserLimit(ctx, tx, r.owner, settings)
		if err != nil {
			return err
		}
		mine, err := store.CountUserBotsByOwner(ctx, tx, r.owner)
		if err != nil {
			return err
		}
		if mine >= int64(limit) {
			return &limitHitError{ReplyPerUserLimit, strconv.Itoa(limit)}
		}
	}
	reg, err := store.GetBotRegistrant(ctx, tx, r.owner)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if reg != nil && reg.RegDay == day && reg.RegCount >= settings.RegisterPerDay {
		return &limitHitError{ReplyDailyLimit, strconv.Itoa(settings.RegisterPerDay)}
	}
	return nil
}

func (s *Service) perUserLimit(ctx context.Context, db *gorm.DB, tgID int64, settings Settings) (int, error) {
	var u store.User
	err := db.WithContext(ctx).Select("bot_limit").Where("telegram_id = ?", tgID).Take(&u).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	if u.BotLimit != nil {
		return *u.BotLimit, nil
	}
	return settings.PerUserLimit, nil
}

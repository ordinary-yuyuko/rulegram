package userbots

import (
	"context"
	"errors"
	"maps"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonGrantOff         = "grant_off"
	ReasonLostAdmin        = "lost_admin"
	ReasonDisabled         = "disabled"
	ReasonRegistrantBanned = "registrant_banned"
	ReasonDeadBinding      = "dead_binding"
	ReasonTransferred      = "transferred"
	ReasonDeleted          = "deleted"
)

var reasonKinds = map[string]botmsg.MessageKind{
	ReasonGrantOff:         botmsg.KindUnboundGrantOff,
	ReasonLostAdmin:        botmsg.KindUnboundLostAdmin,
	ReasonDisabled:         botmsg.KindUnboundDisabled,
	ReasonRegistrantBanned: botmsg.KindUnboundRegistrantBanned,
	ReasonDeadBinding:      botmsg.KindUnboundDeadBinding,
	ReasonTransferred:      botmsg.KindUnboundTransferred,
	ReasonDeleted:          botmsg.KindUnboundDeleted,
}

type dm struct {
	s          *Service
	to         int64
	kind       botmsg.MessageKind
	args       map[string]string
	reasonKind *botmsg.MessageKind
}

func (n dm) Send(ctx context.Context) {
	s := n.s
	if s.o.TG == nil {
		return
	}
	lang := s.o.DefaultLocale
	var u store.User
	err := s.o.DB.WithContext(ctx).Select("language_code").Where("telegram_id = ?", n.to).Take(&u).Error
	if err == nil && u.LanguageCode != nil && *u.LanguageCode != "" {
		lang = *u.LanguageCode
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		s.o.Log.WarnContext(ctx, "load notice language failed", "to", n.to, "err", err)
	}
	args := map[string]string{}
	maps.Copy(args, n.args)
	if n.reasonKind != nil {
		args["reason"] = botmsg.Text(lang, *n.reasonKind, nil)
	}
	if err := s.o.TG.SendGroupMessage(context.WithoutCancel(ctx), n.to, botmsg.Text(lang, n.kind, args)); err != nil {
		s.o.Log.InfoContext(ctx, "send user bot notice failed", "to", n.to, "err", err)
	}
}

func (s *Service) dm(to int64, kind botmsg.MessageKind, args map[string]string) groups.Notice {
	return dm{s: s, to: to, kind: kind, args: args}
}

func sendAll(ctx context.Context, notices []groups.Notice) {
	for _, n := range notices {
		n.Send(ctx)
	}
}

type unboundTo struct {
	registrant bool
	owners     bool
}

func recipientsFor(reason string) unboundTo {
	switch reason {
	case ReasonGrantOff, ReasonDeleted:
		return unboundTo{owners: true}
	case ReasonLostAdmin, ReasonDisabled, ReasonRegistrantBanned, ReasonDeadBinding, ReasonTransferred:
		return unboundTo{registrant: true, owners: true}
	}
	return unboundTo{}
}

func (s *Service) unboundNotices(ctx context.Context, tx *gorm.DB, g *store.Group, b *store.UserBot, reason string, skip int64) ([]groups.Notice, error) {
	to := recipientsFor(reason)
	rk, ok := reasonKinds[reason]
	if !ok || (!to.registrant && !to.owners) {
		return nil, nil
	}
	args := map[string]string{"username": b.Username, "group": g.Title}
	var out []groups.Notice
	sent := map[int64]bool{skip: true}
	if to.registrant && !sent[b.OwnerTgID] {
		sent[b.OwnerTgID] = true
		out = append(out, dm{s: s, to: b.OwnerTgID, kind: botmsg.KindUserBotUnboundRegistrant, args: args, reasonKind: &rk})
	}
	if to.owners {
		var owners []int64
		if err := tx.WithContext(ctx).Model(&store.GroupAdmin{}).Where("group_id = ? AND admin_type = ?", g.ID, store.AdminTypeOwner).
			Pluck("telegram_id", &owners).Error; err != nil {
			return nil, err
		}
		for _, id := range owners {
			if !sent[id] {
				sent[id] = true
				out = append(out, dm{s: s, to: id, kind: botmsg.KindUserBotUnboundOwner, args: args, reasonKind: &rk})
			}
		}
	}
	return out, nil
}

func (s *Service) unbindUsing(ctx context.Context, tx *gorm.DB, b *store.UserBot, reason string, skip int64) ([]groups.Notice, error) {
	unbound, err := store.UnbindUserBotEverywhere(ctx, tx, b.BotID, reason, s.now())
	if err != nil {
		return nil, err
	}
	var out []groups.Notice
	for i := range unbound {
		ns, err := s.unboundNotices(ctx, tx, &unbound[i], b, reason, skip)
		if err != nil {
			return nil, err
		}
		out = append(out, ns...)
	}
	return out, nil
}

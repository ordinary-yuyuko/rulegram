package bot

import (
	"context"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

func forwardOf(m *models.Message) userbots.Forward {
	f := userbots.Forward{FromID: m.From.ID, Text: m.Text}
	o := m.ForwardOrigin
	switch {
	case o.MessageOriginUser != nil:
		u := o.MessageOriginUser.SenderUser
		f.OriginKind, f.OriginID, f.OriginIsBot, f.OriginUsername = userbots.OriginUser, u.ID, u.IsBot, u.Username
	case o.MessageOriginHiddenUser != nil:
		f.OriginKind = userbots.OriginHidden
	case o.MessageOriginChat != nil:
		f.OriginKind, f.OriginID = userbots.OriginChat, o.MessageOriginChat.SenderChat.ID
	case o.MessageOriginChannel != nil:
		f.OriginKind, f.OriginID = userbots.OriginChannel, o.MessageOriginChannel.Chat.ID
	default:
		f.OriginKind = userbots.OriginHidden
	}
	return f
}

func (h *handler) onForward(ctx context.Context, b *tgbot.Bot, m *models.Message) {
	if h.userBots == nil {
		return
	}
	r := h.userBots.Register(ctx, forwardOf(m))
	if r.Kind != 0 {
		h.send(ctx, b, m.Chat.ID, botmsg.Text(m.From.LanguageCode, r.Kind, r.Args), nil)
	}
}

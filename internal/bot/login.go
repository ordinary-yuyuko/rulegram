package bot

import (
	"context"
	"fmt"
	"strings"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func parseCommand(text string) (cmd, arg string) {
	cmd, arg, _ = strings.Cut(strings.TrimSpace(text), " ")
	cmd, _, _ = strings.Cut(cmd, "@")
	return cmd, strings.TrimSpace(arg)
}

func tgUser(u models.User) auth.TelegramUser {
	return auth.TelegramUser{
		ID:           u.ID,
		Username:     u.Username,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		LanguageCode: u.LanguageCode,
	}
}

func (h *handler) onMessage(ctx context.Context, b *tgbot.Bot, m *models.Message) {
	cmd, arg := parseCommand(m.Text)
	if m.From == nil {
		return
	}
	// 群里的人都能看到 /start 后面的登录参数，回复（哪怕只是「无效」）只会让更多人注意到它，
	// 所以非私聊一律不回复，带参数也一样。
	if m.Chat.Type != models.ChatTypePrivate {
		return
	}
	if m.ForwardOrigin != nil {
		h.onForward(ctx, b, m)
		return
	}
	switch cmd {
	case "/start":
		h.onStart(ctx, b, m, arg)
	case "/logout":
		h.onLogout(ctx, b, m)
	default:
		if h.userBots != nil && telegram.HasToken(m.Text) {
			h.send(ctx, b, m.Chat.ID, botmsg.Text(m.From.LanguageCode, botmsg.KindRegNotBotFather, nil), nil)
		}
	}
}

func (h *handler) onLogout(ctx context.Context, b *tgbot.Bot, m *models.Message) {
	if _, err := h.svc.RevokeAllSessionsByTelegramID(ctx, m.From.ID); err != nil {
		h.log.ErrorContext(ctx, "revoke all sessions failed", "err", err)
		return
	}
	h.send(ctx, b, m.Chat.ID, botmsg.Text(m.From.LanguageCode, botmsg.KindLoggedOutAll, nil), nil)
}

func (h *handler) onStart(ctx context.Context, b *tgbot.Bot, m *models.Message, token string) {
	lang := m.From.LanguageCode
	chatID := m.Chat.ID
	if token == "" {
		h.send(ctx, b, chatID, botmsg.Text(lang, botmsg.KindIntro, map[string]string{"public_url": h.publicURL}), nil)
		return
	}
	res, err := h.svc.OpenLink(ctx, token, tgUser(*m.From), chatID)
	if err != nil {
		h.log.ErrorContext(ctx, "open login link failed", "err", err)
		return
	}
	if res.Kind != botmsg.KindConfirm {
		h.send(ctx, b, chatID, botmsg.Text(lang, res.Kind, nil), nil)
		return
	}
	// 必须先改旧消息再发新消息：旧消息上的按钮仍然有效，用户应当在新消息里继续。
	if res.EditFirst != nil {
		if err := h.tg.EditLoginMessage(ctx, res.EditFirst.ChatID, res.EditFirst.MessageID, res.EditFirst.Lang, res.EditFirstKind); err != nil {
			h.log.WarnContext(ctx, "edit previous login message failed", "err", err)
		}
	}
	text := botmsg.Text(lang, botmsg.KindConfirm, map[string]string{"ip": res.IP, "browser": res.Browser})
	msg := h.send(ctx, b, chatID, text, confirmKeyboard(lang, res.RequestID, res.Buttons))
	if msg == nil {
		return
	}
	if err := h.svc.RecordLoginMessage(ctx, res.RequestID, chatID, int64(msg.ID), lang); err != nil {
		h.log.ErrorContext(ctx, "record login message failed", "err", err)
	}
}

func confirmKeyboard(lang, id string, digits [3]int) *models.InlineKeyboardMarkup {
	row := make([]models.InlineKeyboardButton, 0, len(digits))
	for _, d := range digits {
		n := fmt.Sprintf("%02d", d)
		row = append(row, models.InlineKeyboardButton{Text: n, CallbackData: callbackPrefix + id + ":" + n})
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		row,
		{{Text: botmsg.Text(lang, botmsg.KindNotMeButton, nil), CallbackData: callbackPrefix + id + ":" + auth.ChoiceNotMe}},
	}}
}

func (h *handler) send(ctx context.Context, b *tgbot.Bot, chatID int64, text string, kb *models.InlineKeyboardMarkup) *models.Message {
	p := &tgbot.SendMessageParams{ChatID: chatID, Text: text}
	if kb != nil {
		p.ReplyMarkup = kb
	}
	msg, err := b.SendMessage(ctx, p)
	if err != nil {
		h.log.WarnContext(ctx, "telegram sendMessage failed", "err", err)
		return nil
	}
	return msg
}

func (h *handler) onCallback(ctx context.Context, b *tgbot.Bot, q *models.CallbackQuery) {
	rest, ok := strings.CutPrefix(q.Data, callbackPrefix)
	if !ok {
		return
	}
	id, choice, _ := strings.Cut(rest, ":")
	lang := q.From.LanguageCode
	user := tgUser(q.From)
	res, proceed, err := h.svc.PreCheck(ctx, id, user, choice)
	if err != nil {
		h.log.ErrorContext(ctx, "check login choice failed", "err", err)
		h.answer(ctx, b, q.ID, "")
		return
	}
	toast := ""
	if res.ShowToast {
		toast = botmsg.Text(lang, res.Toast, nil)
	}
	// 回调必须先应答，否则客户端按钮会一直转圈；判断登录权限和编辑消息都可能较慢或失败，不能挡在前面。
	h.answer(ctx, b, q.ID, toast)
	if proceed {
		res, err = h.svc.Decide(ctx, id, user, choice)
		if err != nil {
			h.log.ErrorContext(ctx, "decide login failed", "err", err)
			res = auth.ChooseResult{Send: botmsg.KindEligibilityUnknown}
		}
	}
	if res.Send != 0 && q.Message.Message != nil {
		h.send(ctx, b, q.Message.Message.Chat.ID, botmsg.Text(lang, res.Send, nil), nil)
		return
	}
	if !res.EditMessage || q.Message.Message == nil {
		return
	}
	var args map[string]string
	if res.Message == botmsg.KindSuccess {
		args = map[string]string{"public_url": h.publicURL}
	}
	_, err = b.EditMessageText(ctx, &tgbot.EditMessageTextParams{
		ChatID:      q.Message.Message.Chat.ID,
		MessageID:   q.Message.Message.ID,
		Text:        botmsg.Text(lang, res.Message, args),
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
	})
	if err != nil {
		h.log.WarnContext(ctx, "telegram editMessageText failed", "err", err)
	}
}

func (h *handler) answer(ctx context.Context, b *tgbot.Bot, id, text string) {
	if _, err := b.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: id, Text: text}); err != nil {
		h.log.WarnContext(ctx, "telegram answerCallbackQuery failed", "err", err)
	}
}

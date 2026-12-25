package bot

import (
	"context"
	"encoding/json"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/intake"
	taskqueue "github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func chatOf(u *models.Update) models.Chat {
	switch {
	case u.Message != nil:
		return u.Message.Chat
	case u.EditedMessage != nil:
		return u.EditedMessage.Chat
	case u.MyChatMember != nil:
		return u.MyChatMember.Chat
	case u.ChatMember != nil:
		return u.ChatMember.Chat
	case u.ChatJoinRequest != nil:
		return u.ChatJoinRequest.Chat
	}
	return models.Chat{}
}

func (h *handler) logErr(msg string, chatID int64, err error) {
	if err != nil {
		h.log.Warn(msg, "chat_id", chatID, "err", err)
	}
}

// onGroupUpdate runs the stages in contracts/bot.md in order; each stage either ends the update
// or lets it fall through.
func (h *handler) onGroupUpdate(ctx context.Context, _ *tgbot.Bot, u *models.Update) {
	if h.groups == nil {
		return
	}
	chat := chatOf(u)
	if m := u.Message; m != nil && (m.MigrateToChatID != 0 || m.MigrateFromChatID != 0) {
		oldID, newID := m.Chat.ID, m.MigrateToChatID
		if m.MigrateFromChatID != 0 {
			oldID, newID = m.MigrateFromChatID, m.Chat.ID
		}
		h.logErr("group migration failed", chat.ID, h.groups.ObserveMigration(ctx, oldID, newID))
		return
	}
	if cm := u.MyChatMember; cm != nil {
		present := telegram.MemberPresent(cm.NewChatMember)
		obs := groups.Observation{ChatID: chat.ID, Type: string(chat.Type), Title: &chat.Title, Present: &present, Source: groups.SourceUpdate}
		if present && !telegram.MemberPresent(cm.OldChatMember) {
			obs.AddedBy = &groups.Person{ID: cm.From.ID, Name: telegram.DisplayName(cm.From.FirstName, cm.From.LastName)}
		}
		h.logErr("observe bot membership failed", chat.ID, h.groups.Observe(ctx, obs))
		return
	}

	g, ok, err := h.groups.GroupByChatID(ctx, chat.ID)
	if err != nil {
		h.logErr("load group failed", chat.ID, err)
		return
	}
	if !ok || g.BotStatus != store.BotStatusPresent {
		h.groups.Probe(ctx, chat.ID, chat.Title, string(chat.Type))
		return
	}
	st, err := h.groups.ServiceState(ctx, g)
	if err != nil {
		h.logErr("check serving failed", chat.ID, err)
		return
	}
	if !st.Admitted {
		h.groups.Enforce(ctx, chat.ID, false)
		return
	}

	title := chat.Title
	if u.Message != nil && u.Message.NewChatTitle != "" {
		title = u.Message.NewChatTitle
	}
	if (title != "" && title != g.Title) || (chat.Type != "" && string(chat.Type) != g.Type) {
		obs := groups.Observation{ChatID: chat.ID, Type: string(chat.Type)}
		if title != "" {
			obs.Title = &title
		}
		h.logErr("observe group info failed", chat.ID, h.groups.Observe(ctx, obs))
	}

	if cm := u.ChatMember; cm != nil {
		if user := telegram.MemberUser(cm.NewChatMember); user != nil && !user.IsBot {
			change := &groups.MemberChange{TelegramID: user.ID, DisplayName: telegram.DisplayName(user.FirstName, user.LastName)}
			switch cm.NewChatMember.Type {
			case models.ChatMemberTypeOwner:
				change.AdminType = store.AdminTypeOwner
			case models.ChatMemberTypeAdministrator:
				change.AdminType = store.AdminTypeAdmin
			case models.ChatMemberTypeMember, models.ChatMemberTypeRestricted, models.ChatMemberTypeLeft, models.ChatMemberTypeBanned:
			}
			h.logErr("observe admin change failed", chat.ID, h.groups.Observe(ctx, groups.Observation{ChatID: chat.ID, Member: change}))
		}
	}

	serving := st.Serving && st.BotID == h.botID
	if u.Message != nil && serving {
		h.deleteService(ctx, g, st, u.Message)
		h.accept(ctx, h.source(), chat, u.Message)
	}

	if r := u.ChatJoinRequest; r != nil && h.intake != nil && serving {
		h.logErr("intake accept failed", chat.ID, h.intake.Accept(ctx, h.source(), chat.ID, joinRequestSnapshot(chat, r)))
	}

	if cm := u.ChatMember; cm != nil {
		user := telegram.MemberUser(cm.NewChatMember)
		if user == nil {
			return
		}
		if h.intake != nil && serving && telegram.MemberPresent(cm.NewChatMember) && !telegram.MemberPresent(cm.OldChatMember) {
			h.logErr("intake accept failed", chat.ID, h.intake.Accept(ctx, h.source(), chat.ID, joinSnapshot(chat, cm)))
		}
	}
}

func (h *handler) source() intake.Source { return intake.Source{BotID: h.botID} }

func (h *handler) deleteService(ctx context.Context, g *store.Group, st groups.ServiceState, m *models.Message) {
	kind, ok := serviceKind(m)
	if !ok || h.queue == nil || !groups.DeletesServiceMessage(g, kind) {
		return
	}
	payload, err := json.Marshal(taskqueue.DeletePayload{GroupID: g.ID, BotID: st.BotID, Epoch: st.Epoch, MessageID: m.ID, Action: actions.ActionDeleteServiceMessage, ServiceKind: kind})
	if err == nil {
		err = h.queue.Enqueue(ctx, taskqueue.Task{ID: taskqueue.DeleteTaskID(g.ID, st.BotID, m.ID), Type: taskqueue.TaskTypeDelete, Payload: payload})
	}
	h.logErr("enqueue service message delete failed", m.Chat.ID, err)
}

func (h *handler) onGroupEdit(ctx context.Context, m *models.Message) {
	h.accept(ctx, h.source(), m.Chat, m)
}

func (h *handler) accept(ctx context.Context, src intake.Source, chat models.Chat, m *models.Message) {
	if h.intake == nil {
		return
	}
	snap, ok := messageSnapshot(chat, m)
	if !ok {
		return
	}
	h.logErr("intake accept failed", chat.ID, h.intake.Accept(ctx, src, chat.ID, snap))
}

func (h *handler) onChannelMembership(ctx context.Context, cm *models.ChatMemberUpdated) {
	if !telegram.MemberPresent(cm.NewChatMember) || telegram.MemberPresent(cm.OldChatMember) {
		return
	}
	h.logErr("leave channel failed", cm.Chat.ID, h.tg.LeaveChat(ctx, cm.Chat.ID))
}

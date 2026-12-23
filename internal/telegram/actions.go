package telegram

import (
	"context"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Entity struct {
	Offset int
	Length int
	UserID int64
}

type OutMessage struct {
	Text     string
	Entities []Entity
	ReplyTo  int
}

func (c *Client) DeleteMessage(ctx context.Context, chatID int64, messageID int) error {
	_, err := c.Bot.DeleteMessage(ctx, &bot.DeleteMessageParams{ChatID: chatID, MessageID: messageID})
	return c.seen(err)
}

// RemoveMember uses unbanChatMember without only_if_banned: with that flag set, a member who is
// still in the chat would not be removed.
func (c *Client) RemoveMember(ctx context.Context, chatID, userID int64) error {
	_, err := c.Bot.UnbanChatMember(ctx, &bot.UnbanChatMemberParams{ChatID: chatID, UserID: userID})
	return c.seen(err)
}

func (c *Client) BanMember(ctx context.Context, chatID, userID int64) error {
	_, err := c.Bot.BanChatMember(ctx, &bot.BanChatMemberParams{ChatID: chatID, UserID: userID})
	return c.seen(err)
}

func (c *Client) BanSenderChat(ctx context.Context, chatID, senderChatID int64) error {
	_, err := c.Bot.BanChatSenderChat(ctx, &bot.BanChatSenderChatParams{ChatID: chatID, SenderChatID: senderChatID})
	return c.seen(err)
}

func (c *Client) MuteMember(ctx context.Context, chatID, userID int64, until time.Time) error {
	var untilDate int
	if !until.IsZero() {
		untilDate = int(until.Unix())
	}
	_, err := c.Bot.RestrictChatMember(ctx, &bot.RestrictChatMemberParams{
		ChatID:      chatID,
		UserID:      userID,
		Permissions: &models.ChatPermissions{},
		UntilDate:   untilDate,
	})
	return c.seen(err)
}

func (c *Client) SendText(ctx context.Context, chatID int64, m OutMessage) (int, error) {
	disabled := true
	p := &bot.SendMessageParams{
		ChatID:             chatID,
		Text:               m.Text,
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled},
	}
	for _, e := range m.Entities {
		p.Entities = append(p.Entities, models.MessageEntity{
			Type:   models.MessageEntityTypeTextMention,
			Offset: e.Offset,
			Length: e.Length,
			User:   &models.User{ID: e.UserID},
		})
	}
	if m.ReplyTo != 0 {
		p.ReplyParameters = &models.ReplyParameters{MessageID: m.ReplyTo, AllowSendingWithoutReply: true}
	}
	msg, err := c.Bot.SendMessage(ctx, p)
	if err != nil {
		return 0, c.seen(err)
	}
	return msg.ID, nil
}

func (c *Client) ApproveJoinRequest(ctx context.Context, chatID, userID int64) error {
	_, err := c.Bot.ApproveChatJoinRequest(ctx, &bot.ApproveChatJoinRequestParams{ChatID: chatID, UserID: userID})
	return c.seen(err)
}

func (c *Client) DeclineJoinRequest(ctx context.Context, chatID, userID int64) error {
	_, err := c.Bot.DeclineChatJoinRequest(ctx, &bot.DeclineChatJoinRequestParams{ChatID: chatID, UserID: userID})
	return c.seen(err)
}

package telegram

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type ChatMember struct {
	UserID    int64
	IsBot     bool
	Status    string
	FirstName string
	LastName  string
	Username  string
}

type ChatInfo struct {
	ID    int64
	Type  string
	Title string
}

func (c *Client) GetChatAdministrators(ctx context.Context, chatID int64) ([]ChatMember, error) {
	ms, err := c.Bot.GetChatAdministrators(ctx, &bot.GetChatAdministratorsParams{ChatID: chatID})
	if err != nil {
		return nil, c.seen(err)
	}
	out := make([]ChatMember, 0, len(ms))
	for _, m := range ms {
		u := MemberUser(m)
		if u == nil {
			continue
		}
		out = append(out, ChatMember{UserID: u.ID, IsBot: u.IsBot, Status: string(m.Type), FirstName: u.FirstName, LastName: u.LastName, Username: u.Username})
	}
	return out, nil
}

// GetMyMembership asks for the bot's own membership. A private supergroup answers 403 when the
// bot is not a member, which the caller classifies as gone.
func (c *Client) GetMyMembership(ctx context.Context, chatID, botID int64) (bool, error) {
	m, err := c.Bot.GetChatMember(ctx, &bot.GetChatMemberParams{ChatID: chatID, UserID: botID})
	if err != nil {
		return false, c.seen(err)
	}
	return MemberPresent(*m), nil
}

type MemberState struct {
	Present bool
	IsAdmin bool
	Status  string
}

func (c *Client) GetChatMember(ctx context.Context, chatID, userID int64) (MemberState, error) {
	m, err := c.Bot.GetChatMember(ctx, &bot.GetChatMemberParams{ChatID: chatID, UserID: userID})
	if err != nil {
		return MemberState{}, c.seen(err)
	}
	return MemberState{
		Present: MemberPresent(*m),
		IsAdmin: m.Type == models.ChatMemberTypeOwner || m.Type == models.ChatMemberTypeAdministrator,
		Status:  string(m.Type),
	}, nil
}

func (c *Client) GetChat(ctx context.Context, chatID int64) (ChatInfo, error) {
	ch, err := c.Bot.GetChat(ctx, &bot.GetChatParams{ChatID: chatID})
	if err != nil {
		return ChatInfo{}, c.seen(err)
	}
	return ChatInfo{ID: ch.ID, Type: string(ch.Type), Title: ch.Title}, nil
}

type Profile struct {
	ID           int64
	Type         string
	Bio          string
	Description  string
	Photo        ProfilePhoto
	PersonalChat PersonalChat
	EmojiStatus  string
}

type ProfilePhoto struct {
	BigFileID       string
	BigFileUniqueID string
}

type PersonalChat struct {
	ID       int64
	Title    string
	Username string
}

const (
	ProfileOK       = "ok"
	ProfileNotFound = "not_found"
	ProfileFailed   = "failed"
)

func (c *Client) GetUserProfile(ctx context.Context, id int64) (Profile, string, error) {
	ch, err := c.Bot.GetChat(ctx, &bot.GetChatParams{ChatID: id})
	if err = c.seen(err); err != nil {
		if errors.Is(err, bot.ErrorBadRequest) && strings.Contains(strings.ToLower(err.Error()), "chat not found") {
			return Profile{}, ProfileNotFound, err
		}
		return Profile{}, ProfileFailed, err
	}
	if ch.ID != id {
		return Profile{}, ProfileNotFound, nil
	}
	p := Profile{ID: ch.ID, Type: string(ch.Type), Bio: ch.Bio, Description: ch.Description}
	if ch.Photo != nil {
		p.Photo = ProfilePhoto{BigFileID: ch.Photo.BigFileID, BigFileUniqueID: ch.Photo.BigFileUniqueID}
	}
	if ch.PersonalChat != nil {
		p.PersonalChat = PersonalChat{ID: ch.PersonalChat.ID, Title: ch.PersonalChat.Title, Username: ch.PersonalChat.Username}
	}
	if exp := ch.EmojiStatusExpirationDate; exp == 0 || int64(exp) > time.Now().Unix() {
		p.EmojiStatus = ch.EmojiStatusCustomEmojiID
	}
	return p, ProfileOK, nil
}

func (c *Client) LeaveChat(ctx context.Context, chatID int64) error {
	_, err := c.Bot.LeaveChat(ctx, &bot.LeaveChatParams{ChatID: chatID})
	return c.seen(err)
}

func (c *Client) SendGroupMessage(ctx context.Context, chatID int64, text string) error {
	_, err := c.Bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text})
	return c.seen(err)
}

// MemberPresent: a restricted member is still in the chat unless is_member is false, so restricted
// must not be read as having left.
func MemberPresent(m models.ChatMember) bool {
	switch m.Type {
	case models.ChatMemberTypeOwner, models.ChatMemberTypeAdministrator, models.ChatMemberTypeMember:
		return true
	case models.ChatMemberTypeRestricted:
		return m.Restricted != nil && m.Restricted.IsMember
	case models.ChatMemberTypeLeft, models.ChatMemberTypeBanned:
		return false
	default:
		return false
	}
}

func MemberUser(m models.ChatMember) *models.User {
	switch m.Type {
	case models.ChatMemberTypeOwner:
		if m.Owner != nil {
			return m.Owner.User
		}
	case models.ChatMemberTypeAdministrator:
		if m.Administrator != nil {
			return &m.Administrator.User
		}
	case models.ChatMemberTypeMember:
		if m.Member != nil {
			return m.Member.User
		}
	case models.ChatMemberTypeRestricted:
		if m.Restricted != nil {
			return m.Restricted.User
		}
	case models.ChatMemberTypeLeft:
		if m.Left != nil {
			return m.Left.User
		}
	case models.ChatMemberTypeBanned:
		if m.Banned != nil {
			return m.Banned.User
		}
	}
	return nil
}

func DisplayName(first, last string) string {
	return strings.TrimSpace(first + " " + last)
}

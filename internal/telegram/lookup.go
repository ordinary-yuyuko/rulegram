package telegram

import (
	"context"
	"errors"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	ReferenceUser    = "user"
	ReferenceBot     = "bot"
	ReferenceGroup   = "group"
	ReferenceChannel = "channel"
)

type Reference struct {
	ID       int64
	Username string
	Name     string
	Bio      string
	Kind     string
}

func (c *Client) LookupUsername(ctx context.Context, name string) (Reference, string, error) {
	ch, err := c.Bot.GetChat(ctx, &bot.GetChatParams{ChatID: "@" + name})
	if err = c.seen(err); err != nil {
		if errors.Is(err, bot.ErrorBadRequest) && strings.Contains(strings.ToLower(err.Error()), "chat not found") {
			return Reference{}, ProfileNotFound, err
		}
		return Reference{}, ProfileFailed, err
	}
	if ch.ID == 0 || !strings.EqualFold(ch.Username, name) {
		return Reference{}, ProfileNotFound, nil
	}
	r := Reference{ID: ch.ID, Username: ch.Username, Name: ch.Title, Bio: ch.Description}
	if r.Name == "" {
		r.Name = DisplayName(ch.FirstName, ch.LastName)
	}
	if r.Bio == "" {
		r.Bio = ch.Bio
	}
	switch ch.Type {
	case models.ChatTypeChannel:
		r.Kind = ReferenceChannel
	case models.ChatTypeGroup, models.ChatTypeSupergroup:
		r.Kind = ReferenceGroup
	case models.ChatTypePrivate:
		fallthrough
	default:
		r.Kind = ReferenceUser
		// getChat carries no is_bot; Telegram requires every bot username to end in "bot" and
		// reserves that ending for bots, so the suffix is the only signal available here.
		if strings.HasSuffix(strings.ToLower(ch.Username), "bot") {
			r.Kind = ReferenceBot
		}
	}
	return r, ProfileOK, nil
}

type StickerSet struct {
	Name  string
	Title string
}

func (c *Client) StickerSet(ctx context.Context, name string) (StickerSet, string, error) {
	s, err := c.Bot.GetStickerSet(ctx, &bot.GetStickerSetParams{Name: name})
	if err = c.seen(err); err != nil {
		if errors.Is(err, bot.ErrorBadRequest) && strings.Contains(strings.ToUpper(err.Error()), "STICKERSET_INVALID") {
			return StickerSet{}, ProfileNotFound, err
		}
		return StickerSet{}, ProfileFailed, err
	}
	if s == nil || !strings.EqualFold(s.Name, name) {
		return StickerSet{}, ProfileNotFound, nil
	}
	return StickerSet{Name: s.Name, Title: s.Title}, ProfileOK, nil
}

func (c *Client) CustomEmojiSet(ctx context.Context, id string) (string, string, error) {
	ss, err := c.Bot.GetCustomEmojiStickers(ctx, &bot.GetCustomEmojiStickersParams{CustomEmojiIDs: []string{id}})
	if err = c.seen(err); err != nil {
		return "", ProfileFailed, err
	}
	for _, s := range ss {
		if s != nil && s.CustomEmojiID == id && s.SetName != "" {
			return s.SetName, ProfileOK, nil
		}
	}
	return "", ProfileNotFound, nil
}

type PhotoSize struct {
	FileID       string
	FileUniqueID string
	Width        int
	Height       int
	FileSize     int
}

type ChannelPost struct {
	ChatID  int64
	ID      int
	Date    int
	Text    string
	Caption string
	Photo   []PhotoSize
}

type ChannelDetails struct {
	Description string
	Photo       ProfilePhoto
}

func lookupStatus(err error) string {
	if errors.Is(err, bot.ErrorBadRequest) && strings.Contains(strings.ToLower(err.Error()), "chat not found") {
		return ProfileNotFound
	}
	return ProfileFailed
}

func (c *Client) PersonalChannelPost(ctx context.Context, user int64) (ChannelPost, string, error) {
	// Limit has no omitempty in go-telegram/bot, so leaving it 0 would send limit=0.
	ms, err := c.Bot.GetUserPersonalChatMessages(ctx, &bot.GetUserPersonalChatMessagesParams{UserID: user, Limit: 1})
	if err = c.seen(err); err != nil {
		return ChannelPost{}, lookupStatus(err), err
	}
	if len(ms) == 0 {
		return ChannelPost{}, ProfileNotFound, nil
	}
	m := ms[0]
	p := ChannelPost{ChatID: m.Chat.ID, ID: m.ID, Date: m.Date, Text: m.Text, Caption: m.Caption}
	for _, s := range m.Photo {
		p.Photo = append(p.Photo, PhotoSize{FileID: s.FileID, FileUniqueID: s.FileUniqueID, Width: s.Width, Height: s.Height, FileSize: s.FileSize})
	}
	return p, ProfileOK, nil
}

func (c *Client) MemberCount(ctx context.Context, chat int64) (int, string, error) {
	n, err := c.Bot.GetChatMemberCount(ctx, &bot.GetChatMemberCountParams{ChatID: chat})
	if err = c.seen(err); err != nil {
		return 0, lookupStatus(err), err
	}
	return n, ProfileOK, nil
}

func (c *Client) ChannelInfo(ctx context.Context, chat int64) (ChannelDetails, string, error) {
	ch, err := c.Bot.GetChat(ctx, &bot.GetChatParams{ChatID: chat})
	if err = c.seen(err); err != nil {
		return ChannelDetails{}, lookupStatus(err), err
	}
	if ch.ID != chat {
		return ChannelDetails{}, ProfileFailed, nil
	}
	d := ChannelDetails{Description: ch.Description}
	if ch.Photo != nil {
		d.Photo = ProfilePhoto{BigFileID: ch.Photo.BigFileID, BigFileUniqueID: ch.Photo.BigFileUniqueID}
	}
	return d, ProfileOK, nil
}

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
	if err != nil {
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

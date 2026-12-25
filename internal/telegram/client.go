package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
)

const pollTimeout = time.Minute

type Client struct {
	Bot            *bot.Bot
	endpoint       string
	retry          []time.Duration
	onUnauthorized func()
}

func New(token, endpoint string, httpClient *http.Client) (*Client, error) {
	opts := []bot.Option{bot.WithServerURL(endpoint), bot.WithSkipGetMe()}
	if httpClient != nil {
		opts = append(opts, bot.WithHTTPClient(pollTimeout, httpClient))
	}
	b, err := bot.New(token, opts...)
	if err != nil {
		return nil, fmt.Errorf("telegram client for %s: %w", endpoint, err)
	}
	return &Client{Bot: b, endpoint: endpoint, retry: []time.Duration{time.Second, 2 * time.Second}}, nil
}

func (c *Client) OnUnauthorized(f func()) { c.onUnauthorized = f }

func (c *Client) seen(err error) error {
	if err != nil && c.onUnauthorized != nil && errors.Is(err, bot.ErrorUnauthorized) {
		c.onUnauthorized()
	}
	return err
}

type Me struct {
	ID                      int64
	Username                string
	CanReadAllGroupMessages bool
}

func (c *Client) GetMeWithRetry(ctx context.Context) (Me, error) {
	var lastErr error
	for attempt := 0; ; attempt++ {
		me, err := c.Bot.GetMe(ctx)
		if err == nil {
			return Me{ID: me.ID, Username: me.Username, CanReadAllGroupMessages: me.CanReadAllGroupMessages}, nil
		}
		if errors.Is(c.seen(err), bot.ErrorUnauthorized) {
			return Me{}, fmt.Errorf("telegram getMe at %s: token rejected: %w", c.endpoint, err)
		}
		lastErr = err
		if attempt >= len(c.retry) {
			break
		}
		select {
		case <-time.After(c.retry[attempt]):
		case <-ctx.Done():
			return Me{}, fmt.Errorf("telegram getMe at %s: %w", c.endpoint, ctx.Err())
		}
	}
	return Me{}, fmt.Errorf("telegram getMe at %s failed after %d attempts: %w", c.endpoint, len(c.retry)+1, lastErr)
}

func (c *Client) EditLoginMessage(ctx context.Context, chatID, messageID int64, lang string, kind botmsg.MessageKind) error {
	_, err := c.Bot.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:    chatID,
		MessageID: int(messageID),
		Text:      botmsg.Text(lang, kind, nil),
		// An empty inline keyboard is what removes the buttons; omitting reply_markup is not guaranteed to.
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
	})
	return c.seen(err)
}

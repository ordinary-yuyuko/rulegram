package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
)

const pollTimeout = time.Minute

type Client struct {
	Bot      *bot.Bot
	endpoint string
	retry    []time.Duration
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

func (c *Client) GetMeWithRetry(ctx context.Context) (string, error) {
	var lastErr error
	for attempt := 0; ; attempt++ {
		me, err := c.Bot.GetMe(ctx)
		if err == nil {
			return me.Username, nil
		}
		if errors.Is(err, bot.ErrorUnauthorized) {
			return "", fmt.Errorf("telegram getMe at %s: token rejected: %w", c.endpoint, err)
		}
		lastErr = err
		if attempt >= len(c.retry) {
			break
		}
		select {
		case <-time.After(c.retry[attempt]):
		case <-ctx.Done():
			return "", fmt.Errorf("telegram getMe at %s: %w", c.endpoint, ctx.Err())
		}
	}
	return "", fmt.Errorf("telegram getMe at %s failed after %d attempts: %w", c.endpoint, len(c.retry)+1, lastErr)
}

func (c *Client) EditLoginMessage(ctx context.Context, chatID, messageID int64, lang string, kind botmsg.MessageKind) error {
	_, err := c.Bot.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:    chatID,
		MessageID: int(messageID),
		Text:      botmsg.Text(lang, kind, nil),
		// An empty inline keyboard is what removes the buttons; omitting reply_markup is not guaranteed to.
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
	})
	return err
}

package bot

import (
	"context"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *handler) onGroupUpdate(ctx context.Context, b *tgbot.Bot, u *models.Update) {}

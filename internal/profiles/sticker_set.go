package profiles

import (
	"context"
	"encoding/json"

	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type StickerSetGetter interface {
	StickerSet(ctx context.Context, name string) (telegram.StickerSet, string, error)
}

type StickerSet struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

type StickerSetFetcher struct{ Bots Clients[StickerSetGetter] }

func (f StickerSetFetcher) Fetch(ctx context.Context, botID int64, target string) (json.RawMessage, string) {
	tg, err := f.Bots.ForBot(ctx, botID)
	if err != nil {
		return nil, StatusFailed
	}
	s, status, _ := tg.StickerSet(ctx, target)
	if status != telegram.ProfileOK {
		return nil, status
	}
	b, err := json.Marshal(StickerSet{Name: s.Name, Title: s.Title})
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}

type CustomEmojiGetter interface {
	CustomEmojiSet(ctx context.Context, id string) (string, string, error)
}

type CustomEmoji struct {
	SetName string `json:"set_name"`
}

type CustomEmojiFetcher struct{ Bots Clients[CustomEmojiGetter] }

func (f CustomEmojiFetcher) Fetch(ctx context.Context, botID int64, target string) (json.RawMessage, string) {
	tg, err := f.Bots.ForBot(ctx, botID)
	if err != nil {
		return nil, StatusFailed
	}
	set, status, _ := tg.CustomEmojiSet(ctx, target)
	if status != telegram.ProfileOK {
		return nil, status
	}
	b, err := json.Marshal(CustomEmoji{SetName: set})
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}

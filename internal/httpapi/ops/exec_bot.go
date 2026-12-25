package ops

import (
	"context"

	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type ExecBotOwner struct {
	TelegramID  int64   `json:"telegram_id"`
	DisplayName *string `json:"display_name" nullable:"true"`
}

type ExecBot struct {
	ID         int64         `json:"id"`
	Username   *string       `json:"username" nullable:"true" doc:"null when the bot has been deleted"`
	IsInstance bool          `json:"is_instance"`
	Owner      *ExecBotOwner `json:"owner,omitempty" required:"false" doc:"The registrant when it ran; absent for the instance bot"`
}

type execRef struct{ botID, ownerTgID *int64 }

func execBots(ctx context.Context, ubs *userbots.Service, main BotStatus, refs []execRef) ([]*ExecBot, error) {
	var ids, owners []int64
	for _, r := range refs {
		if r.botID != nil && *r.botID != main.ID {
			ids = append(ids, *r.botID)
			if r.ownerTgID != nil {
				owners = append(owners, *r.ownerTgID)
			}
		}
	}
	names, err := ubs.Usernames(ctx, ids)
	if err != nil {
		return nil, err
	}
	os, err := ubs.Owners(ctx, owners)
	if err != nil {
		return nil, err
	}
	out := make([]*ExecBot, len(refs))
	for i, r := range refs {
		if r.botID == nil || *r.botID == main.ID {
			u := main.Username
			out[i] = &ExecBot{ID: main.ID, Username: &u, IsInstance: true}
			continue
		}
		b := &ExecBot{ID: *r.botID}
		if n, ok := names[*r.botID]; ok {
			b.Username = &n
		}
		if r.ownerTgID != nil {
			if o := os[*r.ownerTgID]; o != nil {
				b.Owner = &ExecBotOwner{TelegramID: o.TelegramID, DisplayName: o.DisplayName}
			}
		}
		out[i] = b
	}
	return out, nil
}

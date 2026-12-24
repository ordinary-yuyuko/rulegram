package app

import (
	"context"

	"github.com/madousho-ai/rulegram/internal/actions"

	"github.com/madousho-ai/rulegram/internal/userbots"
)

type runnerBots struct{ u *userbots.Service }

func (b runnerBots) Resolve(ctx context.Context, groupID, botID, epoch int64) (int64, error) {
	r, err := b.u.Resolve(ctx, groupID, userbots.Ref{BotID: botID, Epoch: epoch})
	return r.OwnerTgID, err
}

type actionBots struct{ u *userbots.Service }

func (b actionBots) Resolve(ctx context.Context, groupID int64, ref actions.Ref) (actions.Telegram, int64, error) {
	r, err := b.u.Resolve(ctx, groupID, userbots.Ref{BotID: ref.BotID, Epoch: ref.Epoch})
	if err != nil {
		return nil, 0, err
	}
	return r.Client, r.OwnerTgID, nil
}

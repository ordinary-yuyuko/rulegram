package app

import (
	"context"

	"github.com/madousho-ai/rulegram/internal/userbots"
)

type runnerBots struct{ u *userbots.Service }

func (b runnerBots) Resolve(ctx context.Context, groupID, botID, epoch int64) (int64, error) {
	r, err := b.u.Resolve(ctx, groupID, userbots.Ref{BotID: botID, Epoch: epoch})
	return r.OwnerTgID, err
}

package app

import (
	"context"
	"fmt"

	"github.com/madousho-ai/madoumaki/internal/actions"

	"github.com/madousho-ai/madoumaki/internal/userbots"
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

type clientsFor[T any] struct{ u *userbots.Service }

func (b clientsFor[T]) ForBot(ctx context.Context, botID int64) (T, error) {
	var zero T
	c, err := b.u.ForBot(ctx, botID)
	if err != nil {
		return zero, err
	}
	v, ok := any(c).(T)
	if !ok {
		return zero, fmt.Errorf("bot %d client has an unexpected type %T", botID, c)
	}
	return v, nil
}

package profiles

import (
	"context"
	"encoding/json"

	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type UsernameLooker interface {
	LookupUsername(ctx context.Context, name string) (telegram.Reference, string, error)
}

type Reference struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Bio      string `json:"bio"`
	Kind     string `json:"kind"`
}

type ReferenceFetcher struct{ Bots Clients[UsernameLooker] }

func (f ReferenceFetcher) Fetch(ctx context.Context, botID int64, target string) (json.RawMessage, string) {
	tg, err := f.Bots.ForBot(ctx, botID)
	if err != nil {
		return nil, StatusFailed
	}
	r, status, _ := tg.LookupUsername(ctx, target)
	if status != telegram.ProfileOK {
		return nil, status
	}
	b, err := json.Marshal(Reference{ID: r.ID, Username: r.Username, Name: r.Name, Bio: r.Bio, Kind: r.Kind})
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}

package profiles

import (
	"context"
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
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

type ReferenceFetcher struct{ TG UsernameLooker }

func (f ReferenceFetcher) Fetch(ctx context.Context, target string) (json.RawMessage, string) {
	r, status, _ := f.TG.LookupUsername(ctx, target)
	if status != telegram.ProfileOK {
		return nil, status
	}
	b, err := json.Marshal(Reference{ID: r.ID, Username: r.Username, Name: r.Name, Bio: r.Bio, Kind: r.Kind})
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}

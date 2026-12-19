package profiles

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

type ProfileGetter interface {
	GetUserProfile(ctx context.Context, id int64) (telegram.Profile, string, error)
}

type SenderFetcher struct{ TG ProfileGetter }

func (f SenderFetcher) Fetch(ctx context.Context, target string) (json.RawMessage, string) {
	id, err := strconv.ParseInt(target, 10, 64)
	if err != nil {
		return nil, StatusNotFound
	}
	p, status, _ := f.TG.GetUserProfile(ctx, id)
	if status != telegram.ProfileOK {
		return nil, status
	}
	var v any
	if p.Type == "private" {
		v = struct {
			Bio string `json:"bio"`
		}{p.Bio}
	} else {
		v = struct {
			Description string `json:"description"`
		}{p.Description}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}
